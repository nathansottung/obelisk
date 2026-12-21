//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
)

// readDestFacts reads what the kernel says about the device holding path:
// whether it spins, whether it is removable, whether it is an optical drive.
func readDestFacts(path string) destFacts {
	var f destFacts
	f.LTFS = underAnyMount(path, detectLTFSMounts())
	if pathOnNetwork(path) {
		f.Network = true
		return f
	}
	name := blockDeviceName(path)
	if name == "" {
		return f
	}
	if whole := sysfsWholeDisk(name); whole != "" {
		name = whole
	}
	if strings.HasPrefix(name, "sr") {
		f.Optical = true
		return f
	}
	dev := filepath.Join("/sys/block", name)
	if real, err := filepath.EvalSymlinks(dev); err == nil {
		f.USB = strings.Contains(filepath.ToSlash(real), "/usb")
	}
	if b, err := os.ReadFile(filepath.Join(dev, "removable")); err == nil {
		f.Removable = strings.TrimSpace(string(b)) == "1"
		f.Fixed = !f.Removable
	}
	if b, err := os.ReadFile(filepath.Join(dev, "queue", "rotational")); err == nil {
		rot := strings.TrimSpace(string(b)) == "1"
		f.Rotating = &rot
	}
	return f
}

func underAnyMount(path string, mounts []string) bool {
	for _, m := range mounts {
		if m = filepath.Clean(m); path == m || strings.HasPrefix(path, m+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
