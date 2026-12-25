//go:build !guionly

package main

// b1_rules_test.go: one comparison of drives for writing and checking, and the same rules
// on every path that records a copy. No test probes a real disk: the drive behind a folder
// is whatever the test says it is.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// wantMarks fails unless the package has n current copies on the volume, marked of them
// "drive not confirmed".
func wantMarks(t *testing.T, app *App, chunkID, vol, n, marked int) {
	t.Helper()
	got, gotMarked := 0, 0
	for _, cp := range app.Store.Chunk(chunkID).Copies {
		if cp.VolumeID == vol && !cp.Superseded {
			got++
			if cp.DriveUnconfirmed {
				gotMarked++
			}
		}
	}
	if got != n || gotMarked != marked {
		t.Errorf("copies on volume %d: %d with %d marked, want %d with %d marked", vol, got, gotMarked, n, marked)
	}
}

// Drives that cannot be told apart are written only as "drive not confirmed": a serial of
// all zeros or one repeated character, the same partition reporting another serial, and a
// serial two volumes hold.
func TestDriveRules_CannotTell(t *testing.T) {
	cases := []struct {
		name  string
		vols  []Volume
		drive rc1Drive
	}{
		{"all-zero serial", []Volume{{Serial: "000000000000"}}, rc1Drive{"000000000000", ""}},
		{"one repeated character", []Volume{{Serial: "FFFFFFFF"}}, rc1Drive{"FFFFFFFF", ""}},
		{"same partition, another serial", []Volume{{Serial: "SER-A", PartitionID: "PART-A"}}, rc1Drive{"BRIDGE", "PART-A"}},
		{"a serial two volumes hold", []Volume{{Serial: "SER-S"}, {Serial: "SER-S"}}, rc1Drive{"SER-S", "PART-2"}},
		{"an identity two volumes hold", []Volume{{Serial: "SER-S", PartitionID: "PART-1"}, {Serial: "SER-S", PartitionID: "PART-1"}}, rc1Drive{"SER-S", "PART-1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c, _ := privateChunk(t, app, "PKG", false)
			first := 0
			for i, v := range tc.vols {
				v.Label, v.Kind = "Volume "+itoa(i+1), "HDD"
				if id := app.Store.AddVolume(v).ID; i == 0 {
					first = id
				}
			}
			dest := t.TempDir()
			rc1Folders(t, map[string]rc1Drive{dest: tc.drive})
			if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, first, noProg); err != nil {
				t.Fatal(err)
			}
			wantMarks(t, app, c.ID, first, 1, 1)
			// A check of that copy keeps it, and keeps the mark.
			if _, err := app.VerifyChunk(c.ID, dest); err != nil {
				t.Fatal(err)
			}
			wantMarks(t, app, c.ID, first, 1, 1)
			if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 1 {
				t.Errorf("the check must still credit the copy: %d verified", n)
			}
		})
	}
}

// A folder on the system disk, a source disk or another volume's drive is refused for
// every kind of volume, discs and tape too.
func TestDriveRules_FoldersNoVolumeCanBeOn(t *testing.T) {
	cases := []struct {
		name  string
		vol   Volume
		drive rc1Drive
	}{
		{"disc volume, system disk", Volume{Label: "Disc 1", Kind: "OPTICAL"}, rc1Drive{"SER-SYSTEM", "PART-SYSTEM"}},
		{"tape volume, system disk", Volume{Label: "Tape 1", Kind: "TAPE"}, rc1Drive{"SER-SYSTEM", "PART-SYSTEM"}},
		{"disc volume, another volume's drive", Volume{Label: "Disc 1", Kind: "OPTICAL"}, rc1Drive{"SER-B", "PART-B"}},
		{"no identity, another partition of the system disk", Volume{Label: "Old A", Kind: "HDD"}, rc1Drive{"SER-SYSTEM", "PART-D"}},
		{"another serial, another partition of the system disk", Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"}, rc1Drive{"SER-SYSTEM", "PART-D"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c, _ := privateChunk(t, app, "PKG", false)
			v := app.Store.AddVolume(tc.vol)
			app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
			dest := t.TempDir()
			rc1Folders(t, map[string]rc1Drive{dest: tc.drive})
			if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, v.ID, noProg); err == nil {
				t.Error("the write went through")
			}
			if files := rc1Files(t, dest); len(files) != 0 {
				t.Errorf("files were written: %v", files)
			}
			wantMarks(t, app, c.ID, v.ID, 0, 0)
		})
	}
}

// Control: a disc volume takes a folder on a disc.
func TestDriveRules_DiscFolderOnItsOwnDrive_Control(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "PKG", false)
	v := app.Store.AddVolume(Volume{Label: "Disc 1", Kind: "OPTICAL"})
	dest := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{dest: {}})
	if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, v.ID, noProg); err != nil {
		t.Fatal(err)
	}
	wantMarks(t, app, c.ID, v.ID, 1, 0)
}

// Adopting asks about a drive that cannot be told, before it makes a volume, and stores
// the mark once confirmed.
func TestDriveRules_AdoptAsksAndMarks(t *testing.T) {
	for _, route := range []string{"adopt-folder", "adopt"} {
		t.Run(route, func(t *testing.T) {
			u := newUnkSetup(t, "SER-ONE", "PART-ONE", rc1Drive{})
			var path string
			var body map[string]any
			var coll *Collection
			if route == "adopt-folder" {
				coll = u.s.app.Store.AddCollectionKind("Loose", ArchiveSourceless)
				writeTree(t, u.dest, map[string]string{"l.txt": "loose\n"})
				path, body = "/api/collections/"+itoa(coll.ID)+"/adopt-folder", map[string]any{"path": u.dest}
			} else {
				if code, _, st := u.send("write", true); code != 200 || st != "COMPLETED" {
					t.Fatalf("the write: %d %q", code, st)
				}
				coll = u.s.app.Store.AddCollection("Found")
				path, body = "/api/adopt", map[string]any{"mount_path": u.dest, "collection_id": coll.ID}
				other := u.s.app.Store.AddCollection("Holder")
				_ = other
				for _, c := range u.s.app.Store.Chunks(u.cid) { // forget it, so adopting finds it new
					c.EncHash = "none"
					c.Copies = nil
					u.s.app.Store.UpdateChunk(c)
				}
			}
			volumes := len(u.s.app.Store.Volumes())
			body["new_volume"] = map[string]any{"label": "Found Drive", "kind": "HDD"}
			m := u.s.obj("POST", path, body)
			if u.s.status(m) != 409 || m["code"] != driveCodeUnconfirmed {
				t.Fatalf("an unidentified drive must be asked about; got %v", m)
			}
			if n := len(u.s.app.Store.Volumes()); n != volumes {
				t.Errorf("the refused request left %d new volume(s)", n-volumes)
			}
			delete(body, "new_volume")
			body["volume_id"], body["confirm_drive"] = u.vol.ID, true
			m = u.s.obj("POST", path, body)
			jid, ok := m["job_id"].(float64)
			if !ok {
				t.Fatalf("the confirmed request must start: %v", m)
			}
			if st, label := rc1JobEnd(u.s, jid); st != "COMPLETED" {
				t.Fatalf("the job: %s %s", st, label)
			}
			found, marked := 0, 0
			for _, c := range u.s.app.Store.Chunks(coll.ID) {
				for _, cp := range c.Copies {
					if cp.VolumeID == u.vol.ID {
						found++
						if cp.DriveUnconfirmed {
							marked++
						}
					}
				}
			}
			if found == 0 || found != marked {
				t.Errorf("adopted copies: %d, marked %d; want every one marked", found, marked)
			}
		})
	}
}

// Adopting or docking a folder on the system disk is refused, even confirmed, and leaves
// no record and no volume behind.
func TestDriveRules_AdoptAndDockFromTheSystemDiskAreRefused(t *testing.T) {
	rc1QuietDestinations(t)
	s := newIT(t)
	s.setConfig(nil)
	coll := s.app.Store.AddCollectionKind("Loose", ArchiveSourceless)
	v := s.app.Store.AddVolume(Volume{Label: "Old A", Kind: "HDD"})
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"a.txt": "alpha\n"})
	rc1Folders(t, nil)
	ds, err := s.app.StartDockSession(nil)
	if err != nil {
		t.Fatal(err)
	}
	volumes := len(s.app.Store.Volumes())
	for _, r := range []struct {
		path string
		body map[string]any
	}{
		{"/api/collections/" + itoa(coll.ID) + "/adopt-folder", map[string]any{"path": dir, "volume_id": v.ID, "confirm_drive": true}},
		{"/api/adopt", map[string]any{"mount_path": dir, "collection_id": coll.ID, "volume_id": v.ID, "confirm_drive": true}},
		{"/api/dock/session/" + itoa(ds.ID) + "/ingest", map[string]any{"mount_path": dir, "serial": "SER-X"}},
	} {
		if m := s.obj("POST", r.path, r.body); s.status(m) != 409 || !strings.Contains(toJSONText(m), "system disk") {
			t.Errorf("%s: want the system disk refused, got %v", r.path, m)
		}
	}
	if n := len(s.app.Store.Chunks(coll.ID)); n != 0 {
		t.Errorf("%d record(s) were made", n)
	}
	if n := len(s.app.Store.Volumes()); n != volumes {
		t.Errorf("%d volume(s) were made", n-volumes)
	}
}

// Running a saved plan checks the destination's drive, and records the identity of the
// volume it makes.
func TestDriveRules_PlanDestination(t *testing.T) {
	setup := func(t *testing.T) (app *App, p *Plan, coll *Collection, mount, dest string) {
		app = dockApp(t)
		src := t.TempDir()
		writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
		mount, dest = t.TempDir(), t.TempDir()
		coll = app.Store.AddCollection("Photos")
		if _, _, err := app.ScanFolder(coll.ID, src, noProgMirror); err != nil {
			t.Fatal(err)
		}
		p = compiledPlanForTest(t, app, mount, "SER-M", map[string]string{"a.txt": "alpha\n"}, map[string]string{"a.txt": "x/a.txt"}, dest)
		return app, p, coll, mount, dest
	}
	t.Run("another volume's drive is refused", func(t *testing.T) {
		app, p, coll, mount, dest := setup(t)
		rc1Folders(t, map[string]rc1Drive{mount: {"SER-M", "PART-M"}, dest: {"SER-B", "PART-B"}})
		a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
		app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
		if _, err := app.Store.EditPlan(p.ID, PlanChange{}, func(q *Plan) { q.DestVolumeID, q.ArchiveIDs = a.ID, []int{coll.ID} }); err != nil {
			t.Fatal(err)
		}
		if _, err := app.ExecutePlanFromDrive(p.ID, mount, "SER-M", noProgMirror); err == nil || !strings.Contains(err.Error(), "Passport B") {
			t.Errorf("running the plan onto drive B for volume A: %v", err)
		}
		if files := rc1Files(t, dest); len(files) != 0 {
			t.Errorf("files were written: %v", files)
		}
	})
	t.Run("a new volume gets the drive", func(t *testing.T) {
		app, p, coll, mount, dest := setup(t)
		rc1Folders(t, map[string]rc1Drive{mount: {"SER-M", "PART-M"}, dest: {"SER-D", "PART-D"}})
		if _, err := app.Store.EditPlan(p.ID, PlanChange{}, func(q *Plan) { q.ArchiveIDs = []int{coll.ID} }); err != nil {
			t.Fatal(err)
		}
		if _, err := app.ExecutePlanFromDrive(p.ID, mount, "SER-M", noProgMirror); err != nil {
			t.Fatal(err)
		}
		v := app.Store.Volume(app.Store.Plan(p.ID).DestVolumeID)
		if v == nil || v.Serial != "SER-D" || v.PartitionID != "PART-D" {
			t.Errorf("the destination volume has no drive on record: %+v", v)
		}
	})
}

// A drive swapped after the job started is noticed: the job fails and records nothing.
func TestDriveRules_DriveSwappedDuringTheJob(t *testing.T) {
	for _, kind := range []string{"write", "mirror", "changes"} {
		t.Run(kind, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c, _ := privateChunk(t, app, "PKG", false)
			src := t.TempDir()
			writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
			coll := app.Store.AddCollection("Photos")
			if _, _, err := app.ScanFolder(coll.ID, src, noProgMirror); err != nil {
				t.Fatal(err)
			}
			a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
			dest := t.TempDir()
			swapped := false
			rc1Identity(t, func(p string) (string, string) {
				if !rc1Under(p, dest) {
					return "SER-SYSTEM", "PART-SYSTEM"
				}
				if swapped {
					return "SER-B", "PART-B"
				}
				return "SER-A", "PART-A"
			})
			swap := func(float64, string) { swapped = true }
			var err error
			switch kind {
			case "write":
				_, err = app.WriteChunk(c.ID, dest, 0, 0, 0, a.ID, swap)
			case "mirror":
				_, err = app.MirrorToVolume(coll.ID, nil, dest, a.ID, 0, "", swap)
			case "changes":
				_, err = app.BackupChanges(coll.ID, nil, a.ID, "", "mirror", dest, 0, "", swap)
			}
			if err == nil {
				t.Error("the job went through")
			}
			for _, ch := range app.Store.Chunks(0) {
				if n := rc1CopiesOn(ch, a.ID); n != 0 {
					t.Errorf("%s: %d copy(ies) recorded", ch.Name, n)
				}
			}
		})
	}
}

// In a mirror to several drives, one yes covers only the drives the question named.
func TestDriveRules_MirrorConfirmsPerTarget(t *testing.T) {
	u := newUnkSetup(t, "SER-ONE", "PART-ONE", rc1Drive{})
	two := u.s.app.Store.AddVolume(Volume{Label: "Drive Two", Kind: "HDD", Serial: "SER-TWO", PartitionID: "PART-TWO"})
	d2 := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{u.dest: {}, d2: {}})
	send := func(topYes, oneYes, twoYes bool) (int, map[string]any) {
		// Sent straight to the server: the shared helper would answer for every target.
		m := u.s.obj("POST", "/api/mirror", map[string]any{"collection_id": u.cid, "confirm_drive": topYes, "targets": []any{
			map[string]any{"dest_dir": u.dest, "volume_id": u.vol.ID, "confirm_drive": oneYes},
			map[string]any{"dest_dir": d2, "volume_id": two.ID, "confirm_drive": twoYes}}})
		return u.s.status(m), m
	}
	code, m := send(false, false, false)
	why, _ := m["error"].(string)
	if code != 409 || !strings.Contains(why, "Drive One") || !strings.Contains(why, "Drive Two") {
		t.Fatalf("the question must name both drives: %d %v", code, m)
	}
	if code, m = send(true, false, false); code != 409 {
		t.Errorf("one yes for the request must not cover two drives: %d %v", code, m)
	}
	code, m = send(false, true, false)
	why, _ = m["error"].(string)
	if code != 409 || strings.Contains(why, "Drive One") || !strings.Contains(why, "Drive Two") {
		t.Errorf("the question must name the drive still unanswered: %d %v", code, m)
	}
	if code, m = send(false, true, true); code != 200 {
		t.Fatalf("both confirmed: %d %v", code, m)
	}
	for _, j := range m["jobs"].([]any) {
		rc1JobEnd(u.s, j.(map[string]any)["job_id"].(float64))
	}
}

// A refused spanned write or adopt leaves no volume behind.
func TestDriveRules_RefusalLeavesNoVolume(t *testing.T) {
	u := newUnkSetup(t, "SER-ONE", "PART-ONE", rc1Drive{"SER-ONE", "PART-ONE"})
	coll := u.s.app.Store.AddCollectionKind("Loose", ArchiveSourceless)
	writeTree(t, u.dest, map[string]string{"l.txt": "loose\n"})
	before := len(u.s.app.Store.Volumes())
	again := map[string]any{"label": "Again", "kind": "HDD"}
	for _, r := range []struct {
		path string
		body map[string]any
	}{
		{"/api/collections/" + itoa(coll.ID) + "/adopt-folder", map[string]any{"path": u.dest, "new_volume": again}},
		{"/api/adopt", map[string]any{"mount_path": u.dest, "collection_id": coll.ID, "new_volume": again}},
		{"/api/chunks/" + itoa(u.pid) + "/span-write", map[string]any{"dest_dir": u.dest, "new_volume": again}},
	} {
		if m := u.s.obj("POST", r.path, r.body); u.s.status(m) != 409 {
			t.Errorf("%s: want a refusal, got %v", r.path, m)
		}
		if n := len(u.s.app.Store.Volumes()); n != before {
			t.Errorf("%s: the refused request left %d new volume(s)", r.path, n-before)
		}
	}
}

// Two volumes already on record for one drive count as one copy.
func TestDriveRules_OneDriveCountsOnce(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	coll := app.Store.AddCollection("Photos")
	if _, _, err := app.ScanFolder(coll.ID, src, noProgMirror); err != nil {
		t.Fatal(err)
	}
	prof := app.Store.AddProfile(Profile{Name: "Two", RequiredCopies: 2, RequiredDistinctMediaKinds: 1})
	app.Store.SetAssignment(coll.ID, "", prof.ID)
	one := app.Store.AddVolume(Volume{Label: "One", Kind: "HDD", Serial: "SER-S", PartitionID: "PART-1"})
	two := app.Store.AddVolume(Volume{Label: "Two", Kind: "HDD", Serial: "SER-S", PartitionID: "PART-1"})
	root := t.TempDir()
	d1, d2 := filepath.Join(root, "x"), filepath.Join(root, "y")
	rc1Folders(t, map[string]rc1Drive{root: {"SER-S", "PART-1"}})
	for _, w := range []struct {
		dir string
		vol int
	}{{d1, one.ID}, {d2, two.ID}} {
		if err := os.MkdirAll(w.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := app.MirrorToVolume(coll.ID, nil, w.dir, w.vol, 0, "", noProgMirror); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := app.Store.Search(SearchQuery{Text: "a.txt"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("search: %v %v", rows, err)
	}
	if detail := rows[0]["protection_detail"]; !strings.Contains(toJSONText(map[string]any{"d": detail}), "1/2") {
		t.Errorf("one drive must count as one copy: %v", detail)
	}
}
