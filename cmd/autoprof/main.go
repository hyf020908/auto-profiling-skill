package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/example/autoprof/internal/collector"
	"github.com/example/autoprof/internal/profile"
	"github.com/example/autoprof/internal/store"
)

const version = "0.1.0"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "autoprof:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return errors.New("missing command")
	}
	switch args[0] {
	case "daemon":
		return runDaemon(args[1:])
	case "query":
		return runQuery(args[1:])
	case "status":
		return runStatus(args[1:])
	case "version", "--version", "-version":
		fmt.Println(version)
		return nil
	case "help", "--help", "-h":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `autoprof - continuous Linux CPU profiler

Usage:
  autoprof daemon [options]
  autoprof query --at TIME [options]
  autoprof status [options]
  autoprof version`)
}

func runDaemon(args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "/var/lib/autoprof", "profile storage directory")
	interval := fs.Duration("interval", time.Minute, "duration of each perf recording")
	frequency := fs.Int("frequency", 99, "samples per second per CPU")
	retention := fs.Duration("retention", 7*24*time.Hour, "maximum profile age")
	maxDiskText := fs.String("max-disk", "20GiB", "maximum storage size")
	perfPath := fs.String("perf", "perf", "path to perf executable")
	if err := fs.Parse(args); err != nil {
		return err
	}
	maxDisk, err := parseBytes(*maxDiskText)
	if err != nil {
		return fmt.Errorf("--max-disk: %w", err)
	}
	cfg := collector.Config{DataDir: *dataDir, Interval: *interval, Frequency: *frequency, Retention: *retention, MaxDiskBytes: maxDisk, PerfPath: *perfPath}
	if err := cfg.Validate(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return collector.Run(ctx, cfg, os.Stderr)
}

func runQuery(args []string) error {
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "/var/lib/autoprof", "profile storage directory")
	atText := fs.String("at", "", "incident time (RFC3339 or local 'YYYY-MM-DD HH:MM:SS')")
	before := fs.Duration("before", 5*time.Minute, "time before the incident")
	after := fs.Duration("after", 5*time.Minute, "time after the incident")
	out := fs.String("out", "", "output directory (default: ./autoprof-report-TIMESTAMP)")
	perfPath := fs.String("perf", "perf", "path to perf executable")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *atText == "" {
		return errors.New("query requires --at")
	}
	at, err := parseTime(*atText, time.Local)
	if err != nil {
		return fmt.Errorf("--at: %w", err)
	}
	if *before < 0 || *after < 0 || *before+*after <= 0 {
		return errors.New("--before and --after must define a positive window")
	}
	if *out == "" {
		*out = "autoprof-report-" + at.Format("20060102-150405")
	}
	result, err := profile.Query(context.Background(), profile.QueryOptions{
		DataDir: *dataDir, PerfPath: *perfPath, At: at, Before: *before, After: *after, OutputDir: *out,
	})
	if err != nil {
		return err
	}
	fmt.Printf("report: %s\nflamegraph: %s\nsamples: %d\n", result.ReportPath, result.FlamegraphPath, result.Samples)
	return nil
}

func runStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "/var/lib/autoprof", "profile storage directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	chunks, err := store.List(*dataDir)
	if err != nil {
		return err
	}
	var bytes int64
	for _, chunk := range chunks {
		info, statErr := os.Stat(filepath.Join(*dataDir, chunk.PerfFile))
		if statErr == nil {
			bytes += info.Size()
		}
	}
	fmt.Printf("data_dir: %s\nchunks: %d\nbytes: %d\n", *dataDir, len(chunks), bytes)
	if len(chunks) > 0 {
		fmt.Printf("oldest: %s\nnewest: %s\n", chunks[0].StartTime().Format(time.RFC3339), chunks[len(chunks)-1].EndTime().Format(time.RFC3339))
	}
	return nil
}

func parseTime(value string, location *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, value, location); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("expected RFC3339 or 'YYYY-MM-DD HH:MM:SS'")
}

func parseBytes(value string) (int64, error) {
	s := strings.TrimSpace(strings.ToUpper(value))
	multipliers := []struct {
		suffix string
		value  int64
	}{{"TIB", 1 << 40}, {"GIB", 1 << 30}, {"MIB", 1 << 20}, {"KIB", 1 << 10}, {"TB", 1_000_000_000_000}, {"GB", 1_000_000_000}, {"MB", 1_000_000}, {"KB", 1_000}, {"B", 1}}
	for _, item := range multipliers {
		if strings.HasSuffix(s, item.suffix) {
			n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, item.suffix)), 64)
			if err != nil || n <= 0 {
				return 0, errors.New("invalid size")
			}
			return int64(n * float64(item.value)), nil
		}
	}
	return 0, errors.New("missing size unit (for example 20GiB)")
}
