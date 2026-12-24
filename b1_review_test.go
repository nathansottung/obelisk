//go:build !guionly

package main

// b1_review_test.go: the drive check where a volume has no drive on record, where a folder
// is on a drive another volume holds, where a folder's own sub-folder is on another drive,
// and for adopt, spanned sets and write-over.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// H1: adopting a folder on another drive into a volume is refused, and the volume keeps
// its own serial.
func TestDriveMatch_AdoptFromAnotherDriveIsRefused(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app := dockApp(t)
		coll := app.Store.AddCollectionKind("Loose", ArchiveSourceless)
		a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A"}) // from before partitions
		src := t.TempDir()
		writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
		rc1Folders(t, map[string]rc1Drive{src: {"SER-B", "PART-B"}})
		if _, err := app.AdoptFolder(src, coll.ID, a.ID, noProgMirror); err == nil {
			t.Fatal("adopting a folder on drive B into volume A went through")
		}
		if got := app.Store.Volume(a.ID); got.Serial != "SER-A" || got.PartitionID != "" {
			t.Errorf("the volume's own drive was replaced: %+v", got)
		}
		// control: the same folder on A's own drive
		rc1Folders(t, map[string]rc1Drive{src: {"SER-A", "PART-A"}})
		if _, err := app.AdoptFolder(src, coll.ID, a.ID, noProgMirror); err != nil {
			t.Errorf("adopting from the volume's own drive: %v", err)
		}
	})
}

// H2a: a volume with no drive on record, and a folder on a drive another volume holds.
func TestDriveMatch_FolderOnAnotherVolumesDriveIsRefusedWhateverTheVolumeKnows(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "OTHER-PKG", false)
	a := app.Store.AddVolume(Volume{Label: "Old A", Kind: "HDD"})
	app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
	onB := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{onB: {"SER-B", "PART-B"}})
	_, err := app.WriteChunk(c.ID, onB, 0, 0, 0, a.ID, noProg)
	if err == nil || !strings.Contains(err.Error(), "Old A") || !strings.Contains(err.Error(), "Passport B") {
		t.Fatalf("want a refusal naming both volumes, got %v", err)
	}
	if n := rc1CopiesOn(app.Store.Chunk(c.ID), a.ID); n != 0 {
		t.Errorf("%d copy(ies) recorded on Old A", n)
	}
}

// H2b / L8: a volume with no drive on record is refused a folder on the system disk,
// even when the request says confirm_drive.
func TestDriveMatch_VolumeWithNoDriveIsRefusedTheSystemDiskEvenConfirmed(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		u := newUnkSetup(t, "", "", rc1Drive{"SER-SYSTEM", "PART-SYSTEM"})
		code, body, _ := u.send("write", true)
		if code != 409 || body["code"] != "wrong_drive" {
			t.Fatalf("the system disk must be refused even confirmed; got %d %v", code, body)
		}
		if msg, _ := body["error"].(string); !strings.Contains(msg, "plugged in") {
			t.Errorf("the refusal must say the volume isn't plugged in: %q", msg)
		}
		if n := u.filesAtDest(t); n != 0 {
			t.Errorf("%d file(s) written", n)
		}
	})
}

// H2c: a check never gives a volume the drive another volume holds.
func TestDriveMatch_CheckDoesNotTeachAVolumeAnotherVolumesDrive(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "TEACH-PKG", false)
	a := app.Store.AddVolume(Volume{Label: "Old A", Kind: "HDD"})
	app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
	dest := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{dest: {}})
	if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, a.ID, noProg); err != nil {
		t.Fatal(err)
	}
	app.Store.SetCopyDriveMark(app.Store.Chunk(c.ID), a.ID, app.Store.Chunk(c.ID).Copies[0].Path, false)
	rc1Folders(t, map[string]rc1Drive{dest: {"SER-B", "PART-B"}})
	_, _ = app.VerifyCampaign(dest, VerifyB, noProg)
	if got := app.Store.Volume(a.ID); got.Serial != "" || got.PartitionID != "" {
		t.Errorf("Old A was given Passport B's drive: %+v", got)
	}
}

// H2d: a new volume is never made with the drive of a registered one.
func TestDriveMatch_NewVolumeOnARegisteredDriveIsRefused(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		u := newUnkSetup(t, "SER-ONE", "PART-ONE", rc1Drive{"SER-ONE", "PART-ONE"})
		m := u.s.obj("POST", "/api/chunks/"+itoa(u.pid)+"/write", map[string]any{
			"dest_dir": u.dest, "new_volume": map[string]any{"label": "Same Drive Again", "kind": "HDD"}})
		if u.s.status(m) != 409 || m["code"] != "wrong_drive" {
			t.Fatalf("a second volume for one drive must be refused; got %v", m)
		}
		for _, v := range u.s.app.Store.Volumes() {
			if v.Label == "Same Drive Again" {
				t.Errorf("the volume was made anyway: %+v", v)
			}
		}
	})
}

// M2: the partition decides when both are known; two partitions of one disk differ. The
// same partition with another serial (a clone, or a dock reporting its own) cannot be told.
func TestDriveMatch_PartitionDecidesWhenBothAreKnown(t *testing.T) {
	v := &Volume{Serial: "disk-serial-as-lsblk-spells-it", PartitionID: "PART-1"}
	if compareDrive(v, DriveRead{"DISK SERIAL AS GET-DISK SPELLS IT", "PART-1"}) != driveUnknown {
		t.Error("the same partition with another serial cannot be told")
	}
	if compareDrive(v, DriveRead{"", "PART-1"}) != driveSame {
		t.Error("the same partition must be the same drive when a serial is missing")
	}
	if compareDrive(v, DriveRead{"disk-serial-as-lsblk-spells-it", "PART-2"}) != driveDiffers {
		t.Error("two partitions of one disk must differ")
	}
	if compareDrive(&Volume{Serial: "S1"}, DriveRead{"s1", ""}) != driveSame || compareDrive(&Volume{Serial: "S1"}, DriveRead{"S2", "P"}) != driveDiffers {
		t.Error("the serial decides only when a partition is missing")
	}
}

// M1: a spanned set refuses a drive that cannot be told, and a different one.
func TestDriveMatch_SpanWriteChecksTheDrive(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "SPAN-PKG", true)
	one := app.Store.AddVolume(Volume{Label: "Disk One", Kind: "HDD", Serial: "SER-ONE", PartitionID: "PART-ONE"})
	app.Store.AddVolume(Volume{Label: "Disk Two", Kind: "HDD", Serial: "SER-TWO", PartitionID: "PART-TWO"})
	onTwo := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{onTwo: {"SER-TWO", "PART-TWO"}})
	if _, err := app.SpanWriteNext(c.ID, onTwo, 0, 0, 0, one.ID, noProg); err == nil || !strings.Contains(err.Error(), "Disk Two") {
		t.Errorf("a tape on another registered drive must be refused, naming it: %v", err)
	}
	unread := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{unread: {}})
	if _, err := app.SpanWriteNext(c.ID, unread, 0, 0, 0, one.ID, noProg); err == nil || !strings.Contains(err.Error(), "can't be identified") {
		t.Errorf("a drive that cannot be told must be refused for a spanned set: %v", err)
	}
	if files := rc1Files(t, unread); len(files) != 0 {
		t.Errorf("files were written: %v", files)
	}
}

// M3: a write over what is already there asks about the drive first, before it offers the
// overwrite.
func TestDriveMatch_WriteOverAsksAboutTheDriveFirst(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		u := newUnkSetup(t, "", "", rc1Drive{})
		if code, _, st := u.send("write", true); code != 200 || st != "COMPLETED" {
			t.Fatalf("the first write: %d %q", code, st)
		}
		code, body, _ := u.send("write", false) // what is there is now in the way
		if code != 409 || body["code"] != driveCodeUnconfirmed {
			t.Errorf("the second write must ask about the drive before offering the overwrite; got %d %v", code, body)
		}
	})
}

// L6: the folder the package goes into is checked too: a sub-folder that is a mount point
// of another drive.
func TestDriveMatch_PackageFolderOnAnotherDriveIsRefused(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "MOUNT-PKG", false)
	a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
	dest := t.TempDir()
	pkgFolder := filepath.Join(dest, c.Name)
	if err := os.MkdirAll(pkgFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	rc1Identity(t, func(p string) (string, string) { // the folder itself is another drive's mount
		if rc1Under(p, pkgFolder) {
			return "SER-B", "PART-B"
		}
		return "SER-A", "PART-A"
	})
	if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, a.ID, noProg); err == nil || !strings.Contains(err.Error(), "Passport B") {
		t.Fatalf("a package folder on another drive must be refused: %v", err)
	}
	if n := rc1CopiesOn(app.Store.Chunk(c.ID), a.ID); n != 0 {
		t.Errorf("%d copy(ies) recorded on Elements A", n)
	}
}
