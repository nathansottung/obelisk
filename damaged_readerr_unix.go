//go:build unix

package main

import (
	"errors"
	"syscall"
)

// isDriveReadError says the drive itself reported a failure reading (EIO).
func isDriveReadError(err error) bool { return errors.Is(err, syscall.EIO) }
