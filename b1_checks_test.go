//go:build !guionly

package main

// b1_checks_test.go: what a check, a delta backup and an export do with the mark "drive
// not confirmed" and with a volume that has no drive on record.

import (
	"encoding/json"
	"strings"
	"testing"
)

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// oneCopy writes a built package to a drive that cannot be read, on a volume made from v.
func oneCopy(t *testing.T, v Volume) (*App, *Chunk, *Volume, string) {
	t.Helper()
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "CHECK-PKG", false)
	vol := app.Store.AddVolume(v)
	dest := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{dest: {}})
	if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, vol.ID, noProg); err != nil {
		t.Fatal(err)
	}
	return app, app.Store.Chunk(c.ID), vol, dest
}

// A copy that turns out to be on the system disk teaches its volume nothing and keeps the
// mark, so the volume's real drive is not refused later.
func TestDriveCheck_SystemDiskTeachesNothing(t *testing.T) {
	app, c, v, dest := oneCopy(t, Volume{Label: "Old A", Kind: "HDD"})
	app.Store.SetCopyDriveMark(c, v.ID, app.Store.Chunk(c.ID).Copies[0].Path, false)
	rc1Folders(t, map[string]rc1Drive{dest: {"SER-SYSTEM", "PART-SYSTEM"}})
	if _, err := app.VerifyCampaign(dest, VerifyB, noProg); err != nil {
		t.Fatal(err)
	}
	if got := app.Store.Volume(v.ID); got.Serial != "" || got.PartitionID != "" {
		t.Errorf("the system disk was recorded as the volume's drive: %+v", got)
	}
	if !app.Store.Chunk(c.ID).Copies[0].DriveUnconfirmed {
		t.Errorf("a copy found on the system disk must be marked")
	}
}

// A volume learns its drive only when every current copy on it is found there.
func TestDriveCheck_LearnsOnlyWhenEveryCopyIsFound(t *testing.T) {
	app, c, v, dest := oneCopy(t, Volume{Label: "Old A", Kind: "HDD"})
	other, _ := privateChunk(t, app, "OTHER-PKG", false)
	elsewhere := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{dest: {}, elsewhere: {}})
	if _, err := app.WriteChunk(other.ID, elsewhere, 0, 0, 0, v.ID, noProg); err != nil {
		t.Fatal(err)
	}
	rc1Folders(t, map[string]rc1Drive{dest: {"SER-OLD", "PART-OLD"}, elsewhere: {"SER-ELSE", "PART-ELSE"}})
	if _, err := app.VerifyCampaign(dest, VerifyB, noProg); err != nil {
		t.Fatal(err)
	}
	if got := app.Store.Volume(v.ID); got.Serial != "" || got.PartitionID != "" {
		t.Errorf("a volume with a copy on another drive took an identity: %+v", got)
	}
	if !app.Store.Chunk(c.ID).Copies[0].DriveUnconfirmed {
		t.Errorf("the mark must stay")
	}
}

// Detect drive identity, then Verify, clears the mark.
func TestDriveCheck_DetectThenVerifyClears(t *testing.T) {
	app, c, v, dest := oneCopy(t, Volume{Label: "Old A", Kind: "HDD"})
	v.Serial, v.PartitionID = "SER-OLD", "PART-OLD" // what Detect records
	app.Store.UpdateVolume(v)
	rc1Folders(t, map[string]rc1Drive{dest: {"SER-OLD", "PART-OLD"}})
	if _, err := app.VerifyCampaign(dest, VerifyB, noProg); err != nil {
		t.Fatal(err)
	}
	if app.Store.Chunk(c.ID).Copies[0].DriveUnconfirmed {
		t.Errorf("the mark must clear")
	}
}

// A mirror's mark: a delta backup, which writes only its own files, never clears it; a
// full check of the mirror on the volume's drive does.
func TestDriveCheck_MirrorMark(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app := dockApp(t)
		src := t.TempDir()
		writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
		coll := app.Store.AddCollection("Photos")
		if _, _, err := app.ScanFolder(coll.ID, src, noProgMirror); err != nil {
			t.Fatal(err)
		}
		v := app.Store.AddVolume(Volume{Label: "Drive One", Kind: "HDD", Serial: "SER-ONE", PartitionID: "PART-ONE"})
		dest := t.TempDir()
		rc1Folders(t, map[string]rc1Drive{dest: {}})
		if _, err := app.MirrorToVolume(coll.ID, nil, dest, v.ID, 0, "", noProgMirror); err != nil {
			t.Fatal(err)
		}
		marked := func() bool {
			t.Helper()
			for _, c := range app.Store.Chunks(coll.ID) {
				for _, cp := range c.Copies {
					if cp.VolumeID == v.ID && !cp.Superseded {
						return cp.DriveUnconfirmed
					}
				}
			}
			t.Fatal("no copy on the volume")
			return false
		}
		if !marked() {
			t.Fatal("the mirror to an unreadable drive must be marked")
		}
		rc1Folders(t, map[string]rc1Drive{dest: {"SER-ONE", "PART-ONE"}})
		writeTree(t, src, map[string]string{"b.txt": "bravo\n"})
		if _, _, err := app.ScanFolder(coll.ID, src, noProgMirror); err != nil {
			t.Fatal(err)
		}
		if _, err := app.BackupChanges(coll.ID, nil, v.ID, "", "mirror", dest, 0, "", noProgMirror); err != nil {
			t.Fatal(err)
		}
		if !marked() {
			t.Error("a delta of one file cleared the whole mirror's mark")
		}
		if _, err := app.VerifyMirrorVolume(v.ID, dest, VerifyB, noProgMirror); err != nil {
			t.Fatal(err)
		}
		if marked() {
			t.Error("a full check on the volume's drive must clear the mark")
		}
	})
}

// The mark travels with every listing of the copy.
func TestDriveMark_Listed(t *testing.T) {
	u := newUnkSetup(t, "", "", rc1Drive{})
	if code, _, st := u.send("write", true); code != 200 || st != "COMPLETED" {
		t.Fatalf("the write: %d %q", code, st)
	}
	app := u.s.app
	page := u.s.obj("GET", "/api/volumes/"+itoa(u.vol.ID), nil)
	if !strings.Contains(asJSON(t, page), `"drive_unconfirmed":true`) {
		t.Errorf("the volume page does not carry the mark: %s", asJSON(t, page))
	}
	c := app.Store.Chunk(u.pid)
	if got := copyResult(c.Copies[0]); !strings.Contains(got, "drive not confirmed") {
		t.Errorf("the recovery kit does not carry the mark: %q", got)
	}
	exp, err := app.StructureExport(u.cid)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asJSON(t, exp), `"drive_unconfirmed":true`) {
		t.Fatal("the export does not carry the mark")
	}
	into := dockApp(t)
	res, err := into.ImportStructure(exp)
	if err != nil {
		t.Fatal(err)
	}
	copies, marked := 0, 0
	for _, ch := range into.Store.Chunks(res["archive_id"].(int)) {
		for _, cp := range ch.Copies {
			copies++
			if cp.DriveUnconfirmed {
				marked++
			}
		}
	}
	if copies == 0 || marked != copies {
		t.Errorf("the import dropped the mark: %d copies, %d marked", copies, marked)
	}
}
