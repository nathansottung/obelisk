//go:build !guionly

package main

// b1_review3_test.go: what replacing a volume's drive, a swap during a mirror check and a
// burn say and record. No test probes a real disk.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// detect posts "Detect drive identity" for u's volume with the folder given.
func detect(u *unkSetup, folder string, replace bool) map[string]any {
	body := map[string]any{"mount_path": folder}
	if replace {
		body["replace_drive"] = true
	}
	return u.s.obj("POST", "/api/volumes/"+itoa(u.vol.ID)+"/identify", body)
}

// onDrive makes u's volume recorded as W and writes one copy of kind to it.
func onDrive(t *testing.T, kind string) (*unkSetup, *DeviceIdentity) {
	t.Helper()
	u, id := identifyRig(t, "SER-W", "PART-W")
	u.vol.Serial, u.vol.PartitionID = "SER-W", "PART-W"
	u.s.app.Store.UpdateVolume(u.vol)
	if code, _, st := u.send(kind, false); code != 200 || st != "COMPLETED" {
		t.Fatalf("the %s: %d %q", kind, code, st)
	}
	return u, id
}

// A mirror, and a copy with no copy ID, are marked when the drive is replaced: a folder
// at the same place on the new drive shows nothing. A full check of the files clears it.
func TestDriveReplace_WhatCannotBeToldIsMarked(t *testing.T) {
	for _, kind := range []string{"mirror", "write"} {
		t.Run(kind, func(t *testing.T) {
			u, id := onDrive(t, kind)
			app := u.s.app
			if kind == "write" { // written before copy IDs
				c := app.Store.Chunk(u.pid)
				c.Copies[0].CopyID = ""
				app.Store.UpdateChunk(c)
				if err := os.Remove(filepath.Join(c.Copies[0].Path, copyIDFile)); err != nil {
					t.Fatal(err)
				}
			}
			// The new drive has the same letter, and the folders are there.
			rc1Folders(t, map[string]rc1Drive{u.dest: {"SER-A", "PART-A"}})
			*id = DeviceIdentity{Serial: "SER-A", Partition: "PART-A"}
			if m := detect(u, u.dest, true); u.s.status(m) != 200 {
				t.Fatalf("replace: %v", m)
			}
			if c, mk := u.marked(t); c != 1 || mk != 1 {
				t.Fatalf("%d copies, %d marked", c, mk)
			}
			var err error
			if kind == "mirror" {
				_, err = app.VerifyMirrorVolume(u.vol.ID, "", VerifyB, noProgMirror)
			} else {
				_, err = app.VerifyCampaign(u.dest, VerifyB, noProg)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, mk := u.marked(t); mk != 0 {
				t.Errorf("a full check on the recorded drive left the mark")
			}
		})
	}
}

// Each segment of a spanned set is found by its copy ID, not by its folder.
func TestDriveReplace_SpannedSegmentsByCopyID(t *testing.T) {
	for _, intact := range []bool{true, false} {
		t.Run(map[bool]string{true: "all there", false: "another ID in one folder"}[intact], func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			root := filepath.Join(t.TempDir(), "TAPES")
			serial := "SER-W"
			rc1Identity(t, func(p string) (string, string) {
				if strings.Contains(p, "TAPES") {
					return serial, ""
				}
				return "SER-SYSTEM", "PART-SYSTEM"
			})
			v := app.Store.AddVolume(Volume{Label: "Span", Kind: "HDD", Serial: "SER-W"})
			c, _ := privateChunk(t, app, "SET", true)
			tapes := writeSpanSet(t, app, c.ID, root, "t", v.ID)
			if !intact {
				if err := os.WriteFile(filepath.Join(tapes[0], c.Name, copyIDFile), copyIDContent(strings.Repeat("0", 32)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			serial = "SER-A"
			v.Serial = "SER-A"
			app.Store.UpdateVolume(v)
			if err := app.replaceDrive(v, *v); err != nil {
				t.Fatal(err)
			}
			if got := app.Store.Chunk(c.ID).Copies[0].DriveUnconfirmed; got == intact {
				t.Errorf("marked = %v", got)
			}
		})
	}
}

// A drive that cannot be told from the one on record goes through the same question as a
// different one, and no value of the two is mixed without the yes.
func TestDriveReplace_CannotTell(t *testing.T) {
	for _, x := range []struct{ name, vs, vp, ds, dp string }{
		{"another serial for the same partition", "SER-A", "PART-A", "SER-C", "PART-A"},
		{"serial on record, drive gives only a partition", "SER-W", "", "", "PART-A"},
		{"partition on record, drive gives only a serial", "", "PART-W", "SER-A", ""},
	} {
		for _, kind := range []string{"write", "mirror"} {
			t.Run(x.name+"/"+kind, func(t *testing.T) {
				u, id := identifyRig(t, x.vs, x.vp)
				u.vol.Serial, u.vol.PartitionID = x.vs, x.vp
				u.s.app.Store.UpdateVolume(u.vol)
				if code, _, st := u.send(kind, true); code != 200 || st != "COMPLETED" {
					t.Fatalf("the %s: %d %q", kind, code, st)
				}
				if kind == "write" { // the drive now plugged in does not hold it
					if err := os.RemoveAll(u.s.app.Store.Chunk(u.pid).Copies[0].Path); err != nil {
						t.Fatal(err)
					}
				}
				rc1Folders(t, map[string]rc1Drive{u.dest: {x.ds, x.dp}})
				*id = DeviceIdentity{Serial: x.ds, Partition: x.dp}
				m := detect(u, u.dest, false)
				if u.s.status(m) != 409 || m["code"] != "drive_replace" {
					t.Fatalf("want a question: %v", m)
				}
				if v := u.s.app.Store.Volume(u.vol.ID); v.Serial != x.vs || v.PartitionID != x.vp {
					t.Fatalf("changed before the answer: %q %q", v.Serial, v.PartitionID)
				}
				if m = detect(u, u.dest, true); u.s.status(m) != 200 {
					t.Fatalf("replace: %v", m)
				}
				if v := u.s.app.Store.Volume(u.vol.ID); v.Serial != x.ds || v.PartitionID != x.dp {
					t.Errorf("recorded %q %q, want what was read: %q %q", v.Serial, v.PartitionID, x.ds, x.dp)
				}
				if c, mk := u.marked(t); c != 1 || mk != 1 {
					t.Errorf("%d copies, %d marked", c, mk)
				}
				// The drive now on record is accepted.
				if _, unsure, _, err := u.s.app.driveDecide(u.vol.ID, "", "", u.dest, nil); err != nil {
					t.Errorf("the recorded drive is refused: %v %v", err, unsure)
				}
			})
		}
	}
}

// Nothing to change: the answer says that nothing was changed. The other places that read
// a drive's identity leave a record they cannot tell apart, too.
func TestDriveReplace_NothingChanged(t *testing.T) {
	for _, x := range []struct {
		name string
		read DeviceIdentity
	}{
		{"the drive gives no identity", DeviceIdentity{Model: "USB"}},
		{"the drive on record", DeviceIdentity{Serial: "SER-W", Partition: "PART-W"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			u, id := onDrive(t, "write")
			*id = x.read
			m := detect(u, u.dest, false)
			msg, _ := m["message"].(string)
			if u.s.status(m) != 200 || m["changed"] != false || !strings.Contains(msg, "Nothing was changed") {
				t.Errorf("answer: %v", m)
			}
			if _, mk := u.marked(t); mk != 0 {
				t.Errorf("marked without a change")
			}
		})
	}
	t.Run("docking or registering", func(t *testing.T) {
		u, id := onDrive(t, "write")
		*id = DeviceIdentity{Serial: "SER-C", Partition: "PART-W"}
		v := u.s.app.Store.Volume(u.vol.ID)
		if _, changed := u.s.app.resolveVolumeIdentity(v, u.dest); changed || v.Serial != "SER-W" {
			t.Errorf("the record was changed: %v %q", changed, v.Serial)
		}
	})
}

// A drive swapped between two mirrors of one check earns the second no credit.
func TestDriveCheck_SwapBetweenMirrors(t *testing.T) {
	for _, how := range []string{"campaign", "mirror"} {
		t.Run(how, func(t *testing.T) {
			app := dockApp(t)
			a := app.Store.AddVolume(Volume{Label: "A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
			app.Store.AddVolume(Volume{Label: "B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
			d := t.TempDir()
			rc1Folders(t, map[string]rc1Drive{d: {}})
			for i := 0; i < 2; i++ {
				src := t.TempDir()
				writeTree(t, src, map[string]string{"f" + itoa(i) + ".txt": "body " + itoa(i)})
				co := app.Store.AddCollection("C" + itoa(i))
				if _, _, err := app.ScanFolder(co.ID, src, noProgMirror); err != nil {
					t.Fatal(err)
				}
				if _, err := app.MirrorToVolume(co.ID, nil, d, a.ID, 0, "", noProgMirror); err != nil {
					t.Fatal(err)
				}
			}
			for _, c := range app.Store.Chunks(0) {
				app.Store.SetCopyDriveMark(c, a.ID, d, true)
			}
			steps := 0
			rc1Identity(t, func(p string) (string, string) {
				switch {
				case !rc1Under(p, d):
					return "SER-SYSTEM", "PART-SYSTEM"
				case steps >= 2:
					return "SER-B", "PART-B"
				}
				return "SER-A", "PART-A"
			})
			prog := func(float64, string) { steps++ }
			var err error
			if how == "campaign" {
				_, err = app.VerifyCampaign(d, VerifyB, prog)
			} else {
				_, err = app.VerifyMirrorVolume(a.ID, d, VerifyB, prog)
			}
			if err != nil {
				t.Fatal(err)
			}
			marked := 0
			for _, c := range app.Store.Chunks(0) {
				for _, cp := range c.Copies {
					if cp.DriveUnconfirmed {
						marked++
					}
				}
			}
			if marked != 1 {
				t.Errorf("%d marks left, want the second mirror's only", marked)
			}
		})
	}
}

// A verify folder on another volume's drive stops the burn before a blank is used. One
// that turns out to be there after the burn is reported as burned and not recorded.
func TestDriveCases_BurnOnAnotherDrive(t *testing.T) {
	for _, when := range []string{"before", "after"} {
		t.Run(when, func(t *testing.T) {
			r := newRewritable(t, true)
			r.app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
			if when == "before" { // the folder holds that drive's files
				writeTree(t, r.disc, map[string]string{"notes.txt": "n"})
			}
			burned := 0
			rc1Identity(t, func(p string) (string, string) {
				if rc1Under(p, r.disc) && (when == "before" || burned > 0) {
					return "SER-B", "PART-B"
				}
				return "SER-SYSTEM", "PART-SYSTEM"
			})
			r.program = func() error {
				burned++
				copyFolderFiles(t, r.app.Store.Chunk(r.c.ID).StagedDir, r.disc, all)
				return nil
			}
			_, err := r.burn(t, named("DISC-A"))
			if err == nil || r.count() != 0 {
				t.Fatalf("burn: %v, %d copies", err, r.count())
			}
			text := err.Error()
			if when == "before" && (burned != 0 || !strings.Contains(text, "nothing was burned") || !strings.Contains(text, "Passport B") ||
				!strings.Contains(text, "burn verify folder in Settings") || strings.Contains(text, "plug in")) {
				t.Errorf("burned %d: %s", burned, text)
			}
			if when == "after" && (burned != 1 || strings.Contains(text, "Nothing was written") ||
				!strings.Contains(text, "was burned but not recorded") || !strings.Contains(text, "burn the package again")) {
				t.Errorf("burned %d: %s", burned, text)
			}
		})
	}
}

// Asking about a drive for a new volume makes no volume and starts no job.
func TestDriveAdopt_CheckMakesNothing(t *testing.T) {
	rc1QuietDestinations(t)
	s := newIT(t)
	coll := s.app.Store.AddCollectionKind("Loose", ArchiveSourceless)
	src := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{src: {}})
	before := len(s.app.Store.Volumes())
	path := "/api/collections/" + itoa(coll.ID) + "/adopt-folder/check"
	body := map[string]any{"path": src, "new_volume": map[string]any{"label": "New", "kind": "HDD"}}
	m := s.obj("POST", path, body)
	if s.status(m) != 409 || m["code"] != "drive_unconfirmed" {
		t.Fatalf("want the question: %v", m)
	}
	body["confirm_drive"] = true
	if m = s.obj("POST", path, body); s.status(m) != 200 {
		t.Fatalf("after the yes: %v", m)
	}
	if len(s.app.Store.Volumes()) != before || len(s.app.Store.Chunks(0)) != 0 {
		t.Errorf("the check made something")
	}
}
