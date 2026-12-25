//go:build !guionly

package main

// b1_matrix_test.go: the five cases (absent drive, swapped drive, two volumes on one
// disk, hidden serial, a volume from before drive identities) for each request that
// copies to a drive: package write, Mirror and Back up changes. A burn has its own cases
// at the end. No test probes a real disk.

import (
	"strings"
	"testing"
)

func TestDriveCases_EveryCopyRequest(t *testing.T) {
	system := rc1Drive{"SER-SYSTEM", "PART-SYSTEM"}
	cases := []struct {
		name                   string
		volSerial, volPart     string
		drive                  rc1Drive
		refused, asked         bool // refused outright; or asked once, then marked
		otherSerial, otherPart string
		says                   string
	}{
		{name: "absent drive", volSerial: "SER-ONE", volPart: "PART-ONE", drive: system, refused: true, says: "isn't plugged in"},
		{name: "swapped drive", volSerial: "SER-ONE", volPart: "PART-ONE", drive: rc1Drive{"SER-TWO", "PART-TWO"},
			otherSerial: "SER-TWO", otherPart: "PART-TWO", refused: true, says: "Drive Two"},
		{name: "two volumes on one disk", volSerial: "SER-D", volPart: "PART-1", drive: rc1Drive{"SER-D", "PART-2"},
			otherSerial: "SER-D", otherPart: "PART-2", refused: true, says: "Drive Two"},
		{name: "hidden serial", volSerial: "SER-ONE", drive: rc1Drive{}, asked: true},
		{name: "volume from before", drive: rc1Drive{"SER-ONE", "PART-ONE"}, asked: true},
		{name: "volume from before, drive absent", drive: system, refused: true, says: "isn't plugged in"},
	}
	for _, tc := range cases {
		for _, kind := range unkKinds {
			t.Run(tc.name+"/"+kind, func(t *testing.T) {
				onEachEngine(t, func(t *testing.T) {
					u := newUnkSetup(t, tc.volSerial, tc.volPart, tc.drive)
					if tc.otherSerial != "" {
						u.s.app.Store.AddVolume(Volume{Label: "Drive Two", Kind: "HDD", Serial: tc.otherSerial, PartitionID: tc.otherPart})
					}
					code, body, _ := u.send(kind, false)
					if code != 409 {
						t.Fatalf("want a refusal or a question, got %d %v", code, body)
					}
					if tc.asked != (body["code"] == driveCodeUnconfirmed) {
						t.Fatalf("code %v, asked=%v", body["code"], tc.asked)
					}
					if why := toJSONText(body); tc.says != "" && !strings.Contains(why, tc.says) {
						t.Errorf("the refusal must say %q: %s", tc.says, why)
					}
					if n := u.filesAtDest(t); n != 0 {
						t.Errorf("wrote %d file(s)", n)
					}
					code, body, st := u.send(kind, true)
					copies, marked := u.marked(t)
					if tc.refused {
						if code != 409 || copies != 0 {
							t.Errorf("a yes must not get past a refusal: %d %v, %d copy(ies)", code, body, copies)
						}
						return
					}
					if code != 200 || st != "COMPLETED" || copies == 0 || marked != copies {
						t.Errorf("confirmed: %d %v job %q, %d copies, %d marked", code, body, st, copies, marked)
					}
				})
			})
		}
	}
}

// A burn has no drive serial to compare: a disc is told by its copy ID. What can still be
// told is a verify folder on the system disk or on another volume's drive.
func TestDriveCases_Burn(t *testing.T) {
	for _, tc := range []struct {
		name  string
		drive rc1Drive
		bv    BurnVolume
		ok    bool
	}{
		{"verify folder on the system disk", rc1Drive{"SER-SYSTEM", "PART-SYSTEM"}, named("DISC-A"), false},
		{"verify folder on the system disk, no volume", rc1Drive{"SER-SYSTEM", "PART-SYSTEM"}, BurnVolume{}, false},
		{"verify folder on another volume's drive", rc1Drive{"SER-B", "PART-B"}, named("DISC-A"), false},
		{"a disc", rc1Drive{}, named("DISC-A"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRewritable(t, true)
			r.app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
			rc1Folders(t, map[string]rc1Drive{r.disc: tc.drive})
			_, err := r.burn(t, tc.bv)
			if (err == nil) != tc.ok {
				t.Fatalf("burn: %v, want ok=%v", err, tc.ok)
			}
			if n := r.count(); (n == 1) != tc.ok {
				t.Errorf("%d verified copies", n)
			}
		})
	}
	t.Run("the folder changes drive during the burn", func(t *testing.T) {
		r := newRewritable(t, true)
		drive := rc1Drive{}
		rc1Identity(t, func(p string) (string, string) {
			if rc1Under(p, r.disc) {
				return drive.serial, drive.part
			}
			return "SER-SYSTEM", "PART-SYSTEM"
		})
		r.program = func() error {
			copyFolderFiles(t, r.app.Store.Chunk(r.c.ID).StagedDir, r.disc, all)
			drive = rc1Drive{"SER-SYSTEM", "PART-SYSTEM"}
			return nil
		}
		if _, err := r.burn(t, named("DISC-A")); err == nil {
			t.Error("the burn went through")
		}
		if n := r.count(); n != 0 {
			t.Errorf("%d verified copies", n)
		}
	})
}
