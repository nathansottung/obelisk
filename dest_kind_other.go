//go:build !windows && !linux

package main

import (
	"path/filepath"
	"strings"
)

// readDestFacts knows only LTFS mounts and network shares on these systems; any
// other drive is left for the person to name.
func readDestFacts(path string) destFacts {
	var f destFacts
	for _, m := range detectLTFSMounts() {
		if m = filepath.Clean(m); path == m || strings.HasPrefix(path, m+string(filepath.Separator)) {
			f.LTFS = true
		}
	}
	return f
}
