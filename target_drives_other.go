//go:build !windows

package main

import (
	"os"
	"runtime"
	"strings"
)

// volumeFSName returns the file system type of the mount at path, from the
// mount table on Linux; "" where it cannot be read.
func volumeFSName(path string) string {
	if runtime.GOOS != "linux" {
		return ""
	}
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

// isSystemVolume: the mount lists on these systems leave out the system disk.
func isSystemVolume(string) bool { return false }
