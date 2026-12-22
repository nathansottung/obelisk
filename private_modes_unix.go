//go:build !windows

package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// privateFileMode is 0600: a file Obelisk keeps for itself, owner-only.
const privateFileMode os.FileMode = 0o600

// tightenTopFiles makes dir itself and the plain files directly in it (the catalog,
// its journal, the job board, backups) owner-only, and reports how many it changed.
// It does not enter folders.
func tightenTopFiles(dir string) int {
	n := 0
	if tightenOne(dir, true) {
		n++
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return n
	}
	for _, e := range ents {
		if e.Type().IsRegular() && tightenOne(filepath.Join(dir, e.Name()), false) {
			n++
		}
	}
	return n
}

// tightenFlat tightens the folder root and its direct plain files, on device dev.
func tightenFlat(root string, dev uint64) int {
	if d, ok := deviceOf(root); !ok || d != dev {
		return 0
	}
	if fi, err := os.Lstat(root); err != nil || !fi.IsDir() {
		return 0
	}
	n := 0
	if tightenOne(root, true) {
		n++
	}
	ents, err := os.ReadDir(root)
	if err != nil {
		return n
	}
	for _, e := range ents {
		if e.Type().IsRegular() && tightenOne(filepath.Join(root, e.Name()), false) {
			n++
		}
	}
	return n
}

// holds reports whether other is folder k or lies inside it, by file identity, so a
// folder the user pointed somewhere under (or at) one of ours is never entered.
func holds(k, other string) bool {
	kfi, err := os.Stat(k)
	if err != nil {
		return false
	}
	for p := filepath.Clean(other); ; {
		if fi, err := os.Stat(p); err == nil && os.SameFile(kfi, fi) {
			return true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false
		}
		p = parent
	}
}

// tightenDataFolder makes the data folder, its plain files, and the folders Obelisk
// keeps in it owner-only, and reports how many entries it changed. keystores, scans
// and compares are flat: the folder and its direct files. pre-restore-* holds those
// three, each flat. escrow-cache, when it is where the cache is configured
// (escrowCacheDir, empty for the default), is walked whole. A kept folder that is, or
// contains, one of avoid (staging, the auto-export folder) is left alone. It never
// enters any other folder, never follows a symlink and never crosses onto another mount.
func tightenDataFolder(dir, escrowCacheDir string, avoid ...string) int {
	n := tightenTopFiles(dir)
	dev, ok := deviceOf(dir)
	if !ok {
		return n
	}
	skip := func(k string) bool {
		for _, a := range avoid {
			if strings.TrimSpace(a) != "" && holds(k, a) {
				return true
			}
		}
		return false
	}
	for _, name := range []string{"keystores", "scans", "compares"} {
		if k := filepath.Join(dir, name); !skip(k) {
			n += tightenFlat(k, dev)
		}
	}
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			k := filepath.Join(dir, e.Name())
			if !e.IsDir() || !strings.HasPrefix(e.Name(), "pre-restore-") || skip(k) {
				continue
			}
			n += tightenFlat(k, dev)
			for _, sub := range []string{"keystores", "scans", "compares"} {
				n += tightenFlat(filepath.Join(k, sub), dev)
			}
		}
	}
	if c := strings.TrimSpace(escrowCacheDir); c == "" || filepath.Clean(c) == filepath.Join(filepath.Clean(dir), "escrow-cache") {
		if k := filepath.Join(dir, "escrow-cache"); !skip(k) {
			n += tightenTree(k, dev)
		}
	}
	return n
}

func deviceOf(path string) (uint64, bool) {
	fi, err := os.Lstat(path)
	if err != nil {
		return 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true
}

// tightenTree tightens root and what is under it, on device dev only.
func tightenTree(root string, dev uint64) int {
	if d, ok := deviceOf(root); !ok || d != dev {
		return 0
	}
	if fi, err := os.Lstat(root); err != nil || !fi.IsDir() {
		return 0
	}
	n := 0
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if dv, ok := deviceOf(path); !ok || dv != dev {
				return filepath.SkipDir
			}
			if tightenOne(path, true) {
				n++
			}
		} else if d.Type().IsRegular() && tightenOne(path, false) {
			n++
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
