//go:build !guionly

package main

// "Recognized backups" says how much of the archive a drive holds, and says nothing
// while the archive's copy there has failed.

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func numbered(n int) map[string]string {
	out := map[string]string{}
	for i := range n {
		out[fmt.Sprintf("f%02d.jpg", i)] = fmt.Sprintf("content %d", i)
	}
	return out
}

// recognized is Home's entry for the archive on the volume, or nil.
func recognized(t *testing.T, app *App, collID, volID int) *HomeIncremental {
	t.Helper()
	for _, e := range testValue(app.HomeOverview(nil)).Incremental {
		if e.ArchiveID == collID && e.VolumeID == volID {
			return &e
		}
	}
	return nil
}

func wantHolds(t *testing.T, e *HomeIncremental, held, files int, badge string) {
	t.Helper()
	if e == nil {
		t.Fatalf("no entry, want %d of %d files", held, files)
	}
	if e.ArchiveHeld != held || e.ArchiveFiles != files || e.Partial != (held < files) || e.Badge != badge {
		t.Errorf("got %d of %d, partial=%v, badge %q; want %d of %d, badge %q",
			e.ArchiveHeld, e.ArchiveFiles, e.Partial, e.Badge, held, files, badge)
	}
}

func TestHomeRecognized_PartOfTheArchive(t *testing.T) {
	app := newHomeApp(t)
	src := t.TempDir()
	writeTree(t, src, numbered(20))
	coll := app.Store.AddCollection("Trip")
	scanInto(t, app, coll.ID, src)
	drive := t.TempDir()
	writeTree(t, drive, numbered(6))
	vol := makeSnapshotDrive(t, app, drive, "S1", "SMALL")
	e := recognized(t, app, coll.ID, vol.ID)
	wantHolds(t, e, 6, 20, "holds part of Trip")
	if e.ContainPct != 100 || e.MatchFiles != 6 {
		t.Errorf("the old fields changed: %+v", e)
	}
}

func TestHomeRecognized_WholeArchiveRenamedAndDuplicated(t *testing.T) {
	app := newHomeApp(t)
	src := t.TempDir()
	// Two files of the archive hold the same bytes.
	writeTree(t, src, map[string]string{"a.jpg": "AAA", "a-again.jpg": "AAA", "b.jpg": "BBB", "c.jpg": "CCC"})
	coll := app.Store.AddCollection("Trip")
	scanInto(t, app, coll.ID, src)
	// Renamed, and one of them twice on the drive.
	full := t.TempDir()
	writeTree(t, full, map[string]string{"x.jpg": "AAA", "y.jpg": "BBB", "old/y.jpg": "BBB", "z.jpg": "CCC"})
	vol := makeSnapshotDrive(t, app, full, "S1", "FULL")
	wantHolds(t, recognized(t, app, coll.ID, vol.ID), 4, 4, "looks like a backup of Trip")

	part := t.TempDir()
	writeTree(t, part, map[string]string{"b.jpg": "BBB", "1/b.jpg": "BBB", "2/b.jpg": "BBB"})
	vol2 := makeSnapshotDrive(t, app, part, "S2", "PART")
	wantHolds(t, recognized(t, app, coll.ID, vol2.ID), 1, 4, "looks like partial periodic backups of Trip")
	wantHolds(t, recognized(t, app, coll.ID, vol.ID), 4, 4, "looks like periodic backups of Trip")
}

// A drive Obelisk wrote itself, with no inventory scan: counted from its record.
func TestHomeRecognized_FailedCheckIsSilentUntilAGoodOne(t *testing.T) {
	app, coll, vol, src, dest := changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	wantHolds(t, recognized(t, app, coll.ID, vol.ID), 2, 2, "looks like a backup of Photos")
	writeTree(t, src, map[string]string{"c.txt": "new\n"})
	scanInto(t, app, coll.ID, src)
	wantHolds(t, recognized(t, app, coll.ID, vol.ID), 2, 3, "holds part of Photos")

	mustWrite(t, filepath.Join(dest, "a.txt"), "alpXa\n")
	verifyMirror(t, app, vol.ID, false)
	if e := recognized(t, app, coll.ID, vol.ID); e != nil {
		t.Fatalf("a drive with a failed copy is still praised: %+v", e)
	}
	// An inventory of the same drive does not bring it back.
	drive := t.TempDir()
	writeTree(t, drive, map[string]string{"a.txt": "alpha\n", "b.txt": "bravo\n", "c.txt": "new\n"})
	var files []SnapFile
	for rel := range map[string]bool{"a.txt": true, "b.txt": true, "c.txt": true} {
		p := filepath.Join(drive, rel)
		files = append(files, SnapFile{RelPath: rel, Hash: testValue(hashFileHex(p)), SizeBytes: int64(len(mustRead(t, p)))})
	}
	app.Store.PutVolumeSnapshot(&VolumeSnapshot{VolumeID: vol.ID, Label: vol.Label, Files: files, TotalFiles: 3})
	if e := recognized(t, app, coll.ID, vol.ID); e != nil {
		t.Fatalf("the inventory brought a failed copy back: %+v", e)
	}

	mustWrite(t, filepath.Join(dest, "a.txt"), "alpha\n")
	verifyMirror(t, app, vol.ID, true)
	wantHolds(t, recognized(t, app, coll.ID, vol.ID), 3, 3, "looks like a backup of Photos")
}

// A copy job that failed leaves nothing on the copy's record; the job says it.
func TestHomeRecognized_FailedJob(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	runInPlace(t, app, coll.ID, vol.ID, nil, dest, "a.txt", "sub/b.txt")
	run := func(failed int, err error) {
		t.Helper()
		hold, ok := holdFor(httptest.NewRecorder(), app, archivePacking, "A copy", coll.ID)
		if !ok {
			t.Fatal("no hold")
		}
		defer hold.done()
		res, jerr := hold.runCopy("mirror", "Mirror Photos", vol.ID, func(func(float64, string)) (map[string]any, error) {
			if err != nil {
				return nil, err
			}
			return map[string]any{"failed": failed}, nil
		})
		if jerr != nil {
			t.Fatal(jerr)
		}
		waitTerminalJob(t, app.Store, res["job_id"].(int))
	}
	for _, bad := range []struct {
		name   string
		failed int
		err    error
	}{{"job failed", 0, fmt.Errorf("the drive went away")}, {"files failed", 1, nil}} {
		run(bad.failed, bad.err)
		if e := recognized(t, app, coll.ID, vol.ID); e != nil {
			t.Fatalf("%s, and the drive is still praised: %+v", bad.name, e)
		}
		verifyMirror(t, app, vol.ID, true)
		if recognized(t, app, coll.ID, vol.ID) == nil {
			t.Fatalf("%s: a later good check does not bring it back", bad.name)
		}
		run(bad.failed, bad.err)
		run(0, nil)
		if recognized(t, app, coll.ID, vol.ID) == nil {
			t.Fatalf("%s: a later good run does not bring it back", bad.name)
		}
	}
}

// The copy routes record which drive a job copies to.
func TestHomeRecognized_CopyJobsNameTheirDrive(t *testing.T) {
	app, cid, _, vol := mirrorSetup(t, "Named", map[string]string{"a.jpg": "AAAA"})
	for path, body := range map[string]map[string]any{
		"/api/mirror": {"collection_id": cid, "confirm_drive": true,
			"targets": []any{map[string]any{"dest_dir": t.TempDir(), "volume_id": vol.ID}}},
		fmt.Sprintf("/api/collections/%d/backup-changes", cid): {"volume_id": vol.ID, "confirm_drive": true,
			"mode": ModeMirror, "dest_dir": t.TempDir()},
	} {
		rec := postAPI(t, app, path, body)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		j := waitTerminalJob(t, app.Store, app.Store.Jobs()[0].ID)
		if resultID(j.Result, "volume_id") != vol.ID || resultID(j.Result, "collection_id") != cid {
			t.Errorf("%s: the job does not name its drive: %s %+v (%s)", path, j.Status, j.Result, strings.TrimSpace(j.Label))
		}
	}
}

// A package-mode run only plans: nothing is on the drive yet.
func TestHomeRecognized_PlannedOnlyIsNotShown(t *testing.T) {
	app, coll, vol, _, dest := changesFixture(t)
	if _, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModePackage, dest, 0, "", noProgMirror); err != nil {
		t.Fatal(err)
	}
	if e := recognized(t, app, coll.ID, vol.ID); e != nil {
		t.Fatalf("a drive with nothing written is praised: %+v", e)
	}
}
