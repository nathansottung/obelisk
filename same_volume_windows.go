//go:build windows

package main

import (
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// readVolumeIdentity is the mount point of the volume that holds path, which tells
// a folder with a drive mounted in it from the drive around it. A share (a UNC
// path, or a drive the system calls remote) is not probed.
func readVolumeIdentity(path string) (string, bool) {
	if strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") {
		return "", false
	}
	p := existingAncestor(path)
	if p == "" || len(p) < 2 || p[1] != ':' {
		return "", false
	}
	return withinTime(3*time.Second, func() (string, bool) {
		k := syscall.NewLazyDLL("kernel32.dll")
		in, err := syscall.UTF16PtrFromString(p)
		if err != nil {
			return "", false
		}
		buf := make([]uint16, 1024)
		r, _, _ := k.NewProc("GetVolumePathNameW").Call(uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if r == 0 {
			return "", false
		}
		mount := syscall.UTF16ToString(buf)
		root, err := syscall.UTF16PtrFromString(mount)
		if err != nil {
			return "", false
		}
		if t, _, _ := k.NewProc("GetDriveTypeW").Call(uintptr(unsafe.Pointer(root))); t == 4 {
			return "", false // a network drive
		}
		return strings.ToLower(mount), true
	})
}
