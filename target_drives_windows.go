//go:build windows

package main

import (
	"os"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const (
	winDriveRemovable = 2
	winDriveFixed     = 3
)

// listTargetRoots lists the fixed and removable drive letters. It asks only for
// the drive type, which does not touch the disk.
func listTargetRoots() []string {
	k := syscall.NewLazyDLL("kernel32.dll")
	mask, _, _ := k.NewProc("GetLogicalDrives").Call()
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + ":\\"
		if t := winDriveType(root); t == winDriveRemovable || t == winDriveFixed {
			out = append(out, root)
		}
	}
	return out
}

func winDriveType(root string) uintptr {
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return 0
	}
	t, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW").Call(uintptr(unsafe.Pointer(p)))
	return t
}

// probeTargetDrive reads one drive's label, file system, size and free space.
// Volume information only. A drive with no medium in it is not ready: ok is false.
func probeTargetDrive(root string) (TargetDrive, bool) {
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return TargetDrive{}, false
	}
	k := syscall.NewLazyDLL("kernel32.dll")
	// Do not let Windows ask about an empty drive: set the mode for this thread only,
	// on a thread that stays this one until it is restored.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var prevMode uint32
	setMode := k.NewProc("SetThreadErrorMode")
	setMode.Call(uintptr(0x0001), uintptr(unsafe.Pointer(&prevMode)))
	defer setMode.Call(uintptr(prevMode), 0)
	var label, fs [64]uint16
	r, _, _ := k.NewProc("GetVolumeInformationW").Call(uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&label[0])), uintptr(len(label)), 0, 0, 0,
		uintptr(unsafe.Pointer(&fs[0])), uintptr(len(fs)))
	if r == 0 {
		return TargetDrive{}, false
	}
	d := TargetDrive{Path: root, Label: syscall.UTF16ToString(label[:]), FS: syscall.UTF16ToString(fs[:]),
		FreeBytes: -1, Removable: winDriveType(root) == winDriveRemovable}
	if free, total, err := diskUsage(root); err == nil {
		d.FreeBytes, d.SizeBytes = free, total
	}
	sd := os.Getenv("SystemDrive")
	d.System = sd != "" && strings.EqualFold(root[:2], sd)
	return d, true
}
