//go:build linux

package main

import "os"

// onNetworkMount says whether the longest mount that contains path is a network or
// user-space share, from the mount table alone: the path is never touched. If the
// table cannot be read it says true, so nothing is claimed.
func onNetworkMount(path string) bool {
	b, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return true
	}
	return pathOnNetworkMount(string(b), path)
}
