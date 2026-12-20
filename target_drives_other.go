//go:build !windows && !linux

package main

import (
	"path/filepath"
	"runtime"
)

// listTargetRoots lists the mounts the Dock already watches (on macOS, the
// volumes under /Volumes).
func listTargetRoots() []string {
	if runtime.GOOS == "darwin" {
		return childDirs("/Volumes") // names only: no statfs here, so nothing can block
	}
	var out []string
	for _, m := range enumerateMounts() {
		out = append(out, m.Path)
	}
	return out
}

// probeTargetDrive reads one mount's size and free space. The file system and
// removable state are not read on this system.
func probeTargetDrive(root string) (TargetDrive, bool) {
	d := TargetDrive{Path: root, Label: filepath.Base(root), FreeBytes: -1}
	if free, total, err := diskUsage(root); err == nil {
		d.FreeBytes, d.SizeBytes = free, total
	}
	return d, true
}
