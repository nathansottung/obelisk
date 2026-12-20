//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
)

// listTargetRoots lists the mounted block devices from the mount table. Plain
// folders under /mnt or /media, network shares and memory file systems are not
// drives.
func listTargetRoots() []string {
	b, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return nil
	}
	var out []string
	for _, mp := range parseMountRoots(string(b)) {
		if st, err := os.Stat(mp); err == nil && st.IsDir() { // a file mounted over one (resolv.conf) is not a drive
			out = append(out, mp)
		}
	}
	return out
}

// probeTargetDrive reads one mount's file system, size and free space, and whether
// its disk is removable. Volume information only.
func probeTargetDrive(root string) (TargetDrive, bool) {
	d := TargetDrive{Path: root, Label: filepath.Base(root), FS: volumeFSName(root), FreeBytes: -1}
	if b, err := os.ReadFile("/proc/self/mounts"); err == nil {
		d.System = mountOnSystemDevice(string(b), root)
	}
	if root == "/" {
		d.Label = "System"
	}
	if free, total, err := diskUsage(root); err == nil {
		d.FreeBytes, d.SizeBytes = free, total
	}
	if name := blockDeviceName(root); name != "" {
		if whole := sysfsWholeDisk(name); whole != "" {
			name = whole
		}
		if b, err := os.ReadFile(filepath.Join("/sys/block", name, "removable")); err == nil {
			d.Removable = strings.TrimSpace(string(b)) == "1"
		}
	}
	return d, true
}

// volumeFSName returns the file system type of the mount at path, from the mount table.
func volumeFSName(path string) string {
	b, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return ""
	}
	best, fs := -1, ""
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		mp := strings.ReplaceAll(f[1], `\040`, " ")
		if mp == path && len(mp) > best {
			best, fs = len(mp), f[2]
		}
	}
	return fs
}
