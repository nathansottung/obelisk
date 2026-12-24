//go:build !guionly

package main

// b1_unconfirmed_test.go: when a drive cannot be identified (the drive hides its serial,
// or the volume was registered without one), the first request is refused with the code
// "drive_unconfirmed"; the request sent again with confirm_drive goes through, and the
// copy is stored as "drive not confirmed". Where the drive is known and the same, nothing
// is asked and nothing is marked. Package write, Mirror and Back up changes all do this,
// on both catalog engines.

import (
	"strings"
	"testing"
)

// unkSetup is a built package and a scanned archive with one volume, and the folder
// the drive is mounted at.
type unkSetup struct {
	s    *itServer
	cid  int
	pid  int
	vol  *Volume
	dest string
}

// newUnkSetup makes a volume with the identity given (empty: none) and a folder whose
// drive reads as target (empty: cannot be read).
func newUnkSetup(t *testing.T, volSerial, volPart string, target rc1Drive) *unkSetup {
	t.Helper()
	rc1QuietDestinations(t)
	s := newIT(t)
	s.setConfig(nil)
	src := s.makeSource(map[string][]byte{"f0.txt": []byte("zero\n"), "f1.txt": []byte("one\n")})
	pkg := s.scanPlanBuild(src, 1, false, 10)
	u := &unkSetup{s: s, pid: int(pkg["id"].(float64)), dest: t.TempDir()}
	u.cid = int(pkg["collection_id"].(float64))
	u.vol = s.app.Store.AddVolume(Volume{Label: "Drive One", Kind: "HDD", Serial: volSerial, PartitionID: volPart})
	rc1Folders(t, map[string]rc1Drive{u.dest: target})
	return u
}

// send makes the request of that kind, and returns the HTTP status, the body, and the
// status of the job it started ("" when none started).
func (u *unkSetup) send(kind string, confirm bool) (int, map[string]any, string) {
	var m map[string]any
	switch kind {
	case "write":
		m = u.s.obj("POST", "/api/chunks/"+itoa(u.pid)+"/write", map[string]any{"dest_dir": u.dest, "volume_id": u.vol.ID, "confirm_drive": confirm})
	case "mirror":
		m = u.s.obj("POST", "/api/mirror", map[string]any{"collection_id": u.cid, "confirm_drive": confirm,
			"targets": []any{map[string]any{"dest_dir": u.dest, "volume_id": u.vol.ID}}})
	case "changes":
		m = u.s.obj("POST", "/api/collections/"+itoa(u.cid)+"/backup-changes", map[string]any{
			"volume_id": u.vol.ID, "mode": "mirror", "dest_dir": u.dest, "confirm_drive": confirm})
	}
	code := u.s.status(m)
	if code != 200 {
		return code, m, ""
	}
	if jobs, _ := m["jobs"].([]any); len(jobs) > 0 {
		m, _ = jobs[0].(map[string]any)
	}
	if jid, ok := m["job_id"].(float64); ok {
		st, _ := rc1JobEnd(u.s, jid)
		return code, m, st
	}
	return code, m, ""
}

// marked reports the copies on the volume in what the catalog holds on disk, and how
// many of them are marked "drive not confirmed".
func (u *unkSetup) marked(t *testing.T) (copies, unconfirmed int) {
	t.Helper()
	for _, c := range persistedCatalog(t, u.s.dataDir).Chunks {
		for _, cp := range c.Copies {
			if cp.VolumeID == u.vol.ID && !cp.Superseded {
				copies++
				if cp.DriveUnconfirmed {
					unconfirmed++
				}
			}
		}
	}
	return copies, unconfirmed
}

func (u *unkSetup) filesAtDest(t *testing.T) int { return len(rc1Files(t, u.dest)) }

var unkKinds = []string{"write", "mirror", "changes"}

// A volume with no identity, written to a drive that cannot be read: refused once with
// a clear code, nothing written; sent again with the confirmation it goes through, and
// the stored copy says the drive is not confirmed.
func TestDriveConfirm_UnknownDriveAsksOnceAndMarksTheCopy(t *testing.T) {
	for _, kind := range unkKinds {
		for _, volKnown := range []bool{false, true} {
			name := kind + " volume without identity"
			serial, part := "", ""
			if volKnown {
				name, serial, part = kind+" volume with identity, drive unreadable", "SER-ONE", "PART-ONE"
			}
			t.Run(name, func(t *testing.T) {
				onEachEngine(t, func(t *testing.T) {
					u := newUnkSetup(t, serial, part, rc1Drive{})
					code, body, _ := u.send(kind, false)
					if code != 409 || body["code"] != "drive_unconfirmed" {
						t.Fatalf("an unidentified drive must be refused with code drive_unconfirmed; got %d %v", code, body)
					}
					if msg, _ := body["error"].(string); !strings.Contains(msg, "Drive One") {
						t.Errorf("the refusal must name the volume; got %q", msg)
					}
					if n := u.filesAtDest(t); n != 0 {
						t.Errorf("the refused request wrote %d file(s)", n)
					}
					if n, _ := u.marked(t); n != 0 {
						t.Errorf("the refused request recorded %d copy(ies)", n)
					}
					code, body, st := u.send(kind, true)
					if code != 200 || st != "COMPLETED" {
						t.Fatalf("the confirmed request must go through; got %d %v job %q", code, body, st)
					}
					copies, unconfirmed := u.marked(t)
					if copies == 0 || unconfirmed != copies {
						t.Errorf("the stored copy must be marked drive not confirmed: %d copies, %d marked", copies, unconfirmed)
					}
				})
			})
		}
	}
}

// Control: where the drive reads as the volume's own drive, nothing is asked and the copy
// is not marked.
func TestDriveConfirm_KnownSameDriveAsksNothing_Control(t *testing.T) {
	for _, kind := range unkKinds {
		t.Run(kind, func(t *testing.T) {
			onEachEngine(t, func(t *testing.T) {
				u := newUnkSetup(t, "SER-ONE", "PART-ONE", rc1Drive{"SER-ONE", "PART-ONE"})
				code, body, st := u.send(kind, false)
				if code != 200 || st != "COMPLETED" {
					t.Fatalf("a request to the volume's own drive must go through unasked; got %d %v job %q", code, body, st)
				}
				copies, unconfirmed := u.marked(t)
				if copies == 0 || unconfirmed != 0 {
					t.Errorf("a confirmed drive must not be marked: %d copies, %d marked", copies, unconfirmed)
				}
			})
		})
	}
}

// The app itself refuses nothing for an unidentified drive (the question is the page's);
// it records the copy as not confirmed.
func TestDriveConfirm_AppRecordsUnconfirmedCopy(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, _ := privateChunk(t, app, "UNK-PKG", false)
		v := app.Store.AddVolume(Volume{Label: "Drive One", Kind: "HDD"})
		dest := t.TempDir()
		rc1Folders(t, map[string]rc1Drive{dest: {}})
		if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, v.ID, noProg); err != nil {
			t.Fatal(err)
		}
		got := app.Store.Chunk(c.ID)
		if len(got.Copies) != 1 || !got.Copies[0].DriveUnconfirmed || got.VerifiedCopyCount() != 1 {
			t.Errorf("want one counted copy marked drive not confirmed: %+v", got.Copies)
		}
	})
}

// An older volume (no drive identity) with a copy that is not marked takes the drive read
// the next time a full check finds the copy's own ID file on it. A copy that IS marked
// "drive not confirmed" never teaches the volume a drive: it was never shown to be on that
// volume. Nothing is filled in by a check that cannot read the drive.
func TestDriveConfirm_CopyIDReadFillsIdentityOnlyFromAnUnmarkedCopy(t *testing.T) {
	for _, marked := range []bool{false, true} {
		t.Run(map[bool]string{false: "unmarked copy of an older volume", true: "marked copy of an older volume"}[marked], func(t *testing.T) {
			onEachEngine(t, func(t *testing.T) {
				app, _ := newTestApp(t, nativeTools(t))
				c, _ := privateChunk(t, app, "FILL-PKG", false)
				v := app.Store.AddVolume(Volume{Label: "Old Drive", Kind: "HDD"}) // from before identities
				dest := t.TempDir()
				rc1Folders(t, map[string]rc1Drive{dest: {}})
				if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, v.ID, noProg); err != nil {
					t.Fatal(err)
				}
				if !marked { // a copy written before the mark existed
					app.Store.SetCopyDriveMark(app.Store.Chunk(c.ID), v.ID, app.Store.Chunk(c.ID).Copies[0].Path, false)
				}
				// A check that cannot read the drive changes nothing.
				if _, err := app.VerifyCampaign(dest, VerifyB, noProg); err != nil {
					t.Fatal(err)
				}
				if got := app.Store.Volume(v.ID); got.Serial != "" || got.PartitionID != "" {
					t.Fatalf("a check that could not read the drive must change nothing: %+v", got)
				}
				rc1Folders(t, map[string]rc1Drive{dest: {"SER-OLD", "PART-OLD"}})
				if _, err := app.VerifyCampaign(dest, VerifyB, noProg); err != nil {
					t.Fatal(err)
				}
				got := app.Store.Volume(v.ID)
				// Every current copy on the volume was found, by its ID, on this drive, so
				// the volume takes it, marked or not, and the mark clears.
				if got.Serial != "SER-OLD" || got.PartitionID != "PART-OLD" {
					t.Errorf("the copy's ID read must give the volume the drive: %+v", got)
				}
				if app.Store.Chunk(c.ID).Copies[0].DriveUnconfirmed {
					t.Errorf("a whole copy read on the volume's drive must lose the mark")
				}
			})
		})
	}
}

// A marked copy on a volume that HAS a drive on record loses the mark when its ID is read
// on that drive.
func TestDriveConfirm_MarkClearsWhenReadOnTheVolumesDrive(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, _ := privateChunk(t, app, "CLEAR-PKG", false)
		v := app.Store.AddVolume(Volume{Label: "Drive One", Kind: "HDD", Serial: "SER-ONE", PartitionID: "PART-ONE"})
		dest := t.TempDir()
		rc1Folders(t, map[string]rc1Drive{dest: {}}) // unreadable at write time: marked
		if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, v.ID, noProg); err != nil {
			t.Fatal(err)
		}
		rc1Folders(t, map[string]rc1Drive{dest: {"SER-ONE", "PART-ONE"}})
		if _, err := app.VerifyCampaign(dest, VerifyB, noProg); err != nil {
			t.Fatal(err)
		}
		if cp := app.Store.Chunk(c.ID).Copies[0]; cp.DriveUnconfirmed {
			t.Errorf("the mark must clear once the copy's ID is read on the volume's drive: %+v", cp)
		}
	})
}

// A copy's ID read on a drive that is NOT the volume's drive neither fills nor clears
// anything.
func TestDriveConfirm_OtherDriveDoesNotConfirm(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, _ := privateChunk(t, app, "NOFILL-PKG", false)
		v := app.Store.AddVolume(Volume{Label: "Drive One", Kind: "HDD", Serial: "SER-ONE", PartitionID: "PART-ONE"})
		dest := t.TempDir()
		rc1Folders(t, map[string]rc1Drive{dest: {}}) // unreadable at write time: marked
		if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, v.ID, noProg); err != nil {
			t.Fatal(err)
		}
		rc1Folders(t, map[string]rc1Drive{dest: {"SER-OTHER", "PART-OTHER"}})
		_, _ = app.VerifyCampaign(dest, VerifyB, noProg)
		if got := app.Store.Volume(v.ID); got.Serial != "SER-ONE" {
			t.Errorf("another drive's identity was written into the volume: %+v", got)
		}
		if cp := app.Store.Chunk(c.ID).Copies[0]; !cp.DriveUnconfirmed {
			t.Errorf("a different drive must not clear the mark: %+v", cp)
		}
	})
}
