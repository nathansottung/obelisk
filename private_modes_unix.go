//go:build !windows

package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// tightenTopFiles makes the plain files directly in dir (the catalog, its journal,
// the job board, backups) owner-only, and reports how many it changed. It does not
// enter folders.
func tightenTopFiles(dir string) int {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		if e.Type().IsRegular() && tightenOne(filepath.Join(dir, e.Name()), false) {
			n++
		}
	}
	return n
}

// tightenOwnedTree makes dir and everything Obelisk keeps in it owner-only (folders
// 0700, files 0600) and reports how many it changed. Only entries this user owns
// are touched; symlinks are never followed; a folder in skip, and what is under it,
// is left alone (the staging folder holds package files that go on to media).
func tightenOwnedTree(dir string, skip ...string) int {
	skipped := map[string]bool{}
	for _, s := range skip {
		if strings.TrimSpace(s) != "" {
			skipped[filepath.Clean(s)] = true
		}
	}
	n := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable: leave it, keep going
		}
		if d.IsDir() && skipped[filepath.Clean(path)] {
			return filepath.SkipDir
		}
		switch {
		case d.IsDir():
			if tightenOne(path, true) {
				n++
			}
		case d.Type().IsRegular():
			if tightenOne(path, false) {
				n++
			}
		}
		return nil
	})
	return n
}

// tightenOne removes group and other access from path, which must be a real folder
// or plain file owned by this user, and gives a folder its owner bits. It reports
// whether it changed anything.
func tightenOne(path string, isDir bool) bool {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 {
		return false
	}
	if isDir != fi.IsDir() || (!isDir && !fi.Mode().IsRegular()) {
		return false
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() {
		return false
	}
	perm := fi.Mode().Perm()
	want := perm &^ 0o077
	if isDir {
		want |= privateDirMode
	}
	if want == perm {
		return false
	}
	return os.Chmod(path, want) == nil
}
