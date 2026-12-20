//go:build !guionly

package main

// incremental_damaged_test.go — "Back up changes" leaves out only files with a copy
// on the drive that counts (the protection rule, copyStanding). A copy that failed
// its check is planned again, and what is on the drive is kept, never replaced
// silently.

import (
	"os"
	"path/filepath"
	"reflect"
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

// packageOn records a package holding every file of the archive, with the given
// copies on the volume.
func packageOn(t *testing.T, app *App, collID int, change func(*Chunk), copies ...Copy) *Chunk {
	t.Helper()
	var refs []ChunkFileRef
	for _, f := range testFiles(t, app.Store.FilesOf(collID)) {
		refs = append(refs, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
	}
	ch := Chunk{CollectionID: collID, Name: "PKG-0001", Status: "WRITTEN", HashAlg: "SHA256", EncHash: "e1",
		Files: refs, FileCount: len(refs), Copies: copies}
	if change != nil {
		change(&ch)
	}
	return app.Store.AddChunk(ch)
}

func boolPtr(v bool) *bool { return &v }

func runChanges(t *testing.T, app *App, collID, volID int, dest, scope string) *BackupChangesResult {
	t.Helper()
	res, err := app.BackupChanges(collID, nil, volID, BaseVolume, ModeMirror, dest, 0, scope, noProgMirror)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func deltaPreview(t *testing.T, app *App, collID, volID int, base, dest string) *BackupDelta {
	t.Helper()
	d, err := app.BackupDeltaPreview(collID, nil, volID, base, "", dest, "")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func failMirrorCheck(t *testing.T, app *App, volID int) {
	t.Helper()
	r, err := app.VerifyMirrorVolume(volID, "", VerifyB, noProgMirror)
	if err != nil {
		t.Fatal(err)
	}
	if r["all_ok"] != false {
		t.Fatalf("setup: the check did not find the damage: %v", r)
	}
}

// Which package copies on the drive leave their files out of the run.
func TestBackupChanges_WhichPackageCopiesCount(t *testing.T) {
	span := func(status string) []Segment {
		return []Segment{{Index: 1, VolumeID: 1, Status: "VERIFIED"}, {Index: 2, VolumeID: 1, Status: status}}
	}
	spanned := func(c *Chunk) { c.Spanned = true }
	for _, tc := range []struct {
		name    string
		copies  []Copy
		change  func(*Chunk)
		planned int
	}{
		{"good", []Copy{{VerifyOK: boolPtr(true)}}, nil, 0},
		{"failed its check", []Copy{{VerifyOK: boolPtr(false)}}, nil, 2},
		{"failed, repairable", []Copy{{VerifyOK: boolPtr(false), Repairable: true}}, nil, 2},
		{"one failed, one good", []Copy{{VerifyOK: boolPtr(false)}, {VerifyOK: boolPtr(true)}}, nil, 0},
		{"replaced", []Copy{{VerifyOK: boolPtr(true), Superseded: true}}, nil, 2},
		{"in conflict", []Copy{{CopyID: "x", Unidentified: idConflict}}, nil, 2},
		{"folder holds another copy's ID", []Copy{{CopyID: "x", Unidentified: idMismatch}}, nil, 2},
		{"ID file missing", []Copy{{CopyID: "x", Unidentified: idMissing}}, nil, 2},
		{"may have been overwritten", []Copy{{}}, nil, 2},
		{"written before copy IDs", []Copy{{Unidentified: idNone}}, nil, 0},
		{"conflict settled, not checked since", []Copy{{CopyID: "x", Unidentified: idUnchecked}}, nil, 0},
		{"written before copy IDs, last look failed", []Copy{{Unidentified: idNone, LastCheckOK: boolPtr(false)}}, nil, 2},
		{"package failed", []Copy{{VerifyOK: boolPtr(true)}}, func(c *Chunk) { c.Status = "FAILED" }, 2},
		{"good tape set", []Copy{{VerifyOK: boolPtr(true), Segments: span("VERIFIED")}}, spanned, 0},
		{"tape set failed", []Copy{{VerifyOK: boolPtr(false), Segments: span("VERIFIED")}}, spanned, 2},
		{"tape set with an unverified tape", []Copy{{VerifyOK: boolPtr(true), Segments: span("WRITTEN")}}, spanned, 2},
		{"replaced tape set", []Copy{{VerifyOK: boolPtr(true), Superseded: true, Segments: span("VERIFIED")}}, spanned, 2},
		{"tape set from before copy IDs", []Copy{{Unidentified: idNone, Segments: span("VERIFIED")}}, spanned, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, coll, vol, _, dest := changesFixture(t)
			for i := range tc.copies {
				tc.copies[i].VolumeID, tc.copies[i].Path = vol.ID, filepath.Join(dest, "PKG-0001")
				for j := range tc.copies[i].Segments {
					tc.copies[i].Segments[j].VolumeID = vol.ID
				}
			}
			packageOn(t, app, coll.ID, tc.change, tc.copies...)
			if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); d.Files != tc.planned || d.AlreadyDone != (tc.planned == 0) {
				t.Errorf("the preview plans %d file(s) (already current: %v), want %d", d.Files, d.AlreadyDone, tc.planned)
			}
			if res := runChanges(t, app, coll.ID, vol.ID, dest, ""); res.Files != tc.planned {
				t.Errorf("the run copied %d file(s), want %d", res.Files, tc.planned)
			}
		})
	}
}

// On tape or disc, a file whose package copy failed goes in a new package under a
// new name: the damaged one is not touched.
func TestBackupChanges_DamagedPackagePlannedUnderANewName(t *testing.T) {
	app, coll, _, _, _ := changesFixture(t)
	tape := app.Store.AddVolume(Volume{Label: "T-1", Kind: "TAPE"})
	old := packageOn(t, app, coll.ID, nil, Copy{VolumeID: tape.ID, Path: "T:/PKG-0001", VerifyOK: boolPtr(false)})
	res, err := app.BackupChanges(coll.ID, nil, tape.ID, BaseVolume, "", "", 0, "", noProgMirror)
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 2 || len(res.Planned) != 1 || res.Planned[0] == old.Name {
		t.Errorf("planned %v with %d file(s); want one new package with both files", res.Planned, res.Files)
	}
}

// A mirrored file that failed its check is written again. The damaged one is kept as
// an earlier version, the good ones are read and left alone, and the drive's copy
// counts again only then.
func TestBackupChanges_DamagedMirrorFileWrittenAgain(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	runChanges(t, app, coll.ID, vol.ID, dest, "")
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpXa\n")
	failMirrorCheck(t, app, vol.ID)
	good, _ := os.Stat(filepath.Join(dest, "sub", "b.txt"))

	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); d.AlreadyDone || d.Files == 0 {
		t.Fatalf("the preview calls a drive with a damaged file current: %+v", d)
	}
	res := runChanges(t, app, coll.ID, vol.ID, dest, "")
	if got := mustRead(t, filepath.Join(dest, "a.txt")); got != "alpha\n" {
		t.Fatalf("the damaged file was not written again: %q (%+v)", got, res)
	}
	if got := mustRead(t, filepath.Join(keptRunDir(t, dest), "a.txt")); got != "alpXa\n" {
		t.Errorf("the damaged file was not kept: %q", got)
	}
	if now, _ := os.Stat(filepath.Join(dest, "sub", "b.txt")); !os.SameFile(good, now) || res.Files != 1 {
		t.Errorf("a good file was written again: %d file(s) copied, want 1", res.Files)
	}
	if n := app.mirrorChunkOn(coll.ID, vol.ID).VerifiedCopyCount(); n != 1 {
		t.Error("the repaired mirror does not count as a copy")
	}
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); !d.AlreadyDone {
		t.Errorf("the repaired drive is not current: %+v", d)
	}
}

// A run that did not look at the damaged file never gives the mirror its credit back.
func TestBackupChanges_PartialRunLeavesAFailedMirrorFailed(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	runChanges(t, app, coll.ID, vol.ID, dest, "")
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpXa\n")
	failMirrorCheck(t, app, vol.ID)
	writeTree(t, src, map[string]string{"sub/new.txt": "new\n"})
	scanInto(t, app, coll.ID, src)

	runChanges(t, app, coll.ID, vol.ID, dest, filepath.ToSlash(filepath.Join(src, "sub")))
	if got := mustRead(t, filepath.Join(dest, "sub", "new.txt")); got != "new\n" {
		t.Errorf("the new file was not copied: %q", got)
	}
	if n := app.mirrorChunkOn(coll.ID, vol.ID).VerifiedCopyCount(); n != 0 {
		t.Fatal("a run over one folder gave a mirror with a damaged file its credit back")
	}
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); d.Files != 3 {
		t.Errorf("the preview plans %d file(s), want all 3 until the mirror counts again", d.Files)
	}
	runChanges(t, app, coll.ID, vol.ID, dest, "")
	if n := app.mirrorChunkOn(coll.ID, vol.ID).VerifiedCopyCount(); n != 1 {
		t.Error("a full run did not settle the mirror")
	}
}

// In a failed mirror, another file's good copy at a path is still never replaced.
func TestBackupChanges_FailedMirrorStillRefusesAnotherFilesPath(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	runChanges(t, app, coll.ID, vol.ID, dest, "")
	mustWrite(t, filepath.Join(dest, "a.txt"), "bravo\n") // what the record says sub/b.txt holds
	failMirrorCheck(t, app, vol.ID)
	res := runChanges(t, app, coll.ID, vol.ID, dest, "")
	if !reflect.DeepEqual(res.Collisions, []string{"a.txt"}) {
		t.Errorf("collisions %v, want a.txt", res.Collisions)
	}
	assertFileBytes(t, filepath.Join(dest, "a.txt"), "bravo\n")
	if n := app.mirrorChunkOn(coll.ID, vol.ID).VerifiedCopyCount(); n != 0 {
		t.Error("the mirror counts again with a.txt not backed up")
	}
}

// Only the folder a failed mirror is recorded in holds its damaged files. A file at
// the same path in another folder is someone else's and is left alone.
func TestBackupChanges_FailedMirrorElsewhereDoesNotReplace(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	runChanges(t, app, coll.ID, vol.ID, dest, "")
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpXa\n")
	failMirrorCheck(t, app, vol.ID)
	other := t.TempDir()
	mustWrite(t, filepath.Join(other, "a.txt"), "someone else's\n")
	res := runChanges(t, app, coll.ID, vol.ID, other, "")
	if !reflect.DeepEqual(res.Collisions, []string{"a.txt"}) {
		t.Errorf("collisions %v, want a.txt", res.Collisions)
	}
	assertFileBytes(t, filepath.Join(other, "a.txt"), "someone else's\n")
	if n := app.mirrorChunkOn(coll.ID, vol.ID).VerifiedCopyCount(); n != 0 {
		t.Error("the mirror counts again with a.txt not backed up")
	}
}

// A run that stopped before it was recorded left good files on the drive. The next
// run finds them, credits them and does not copy them again.
func TestBackupChanges_InterruptedRunIsPickedUp(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpha\n")
	before, _ := os.Stat(filepath.Join(dest, "a.txt"))
	res := runChanges(t, app, coll.ID, vol.ID, dest, "")
	after, _ := os.Stat(filepath.Join(dest, "a.txt"))
	if len(res.Collisions) != 0 || res.Files != 1 || !os.SameFile(before, after) {
		t.Errorf("copied %d, collisions %v; want sub/b.txt copied and a.txt left alone", res.Files, res.Collisions)
	}
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); !d.AlreadyDone {
		t.Errorf("the file found on the drive was not credited: %+v", d)
	}
}

// A record of one adopted folder is not the drive's mirror: a run never adds its
// files to it, so a failed one cannot keep them from counting.
func TestBackupChanges_AdoptedFolderRecordIsLeftAlone(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	old := t.TempDir()
	adopted := packageOn(t, app, coll.ID, func(c *Chunk) {
		c.Name, c.Mirror, c.Adopted, c.MirrorRoot, c.EncHash = "MIRROR-OLD", true, true, old, ""
	}, Copy{VolumeID: vol.ID, Path: old, VerifyOK: boolPtr(false)})
	runChanges(t, app, coll.ID, vol.ID, dest, "")
	if adopted = app.Store.Chunk(adopted.ID); adopted.VerifiedCopyCount() != 0 || adopted.Copies[0].Path != old {
		t.Errorf("the adopted folder's record changed: %+v", adopted.Copies)
	}
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); !d.AlreadyDone {
		t.Errorf("the new copies do not count: %+v", d)
	}
}

// The preview says which files rest on copies not checked yet, and which are planned
// because their copy on the drive no longer counts; the run says it too.
func TestBackupChanges_SaysWhatItRestsOn(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	c := packageOn(t, app, coll.ID, nil, Copy{VolumeID: vol.ID, Path: filepath.Join(dest, "PKG-0001"), Unidentified: idNone})
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); d.Unchecked != 2 || d.NotCounted != 0 {
		t.Errorf("unchecked %d, not counted %d; want 2 and 0", d.Unchecked, d.NotCounted)
	}
	if res := runChanges(t, app, coll.ID, vol.ID, dest, ""); res.Unchecked != 2 ||
		strings.Contains(res.Message, "Already current") || !strings.Contains(res.Message, "not confirmed") {
		t.Errorf("the run hides that it left out files on unchecked copies: %d, %q", res.Unchecked, res.Message)
	}
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseProtection, dest); d.Files != 2 || d.UncheckedPlanned != 2 {
		t.Errorf("protection: %d planned, %d on unchecked copies; want 2 and 2", d.Files, d.UncheckedPlanned)
	}
	if d := deltaPreview(t, app, coll.ID, 0, BaseVolume, dest); d.Files != 2 || d.Unchecked != 0 || d.NotCounted != 0 {
		t.Errorf("a volume not registered yet holds nothing: %+v", d)
	}
	c.Copies[0].Unidentified, c.Copies[0].VerifyOK = "", boolPtr(false)
	app.Store.UpdateChunk(c)
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); d.Unchecked != 0 || d.NotCounted != 2 {
		t.Errorf("unchecked %d, not counted %d; want 0 and 2", d.Unchecked, d.NotCounted)
	}
}

// Files a failed mirror already holds take no new room, so one bad file on a nearly
// full drive does not stop the repair.
func TestBackupChanges_FailedMirrorFitsOnANearlyFullDrive(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	writeTree(t, src, map[string]string{"big.txt": strings.Repeat("x", 1000)})
	scanInto(t, app, coll.ID, src)
	runChanges(t, app, coll.ID, vol.ID, dest, "")
	mustWrite(t, filepath.Join(dest, "a.txt"), "alpXa\n")
	failMirrorCheck(t, app, vol.ID)
	keepDiskFree = func(string) (int64, error) { return 100, nil }
	t.Cleanup(func() { keepDiskFree = diskFree })
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, dest); d.RecheckFiles != 3 || d.RecheckBytes != d.Bytes || d.NotCounted != 3 {
		t.Errorf("the preview does not say the files are already there to re-read: %+v", d)
	}
	if d := deltaPreview(t, app, coll.ID, vol.ID, BaseVolume, t.TempDir()); d.RecheckFiles != 0 {
		t.Errorf("another folder is said to hold them: %+v", d)
	}
	res := runChanges(t, app, coll.ID, vol.ID, dest, "")
	if !reflect.DeepEqual(res.Damaged, []string{"a.txt"}) || !strings.Contains(res.Message, "a.txt") || !strings.Contains(res.Message, mirrorPreviousDir) {
		t.Errorf("the run does not say what was damaged and where it went: %v %q", res.Damaged, res.Message)
	}
}

const backupChangesUIAssertions = `
// ============================ assertions ====================================
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
let h=bcPreviewHTML({already_current:true});
ck(h.includes('Already current')&&!h.includes('Warning'),'a current drive says so: '+h);
h=bcPreviewHTML({already_current:true,unchecked:1200});
ck(!h.includes('Already current')&&h.includes('Warning:')&&h.includes('1,200'),'unchecked copies are never called current: '+h);
h=bcPreviewHTML({files:10,bytes:5e9,mode:'mirror',not_counted:9,recheck_files:8,recheck_bytes:4e9,unchecked:3,free_known:true,fits:true,free_bytes:2e9});
ck(h.includes('9 of these')&&h.includes('_obelisk-previous')&&h.includes('reads 8 of them')&&h.includes('3 file(s) are left out')&&h.includes('at least'),'a mirror run says what it rests on: '+h);
h=bcPreviewHTML({files:2,bytes:1,mode:'package',not_counted:2});
ck(h.includes('new packages'),'a package run says the old copy stays: '+h);
h=jobArtifact({kind:'incremental',status:'COMPLETED',result:{message:'Warning: <b> was damaged'}});
ck(h.includes('Warning: &lt;b&gt; was damaged'),'the job row shows the message, escaped: '+h);
if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
console.log('PASS');process.exit(0);
`

// The dialog and the Jobs row, run from the real ui/index.html.
func TestBackupChangesUI_SaysWhatItRestsOn(t *testing.T) {
	runUIHarness(t, "backup_changes_ui_harness.js", backupChangesUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so ui/index.html's Back up changes preview was NOT executed here.")
}
