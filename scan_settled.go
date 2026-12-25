package main

// scan_settled.go: what every scan of a folder would fail to read again. It is in
// its own file because ScanFolder is compiled into the GUI-only build too.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// systemFolderName reports whether name is a folder this system keeps at the root
// of a volume and does not let a scan read.
func systemFolderName(name string) bool {
	switch runtime.GOOS {
	case "windows":
		return strings.EqualFold(name, "System Volume Information") || strings.EqualFold(name, "$RECYCLE.BIN")
	case "linux":
		return name == "lost+found"
	}
	return false
}

// atVolumeRoot reports whether dir is the root of a volume.
func atVolumeRoot(dir string) bool {
	up := filepath.Dir(dir)
	if up == dir {
		return true
	}
	id, ok := volumeIdentityOf(dir, true)
	above, okAbove := volumeIdentityOf(up, true)
	return ok && okAbove && id != above
}

// inSystemFolder reports whether path, below the scanned folder, is or is inside a
// system folder at a volume's root.
func inSystemFolder(folder, path string) bool {
	for p := filepath.Clean(path); normPath(p) != normPath(folder) && filepath.Dir(p) != p; p = filepath.Dir(p) {
		if systemFolderName(filepath.Base(p)) && atVolumeRoot(filepath.Dir(p)) {
			return true
		}
	}
	return false
}

// deadLink reports whether path is a link whose target is not there. A file or
// folder that cannot itself be reached, as on a drive that has gone, is not one.
func deadLink(path string) bool {
	if _, err := os.Readlink(path); err != nil {
		return false
	}
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// settledKind is the kind a problem is recorded as: "unsupported" for what every
// scan would report again, which is then not warned about.
func settledKind(folder, path, kind string) string {
	if inSystemFolder(folder, path) || kind == "stat" && deadLink(path) {
		return "unsupported"
	}
	return kind
}
