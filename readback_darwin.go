//go:build darwin

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

func addrOf(b []byte) uintptr { return uintptr(unsafe.Pointer(&b[0])) }

// openUncachedReadOS turns the cache off for f with F_NOCACHE and reads it from
// the start. Pages cached before the call may still answer, so the kind is
// readBackCacheOff, which says so.
func openUncachedReadOS(f *os.File) (*uncachedReader, error) {
	if err := f.Sync(); err != nil {
		return nil, err
	}
	if _, err := unix.FcntlInt(f.Fd(), unix.F_NOCACHE, 1); err != nil {
		if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOTSUP) {
			return nil, fmt.Errorf("%w: %w", errNoUncachedRead, err)
		}
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return &uncachedReader{Reader: f, Close: func() error { _, err := unix.FcntlInt(f.Fd(), unix.F_NOCACHE, 0); return err }, Kind: readBackCacheOff}, nil
}
