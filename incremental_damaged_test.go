//go:build !guionly

package main

// incremental_damaged_test.go — "Back up changes" leaves out only files with a copy
// on the drive that counts (the protection rule, copyStanding). A copy that failed
// its check is planned again. mirror_settle_test.go has the mirror already on the drive.

import (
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

const backupChangesUIAssertions = `
// ============================ assertions ====================================
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
let h=bcPreviewHTML({already_current:true});
ck(h.includes('Already current')&&!h.includes('Warning'),'a current drive says so: '+h);
h=bcPreviewHTML({already_current:true,unchecked:1200});
ck(!h.includes('Already current')&&h.includes('Warning:')&&h.includes('1,200'),'unchecked copies are never called current: '+h);
h=bcPreviewHTML({files:10,bytes:5e9,mode:'mirror',not_counted:9,unchecked:3,free_known:true,fits:false,free_bytes:2e9});
ck(h.includes('9 of these')&&h.includes('leaves a damaged file where it is')&&h.includes('3 file(s) are left out')&&h.includes('May not fit')&&h.includes('up to'),'a mirror run says what it rests on: '+h);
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
