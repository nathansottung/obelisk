//go:build !guionly

package main

// mirror_failed_test.go — a copy that failed its check does not count as holding its
// files, and "back up changes" onto a mirror that failed reads it, leaves every file on
// the drive where it is, and lets the mirror count again only when all of it is right.

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// changesFixture is an archive of two scanned files, a drive, and an empty folder on it.
func changesFixture(t *testing.T) (app *App, coll *Collection, vol *Volume, src, dest string) {
	t.Helper()
	app = dockApp(t)
	src, dest = t.TempDir(), t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	coll = app.Store.AddCollection("Photos")
	scanInto(t, app, coll.ID, src)
	vol = app.Store.AddVolume(Volume{Label: "BK-D", Kind: "HDD"})
	return app, coll, vol, src, dest
}

// damagedFixture is changesFixture backed up once, then a.txt damaged on the drive and
// the mirror failed by a full check.
func damagedFixture(t *testing.T) (app *App, coll *Collection, vol *Volume, src, dest string) {
	t.Helper()
	app, coll, vol, src, dest = changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpXa\n")
	verifyMirror(t, app, vol.ID, false)
	return app, coll, vol, src, dest
}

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

// runInPlace backs up changes and fails the test if a file already there moved or
// changed, or if the run added anything but the files named.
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

// wantCounts checks whether the archive's one mirror on the volume counts as a copy.
func wantCounts(t *testing.T, app *App, collID, volID int, want bool) {
	t.Helper()
	c := app.mirrorChunkOn(collID, volID)
	if c == nil {
		t.Fatal("no mirror on record")
	}
	if got := c.VerifiedCopyCount() > 0; got != want {
		t.Errorf("the mirror counts: %v, want %v", got, want)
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

const (
	stepMoveOut    = "move it out of this folder, then run Back up changes again"
	stepNewFolder  = "Use Mirror backup to put this archive in a new folder"
	stepSameFolder = "Mirror this archive to the same folder"
	stepMirror     = "use Mirror backup to mirror the whole archive to this folder"
)

// The bug: a copy that failed its check still kept its files out of the next backup.
func TestFailedCopy_DoesNotHoldItsFiles(t *testing.T) {
	yes, no := true, false
	set := []Segment{{Index: 1, Status: "VERIFIED"}, {Index: 2, Status: "VERIFIED"}}
	for _, tc := range []struct {
		name    string
		kind    string
		change  func(*Chunk)
		copies  []Copy
		planned int
	}{
		{"good package", "HDD", nil, []Copy{{VerifyOK: &yes}}, 0},
		{"damaged package", "HDD", nil, []Copy{{VerifyOK: &no}}, 2},
		{"one damaged copy, one good", "HDD", nil, []Copy{{VerifyOK: &no}, {VerifyOK: &yes}}, 0},
		{"failed package", "HDD", func(c *Chunk) { c.Status = "FAILED" }, []Copy{{VerifyOK: &yes}}, 2},
		{"not checked yet", "HDD", nil, []Copy{{Unidentified: idNone}}, 0},
		{"good tape set", "TAPE", func(c *Chunk) { c.Spanned = true }, []Copy{{VerifyOK: &yes, Segments: set}}, 0},
		{"damaged tape set", "TAPE", func(c *Chunk) { c.Spanned = true }, []Copy{{VerifyOK: &no, Segments: set}}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, coll, _, _, dest := changesFixture(t)
			vol := app.Store.AddVolume(Volume{Label: "V", Kind: tc.kind})
			c := Chunk{CollectionID: coll.ID, Name: "PKG-0001", Status: "WRITTEN", HashAlg: "SHA256", EncHash: "e1"}
			for _, f := range testFiles(t, app.Store.FilesOf(coll.ID)) {
				c.Files = append(c.Files, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
			}
			for _, cp := range tc.copies {
				cp.VolumeID, cp.Path = vol.ID, filepath.Join(dest, "PKG-0001")
				c.Copies = append(c.Copies, cp)
			}
			if tc.change != nil {
				tc.change(&c)
			}
			app.Store.AddChunk(c)
			d, err := app.BackupDeltaPreview(coll.ID, nil, vol.ID, BaseVolume, "", dest, "")
			if err != nil || d.Files != tc.planned || d.AlreadyDone != (tc.planned == 0) {
				t.Errorf("the preview: %+v, %v; want %d file(s)", d, err, tc.planned)
			}
			res, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, "", dest, 0, "", noProgMirror)
			if err != nil || res.Files != tc.planned {
				t.Errorf("the run: %+v, %v; want %d file(s)", res, err, tc.planned)
			}
			for _, name := range res.Planned {
				if name == "PKG-0001" {
					t.Error("the new package has the damaged one's name")
				}
			}
		})
	}
}

// The mirror: the damaged file is named and left, and nothing counts until the step the
// message gives is done. The right file is not copied again.
func TestFailedMirror_CountsAgainAfterAFullRead(t *testing.T) {
	app, coll, vol, src, dest := damagedFixture(t)
	for range 2 { // the same until the user acts
		res := runInPlace(t, app, coll.ID, vol.ID, nil, dest)
		wantSays(t, res, "differ from the record or cannot be read", "a.txt", "does not count as a copy", stepMoveOut)
		wantCounts(t, app, coll.ID, vol.ID, false)
	}
	// A new file is copied, and is no reason to count the rest.
	writeTree(t, src, map[string]string{"c.txt": "new\n"})
	scanInto(t, app, coll.ID, src)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "c.txt")
	wantCounts(t, app, coll.ID, vol.ID, false)

	moveAside(t, filepath.Join(dest, "a.txt"))
	if res := runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt"); res.Files != 1 || strings.Contains(res.Message, "Warning") {
		t.Errorf("after the step: %+v", res)
	}
	wantCounts(t, app, coll.ID, vol.ID, true)
	verifyMirror(t, app, vol.ID, true)
	if d, err := app.BackupDeltaPreview(coll.ID, nil, vol.ID, BaseVolume, "", dest, ""); err != nil || !d.AlreadyDone {
		t.Errorf("not current after the step: %+v %v", d, err)
	}
}

// A file damaged on the drive and put right by the user counts after a read alone.
func TestFailedMirror_NothingToCopy(t *testing.T) {
	app, coll, vol, _, dest := damagedFixture(t)
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpha\n")
	if res := runInPlace(t, app, coll.ID, vol.ID, nil, dest); res.Files != 0 {
		t.Errorf("%+v", res)
	}
	wantCounts(t, app, coll.ID, vol.ID, true)
}

// A version the archive has now replaces Obelisk's own earlier copy as always, the
// earlier one is kept, and a run over part of the mirror does not settle the rest.
func TestFailedMirror_NewerVersionIsCopied(t *testing.T) {
	app, coll, vol, src, dest := damagedFixture(t)
	writeTree(t, src, map[string]string{"sub/b.txt": "bravo v2\n"})
	scanInto(t, app, coll.ID, src)
	res, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
	if err != nil || res.Files != 1 || len(res.KeptOwn) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	assertFileBytes(t, filepath.Join(dest, "sub", "b.txt"), "bravo v2\n")
	assertFileBytes(t, filepath.Join(dest, "a.txt"), "alpXa\n")
	wantCounts(t, app, coll.ID, vol.ID, false)
}

// The file is gone from the source too: the second step the message gives works.
func TestFailedMirror_SourceGone(t *testing.T) {
	app, coll, vol, src, dest := damagedFixture(t)
	if err := os.Remove(filepath.Join(src, "a.txt")); err != nil {
		t.Fatal(err)
	}
	moveAside(t, filepath.Join(dest, "a.txt"))
	wantSays(t, runInPlace(t, app, coll.ID, vol.ID, nil, dest), "could not be copied", stepMirror)
	wantCounts(t, app, coll.ID, vol.ID, false)
	if _, err := app.MirrorToVolume(coll.ID, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
		t.Fatal(err)
	}
	wantCounts(t, app, coll.ID, vol.ID, true)
	if mirroredRel(t, app, coll.ID, vol.ID, "a.txt") {
		t.Error("the lost file is still credited")
	}
}

// Two archives in one folder: the second's good copy is at the first's path.
func TestFailedMirror_TwoArchivesInOneFolder(t *testing.T) {
	app, one, vol, _, dest := changesFixture(t)
	src2 := t.TempDir()
	writeTree(t, src2, map[string]string{"a.txt": "the second archive's\n"})
	two := app.Store.AddCollection("Two")
	scanInto(t, app, two.ID, src2)
	runInPlace(t, app, one.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	// Put there outside Obelisk, then found in place: nothing tells the first's record.
	mustWrite(t, filepath.Join(dest, "a.txt"), "the second archive's\n")
	if _, err := app.MirrorToVolume(two.ID, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
		t.Fatal(err)
	}
	verifyMirror(t, app, vol.ID, false)
	wantSays(t, runInPlace(t, app, one.ID, vol.ID, nil, dest), "a.txt", stepNewFolder)
	wantCounts(t, app, one.ID, vol.ID, false)
	wantCounts(t, app, two.ID, vol.ID, true)
	if _, err := app.MirrorToVolume(one.ID, nil, t.TempDir(), vol.ID, 0, "", noProgMirror); err != nil {
		t.Fatal(err)
	}
	wantCounts(t, app, one.ID, vol.ID, true)
	verifyMirror(t, app, vol.ID, true)
}

// Both archives' mirrors have failed, each for another file. The file at the first's
// path is still the second's, and may be its only copy: nobody is told to move it out.
func TestFailedMirror_TheOtherBackupFailedToo(t *testing.T) {
	app, one, vol, _, dest := changesFixture(t)
	src2 := t.TempDir()
	writeTree(t, src2, map[string]string{"a.txt": "the second archive's\n", "q.txt": "quebec\n"})
	two := app.Store.AddCollection("Two")
	scanInto(t, app, two.ID, src2)
	runInPlace(t, app, one.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	if _, err := app.MirrorToVolume(two.ID, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dest, "q.txt"), "quebXc\n")
	mustWrite(t, filepath.Join(dest, "sub", "b.txt"), "braXo\n")
	verifyMirror(t, app, vol.ID, false)
	wantCounts(t, app, one.ID, vol.ID, false)
	wantCounts(t, app, two.ID, vol.ID, false)
	res := runInPlace(t, app, one.ID, vol.ID, nil, dest)
	wantSays(t, res, "a.txt", stepNewFolder)
	if strings.Contains(res.Message, "move it out") || strings.Contains(res.Message, "to the same folder") {
		t.Errorf("the step would take the other backup's file away: %q", res.Message)
	}
}

// Two files of the archive share a path. The step may need a second run, says so, and
// then works.
func TestBackUpChanges_SharedPathStep(t *testing.T) {
	app := dockApp(t)
	coll := app.Store.AddCollection("Photos")
	a, b := filepath.Join(t.TempDir(), "Photos"), filepath.Join(t.TempDir(), "photos")
	writeTree(t, a, map[string]string{"x.jpg": "FIRST"})
	writeTree(t, b, map[string]string{"x.jpg": "SECOND"})
	scanInto(t, app, coll.ID, a)
	scanInto(t, app, coll.ID, b)
	vol, dest := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD"}), t.TempDir()
	wantSays(t, runInPlace(t, app, coll.ID, vol.ID, nil, dest), "Rename one of the files that share a path", "may take a second run")
	if err := os.Rename(filepath.Join(b, "x.jpg"), filepath.Join(b, "y.jpg")); err != nil {
		t.Fatal(err)
	}
	scanInto(t, app, coll.ID, b)
	var res *BackupChangesResult
	for range 2 {
		var err error
		if res, err = app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(res.Message, "Warning") {
		t.Errorf("after the rename and two runs: %q", res.Message)
	}
}

// A file deleted from the source before it was ever copied: running again does not
// bring it back, and the message says so.
func TestBackUpChanges_DeletedSourceFile(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	if err := os.Remove(filepath.Join(src, "a.txt")); err != nil {
		t.Fatal(err)
	}
	wantSays(t, runInPlace(t, app, coll.ID, vol.ID, nil, dest, "sub/b.txt"), "then run Back up changes again", "deleted from the source cannot be copied")
}

// An adopted drive: the good file is under another name, and the user's own edit is at
// the path the record gives.
func TestFailedMirror_AdoptedDrive(t *testing.T) {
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
	vols := app.Store.Volumes()
	vol := vols[len(vols)-1]
	verifyMirror(t, app, vol.ID, false)
	wantSays(t, runInPlace(t, app, coll.ID, vol.ID, nil, drive), "a.txt", stepMoveOut)
	wantCounts(t, app, coll.ID, vol.ID, false)
}

// Another drive is at the path: its older copy stays.
func TestFailedMirror_SwappedDrive(t *testing.T) {
	app, coll, two, src, at := changesFixture(t)
	one := app.Store.AddVolume(Volume{Label: "ONE", Kind: "HDD"})
	rename := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	runInPlace(t, app, coll.ID, two.ID, nil, at, "a.txt", "sub/b.txt")
	rename(at, at+"-two")
	if err := os.Mkdir(at, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTree(t, src, map[string]string{"a.txt": "alpha v2\n"})
	scanInto(t, app, coll.ID, src)
	runInPlace(t, app, coll.ID, one.ID, nil, at, "a.txt", "sub/b.txt")
	rename(at, at+"-one")
	rename(at+"-two", at)
	verifyMirror(t, app, one.ID, false)
	wantSays(t, runInPlace(t, app, coll.ID, one.ID, nil, at), "a.txt")
	wantCounts(t, app, coll.ID, one.ID, false)
	wantCounts(t, app, coll.ID, two.ID, true)
}

// A run for one folder of a two-folder mirror finds the files below their labels, and
// leaves the user's own file at the plain path.
func TestFailedMirror_OneFolderOfTwo(t *testing.T) {
	app := dockApp(t)
	base, dest := t.TempDir(), t.TempDir()
	writeTree(t, base, map[string]string{"A/x.txt": "A x\n", "B/y.txt": "B y\n"})
	coll := app.Store.AddCollection("Photos")
	scanInto(t, app, coll.ID, filepath.Join(base, "A"))
	scanInto(t, app, coll.ID, filepath.Join(base, "B"))
	vol := app.Store.AddVolume(Volume{Label: "BK-2F", Kind: "HDD"})
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "A/x.txt", "B/y.txt")
	mustWrite(t, filepath.Join(dest, "x.txt"), "the user's own file\n")
	verifyMirror(t, app, vol.ID, false)
	one := []int{app.Store.FoldersOf(coll.ID)[0].ID}
	runInPlace(t, app, coll.ID, vol.ID, one, dest)
	wantCounts(t, app, coll.ID, vol.ID, true) // every file was read

	// One missing: it goes back where it was, though the other folder needs nothing.
	verifyMirror(t, app, vol.ID, false)
	moveAside(t, filepath.Join(dest, "B", "y.txt"))
	runInPlace(t, app, coll.ID, vol.ID, one, dest)
	wantCounts(t, app, coll.ID, vol.ID, false)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "B/y.txt")
	wantCounts(t, app, coll.ID, vol.ID, true)
}

// The record of an adopted folder that failed is not settled by a run elsewhere.
func TestFailedMirror_AdoptedFolderRecordIsLeftAlone(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	no, old := false, t.TempDir()
	c := Chunk{CollectionID: coll.ID, Name: "MIRROR-OLD", Status: "WRITTEN", Mirror: true, Adopted: true, MirrorRoot: old, HashAlg: "SHA256",
		Copies: []Copy{{VolumeID: vol.ID, Path: old, VerifyOK: &no}}}
	for _, f := range testFiles(t, app.Store.FilesOf(coll.ID)) {
		c.Files = append(c.Files, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
	}
	adopted := app.Store.AddChunk(c)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	wantCounts(t, app, coll.ID, vol.ID, true)
	if n := app.Store.Chunk(adopted.ID).VerifiedCopyCount(); n != 0 {
		t.Error("the adopted folder's failed record counts")
	}
}

// A file found in place that the drive does not confirm is not right: it stays on the
// record, and the mirror counts only once it is confirmed.
func TestFailedMirror_UnconfirmedFileDoesNotCount(t *testing.T) {
	app, coll, vol, _, dest := damagedFixture(t)
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpha\n")
	on := true
	calls := failPublishFlushUnder(t, dest, &on)
	res := runInPlace(t, app, coll.ID, vol.ID, nil, dest)
	if *calls == 0 || res.Failed != 2 {
		t.Errorf("%d flushes, %d failed; want both files failed", *calls, res.Failed)
	}
	wantSays(t, res, "could not be copied or confirmed", stepMirror)
	wantCounts(t, app, coll.ID, vol.ID, false)
	if !mirroredRel(t, app, coll.ID, vol.ID, "a.txt") {
		t.Error("the file left the record")
	}
	on = false
	if _, err := app.MirrorToVolume(coll.ID, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
		t.Fatal(err)
	}
	wantCounts(t, app, coll.ID, vol.ID, true)
}

// A missing file copied back but not confirmed: the rest does not count either.
func TestFailedMirror_UnconfirmedNewCopyDoesNotCount(t *testing.T) {
	app, coll, vol, _, dest := damagedFixture(t)
	moveAside(t, filepath.Join(dest, "a.txt"))
	on := true
	failPublishFlushUnder(t, filepath.Join(dest), &on)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt")
	wantCounts(t, app, coll.ID, vol.ID, false)
	on = false
	runInPlace(t, app, coll.ID, vol.ID, nil, dest)
	wantCounts(t, app, coll.ID, vol.ID, true)
	verifyMirror(t, app, vol.ID, true)
}

// The space a run needs does not include files that are already there, and a run that
// does not fit copies nothing.
func TestFailedMirror_SpaceIsForWhatIsCopied(t *testing.T) {
	app, coll, vol, src, dest := damagedFixture(t)
	keepDiskFree = func(string) (int64, error) { return 3, nil }
	t.Cleanup(func() { keepDiskFree = diskFree })
	runInPlace(t, app, coll.ID, vol.ID, nil, dest)
	writeTree(t, src, map[string]string{"c.txt": "new and too big\n"})
	scanInto(t, app, coll.ID, src)
	before := driveFiles(t, dest)
	if _, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror); err == nil || !strings.Contains(err.Error(), "destination too small") {
		t.Errorf("got %v, want the run refused", err)
	}
	if after := driveFiles(t, dest); len(after) != len(before) {
		t.Errorf("a refused run changed the drive: %v", after)
	}
	wantCounts(t, app, coll.ID, vol.ID, false)
}

// The Jobs row shows the message once, with file names as text, although the job's
// label ends with it too.
func TestJobsUI_BackUpChangesMessage(t *testing.T) {
	if !strings.Contains(uiScript(t), "esc(jobLabel(j))}</a>${jobArtifact(j)}") {
		t.Error("the Jobs row does not use jobLabel")
	}
	runUIHarness(t, "incremental-message.mjs", `
const m='Backed up 0 file(s) to X. Warning: 1 file(s) there differ: <img src=x> $&.';
const j={id:1,status:'COMPLETED',kind:'incremental',label:'Back up changes: A → X — '+m,result:{message:m}};
const h=esc(jobLabel(j))+jobArtifact(j);
if(h.split('Backed up 0').length!==2||!h.includes('Back up changes: A → X')||!h.includes('Warning:</b>')||h.includes('<img')){console.error(h);process.exit(1)}
console.log('PASS');
`, "node is not installed")
}

// The job itself: its label ends with exactly the message in its result, which is what
// the Jobs row takes off.
func TestBackUpChanges_LabelEndsWithTheMessage(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	var said string
	res, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", func(_ float64, s string) { said = s })
	if err != nil || said != res.Message || said == "" {
		t.Errorf("the job says %q, its result %q, %v", said, res.Message, err)
	}
}

// When a mirror to the same folder is advised: never with a file that cannot be read,
// and never when another backup has the file on record.
func TestBackUpChanges_BlockedByAnotherFile(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	writeTree(t, src, map[string]string{"c.txt": "charlie\n"})
	scanInto(t, app, coll.ID, src)
	mustWrite(t, filepath.Join(dest, "c.txt"), "the user's own\n")
	wantSays(t, runInPlace(t, app, coll.ID, vol.ID, nil, dest), "c.txt", stepSameFolder)

	src2 := t.TempDir()
	writeTree(t, src2, map[string]string{"c.txt": "the user's own\n", "q.txt": "quebec\n"})
	two := app.Store.AddCollection("Two")
	scanInto(t, app, two.ID, src2)
	if _, err := app.MirrorToVolume(two.ID, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
		t.Fatal(err)
	}
	wantSays(t, runInPlace(t, app, coll.ID, vol.ID, nil, dest), stepNewFolder)
	mustWrite(t, filepath.Join(dest, "q.txt"), "quebXc\n")
	verifyMirror(t, app, vol.ID, false)
	wantCounts(t, app, two.ID, vol.ID, false)
	wantSays(t, runInPlace(t, app, coll.ID, vol.ID, nil, dest), stepNewFolder)

	// Not a readable file: the mirror could not keep it.
	moveAside(t, filepath.Join(dest, "c.txt"))
	if err := os.Mkdir(filepath.Join(dest, "c.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantSays(t, runInPlace(t, app, coll.ID, vol.ID, nil, dest), stepMoveOut)
}

// A failed mirror at one folder, and a run to another: every file is copied there, and
// the mirror counts there. The damaged one is not touched.
func TestFailedMirror_RunToAnotherFolder(t *testing.T) {
	app, coll, vol, _, dest := damagedFixture(t)
	other := t.TempDir()
	runInPlace(t, app, coll.ID, vol.ID, nil, other, "a.txt", "sub/b.txt")
	wantCounts(t, app, coll.ID, vol.ID, true)
	verifyMirror(t, app, vol.ID, true) // read at the new folder
	assertFileBytes(t, filepath.Join(dest, "a.txt"), "alpXa\n")
}

// A file there that is already the archive's newer version is credited, not called
// different from the record.
func TestFailedMirror_NewerVersionIsAlreadyThere(t *testing.T) {
	app, coll, vol, src, dest := damagedFixture(t)
	writeTree(t, src, map[string]string{"a.txt": "alpha v2\n"})
	scanInto(t, app, coll.ID, src)
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpha v2\n")
	if res := runInPlace(t, app, coll.ID, vol.ID, nil, dest); strings.Contains(res.Message, "Warning") {
		t.Errorf("%q", res.Message)
	}
	wantCounts(t, app, coll.ID, vol.ID, true)
	verifyMirror(t, app, vol.ID, true)
}
