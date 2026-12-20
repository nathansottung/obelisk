//go:build windows

package main

import (
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// volumeFSName returns the file system name of a drive root ("NTFS", "exFAT",
// "FAT32"), or "" when it cannot be read. Volume information only.
func volumeFSName(root string) string {
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return ""
	}
	k := syscall.NewLazyDLL("kernel32.dll")
	setErrorMode := k.NewProc("SetErrorMode")
	prev, _, _ := setErrorMode.Call(uintptr(0x0001))
	defer setErrorMode.Call(prev)
	var name [64]uint16
	r, _, _ := k.NewProc("GetVolumeInformationW").Call(uintptr(unsafe.Pointer(p)), 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(name[:])
}

// isSystemVolume reports whether root is the drive Windows runs from.
func isSystemVolume(root string) bool {
	sd := os.Getenv("SystemDrive")
	return sd != "" && len(root) >= 2 && strings.EqualFold(root[:2], sd)
}
