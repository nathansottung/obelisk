//go:build windows

package main

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// platformVolumeIdentity is the mount point of the volume that holds path, which
// tells a folder with a drive mounted in it from the drive around it. The drive type
// is read first, from the drive letter alone, and a UNC path or a remote, missing
// or unknown drive is given up on before the path is touched. A link inside a local
// drive that leads to a share is not recognised before it is followed.
func platformVolumeIdentity(path string, exact bool) (string, bool) {
	vol := filepath.VolumeName(path)
	if len(vol) != 2 || vol[1] != ':' || strings.HasPrefix(path, `\\`) {
		return "", false
	}
	k := syscall.NewLazyDLL("kernel32.dll")
	root, err := syscall.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return "", false
	}
	if t, _, _ := k.NewProc("GetDriveTypeW").Call(uintptr(unsafe.Pointer(root))); t != winDriveFixed && t != winDriveRemovable {
		return "", false
	}
	p := path
	if exact {
		if !pathExists(p) {
			return "", false
		}
	} else if p = existingAncestor(path); p == "" {
		return "", false
	}
	in, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return "", false
	}
	buf := make([]uint16, 1024)
	r, _, _ := k.NewProc("GetVolumePathNameW").Call(uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r == 0 {
		return "", false
	}
	return strings.ToLower(syscall.UTF16ToString(buf)), true
}
