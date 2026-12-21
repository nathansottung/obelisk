//go:build !guionly && windows

package main

import (
	"path/filepath"
	"syscall"
	"testing"
)

// lockFile opens a file with no sharing, as another program holding it would.
func lockFile(t *testing.T, path string) func() {
	t.Helper()
	p, _ := syscall.UTF16PtrFromString(path)
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return func() { syscall.CloseHandle(h) }
}

// A payload another program has open cannot be read: it is not damaged and not failed.
func TestDamaged_LockedPayloadIsNotAFailedCheck(t *testing.T) {
	r := newDamageRig(t, "LOCK-1", 1)
	unlock := lockFile(t, findPayload(r.dirs[0], r.c))
	res, err := r.app.VerifyCampaign(r.dirs[0], "B", noProg)
	vres, verr := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	if verr == nil {
		t.Errorf("Verify medium read a locked file: %v", vres)
	}
	rows := res["results"].([]map[string]any)
	if res["damaged"] != 0 || rows[0]["unreadable"] != true {
		t.Errorf("campaign: %v", jj(res))
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Errorf("a locked file failed the copy")
	}
	if m := r.chunk(); m["status"] != "VERIFIED" || m["check_note"] != nil {
		t.Errorf("status %v note %v", m["status"], m["check_note"])
	}
}

func TestDamaged_LockedMirrorFileIsNotAFailedCheck(t *testing.T) {
	r, da, _ := mirrorRig(t, "LOCK-2")
	unlock := lockFile(t, filepath.Join(da, "f.txt"))
	res, err := r.app.VerifyMirrorVolume(r.vols[0].ID, "", "B", noProg)
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	if res["all_ok"] != false || res["unreadable"] != 1 {
		t.Errorf("%v", jj(res))
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Error("a locked file failed the mirror copy")
	}
}
