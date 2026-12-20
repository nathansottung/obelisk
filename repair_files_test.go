//go:build !guionly

package main

// A copy whose data is right and whose repair files (par2) are missing or damaged is
// reported as exactly that, and earns no credit.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// par2In is the paths of the repair files in a folder: the index first, then the
// files of repair blocks.
func par2In(t *testing.T, dir string) []string {
	t.Helper()
	files := filesNamed(dir, false, "", ".par2")
	if len(files) < 2 {
		t.Fatalf("%s holds %d repair files, want an index and at least one of blocks", dir, len(files))
	}
	return files
}

func removeAllOf(t *testing.T, files ...string) {
	t.Helper()
	for _, f := range files {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
}

// repairBreaks is each way the repair files of a copy can be wrong. word is what the
// report must say of them.
var repairBreaks = []struct {
	name, word string
	break_     func(t *testing.T, dir string)
}{
	{"every file missing", "missing", func(t *testing.T, dir string) { removeAllOf(t, par2In(t, dir)...) }},
	{"one volume missing", "missing", func(t *testing.T, dir string) { removeAllOf(t, par2In(t, dir)[1]) }},
	{"the index missing", "missing", func(t *testing.T, dir string) { removeAllOf(t, par2In(t, dir)[0]) }},
	{"one volume damaged", "damaged", func(t *testing.T, dir string) { flipByte(t, par2In(t, dir)[1]) }},
	{"one volume cut short", "damaged", func(t *testing.T, dir string) {
		if err := os.Truncate(par2In(t, dir)[1], 100); err != nil {
			t.Fatal(err)
		}
	}},
}

// wantRepairLost checks the package's one copy and its counts in that state.
func wantRepairLost(t *testing.T, app *App, id int) {
	t.Helper()
	c := app.Store.Chunk(id)
	cp := c.Copies[len(c.Copies)-1]
	if !cp.repairFilesLost() || c.repairFilesLabel(&cp) != "lost" {
		t.Errorf("the copy does not record that its data is right and its repair files are not: %+v", cp)
	}
	if n := c.VerifiedCopyCount(); n != 0 {
		t.Errorf("it counts as %d verified copies", n)
	}
	vols := map[int]*Volume{}
	for _, v := range app.Store.Volumes() {
		vols[v.ID] = v
	}
	if n := len(chunkPhysCopies(c, vols, nil)); n != 0 {
		t.Errorf("it counts as %d copies toward the archive's protection", n)
	}
	for _, v := range app.Store.Volumes() {
		if v.ID != cp.VolumeID {
			continue
		}
		for _, check := range app.AssessFinalize(v, "", mustConfig(t, app)).Checks {
			if check.Key == "verify" && (check.OK || !strings.Contains(check.Detail, "repair files")) {
				t.Errorf("sealing the drive would say %q (ok=%v)", check.Detail, check.OK)
			}
		}
	}
	if s := copyResult(cp); !strings.Contains(s, "data matches") || strings.Contains(s, "verified ✓") || strings.Contains(s, "FAILED") {
		t.Errorf("the Recovery Kit says %q", s)
	}
}

func wantRepairReport(t *testing.T, r map[string]any, okKey, word string) {
	t.Helper()
	if r[okKey] != false {
		t.Errorf("reported as verified: %v", r)
	}
	if r["payload_ok"] != true || r["repair_files"] != word {
		t.Errorf("payload_ok=%v repair_files=%v, want true and %q", r["payload_ok"], r["repair_files"], word)
	}
	msg, _ := r["message"].(string)
	for _, part := range []string{"matches", "restored", word, ".par2", "does not count", "To make it whole, use "} {
		if !strings.Contains(msg, part) {
			t.Errorf("the message does not say %q: %q", part, msg)
		}
	}
}

func TestRepairFiles_VerifyReportsALostSet(t *testing.T) {
	for _, tc := range repairBreaks {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c := builtTestChunk(t, app, "LOST-PARITY")
			medium := t.TempDir()
			vol := app.Store.AddVolume(Volume{Label: "HDD-01", Kind: "HDD"})
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, vol.ID, noProg); err != nil {
				t.Fatal(err)
			}
			wantVerifies(t, app, c.ID, medium)
			dir := filepath.Join(medium, c.Name)
			kept := t.TempDir()
			copyFolderFiles(t, dir, kept, isRepairFile)
			tc.break_(t, dir)

			r, err := app.VerifyChunk(c.ID, medium)
			if err != nil {
				t.Fatal(err)
			}
			wantRepairReport(t, r, "verify_ok", tc.word)
			wantRepairLost(t, app, c.ID)
			got := app.Store.Chunk(c.ID)
			if ev := got.VerifyEvents[len(got.VerifyEvents)-1]; ev.OK || !strings.Contains(ev.Note, "the data matched") || !strings.Contains(ev.Note, tc.word) {
				t.Errorf("history says %+v", ev)
			}

			// The state is the catalog's, not this process's.
			if err := app.Store.Close(); err != nil {
				t.Fatal(err)
			}
			if app.Store, err = openTestStore(t, app.DataDir); err != nil {
				t.Fatal(err)
			}
			wantRepairLost(t, app, c.ID)

			// With the files back, a full check gives the credit back.
			for _, p := range filesNamed(dir, false, "", ".par2") {
				removeAllOf(t, p)
			}
			copyFolderFiles(t, kept, dir, all)
			wantVerifies(t, app, c.ID, medium)
		})
	}
}

// "Verify everything on it" reports the same and counts no pass.
func TestRepairFiles_CampaignReportsALostSet(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	medium := t.TempDir()
	ids := map[string]int{}
	for i, tc := range repairBreaks {
		c := builtTestChunk(t, app, fmt.Sprintf("CAMPAIGN-%d", i))
		if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, app.Store.EnsureUnregistered().ID, noProg); err != nil {
			t.Fatal(err)
		}
		tc.break_(t, filepath.Join(medium, c.Name))
		ids[c.Name] = c.ID
	}
	good := builtTestChunk(t, app, "CAMPAIGN-GOOD")
	if _, err := app.WriteChunk(good.ID, medium, 0, 0, 0, app.Store.EnsureUnregistered().ID, noProg); err != nil {
		t.Fatal(err)
	}
	res, err := app.VerifyCampaign(medium, VerifyB, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if res["ok"] != 1 || res["passed"] != 1 || res["checked"] != len(repairBreaks)+1 {
		t.Errorf("the campaign counted %v ok and %v passed of %v", res["ok"], res["passed"], res["checked"])
	}
	for _, r := range res["results"].([]map[string]any) {
		name := r["chunk"].(string)
		if name == good.Name {
			if r["ok"] != true || r["repair_files"] != repairOK || r["message"] != nil {
				t.Errorf("the whole copy: %v", r)
			}
			continue
		}
		var i int
		fmt.Sscanf(name, "CAMPAIGN-%d", &i)
		wantRepairReport(t, r, "ok", repairBreaks[i].word)
		wantRepairLost(t, app, ids[name])
	}
}

// Damaged data is still reported as damaged data, whatever the repair files are.
func TestRepairFiles_DamagedDataIsNotCalledIntact(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, medium, _ := copiedPackage(t, app, "DATA-AND-PARITY")
	dir := filepath.Join(medium, c.Name)
	flipByte(t, payloadPathIn(dir, c))
	removeAllOf(t, par2In(t, dir)...)
	r, err := app.VerifyChunk(c.ID, medium)
	if err != nil {
		t.Fatal(err)
	}
	if r["verify_ok"] != false || r["payload_ok"] != false || r["repairable"] != false || r["message"] != nil {
		t.Errorf("got %v", r)
	}
	if _, err := app.MakeRepairFiles(c.ID, noProg); err != nil { // staging is whole
		t.Error(err)
	}
	if cp := app.Store.Chunk(c.ID).Copies[0]; cp.repairFilesLost() || *cp.LastCheckOK {
		t.Errorf("the copy's data is recorded as right: %+v", cp)
	}
}

// A package whose repair files are not its build's in staging is not written, and can
// be built again.
func TestRepairFiles_WriteRefusesStagingWithoutThem(t *testing.T) {
	for _, tc := range repairBreaks {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c := builtTestChunk(t, app, "STAGED-LOST")
			tc.break_(t, c.StagedDir)
			medium := t.TempDir()
			_, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg)
			if err == nil || !strings.Contains(err.Error(), tc.word) || !strings.Contains(err.Error(), "repair files") {
				t.Fatalf("the write was not refused for its repair files: %v", err)
			}
			if entries, _ := os.ReadDir(medium); len(entries) != 0 {
				t.Errorf("the refused write left %d entries", len(entries))
			}
			if got := app.Store.Chunk(c.ID); len(got.Copies) != 0 || got.Status != "STAGED" {
				t.Errorf("the refused write changed the package: %s %+v", got.Status, got.Copies)
			}
			if err := app.BuildChunk(c.ID, noProg); err != nil {
				t.Fatalf("it cannot be built again: %v", err)
			}
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
				t.Fatal(err)
			}
			wantVerifies(t, app, c.ID, medium)
		})
	}
}

// A package that has copies keeps its state when its staging is refused, and a repair
// file that goes during a write stops the copy being recorded.
func TestRepairFiles_RefusalsLeaveGoodCopiesAlone(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, first, _ := copiedPackage(t, app, "GOOD-COPY-STAYS")
	before := snapshotCopy(c.Copies[0])

	prev := writeAfterPayloadHook
	t.Cleanup(func() { writeAfterPayloadHook = prev })
	volume := par2In(t, c.StagedDir)[1]
	writeAfterPayloadHook = func() error { flipByte(t, volume); return nil }
	if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err == nil {
		t.Fatal("a repair file changed during the write and the copy was recorded")
	}
	writeAfterPayloadHook = nil

	if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("damaged repair files in staging were not refused: %v", err)
	}
	got := app.Store.Chunk(c.ID)
	if got.Status != "VERIFIED" || len(got.Copies) != 1 || !reflect.DeepEqual(snapshotCopy(got.Copies[0]), before) {
		t.Fatalf("a refused write changed the package: %s %+v", got.Status, got.Copies)
	}
	// Staging is refilled from the good copy, repair files included.
	if _, err := app.RefillStaging(c.ID, got.Copies[0].VolumeID, "", noProg); err != nil {
		t.Fatal(err)
	}
	if err := checkStagedRepairFiles(app.Store.Chunk(c.ID), true); err != nil {
		t.Fatal(err)
	}
	wantVerifies(t, app, c.ID, first)
}

// burnPackage burns a staged package onto a folder that stands for the disc, then
// changes the disc with spoil before it is read back.
func burnPackage(t *testing.T, app *App, c *Chunk, flat bool, spoil func(dir string)) (string, int, error) {
	t.Helper()
	mount := t.TempDir()
	disc := mount
	if !flat {
		disc = filepath.Join(mount, c.Name)
	}
	cfg := mustConfig(t, app)
	cfg.BurnCommand = `xorriso -outdev /dev/sr0 -volid "{LABEL}" -map "{SRC}" / -commit`
	cfg.BurnVerifyMount = mount
	if err := writeConfigForTest(app, cfg); err != nil {
		t.Fatal(err)
	}
	q := app.Store.AddBurnQueue(BurnQueue{Name: "Q", MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: c.ID, Status: "PENDING"}}})
	prev := runBurnProgram
	runBurnProgram = func([]string) error { copyFolderFiles(t, c.StagedDir, disc, all); spoil(disc); return nil }
	t.Cleanup(func() { runBurnProgram = prev })
	_, err := app.BurnNext(q.ID, noProg)
	return mount, q.ID, err
}

func TestRepairFiles_BurnReadBackReportsALostSet(t *testing.T) {
	for _, flat := range []bool{true, false} {
		for _, tc := range repairBreaks {
			t.Run(fmt.Sprintf("%s, flat %v", tc.name, flat), func(t *testing.T) {
				app, _ := newTestApp(t, nativeTools(t))
				c := builtTestChunk(t, app, "BURN-LOST")
				mount, qid, err := burnPackage(t, app, c, flat, func(dir string) { tc.break_(t, dir) })
				if err == nil || !strings.Contains(err.Error(), "data on the disc matches") || !strings.Contains(err.Error(), tc.word) {
					t.Fatalf("the burn read-back said %v", err)
				}
				if d := app.Store.BurnQueue(qid).Discs[0]; d.Status != "FAILED" || !strings.Contains(d.Detail, "Re-burn") {
					t.Errorf("the disc is %s: %s", d.Status, d.Detail)
				}
				wantRepairLost(t, app, c.ID)
				r, err := app.VerifyChunk(c.ID, mount)
				if err != nil {
					t.Fatal(err)
				}
				wantRepairReport(t, r, "verify_ok", tc.word)
				wantRepairLost(t, app, c.ID)
			})
		}
	}
	t.Run("a whole disc is credited", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c := builtTestChunk(t, app, "BURN-WHOLE")
		mount, _, err := burnPackage(t, app, c, false, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		wantVerifies(t, app, c.ID, mount)
	})
	t.Run("missing from staging", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c := builtTestChunk(t, app, "BURN-STAGED-LOST")
		removeAllOf(t, par2In(t, c.StagedDir)[1])
		mount, _, err := burnPackage(t, app, c, false, func(string) {})
		if err == nil || !strings.Contains(err.Error(), "repair files") {
			t.Fatalf("burned from staging without its repair files: %v", err)
		}
		if entries, _ := os.ReadDir(mount); len(entries) != 0 {
			t.Error("something was burned")
		}
	})
}

// "Already here, verify it" is offered only for a copy that is whole.
func TestRepairFiles_WriteTargetIsNotCalledIntact(t *testing.T) {
	for _, tc := range repairBreaks {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c := builtTestChunk(t, app, "TARGET-LOST")
			medium := t.TempDir()
			vol := app.Store.EnsureUnregistered().ID
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, vol, noProg); err != nil {
				t.Fatal(err)
			}
			tc.break_(t, filepath.Join(medium, c.Name))
			var wo *WriteOverError
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, vol, noProg); !errors.As(err, &wo) {
				t.Fatalf("got %v", err)
			}
			if wo.State != "repair" || strings.Contains(wo.Message, "intact") || !strings.Contains(wo.Message, "data matches") || !strings.Contains(wo.Message, tc.word) {
				t.Errorf("%s: %s", wo.State, wo.Message)
			}
			// Overwriting makes it whole again.
			if _, err := writeOver(t, app, c.ID, medium, vol); err != nil {
				t.Fatal(err)
			}
			wantVerifies(t, app, c.ID, medium)
			if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 1 {
				t.Errorf("%d verified copies after the overwrite", n)
			}
		})
	}
}

// A spanned set's repair files are on its last tape: an earlier tape without them is
// normal, and a set whose staging lacks them is stopped.
func TestRepairFiles_SpannedSetAsItIsWritten(t *testing.T) {
	writeTape := func(app *App, id int, root string, n int) (map[string]any, error) {
		tape := filepath.Join(root, fmt.Sprintf("tape%02d", n))
		if err := os.MkdirAll(tape, 0o755); err != nil {
			return nil, err
		}
		return app.SpanWriteNext(id, tape, 0, 0, 0, 0, noProg)
	}
	t.Run("whole", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, body := privateChunk(t, app, "SPAN-WHOLE", true)
		root, pool := t.TempDir(), t.TempDir()
		tapes := writeSpanSet(t, app, c.ID, root, "tape", 0)
		for i, tape := range tapes {
			n := len(filesNamed(filepath.Join(tape, c.Name), false, "", ".par2"))
			if last := i == len(tapes)-1; last != (n > 0) {
				t.Errorf("tape %d of %d holds %d repair files", i+1, len(tapes), n)
			}
			copyFolderFiles(t, filepath.Join(tape, c.Name), pool, all)
		}
		c = app.Store.Chunk(c.ID)
		if c.VerifiedCopyCount() != 1 || len(repairRecord(c.Copies[0].Sidecars)) < 2 {
			t.Fatalf("the set is not one verified copy with its repair files on record: %+v", c.Copies)
		}
		wantRestores(t, app, c.ID, pool, body)
		// Rejoined in a folder without its repair files, the check says so and leaves
		// the set's own record alone.
		joined := filepath.Join(t.TempDir(), c.Name)
		copyFolderFiles(t, pool, joined, func(n string) bool { return !isRepairFile(n) && !strings.Contains(n, ".seg") })
		if err := copyFile(payloadPathIn(c.StagedDir, c), filepath.Join(joined, payloadName(c))); err != nil {
			t.Fatal(err)
		}
		before := snapshotCopy(c.Copies[0])
		r, err := app.VerifyChunk(c.ID, joined)
		if err != nil {
			t.Fatal(err)
		}
		if r["verify_ok"] != false || r["payload_ok"] != true || r["credited"] != 0 || !strings.Contains(r["message"].(string), "last tape") {
			t.Errorf("got %v", r)
		}
		if !reflect.DeepEqual(snapshotCopy(app.Store.Chunk(c.ID).Copies[0]), before) {
			t.Error("the check changed the set's record")
		}
	})
	for _, tc := range repairBreaks {
		t.Run(tc.name+" before the first tape", func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c, _ := privateChunk(t, app, "SPAN-STAGED-LOST", true)
			tc.break_(t, c.StagedDir)
			root := t.TempDir()
			if _, err := writeTape(app, c.ID, root, 0); err == nil || !strings.Contains(err.Error(), "repair files") {
				t.Fatalf("the first tape was written: %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, "tape00", c.Name)); err == nil {
				t.Error("the refused write left a folder on the tape")
			}
		})
		t.Run(tc.name+" after the first tape", func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c, _ := privateChunk(t, app, "SPAN-LOST-LATER", true)
			root := t.TempDir()
			if _, err := writeTape(app, c.ID, root, 0); err != nil {
				t.Fatal(err)
			}
			tc.break_(t, c.StagedDir)
			var err error
			for n := 1; n < 50 && err == nil; n++ {
				var r map[string]any
				if r, err = writeTape(app, c.ID, root, n); err == nil && r["complete"] == true {
					t.Fatal("the set finished without its repair files")
				}
			}
			if !strings.Contains(err.Error(), "repair file") {
				t.Errorf("got %v", err)
			}
			if got := app.Store.Chunk(c.ID); len(got.Copies) != 0 {
				t.Errorf("a copy was recorded: %+v", got.Copies)
			}
			// What the refusal says to do finishes the set.
			if !strings.Contains(err.Error(), "Make repair files again") {
				t.Errorf("no next step: %v", err)
			}
			if _, err := app.MakeRepairFiles(c.ID, noProg); err != nil {
				t.Fatal(err)
			}
			writeSpanSet(t, app, c.ID, root, "again", 0)
			if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 1 {
				t.Errorf("%d verified copies", n)
			}
		})
	}
}

// A copy from before repair files were recorded, on real catalogs of that time, keeps
// its credit with a warning; par2 checks files that are there, and they are recorded.
func TestRepairFiles_OldCopies(t *testing.T) {
	tools := nativeTools(t)
	fixture := "catalog-v8-packages"
	open := func(t *testing.T) (*App, *Chunk, string, string) {
		h := newFrozenHome(t, fixture)
		app := h.open(t, tools)
		c := frozenChunk(t, app, "FROZEN-SINGLE")
		medium := filepath.Join(h.root, "medium")
		return app, c, medium, filepath.Join(medium, c.Name)
	}
	t.Run("whole files are checked and recorded", func(t *testing.T) {
		app, c, medium, dir := open(t)
		if c.repairFilesLabel(&c.Copies[0]) != repairUnrecorded {
			t.Fatal("the old copy does not say its repair files are not recorded")
		}
		r, err := app.VerifyChunk(c.ID, medium)
		if err != nil || r["verify_ok"] != true || r["credited"] != 1 || r["repair_files"] != repairOK || r["message"] != nil {
			t.Fatalf("%v %v", r, err)
		}
		c = app.Store.Chunk(c.ID)
		for _, p := range par2In(t, dir) {
			if h, _ := hashFileHex(p); c.Copies[0].Sidecars[filepath.Base(p)] != h {
				t.Errorf("%s is not on record", filepath.Base(p))
			}
		}
		if c.Copies[0].Sidecars["RESTORE.txt"] == "" || c.repairFilesLabel(&c.Copies[0]) != "" {
			t.Errorf("the copy's record: %+v", c.Copies[0])
		}
		// From now on the copy is held to them, after a restart too.
		if err := app.Store.Close(); err != nil {
			t.Fatal(err)
		}
		if app.Store, err = openTestStore(t, app.DataDir); err != nil {
			t.Fatal(err)
		}
		removeAllOf(t, par2In(t, dir)[1])
		if r, err = app.VerifyChunk(c.ID, medium); err != nil {
			t.Fatal(err)
		}
		wantRepairReport(t, r, "verify_ok", "missing")
		wantRepairLost(t, app, c.ID)
	})
	t.Run("none there keeps the credit with a warning", func(t *testing.T) {
		app, c, medium, dir := open(t)
		removeAllOf(t, par2In(t, dir)...)
		r, err := app.VerifyChunk(c.ID, medium)
		if err != nil || r["verify_ok"] != true || r["credited"] != 1 || r["repair_files"] != repairUnrecorded {
			t.Fatalf("%v %v", r, err)
		}
		if msg := r["message"].(string); !strings.Contains(msg, "Warning") || !strings.Contains(msg, "no record of its repair files") || !strings.Contains(msg, "none were found") {
			t.Errorf("the message says %q", msg)
		}
		c = app.Store.Chunk(c.ID)
		if c.VerifiedCopyCount() != 1 || c.repairFilesLabel(&c.Copies[0]) != repairUnrecorded {
			t.Errorf("the copy: %+v", c.Copies[0])
		}
		// The same files in a folder that is no copy on record: nothing counts there.
		elsewhere := filepath.Join(t.TempDir(), c.Name)
		copyFolderFiles(t, dir, elsewhere, all)
		if r, err := app.VerifyChunk(c.ID, elsewhere); err != nil || r["credited"] != 0 || r["message"] != nil {
			t.Errorf("a folder that is no copy: %v %v", r, err)
		}
		res, err := app.VerifyCampaign(medium, VerifyB, noProg)
		if err != nil {
			t.Fatal(err)
		}
		if row := res["results"].([]map[string]any)[0]; res["ok"] != 1 || row["repair_files"] != repairUnrecorded || row["message"] == nil {
			t.Errorf("the campaign: %v", res)
		}
	})
	// par2's own verify passes with all of these, because the data is right.
	for _, tc := range repairBreaks {
		if tc.name == "every file missing" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			app, c, medium, dir := open(t)
			tc.break_(t, dir)
			r, err := app.VerifyChunk(c.ID, medium)
			if err != nil {
				t.Fatal(err)
			}
			wantRepairReport(t, r, "verify_ok", "damaged")
			wantRepairLost(t, app, c.ID)
		})
	}
	t.Run("a set made for other data", func(t *testing.T) {
		app, c, medium, dir := open(t)
		other := filepath.Join(t.TempDir(), payloadName(c))
		mustWrite(t, other, strings.Repeat("other data", 5000))
		if err := runPar2Create(tools["par2"], "", 5, other+".par2", other); err != nil {
			t.Fatal(err)
		}
		removeAllOf(t, par2In(t, dir)...)
		copyFolderFiles(t, filepath.Dir(other), dir, isRepairFile)
		r, err := app.VerifyChunk(c.ID, medium)
		if err != nil {
			t.Fatal(err)
		}
		wantRepairReport(t, r, "verify_ok", "damaged")
	})
}

// The interim rule for copies with no record is one function; nothing else decides.
func TestRepairFiles_UnrecordedRule(t *testing.T) {
	for _, tc := range []struct {
		found, bad bool
		want       string
	}{{false, false, repairUnrecorded}, {true, false, repairUnrecorded}, {true, true, repairDamaged}} {
		if got := unrecordedRepairRule(tc.found, tc.bad); got != tc.want {
			t.Errorf("found=%v bad=%v: %s, want %s", tc.found, tc.bad, got, tc.want)
		}
	}
}

// An adopted copy has nothing on record. Its repair files are checked and recorded,
// and staging can still be refilled from it.
func TestRepairFiles_AdoptedCopyCanBeRefilled(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, flat, vol := adoptedAtRoot(t, app, "ADOPTED-REPAIR")
	r, err := app.VerifyChunk(c.ID, flat)
	if err != nil || r["verify_ok"] != true || r["repair_files"] != repairOK {
		t.Fatalf("%v %v", r, err)
	}
	if len(repairRecord(app.Store.Chunk(c.ID).Copies[0].Sidecars)) < 2 {
		t.Error("the repair files were not recorded")
	}
	if _, err := app.RefillStaging(c.ID, vol, flat, noProg); err != nil {
		t.Fatal(err)
	}
	if err := chunkStagedForWrite(app.Store.Chunk(c.ID)); err != nil {
		t.Fatal(err)
	}
}

// Staging refilled from a copy that has no repair files gets new ones.
func TestRepairFiles_RefillMakesThem(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, flat, vol := adoptedAtRoot(t, app, "ADOPTED-NO-REPAIR")
	removeAllOf(t, par2In(t, flat)...)
	res, err := app.RefillStaging(c.ID, vol, flat, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if msg, _ := res["message"].(string); !strings.Contains(msg, "new ones were made") {
		t.Errorf("the refill did not say it made them: %v", res)
	}
	c = app.Store.Chunk(c.ID)
	if len(repairRecord(c.Sidecars)) < 2 || checkStagedRepairFiles(c, true) != nil {
		t.Errorf("staging has no recorded set: %v", c.Sidecars)
	}
	if filesNamed(flat, false, "", ".par2") != nil {
		t.Error("the copy was written to")
	}
}

// A package built with repair files switched off is whole without them.
func TestRepairFiles_SwitchedOffIsNotDamage(t *testing.T) {
	app, staging := newTestApp(t, nativeTools(t))
	built := builtTestChunk(t, app, "PARITY-OFF")
	// This par2 makes no set at 0%, so the staged build is put together from one.
	off := *built
	off.Name, off.Par2, off.StagedDir = "PARITY-NONE", 0, filepath.Join(staging, "PARITY-NONE")
	mkdirs(t, off.StagedDir)
	off.Sidecars = map[string]string{}
	for from, to := range map[string]string{payloadName(built): off.Name + ".tar",
		built.Name + ".manifest.json": off.Name + ".manifest.json", "RESTORE.txt": "RESTORE.txt"} {
		if err := copyFile(filepath.Join(built.StagedDir, from), filepath.Join(off.StagedDir, to)); err != nil {
			t.Fatal(err)
		}
		if to != off.Name+".tar" {
			h, err := hashFileHex(filepath.Join(off.StagedDir, to))
			if err != nil {
				t.Fatal(err)
			}
			off.Sidecars[to] = h
		}
	}
	if rec, err := hashRepairFiles(&off, off.StagedDir); err != nil || len(rec) != 0 {
		t.Fatalf("a build without repair files records %v, %v", rec, err)
	}
	c := app.Store.AddChunk(off)
	medium := t.TempDir()
	if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
		t.Fatalf("it cannot be written: %v", err)
	}
	r, err := app.VerifyChunk(c.ID, medium)
	if err != nil || r["verify_ok"] != true || r["credited"] != 1 || r["repair_files"] != repairNone || r["message"] != nil {
		t.Fatalf("%v %v", r, err)
	}
	c = app.Store.Chunk(c.ID)
	if c.repairFilesLabel(&c.Copies[0]) != "" {
		t.Error("the copy is shown with a warning")
	}
	var wo *WriteOverError
	if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); !errors.As(err, &wo) || wo.State != "intact" {
		t.Errorf("got %v", err)
	}
	res, err := app.RestoreChunk(c.ID, filepath.Join(medium, c.Name), t.TempDir(), nil, noProg)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range warningsOf(res) {
		if strings.Contains(w, "par2") {
			t.Errorf("the restore warned: %s", w)
		}
	}
}

func warningsOf(res map[string]any) []string {
	w, _ := res["warnings"].([]string)
	return w
}

// Restoring a copy without whole repair files warns and goes on.
func TestRepairFiles_RestoreWarnsAndGoesOn(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, medium, body := copiedPackage(t, app, "RESTORE-WARNS")
	restore := func(t *testing.T, from string) string {
		t.Helper()
		out := t.TempDir()
		res, err := app.RestoreChunk(c.ID, from, out, nil, noProg)
		if err != nil {
			t.Fatalf("the restore stopped: %v", err)
		}
		if got := mustRead(t, filepath.Join(out, privateFileName)); got != string(body) {
			t.Fatal("the restored file differs from the original")
		}
		return strings.Join(warningsOf(res), "\n")
	}
	if w := restore(t, filepath.Join(medium, c.Name)); strings.Contains(w, "par2") {
		t.Errorf("a whole copy was restored with a warning: %s", w)
	}
	for _, tc := range []struct {
		name   string
		break_ func(t *testing.T, dir string)
	}{
		{"every file missing", repairBreaks[0].break_},
		{"one volume missing", repairBreaks[1].break_},
		{"the index missing", repairBreaks[2].break_},
		// par2 reads the volumes even when only the index is bad, so every file is.
		{"every file damaged", func(t *testing.T, dir string) {
			for _, p := range par2In(t, dir) {
				mustWrite(t, p, "not a par2 file")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), c.Name)
			copyFolderFiles(t, filepath.Join(medium, c.Name), dir, all)
			tc.break_(t, dir)
			if w := restore(t, dir); !strings.Contains(w, "could not be repaired") {
				t.Errorf("no warning: %q", w)
			}
		})
	}
}

// The package screen and the messages after a check say what is still true.
func TestRepairFiles_UI(t *testing.T) {
	runUIHarness(t, "repair_files_harness.js", `
const must = (text, ...parts) => { for (const p of parts) if (!text.includes(p)) throw new Error(JSON.stringify(p) + ' is not in ' + text); };
const mustNot = (text, ...parts) => { for (const p of parts) if (text.includes(p)) throw new Error(JSON.stringify(p) + ' is in ' + text); };
const lost = {volume_id:1, payload_hash:'h', verify_ok:false, last_check_ok:true, last_check_level:'B', sidecars:{'A.tar.par2':'x'}};
const old = {volume_id:1, payload_hash:'h', verify_ok:true, last_check_ok:true, last_check_level:'B', sidecars:{'RESTORE.txt':'x'}};
const whole = {volume_id:1, payload_hash:'h', verify_ok:true, last_check_ok:true, last_check_level:'B', sidecars:{'A.tar.par2':'x'}};
const pkg = cp => ({id:1, name:'A', status:'WRITTEN', verify_ok:cp.verify_ok, par2_redundancy:10, copies:[cp]});
let s = copiesLine(pkg(lost), {});
must(s, 'data matches', 'repair files', 'Re-write this copy', 'Refill staging'); mustNot(s, 'verified (B, full)', 'FAILED');
s = rail(pkg(lost)); must(s, 'REPAIR FILES'); mustNot(s, 'MEDIA CHECK FAILED');
s = copiesLine(pkg(old), {}); must(s, 'verified (B, full)', 'repair files not recorded');
mustNot(copiesLine(pkg(whole), {}), 'repair files');
mustNot(copiesLine(Object.assign(pkg(old), {par2_redundancy:0}), {}), 'repair files');
mustNot(copiesLine(Object.assign(pkg(old), {mirror:true}), {}), 'repair files');
must(copyVerifyLabel({verify_ok:true, repair_files:'unrecorded'}), 'repair files not recorded');
must(copyVerifyLabel({verify_ok:true, repair_files:'none_found'}), 'no repair files found');
const looked = Object.assign(pkg(Object.assign({last_check_at:'2026-01-02T03:04:05.1Z'}, old)), {verify_events:[{at:'2026-01-02T03:04:05.1Z', note:'x, and none were found beside the data'}]});
must(copiesLine(looked, {}), 'no repair files found'); mustNot(copiesLine(looked, {}), 'not recorded');
must(copiesLine(Object.assign(pkg(old), {par2_redundancy:0, adopted:true}), {}), 'repair files not recorded');
must(jobArtifact({kind:'verify', status:'COMPLETED', result:{notice:'first time'}}), 'first time');
must(copyVerifyLabel({verify_ok:false, last_check_ok:true, last_check_level:'B', repair_files:'lost'}), 'data matches');
must(copyVerifyLabel({verify_ok:false, last_check_ok:false, last_check_level:'B'}), 'FAILED');
must(jobArtifact({kind:'verify', status:'COMPLETED', result:{checked:1, ok:0, results:[{chunk:'A', ok:false, message:'The data matches <b>.'}]}}), 'The data matches &lt;b&gt;.');
must(jobArtifact({kind:'restore', status:'COMPLETED', result:{warnings:['No repair files']}}), 'Warning:', 'No repair files');
const seen = [];
__el("#toast").append = node => seen.push([node.textContent, node.className === "bad"]);
vChunks = () => {};
(async () => {
  for (const [result, message, bad] of [
    [{verify_ok:false, payload_ok:true, message:'The data matches, but.'}, 'The data matches, but.', true],
    [{verify_ok:true, payload_ok:true, message:'Warning: not recorded.'}, 'Warning: not recorded.', false],
    [{verify_ok:true, payload_ok:true, credited:1}, 'Medium verified ✓', false],
    [{verify_ok:false, payload_ok:false}, 'does not match', true],
  ]) {
    __fetch = async () => ({ok:true, status:200, json:async()=>result, text:async()=>JSON.stringify(result)});
    await doVerify(1);
    const got = seen.pop();
    if (!got[0].includes(message) || got[1] !== bad) throw new Error(JSON.stringify({got, message, bad}));
  }
  console.log('PASS');
  process.exit(0);
})().catch(e => {console.error(e); process.exit(1)});
`, "node is unavailable, so the repair file screens did not run")
}
