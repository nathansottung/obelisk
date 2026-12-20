//go:build windows && !guionly

package main

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// A recorded file the drive cannot read, and one in a folder it cannot open, are named
// and left; neither is called missing or right, and the rest of the run goes on.
func TestFailedMirror_UnreadableFileAndFolder(t *testing.T) {
	app, coll, vol, src, dest := damagedFixture(t)
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpha\n")
	writeTree(t, src, map[string]string{"c.txt": "new\n"})
	scanInto(t, app, coll.ID, src)

	f, err := os.Open(filepath.Join(dest, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1000, 0, &windows.Overlapped{}); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(filepath.Join(dest, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	folder, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	res, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
	windows.CloseHandle(folder)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	wantSays(t, res, "2 file(s) there differ from the record or cannot be read", "a.txt", "sub/b.txt")
	wantCounts(t, app, coll.ID, vol.ID, false)
	if got := driveFiles(t, dest); len(got) != 3 || got["a.txt"] != "alpha\n" || got["c.txt"] != "new\n" {
		t.Errorf("on the drive: %v", got)
	}
	runInPlace(t, app, coll.ID, vol.ID, nil, dest)
	wantCounts(t, app, coll.ID, vol.ID, true)
}
