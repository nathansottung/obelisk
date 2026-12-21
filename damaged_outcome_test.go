//go:build !guionly

package main

// damaged_outcome_test.go: the table of what a check met and what it means, and each
// route's use of it.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests do not wait out the pause after a drive error.
func init() { driveRetryWait = 0 }

func TestDamaged_OutcomeTable(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "sub", "deeper"), 0o755)
	os.WriteFile(filepath.Join(root, "kept.txt"), []byte("x"), 0o644)
	file := filepath.Join(root, "sub", "deeper", "f.txt")
	gone := &fs.PathError{Op: "open", Path: file, Err: fs.ErrNotExist}
	empty := t.TempDir()
	missingRoot := filepath.Join(t.TempDir(), "pulled")
	calls := 0
	retryOK := func() (bool, error) {
		calls++
		if calls == 1 {
			return false, sampleDriveErr
		}
		return true, nil
	}
	cases := []struct {
		name   string
		m      checkMeet
		kind   string
		reason string
		text   string
	}{
		{"hash right", checkMeet{File: file, Root: root, Read: func() (bool, error) { return true, nil }}, outPassed, "", ""},
		{"read in full, hash wrong", checkMeet{File: file, Root: root, Read: func() (bool, error) { return false, nil }}, outFailed, failMismatch, ""},
		{"drive read error, root answers", checkMeet{File: file, Root: root, Read: func() (bool, error) { return false, sampleDriveErr }}, outFailed, failReadError, driveReadErrorText},
		{"drive read error once, then fine", checkMeet{File: file, Root: root, Read: retryOK}, outPassed, "", ""},
		{"drive read error, root gone", checkMeet{File: file, Root: missingRoot, Read: func() (bool, error) { return false, sampleDriveErr }}, outNotChecked, "", couldNotRead},
		{"locked or refused", checkMeet{File: file, Root: root, Read: func() (bool, error) { return false, fs.ErrPermission }}, outNotChecked, "", couldNotRead},
		{"root gone", checkMeet{File: file, Root: missingRoot, GoneOK: true, Read: func() (bool, error) { return false, gone }}, outNotChecked, "", couldNotRead},
		{"root with no entries", checkMeet{File: filepath.Join(empty, "f.txt"), Root: empty, GoneOK: true, Read: func() (bool, error) { return false, gone }}, outNotChecked, "", couldNotRead},
		{"file gone, nearest folder readable (whole subfolder deleted)", checkMeet{File: file, Root: root, GoneOK: true, Read: func() (bool, error) { return false, gone }}, outFailed, failGone, ""},
		{"file gone, nothing says which copy this is", checkMeet{File: file, Root: root, GoneOK: false, Read: func() (bool, error) { return false, gone }}, outNotChecked, "", couldNotRead},
		{"unknown error", checkMeet{File: file, Root: root, Read: func() (bool, error) { return false, errors.New("something unlisted") }}, outNotChecked, "", couldNotRead},
	}
	for _, c := range cases {
		calls = 0
		got := decideCheck(c.m)
		if got.Kind != c.kind || got.Reason != c.reason || (c.text != "" && got.Text != c.text) {
			t.Errorf("%s: %+v, want %s %s", c.name, got, c.kind, c.reason)
		}
		if c.name == "unknown error" && !strings.Contains(got.SysErr, "something unlisted") {
			t.Errorf("%s: the system's text is not shown: %+v", c.name, got)
		}
		if c.name == "drive read error once, then fine" && calls != 2 {
			t.Errorf("a drive read error is tried once more, not %d times in all", calls)
		}
		if c.name == "drive read error, root answers" && strings.Contains(strings.ToLower(got.Text), "damaged") {
			t.Errorf("a drive read error is called damage: %q", got.Text)
		}
	}
}

// A drive that reports a read error on a package: failed, said as a drive error, par2 not
// asked, on Verify medium, the campaign, and a mirror check.
func TestDamaged_DriveReadErrorOnEveryRoute(t *testing.T) {
	defer func() { readFault = nil }()
	r := newDamageRig(t, "EIO-1", 1)
	pl := findPayload(r.dirs[0], r.c)
	readFault = func(p string) error {
		if p == pl {
			return sampleDriveErr
		}
		return nil
	}
	res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	if res["verify_ok"] != false || res["reason"] != driveReadErrorText || res["read_error"] == "" {
		t.Errorf("Verify medium: %v", jj(res))
	}
	for _, k := range []string{"repair_state", "damage", "next_step"} {
		if _, has := res[k]; has {
			t.Errorf("a drive read error got %s: par2 must not be asked", k)
		}
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || *cp.VerifyOK {
		t.Error("the copy the drive could not read is not failed")
	}
	camp, err := r.app.VerifyCampaign(r.dirs[0], "B", noProg)
	if err != nil {
		t.Fatal(err)
	}
	row := camp["results"].([]map[string]any)[0]
	if row["ok"] != false || row["reason"] != driveReadErrorText || row["read_error"] == "" || row["repair_state"] != nil || camp["damaged"] != 0 {
		t.Errorf("campaign row: %v", jj(row))
	}

	mr, da, _ := mirrorRig(t, "EIO-2")
	readFault = func(p string) error {
		if strings.HasPrefix(p, da) && strings.HasSuffix(p, "f.txt") {
			return sampleDriveErr
		}
		return nil
	}
	mres, err := mr.app.VerifyMirrorVolume(mr.vols[0].ID, "", "B", noProg)
	if err != nil {
		t.Fatal(err)
	}
	mrow := mres["results"].([]map[string]any)[0]
	if mres["all_ok"] != false || mrow["ok"] != false || mrow["reason"] != driveReadErrorText {
		t.Errorf("mirror: %v", jj(mres))
	}
	if cp := copyOn(mr.cur(), mr.vols[0].ID); cp.VerifyOK == nil || *cp.VerifyOK {
		t.Error("the mirror copy the drive could not read is not failed")
	}
}

func TestDamaged_VerifyMediumRefusesAMirror(t *testing.T) {
	r, _, _ := mirrorRig(t, "MIRV-1")
	if res, err := r.app.VerifyChunk(r.c.ID, ""); err == nil || !strings.Contains(err.Error(), "mirror") {
		t.Errorf("Verify medium on a mirror: %v %v", res, err)
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Error("Verify medium changed a mirror's copy")
	}
}

// A mirror that lost a whole subfolder fails; one that was emptied (a mount point with nothing
// in it) is not checked.
func TestDamaged_MirrorSubfolderAndEmptyMount(t *testing.T) {
	r, da, _ := mirrorRig(t, "MSUB-1")
	// move the one listed file into a subfolder of the catalog's path, then delete the subfolder
	c := r.cur()
	listed, _ := r.app.Store.ChunkFiles(c.ID)
	listed[0].RelPath = "sub/f.txt"
	r.app.Store.SetChunkLists(c, listed, nil)
	res, err := r.app.VerifyMirrorVolume(r.vols[0].ID, "", "B", noProg)
	if err != nil {
		t.Fatal(err)
	}
	if res["all_ok"] != false || res["unreadable"] != 0 {
		t.Errorf("a subfolder that was never there: %v", jj(res))
	}
	if cp := copyOn(r.cur(), r.vols[0].ID); cp.VerifyOK == nil || *cp.VerifyOK {
		t.Error("a mirror that lost a whole subfolder did not fail")
	}
	r2, da2, _ := mirrorRig(t, "MSUB-2")
	es, _ := os.ReadDir(da2)
	for _, e := range es {
		os.RemoveAll(filepath.Join(da2, e.Name()))
	}
	res2, err := r2.app.VerifyMirrorVolume(r2.vols[0].ID, "", "B", noProg)
	if err != nil {
		t.Fatal(err)
	}
	if res2["unreadable"] != 1 {
		t.Errorf("an emptied mount point: %v", jj(res2))
	}
	if cp := copyOn(r2.cur(), r2.vols[0].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Error("an emptied mount point failed the copy")
	}
	_ = da
}
