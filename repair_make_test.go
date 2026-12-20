//go:build !guionly

package main

// Making a package's repair files again, packages from before they were recorded, and what
// a write over an earlier copy does to its credit.

import (
	"os"
	"path/filepath"
	"reflect"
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

// Burning a disc whose repair files come out bad again and again leaves one such record.
func TestRepairAgain_ReburnsLeaveOneRecord(t *testing.T) {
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

// Damaged data gets no repair files, and the package can be built again.
func TestRepairAgain_NotFromDamagedData(t *testing.T) {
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
	if err := app.BuildChunk(c.ID, noProg); err != nil {
		t.Fatalf("it cannot be built again: %v", err)
	}
	if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err != nil {
		t.Fatal(err)
	}
}

// folderFiles is each file directly in dir with its content.
func folderFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, p := range filesNamed(dir, false, "", "") {
		out[filepath.Base(p)] = mustRead(t, p)
	}
	return out
}

// A staged folder that is a link, or is inside a source, is never written to.
func TestRepairAgain_NeverWritesToASource(t *testing.T) {
	for _, link := range []bool{true, false} {
		app, _ := newTestApp(t, nativeTools(t))
		c := builtTestChunk(t, app, "LINKED")
		source := filepath.Join(t.TempDir(), "source")
		mkdirs(t, source)
		app.Store.AddFolder(app.Store.AddCollection("SRC").ID, source)
		theirs := filepath.Join(source, "LINKED")
		copyFolderFiles(t, c.StagedDir, theirs, all)
		flipByte(t, par2In(t, theirs)[1])
		if len(app.Store.SourceRoots()) == 0 {
			t.Fatal("no source")
		}
		if link {
			if err := os.RemoveAll(c.StagedDir); err != nil {
				t.Fatal(err)
			}
			mustDirLink(t, c.StagedDir, theirs)
		} else {
			c.StagedDir = theirs
			app.Store.UpdateChunk(c)
		}
		before, beside := folderFiles(t, theirs), len(entryNames(t, source))
		if _, err := app.MakeRepairFiles(c.ID, noProg); err == nil || link && !strings.Contains(err.Error(), "is a link to another place") {
			t.Errorf("link=%v: got %v", link, err)
		}
		if !reflect.DeepEqual(folderFiles(t, theirs), before) || len(entryNames(t, source)) != beside {
			t.Errorf("link=%v: the source was changed", link)
		}
	}
}

func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// A failed package becomes STAGED only when it can really be written.
func TestRepairAgain_StagedOnlyWhenItCanBeWritten(t *testing.T) {
	failed := func(t *testing.T, app *App, c *Chunk) {
		c.Status, c.Error = "FAILED", "stopped"
		app.Store.UpdateChunk(c)
		removeAllOf(t, par2In(t, c.StagedDir)[1])
	}
	t.Run("without RESTORE.txt", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c := builtTestChunk(t, app, "NO-NOTE")
		failed(t, app, c)
		removeAllOf(t, filepath.Join(c.StagedDir, "RESTORE.txt"))
		res, err := app.MakeRepairFiles(c.ID, noProg)
		if err != nil || res["status"] != "FAILED" || !strings.Contains(res["message"].(string), "Build it again") {
			t.Fatalf("%v %v", res, err)
		}
		if err := app.BuildChunk(c.ID, noProg); err != nil {
			t.Fatalf("what the message says does not work: %v", err)
		}
	})
	t.Run("every tape written", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, _ := privateChunk(t, app, "SPAN-FAILED", true)
		writeSpanSet(t, app, c.ID, t.TempDir(), "tape", 0)
		c = app.Store.Chunk(c.ID)
		c.Copies = nil // its final check failed
		failed(t, app, c)
		res, err := app.MakeRepairFiles(c.ID, noProg)
		if err != nil || res["status"] != "FAILED" || strings.Contains(res["message"].(string), "can be written") {
			t.Fatalf("%v %v", res, err)
		}
	})
	t.Run("with everything", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c := builtTestChunk(t, app, "ALL-THERE")
		failed(t, app, c)
		res, err := app.MakeRepairFiles(c.ID, noProg)
		if err != nil || res["status"] != "STAGED" || !strings.Contains(res["message"].(string), "can be written") {
			t.Fatalf("%v %v", res, err)
		}
		if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err != nil {
			t.Fatal(err)
		}
	})
}

// A package staged before repair files were recorded gets a new set before it is written,
// whatever the old one is.
func TestRepairAgain_OldStagingGetsANewSet(t *testing.T) {
	whole := func(t *testing.T, app *App, c *Chunk) {
		t.Helper()
		if n := len(repairRecord(c.Sidecars)); n < 2 || checkStagedRepairFiles(c, true) != nil {
			t.Errorf("staging has no whole set on record: %v", c.Sidecars)
		}
	}
	for name, break_ := range map[string]func(t *testing.T, dir string){
		"whole":   func(*testing.T, string) {},
		"flipped": func(t *testing.T, dir string) { flipByte(t, par2In(t, dir)[1]) },
		"emptied": func(t *testing.T, dir string) { mustWrite(t, par2In(t, dir)[1], "") },
		"gone":    func(t *testing.T, dir string) { removeAllOf(t, par2In(t, dir)...) },
	} {
		t.Run(name+", written", func(t *testing.T) {
			app, c := oldStaged(t)
			break_(t, c.StagedDir)
			medium := t.TempDir()
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
				t.Fatal(err)
			}
			whole(t, app, app.Store.Chunk(c.ID))
			r, err := app.VerifyChunk(c.ID, medium)
			if err != nil || r["verify_ok"] != true || r["repair_files"] != repairOK {
				t.Fatalf("%v %v", r, err)
			}
		})
		t.Run(name+", burned", func(t *testing.T) {
			app, c := oldStaged(t)
			break_(t, c.StagedDir)
			if _, _, err := burnPackage(t, app, c, false, func(string) {}); err != nil {
				t.Fatal(err)
			}
			c = app.Store.Chunk(c.ID)
			whole(t, app, c)
			if c.VerifiedCopyCount() != 1 {
				t.Errorf("%+v", c.Copies)
			}
		})
	}
	t.Run("damaged data", func(t *testing.T) {
		app, c := oldStaged(t)
		flipByte(t, payloadPathIn(c.StagedDir, c))
		medium := t.TempDir()
		if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err == nil || !strings.Contains(err.Error(), "does not match its record") {
			t.Fatalf("got %v", err)
		}
		if got := app.Store.Chunk(c.ID); got.Status != "FAILED" || len(entryNames(t, medium)) != 0 {
			t.Errorf("%s", got.Status)
		}
	})
	t.Run("an old copy keeps its own record", func(t *testing.T) {
		app, c, _, _ := oldPackage(t)
		c.StagedDir = filepath.Join(mustConfig(t, app).StagingDir, c.Name)
		copyFolderFiles(t, c.Copies[0].Path, c.StagedDir, all)
		app.Store.UpdateChunk(c)
		medium := t.TempDir()
		if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
			t.Fatal(err)
		}
		c = app.Store.Chunk(c.ID)
		if c.repairFilesLabel(&c.Copies[0]) != repairUnrecorded || c.repairFilesLabel(&c.Copies[1]) != "" {
			t.Errorf("%+v", c.Copies)
		}
	})
}

// A copy from before repair files were recorded, on a real catalog of that time, keeps its
// credit with a warning whatever its repair files are, and they are not read.
func TestRepairAgain_OldCopiesAreNotJudged(t *testing.T) {
	for _, tc := range append(repairBreaks[:len(repairBreaks):len(repairBreaks)], struct {
		name, word string
		break_     func(t *testing.T, dir string)
	}{"nothing wrong", "", func(*testing.T, string) {}}) {
		t.Run(tc.name, func(t *testing.T) {
			app, c, medium, dir := oldPackage(t)
			tc.break_(t, dir)
			r, err := app.VerifyChunk(c.ID, medium)
			if err != nil || r["verify_ok"] != true || r["credited"] != 1 || r["repair_files"] != repairUnrecorded {
				t.Fatalf("%v %v", r, err)
			}
			if msg := r["message"].(string); !strings.Contains(msg, "Warning") || !strings.Contains(msg, "still counts as a copy") {
				t.Errorf("the message says %q", msg)
			}
			res, err := app.VerifyCampaign(medium, VerifyB, noProg)
			if err != nil {
				t.Fatal(err)
			}
			if row := res["results"].([]map[string]any)[0]; res["ok"] != 1 || row["repair_files"] != repairUnrecorded || row["message"] == nil {
				t.Errorf("the campaign: %v", res)
			}
			c = app.Store.Chunk(c.ID)
			if c.VerifiedCopyCount() != 1 || c.repairFilesLabel(&c.Copies[0]) != repairUnrecorded || len(repairRecord(c.Copies[0].Sidecars)) != 0 {
				t.Errorf("the copy: %+v", c.Copies[0])
			}
		})
	}
	if u := (&Chunk{Name: "U", Adopted: true}); u.repairFilesLabel(&Copy{}) != repairUnrecorded {
		t.Error("an adopted package with no manifest has no warning")
	}
}

// Staging is refilled from a verified copy only, and a refill from an old copy gets a new
// set when it is written.
func TestRepairAgain_Refill(t *testing.T) {
	t.Run("not from a copy that lost its repair files", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, medium, _ := copiedPackage(t, app, "REFILL-LOST")
		removeAllOf(t, par2In(t, filepath.Join(medium, c.Name))...)
		if _, err := app.VerifyChunk(c.ID, medium); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(c.StagedDir); err != nil {
			t.Fatal(err)
		}
		if _, err := app.RefillStaging(c.ID, c.Copies[0].VolumeID, "", noProg); err == nil {
			t.Error("it was refilled")
		}
	})
	t.Run("from an old copy with damaged ones", func(t *testing.T) {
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
		if r, err := app.VerifyChunk(c.ID, medium); err != nil || r["repair_files"] != repairOK {
			t.Errorf("%v %v", r, err)
		}
	})
}

// The step a check gives for a copy that lost its repair files works in the state the
// package is in, and is never to refill from that copy.
func TestRepairAgain_TheNextStepWorks(t *testing.T) {
	gone := func(t *testing.T, dirs ...string) {
		for _, d := range dirs {
			if err := os.RemoveAll(d); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		name, says string
		spoil      func(t *testing.T, app *App, c *Chunk)
		do         func(t *testing.T, app *App, c *Chunk, medium string)
	}{
		{"staging whole", "use Write to volume", func(t *testing.T, _ *App, c *Chunk) { gone(t, c.SrcRoot) }, nil},
		{"staging has lost them too", "use Write to volume", func(t *testing.T, _ *App, c *Chunk) {
			gone(t, c.SrcRoot)
			removeAllOf(t, par2In(t, c.StagedDir)[1])
		}, func(t *testing.T, app *App, c *Chunk, _ string) {
			if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err == nil || !strings.Contains(err.Error(), "use Make repair files again") && !strings.Contains(err.Error(), "Use Make repair files again") {
				t.Fatalf("got %v", err)
			}
			if _, err := app.MakeRepairFiles(c.ID, noProg); err != nil {
				t.Fatal(err)
			}
		}},
		{"another copy is verified", "use Refill staging on a copy that is verified", func(t *testing.T, app *App, c *Chunk) {
			vol := app.Store.AddVolume(Volume{Label: "OTHER", Kind: "HDD"})
			if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, vol.ID, noProg); err != nil {
				t.Fatal(err)
			}
			gone(t, c.SrcRoot, c.StagedDir)
		}, func(t *testing.T, app *App, c *Chunk, _ string) {
			for _, cp := range c.Copies {
				if cp.VerifyOK != nil && *cp.VerifyOK {
					if _, err := app.RefillStaging(c.ID, cp.VolumeID, "", noProg); err != nil {
						t.Fatal(err)
					}
				}
			}
		}},
		{"staging gone", "build the package again if", func(t *testing.T, _ *App, c *Chunk) { gone(t, c.StagedDir) },
			func(t *testing.T, app *App, c *Chunk, _ string) {
				if err := app.BuildChunk(c.ID, noProg); err != nil {
					t.Fatal(err)
				}
			}},
		{"staging and source gone", "restore this one to a folder", func(t *testing.T, _ *App, c *Chunk) { gone(t, c.SrcRoot, c.StagedDir) },
			func(t *testing.T, app *App, c *Chunk, medium string) {
				out := t.TempDir()
				if _, err := app.RestoreChunk(c.ID, filepath.Join(medium, c.Name), out, nil, noProg); err != nil {
					t.Fatal(err)
				}
				if len(entryNames(t, out)) == 0 {
					t.Error("nothing was restored")
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c, medium, _ := copiedPackage(t, app, "NEXT-STEP")
			tc.spoil(t, app, c)
			removeAllOf(t, par2In(t, filepath.Join(medium, c.Name))...)
			r, err := app.VerifyChunk(c.ID, medium)
			if err != nil {
				t.Fatal(err)
			}
			if msg := r["message"].(string); !strings.Contains(msg, tc.says) {
				t.Errorf("want %q in %q", tc.says, msg)
			}
			if tc.do != nil {
				tc.do(t, app, app.Store.Chunk(c.ID), medium)
			}
			if tc.name == "staging and source gone" {
				return
			}
			next := t.TempDir()
			if _, err := app.WriteChunk(c.ID, next, 0, 0, 0, 0, noProg); err != nil {
				t.Fatal(err)
			}
			wantVerifies(t, app, c.ID, next)
		})
	}
}

// A copy of the same bytes that a write replaces has lost the repair file that earned its
// credit once another has taken the name: one the drive did not confirm, or one that
// changed in staging during the write.
func TestRepairAgain_AReplacedRepairFileTakesTheCredit(t *testing.T) {
	setup := func(t *testing.T) (*App, *Chunk, string, int) {
		app, _ := newTestApp(t, nativeTools(t))
		c := builtTestChunk(t, app, "REPLACED-PARITY")
		medium := createdForTest(t, app, filepath.Join(t.TempDir(), "dest"))
		vol := app.Store.AddVolume(Volume{Label: "HDD-01", Kind: "HDD"}).ID
		if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, vol, noProg); err != nil {
			t.Fatal(err)
		}
		if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 1 {
			t.Fatalf("%d verified copies before", n)
		}
		return app, c, medium, vol
	}
	t.Run("not confirmed", func(t *testing.T) {
		app, c, medium, vol := setup(t)
		flipByte(t, par2In(t, filepath.Join(medium, c.Name))[1]) // gone bad since it was checked
		on := true
		calls := failPublishOf(t, &on, func(final string) bool { return strings.Contains(filepath.Base(final), ".vol") })
		if _, err := app.RewriteCopy(c.ID, vol, 0, 0, 0, noProg); err == nil || *calls == 0 {
			t.Fatalf("calls %d, %v", *calls, err)
		}
		if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 0 {
			t.Errorf("%d verified copies", n)
		}
		on = false
		wantVerifies(t, app, c.ID, medium) // a check settles it
	})
	t.Run("changed in staging", func(t *testing.T) {
		app, c, medium, vol := setup(t)
		prev := writeAfterPayloadHook
		t.Cleanup(func() { writeAfterPayloadHook = prev })
		volume := par2In(t, c.StagedDir)[1]
		writeAfterPayloadHook = func() error { flipByte(t, volume); return nil }
		if _, err := writeOver(t, app, c.ID, medium, vol); err == nil {
			t.Fatal("the copy was recorded")
		}
		if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 0 {
			t.Errorf("%d verified copies", n)
		}
	})
}
