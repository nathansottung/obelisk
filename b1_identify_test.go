//go:build !guionly

package main

// b1_identify_test.go: a drive identity is recorded on one volume only.

import (
	"strings"
	"testing"
)

func TestDriveIdentity_OneDriveOneVolume(t *testing.T) {
	prev := deviceIdentityOf
	t.Cleanup(func() { deviceIdentityOf = prev })
	deviceIdentityOf = func(string) (DeviceIdentity, error) {
		return DeviceIdentity{Serial: "SER-A", Partition: "PART-A"}, nil
	}
	rc1QuietDestinations(t)
	s := newIT(t)
	rc1Folders(t, map[string]rc1Drive{})
	mount := t.TempDir()
	first := s.obj("POST", "/api/volumes", map[string]any{"label": "Elements A", "kind": "HDD", "mount_path": mount})
	if s.status(first) != 200 {
		t.Fatalf("the first volume: %v", first)
	}
	again := s.obj("POST", "/api/volumes", map[string]any{"label": "Again", "kind": "HDD", "mount_path": mount})
	if s.status(again) != 409 || !strings.Contains(toJSONText(again), "Elements A") {
		t.Errorf("a second volume for the drive must be refused, naming the first: %v", again)
	}
	if n := len(s.app.Store.Volumes()); n != 1 {
		t.Errorf("%d volumes, want 1", n)
	}
	other := s.app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD"})
	m := s.obj("POST", "/api/volumes/"+itoa(other.ID)+"/identify", map[string]any{"mount_path": mount})
	if s.status(m) != 409 || !strings.Contains(toJSONText(m), "Elements A") {
		t.Errorf("identify with another volume's drive must be refused, naming it: %v", m)
	}
	if v := s.app.Store.Volume(other.ID); v.Serial != "" || v.PartitionID != "" {
		t.Errorf("the refused identify changed the volume: %+v", v)
	}
	deviceIdentityOf = func(string) (DeviceIdentity, error) {
		return DeviceIdentity{Serial: "SER-SYSTEM", Partition: "PART-D"}, nil
	}
	m = s.obj("POST", "/api/volumes/"+itoa(other.ID)+"/identify", map[string]any{"mount_path": mount})
	if s.status(m) != 409 || !strings.Contains(toJSONText(m), "system disk") {
		t.Errorf("identify on the system disk must be refused: %v", m)
	}
}

// The way out for a volume with no drive on record: Detect drive identity, then verify.
func TestDriveIdentity_DetectThenVerifyClearsTheMark(t *testing.T) {
	prev := deviceIdentityOf
	t.Cleanup(func() { deviceIdentityOf = prev })
	deviceIdentityOf = func(string) (DeviceIdentity, error) {
		return DeviceIdentity{Serial: "SER-ONE", Partition: "PART-ONE"}, nil
	}
	u := newUnkSetup(t, "", "", rc1Drive{})
	if code, _, st := u.send("write", true); code != 200 || st != "COMPLETED" {
		t.Fatalf("the write: %d %q", code, st)
	}
	rc1Folders(t, map[string]rc1Drive{u.dest: {"SER-ONE", "PART-ONE"}})
	if m := u.s.obj("POST", "/api/volumes/"+itoa(u.vol.ID)+"/identify", map[string]any{"mount_path": u.dest}); u.s.status(m) != 200 {
		t.Fatalf("identify: %v", m)
	}
	if _, err := u.s.app.VerifyCampaign(u.dest, VerifyB, noProg); err != nil {
		t.Fatal(err)
	}
	if _, marked := u.marked(t); marked != 0 {
		t.Errorf("%d copy(ies) still marked", marked)
	}
}
