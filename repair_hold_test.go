//go:build !guionly

package main

// Making repair files again while something else changes staging, when par2 fails, and
// when the package cannot be written afterwards.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// usePar2 sets a par2 that runs the real one and then the Go statements after, or only
// those when real is false.
func usePar2(t *testing.T, app *App, real bool, after string) {
	t.Helper()
	bin, dir := nativeTools(t)["par2"], t.TempDir()
	first := ""
	if real {
		first = fmt.Sprintf("c := exec.Command(%q, os.Args[1:]...)\n\tc.Stdout, c.Stderr = os.Stdout, os.Stderr\n\tif c.Run() != nil {\n\t\tos.Exit(9)\n\t}\n\t", bin)
	}
	src := filepath.Join(dir, "main.go")
	mustWrite(t, src, "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"os/exec\"\n)\n\nvar _, _ = exec.Command, fmt.Println\n\nfunc main() {\n\t"+first+after+"\n}\n")
	stand := filepath.Join(dir, filepath.Base(bin))
	if out, err := exec.Command("go", "build", "-o", stand, src).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	cfg := mustConfig(t, app)
	cfg.Tools["par2"] = stand
	if err := writeConfigForTest(app, cfg); err != nil {
		t.Fatal(err)
	}
}

// repairJobs are the jobs that make a set for a package staged before they were recorded.
var repairJobs = map[string]func(t *testing.T, app *App, c *Chunk, medium string) error{
	"button": func(_ *testing.T, app *App, c *Chunk, _ string) error {
		_, err := app.MakeRepairFiles(c.ID, noProg)
		return err
	},
	"write": func(_ *testing.T, app *App, c *Chunk, medium string) error {
		_, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg)
		return err
	},
	"burn": func(t *testing.T, app *App, c *Chunk, _ string) error {
		_, _, err := burnPackage(t, app, c, false, func(string) {})
		return err
	},
}

// Something put in the place of the staged folder while par2 runs is never written into,
// and nothing is moved out of it.
func TestRepairHold_AFolderSwappedInIsLeftAlone(t *testing.T) {
	link := `os.Symlink(to, at)`
	if filepath.Separator == '\\' {
		link = `exec.Command("cmd", "/c", "mklink", "/J", at, to).Run()`
	}
	for what, swap := range map[string]string{"source": link, "outside folder": link, "real folder": `os.Rename(to, at)`} {
		for job, run := range repairJobs {
			t.Run(what+" "+job, func(t *testing.T) {
				app, c := oldStaged(t)
				flipByte(t, par2In(t, c.StagedDir)[1])
				outside := filepath.Join(t.TempDir(), "outside")
				theirs := filepath.Join(outside, c.Name)
				copyFolderFiles(t, c.StagedDir, theirs, all)
				flipByte(t, par2In(t, theirs)[0])
				if what == "source" {
					app.Store.AddFolder(app.Store.AddCollection("SRC").ID, outside)
				}
				own := c.StagedDir + "-own"
				usePar2(t, app, true, fmt.Sprintf("at, to := %q, %q\n\tif err := os.Rename(at, %q); err != nil {\n\t\tos.Exit(9)\n\t}\n\tif err := %s; err != nil {\n\t\tos.Exit(9)\n\t}", c.StagedDir, theirs, own, swap))
				wantOwn, wantTheirs, medium := folderFiles(t, c.StagedDir), folderFiles(t, theirs), t.TempDir()

				err := run(t, app, c, medium)
				if err == nil || !strings.Contains(err.Error(), "replaced during this job") {
					t.Errorf("got %v", err)
				}
				if _, err := os.Lstat(own); err != nil {
					t.Fatalf("nothing was swapped: %v", err)
				}
				if !reflect.DeepEqual(folderFiles(t, c.StagedDir), wantTheirs) {
					t.Errorf("the folder swapped in was changed: %v", entryNames(t, c.StagedDir))
				}
				if !reflect.DeepEqual(folderFiles(t, own), wantOwn) {
					t.Errorf("the package's own folder was changed: %v", entryNames(t, own))
				}
				if n := len(entryNames(t, medium)); n != 0 {
					t.Errorf("%d entries were written", n)
				}
				if got := app.Store.Chunk(c.ID); got.Status != "STAGED" || len(repairRecord(got.Sidecars)) != 0 || len(got.Copies) != 0 {
					t.Errorf("the package: %s %v", got.Status, got.Sidecars)
				}
				if left := len(app.Leftovers()); left != 0 {
					t.Errorf("%d leftovers", left)
				}
			})
		}
	}
}

// A par2 that fails changes nothing, and the message says so and what to do.
func TestRepairHold_Par2FailureGivesANextStep(t *testing.T) {
	for job, run := range repairJobs {
		t.Run(job, func(t *testing.T) {
			app, c := oldStaged(t)
			usePar2(t, app, false, `fmt.Fprintln(os.Stderr, "There is not enough space on the disk."); os.Exit(8)`)
			before, medium := folderFiles(t, c.StagedDir), t.TempDir()
			err := run(t, app, c, medium)
			for _, want := range []string{"not enough space", "Nothing was written", "package is unchanged", "Free space in staging", "par2 setting"} {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("want %q in %v", want, err)
				}
			}
			if !reflect.DeepEqual(folderFiles(t, c.StagedDir), before) || len(entryNames(t, medium)) != 0 || app.Store.Chunk(c.ID).Status != "STAGED" {
				t.Error("something was changed")
			}
			cfg := mustConfig(t, app)
			cfg.Tools["par2"] = nativeTools(t)["par2"]
			if err := writeConfigForTest(app, cfg); err != nil {
				t.Fatal(err)
			}
			if err := run(t, app, app.Store.Chunk(c.ID), medium); err != nil {
				t.Errorf("it does not work once par2 does: %v", err)
			}
		})
	}
}

// What a stopped job leaves in staging is listed with the other leftovers.
func TestRepairHold_AStoppedJobIsListed(t *testing.T) {
	app, c := oldStaged(t)
	seen := filepath.Join(t.TempDir(), "args")
	usePar2(t, app, false, fmt.Sprintf(`os.WriteFile(%q, []byte(os.Args[len(os.Args)-1]), 0o600); os.Exit(8)`, seen))
	if _, err := app.MakeRepairFiles(c.ID, noProg); err == nil {
		t.Fatal("par2 did not fail")
	}
	work := filepath.Dir(mustRead(t, seen))
	mkdirs(t, work) // as a stopped run leaves it
	if l := app.leftoverAt(work); l == nil || l.Kind != kindRefill.label {
		t.Errorf("%s is not listed: %v", work, app.Leftovers())
	}
}

// When the package still cannot be written, the message does not send the user to a build
// that is refused, and what it says works.
func TestRepairHold_DamagedNotesSayWhatIsTrue(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "BAD-NOTE")
	note := filepath.Join(c.StagedDir, "RESTORE.txt")
	kept := mustRead(t, note)
	mustWrite(t, note, "changed")
	removeAllOf(t, par2In(t, c.StagedDir)[1])
	res, err := app.MakeRepairFiles(c.ID, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if app.BuildChunk(c.ID, noProg) == nil {
		t.Fatal("it can be built after all")
	}
	msg := res["message"].(string)
	if strings.Contains(msg, "rebuild") || !strings.Contains(msg, "RESTORE.txt") || !strings.Contains(msg, "Put the original file back") {
		t.Errorf("the message says %q", msg)
	}
	mustWrite(t, note, kept)
	if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err != nil {
		t.Errorf("what it says does not work: %v", err)
	}
}

// Two old copies at one path, on two drives that cannot be told apart, keep their credit
// when one is read after a new write has recorded repair files for the package.
func TestRepairHold_OldCopiesThatCannotBeToldApart(t *testing.T) {
	for _, campaign := range []bool{false, true} {
		app, c, medium, dir := oldPackage(t)
		if _, err := app.VerifyChunk(c.ID, medium); err != nil {
			t.Fatal(err)
		}
		c = app.Store.Chunk(c.ID)
		second := c.Copies[0]
		second.VolumeID = app.Store.AddVolume(Volume{Label: "SAME-LETTER", Kind: "HDD"}).ID
		c.Copies = append(c.Copies, second)
		c.StagedDir = filepath.Join(mustConfig(t, app).StagingDir, c.Name)
		copyFolderFiles(t, dir, c.StagedDir, all)
		app.Store.UpdateChunk(c)
		removeAllOf(t, par2In(t, dir)[1])
		if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err != nil {
			t.Fatal(err)
		}
		if c = app.Store.Chunk(c.ID); c.VerifiedCopyCount() != 3 || len(repairRecord(c.Sidecars)) == 0 {
			t.Fatalf("%d verified copies: %+v, %v", c.VerifiedCopyCount(), c.Copies, c.Sidecars)
		}
		var state any
		if campaign {
			res, err := app.VerifyCampaign(medium, VerifyB, noProg)
			if err != nil {
				t.Fatal(err)
			}
			state = res["results"].([]map[string]any)[0]["repair_files"]
		} else {
			res, err := app.VerifyChunk(c.ID, medium)
			if err != nil {
				t.Fatal(err)
			}
			state = res["repair_files"]
		}
		if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 3 || state != repairUnrecorded {
			t.Errorf("campaign=%v: %d of 3 copies count, repair files %v", campaign, n, state)
		}
	}
}

// A folder put in the place of the work folder while par2 runs gives nothing to staging.
func TestRepairHold_AWorkFolderSwappedInIsNotUsed(t *testing.T) {
	app, c := oldStaged(t)
	theirs := filepath.Join(t.TempDir(), "theirs")
	copyFolderFiles(t, c.StagedDir, theirs, all)
	flipByte(t, par2In(t, theirs)[1])
	flipByte(t, par2In(t, c.StagedDir)[1])
	seen := filepath.Join(t.TempDir(), "work")
	usePar2(t, app, true, fmt.Sprintf(`work := os.Args[len(os.Args)-1]
	for work[len(work)-1] != '/' && work[len(work)-1] != '\\' {
		work = work[:len(work)-1]
	}
	work = work[:len(work)-1]
	if os.Rename(work, work+"-own") != nil || os.Rename(%q, work) != nil || os.WriteFile(%q, []byte(work), 0o600) != nil {
		os.Exit(9)
	}`, theirs, seen))
	staged, want := folderFiles(t, c.StagedDir), folderFiles(t, theirs)
	if _, err := app.MakeRepairFiles(c.ID, noProg); err == nil || !strings.Contains(err.Error(), "work folder") {
		t.Errorf("got %v", err)
	}
	if !reflect.DeepEqual(folderFiles(t, mustRead(t, seen)), want) || !reflect.DeepEqual(folderFiles(t, c.StagedDir), staged) {
		t.Error("something was moved")
	}
	if len(repairRecord(app.Store.Chunk(c.ID).Sidecars)) != 0 {
		t.Error("repair files were recorded")
	}
}
