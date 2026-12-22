//go:build windows

package main

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func addrOf(b []byte) uintptr { return uintptr(unsafe.Pointer(&b[0])) }

var procReOpenFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReOpenFile")

const fileFlagNoBuffering = 0x20000000

// openUncachedReadOS reopens the object f holds (by its handle, never by name)
// with FILE_FLAG_NO_BUFFERING, so reads go to the drive. It reads from the start.
func openUncachedReadOS(f *os.File) (*uncachedReader, error) {
	h, _, e := procReOpenFile.Call(f.Fd(),
		uintptr(windows.GENERIC_READ|windows.SYNCHRONIZE),
		uintptr(windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE),
		uintptr(fileFlagNoBuffering|windows.FILE_FLAG_SEQUENTIAL_SCAN))
	runtime.KeepAlive(f)
	if windows.Handle(h) == windows.InvalidHandle {
		// Only "cannot be done here" may fall back to a normal read; a drive that is
		// not ready or an I/O error is the drive's answer and is returned as it is.
		switch e {
		case windows.ERROR_INVALID_PARAMETER, windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED,
			windows.ERROR_ACCESS_DENIED, windows.ERROR_SHARING_VIOLATION:
			return nil, fmt.Errorf("%w: %w", errNoUncachedRead, e)
		}
		return nil, e
	}
	r := os.NewFile(h, f.Name())
	return &uncachedReader{Reader: r, Close: r.Close, Kind: readBackUncached}, nil
}
