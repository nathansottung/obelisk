//go:build !guionly

package main

// b1_review2_test.go: how checks, plan runs, imports and "Detect drive identity" keep to
// the drive rules. No test probes a real disk.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A check reads no extra disk for a volume whose drive is known, and for one without,
// reads each folder, the system disk and each source folder once.
func TestDriveCheck_DiskReads(t *testing.T) {
	for _, known := range []bool{true, false} {
		t.Run(map[bool]string{true: "known volume", false: "volume with no identity"}[known], func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			a := app.Store.AddVolume(Volume{Label: "A", Kind: "HDD"})
			if known {
				a.Serial, a.PartitionID = "SER-A", "PART-A"
				app.Store.UpdateVolume(a)
			}
			const packages, sources = 6, 4
			for i := 0; i < sources; i++ {
				src := t.TempDir()
				writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
				co := app.Store.AddCollection("S" + itoa(i))
				if _, _, err := app.ScanFolder(co.ID, src, noProgMirror); err != nil {
					t.Fatal(err)
				}
			}
			d, gone := t.TempDir(), t.TempDir()
			rc1Folders(t, map[string]rc1Drive{d: {"SER-A", "PART-A"}, gone: {"SER-A", "PART-A"}})
			var last string
			for i := 0; i < packages; i++ {
				c, _ := privateChunk(t, app, "PKG"+itoa(i), false)
				to := d
				if i == packages-1 {
					to = gone // one copy the check will not find, so nothing is learned
				}
				if _, err := app.WriteChunk(c.ID, to, 0, 0, 0, a.ID, noProg); err != nil {
					t.Fatal(err)
				}
				last = app.Store.Chunk(c.ID).Copies[0].Path
			}
			if err := os.RemoveAll(last); err != nil {
				t.Fatal(err)
			}
			reads := 0
			prev := driveSerialAt
			t.Cleanup(func() { driveSerialAt = prev })
			driveSerialAt = func(p string) string {
				reads++
				if rc1Under(p, d) || rc1Under(p, gone) {
					return "SER-A"
				}
				return "SER-SYSTEM"
			}
			if _, err := app.VerifyCampaign(d, VerifyB, noProg); err != nil {
				t.Fatal(err)
			}
			want := 2 // the folder being checked
			if !known {
				want = 1 + 1 + sources + packages + 2
			}
			if reads > want {
				t.Errorf("%d drive reads for %d packages and %d source folders, want at most %d", reads, packages, sources, want)
			}
		})
	}
}

// A drive swapped during a plan run leaves nothing marked as placed, so the next run
// places and records every file.
func TestDrivePlan_SwappedDriveUndoesTheRun(t *testing.T) {
	app := dockApp(t)
	src, mount, dest := t.TempDir(), t.TempDir(), t.TempDir()
	files, planned := map[string]string{}, map[string]string{}
	for i := 0; i < 30; i++ {
		n := "f" + itoa(100+i) + ".txt"
		files[n], planned[n] = "body "+n, "x/"+n
	}
	writeTree(t, src, files)
	coll := app.Store.AddCollection("Photos")
	if _, _, err := app.ScanFolder(coll.ID, src, noProgMirror); err != nil {
		t.Fatal(err)
	}
	swapped := false
	rc1Identity(t, func(p string) (string, string) {
		switch {
		case rc1Under(p, mount):
			return "SER-M", "PART-M"
		case rc1Under(p, dest) && swapped:
			return "SER-B", "PART-B"
		case rc1Under(p, dest):
			return "SER-A", "PART-A"
		}
		return "SER-SYSTEM", "PART-SYSTEM"
	})
	p := compiledPlanForTest(t, app, mount, "SER-M", files, planned, dest)
	a := app.Store.AddVolume(Volume{Label: "A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	if _, err := app.Store.EditPlan(p.ID, PlanChange{}, func(q *Plan) { q.DestVolumeID, q.ArchiveIDs = a.ID, []int{coll.ID} }); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ExecutePlanFromDrive(p.ID, mount, "SER-M", func(float64, string) { swapped = true }); err == nil {
		t.Fatal("the run with the drive swapped went through")
	}
	m, err := app.Store.PlanMaps(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for h, placed := range m.Satisfied {
		if placed {
			t.Fatalf("a file is still marked as placed: %s", h)
		}
	}
	swapped = false
	if _, err := app.ExecutePlanFromDrive(p.ID, mount, "SER-M", noProgMirror); err != nil {
		t.Fatal(err)
	}
	listed := 0
	for _, c := range app.Store.Chunks(coll.ID) {
		if rc1CopiesOn(c, a.ID) > 0 {
			fs, err := app.Store.ChunkFiles(c.ID)
			if err != nil {
				t.Fatal(err)
			}
			listed += len(fs)
		}
	}
	if listed != 30 {
		t.Errorf("the copy on the drive lists %d of 30 files", listed)
	}
}

// One failed read at the end of a job does not throw the job away.
func TestDriveRecheck_OneFailedReadIsNotASwap(t *testing.T) {
	for _, tc := range []struct {
		name, part  string
		failedReads int // how many serial reads fail once the job is under way
	}{
		{"serial lost, partition the same", "PART-A", 1000},
		{"serial-only drive, one read lost", "", 1},
	} {
		for _, kind := range []string{"write", "mirror"} {
			t.Run(tc.name+"/"+kind, func(t *testing.T) {
				app, _ := newTestApp(t, nativeTools(t))
				c, _ := privateChunk(t, app, "PKG", false)
				src := t.TempDir()
				writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
				coll := app.Store.AddCollection("Photos")
				if _, _, err := app.ScanFolder(coll.ID, src, noProgMirror); err != nil {
					t.Fatal(err)
				}
				a := app.Store.AddVolume(Volume{Label: "A", Kind: "HDD", Serial: "SER-A", PartitionID: tc.part})
				d := t.TempDir()
				late, left := false, tc.failedReads
				rc1Identity(t, func(string) (string, string) { return "", "" })
				driveSerialAt = func(p string) string {
					if !rc1Under(p, d) {
						return "SER-SYSTEM"
					}
					if late && left > 0 {
						left--
						return ""
					}
					return "SER-A"
				}
				partitionIDAt = func(p string) string {
					if !rc1Under(p, d) {
						return "PART-SYSTEM"
					}
					return tc.part
				}
				prog := func(float64, string) { late = true }
				var err error
				if kind == "write" {
					_, err = app.WriteChunk(c.ID, d, 0, 0, 0, a.ID, prog)
				} else {
					_, err = app.MirrorToVolume(coll.ID, nil, d, a.ID, 0, "", prog)
				}
				n := 0
				for _, ch := range app.Store.Chunks(0) {
					n += rc1CopiesOn(ch, a.ID)
				}
				if err != nil || n != 1 {
					t.Errorf("the finished job was thrown away: %v, %d copies", err, n)
				}
			})
		}
	}
}

// The refusal at the end of a job does not claim that nothing was written.
func TestDriveRecheck_RefusalAfterWritingSaysSo(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "PKG", false)
	a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
	d := t.TempDir()
	swapped := false
	rc1Identity(t, func(p string) (string, string) {
		if !rc1Under(p, d) {
			return "SER-SYSTEM", "PART-SYSTEM"
		}
		if swapped {
			return "SER-B", "PART-B"
		}
		return "SER-A", "PART-A"
	})
	_, err := app.WriteChunk(c.ID, d, 0, 0, 0, a.ID, func(float64, string) { swapped = true })
	if err == nil || strings.Contains(err.Error(), "Nothing was written") || !strings.Contains(err.Error(), "no copy was recorded") {
		t.Errorf("the refusal after the write: %v", err)
	}
}

// A mirror re-verify reads the drive it reads the files from, and compares it by the
// shared rules.
func TestDriveCheck_ReverifyMirror(t *testing.T) {
	setup := func(t *testing.T) (*App, *Volume, string, func() bool) {
		app := dockApp(t)
		src := t.TempDir()
		writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
		coll := app.Store.AddCollection("Photos")
		if _, _, err := app.ScanFolder(coll.ID, src, noProgMirror); err != nil {
			t.Fatal(err)
		}
		a := app.Store.AddVolume(Volume{Label: "A", Kind: "HDD"})
		d := t.TempDir()
		rc1Folders(t, map[string]rc1Drive{d: {"SER-A", "PART-A"}})
		if _, err := app.MirrorToVolume(coll.ID, nil, d, a.ID, 0, "", noProgMirror); err != nil {
			t.Fatal(err)
		}
		marked := func() bool {
			for _, c := range app.Store.Chunks(coll.ID) {
				for _, cp := range c.Copies {
					if cp.VolumeID == a.ID && !cp.Superseded {
						return cp.DriveUnconfirmed
					}
				}
			}
			t.Fatal("no copy")
			return false
		}
		a.Serial, a.PartitionID = "SER-A", "PART-A"
		app.Store.UpdateVolume(a)
		return app, a, d, marked
	}
	t.Run("path left blank", func(t *testing.T) {
		app, a, _, marked := setup(t)
		if _, err := app.VerifyMirrorVolume(a.ID, "", VerifyB, noProgMirror); err != nil {
			t.Fatal(err)
		}
		if marked() {
			t.Error("the mark stayed after a full check of the recorded folder on the volume's drive")
		}
	})
	t.Run("path left blank, another drive there", func(t *testing.T) {
		app, a, d, _ := setup(t)
		rc1Folders(t, map[string]rc1Drive{d: {"SER-B", "PART-B"}})
		res, err := app.VerifyMirrorVolume(a.ID, "", VerifyB, noProgMirror)
		if err != nil {
			t.Fatal(err)
		}
		if res["all_ok"] == true {
			t.Errorf("files on another drive passed as this volume's: %v", res)
		}
	})
	for _, tc := range []struct{ name, serial, live string }{
		{"a dock that reports its own serial", "SER-A", "BRIDGE"},
		{"placeholder serials", "0000", "FFFF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, a, d, _ := setup(t)
			a.Serial = tc.serial
			app.Store.UpdateVolume(a)
			rc1Folders(t, map[string]rc1Drive{d: {tc.live, "PART-A"}})
			if _, err := app.VerifyMirrorVolume(a.ID, d, VerifyB, noProgMirror); err != nil {
				t.Errorf("refused by a raw serial comparison: %v", err)
			}
		})
	}
}

// A check of a reassembled spanned set says nothing about the drives its tapes are on.
func TestDriveCheck_SpannedMarkStays(t *testing.T) {
	app := dockApp(t)
	v := app.Store.AddVolume(Volume{Label: "Span", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	cp := Copy{VolumeID: v.ID, Path: "spanned across 2 media", DriveUnconfirmed: true,
		Segments: []Segment{{Index: 1, VolumeID: v.ID}, {Index: 2, VolumeID: v.ID}}}
	app.Store.judgeCheckedCopyLocked(&cp, CopyAt{Serial: "SER-A", Partition: "PART-A"}, true)
	if !cp.DriveUnconfirmed {
		t.Error("the mark was cleared")
	}
}

// identifyRig is a written package on a volume, and the identity the next Detect reads.
func identifyRig(t *testing.T, serial, part string) (*unkSetup, *DeviceIdentity) {
	t.Helper()
	id := &DeviceIdentity{}
	prev := deviceIdentityOf
	t.Cleanup(func() { deviceIdentityOf = prev })
	deviceIdentityOf = func(string) (DeviceIdentity, error) { return *id, nil }
	u := newUnkSetup(t, "", "", rc1Drive{serial, part})
	return u, id
}

// A drive that reports only a partition ID is recorded from any folder on it, and when
// nothing is recorded the answer says so.
func TestDriveIdentity_PartitionOnly(t *testing.T) {
	for _, found := range []bool{true, false} {
		t.Run(map[bool]string{true: "copies found", false: "a copy is gone"}[found], func(t *testing.T) {
			u, id := identifyRig(t, "", "PART-A")
			*id = DeviceIdentity{Partition: "PART-A", Model: "USB"}
			if code, _, st := u.send("write", true); code != 200 || st != "COMPLETED" {
				t.Fatalf("the write: %d %q", code, st)
			}
			if !found {
				if err := os.RemoveAll(u.s.app.Store.Chunk(u.pid).Copies[0].Path); err != nil {
					t.Fatal(err)
				}
			}
			sub := filepath.Join(u.dest, "Photos")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			m := u.s.obj("POST", "/api/volumes/"+itoa(u.vol.ID)+"/identify", map[string]any{"mount_path": sub})
			got := u.s.app.Store.Volume(u.vol.ID).PartitionID
			msg, _ := m["message"].(string)
			if found && (got != "PART-A" || m["recorded"] != true) {
				t.Errorf("the partition was not recorded: %q %v", got, m)
			}
			if !found && (got != "" || m["recorded"] != false || m["changed"] != false || !strings.Contains(msg, "No drive identity was recorded")) {
				t.Errorf("want nothing recorded and said plainly: %q %v", got, m)
			}
		})
	}
}

// Detect can replace a wrong drive on record, after a question that names both. Copies
// that are not on the new drive become "drive not confirmed".
func TestDriveIdentity_Replace(t *testing.T) {
	u, id := identifyRig(t, "SER-W", "PART-W")
	app := u.s.app
	u.vol.Serial, u.vol.PartitionID = "SER-W", "PART-W"
	app.Store.UpdateVolume(u.vol)
	if code, _, st := u.send("write", false); code != 200 || st != "COMPLETED" {
		t.Fatalf("the write: %d %q", code, st)
	}
	real := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{u.dest: {"SER-W", "PART-W"}, real: {"SER-A", "PART-A"}})
	*id = DeviceIdentity{Serial: "SER-A", Partition: "PART-A"}
	path := "/api/volumes/" + itoa(u.vol.ID) + "/identify"
	m := u.s.obj("POST", path, map[string]any{"mount_path": real})
	text := asJSON(t, m)
	if u.s.status(m) != 409 || m["code"] != "drive_replace" || !strings.Contains(text, "SER-W") || !strings.Contains(text, "SER-A") {
		t.Fatalf("want a question naming both drives: %v", m)
	}
	if v := app.Store.Volume(u.vol.ID); v.Serial != "SER-W" {
		t.Fatalf("the volume changed before the answer: %+v", v)
	}
	m = u.s.obj("POST", path, map[string]any{"mount_path": real, "replace_drive": true})
	if u.s.status(m) != 200 {
		t.Fatalf("the replacement: %v", m)
	}
	if v := app.Store.Volume(u.vol.ID); v.Serial != "SER-A" || v.PartitionID != "PART-A" {
		t.Errorf("not replaced: %+v", v)
	}
	if copies, marked := u.marked(t); copies != 1 || marked != 1 {
		t.Errorf("the copy on the other drive must be marked: %d copies, %d marked", copies, marked)
	}
}

// Detect writes the identity only: what another request changed meanwhile stays.
func TestDriveIdentity_KeepsOtherChanges(t *testing.T) {
	u, _ := identifyRig(t, "SER-A", "PART-A")
	deviceIdentityOf = func(string) (DeviceIdentity, error) {
		v := u.s.app.Store.Volume(u.vol.ID) // another request, while the drive is read
		v.Notes, v.Label = "changed meanwhile", "Renamed"
		u.s.app.Store.UpdateVolume(v)
		return DeviceIdentity{Serial: "SER-A", Partition: "PART-A"}, nil
	}
	u.s.obj("POST", "/api/volumes/"+itoa(u.vol.ID)+"/identify", map[string]any{"mount_path": u.dest})
	v := u.s.app.Store.Volume(u.vol.ID)
	if v.Label != "Renamed" || v.Notes != "changed meanwhile" || v.Serial != "SER-A" {
		t.Errorf("after Detect: %+v", v)
	}
}

// A check that records a volume's drive says which drive.
func TestDriveCheck_SaysWhichDriveItRecorded(t *testing.T) {
	app, _, v, dest := oneCopy(t, Volume{Label: "Old A", Kind: "HDD"})
	rc1Folders(t, map[string]rc1Drive{dest: {"SER-OLD", "PART-OLD"}})
	res, err := app.VerifyCampaign(dest, VerifyB, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if app.Store.Volume(v.ID).Serial != "SER-OLD" {
		t.Fatal("nothing was recorded")
	}
	note, _ := res["drive_note"].(string)
	if !strings.Contains(note, "Old A") || !strings.Contains(note, "SER-OLD") {
		t.Errorf("the result does not say which drive was recorded: %q", note)
	}
}

// An export from a version without the mark gets it for a volume with no drive on record.
func TestDriveMark_ImportOfAnOlderExport(t *testing.T) {
	u := newUnkSetup(t, "", "", rc1Drive{})
	if code, _, st := u.send("mirror", true); code != 200 || st != "COMPLETED" {
		t.Fatalf("the mirror: %d %q", code, st)
	}
	exp, err := u.s.app.StructureExport(u.cid)
	if err != nil {
		t.Fatal(err)
	}
	for i := range exp.Files {
		for j := range exp.Files[i].Locations {
			exp.Files[i].Locations[j].DriveUnconfirmed = false
		}
	}
	into := dockApp(t)
	if _, err := into.ImportStructure(exp); err != nil {
		t.Fatal(err)
	}
	copies, marked := 0, 0
	for _, c := range into.Store.Chunks(0) {
		for _, cp := range c.Copies {
			copies++
			if cp.DriveUnconfirmed {
				marked++
			}
		}
	}
	if copies == 0 || marked != copies {
		t.Errorf("%d copies, %d marked", copies, marked)
	}
}

// The package list carries the count with copies on two volumes of one drive counted once.
func TestDriveCount_PackageList(t *testing.T) {
	rc1QuietDestinations(t)
	s := newIT(t)
	app := s.app
	c := app.Store.AddChunk(Chunk{Name: "PKG"})
	one := app.Store.AddVolume(Volume{Label: "One", Kind: "HDD", Serial: "SER-S", PartitionID: "PART-1"})
	two := app.Store.AddVolume(Volume{Label: "Two", Kind: "HDD", Serial: "SER-S", PartitionID: "PART-1"})
	app.Store.RecordCopy(c, one.ID, filepath.Join(t.TempDir(), "a"), true)
	app.Store.RecordCopy(c, two.ID, filepath.Join(t.TempDir(), "b"), true)
	m := s.obj("GET", "/api/chunks/"+itoa(c.ID), nil)
	if m["verified_places"] != float64(1) {
		t.Errorf("verified_places = %v, want 1", m["verified_places"])
	}
}

// Adopting: the question's read answered and the job's did not, so the copy is marked.
func TestDriveAdopt_ReadLostInTheJob(t *testing.T) {
	app := dockApp(t)
	coll := app.Store.AddCollectionKind("Loose", ArchiveSourceless)
	a := app.Store.AddVolume(Volume{Label: "A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	rc1Folders(t, map[string]rc1Drive{src: {}})
	if _, err := app.AdoptFolder(src, coll.ID, a.ID, noProgMirror, false); err != nil {
		t.Fatal(err)
	}
	for _, c := range app.Store.Chunks(coll.ID) {
		for _, cp := range c.Copies {
			if !cp.DriveUnconfirmed {
				t.Errorf("unmarked: %+v", cp)
			}
		}
	}
}

// A verify folder that is an empty mount folder until the disc is in does not stop a burn.
func TestDriveCases_BurnMountNotThereYet(t *testing.T) {
	r := newRewritable(t, true)
	mounted := false
	rc1Identity(t, func(p string) (string, string) {
		if rc1Under(p, r.disc) && mounted {
			return "", ""
		}
		return "SER-SYSTEM", "PART-SYSTEM"
	})
	r.program = func() error {
		copyFolderFiles(t, r.app.Store.Chunk(r.c.ID).StagedDir, r.disc, all)
		mounted = true
		return nil
	}
	if _, err := r.burn(t, named("DISC-A")); err != nil || r.count() != 1 {
		t.Errorf("burn: %v, %d copies", err, r.count())
	}
}

// What the page and the guides say of an old spanned set: writing the whole set again,
// after Refill staging, is what ends its "drive not confirmed" label.
func TestDriveMark_SpannedRewriteClears(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	rc1Identity(t, func(p string) (string, string) {
		if strings.Contains(p, "TAPES") {
			return "SER-A", "PART-A"
		}
		return "SER-SYSTEM", "PART-SYSTEM"
	})
	v := app.Store.AddVolume(Volume{Label: "Span", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	c, _ := privateChunk(t, app, "OLD-SET", true)
	root := filepath.Join(t.TempDir(), "TAPES")
	tapes := writeSpanSet(t, app, c.ID, root, "t", v.ID)
	c = app.Store.Chunk(c.ID)
	app.Store.SetCopyDriveMark(c, v.ID, c.Copies[0].Path, true)
	// Staging that is gone, as Refill staging needs: the refill reads every tape's files.
	staged := c.StagedDir
	if err := os.Rename(staged, staged+".aside"); err != nil {
		t.Fatal(err)
	}
	all := t.TempDir()
	for _, tape := range tapes {
		copyFolderFiles(t, filepath.Join(tape, c.Name), filepath.Join(all, filepath.Base(tape)), func(string) bool { return true })
	}
	if _, err := app.RefillStaging(c.ID, v.ID, all, noProg); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		tape := tapes[i]
		c = app.Store.Chunk(c.ID)
		var res map[string]any
		var err error
		if app.spanTargetConflict(c, filepath.Join(tape, c.Name)) != nil {
			res, err = spanWriteOver(t, app, c.ID, tape, v.ID)
		} else {
			res, err = app.SpanWriteNext(c.ID, tape, 0, 0, 0, v.ID, noProg)
		}
		if err != nil {
			t.Fatal(err)
		}
		if done, _ := res["complete"].(bool); done {
			break
		}
	}
	current := 0
	for _, cp := range app.Store.Chunk(c.ID).Copies {
		if !cp.Superseded {
			current++
			if cp.DriveUnconfirmed {
				t.Errorf("still marked: %+v", cp)
			}
		}
	}
	if current != 1 {
		t.Errorf("%d current copies", current)
	}
}
