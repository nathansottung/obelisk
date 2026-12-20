//go:build !guionly

package main

// mirror_settle_test.go — a "Back up changes" run onto a drive that already holds a
// mirror. In every case each file already on the drive stays byte for byte where it
// was, and the mirror counts only when the run knows every file in it is right.

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// driveFiles is every file below dir by path, without Obelisk's own inventory.
func driveFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Base(filepath.Dir(p)) == dockSidecarDir {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = mustRead(t, p)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// runInPlace runs a backup and fails the test if a file already there moved or changed.
// The run may add only the files named.
func runInPlace(t *testing.T, app *App, collID, volID int, folders []int, dest string, adds ...string) *BackupChangesResult {
	t.Helper()
	before := driveFiles(t, dest)
	res, err := app.BackupChanges(collID, folders, volID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
	if err != nil {
		t.Fatal(err)
	}
	after := driveFiles(t, dest)
	for rel, body := range before {
		if got, there := after[rel]; !there || got != body {
			t.Errorf("%s was %q and is now %q (there: %v)", rel, body, got, there)
		}
		delete(after, rel)
	}
	for _, rel := range adds {
		if _, there := after[rel]; !there {
			t.Errorf("%s was not added: %v %q", rel, after, res.Message)
		}
		delete(after, rel)
	}
	if len(after) != 0 {
		t.Errorf("the run added files it should not have: %v", after)
	}
	return res
}

// wantMirrors checks which of the archive's mirrors on the volume count, by folder.
func wantMirrors(t *testing.T, app *App, collID, volID int, want map[string]bool) {
	t.Helper()
	got := map[string]bool{}
	for _, c := range mirrorChunksFor(app, collID, volID) {
		for _, cp := range c.Copies {
			if cp.VolumeID == volID && !cp.Superseded {
				got[normPath(cp.Path)] = c.VerifiedCopyCount() > 0
			}
		}
	}
	norm := map[string]bool{}
	for p, v := range want {
		norm[normPath(p)] = v
	}
	if !reflect.DeepEqual(got, norm) {
		t.Errorf("mirrors that count: %v, want %v", got, norm)
	}
}

func verifyMirror(t *testing.T, app *App, volID int, want bool) {
	t.Helper()
	r, err := app.VerifyMirrorVolume(volID, "", VerifyB, noProgMirror)
	if err != nil {
		t.Fatal(err)
	}
	if r["all_ok"] != want {
		t.Fatalf("the full check says %v, want all ok = %v", r, want)
	}
}

func moveAside(t *testing.T, p string) {
	t.Helper()
	if err := os.Rename(p, filepath.Join(t.TempDir(), filepath.Base(p))); err != nil {
		t.Fatal(err)
	}
}

func wantSays(t *testing.T, res *BackupChangesResult, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(res.Message, p) {
			t.Errorf("the message lacks %q: %q", p, res.Message)
		}
	}
}

// damagedFixture is changesFixture backed up once, with a.txt then damaged and the
// mirror failed by a full check.
func damagedFixture(t *testing.T) (app *App, coll *Collection, vol *Volume, src, dest string) {
	t.Helper()
	app, coll, vol, src, dest = changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpXa\n")
	verifyMirror(t, app, vol.ID, false)
	return app, coll, vol, src, dest
}

const cannotTell = "damaged or were edited; Obelisk cannot tell which"

// A file that differs is named and left; the step the message gives then works.
func TestMirrorSettle_DifferingFileLeftThenStepWorks(t *testing.T) {
	app, coll, vol, _, dest := damagedFixture(t)
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); d.AlreadyDone || d.NotCounted != 2 {
		t.Fatalf("the preview calls a drive with a failed mirror current: %+v", d)
	}
	for range 2 { // the same again until the user acts
		res := runInPlace(t, app, coll.ID, vol.ID, nil, dest)
		if !reflect.DeepEqual(res.Differs, []string{"a.txt"}) || res.Read != 1 || res.Files != 0 || len(res.Collisions) != 0 {
			t.Errorf("differs %v, read %d, copied %d, collisions %v", res.Differs, res.Read, res.Files, res.Collisions)
		}
		wantSays(t, res, "a.txt", cannotTell, "move it out of this folder, then run Back up changes again")
		wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: false})
	}
	moveAside(t, filepath.Join(dest, "a.txt"))
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt")
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: true})
	verifyMirror(t, app, vol.ID, true)
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); !d.AlreadyDone {
		t.Errorf("the drive is not current after the step: %+v", d)
	}
}

// Two archives in one folder: the second's file is at the first's path. It is the
// second's good copy, and the step given leaves both backups whole.
func TestMirrorSettle_TwoArchivesInOneFolder(t *testing.T) {
	app, one, vol, _, dest := changesFixture(t)
	src2 := t.TempDir()
	writeTree(t, src2, map[string]string{"a.txt": "the second archive's\n"})
	two := app.Store.AddCollection("Two")
	scanInto(t, app, two.ID, src2)
	runInPlace(t, app, one.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	if _, err := app.MirrorToVolume(two.ID, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
		t.Fatal(err)
	}
	verifyMirror(t, app, vol.ID, false)

	res := runInPlace(t, app, one.ID, vol.ID, nil, dest)
	wantSays(t, res, "a.txt", "belong to another backup", "Back up this archive to another folder on this drive")
	wantMirrors(t, app, one.ID, vol.ID, map[string]bool{dest: false})
	wantMirrors(t, app, two.ID, vol.ID, map[string]bool{dest: true})

	other := t.TempDir()
	runInPlace(t, app, one.ID, vol.ID, nil, other, "a.txt", "sub/b.txt")
	wantMirrors(t, app, one.ID, vol.ID, map[string]bool{dest: false, other: true})
	wantMirrors(t, app, two.ID, vol.ID, map[string]bool{dest: true})
	if d := deltaPreview(t, app, one.ID, vol.ID, BaseVolume, other); !d.AlreadyDone {
		t.Errorf("not current after the step: %+v", d)
	}
}

// An adopted drive: its record holds the archive's path, not where the file is, and the
// user's own edit is at that path.
func TestMirrorSettle_AdoptedDriveKeepsTheUsersFile(t *testing.T) {
	app, coll, _, _, _ := changesFixture(t)
	drive := t.TempDir()
	writeTree(t, drive, map[string]string{"old/a.txt": "alpha\n", "a.txt": "the user's own edit\n", "sub/b.txt": "bravo\n"})
	ds, err := app.StartDockSession([]int{coll.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.IngestDrive(ds.ID, drive, driveSerialAt(drive), "DRV", "", "", false, noProgMirror); err != nil {
		t.Fatal(err)
	}
	vol := app.Store.Volumes()[len(app.Store.Volumes())-1]
	verifyMirror(t, app, vol.ID, false)
	res := runInPlace(t, app, coll.ID, vol.ID, nil, drive)
	wantSays(t, res, "a.txt", cannotTell)
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{drive: false})
	moveAside(t, filepath.Join(drive, "a.txt"))
	runInPlace(t, app, coll.ID, vol.ID, nil, drive, "a.txt")
	verifyMirror(t, app, vol.ID, true)
}

// Another drive is at the recorded path. Its files stay, and earn the first drive
// nothing, even where they are the same.
func TestMirrorSettle_SwappedDrive(t *testing.T) {
	for _, known := range []bool{true, false} { // whether the drives can be told apart
		app, coll, two, src, at := changesFixture(t)
		one := app.Store.AddVolume(Volume{Label: "ONE", Kind: "HDD"})
		runInPlace(t, app, coll.ID, two.ID, nil, at, "a.txt", "sub/b.txt") // drive 2: the old a.txt
		if err := os.Rename(at, at+"-two"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(at, 0o755); err != nil {
			t.Fatal(err)
		}
		writeTree(t, src, map[string]string{"a.txt": "alpha v2\n"})
		scanInto(t, app, coll.ID, src)
		runInPlace(t, app, coll.ID, one.ID, nil, at, "a.txt", "sub/b.txt")
		if err := os.Rename(at, at+"-one"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(at+"-two", at); err != nil {
			t.Fatal(err)
		}
		verifyMirror(t, app, one.ID, false)
		if known {
			app.Store.Volume(one.ID).Serial = "SERIAL-ONE"
			prevS, prevP := driveSerialAt, partitionIDAt
			driveSerialAt = func(string) string { return "SERIAL-TWO" }
			partitionIDAt = func(string) string { return "" }
			before, runs := driveFiles(t, at), len(app.Store.BackupSessions(coll.ID))
			_, err := app.BackupChanges(coll.ID, nil, one.ID, BaseVolume, ModeMirror, at, 0, "", noProgMirror)
			driveSerialAt, partitionIDAt = prevS, prevP
			if err == nil || !strings.Contains(err.Error(), "is not ONE") {
				t.Errorf("got %v, want the run refused", err)
			}
			if !reflect.DeepEqual(driveFiles(t, at), before) || len(app.Store.BackupSessions(coll.ID)) != runs {
				t.Error("a refused run changed the drive or the history")
			}
		} else {
			res := runInPlace(t, app, coll.ID, one.ID, nil, at)
			wantSays(t, res, "a.txt")
		}
		wantMirrors(t, app, coll.ID, one.ID, map[string]bool{at: false})
		wantMirrors(t, app, coll.ID, two.ID, map[string]bool{at: true})
	}
}

// twoFolders is an archive of folders A and B backed up in one run, below their labels.
func twoFolders(t *testing.T) (app *App, coll *Collection, vol *Volume, base, dest string) {
	t.Helper()
	app = dockApp(t)
	base, dest = t.TempDir(), t.TempDir()
	writeTree(t, base, map[string]string{"A/x.txt": "A x\n", "B/y.txt": "B y\n"})
	coll = app.Store.AddCollection("Photos")
	scanInto(t, app, coll.ID, filepath.Join(base, "A"))
	scanInto(t, app, coll.ID, filepath.Join(base, "B"))
	vol = app.Store.AddVolume(Volume{Label: "BK-2F", Kind: "HDD"})
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "A/x.txt", "B/y.txt")
	return
}

// A run for one folder of a two-folder mirror finds the files where they are, leaves
// the user's file at the plain path, and copies nothing again. Re-verify fails such a
// mirror whatever it holds, so no run gives the credit back only to lose it again.
func TestMirrorSettle_OneFolderOfATwoFolderMirror(t *testing.T) {
	app, coll, vol, base, dest := twoFolders(t)
	mustWrite(t, filepath.Join(dest, "x.txt"), "the user's own file\n")
	verifyMirror(t, app, vol.ID, false) // only because of the labels
	one := []int{app.Store.FoldersOf(coll.ID)[0].ID}
	for _, folders := range [][]int{one, nil, nil} {
		res := runInPlace(t, app, coll.ID, vol.ID, folders, dest)
		if !res.LabelsOnly || res.Read != 2 || len(res.Differs) != 0 || len(res.Collisions) != 0 {
			t.Errorf("folders %v: %+v", folders, res)
		}
		wantSays(t, res, "still shows its failed check", "more than one folder")
		if strings.Contains(res.Message, "run Back up changes again") {
			t.Errorf("the message gives advice that was just followed: %q", res.Message)
		}
		wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: false})
	}
	writeTree(t, base, map[string]string{"B/new.txt": "new\n"})
	scanInto(t, app, coll.ID, filepath.Join(base, "B"))
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "new.txt")
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: false})
}

// The mirror counts, but the partition at its path is another drive's: nothing is
// copied there, and nothing is credited.
func TestMirrorSettle_SwappedDriveWhileTheMirrorCounts(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	app.Store.Volume(vol.ID).PartitionID = "gpt:one"
	prev := partitionIDAt
	partitionIDAt = func(string) string { return "gpt:two" }
	t.Cleanup(func() { partitionIDAt = prev })
	writeTree(t, src, map[string]string{"new.txt": "new\n"})
	scanInto(t, app, coll.ID, src)
	date, before := lastVerified(app, coll.ID, vol.ID), driveFiles(t, dest)
	if _, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror); err == nil || !strings.Contains(err.Error(), "is not BK-D") {
		t.Errorf("got %v, want the run refused", err)
	}
	if !reflect.DeepEqual(driveFiles(t, dest), before) || !lastVerified(app, coll.ID, vol.ID).Equal(date) {
		t.Error("a refused run changed the drive or the record")
	}
}

// Folder 1, folder 2, folder 1 again: each has its own record, and a run to one says
// nothing about the other.
func TestMirrorSettle_TwoFoldersOnOneDrive(t *testing.T) {
	app, coll, vol, src, p1 := damagedFixture(t)
	p2 := t.TempDir()
	runInPlace(t, app, coll.ID, vol.ID, nil, p2, "a.txt", "sub/b.txt")
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{p1: false, p2: true})
	writeTree(t, src, map[string]string{"c.txt": "new\n"})
	scanInto(t, app, coll.ID, src)
	res := runInPlace(t, app, coll.ID, vol.ID, nil, p1, "c.txt")
	wantSays(t, res, "a.txt", cannotTell)
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{p1: false, p2: true})
	if err := os.WriteFile(filepath.Join(p2, "a.txt"), []byte("alpXa\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	verifyMirror(t, app, vol.ID, false) // each record was read at its own folder
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{p1: false, p2: false})
}

// Folder 2 already holds every file, from a run that stopped. It is credited on its own
// record; folder 1 is still there, so its record and its failed check stay with it.
func TestMirrorSettle_ASecondFolderAlreadyFull(t *testing.T) {
	app, coll, vol, _, p1 := damagedFixture(t)
	p2 := t.TempDir()
	writeTree(t, p2, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	runInPlace(t, app, coll.ID, vol.ID, nil, p2)
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{p1: false, p2: true})
}

// Folder 1 counts and is not read when a run goes to folder 2.
func TestMirrorSettle_ASecondFolderGetsItsOwnRecord(t *testing.T) {
	app, coll, vol, src, p1 := changesFixture(t)
	p2 := t.TempDir()
	runInPlace(t, app, coll.ID, vol.ID, nil, p1, "a.txt", "sub/b.txt")
	writeTree(t, src, map[string]string{"c.txt": "new\n", "d.txt": "in folder 2 from a run that stopped\n"})
	scanInto(t, app, coll.ID, src)
	mustWrite(t, filepath.Join(p2, "d.txt"), "in folder 2 from a run that stopped\n")
	runInPlace(t, app, coll.ID, vol.ID, nil, p2, "c.txt")
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{p1: true, p2: true})
	verifyMirror(t, app, vol.ID, true)
}

// A changed drive letter: the recorded folder is gone and its files are here. They are
// all read, then the record moves. One that differs takes the credit away.
func TestMirrorSettle_TheDriveHasANewPath(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		app, coll, vol, src, old := changesFixture(t)
		runInPlace(t, app, coll.ID, vol.ID, nil, old, "a.txt", "sub/b.txt")
		now := old + "-now"
		if err := os.Rename(old, now); err != nil {
			t.Fatal(err)
		}
		if damaged {
			mustWrite(t, filepath.Join(now, "a.txt"), "alpXa\n")
		}
		writeTree(t, src, map[string]string{"c.txt": "new\n", "d.txt": "new too\n"})
		scanInto(t, app, coll.ID, src)
		res := runInPlace(t, app, coll.ID, vol.ID, nil, now, "c.txt", "d.txt")
		if damaged {
			wantSays(t, res, "a.txt", cannotTell)
			wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{old: false})
			moveAside(t, filepath.Join(now, "a.txt"))
			runInPlace(t, app, coll.ID, vol.ID, nil, now, "a.txt")
		} else if res.Read != 2 {
			t.Errorf("read %d of the 2 files there", res.Read)
		}
		wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{now: true})
		verifyMirror(t, app, vol.ID, true)
	}
}

// The drive is at a new path, and the run goes to a folder on it that is not the
// mirror, though one file is the same. The record of the mirror is not touched.
func TestMirrorSettle_AnotherFolderIsNotTheMirror(t *testing.T) {
	app, coll, vol, src, old := changesFixture(t)
	writeTree(t, src, map[string]string{"e.txt": "echo\n"})
	scanInto(t, app, coll.ID, src)
	runInPlace(t, app, coll.ID, vol.ID, nil, old, "a.txt", "sub/b.txt", "e.txt")
	if err := os.Rename(old, old+"-now"); err != nil {
		t.Fatal(err)
	}
	writeTree(t, src, map[string]string{"c.txt": "new\n"})
	scanInto(t, app, coll.ID, src)
	other := t.TempDir()
	mustWrite(t, filepath.Join(other, "a.txt"), "alpha\n")
	mustWrite(t, filepath.Join(other, "c.txt"), "someone else's\n")
	if res := runInPlace(t, app, coll.ID, vol.ID, nil, other); !reflect.DeepEqual(res.Collisions, []string{"c.txt"}) {
		t.Errorf("collisions %v, want c.txt", res.Collisions)
	}
	moveAside(t, filepath.Join(other, "c.txt"))
	res := runInPlace(t, app, coll.ID, vol.ID, nil, other, "c.txt")
	if res.Dropped != 0 {
		t.Errorf("%d files left the mirror's record", res.Dropped)
	}
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{old: true, other: true})
}

// The mirror counts, and the run itself finds that a recorded file differs: the credit
// goes. The step given brings it back.
func TestMirrorSettle_ARunThatSeesADifferenceTakesTheCredit(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	writeTree(t, src, map[string]string{"a.txt": "alpha v2\n", "new.txt": "new\n"})
	scanInto(t, app, coll.ID, src)
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpXa\n")
	res := runInPlace(t, app, coll.ID, vol.ID, nil, dest, "new.txt")
	wantSays(t, res, "a.txt", cannotTell)
	if len(res.Collisions) != 0 {
		t.Errorf("a differing file is also called a collision: %v", res.Collisions)
	}
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: false})
	moveAside(t, filepath.Join(dest, "a.txt"))
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt")
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: true})
}

// Every recorded file of a failed mirror is read, also one the run does not plan
// because another good copy of it is on the volume.
func TestMirrorSettle_AFileWithAnotherCopyIsReadToo(t *testing.T) {
	app, coll, vol, _, dest := damagedFixture(t)
	c := packageOn(t, app, coll.ID, nil, Copy{VolumeID: vol.ID, Path: "P", VerifyOK: boolPtr(true)})
	refs := pkgFiles(t, app.Store, c)
	if err := app.Store.SetChunkLists(c, refs[1:], nil); err != nil { // only sub/b.txt
		t.Fatal(err)
	}
	runInPlace(t, app, coll.ID, vol.ID, nil, dest)
	moveAside(t, filepath.Join(dest, "a.txt"))
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt")
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: true})
	verifyMirror(t, app, vol.ID, true)
}

// The differing file is gone from the source too. Once moved aside it leaves the
// record, and the good files count.
func TestMirrorSettle_TheSourceIsGone(t *testing.T) {
	app, coll, vol, src, dest := damagedFixture(t)
	if err := os.Remove(filepath.Join(src, "a.txt")); err != nil {
		t.Fatal(err)
	}
	wantSays(t, runInPlace(t, app, coll.ID, vol.ID, nil, dest), "a.txt")
	moveAside(t, filepath.Join(dest, "a.txt"))
	res := runInPlace(t, app, coll.ID, vol.ID, nil, dest)
	wantSays(t, res, "1 file(s) could not be copied", "took them off this mirror's record")
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: true})
	verifyMirror(t, app, vol.ID, true)
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); d.Files != 1 {
		t.Errorf("the lost file is planned %d time(s), want 1: it has no copy", d.Files)
	}
}

// A source that changed after the scan is copied as it is now, and the user is told.
func TestMirrorSettle_AChangedSourceIsSaid(t *testing.T) {
	app, coll, vol, src, dest := damagedFixture(t)
	mustWrite(t, filepath.Join(src, "a.txt"), "ROTTEN\n")
	runInPlace(t, app, coll.ID, vol.ID, nil, dest)
	moveAside(t, filepath.Join(dest, "a.txt"))
	res := runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt")
	wantSays(t, res, "1 file(s) changed in the source after the last scan")
}

// An archive that grew by a folder was backed up one folder at a time, with no labels on
// the drive. A missing file goes back beside the others.
func TestMirrorSettle_GrownArchiveKeepsItsLayout(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	second := t.TempDir()
	writeTree(t, second, map[string]string{"y.txt": "yankee\n", "z.txt": "zulu\n"})
	scanInto(t, app, coll.ID, second)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "y.txt", "z.txt")
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpXa\n")
	moveAside(t, filepath.Join(dest, "z.txt"))
	verifyMirror(t, app, vol.ID, false)
	wantSays(t, runInPlace(t, app, coll.ID, vol.ID, nil, dest, "z.txt"), "a.txt")
	moveAside(t, filepath.Join(dest, "a.txt"))
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt")
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: true})
	verifyMirror(t, app, vol.ID, true)
}

// A first run that stopped recorded nothing. The next one credits what is there, and is
// not refused for the room those files already take.
func TestMirrorSettle_InterruptedFirstRun(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	big := strings.Repeat("x", 1000)
	writeTree(t, src, map[string]string{"big.txt": big})
	scanInto(t, app, coll.ID, src)
	mustWrite(t, filepath.Join(dest, "big.txt"), big)
	keepDiskFree = func(string) (int64, error) { return 100, nil }
	t.Cleanup(func() { keepDiskFree = diskFree })
	res := runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	if len(res.Collisions) != 0 {
		t.Errorf("collisions %v", res.Collisions)
	}
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{dest: true})
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); !d.AlreadyDone {
		t.Errorf("a file found on the drive was not credited: %+v", d)
	}
}

// The record of an adopted folder is another folder's: a run elsewhere leaves it alone.
func TestMirrorSettle_AdoptedFolderRecordIsLeftAlone(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	old := t.TempDir()
	packageOn(t, app, coll.ID, func(c *Chunk) {
		c.Name, c.Mirror, c.Adopted, c.MirrorRoot, c.EncHash = "MIRROR-OLD", true, true, old, ""
	}, Copy{VolumeID: vol.ID, Path: old, VerifyOK: boolPtr(false)})
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	wantMirrors(t, app, coll.ID, vol.ID, map[string]bool{old: false, dest: true})
}

// lastVerified is when the mirror was last fully checked, by its record.
func lastVerified(app *App, collID, volID int) time.Time {
	return *app.mirrorChunkOn(collID, volID).Copies[0].LastVerifiedAt
}

// The drive's file is this file's earlier copy only at the path the record gives it.
func TestMirrorSettle_OwnCopyNeedsItsRecordedPath(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	c := app.mirrorChunkOn(coll.ID, vol.ID)
	refs := pkgFiles(t, app.Store, c)
	for i := range refs {
		if refs[i].RelPath == "a.txt" {
			refs[i].RelPath = "before/a.txt"
		}
	}
	if err := app.Store.SetChunkLists(c, refs, nil); err != nil {
		t.Fatal(err)
	}
	writeTree(t, src, map[string]string{"a.txt": "alpha v2\n"})
	scanInto(t, app, coll.ID, src)
	if res := runInPlace(t, app, coll.ID, vol.ID, nil, dest); !reflect.DeepEqual(res.Collisions, []string{"a.txt"}) {
		t.Errorf("collisions %v, want a.txt", res.Collisions)
	}
}
