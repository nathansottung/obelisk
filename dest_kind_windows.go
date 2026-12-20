//go:build windows

package main

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// readDestFacts asks Windows about the drive holding path: its drive type and
// whether its file system is LTFS. It reads that one drive's volume information.
func readDestFacts(path string) destFacts {
	var f destFacts
	vol := filepath.VolumeName(path)
	if strings.HasPrefix(vol, `\\`) {
		f.Network = true
		return f
	}
	if vol == "" {
		return f
	}
	root, err := syscall.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return f
	}
	k := syscall.NewLazyDLL("kernel32.dll")
	switch dt, _, _ := k.NewProc("GetDriveTypeW").Call(uintptr(unsafe.Pointer(root))); dt {
	case 2:
		f.Removable = true
	case 3:
		f.Fixed = true
	case 4:
		f.Network = true
		return f
	case 5:
		f.Optical = true
		return f
	}
	if f.Removable || f.Fixed {
		setErrorMode := k.NewProc("SetErrorMode")
		prev, _, _ := setErrorMode.Call(uintptr(0x0001))
		defer setErrorMode.Call(prev)
		var name [64]uint16
		if r, _, _ := k.NewProc("GetVolumeInformationW").Call(uintptr(unsafe.Pointer(root)), 0, 0, 0, 0, 0,
			uintptr(unsafe.Pointer(&name[0])), uintptr(len(name))); r != 0 {
			f.LTFS = strings.EqualFold(syscall.UTF16ToString(name[:]), "LTFS")
		}
	}
	return f
}
