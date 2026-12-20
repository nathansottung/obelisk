//go:build windows && !guionly

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A file on the drive that cannot be read cannot be kept, so it is not replaced and
// the mirror does not count again; the rest of the run goes on.
func TestBackupChanges_UnreadableFileIsNotReplaced(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	runChanges(t, app, coll.ID, vol.ID, dest, "")
	bad := filepath.Join(dest, "a.txt")
	mustWrite(t, bad, "alpXa\n")
	failMirrorCheck(t, app, vol.ID)
	writeTree(t, src, map[string]string{"new.txt": "new\n"})
	scanInto(t, app, coll.ID, src)

	held, err := os.Open(bad)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	// Locked bytes: the file is there and opens, but every other read of it fails.
	if err := windows.LockFileEx(windows.Handle(held.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1000, 0, &windows.Overlapped{}); err != nil {
		t.Fatal(err)
	}
	res := runChanges(t, app, coll.ID, vol.ID, dest, "")
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Unreadable, []string{"a.txt"}) || res.Failed != 1 || !strings.Contains(res.Message, "could not read") {
		t.Errorf("unreadable %v, failed %d, %q; want a.txt reported", res.Unreadable, res.Failed, res.Message)
	}
	if got := mustRead(t, bad); got != "alpXa\n" {
		t.Errorf("the unreadable file was replaced: %q", got)
	}
	if got := mustRead(t, filepath.Join(dest, "new.txt")); got != "new\n" {
		t.Errorf("the new file was not copied: %q", got)
	}
	if n := app.mirrorChunkOn(coll.ID, vol.ID).VerifiedCopyCount(); n != 0 {
		t.Error("the mirror counts again with a file nobody could read")
	}
}
