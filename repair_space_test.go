//go:build !guionly

package main

// A restore that repairs a damaged copy checks its space before copying anything,
// and says on the job that it repaired.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// damagedMedium copies a built package to a folder of its own and damages the copy there.
func damagedMedium(t *testing.T, app *App, name string) (*Chunk, string, string) {
	t.Helper()
	built := builtTestChunk(t, app, name)
	dir := filepath.Join(t.TempDir(), name)
	copyFolderFiles(t, built.StagedDir, dir, all)
	payload := payloadPathIn(dir, built)
	flipByte(t, payload)
	return built, dir, payload
}

func TestRepairRestore_SaysRepairedAndLeavesTheDamagedCopy(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, dir, payload := damagedMedium(t, app, "REPAIRED-SAYS")
	before, err := hashFileHex(payload)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	res, err := app.RestoreChunk(c.ID, dir, out, nil, noProg)
	if err != nil {
		t.Fatal(err)
	}
	note, _ := res["repair_note"].(string)
	for _, want := range []string{"was damaged", dir, "repaired it with par2", "NOT changed", "still damaged"} {
		if !strings.Contains(note, want) {
			t.Errorf("the repair note does not say %q: %q", want, note)
		}
	}
	if res["repaired"] != true {
		t.Errorf("repaired = %v", res["repaired"])
	}
	if after, _ := hashFileHex(payload); after != before {
		t.Error("the damaged copy was changed")
	}
	if n, _ := res["files"].(int); n == 0 {
		t.Error("nothing was restored")
	}
}

func TestRepairRestore_UndamagedDoesNotSayRepaired(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "NOT-REPAIRED")
	res, err := app.RestoreChunk(c.ID, c.StagedDir, t.TempDir(), nil, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := res["repair_note"]; has || res["repaired"] != false {
		t.Errorf("an undamaged restore says it repaired: %v", res)
	}
}

func TestRepairRestore_OutOfSpaceStopsBeforeCopying(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, dir, payload := damagedMedium(t, app, "REPAIR-FULL")
	need, err := repairSpaceNeed(c, payload, nil)
	if err != nil || need <= 0 {
		t.Fatalf("need %d: %v", need, err)
	}
	orig := destFree
	defer func() { destFree = orig }()
	var asked string
	destFree = func(p string) (int64, error) {
		asked = p
		if _, err := os.Stat(filepath.Join(p, "repair")); err == nil {
			t.Error("something was copied before the space was checked")
		}
		return need - 1, nil
	}
	out := t.TempDir()
	_, err = app.RestoreChunk(c.ID, dir, out, nil, noProg)
	if err == nil {
		t.Fatal("a repair that does not fit went on")
	}
	for _, want := range []string{"needs " + humanBytes(need), "only " + humanBytes(need-1) + " is free", out, "Nothing was copied", "restore into a folder"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the message does not say %q: %v", want, err)
		}
	}
	if asked == "" {
		t.Error("free space was not read")
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("%d entries left in the output folder", len(entries))
	}
	// Exactly enough goes through.
	destFree = func(string) (int64, error) { return need, nil }
	if _, err := app.RestoreChunk(c.ID, dir, t.TempDir(), nil, noProg); err != nil {
		t.Errorf("with exactly the space needed: %v", err)
	}
}

func TestRepairRestore_FreeSpaceUnreadableGoesOn(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, dir, _ := damagedMedium(t, app, "REPAIR-UNKNOWN")
	orig := destFree
	defer func() { destFree = orig }()
	destFree = func(string) (int64, error) { return 0, os.ErrInvalid }
	res, err := app.RestoreChunk(c.ID, dir, t.TempDir(), nil, noProg)
	if err != nil || res["repaired"] != true {
		t.Errorf("%v %v", res, err)
	}
}

func TestRepairRestore_NoCheckWithoutRepair(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "NO-REPAIR-NO-CHECK")
	orig := destFree
	defer func() { destFree = orig }()
	destFree = func(string) (int64, error) { return 1, nil }
	if _, err := app.RestoreChunk(c.ID, c.StagedDir, t.TempDir(), nil, noProg); err != nil {
		t.Error(err)
	}
}

// What par2 really keeps in the work folder is no more than the repair part of the estimate.
func TestRepairRestore_NeedCoversWhatPar2Keeps(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _, payload := damagedMedium(t, app, "REPAIR-MEASURE")
	work := t.TempDir()
	copied, err := copyForRepair(payload, work)
	if err != nil {
		t.Fatal(err)
	}
	if err := runPar2(nativeTools(t)["par2"], par2LabelRepair, nil, "repair", copied+".par2"); err != nil {
		t.Fatal(err)
	}
	var used int64
	entries, _ := os.ReadDir(work)
	names := map[string]bool{}
	for _, e := range entries {
		fi, _ := e.Info()
		used += fi.Size()
		names[e.Name()] = true
	}
	if !names[filepath.Base(payload)+".1"] {
		t.Errorf("par2 did not keep the damaged copy as .1: %v", names)
	}
	need, err := repairSpaceNeed(c, payload, []string{"x"}) // members named: the repair alone
	if err != nil {
		t.Fatal(err)
	}
	if used > need {
		t.Errorf("par2 kept %d bytes, the estimate is %d", used, need)
	}
}
