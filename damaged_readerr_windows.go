//go:build windows

package main

import (
	"errors"
	"syscall"
)

// isDriveReadError says the drive itself reported a failure reading: a CRC error, a
// sector not found, a read fault, an I/O device error, a failed disk operation.
func isDriveReadError(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	switch errno {
	case 23, 25, 27, 30, 1117, 1127: // CRC, seek, sector not found, read fault, I/O device, disk operation
		return true
	}
	return false
}
