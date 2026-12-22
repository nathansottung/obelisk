//go:build !guionly && windows

package main

import (
	"os"
	"syscall"
	"testing"
	"unsafe"
)

// sampleDriveErr is what this system reports when the drive cannot read a sector (a CRC error).
var sampleDriveErr error = syscall.Errno(23)

// lockRange locks part of a file, as a bad region reads: the read of that part fails.
func lockRange(t *testing.T, p string, off uint32) func() {
	t.Helper()
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	ov := &syscall.Overlapped{Offset: off}
	r, _, e := syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx").Call(f.Fd(), 3, 0, 512, 0, uintptr(unsafe.Pointer(ov)))
	if r == 0 {
		t.Fatal(e)
	}
	return func() { f.Close() }
}

// A part of the payload another program has locked cannot be read: the check could not be
// made, and nothing is recorded, on any route.
func TestDamaged_PartLockedIsNotChecked(t *testing.T) {
	r := newDamageRig(t, "PART-1", 1)
	un := lockRange(t, findPayload(r.dirs[0], r.c), 1024)
	defer un()
	events := len(r.cur().VerifyEvents)
	if res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0]); err == nil {
		t.Errorf("Verify medium read a part that is locked: %v", res)
	}
	camp, err := r.app.VerifyCampaign(r.dirs[0], "B", noProg)
	if err != nil {
		t.Fatal(err)
	}
	rows := camp["results"].([]map[string]any)
	if camp["damaged"] != 0 || rows[0]["unreadable"] != true || rows[0]["error"] == "" {
		t.Errorf("campaign: %v", jj(camp))
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Error("a locked part failed the copy")
	}
	if got := len(r.cur().VerifyEvents); got != events {
		t.Errorf("%d events were recorded", got-events)
	}
}
