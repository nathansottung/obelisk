package main

import (
	"errors"

	"golang.org/x/sys/windows"
)

// noProgramOpens reports whether err is Windows saying that the entry cannot be
// opened at all.
func noProgramOpens(err error) bool {
	return errors.Is(err, windows.ERROR_CANT_ACCESS_FILE)
}

// reparseTag is the tag of the reparse point at path, the point itself. Go's
// FileInfo does not carry it.
func reparseTag(path string) (uint32, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var d windows.Win32finddata
	h, err := windows.FindFirstFile(p, &d)
	if err != nil {
		return 0, err
	}
	_ = windows.FindClose(h)
	if d.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return 0, nil
	}
	return d.Reserved0, nil
}
