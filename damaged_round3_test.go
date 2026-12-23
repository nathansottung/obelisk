//go:build !guionly

package main

// damaged_round3_test.go: a check changes nothing for a package whose payload is not there;
// sidecars and copy IDs that cannot be read are not checked; imported placeholders can be
// checked; a drive error is retried after a wait and any other error then is not checked.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// recordOf is everything a check could change about a package.
func recordOf(r *damageRig) string {
	c := r.cur()
	return jj(c.Copies) + "|" + c.Status + "|" + itoa(len(c.VerifyEvents)) + "|" + jj(c.VerifiedAt) + "|" + jj(c.VerifyOK) + "|" + itoa(c.VerifiedCopyCount())
}

// Verify medium on a package whose payload is not there gives the plain error and changes
// nothing, however it is called, and on a drive whose serial is known too.
func TestDamaged_PayloadNotThereChangesNothing(t *testing.T) {
	was := driveSerialAt
	defer func() { driveSerialAt = was }()
	for _, variant := range []string{"folder emptied", "payload deleted"} {
		for _, given := range []bool{false, true} {
			driveSerialAt = was
			r := newDamageRig(t, "NOTHERE-1", 1)
			driveSerialAt = func(string) string { return "SER1" } // after the rig has written
			r.vols[0].Serial = "SER1"
			r.app.Store.UpdateVolume(r.vols[0])
			d := filepath.Join(r.dirs[0], "NOTHERE-1")
			if variant == "folder emptied" {
				es, _ := os.ReadDir(d)
				for _, e := range es {
					os.RemoveAll(filepath.Join(d, e.Name()))
				}
			} else {
				os.Remove(findPayload(r.dirs[0], r.c))
			}
			before := recordOf(r)
			mount := ""
			if given {
				mount = r.dirs[0]
			}
			res, err := r.app.VerifyChunk(r.c.ID, mount)
			if err == nil || !strings.Contains(err.Error(), "not found") {
				t.Errorf("%s (mount given %v): not the plain error: %v %v", variant, given, res, err)
			}
			if after := recordOf(r); after != before {
				t.Errorf("%s (mount given %v): the record changed:\n%s\n%s", variant, given, before, after)
			}
		}
	}
}

// In Verify a medium, a folder named after a package with no payload in it is a row that
// says so, counts as not checked, stops the "all fine" count, and records nothing.
func TestDamaged_CampaignFolderWithNoDataFile(t *testing.T) {
	r := newDamageRig(t, "NODATA-1", 1)
	c2 := builtTestChunk(t, r.app, "NODATA-2")
	if _, err := r.app.WriteChunk(c2.ID, r.dirs[0], 0, 0, 0, r.vols[0].ID, noProg); err != nil {
		t.Fatal(err)
	}
	os.Remove(findPayload(r.dirs[0], r.c))
	before := recordOf(r)
	camp, err := r.app.VerifyCampaign(r.dirs[0], "B", noProg)
	if err != nil {
		t.Fatal(err)
	}
	var row map[string]any
	for _, x := range camp["results"].([]map[string]any) {
		if x["chunk"] == "NODATA-1" {
			row = x
		}
	}
	if row == nil || row["skipped"] != "Its data file is not on this drive, so it was not checked" || row["ok"] != false {
		t.Fatalf("no row for the folder with no data file: %v", jj(camp["results"]))
	}
	if camp["checked"] != 2 || camp["skipped"] != 1 || camp["ok"] != 1 || camp["damaged"] != 0 {
		t.Errorf("counts: %v", jj(camp))
	}
	if after := recordOf(r); after != before {
		t.Errorf("the record changed:\n%s\n%s", before, after)
	}
}

// A sidecar that is locked, refused or on a drive that went away means not checked. Only a
// not-found with the root still answering is a missing sidecar.
func TestDamaged_SidecarThatCannotBeReadIsNotChecked(t *testing.T) {
	defer func() { readFault = nil }()
	for _, kase := range []string{"refused", "drive went away"} {
		r := newDamageRig(t, "SIDE-1", 1)
		side := filepath.Join(r.dirs[0], "SIDE-1", "RESTORE.txt")
		away := filepath.Join(t.TempDir(), "away")
		readFault = func(p string) error {
			if p != side {
				return nil
			}
			if kase == "refused" {
				return fs.ErrPermission
			}
			os.Rename(r.dirs[0], away) // the drive goes away as the sidecar is read
			return fs.ErrNotExist
		}
		before := recordOf(r)
		if res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0]); err == nil {
			t.Errorf("%s: Verify medium credited or failed it: %v", kase, res)
		}
		if after := recordOf(r); after != before {
			t.Errorf("%s: the record changed:\n%s\n%s", kase, before, after)
		}
		if kase == "drive went away" {
			os.Rename(away, r.dirs[0])
		}
		camp, err := r.app.VerifyCampaign(r.dirs[0], "B", noProg)
		if err != nil {
			t.Fatal(err)
		}
		if rows := camp["results"].([]map[string]any); rows[0]["unreadable"] != true || camp["damaged"] != 0 {
			t.Errorf("%s: campaign: %v", kase, jj(camp))
		}
		if after := recordOf(r); after != before {
			t.Errorf("%s: the campaign changed the record:\n%s\n%s", kase, before, after)
		}
	}
	// a sidecar that is not there, with the folder and the drive answering, is missing
	readFault = nil
	r := newDamageRig(t, "SIDE-2", 1)
	os.Remove(filepath.Join(r.dirs[0], "SIDE-2", "RESTORE.txt"))
	res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if err != nil || res["verify_ok"] != false {
		t.Errorf("a missing sidecar: %v %v", res, err)
	}
}

// A sidecar or a COPY-ID.txt replaced by a folder is not "not checked" for ever: a sidecar that
// is a folder does not match the build (a failed check); an ID file that is a folder is no ID,
// like one whose content is not an ID.
func TestDamaged_FolderWhereASidecarOrIDFileWas(t *testing.T) {
	r := newDamageRig(t, "FOLDER-1", 1)
	side := filepath.Join(r.dirs[0], "FOLDER-1", "RESTORE.txt")
	os.Remove(side)
	if err := os.Mkdir(side, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	ev := r.cur().VerifyEvents
	if err != nil || res["verify_ok"] != false || res["credited"] != 1 || !strings.Contains(ev[len(ev)-1].Note, "does not match the build") {
		t.Errorf("a folder where a sidecar was: %v %v", jj(res), err)
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || *cp.VerifyOK {
		t.Error("a broken copy keeps its credit")
	}
	camp, err := r.app.VerifyCampaign(r.dirs[0], "B", noProg)
	if err != nil {
		t.Fatal(err)
	}
	if row := camp["results"].([]map[string]any)[0]; row["unreadable"] == true || row["ok"] != false {
		t.Errorf("campaign: %v", jj(row))
	}

	r2 := newDamageRig(t, "FOLDER-2", 1)
	idp := filepath.Join(r2.dirs[0], "FOLDER-2", copyIDFile)
	os.Remove(idp)
	if err := os.Mkdir(idp, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, state, rerr := readCopyIDErr(filepath.Dir(idp)); state != idUnreadable || rerr != nil {
		t.Errorf("a folder where the ID file was: state %q error %v", state, rerr)
	}
	res2, err := r2.app.VerifyChunk(r2.c.ID, r2.dirs[0])
	if err != nil {
		t.Fatalf("Verify medium stopped: %v", err)
	}
	if cp := copyOn(r2.cur(), r2.vols[0].ID); cp.VerifyOK != nil && *cp.VerifyOK || res2["credited"] != 0 {
		t.Errorf("an ID file that is a folder earned credit: %v", jj(res2))
	}
}

// After one file has failed twice with a drive error, later files of the same check are read
// once, with no wait and no retry. The wait is capped.
func TestDamaged_DriveErrorIsWaitedOutOncePerCheck(t *testing.T) {
	defer func() { readFault, sleepFn = nil, time.Sleep }()
	waitWas, capWas := driveRetryWait, driveWaitCap
	defer func() { driveRetryWait, driveWaitCap = waitWas, capWas }()
	root := t.TempDir()
	var files []ChunkFileRef
	for i := 0; i < 6; i++ {
		name := string(rune('a'+i)) + ".txt"
		os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644)
		files = append(files, ChunkFileRef{RelPath: name, SizeBytes: 1, Hash: strings.Repeat("0", 64)})
	}
	reads, sleeps := 0, []time.Duration{}
	readFault = func(string) error { reads++; return sampleDriveErr }
	sleepFn = func(d time.Duration) { sleeps = append(sleeps, d) }
	driveRetryWait = 2 * time.Second
	m := checkMirror(files, root, "B")
	if m.ReadErrors != 6 || m.Bad != 6 {
		t.Errorf("every file should fail as a drive error: %+v", m)
	}
	if len(sleeps) != 1 || sleeps[0] != 2*time.Second {
		t.Errorf("waited %v: want one wait of the full time for the first file", sleeps)
	}
	if reads != 2+5 {
		t.Errorf("%d reads: want 2 for the first file and 1 for each of the other 5", reads)
	}
	// the wait is capped
	reads, sleeps = 0, nil
	driveRetryWait, driveWaitCap = time.Hour, 10*time.Second
	checkMirror(files[:1], root, "B")
	if len(sleeps) != 1 || sleeps[0] != 10*time.Second {
		t.Errorf("the wait was %v, want it capped at 10s", sleeps)
	}
	// a file that recovers on the retry does not make the drive "dying"
	reads, sleeps = 0, nil
	driveRetryWait = time.Second
	calls := 0
	readFault = func(string) error {
		calls++
		if calls == 1 {
			return sampleDriveErr
		}
		return nil
	}
	checkMirror(files[:3], root, "B")
	if len(sleeps) != 1 {
		t.Errorf("a drive that recovered was waited on %d times", len(sleeps))
	}
}

// A drive error that is followed by another kind of error is not checked; a drive error is
// retried after a wait.
func TestDamaged_DriveErrorWaitsAndThenAnyOtherErrorIsNotChecked(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "x"), []byte("x"), 0o644)
	n := 0
	o := decideCheck(checkMeet{File: filepath.Join(d, "f"), Root: d, GoneOK: true, Read: func() (bool, error) {
		n++
		if n == 1 {
			return false, sampleDriveErr
		}
		return false, fs.ErrNotExist
	}})
	if !o.NotChecked() {
		t.Errorf("a drive error then not found: %+v", o)
	}
	o = decideCheck(checkMeet{File: filepath.Join(d, "f"), Root: d, Read: func() (bool, error) {
		n++
		if n%2 == 1 {
			return false, sampleDriveErr
		}
		return false, errors.New("something else")
	}})
	if !o.NotChecked() {
		t.Errorf("a drive error then another error: %+v", o)
	}
	was := driveRetryWait
	defer func() { driveRetryWait = was }()
	driveRetryWait = 60 * time.Millisecond
	start := time.Now()
	calls := 0
	decideCheck(checkMeet{File: filepath.Join(d, "f"), Root: d, Read: func() (bool, error) {
		calls++
		return false, sampleDriveErr
	}})
	if time.Since(start) < 60*time.Millisecond || calls != 2 {
		t.Errorf("the retry did not wait: %v, %d reads", time.Since(start), calls)
	}
}

// When the result of a check cannot be saved, the result says so.
func TestDamaged_ResultSaysWhenItCouldNotBeSaved(t *testing.T) {
	r := newDamageRig(t, "SAVE-1", 1)
	r.app.Store.failSave = func() error { return errors.New("disk full (injected)") }
	res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	r.app.Store.failSave = nil
	if err != nil {
		t.Fatal(err)
	}
	if msg, _ := res["message"].(string); !strings.Contains(msg, "could not be saved") {
		t.Errorf("the result does not say it was not saved: %v", jj(res))
	}
}

// A mirror record imported without credit can be checked from a mount, and a full pass credits
// it. Records of single folders on the volume are left out of a check at a mount, and the
// result says how many.
func TestDamaged_ImportedPlaceholderCanBeChecked(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	c := app.mirrorChunkOn(coll.ID, vol.ID)
	c.Copies[0].VerifyOK, c.Copies[0].LastVerifiedAt = nil, nil
	exp, err := app.StructureExport(coll.ID)
	if err != nil {
		t.Fatal(err)
	}
	app2 := dockApp(t)
	if _, err := app2.ImportStructure(exp); err != nil {
		t.Fatal(err)
	}
	var x *Chunk
	for _, ch := range app2.Store.Chunks(0) {
		x = ch
	}
	if x == nil || x.VerifiedCopyCount() != 0 {
		t.Fatalf("setup: the import should list without credit: %+v", x)
	}
	res, err := app2.VerifyMirrorVolume(x.Copies[0].VolumeID, dest, "B", noProgMirror)
	if err != nil {
		t.Fatal(err)
	}
	if res["all_ok"] != true {
		t.Errorf("the check of the imported record: %v", jj(res))
	}
	if x := app2.Store.Chunk(x.ID); x.VerifiedCopyCount() != 1 || x.Status != "VERIFIED" && x.Status != StatusAdoptedVerified {
		t.Errorf("a full pass did not credit the imported record: %s %d", x.Status, x.VerifiedCopyCount())
	}
	// a record of one folder on the volume is left out at a mount, and counted
	app2.mirrorChunkAtForTest(t, x.CollectionID, x.Copies[0].VolumeID)
	res2, err := app2.VerifyMirrorVolume(x.Copies[0].VolumeID, dest, "B", noProgMirror)
	if err != nil {
		t.Fatal(err)
	}
	if res2["left_out"] != 1 || !strings.Contains(res2["left_out_note"].(string), "1 mirror record") {
		t.Errorf("records left out are not said: %v", jj(res2))
	}
}

func (a *App) mirrorChunkAtForTest(t *testing.T, collID, volID int) {
	t.Helper()
	vol := a.Store.Volume(volID)
	if _, err := a.upsertMirrorChunkAt(collID, vol, "D:/some folder", "D:/some folder", []ChunkFileRef{{FileID: 1, RelPath: "x.txt", SizeBytes: 1, Hash: strings.Repeat("0", 64)}}, "mirror", nil); err != nil {
		t.Fatal(err)
	}
}

// A flaky drive, whose first read of each file fails and whose second passes, must not cost a
// pause for every file: the pauses of one check add up to at most driveWaitCap. Files still
// get their second read after that, so they can pass.
func TestDamaged_FlakyDriveWaitsAtMostTheCapPerCheck(t *testing.T) {
	defer func() { readFault, sleepFn = nil, time.Sleep }()
	waitWas, capWas := driveRetryWait, driveWaitCap
	defer func() { driveRetryWait, driveWaitCap = waitWas, capWas }()
	root := t.TempDir()
	sum := sha256.Sum256([]byte("x"))
	xHash := hex.EncodeToString(sum[:])
	var files []ChunkFileRef
	for i := 0; i < 50; i++ {
		name := fmt.Sprintf("f%02d.txt", i)
		os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644)
		files = append(files, ChunkFileRef{RelPath: name, SizeBytes: 1, Hash: xHash})
	}
	var total time.Duration
	sleepFn = func(d time.Duration) { total += d }
	driveRetryWait, driveWaitCap = 2*time.Second, 10*time.Second
	for _, second := range []error{nil, os.ErrPermission} {
		total = 0
		seen := map[string]int{}
		readFault = func(p string) error {
			seen[p]++
			if seen[p] == 1 {
				return sampleDriveErr
			}
			return second
		}
		m := checkMirror(files, root, "B")
		if total > 10*time.Second {
			t.Errorf("second read %v: waited %v in all, want at most 10s", second, total)
		}
		if second == nil && (m.Bad != 0 || m.ReadErrors != 0) {
			t.Errorf("files that read on the second try should pass: %+v", m)
		}
	}
}
