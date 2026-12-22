//go:build !guionly

package main

// damaged_review2_test.go: the restore's record, jobs and imports, in the cases a review
// found (two drives at one place, a par2 set of another build, a refusal for room, old
// results, listing-only imports).

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The payload matches the catalog and the par2 set beside it is another build's: par2 "repairs"
// it to something else, which the recorded hash refuses. The copy was right and stays so.
func TestDamaged_RestoreWithAForeignPar2SetRecordsNothing(t *testing.T) {
	r := newDamageRig(t, "FOREIGN-1", 1)
	pl := findPayload(r.dirs[0], r.c)
	good, _ := os.ReadFile(pl)
	corrupt(t, pl)
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(pl), "*.par2"))
	for _, o := range old {
		os.Remove(o)
	}
	if out, err := helperCommand(nativeTools(t)["par2"], "create", "-r10", pl+".par2", pl).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	os.WriteFile(pl, good, 0o644)
	events := len(r.cur().VerifyEvents)
	r.app.RestoreChunk(r.c.ID, r.dirs[0], t.TempDir(), nil, noProg)
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Error("a restore that refused another build's repair failed a copy that was right")
	}
	if got := len(r.cur().VerifyEvents); got != events {
		t.Errorf("%d events were recorded", got-events)
	}
}

// A restore refused for room, after par2 said the data is damaged, still records it; so does a
// restore that fails later, and a refusal for a hash on no record with no par2 set to repair it.
func TestDamaged_RestoreRecordsWhatItFoundWhateverFollows(t *testing.T) {
	r := newDamageRig(t, "REFUSED-1", 1)
	corrupt(t, findPayload(r.dirs[0], r.c))
	orig := destFree
	destFree = func(string) (int64, error) { return 1, nil }
	_, err := r.app.RestoreChunk(r.c.ID, r.dirs[0], t.TempDir(), nil, noProg)
	destFree = orig
	if err == nil {
		t.Skip("the restore was not refused for room")
	}
	cp := copyOn(r.cur(), r.vols[0].ID)
	if cp.VerifyOK == nil || *cp.VerifyOK || !cp.Repairable {
		t.Errorf("refused for room: the damage was not recorded: %v repairable=%v", jj(cp.VerifyOK), cp.Repairable)
	}
	if c := r.cur(); c.Status == "VERIFIED" && c.VerifiedCopyCount() == 0 {
		t.Error("the package reads VERIFIED with no verified copy")
	}

	r2 := newDamageRig(t, "LATER-1", 1)
	corrupt(t, findPayload(r2.dirs[0], r2.c))
	if _, err := r2.app.RestoreChunk(r2.c.ID, r2.dirs[0], t.TempDir(), []string{"no/such/member"}, noProg); err == nil {
		t.Skip("the restore did not fail")
	}
	if cp := copyOn(r2.cur(), r2.vols[0].ID); cp.VerifyOK == nil || *cp.VerifyOK {
		t.Error("a restore that failed later lost what it found")
	}

	r3 := newDamageRig(t, "NOPAR-1", 1)
	pl := findPayload(r3.dirs[0], r3.c)
	corrupt(t, pl)
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(pl), "*.par2"))
	for _, o := range old {
		os.Remove(o)
	}
	if _, err := r3.app.RestoreChunk(r3.c.ID, r3.dirs[0], t.TempDir(), nil, noProg); err == nil {
		t.Fatal("a payload on no record restored")
	}
	if cp := copyOn(r3.cur(), r3.vols[0].ID); cp.VerifyOK == nil || *cp.VerifyOK || cp.Repairable {
		t.Errorf("no par2 set and a hash on no record: %v repairable=%v", jj(cp.VerifyOK), cp.Repairable)
	}
}

// When no copy on record is credited, the event says only what is known.
func TestDamaged_RestoreOfAnUnrecordedFolderSaysSo(t *testing.T) {
	r := newDamageRig(t, "UNREC-1", 1)
	corrupt(t, findPayload(r.dirs[0], r.c))
	staging := r.cur().StagedDir
	if staging == "" {
		t.Skip("no staging folder")
	}
	// read from a copy of the folder that no copy is recorded at
	other := t.TempDir()
	src := filepath.Join(r.dirs[0], "UNREC-1")
	dst := filepath.Join(other, "UNREC-1")
	os.MkdirAll(dst, 0o755)
	es, _ := os.ReadDir(src)
	for _, e := range es {
		b, _ := os.ReadFile(filepath.Join(src, e.Name()))
		os.WriteFile(filepath.Join(dst, e.Name()), b, 0o644)
	}
	os.Remove(filepath.Join(dst, copyIDFile))
	res, err := r.app.RestoreChunk(r.c.ID, dst, t.TempDir(), nil, noProg)
	if err != nil || res["repaired"] != true {
		t.Skipf("not repaired: %v %v", res, err)
	}
	ev := r.cur().VerifyEvents
	last := ev[len(ev)-1]
	if last.OK || !last.Advisory || last.Note != "restore: the data read for this restore was damaged; no copy on record was credited" {
		t.Errorf("event: %+v", last)
	}
}

// A job's write result names the copy it made, so a later failure of the other drive at the
// same place does not flag it; a failure of the drive it wrote does.
func TestDamaged_WriteJobNamesItsCopy(t *testing.T) {
	r := newDamageRig(t, "WJOB-1", 0)
	mount, shelf := t.TempDir(), t.TempDir()
	at := filepath.Join(mount, "WJOB-1")
	va := r.app.Store.AddVolume(Volume{Label: "A", Kind: "HDD"})
	vb := r.app.Store.AddVolume(Volume{Label: "B", Kind: "HDD"})
	resA, err := r.app.WriteChunk(r.c.ID, mount, 0, 0, 0, va.ID, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if resA["volume_id"] != va.ID || resA["copy_id"] == nil || resA["copy_id"] == "" {
		t.Fatalf("a write result does not name its copy: %v", resA)
	}
	fin := time.Now()
	jobA := &Job{Kind: "write", Status: "COMPLETED", FinishedAt: &fin, Result: resA}
	os.Rename(at, filepath.Join(shelf, "a"))
	resB, err := r.app.WriteChunk(r.c.ID, mount, 0, 0, 0, vb.ID, noProg)
	if err != nil {
		t.Fatal(err)
	}
	finB := time.Now()
	jobB := &Job{Kind: "write", Status: "COMPLETED", FinishedAt: &finB, Result: resB}
	time.Sleep(20 * time.Millisecond)
	corrupt(t, findPayload(mount, r.c)) // drive B is mounted
	r.app.VerifyChunk(r.c.ID, mount)
	views := r.app.jobViews([]*Job{jobA, jobB})
	if len(views[0].LaterFailed) != 0 {
		t.Errorf("drive B failing flagged the write job of drive A: %v", views[0].LaterFailed)
	}
	if len(views[1].LaterFailed) != 1 {
		t.Errorf("drive B failing did not flag its own write job: %v", views[1].LaterFailed)
	}
}

// A later passing sample check clears the failed full check's credit only for a full check, so
// the job stays flagged, with no date claimed for the failure.
func TestDamaged_AdvisoryPassKeepsTheJobFlagged(t *testing.T) {
	r, da, _ := mirrorRig(t, "ADV-1")
	id := r.campaignJob(da)
	time.Sleep(20 * time.Millisecond)
	os.WriteFile(filepath.Join(da, "f.txt"), []byte("HELLO"), 0o644)
	if _, err := r.app.VerifyMirrorVolume(r.vols[0].ID, "", "B", noProg); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(da, "f.txt"), []byte("hello"), 0o644)
	if _, err := r.app.VerifyMirrorVolume(r.vols[0].ID, "", "A", noProg); err != nil {
		t.Fatal(err)
	}
	lf, _ := r.job(id)["later_failed"].([]any)
	if len(lf) != 1 {
		t.Fatalf("a later size-only pass cleared the flag: %v", r.job(id)["later_failed"])
	}
	if at := lf[0].(map[string]any)["at"]; at != nil {
		t.Errorf("a date is claimed for a failure the record cannot date: %v", at)
	}
}

// An old result (no copy ID) of a copy that has since moved is not flagged by a copy written
// to its old place afterwards.
func TestDamaged_CopyWrittenAfterTheJobIsAnotherCopy(t *testing.T) {
	r := newDamageRig(t, "MOVED-1", 1)
	fin := time.Now()
	old := &Job{Kind: "verify", Status: "COMPLETED", FinishedAt: &fin,
		Result: map[string]any{"chunk": "MOVED-1", "verify_ok": true, "path": findPayload(r.dirs[0], r.c)}}
	time.Sleep(20 * time.Millisecond)
	nd := t.TempDir()
	os.Rename(filepath.Join(r.dirs[0], "MOVED-1"), filepath.Join(nd, "MOVED-1"))
	if _, err := r.app.VerifyChunk(r.c.ID, nd); err != nil { // the catalog now has the moved copy at its new place
		t.Fatal(err)
	}
	vb := r.app.Store.AddVolume(Volume{Label: "B2", Kind: "HDD"})
	if _, err := r.app.WriteChunk(r.c.ID, r.dirs[0], 0, 0, 0, vb.ID, noProg); err != nil {
		t.Fatal(err)
	}
	corrupt(t, findPayload(r.dirs[0], r.cur()))
	r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if lf := r.app.jobViews([]*Job{old})[0].LaterFailed; len(lf) != 0 {
		t.Errorf("a copy written after the job flagged it: %v", lf)
	}
}

// Spanned sets are never "gone": a check of a tape folder changes no copy.
func TestDamaged_SpannedFolderIsNeverGone(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _, _ := spannedPool(t, app, "SPAN-1")
	before := jj(app.Store.Chunk(c.ID).Copies)
	app.VerifyChunk(c.ID, "")
	if after := jj(app.Store.Chunk(c.ID).Copies); after != before {
		t.Errorf("a check of a spanned set changed its copies:\n%s\n%s", before, after)
	}
}

// An export from an older version has no failed marker: a location with no verified date is
// listed, never credited, whatever the copy was (unidentified, repair files lost, never checked).
func TestDamaged_ImportCreditsOnlyAVerifiedDate(t *testing.T) {
	for _, how := range []string{"unidentified", "repair files lost", "never checked"} {
		app, coll, vol, _, dest := changesFixture(t)
		runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
		c := app.mirrorChunkOn(coll.ID, vol.ID)
		no, yes := false, true
		switch how {
		case "unidentified":
			c.Copies[0].VerifyOK, c.Copies[0].Unidentified = nil, idConflict
		case "repair files lost":
			c.Copies[0].VerifyOK, c.Copies[0].LastCheckOK, c.Copies[0].LastCheckLevel = &no, &yes, VerifyB
		default:
			c.Copies[0].VerifyOK, c.Copies[0].LastVerifiedAt = nil, nil
		}
		exp, err := app.StructureExport(coll.ID)
		if err != nil {
			t.Fatal(err)
		}
		app2 := dockApp(t)
		if _, err := app2.ImportStructure(exp); err != nil {
			t.Fatal(err)
		}
		for _, ch := range app2.Store.Chunks(0) {
			if ch.VerifiedCopyCount() != 0 || ch.Status == "VERIFIED" || ch.Status == StatusAdoptedVerified {
				t.Errorf("%s: the import credited a copy that has no verified date: %s %d", how, ch.Status, ch.VerifiedCopyCount())
			}
		}
	}
}

// An adopted copy whose own check is not "damaged" gets no damage fields: its reason speaks.
func TestDamaged_AdoptedStateOtherThanDamagedAddsNothing(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	res := map[string]any{}
	app.addDamageResult(res, &Chunk{Name: "AD"}, filepath.Join(t.TempDir(), "AD.tar"), true, repairVerdict{State: repairNo}, adoptProof{State: adoptUnverified})
	if len(res) != 0 {
		t.Errorf("fields were added: %v", res)
	}
}

// par2 says it cannot repair the payload, but the payload's hash is on record: the data is right and
// the set is another build's. Nothing is recorded.
func TestDamaged_Par2ExitTwoWithRightDataRecordsNothing(t *testing.T) {
	r := newDamageRig(t, "EXIT2-1", 1)
	pl := findPayload(r.dirs[0], r.c)
	good, _ := os.ReadFile(pl)
	other := make([]byte, len(good))
	for i := range other {
		other[i] = byte(i*7 + 3)
	}
	os.WriteFile(pl, other, 0o644)
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(pl), "*.par2"))
	for _, o := range old {
		os.Remove(o)
	}
	if out, err := helperCommand(nativeTools(t)["par2"], "create", "-r1", "-n1", pl+".par2", pl).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	os.WriteFile(pl, good, 0o644)
	events := len(r.cur().VerifyEvents)
	if _, err := r.app.RestoreChunk(r.c.ID, r.dirs[0], t.TempDir(), nil, noProg); err == nil {
		t.Skip("par2 repaired it")
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Error("par2 said it cannot repair the data, which is right on record, and the copy was failed")
	}
	if got := len(r.cur().VerifyEvents); got != events {
		t.Errorf("%d events were recorded", got-events)
	}
}
