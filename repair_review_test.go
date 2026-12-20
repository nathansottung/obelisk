//go:build !guionly

package main

// A lost set of repair files can always be made whole again, and a set with no record is
// taken as whole only when it could really repair the data.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// oldPackage is a package and copy written by an Obelisk that did not record repair
// files, from the frozen catalog of that time.
func oldPackage(t *testing.T) (*App, *Chunk, string, string) {
	t.Helper()
	h := newFrozenHome(t, "catalog-v8-packages")
	app := h.open(t, nativeTools(t))
	c := frozenChunk(t, app, "FROZEN-SINGLE")
	medium := filepath.Join(h.root, "medium")
	return app, c, medium, filepath.Join(medium, c.Name)
}

// oldStaged is the same package as it was before it was written: the old build's own
// files in staging and no copy.
func oldStaged(t *testing.T) (*App, *Chunk) {
	t.Helper()
	app, c, _, dir := oldPackage(t)
	c.StagedDir = filepath.Join(mustConfig(t, app).StagingDir, c.Name)
	copyFolderFiles(t, dir, c.StagedDir, all)
	c.Copies, c.Status, c.VerifyOK, c.WrittenDest = nil, "STAGED", nil, ""
	app.Store.UpdateChunk(c)
	return app, app.Store.Chunk(c.ID)
}

// makeSet replaces the repair files in dir with ones made by the par2 arguments.
func makeSet(t *testing.T, dir, payload string, args ...string) {
	t.Helper()
	removeAllOf(t, filesNamed(dir, false, "", ".par2")...)
	args = append(append([]string{"create"}, args...), payload+".par2", payload)
	if out, err := exec.Command(nativeTools(t)["par2"], args...).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

func TestRepairAgain_AfterARefusedWrite(t *testing.T) {
	for _, tc := range repairBreaks {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c := builtTestChunk(t, app, "MAKE-AGAIN")
			before := cloneSidecars(c.Sidecars)
			if err := os.RemoveAll(c.SrcRoot); err != nil { // the staged data is all there is
				t.Fatal(err)
			}
			tc.break_(t, c.StagedDir)
			medium := t.TempDir()
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err == nil || !strings.Contains(err.Error(), "Make repair files again") {
				t.Fatalf("the refusal does not say what to do: %v", err)
			}
			if err := app.BuildChunk(c.ID, noProg); err == nil {
				t.Fatal("it was built without its source")
			}
			if got := app.Store.Chunk(c.ID); !app.stagedPayloadPresent(got) {
				t.Fatalf("the failed build lost the staged data: %+v", got)
			}
			res, err := app.MakeRepairFiles(c.ID, noProg)
			if err != nil {
				t.Fatal(err)
			}
			// A file that was there and differed is kept, and the user told where.
			aside, _ := res["moved_aside"].(string)
			if (tc.word == "damaged") != (aside != "") || !strings.Contains(res["message"].(string), aside) {
				t.Errorf("moved aside %q: %v", aside, res["message"])
			}
			if aside != "" && len(filesNamed(aside, false, "", ".par2")) != 1 {
				t.Error("the earlier file was not kept")
			}
			for n, h := range repairRecord(before) {
				if app.Store.Chunk(c.ID).Sidecars[n] != h {
					t.Errorf("%s differs from the build's own", n)
				}
			}
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
				t.Fatal(err)
			}
			wantVerifies(t, app, c.ID, medium)
			if entries, _ := os.ReadDir(filepath.Dir(c.StagedDir)); len(entries) > 2 {
				t.Errorf("work folders were left in staging: %v", entries)
			}
		})
	}
	t.Run("the data is damaged too", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c := builtTestChunk(t, app, "MAKE-FROM-BAD")
		removeAllOf(t, par2In(t, c.StagedDir)...)
		flipByte(t, payloadPathIn(c.StagedDir, c))
		if _, err := app.MakeRepairFiles(c.ID, noProg); err == nil || !strings.Contains(err.Error(), "does not match its record") {
			t.Fatalf("got %v", err)
		}
		if len(filesNamed(c.StagedDir, false, "", ".par2")) != 0 {
			t.Error("repair files were made for damaged data")
		}
	})
	t.Run("the files were put back", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c := builtTestChunk(t, app, "PUT-BACK")
		kept := t.TempDir()
		copyFolderFiles(t, c.StagedDir, kept, isRepairFile)
		removeAllOf(t, par2In(t, c.StagedDir)...)
		medium := t.TempDir()
		if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err == nil {
			t.Fatal("written without repair files")
		}
		copyFolderFiles(t, kept, c.StagedDir, all)
		if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
			t.Fatal(err)
		}
	})
}

// A file that cannot be read just now is not damage, and the package can be written
// once it can be.
func TestRepairAgain_UnreadableIsNotDamage(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "UNREADABLE")
	hide := func(t *testing.T, dir string) (back func()) { // a folder under the name fails every read
		volume, kept := par2In(t, dir)[1], filepath.Join(t.TempDir(), "kept")
		if err := os.Rename(volume, kept); err != nil {
			t.Fatal(err)
		}
		mkdirs(t, volume)
		return func() {
			removeAllOf(t, volume)
			if err := os.Rename(kept, volume); err != nil {
				t.Fatal(err)
			}
		}
	}
	medium := t.TempDir()
	back := hide(t, c.StagedDir)
	_, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg)
	if err == nil || strings.Contains(err.Error(), "damaged") || !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("got %v", err)
	}
	back()
	if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
		t.Fatalf("it cannot be written once the file can be read: %v", err)
	}
	back = hide(t, filepath.Join(medium, c.Name))
	r, err := app.VerifyChunk(c.ID, medium)
	if err != nil || r["repair_files"] != repairUnread || strings.Contains(r["message"].(string), "damaged") {
		t.Errorf("%v %v", r, err)
	}
	back()
	wantVerifies(t, app, c.ID, medium)
}

// Sets with no record that par2's own verify accepts and that could not repair the data.
func TestRepairSet_WholeMeansItCanRepair(t *testing.T) {
	// another package's volume beside this one's index
	foreign := func(t *testing.T, dir, payload string) {
		other := filepath.Join(t.TempDir(), filepath.Base(payload))
		mustWrite(t, other, strings.Repeat("other data", 5000))
		makeSet(t, filepath.Dir(other), other, "-r5", "-n1")
		removeAllOf(t, par2In(t, dir)[1])
		v := par2In(t, filepath.Dir(other))[1]
		if err := copyFile(v, filepath.Join(dir, filepath.Base(v))); err != nil {
			t.Fatal(err)
		}
	}
	someVolumes := func(keep int) func(t *testing.T, dir, payload string) {
		return func(t *testing.T, dir, payload string) {
			makeSet(t, dir, payload, "-r10")
			files := par2In(t, dir)
			if keep > 0 {
				files = files[keep+1:]
			} else {
				files = files[1:2] // the first, so the blocks left do not start at 0
			}
			removeAllOf(t, files...)
		}
	}
	for _, tc := range []struct {
		name   string
		break_ func(t *testing.T, dir, payload string)
	}{{"another set's volume", foreign}, {"most volumes gone", someVolumes(1)}, {"the first volume gone", someVolumes(0)}} {
		t.Run(tc.name+" on a medium", func(t *testing.T) {
			app, c, medium, dir := oldPackage(t)
			tc.break_(t, dir, payloadPathIn(dir, c))
			r, err := app.VerifyChunk(c.ID, medium)
			if err != nil {
				t.Fatal(err)
			}
			wantRepairReport(t, r, "verify_ok", "damaged")
			wantRepairLost(t, app, c.ID)
			if n := len(repairRecord(app.Store.Chunk(c.ID).Copies[0].Sidecars)); n != 0 {
				t.Errorf("%d files were recorded as whole", n)
			}
		})
		t.Run(tc.name+" in staging", func(t *testing.T) {
			app, c := oldStaged(t)
			tc.break_(t, c.StagedDir, payloadPathIn(c.StagedDir, c))
			if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err == nil || !strings.Contains(err.Error(), "repair files") {
				t.Fatalf("it was written: %v", err)
			}
		})
	}
	t.Run("every volume there", func(t *testing.T) {
		app, c, medium, dir := oldPackage(t)
		makeSet(t, dir, payloadPathIn(dir, c), "-r10")
		if r, err := app.VerifyChunk(c.ID, medium); err != nil || r["repair_files"] != repairOK || r["credited"] != 1 {
			t.Errorf("%v %v", r, err)
		}
	})
}

// A package staged before repair files were recorded is checked before its first write,
// and held to them from then on.
func TestRepairSet_OldStagingIsCheckedBeforeTheWrite(t *testing.T) {
	for name, break_ := range map[string]func(t *testing.T, volume string){
		"flipped": flipByte,
		"emptied": func(t *testing.T, volume string) { mustWrite(t, volume, "") },
	} {
		t.Run(name, func(t *testing.T) {
			app, c := oldStaged(t)
			break_(t, par2In(t, c.StagedDir)[1])
			medium := t.TempDir()
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err == nil || !strings.Contains(err.Error(), "damaged") {
				t.Fatalf("got %v", err)
			}
			if _, _, err := burnPackage(t, app, c, false, func(string) {}); err == nil || !strings.Contains(err.Error(), "damaged") {
				t.Fatalf("the burn: %v", err)
			}
			if c = app.Store.Chunk(c.ID); c.Status != "STAGED" || len(c.Copies) != 0 {
				t.Errorf("%s %+v", c.Status, c.Copies)
			}
			if _, err := app.MakeRepairFiles(c.ID, noProg); err != nil {
				t.Fatal(err)
			}
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
				t.Fatal(err)
			}
			wantVerifies(t, app, c.ID, medium)
		})
	}
	t.Run("whole", func(t *testing.T) {
		app, c := oldStaged(t)
		if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err != nil {
			t.Fatal(err)
		}
		if cp := app.Store.Chunk(c.ID).Copies[0]; len(repairRecord(cp.Sidecars)) < 2 {
			t.Errorf("the copy has no record of them: %v", cp.Sidecars)
		}
	})
	t.Run("refilled from an old copy with damaged ones", func(t *testing.T) {
		app, c, old, dir := oldPackage(t)
		flipByte(t, par2In(t, dir)[1])
		if _, err := app.VerifyChunk(c.ID, old); err != nil { // it has no ID, so a check finds it first
			t.Fatal(err)
		}
		if _, err := app.RefillStaging(c.ID, c.Copies[0].VolumeID, "", noProg); err != nil {
			t.Fatal(err)
		}
		medium := t.TempDir()
		if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
			t.Fatal(err)
		}
		wantVerifies(t, app, c.ID, medium)
		if app.Store.Chunk(c.ID).Copies[0].Sidecars[filepath.Base(par2In(t, dir)[1])] != "" {
			t.Error("the old copy took the new build's record")
		}
	})
}

// fakePar2 is a par2 that always stops with that exit code.
func fakePar2(t *testing.T, code string) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	mustWrite(t, src, "package main\n\nimport \"os\"\n\nfunc main() { os.Exit("+code+") }\n")
	bin := filepath.Join(dir, filepath.Base(nativeTools(t)["par2"]))
	if out, err := exec.Command("go", "build", "-o", bin, src).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return bin
}

// Only par2's two verdicts on the files take credit from an old copy.
func TestRepairSet_Par2TroubleIsNotAVerdict(t *testing.T) {
	for code, lost := range map[string]bool{"1": true, "2": true, "3": false, "6": false, "8": false} {
		t.Run("exit "+code, func(t *testing.T) {
			app, c, medium, _ := oldPackage(t)
			cfg := mustConfig(t, app)
			cfg.Tools["par2"] = fakePar2(t, code)
			if err := writeConfigForTest(app, cfg); err != nil {
				t.Fatal(err)
			}
			r, err := app.VerifyChunk(c.ID, medium)
			if err != nil {
				t.Fatal(err)
			}
			if lost {
				wantRepairReport(t, r, "verify_ok", "damaged")
				return
			}
			if r["verify_ok"] != true || r["credited"] != 1 || r["repair_files"] != repairUnrecorded || !strings.Contains(r["message"].(string), "could not be checked") {
				t.Errorf("got %v", r)
			}
		})
	}
}

// follow does what a message says to do for a copy on volume vol, and returns the folder
// the new copy is under.
func follow(t *testing.T, app *App, id, vol int, msg, medium string) string {
	t.Helper()
	_, next, _ := strings.Cut(msg, "use ")
	if strings.Contains(next, "Make repair files again") {
		if _, err := app.MakeRepairFiles(id, noProg); err != nil {
			t.Fatalf("%q: %v", msg, err)
		}
	}
	if strings.Contains(next, "Refill staging") {
		if _, err := app.RefillStaging(id, vol, "", noProg); err != nil {
			t.Fatalf("%q: %v", msg, err)
		}
	}
	switch {
	case strings.Contains(next, "Re-write this copy"):
		if _, err := app.RewriteCopy(id, vol, 0, 0, 0, noProg); err != nil {
			t.Fatalf("%q: %v", msg, err)
		}
	case strings.Contains(next, "Write to volume"):
		medium = t.TempDir()
		if _, err := app.WriteChunk(id, medium, 0, 0, 0, vol, noProg); err != nil {
			t.Fatalf("%q: %v", msg, err)
		}
	default:
		t.Fatalf("no step to follow: %q", msg)
	}
	return medium
}

// The next step a check gives works in the state the package is in.
func TestRepairAgain_TheNextStepWorks(t *testing.T) {
	for _, tc := range []struct {
		name, says string
		spoil      func(t *testing.T, app *App, c *Chunk)
	}{
		{"staging whole", "use Re-write", func(*testing.T, *App, *Chunk) {}},
		{"staging has lost them too", "use Make repair files again", func(t *testing.T, _ *App, c *Chunk) { removeAllOf(t, par2In(t, c.StagedDir)[1]) }},
		{"a failed build since", "use Re-write", func(t *testing.T, app *App, c *Chunk) {
			c.Status = "FAILED"
			app.Store.UpdateChunk(c)
			if err := app.BuildChunk(c.ID, noProg); err == nil {
				t.Fatal("it was built without its source")
			}
		}},
		{"staging gone", "use Refill staging", func(t *testing.T, _ *App, c *Chunk) {
			if err := os.RemoveAll(c.StagedDir); err != nil {
				t.Fatal(err)
			}
		}},
		{"staging gone and a failed build since", "use Refill staging", func(t *testing.T, app *App, c *Chunk) {
			if err := os.RemoveAll(c.StagedDir); err != nil {
				t.Fatal(err)
			}
			c.Status = "FAILED"
			app.Store.UpdateChunk(c)
			_ = app.BuildChunk(c.ID, noProg)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c, medium, _ := copiedPackage(t, app, "NEXT-STEP")
			if err := os.RemoveAll(c.SrcRoot); err != nil { // nothing can be built
				t.Fatal(err)
			}
			tc.spoil(t, app, c)
			removeAllOf(t, par2In(t, filepath.Join(medium, c.Name))...)
			r, err := app.VerifyChunk(c.ID, medium)
			if err != nil {
				t.Fatal(err)
			}
			wantRepairLost(t, app, c.ID)
			msg := r["message"].(string)
			if !strings.Contains(msg, tc.says) {
				t.Errorf("want %q in %q", tc.says, msg)
			}
			medium = follow(t, app, c.ID, c.Copies[0].VolumeID, msg, medium)
			wantVerifies(t, app, c.ID, medium)
			if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 1 {
				t.Errorf("%d verified copies", n)
			}
		})
	}
	t.Run("an old copy with none", func(t *testing.T) {
		app, c, medium, dir := oldPackage(t)
		removeAllOf(t, par2In(t, dir)...)
		r, err := app.VerifyChunk(c.ID, medium)
		if err != nil {
			t.Fatal(err)
		}
		medium = follow(t, app, c.ID, c.Copies[0].VolumeID, r["message"].(string), medium)
		wantVerifies(t, app, c.ID, medium)
	})
	t.Run("a copy without its notes", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, flat, _ := adoptedAtRoot(t, app, "NO-NOTES")
		removeAllOf(t, append(par2In(t, flat), filepath.Join(flat, "RESTORE.txt"))...)
		r, err := app.VerifyChunk(c.ID, flat)
		if err != nil || !strings.Contains(r["message"].(string), "restore it to a folder") {
			t.Fatalf("%v %v", r, err)
		}
		if _, err := app.RestoreChunk(c.ID, flat, t.TempDir(), nil, noProg); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a spanned set", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, body := privateChunk(t, app, "NEXT-SPAN", true)
		pool := t.TempDir()
		for _, tape := range writeSpanSet(t, app, c.ID, t.TempDir(), "tape", 0) {
			copyFolderFiles(t, filepath.Join(tape, c.Name), pool, func(n string) bool { return !isRepairFile(n) })
		}
		c = app.Store.Chunk(c.ID)
		joined := filepath.Join(t.TempDir(), c.Name)
		mkdirs(t, joined)
		if err := copyFile(payloadPathIn(c.StagedDir, c), filepath.Join(joined, payloadName(c))); err != nil {
			t.Fatal(err)
		}
		r, err := app.VerifyChunk(c.ID, joined)
		if err != nil || !strings.Contains(r["message"].(string), "use Refill staging with it, and write the set again") {
			t.Fatalf("%v %v", r, err)
		}
		if _, err := app.RefillStaging(c.ID, c.Copies[0].VolumeID, pool, noProg); err != nil {
			t.Fatal(err)
		}
		again := t.TempDir()
		for _, tape := range writeSpanSet(t, app, c.ID, t.TempDir(), "new", 0) {
			copyFolderFiles(t, filepath.Join(tape, c.Name), again, all)
		}
		par2In(t, again)
		wantRestores(t, app, c.ID, again, body)
	})
}

// An adopted set is judged from its repair blocks when only the index is gone.
func TestRepairSet_AdoptedWithoutAnIndex(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, flat, vol := adoptedAtRoot(t, app, "ADOPTED-NO-INDEX")
	removeAllOf(t, par2In(t, flat)[0])
	for range 2 { // and again from the record
		r, err := app.VerifyChunk(c.ID, flat)
		if err != nil || r["verify_ok"] != true || r["credited"] != 1 || r["repair_files"] != repairOK {
			t.Fatalf("%v %v", r, err)
		}
	}
	// Staging refilled from it gets the index RESTORE.txt names.
	if _, err := app.RefillStaging(c.ID, vol, flat, noProg); err != nil {
		t.Fatal(err)
	}
	par2In(t, app.Store.Chunk(c.ID).StagedDir)
	// par2 can still repair the data from it.
	flipByte(t, payloadPathIn(flat, c))
	res, err := app.RestoreChunk(c.ID, flat, t.TempDir(), nil, noProg)
	if err != nil || res["repaired"] != true {
		t.Errorf("%v %v", res, err)
	}
}

// An adopted package that does not say whether it has repair files is not silent, and
// "never checked" and "checked, none found" are told apart.
func TestRepairSet_NeverCheckedAndNoneFoundDiffer(t *testing.T) {
	app, c, medium, dir := oldPackage(t)
	label := func() string { c := app.Store.Chunk(c.ID); return c.repairFilesLabel(&c.Copies[0]) }
	if got := label(); got != repairUnrecorded {
		t.Errorf("before any check: %q", got)
	}
	removeAllOf(t, par2In(t, dir)...)
	for name, check := range map[string]func() error{
		"verify":   func() error { _, err := app.VerifyChunk(c.ID, medium); return err },
		"campaign": func() error { _, err := app.VerifyCampaign(medium, VerifyB, noProg); return err },
	} {
		if err := check(); err != nil {
			t.Fatal(err)
		}
		if got := label(); got != repairNoneFound {
			t.Errorf("after a %s: %q", name, got)
		}
	}
	if err := app.Store.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	if app.Store, err = openTestStore(t, app.DataDir); err != nil {
		t.Fatal(err)
	}
	if got := label(); got != repairNoneFound {
		t.Errorf("after a restart: %q", got)
	}
	for _, v := range app.Store.Volumes() {
		for _, check := range app.AssessFinalize(v, "", mustConfig(t, app)).Checks {
			if v.ID == app.Store.Chunk(c.ID).Copies[0].VolumeID && check.Key == "verify" && !strings.Contains(check.Detail, "found no repair files") {
				t.Errorf("sealing says only %q", check.Detail)
			}
		}
	}
	unknown := &Chunk{Name: "U", Adopted: true}
	if unknown.repairFilesLabel(&Copy{}) != repairUnrecorded {
		t.Error("an adopted package with no manifest has no warning")
	}
	if r := app.checkRepairFiles(unknown, nil, filepath.Join(t.TempDir(), "U.tar"), nil); r.State != repairUnrecorded {
		t.Errorf("its check says %q", r.State)
	}
}

// The first check of an older copy says it is the slow one, shows par2's progress, and
// is not repeated.
func TestRepairSet_FirstCheckSaysSoOnce(t *testing.T) {
	app, _, medium, _ := oldPackage(t)
	for _, first := range []bool{true, false} {
		said := false
		res, err := app.VerifyCampaign(medium, VerifyB, func(_ float64, s string) { said = said || strings.Contains(s, "first time only") })
		if err != nil {
			t.Fatal(err)
		}
		if said != first || (res["notice"] != nil) != first {
			t.Errorf("first=%v: progress %v, notice %v", first, said, res["notice"])
		}
	}
}

// A restore never hands over another package's data, whatever par2 says of it.
func TestRepairSet_RestoreComparesTheRecordedHash(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		app, _ := newTestApp(t, nativeTools(t))
		c, medium, _ := copiedPackage(t, app, "RIGHT-NAME")
		dir := filepath.Join(medium, c.Name)
		payload := payloadPathIn(dir, c)
		mustWrite(t, payload, strings.Repeat("another package's data", 5000))
		makeSet(t, dir, payload, "-r5", "-n1")
		if damaged { // par2 repairs it to that other package's data
			flipByte(t, payload)
		}
		out := t.TempDir()
		if _, err := app.RestoreChunk(c.ID, dir, out, nil, noProg); err == nil || !strings.Contains(err.Error(), "not a copy of") {
			t.Errorf("damaged=%v: %v", damaged, err)
		}
		if _, err := os.Stat(filepath.Join(out, privateFileName)); err == nil {
			t.Error("a file was restored")
		}
	}
}

// Burning a disc whose repair files come out bad again and again leaves one such record.
func TestRepairSet_ReburnsLeaveOneRecord(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "REBURN")
	mount := t.TempDir()
	cfg := mustConfig(t, app)
	cfg.BurnCommand = `xorriso -outdev /dev/sr0 -volid "{LABEL}" -map "{SRC}" / -commit`
	cfg.BurnVerifyMount = mount
	if err := writeConfigForTest(app, cfg); err != nil {
		t.Fatal(err)
	}
	prev := runBurnProgram
	t.Cleanup(func() { runBurnProgram = prev })
	bad := true
	runBurnProgram = func([]string) error { // each disc goes in the same drive
		removeAllOf(t, filesNamed(mount, false, "", "")...)
		copyFolderFiles(t, c.StagedDir, mount, all)
		if bad {
			flipByte(t, par2In(t, mount)[1])
		}
		return nil
	}
	burn := func() error {
		q := app.Store.AddBurnQueue(BurnQueue{Name: "Q", MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: c.ID, Status: "PENDING"}}})
		_, err := app.BurnNext(q.ID, noProg)
		return err
	}
	for range 3 {
		if err := burn(); err == nil {
			t.Fatal("a disc with bad repair files passed")
		}
		if n := app.Store.Chunk(c.ID).CurrentCopyCount(); n != 1 {
			t.Fatalf("%d copies on record", n)
		}
	}
	bad = false
	if err := burn(); err != nil {
		t.Fatal(err)
	}
	if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 1 {
		t.Errorf("%d verified copies", n)
	}
}

// A recorded file that is not among those written stops the copy being recorded.
func TestRepairFiles_EveryRecordedFileMustBeWritten(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "ONE-SHORT")
	prev := writeAfterPayloadHook
	t.Cleanup(func() { writeAfterPayloadHook = prev })
	gone := payloadName(c) + ".vol999+1.par2"
	// The folder was listed before this: a file recorded and not listed is one that went
	// between the check of staging and the listing.
	writeAfterPayloadHook = func() error {
		c := app.Store.Chunk(c.ID)
		c.Sidecars = withRepairRecord(c.Sidecars, map[string]string{gone: "h"})
		return nil
	}
	if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err == nil || !strings.Contains(err.Error(), "went missing") || !strings.Contains(err.Error(), gone) {
		t.Fatalf("got %v", err)
	}
	if n := len(app.Store.Chunk(c.ID).Copies); n != 0 {
		t.Errorf("%d copies on record", n)
	}
}
