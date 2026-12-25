//go:build !guionly

package main

// b1_credit_test.go: a copy marked "drive not confirmed" counts as a copy, but not toward
// offsite, a second kind of media or separate places until its drive is confirmed.

import (
	"strings"
	"testing"
)

// creditSetup is one archive with a package written to two drives: "Drive Home" (a hard
// drive here, checked) and "Drive Away" (an SSD offsite), whose drive cannot be read at
// write time, so its copy is marked. The profile asks for 2 copies, 2 kinds, 1 offsite.
type creditSetup struct {
	*unkSetup
	away     *Volume
	awayDest string
}

func newCreditSetup(t *testing.T) *creditSetup {
	t.Helper()
	u := newUnkSetup(t, "SER-ONE", "PART-ONE", rc1Drive{"SER-ONE", "PART-ONE"})
	c := &creditSetup{unkSetup: u, awayDest: t.TempDir()}
	store := u.s.app.Store
	c.away = store.AddVolume(Volume{Label: "Drive Away", Kind: "SSD", Serial: "SER-TWO", PartitionID: "PART-TWO"})
	loc := store.AddLocation("Elsewhere", true, "")
	store.SetVolumeLocation(c.away.ID, loc.ID)
	prof := store.AddProfile(Profile{Name: "Two apart", RequiredCopies: 2, RequiredDistinctMediaKinds: 2, RequiredOffsiteCopies: 1})
	if err := store.SetAssignment(u.cid, "", prof.ID); err != nil {
		t.Fatal(err)
	}
	rc1Folders(t, map[string]rc1Drive{u.dest: {"SER-ONE", "PART-ONE"}, c.awayDest: {}})
	if _, _, st := u.send("write", false); st != "COMPLETED" {
		t.Fatalf("write to Drive Home ended %q", st)
	}
	u.s.job(u.s.obj("POST", "/api/chunks/"+itoa(u.pid)+"/write", map[string]any{"dest_dir": c.awayDest, "volume_id": c.away.ID, "confirm_drive": true}))
	cp := store.Chunk(u.pid).Copies
	if len(cp) != 2 || cp[0].DriveUnconfirmed || !cp[1].DriveUnconfirmed {
		t.Fatalf("want a checked copy and a marked one: %+v", cp)
	}
	return c
}

// found is the protection status and detail Search shows for one of the archive's files.
func (c *creditSetup) found(t *testing.T) (status, detail string) {
	t.Helper()
	rows, err := c.s.app.Store.Search(SearchQuery{Text: "f0.txt"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("search: %d rows, %v", len(rows), err)
	}
	status, _ = rows[0]["protection_status"].(string)
	detail, _ = rows[0]["protection_detail"].(string)
	return status, detail
}

func TestDriveCredit_UnconfirmedCopyIsNotOffsiteOrASecondKind(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		c := newCreditSetup(t)
		app := c.s.app

		status, detail := c.found(t)
		if status != StatusPartial {
			t.Errorf("status %s (%s), want PARTIAL", status, detail)
		}
		for _, want := range []string{"copies ok", "1/2 kinds", "0/1 offsite", "drive not confirmed"} {
			if !strings.Contains(detail, want) {
				t.Errorf("detail %q does not say %q", detail, want)
			}
		}
		if strings.Contains(detail, "locations") {
			t.Errorf("detail %q claims a second place for a drive not confirmed", detail)
		}
		j := app.Store.packageProtection(c.cid)
		if why := j.Missing[c.pid]; !strings.Contains(why, "offsite") || !strings.Contains(why, "second kind of media") || !strings.Contains(why, "drive not confirmed") {
			t.Errorf("what is missing: %q", why)
		}
		if j.Adds[c.pid] {
			t.Error("confirming the drive would fill the gap: it must not ask for another copy")
		}
		if n := app.Store.Chunk(c.pid).VerifiedCopyCount(); n != 2 {
			t.Errorf("a marked copy still counts as a copy: %d, want 2", n)
		}

		// Reading the copy's ID on the volume's drive confirms it, and it counts in full.
		rc1Folders(t, map[string]rc1Drive{c.awayDest: {"SER-TWO", "PART-TWO"}})
		if _, err := app.VerifyCampaign(c.awayDest, VerifyB, noProg); err != nil {
			t.Fatal(err)
		}
		status, detail = c.found(t)
		if status != StatusComplete || strings.Contains(detail, "drive not confirmed") {
			t.Errorf("after the drive is confirmed: %s (%s), want COMPLETE", status, detail)
		}
	})
}

// One kind and no offsite are asked: a marked copy alone still counts as a copy on one
// kind of media, and nothing is said about the mark where it takes nothing away.
func TestDriveCredit_UnconfirmedCopyStillCounts_Control(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		u := newUnkSetup(t, "", "", rc1Drive{})
		store := u.s.app.Store
		prof := store.AddProfile(Profile{Name: "One", RequiredCopies: 1, RequiredDistinctMediaKinds: 1})
		if err := store.SetAssignment(u.cid, "", prof.ID); err != nil {
			t.Fatal(err)
		}
		if _, _, st := u.send("write", true); st != "COMPLETED" {
			t.Fatalf("write ended %q", st)
		}
		c := &creditSetup{unkSetup: u}
		status, detail := c.found(t)
		if status != StatusComplete || strings.Contains(detail, "drive not confirmed") {
			t.Errorf("%s (%s), want COMPLETE with no word about the drive", status, detail)
		}
	})
}
