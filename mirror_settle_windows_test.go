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

// lockBytes makes p unreadable to everything else: it is there and opens, but a read
// fails. The returned function undoes it.
func lockBytes(t *testing.T, p string) func() {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1000, 0, &windows.Overlapped{}); err != nil {
		t.Fatal(err)
	}
	return func() { _ = f.Close() }
}

// A recorded file the drive cannot read is left there and named. The rest of the run
// goes on, a failed mirror stays failed, and one that counts gets no new date and no
// passed check.
func TestMirrorSettle_UnreadableFile(t *testing.T) {
	for _, failed := range []bool{true, false} {
		app, coll, vol, src, dest := changesFixture(t)
		runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
		if failed {
			c := app.mirrorChunkOn(coll.ID, vol.ID)
			app.Store.CreditCopyCheck(c, CopyAt{VolumeID: vol.ID}, false, VerifyB)
		}
		writeTree(t, src, map[string]string{"a.txt": "alpha v2\n", "new.txt": "new\n"})
		scanInto(t, app, coll.ID, src)
		date, events := lastVerified(app, coll.ID, vol.ID), len(app.mirrorChunkOn(coll.ID, vol.ID).VerifyEvents)

		unlock := lockBytes(t, filepath.Join(dest, "a.txt"))
		res, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
		unlock()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(res.Unreadable, []string{"a.txt"}) || res.Failed != 1 || len(res.Collisions) != 0 || !strings.Contains(res.Message, "could not read") {
			t.Errorf("unreadable %v, failed %d, collisions %v, %q", res.Unreadable, res.Failed, res.Collisions, res.Message)
		}
		if got := driveFiles(t, dest); got["a.txt"] != "alpha\n" || got["new.txt"] != "new\n" || len(got) != 3 {
			t.Errorf("on the drive: %v", got)
		}
		wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: !failed})
		if c := app.mirrorChunkOn(coll.ID, vol.ID); !lastVerified(app, coll.ID, vol.ID).Equal(date) || len(c.VerifyEvents) != events {
			t.Error("a run that could not read a recorded file logged a passed check")
		}
	}
}

// A full mirror still stops, with nothing copied, when it cannot read a file it would
// have to keep.
func TestMirrorToVolume_UnreadableFileStopsIt(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	writeTree(t, src, map[string]string{"a.txt": "alpha v2\n", "new.txt": "new\n"})
	scanInto(t, app, coll.ID, src)
	unlock := lockBytes(t, filepath.Join(dest, "a.txt"))
	_, err := app.MirrorToVolume(coll.ID, nil, dest, vol.ID, 0, "", noProgMirror)
	unlock()
	if err == nil || !strings.Contains(err.Error(), "reading a.txt on the destination") {
		t.Errorf("got %v, want the run stopped", err)
	}
	if got := driveFiles(t, dest); len(got) != 2 {
		t.Errorf("the stopped run changed the drive: %v", got)
	}
}
