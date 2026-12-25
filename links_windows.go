package main

import "golang.org/x/sys/windows"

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
