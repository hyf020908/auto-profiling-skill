package collector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/example/autoprof/internal/clock"
	"github.com/example/autoprof/internal/store"
)

type Config struct {
	DataDir      string
	Interval     time.Duration
	Frequency    int
	Retention    time.Duration
	MaxDiskBytes int64
	PerfPath     string
}

func (c Config) Validate() error {
	if runtime.GOOS != "linux" {
		return errors.New("collection requires Linux")
	}
	if c.Interval < time.Second || c.Frequency <= 0 || c.Frequency > 10000 || c.Retention <= 0 || c.MaxDiskBytes <= 0 {
		return errors.New("invalid interval, frequency, retention, or max-disk")
	}
	return nil
}

func Run(ctx context.Context, cfg Config, log io.Writer) error {
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return err
	}
	lock, err := acquireLock(filepath.Join(cfg.DataDir, "daemon.lock"))
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := store.Recover(cfg.DataDir); err != nil {
		return fmt.Errorf("recover: %w", err)
	}
	fmt.Fprintf(log, "autoprof daemon started: data=%s interval=%s frequency=%d\n", cfg.DataDir, cfg.Interval, cfg.Frequency)
	for ctx.Err() == nil {
		if err := collectOnce(ctx, cfg); err != nil && ctx.Err() == nil {
			fmt.Fprintf(log, "collection failed: %v; retrying in 5s\n", err)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
		}
		if err := Prune(cfg.DataDir, time.Now().Add(-cfg.Retention), cfg.MaxDiskBytes); err != nil {
			fmt.Fprintf(log, "retention failed: %v\n", err)
		}
	}
	fmt.Fprintln(log, "autoprof daemon stopped")
	return nil
}

func collectOnce(ctx context.Context, cfg Config) error {
	start, err := clock.Now()
	if err != nil {
		return err
	}
	id := start.Wall.UTC().Format("20060102T150405.000000000Z")
	tmpName := id + ".perf.tmp"
	finalName := id + ".perf.data"
	tmpPath := filepath.Join(cfg.DataDir, tmpName)
	chunk := store.Chunk{Version: store.MetadataVersion, ID: id, State: "recording", PerfFile: finalName, StartUnixNS: start.Wall.UnixNano(), StartMonoNS: start.MonoNS, Frequency: cfg.Frequency}
	chunk.Hostname, _ = os.Hostname()
	if err := store.WriteAtomic(cfg.DataDir, chunk); err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.Remove(tmpPath)
			_ = os.Remove(filepath.Join(cfg.DataDir, finalName))
			_ = os.Remove(filepath.Join(cfg.DataDir, store.MetadataName(chunk.ID)))
		}
	}()
	seconds := fmt.Sprintf("%.3f", cfg.Interval.Seconds())
	cmd := exec.Command(cfg.PerfPath, "record", "-a", "-F", strconv.Itoa(cfg.Frequency), "-g", "--clockid", "mono", "-o", tmpPath, "--", "sleep", seconds)
	cmd.Stdout = io.Discard
	cmd.Stderr = os.Stderr
	if err := runInterruptible(ctx, cmd); err != nil {
		return err
	}
	end, err := clock.Now()
	if err != nil {
		return err
	}
	if err := os.Rename(tmpPath, filepath.Join(cfg.DataDir, finalName)); err != nil {
		return err
	}
	chunk.State = "complete"
	chunk.EndUnixNS, chunk.EndMonoNS = end.Wall.UnixNano(), end.MonoNS
	if err := store.WriteAtomic(cfg.DataDir, chunk); err != nil {
		return err
	}
	complete = true
	return nil
}

func runInterruptible(ctx context.Context, cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		return ctx.Err()
	}
}

func acquireLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o640)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("another autoprof daemon is using this data directory")
	}
	return f, nil
}

func Prune(dir string, cutoff time.Time, maxBytes int64) error {
	chunks, err := store.List(dir)
	if err != nil {
		return err
	}
	type sized struct {
		chunk store.Chunk
		size  int64
	}
	kept := make([]sized, 0, len(chunks))
	var total int64
	for _, chunk := range chunks {
		if chunk.EndTime().Before(cutoff) {
			if err := removeChunk(dir, chunk); err != nil {
				return err
			}
			continue
		}
		info, statErr := os.Stat(filepath.Join(dir, chunk.PerfFile))
		if statErr != nil {
			continue
		}
		kept = append(kept, sized{chunk, info.Size()})
		total += info.Size()
	}
	for _, item := range kept {
		if total <= maxBytes {
			break
		}
		if err := removeChunk(dir, item.chunk); err != nil {
			return err
		}
		total -= item.size
	}
	return nil
}

func removeChunk(dir string, chunk store.Chunk) error {
	if err := os.Remove(filepath.Join(dir, chunk.PerfFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(filepath.Join(dir, store.MetadataName(chunk.ID))); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
