//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"
)

// platformVolumeIdentity is the device number of the folder that holds path. A path
// on a network mount is not touched (onNetworkMount reads the mount table, not the
// path). On systems where onNetworkMount cannot tell (macOS and others), a network
// path is stat-ed like any other, and a share that hangs is given up on after 3 s.
func platformVolumeIdentity(path string, exact bool) (string, bool) {
	if onNetworkMount(path) {
		return "", false
	}
	p := path
	if exact {
		if _, err := os.Stat(p); err != nil {
			return "", false
		}
	} else if p = existingAncestor(path); p == "" {
		return "", false
	}
	var st syscall.Stat_t
	if err := syscall.Stat(p, &st); err != nil {
		return "", false
	}
	return fmt.Sprint(st.Dev), true
}
