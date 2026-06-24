package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const MetadataVersion = 1

type Chunk struct {
	Version     int    `json:"version"`
	ID          string `json:"id"`
	State       string `json:"state"`
	PerfFile    string `json:"perf_file"`
	StartUnixNS int64  `json:"start_unix_ns"`
	EndUnixNS   int64  `json:"end_unix_ns"`
	StartMonoNS int64  `json:"start_mono_ns"`
	EndMonoNS   int64  `json:"end_mono_ns"`
	Frequency   int    `json:"frequency_hz"`
	Hostname    string `json:"hostname"`
	Error       string `json:"error,omitempty"`
}

func (c Chunk) StartTime() time.Time { return time.Unix(0, c.StartUnixNS) }
func (c Chunk) EndTime() time.Time   { return time.Unix(0, c.EndUnixNS) }
func (c Chunk) Overlaps(start, end time.Time) bool {
	return c.StartUnixNS < end.UnixNano() && c.EndUnixNS > start.UnixNano()
}

func MetadataName(id string) string { return id + ".json" }

func WriteAtomic(dir string, chunk Chunk) error {
	data, err := json.MarshalIndent(chunk, "", "  ")
	if err != nil {
		return err
	}
	target := filepath.Join(dir, MetadataName(chunk.ID))
	temp := target + ".tmp"
	if err := os.WriteFile(temp, append(data, '\n'), 0o640); err != nil {
		return err
	}
	return os.Rename(temp, target)
}

func List(dir string) ([]Chunk, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	chunks := make([]Chunk, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
		if readErr != nil {
			return nil, readErr
		}
		var chunk Chunk
		if err := json.Unmarshal(data, &chunk); err != nil {
			return nil, fmt.Errorf("read %s: %w", entry.Name(), err)
		}
		if chunk.Version != MetadataVersion || chunk.State != "complete" {
			continue
		}
		chunks = append(chunks, chunk)
	}
	sort.Slice(chunks, func(i, j int) bool { return chunks[i].StartUnixNS < chunks[j].StartUnixNS })
	return chunks, nil
}

func Recover(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	completed := make(map[string]bool)
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, ".tmp") {
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		if strings.HasSuffix(name, ".json") {
			data, readErr := os.ReadFile(filepath.Join(dir, name))
			if readErr != nil {
				return readErr
			}
			var chunk Chunk
			if err := json.Unmarshal(data, &chunk); err != nil {
				return fmt.Errorf("recover %s: %w", name, err)
			}
			if chunk.Version == MetadataVersion && chunk.State == "complete" {
				completed[chunk.PerfFile] = true
				continue
			}
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, ".perf.data") && !completed[name] {
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
