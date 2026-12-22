//go:build !windows && !linux && !darwin

package main

import (
	"errors"
	"os"
	"unsafe"
)

func addrOf(b []byte) uintptr { return uintptr(unsafe.Pointer(&b[0])) }

func openUncachedReadOS(f *os.File) (*uncachedReader, error) {
	return nil, errors.New("no read past the system's cache on this system")
}
