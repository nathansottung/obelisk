//go:build !guionly

package main

// durable_kill_test.go — a job killed in the middle leaves no false credit. A child
// process runs a real mirror or package write and stops at a chosen point; the test
// kills it there, reopens the catalog, and looks at what is credited. The points are
// between the rename and the flush, and between the flush and the catalog commit.

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestDurableKillHelperProcess is the child: it does nothing in a normal run.
func TestDurableKillHelperProcess(t *testing.T) {
	job := os.Getenv("OBELISK_KILL_JOB")
	if job == "" {
		return
	}
	point, dest, final := os.Getenv("OBELISK_KILL_POINT"), os.Getenv("OBELISK_KILL_DEST"), os.Getenv("OBELISK_KILL_FILE")
	id, _ := strconv.Atoi(os.Getenv("OBELISK_KILL_ID"))
	vol, _ := strconv.Atoi(os.Getenv("OBELISK_KILL_VOL"))
	if d := os.Getenv("OBELISK_KILL_DRIVE"); d != "" { // the parent's made-up drive
		stubOneDrive(t, d)
	}
	store, err := OpenStore(os.Getenv("OBELISK_KILL_DATA"))
	if err != nil {
		fmt.Println("ERR open:", err)
		return
	}
	app := &App{DataDir: os.Getenv("OBELISK_KILL_DATA"), Store: store}
	switch os.Getenv("OBELISK_KILL_STORE") {
	case "busy": // another job (a mirror, a scan) is running and has just saved
		store.BeginBatch()
		store.Log("mirror", "another job is running")
	case "full": // the disk the catalog is on is full
		store.failSave = func() error { return errors.New("disk full") }
	}
	stop := func() {
		fmt.Println("AT", point)
		time.Sleep(time.Hour) // until the parent kills this process
	}
	orig := flushPublishedName
	flushPublishedName = func(s *destStage, parent *os.File, name string) error {
		if name == final && point == "renamed" {
			stop()
		}
		err := orig(s, parent, name)
		if name == final && point == "flushed" && err == nil {
			stop()
		}
		return err
	}
	progress := func(_ float64, msg string) {
		if point == "streaming" && strings.HasPrefix(msg, "writing segment") {
			stop()
		}
	}
	switch job {
	case "mirror":
		var folders []int
		if f, _ := strconv.Atoi(os.Getenv("OBELISK_KILL_FOLDER")); f != 0 {
			folders = []int{f}
		}
		_, err = app.MirrorToVolume(id, folders, dest, vol, 0, "", noProgMirror)
	case "changes":
		_, err = app.BackupChanges(id, nil, vol, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
	case "package":
		_, err = app.WriteChunk(id, dest, 0, 0, 0, vol, noProg)
	case "package over":
		_, err = app.WriteChunkOver(id, dest, 0, 0, 0, vol, noProg)
	case "span over":
		_, err = app.SpanWriteNextOver(id, dest, 0, 0, 0, vol, progress)
	}
	if err != nil && point == "refused" {
		fmt.Println("AS", err)
		stop()
	}
	fmt.Println("ERR the job was not stopped:", err)
}

// killJobAt runs job in a child process on the catalog in dataDir, which must be
// closed, and kills it once it has reached point for the file named final.
func killJobAt(t *testing.T, job, point, dataDir, dest, final string, id, vol int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestDurableKillHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), "OBELISK_KILL_JOB="+job, "OBELISK_KILL_POINT="+point, "OBELISK_KILL_DATA="+dataDir,
		"OBELISK_KILL_DEST="+dest, "OBELISK_KILL_FILE="+final, "OBELISK_KILL_ID="+strconv.Itoa(id), "OBELISK_KILL_VOL="+strconv.Itoa(vol))
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stuck := time.AfterFunc(2*time.Minute, func() { _ = cmd.Process.Kill() })
	defer stuck.Stop()
	reached, seen := false, []string{}
	for out := bufio.NewScanner(stdout); !reached && out.Scan(); {
		seen = append(seen, out.Text())
		reached = out.Text() == "AT "+point
	}
	_ = cmd.Process.Kill() // ends it with no cleanup and no save
	_ = cmd.Wait()
	if !reached {
		t.Fatalf("the child never reached %q for %s; it said %q", point, final, seen)
	}
}

// onEachEngine runs f with the catalog database and with catalog.json.
func onEachEngine(t *testing.T, f func(t *testing.T)) {
	for _, engine := range []string{"sqlite", "json"} {
		t.Run(engine, func(t *testing.T) {
			t.Setenv("OBELISK_CATALOG_ENGINE", engine)
			f(t)
		})
	}
}

// reopened closes app's catalog, runs during, and opens the catalog again.
func reopened(t *testing.T, app *App, during func()) *App {
	t.Helper()
	if err := app.Store.Close(); err != nil {
		t.Fatal(err)
	}
	during()
	store, err := openTestStore(t, app.DataDir)
	if err != nil {
		t.Fatalf("the catalog did not open after the kill: %v", err)
	}
	return &App{DataDir: app.DataDir, Store: store}
}

func TestDurableKill_MirrorLeavesNoFalseCredit(t *testing.T) {
	for _, job := range []string{"mirror", "changes"} {
		for _, point := range []string{"renamed", "flushed"} {
			t.Run(job+" "+point, func(t *testing.T) {
				onEachEngine(t, func(t *testing.T) {
					app, collID, _, vol := mirrorSetup(t, "DurKill", map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
					dest := t.TempDir()
					// Killed at the second file, so one was finished and not recorded too.
					app = reopened(t, app, func() { killJobAt(t, job, point, app.DataDir, dest, "b.txt", collID, vol.ID) })
					for _, rel := range []string{"a.txt", "sub/b.txt"} {
						if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(rel))); err != nil {
							t.Errorf("setup: %s should have its final name: %v", rel, err)
						}
						if mirroredRel(t, app, collID, vol.ID, rel) {
							t.Errorf("%s is credited although the job never recorded it", rel)
						}
					}
					if cov := noErr[Coverage](t)(app.archiveCoverage([]int{collID})); cov.CoveredFiles != 0 {
						t.Errorf("coverage counts %d file(s), want 0", cov.CoveredFiles)
					}
					// Running the job again credits what is there, flushing each name first.
					flushed, orig := map[string]bool{}, flushNameIn
					flushNameIn = func(r *os.Root, rel string) error { flushed[rel] = true; return orig(r, rel) }
					t.Cleanup(func() { flushNameIn = orig })
					var err error
					if job == "mirror" {
						_, err = app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
					} else {
						_, err = app.BackupChanges(collID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
					}
					if err != nil {
						t.Fatalf("the job again: %v", err)
					}
					for _, rel := range []string{"a.txt", "sub/b.txt"} {
						if !mirroredRel(t, app, collID, vol.ID, rel) || !flushed[rel] {
							t.Errorf("%s after the second run: credited %v, name flushed first %v", rel, mirroredRel(t, app, collID, vol.ID, rel), flushed[rel])
						}
					}
				})
			})
		}
	}
}

func TestDurableKill_PackageLeavesNoFalseCredit(t *testing.T) {
	for _, tc := range []struct{ name, point, state string }{
		{"payload renamed", "renamed", "partial"},
		{"payload flushed", "flushed", "partial"},
		{"copy ID renamed", "renamed", "intact"},
		{"copy ID flushed", "flushed", "intact"}, // every file is there; only the catalog commit is missing
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := nativeTools(t)
			onEachEngine(t, func(t *testing.T) {
				app, _ := newTestApp(t, tools)
				c := builtTestChunk(t, app, "DUR-KILL")
				vol := app.Store.AddVolume(Volume{Label: "DUR-KILL-01", Kind: "HDD"})
				medium, final := t.TempDir(), copyIDFile
				if strings.HasPrefix(tc.name, "payload") {
					final = payloadName(c)
				}
				app = reopened(t, app, func() { killJobAt(t, "package", tc.point, app.DataDir, medium, final, c.ID, vol.ID) })
				if _, err := os.Stat(filepath.Join(medium, c.Name, final)); err != nil {
					t.Errorf("setup: %s should have its final name: %v", final, err)
				}
				c = app.Store.Chunk(c.ID)
				if len(c.Copies) != 0 || c.VerifiedCopyCount() != 0 || c.WrittenAt != nil || c.Status == "VERIFIED" || c.Status == "WRITTEN" {
					t.Errorf("the killed write left credit: status %s, written %v, copies %+v", c.Status, c.WrittenAt, c.Copies)
				}
				// The package is not stuck: a plain write says what is there.
				var wo *WriteOverError
				if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, vol.ID, noProg); !errors.As(err, &wo) || wo.State != tc.state {
					t.Errorf("a write after the kill: %v; want it to say the files there are %s", err, tc.state)
				}
				if _, err := app.WriteChunkOver(c.ID, medium, 0, 0, 0, vol.ID, noProg); err != nil {
					t.Fatalf("Overwrite after the kill: %v", err)
				}
				if c = app.Store.Chunk(c.ID); c.VerifiedCopyCount() != 1 {
					t.Errorf("Overwrite did not record the copy: %+v", c.Copies)
				}
			})
		})
	}
}

// overwriteSetup is a package with one credited copy on a medium and a newer build in
// staging, and the job that writes it over that copy.
func overwriteSetup(t *testing.T, tools map[string]string, spanned bool) (app *App, c *Chunk, vol *Volume, medium, job, final string) {
	t.Helper()
	app, _ = newTestApp(t, tools)
	c, _ = privateChunk(t, app, "DUR-KILL-OVER", spanned)
	vol = app.Store.AddVolume(Volume{Label: "DUR-KILL-02", Kind: "HDD"})
	medium, job = t.TempDir(), "package over"
	if spanned {
		// A spanned set is written only to a drive that can be checked.
		t.Setenv("OBELISK_KILL_DRIVE", "DUR-KILL")
		giveOneDrive(t, app.Store, vol.ID, "DUR-KILL")
		medium, job = writeSpanSet(t, app, c.ID, t.TempDir(), "tape", vol.ID)[0], "span over"
	} else if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, vol.ID, noProg); err != nil {
		t.Fatal(err)
	}
	c = rebuildPackage(t, app, app.Store.Chunk(c.ID))
	if c.VerifiedCopyCount() != 1 {
		t.Fatalf("setup: want the earlier copy credited: %+v", c.Copies)
	}
	if final = payloadName(c); spanned {
		final = fmt.Sprintf("%s.seg%03d", c.Name, c.Segments[0].Index)
	}
	return app, c, vol, medium, job, final
}

// When the catalog cannot be saved (its disk is full), an overwrite replaces nothing,
// and while a segment is still streaming nothing has been replaced either: the copy
// there is whole and keeps its credit.
func TestDurableKill_NothingReplacedKeepsCredit(t *testing.T) {
	for _, tc := range []struct {
		spanned bool
		point   string
	}{{false, "refused"}, {true, "refused"}, {true, "streaming"}} {
		t.Run(fmt.Sprintf("spanned %v %s", tc.spanned, tc.point), func(t *testing.T) {
			if tc.point == "refused" {
				t.Setenv("OBELISK_KILL_STORE", "full")
			}
			tools := nativeTools(t)
			onEachEngine(t, func(t *testing.T) {
				app, c, vol, medium, job, final := overwriteSetup(t, tools, tc.spanned)
				before, err := hashFileHex(filepath.Join(medium, c.Name, final))
				if err != nil {
					t.Fatal(err)
				}
				app = reopened(t, app, func() { killJobAt(t, job, tc.point, app.DataDir, medium, final, c.ID, vol.ID) })
				if after, err := hashFileHex(filepath.Join(medium, c.Name, final)); err != nil || after != before {
					t.Errorf("the file on the medium was replaced (%v)", err)
				}
				if c = app.Store.Chunk(c.ID); c.VerifiedCopyCount() != 1 {
					t.Errorf("the untouched copy lost its credit (status %s): %+v", c.Status, c.Copies)
				}
			})
		})
	}
}

// Killed while a mirror replaces older versions: none of the files it set out to
// replace is credited, a file it leaves alone still is, a check passes, and the next
// run credits all of them without calling any someone else's.
func TestDurableKill_MirrorReplacingOldVersions(t *testing.T) {
	for _, job := range []string{"mirror", "changes"} {
		for _, point := range []string{"renamed", "flushed"} {
			t.Run(job+" "+point, func(t *testing.T) {
				onEachEngine(t, func(t *testing.T) {
					app, collID, src, vol := mirrorSetup(t, "DurKillOld", map[string]string{"a.txt": "alpha\n", "b.txt": "bravo\n", "c.txt": "charlie\n", "lost.txt": "lost\n"})
					dest := t.TempDir()
					if _, err := app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
						t.Fatal(err)
					}
					writeTree(t, src, map[string]string{"a.txt": "alpha, changed\n", "c.txt": "charlie, changed\n"})
					if _, _, err := app.ScanFolder(collID, src, noProgMirror); err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(filepath.Join(dest, "lost.txt")); err != nil {
						t.Fatal(err)
					}
					app = reopened(t, app, func() { killJobAt(t, job, point, app.DataDir, dest, "a.txt", collID, vol.ID) })
					if got := mustRead(t, filepath.Join(dest, "a.txt")); got != "alpha, changed\n" {
						t.Fatalf("setup: a.txt was not replaced: %q", got)
					}
					for rel, want := range map[string]bool{"a.txt": false, "b.txt": true, "c.txt": false} {
						if got := mirroredRel(t, app, collID, vol.ID, rel); got != want {
							t.Errorf("after the kill, %s credited %v, want %v", rel, got, want)
						}
					}
					if job == "mirror" { // it gives lost.txt a new copy too
						if mirroredRel(t, app, collID, vol.ID, "lost.txt") {
							t.Error("after the kill, lost.txt, which is not on the drive, is credited")
						}
						if v, err := app.VerifyMirrorVolume(vol.ID, dest, "B", noProg); err != nil || v["all_ok"] != true {
							t.Errorf("a check straight after the kill: %v, %v", v, err)
						}
					}
					res, err := app.BackupChanges(collID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
					if err != nil || len(res.Collisions) != 0 || res.Failed != 0 {
						t.Fatalf("the next run: %+v, %v", res, err)
					}
					for _, rel := range []string{"a.txt", "b.txt", "c.txt"} {
						if !mirroredRel(t, app, collID, vol.ID, rel) {
							t.Errorf("%s is not credited after the next run", rel)
						}
					}
					c := app.mirrorChunkOn(collID, vol.ID)
					if u := noErr[[]ChunkFileRef](t)(app.Store.ChunkUnknownFiles(c.ID)); len(u) != 0 {
						t.Errorf("files left as unknown after the next run: %+v", u)
					}
				})
			})
		}
	}
}

// Killed while writing over an earlier build's copy: that payload is gone from the
// folder, so its copy does not go on being credited.
func TestDurableKill_ReplacedCopyIsNotCredited(t *testing.T) {
	for _, spanned := range []bool{false, true} {
		for _, at := range []string{"renamed", "flushed", "flushed, another job running"} {
			t.Run(fmt.Sprintf("spanned %v %s", spanned, at), func(t *testing.T) {
				point, busy, _ := strings.Cut(at, ", ")
				if busy != "" {
					t.Setenv("OBELISK_KILL_STORE", "busy")
				}
				tools := nativeTools(t)
				onEachEngine(t, func(t *testing.T) {
					app, c, vol, medium, job, final := overwriteSetup(t, tools, spanned)
					app = reopened(t, app, func() { killJobAt(t, job, point, app.DataDir, medium, final, c.ID, vol.ID) })
					if c = app.Store.Chunk(c.ID); c.VerifiedCopyCount() != 0 || c.Status == "VERIFIED" {
						t.Errorf("the copy whose payload was replaced is still credited (status %s): %+v", c.Status, c.Copies)
					}
					if len(c.Copies) != 1 || c.Copies[0].Superseded {
						t.Errorf("the earlier copy's record should stay, waiting for a check: %+v", c.Copies)
					}
				})
			})
		}
	}
}
