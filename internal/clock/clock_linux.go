//go:build linux

package clock

import (
	"syscall"
	"unsafe"
)

func monotonicNanos() (int64, error) {
	var ts syscall.Timespec
	_, _, errno := syscall.Syscall(syscall.SYS_CLOCK_GETTIME, 1, uintptr(unsafe.Pointer(&ts)), 0)
	if errno != 0 {
		return 0, errno
	}
	return ts.Sec*1_000_000_000 + ts.Nsec, nil
}
