//go:build !windows && !linux && !darwin

package main

import (
	"fmt"
	"os"
	"unsafe"
)

func addrOf(b []byte) uintptr { return uintptr(unsafe.Pointer(&b[0])) }

func openUncachedReadOS(f *os.File) (*uncachedReader, error) {
	return nil, fmt.Errorf("%w: not on this system", errNoUncachedRead)
}
