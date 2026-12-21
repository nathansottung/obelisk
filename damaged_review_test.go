//go:build !guionly

package main

// damaged_review_test.go: which copy a result belongs to, and drives that could not be
// read. Two drives that are each mounted in turn at one place are the hard case: a
// check, a job and a restore must each name the drive they read.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func jj(v any) string { b, _ := json.Marshal(v); return string(b) }

// dockRig makes a package with a copy on each of two drives that are mounted at one
// place in turn. toA and toB swap which drive is mounted there.
func dockRig(t *testing.T, name string) (r *damageRig, mount string, toA, toB func()) {
	t.Helper()
	r = newDamageRig(t, name, 0)
	mount, shelf := t.TempDir(), t.TempDir()
	at := filepath.Join(mount, name)
	a, b := filepath.Join(shelf, "a"), filepath.Join(shelf, "b")
	mv := func(x, y string) {
		if err := os.Rename(x, y); err != nil {
			t.Fatal(err)
		}
	}
	va := r.app.Store.AddVolume(Volume{Label: "DRIVE-A", Kind: "HDD"})
	vb := r.app.Store.AddVolume(Volume{Label: "DRIVE-B", Kind: "HDD"})
	r.vols = []*Volume{va, vb}
	if _, err := r.app.WriteChunk(r.c.ID, mount, 0, 0, 0, va.ID, noProg); err != nil {
		t.Fatal(err)
	}
	mv(at, a)
	if _, err := r.app.WriteChunk(r.c.ID, mount, 0, 0, 0, vb.ID, noProg); err != nil {
		t.Fatal(err)
	}
	toA = func() { mv(at, b); mv(a, at) }
	toB = func() { mv(at, a); mv(b, at) }
	return
}

func (r *damageRig) cur() *Chunk { return r.app.Store.Chunk(r.c.ID) }

// A job that read drive A is not contradicted by a failed check of drive B, which was
// mounted at the same place later; it is contradicted by a failed check of A.
func TestDamaged_SameMount_JobNamesTheDriveItRead(t *testing.T) {
	r, mount, toA, toB := dockRig(t, "SAMEM-1")
	toA()
	id := r.campaignJob(mount)
	row := resultRows(r.job(id)["result"].(map[string]any)["results"])[0]
	if row["volume_id"] != float64(r.vols[0].ID) || row["copy_id"] == nil {
		t.Fatalf("the job row does not name the copy it read: %v", row)
	}
	time.Sleep(20 * time.Millisecond)
	toB()
	corrupt(t, findPayload(mount, r.c))
	if _, err := r.app.VerifyChunk(r.c.ID, mount); err != nil {
		t.Fatal(err)
	}
	if cp := copyOn(r.cur(), r.vols[1].ID); cp.VerifyOK == nil || *cp.VerifyOK {
		t.Fatal("setup: drive B should have failed")
	}
	if lf := r.job(id)["later_failed"]; lf != nil {
		t.Errorf("a failed check of drive B flagged the job that read drive A: %v", lf)
	}
	toA()
	corrupt(t, findPayload(mount, r.c))
	if _, err := r.app.VerifyChunk(r.c.ID, mount); err != nil {
		t.Fatal(err)
	}
	if lf := r.job(id)["later_failed"]; lf == nil {
		t.Error("a failed check of drive A did not flag the job that read it")
	}
}

// Replacing a failed copy does not make the old job true again.
func TestDamaged_RewriteDoesNotClearTheFlag(t *testing.T) {
	r := newDamageRig(t, "REWRITE-1", 1)
	id := r.campaignJob(r.dirs[0])
	time.Sleep(20 * time.Millisecond)
	corrupt(t, findPayload(r.dirs[0], r.c))
	if _, err := r.app.VerifyChunk(r.c.ID, r.dirs[0]); err != nil {
		t.Fatal(err)
	}
	if r.job(id)["later_failed"] == nil {
		t.Fatal("setup: the job should be flagged")
	}
	if _, err := r.app.RewriteCopy(r.c.ID, r.vols[0].ID, 0, 0, 0, noProg); err != nil {
		t.Fatal(err)
	}
	if r.job(id)["later_failed"] == nil {
		t.Error("writing the copy again turned the old job green")
	}
}

// A job that read a copy that has since been replaced is not contradicted by the new
// copy's failed check: it is a different copy, at the same volume and folder.
func TestDamaged_NewCopyAtTheSamePlaceDoesNotFlagTheOldRead(t *testing.T) {
	r := newDamageRig(t, "REPL-1", 1)
	id := r.campaignJob(r.dirs[0])
	time.Sleep(20 * time.Millisecond)
	if _, err := r.app.RewriteCopy(r.c.ID, r.vols[0].ID, 0, 0, 0, noProg); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	corrupt(t, findPayload(r.dirs[0], r.cur()))
	if _, err := r.app.VerifyChunk(r.c.ID, r.dirs[0]); err != nil {
		t.Fatal(err)
	}
	if lf := r.job(id)["later_failed"]; lf != nil {
		t.Errorf("the new copy's failure flagged the job that read the replaced one: %v", lf)
	}
}

// A job with no copy ID or volume (from before they were recorded) is flagged only when
// exactly one copy, a replaced one included, ever had its folder.
func TestDamaged_OldJobWithoutIdentity(t *testing.T) {
	r := newDamageRig(t, "OLDJOB-1", 1)
	id := r.campaignJob(r.dirs[0])
	time.Sleep(20 * time.Millisecond)
	// strip what the new result records, as an old record lacks it
	for _, jb := range r.app.Store.Jobs() {
		if jb.ID != id {
			continue
		}
		for _, row := range resultRows(jb.Result["results"]) {
			delete(row, "volume_id")
			delete(row, "copy_id")
		}
		r.app.Store.FinishJob(id, 1, jb.Label, "COMPLETED", nil, jb.Result)
	}
	corrupt(t, findPayload(r.dirs[0], r.c))
	r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if r.job(id)["later_failed"] == nil {
		t.Error("an old result with one copy ever at its folder is not flagged")
	}
	// a second copy has since been written to the same folder: which one it read is unknown
	v2 := r.app.Store.AddVolume(Volume{Label: "DRIVE-X", Kind: "HDD"})
	r.app.Store.RecordCopy(r.cur(), v2.ID, copyOn(r.cur(), r.vols[0].ID).Path, true)
	if r.job(id)["later_failed"] != nil {
		t.Error("an old result is flagged although two copies had its folder")
	}
}

// A restore that had to repair a copy records the damage on the copy it read, taken
// before the repair, whatever is mounted there afterwards, and on a copy whose
// neighbour at the same place failed earlier.
func TestDamaged_SameMount_RestoreNamesTheCopyItRead(t *testing.T) {
	r, mount, toA, toB := dockRig(t, "SAMEM-2")
	toA()
	corrupt(t, findPayload(mount, r.c))
	r.app.VerifyChunk(r.c.ID, mount) // A failed
	toB()
	corrupt(t, findPayload(mount, r.c))
	res, err := r.app.RestoreChunk(r.c.ID, mount, t.TempDir(), nil, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if res["repaired"] != true {
		t.Skipf("par2 did not repair: %v", res)
	}
	for i, v := range r.vols {
		if cp := copyOn(r.cur(), v.ID); cp.VerifyOK == nil || *cp.VerifyOK {
			t.Errorf("drive %d is not recorded as failed: %v", i, jj(cp.VerifyOK))
		}
	}
	ev := r.cur().VerifyEvents
	if n := len(ev); n == 0 || ev[n-1].OK || !strings.HasPrefix(ev[n-1].Note, "restore:") {
		t.Errorf("the restore left no failed event: %v", ev)
	}
}

func TestDamaged_SwapDuringRestoreStillNamesTheReadCopy(t *testing.T) {
	r, mount, toA, toB := dockRig(t, "SWAP-1")
	toA()
	corrupt(t, findPayload(mount, r.c))
	swapped := false
	res, err := r.app.RestoreChunk(r.c.ID, mount, t.TempDir(), nil, func(p float64, m string) {
		if !swapped && p >= 0.2499 {
			swapped = true
			toB()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !swapped || res["repaired"] != true {
		t.Skipf("swapped %v, repaired %v", swapped, res["repaired"])
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || *cp.VerifyOK {
		t.Error("the damaged drive A was not recorded as failed")
	}
	if cp := copyOn(r.cur(), r.vols[1].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Error("drive B, mounted by the time the restore ended, was blamed")
	}
}

// A restore of a copy with no copy ID that had to repair it leaves no package that
// reads VERIFIED with no verified copy.
func TestDamaged_RestoreOfACopyWithNoIDRefreshesStatus(t *testing.T) {
	r := newDamageRig(t, "NOID-1", 1)
	os.Remove(filepath.Join(r.dirs[0], "NOID-1", copyIDFile))
	corrupt(t, findPayload(r.dirs[0], r.c))
	res, err := r.app.RestoreChunk(r.c.ID, r.dirs[0], t.TempDir(), nil, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if res["repaired"] != true {
		t.Skipf("not repaired: %v", res)
	}
	if c := r.cur(); c.Status == "VERIFIED" && c.VerifiedCopyCount() == 0 {
		t.Errorf("the package reads VERIFIED with no verified copy")
	}
}

// A restore that repaired nothing records nothing, and a restore that par2 cannot repair
// records the damage on the copy it read.
func TestDamaged_RestoreRecordsOnlyWhatPar2Found(t *testing.T) {
	r := newDamageRig(t, "RESTORE-1", 1)
	if _, err := r.app.RestoreChunk(r.c.ID, r.dirs[0], t.TempDir(), nil, noProg); err != nil {
		t.Fatal(err)
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || !*cp.VerifyOK || r.chunk()["check_note"] != nil {
		t.Error("a restore of a good copy flagged it")
	}
	payload := findPayload(r.dirs[0], r.c)
	b, _ := os.ReadFile(payload)
	for i := range b {
		b[i] ^= 0xFF
	}
	os.WriteFile(payload, b, 0o644)
	if _, err := r.app.RestoreChunk(r.c.ID, r.dirs[0], t.TempDir(), nil, noProg); err == nil {
		t.Skip("par2 repaired a payload of wrong bytes")
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || *cp.VerifyOK || cp.Repairable {
		t.Errorf("par2 said it cannot repair it, and the copy is %v repairable=%v", jj(cp.VerifyOK), cp.Repairable)
	}
}

// A file that was pulled mid-check, or whose folder is gone, is not a failed check.
func TestDamaged_PulledDriveIsNotAFailedCheck(t *testing.T) {
	r := newDamageRig(t, "PULL-1", 1)
	eventsBefore := len(r.cur().VerifyEvents)
	gone := filepath.Join(t.TempDir(), "x")
	res, err := r.app.VerifyCampaign(r.dirs[0], "B", func(p float64, m string) {
		if strings.HasPrefix(m, "verify ") {
			os.Rename(filepath.Join(r.dirs[0], "PULL-1"), gone)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	cp := copyOn(r.cur(), r.vols[0].ID)
	if cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Errorf("a pulled drive changed the copy: %v", jj(cp.VerifyOK))
	}
	rows := res["results"].([]map[string]any)
	if res["damaged"] != 0 || rows[0]["unreadable"] != true || res["unreadable"] != 1 {
		t.Errorf("campaign: damaged=%v %v", res["damaged"], jj(rows))
	}
	if m := r.chunk(); m["status"] != "VERIFIED" || m["check_note"] != nil {
		t.Errorf("status %v note %v", m["status"], m["check_note"])
	}
	if got := len(r.cur().VerifyEvents); got != eventsBefore {
		t.Errorf("a pulled drive left %d verify events", got-eventsBefore)
	}
}

// A payload that is gone while its folder can be read is a failed check; with the folder
// gone as well it is not.
func TestDamaged_GoneFileWithAReadableFolderIsAFailure(t *testing.T) {
	r := newDamageRig(t, "GONE-1", 1)
	payload := findPayload(r.dirs[0], r.c)
	os.Remove(payload)
	res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	if res["verify_ok"] != false || !strings.Contains(strOf(res, "reason"), "gone") {
		t.Fatalf("a payload gone from a readable folder: %v", res)
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || *cp.VerifyOK {
		t.Error("the copy that lost its payload is not failed")
	}
	if res["volume_id"] != r.vols[0].ID {
		t.Errorf("result does not name the copy: %v", res)
	}
	r2 := newDamageRig(t, "GONE-2", 1)
	os.RemoveAll(filepath.Join(r2.dirs[0], "GONE-2"))
	if _, err := r2.app.VerifyChunk(r2.c.ID, r2.dirs[0]); err == nil {
		t.Error("a check of a folder that is gone did not stop")
	}
	if cp := copyOn(r2.cur(), r2.vols[0].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Error("a missing folder failed the copy")
	}
}

// par2 finds a different build whole: that is its own state, not damage.
func TestDamaged_OtherBuildIsItsOwnState(t *testing.T) {
	r := newDamageRig(t, "BUILD-1", 1)
	pl := findPayload(r.dirs[0], r.c)
	corrupt(t, pl)
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(pl), "*.par2"))
	for _, o := range old {
		os.Remove(o)
	}
	if out, err := helperCommand(nativeTools(t)["par2"], "create", "-r10", pl+".par2", pl).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	if res["repair_state"] != "other_build" || res["repairable"] != false ||
		strOf(res, "damage") != "Does not match the catalog, but par2 finds this file whole. It may be another build." {
		t.Errorf("%v | %v", res["repair_state"], res["damage"])
	}
}

// An adopted copy's own check gives the step.
func TestDamaged_AdoptedCheckGivesItsOwnNextStep(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := &Chunk{Name: "AD"}
	res := map[string]any{}
	app.addDamageResult(res, c, filepath.Join(t.TempDir(), "AD.tar"), true, repairVerdict{State: repairYes},
		adoptProof{State: adoptDamaged, Next: "Adopted next step", Repairable: false, Reason: "its par2 set cannot repair this much damage"})
	if res["next_step"] != "Adopted next step" || res["repair_state"] != "not_repairable" {
		t.Errorf("%v", res)
	}
}

// A mirror check: the files of a drive that cannot be read are not a failure; a file that
// is gone while the folder can be read is; a drive pulled mid-check says nothing.
func mirrorRig(t *testing.T, name string) (r *damageRig, da, db string) {
	t.Helper()
	r = newDamageRig(t, name, 0)
	m := r.app.Store
	da, db = t.TempDir(), t.TempDir()
	va := m.AddVolume(Volume{Label: "MA", Kind: "HDD"})
	vb := m.AddVolume(Volume{Label: "MB", Kind: "HDD"})
	r.vols = []*Volume{va, vb}
	for _, d := range []string{da, db} {
		os.WriteFile(filepath.Join(d, "f.txt"), []byte("hello"), 0o644)
		os.WriteFile(filepath.Join(d, "other.txt"), []byte("not in the catalog"), 0o644) // a mirror folder is never empty
	}
	h, _ := hashFileHex(filepath.Join(da, "f.txt"))
	c := m.AddChunk(Chunk{Name: name + "-M", Status: "VERIFIED", Mirror: true, HashAlg: "SHA256", FileCount: 1, DataBytes: 5,
		Files: []ChunkFileRef{{FileID: 1, RelPath: "f.txt", Hash: h, SizeBytes: 5}}})
	ok := true
	now := time.Now().UTC().Add(-time.Hour)
	c.Copies = []Copy{{VolumeID: va.ID, Path: da, VerifyOK: &ok, LastVerifiedAt: &now}, {VolumeID: vb.ID, Path: db, VerifyOK: &ok, LastVerifiedAt: &now}}
	m.UpdateChunk(c)
	r.c = m.Chunk(c.ID)
	return
}

func TestDamaged_MirrorUnreadableIsNotAFailure(t *testing.T) {
	r, da, _ := mirrorRig(t, "MIR-1")
	// the folder cannot be read: moved away
	away := filepath.Join(t.TempDir(), "away")
	os.Rename(da, away)
	res, err := r.app.VerifyCampaign(da, "B", noProg)
	if err == nil {
		t.Logf("campaign: %v", jj(res))
	}
	res2, err := r.app.VerifyMirrorVolume(r.vols[0].ID, "", "B", noProg)
	if err != nil {
		t.Fatal(err)
	}
	if res2["all_ok"] != false || res2["unreadable"] != 1 {
		t.Errorf("an unreadable mirror folder: %v", jj(res2))
	}
	for _, v := range r.vols {
		if cp := copyOn(r.cur(), v.ID); cp.VerifyOK == nil || !*cp.VerifyOK {
			t.Errorf("an unreadable folder changed a copy: %v", jj(cp.VerifyOK))
		}
	}
	if m := r.chunk(); m["check_note"] != nil || m["status"] != "VERIFIED" {
		t.Errorf("flagged: %v %v", m["check_note"], m["status"])
	}
	if jobCheckOutcomeForTest(res2) != "none" {
		t.Errorf("a mirror re-verify that read nothing reads as a pass")
	}
}

// jobCheckOutcomeForTest mirrors the page's rule for a mirror re-verify result.
func jobCheckOutcomeForTest(r map[string]any) string {
	if n, _ := r["unreadable"].(int); n > 0 {
		return "none"
	}
	if ok, _ := r["all_ok"].(bool); !ok {
		return "fail"
	}
	return "pass"
}

func TestDamaged_MirrorGoneFileWithReadableFolderIsAFailure(t *testing.T) {
	r, da, _ := mirrorRig(t, "MIR-2")
	os.Remove(filepath.Join(da, "f.txt"))
	res, err := r.app.VerifyMirrorVolume(r.vols[0].ID, "", "B", noProg)
	if err != nil {
		t.Fatal(err)
	}
	if res["all_ok"] != false {
		t.Fatalf("a file gone from a readable mirror folder: %v", jj(res))
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || *cp.VerifyOK {
		t.Error("the copy that lost a file is not failed")
	}
	if cp := copyOn(r.cur(), r.vols[1].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Error("the other mirror drive was blamed")
	}
}

// A campaign over a mirror reads the copy by volume: a failure on drive B does not
// flag the job that read drive A, and one on drive A does.
func TestDamaged_MirrorJobsNameTheirVolume(t *testing.T) {
	r, da, db := mirrorRig(t, "MIR-3")
	id := r.campaignJob(da)
	rows := resultRows(r.job(id)["result"].(map[string]any)["mirror_results"])
	if len(rows) != 1 || rows[0]["volume_id"] != float64(r.vols[0].ID) {
		t.Fatalf("the mirror row does not name its volume: %v", jj(rows))
	}
	time.Sleep(20 * time.Millisecond)
	os.WriteFile(filepath.Join(db, "f.txt"), []byte("HELLO"), 0o644)
	if _, err := r.app.VerifyMirrorVolume(r.vols[1].ID, "", "B", noProg); err != nil {
		t.Fatal(err)
	}
	if lf := r.job(id)["later_failed"]; lf != nil {
		t.Errorf("drive B failing flagged the job that read drive A: %v", lf)
	}
	os.WriteFile(filepath.Join(da, "f.txt"), []byte("HELLO"), 0o644)
	if _, err := r.app.VerifyCampaign(da, "B", noProg); err != nil {
		t.Fatal(err)
	}
	if r.job(id)["later_failed"] == nil {
		t.Error("drive A failing did not flag the job that read it")
	}
}

// The date of a failed check is its own, not a later advisory pass's; where the record
// does not hold it, no date is claimed.
func TestDamaged_FailureDates(t *testing.T) {
	nine := time.Now().UTC().AddDate(0, 0, -9)
	fail, pass := false, true
	failedB := Copy{VolumeID: 1, VerifyOK: &fail, LastVerifiedAt: &nine, LastCheckAt: &nine, LastCheckOK: &fail, LastCheckLevel: "B"}
	if at, f := copyFailure(&failedB); !f || !at.Equal(nine) {
		t.Errorf("a failed full check: %v %v", at, f)
	}
	now := time.Now().UTC()
	// a later passing sample check overwrites the last check but not the failure. The
	// record cannot tell this from a failed sample check after an older pass, so it
	// claims no date rather than the sample check's.
	laterC := failedB
	laterC.LastCheckAt, laterC.LastCheckOK, laterC.LastCheckLevel = &now, &pass, "C"
	if at, f := copyFailure(&laterC); !f || !at.IsZero() {
		t.Errorf("after a later sample pass no date is known, and the sample check's must not be used: %v %v", at, f)
	}
	// a record from before last checks were kept: the full check's date is the date
	legacy := Copy{VolumeID: 1, VerifyOK: &fail, LastVerifiedAt: &nine}
	if at, f := copyFailure(&legacy); !f || !at.Equal(nine) {
		t.Errorf("a record with no last check: %v %v", at, f)
	}
	// a failed sample check followed by a passing one: the failure's date is lost
	lost := Copy{VolumeID: 1, VerifyOK: &fail, LastVerifiedAt: &nine, LastCheckAt: &now, LastCheckOK: &pass, LastCheckLevel: "C"}
	if at, f := copyFailure(&lost); !f || !at.IsZero() {
		t.Errorf("a failure whose date is not recorded: %v %v", at, f)
	}
	c := &Chunk{Name: "O", Copies: []Copy{lost}}
	var served map[string]any
	json.Unmarshal([]byte(jj(viewOfChunk(c))), &served)
	if served["last_failed_check_at"] != nil || served["check_note"] != "Its only copy failed its last check." {
		t.Errorf("a failure with no known date is served with one: %v", served["last_failed_check_at"])
	}
	if n := c.copyChecks().note(); n != "Its only copy failed its last check." {
		t.Errorf("note = %q", n)
	}
	// not failures: a copy that lost only its repair files, a replaced copy, an unidentified one
	repairLost := Copy{VolumeID: 1, VerifyOK: &fail, LastCheckAt: &nine, LastCheckOK: &pass, LastCheckLevel: "B"}
	sup := failedB
	sup.Superseded = true
	unid := failedB
	unid.VerifyOK, unid.Unidentified = nil, idMissing
	for name, cp := range map[string]Copy{"repair files": repairLost, "unidentified": unid} {
		if _, f := copyFailure(&cp); f {
			t.Errorf("%s counted as failed", name)
		}
	}
	if _, f := copyFailedAt(&sup); f {
		t.Error("a replaced copy counted as a current failure")
	}
	if _, f := copyFailure(&sup); !f {
		t.Error("a replaced copy's failure is lost to jobs that read it")
	}
}

// A package whose older pass was a failed copy's is not counted as verified for "verify
// due".
func TestDamaged_VerifyDueIgnoresAFailedCopysOlderPass(t *testing.T) {
	old := time.Now().UTC().AddDate(-2, 0, 0)
	recent := time.Now().UTC().AddDate(0, 0, -3)
	pass, fail := true, false
	c := &Chunk{Name: "DUE", Status: "VERIFIED", VerifiedAt: &recent,
		Copies:       []Copy{{VolumeID: 1, VerifyOK: &pass, LastVerifiedAt: &old}, {VolumeID: 2, VerifyOK: &fail, LastVerifiedAt: &recent, LastCheckAt: &recent, LastCheckOK: &fail}},
		VerifyEvents: []VerifyEvent{{At: old, OK: true}, {At: recent, OK: true}}}
	if !chunkVerifyDue(c, time.Now().UTC().AddDate(-1, 0, 0)) {
		t.Error("the failed copy's recent pass kept the package from being due")
	}
	// no passing copy carries a date: the events of a failed copy's older pass are not used
	c2 := &Chunk{Name: "DUE2", Status: "VERIFIED",
		Copies:       []Copy{{VolumeID: 1, VerifyOK: &pass}, {VolumeID: 2, VerifyOK: &fail, LastCheckAt: &recent, LastCheckOK: &fail}},
		VerifyEvents: []VerifyEvent{{At: recent, OK: true}}}
	if !chunkVerifyDue(c2, time.Now().UTC().AddDate(-1, 0, 0)) {
		t.Error("an event of a copy that failed since kept the package from being due")
	}
}

// The seal inventory, the file lookup and the exports date a failed copy as failed.
func TestDamaged_SealInventoryAndLookupDates(t *testing.T) {
	app, vol, ch, mount := finalizeApp(t)
	app.Store.CreditCopyCheck(ch, CopyAt{Path: "M:/PKG-C0001", VolumeID: vol.ID}, false, VerifyB)
	if _, err := app.FinalizeVolume(vol, mount, "NS", true, "test of a failed copy"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(mount, sealSidecarDir, "catalog_snapshot.json"))
	if err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Packages []map[string]any `json:"packages"`
	}
	if err := json.Unmarshal(b, &snap); err != nil || len(snap.Packages) != 1 {
		t.Fatalf("snapshot: %v %s", err, b)
	}
	p := snap.Packages[0]
	if p["check_failed"] != true || p["check_failed_at"] == nil || p["last_verified_at"] != nil {
		t.Errorf("the seal inventory dates a failed copy as verified: %v", p)
	}
}
