//go:build !linux

package clock

import "time"

// Non-Linux builds support development and unit tests; collection is Linux-only.
func monotonicNanos() (int64, error) { return time.Now().UnixNano(), nil }
