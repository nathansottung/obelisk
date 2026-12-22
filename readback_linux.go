//go:build linux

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

// openUncachedReadOS asks the kernel to drop its cached pages of f (the data was
// synced first, so none is dirty) and reads f from the start. A request: the
// kernel may keep pages, so the kind is readBackDropped, not uncached.
func openUncachedReadOS(f *os.File) (*uncachedReader, error) {
	if err := f.Sync(); err != nil {
		return nil, err
	}
	if err := unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED); err != nil {
		if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ESPIPE) || errors.Is(err, unix.ENOSYS) {
			return nil, fmt.Errorf("%w: %w", errNoUncachedRead, err)
		}
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return &uncachedReader{Reader: f, Close: func() error { return nil }, Kind: readBackDropped}, nil
}
