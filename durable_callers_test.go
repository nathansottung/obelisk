//go:build !guionly

package main

// durable_callers_test.go — what each writer does when a publish got its final name
// but the drive did not confirm it: nothing is credited, a copy it replaced loses
// its credit, the message says what happened, and a retry is not blocked or
// misdescribed. They use the flushPublishedName and flushNameIn seams, so they do
// not run in parallel.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// failPublishOf makes the publish durability step fail for final names match
// accepts, while *on is true, and counts the failures.
func failPublishOf(t *testing.T, on *bool, match func(final string) bool) *int {
	t.Helper()
	n, orig := 0, flushPublishedName
	flushPublishedName = func(s *destStage, parent *os.File, final string) error {
		if *on && match(final) {
			n++
			return errPublishFlushFault
		}
		return orig(s, parent, final)
	}
	t.Cleanup(func() { flushPublishedName = orig })
	return &n
}

// A write over an earlier build's copy whose new payload was not confirmed: the old
// payload is gone from that folder, so its copy earns nothing any more.
func TestDurableWrite_ReplacedOldBuildLosesCredit(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _, _ := copiedPackage(t, app, "DUR-OLD-BUILD")
	vol := c.Copies[0].VolumeID
	c = rebuildPackage(t, app, c)
	if c.VerifiedCopyCount() != 1 {
		t.Fatalf("setup: want the earlier build's copy credited, got %+v", c.Copies)
	}
	on := true
	n := failPublishOf(t, &on, func(f string) bool { return f == payloadName(c) })
	_, err := app.RewriteCopy(c.ID, vol, 0, 0, 0, noProg)
	if *n == 0 || !errors.Is(err, errPublishFlushFault) {
		t.Fatalf("the payload's flush did not fail: calls %d, %v", *n, err)
	}
	c = app.Store.Chunk(c.ID)
	if c.VerifiedCopyCount() != 0 || c.Status == "VERIFIED" {
		t.Errorf("the replaced copy is still credited (status %s): %+v", c.Status, c.Copies)
	}
	if !strings.Contains(err.Error(), "No copy was recorded") || !strings.Contains(err.Error(), "Overwrite") {
		t.Errorf("the error does not say what was recorded and what to do: %v", err)
	}
}

// The same for a copy of these very bytes whose file had gone bad: the credit was
// for a file that has been replaced.
func TestDurableWrite_ReplacedSameBuildLosesCredit(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, medium, _ := copiedPackage(t, app, "DUR-SAME-BUILD")
	vol := c.Copies[0].VolumeID
	flipByte(t, filepath.Join(medium, c.Name, payloadName(c)))
	on := true
	n := failPublishOf(t, &on, func(f string) bool { return f == payloadName(c) })
	if _, err := app.RewriteCopy(c.ID, vol, 0, 0, 0, noProg); *n == 0 || !errors.Is(err, errPublishFlushFault) {
		t.Fatalf("the payload's flush did not fail: calls %d, %v", *n, err)
	}
	if c = app.Store.Chunk(c.ID); c.VerifiedCopyCount() != 0 {
		t.Errorf("the replaced copy is still credited: %+v", c.Copies)
	}
	on = false
	if _, err := app.RewriteCopy(c.ID, vol, 0, 0, 0, noProg); err != nil {
		t.Fatalf("the retry: %v", err)
	}
	if c = app.Store.Chunk(c.ID); c.VerifiedCopyCount() != 1 {
		t.Errorf("the retry did not record the copy: %+v", c.Copies)
	}
}

// A retry says what is there: this build's own payload from the attempt that
// failed, not another build or other files, and how to go on.
func TestDurableWrite_RetrySaysWhatIsThere(t *testing.T) {
	for _, tc := range []struct{ name, state, want string }{
		{"payload", "partial", "partial write of this build"},
		{"copy ID", "intact", "no copy of it is recorded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c := builtTestChunk(t, app, "DUR-RETRY")
			medium := t.TempDir()
			on := true
			n := failPublishOf(t, &on, func(f string) bool {
				return tc.name == "payload" && f == payloadName(c) || tc.name == "copy ID" && f == copyIDFile
			})
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); *n == 0 || !errors.Is(err, errPublishFlushFault) {
				t.Fatalf("the flush did not fail: calls %d, %v", *n, err)
			}
			on = false
			var wo *WriteOverError
			if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); !errors.As(err, &wo) {
				t.Fatalf("the retry did not say what is there: %v", err)
			}
			if wo.State != tc.state || !strings.Contains(wo.Message, tc.want) || !strings.Contains(wo.Message, "Overwrite") || strings.Contains(wo.Message, "Verify it instead") {
				t.Errorf("the retry says %q: %s", wo.State, wo.Message)
			}
			if c = app.Store.Chunk(c.ID); len(c.Copies) != 0 {
				t.Fatalf("a copy was recorded: %+v", c.Copies)
			}
			if _, err := app.WriteChunkOver(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
				t.Fatalf("Overwrite, as the message says: %v", err)
			}
			if c = app.Store.Chunk(c.ID); c.VerifiedCopyCount() != 1 {
				t.Errorf("Overwrite did not record the copy: %+v", c.Copies)
			}
		})
	}
}

// A span segment that was not confirmed is not written, says so on a retry, and an
// earlier set it replaced on that tape is no longer credited.
func TestDurableSpan_UnconfirmedSegment(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "DUR-SPAN", true)
	tapes := writeSpanSet(t, app, c.ID, t.TempDir(), "tape", 0)
	c = rebuildPackage(t, app, app.Store.Chunk(c.ID))
	if c.VerifiedCopyCount() != 1 {
		t.Fatalf("setup: want the earlier set credited, got %+v", c.Copies)
	}
	on := true
	n := failPublishOf(t, &on, func(f string) bool { return strings.Contains(f, ".seg") })
	if _, err := spanWriteOver(t, app, c.ID, tapes[0], 0); *n == 0 || !errors.Is(err, errPublishFlushFault) {
		t.Fatalf("the segment's flush did not fail: calls %d, %v", *n, err)
	}
	c = app.Store.Chunk(c.ID)
	if c.Segments[0].Status == "VERIFIED" || c.Segments[0].Status == "WRITTEN" {
		t.Errorf("the unconfirmed segment is %s", c.Segments[0].Status)
	}
	if c.VerifiedCopyCount() != 0 {
		t.Errorf("the set whose segment was replaced is still credited: %+v", c.Copies)
	}

	// The same on an empty tape: the retry names the unfinished write.
	empty := t.TempDir()
	if _, err := app.SpanWriteNext(c.ID, empty, 0, 0, 0, 0, noProg); !errors.Is(err, errPublishFlushFault) {
		t.Fatalf("the segment's flush did not fail: %v", err)
	}
	on = false
	var wo *WriteOverError
	if _, err := app.SpanWriteNext(c.ID, empty, 0, 0, 0, 0, noProg); !errors.As(err, &wo) || !strings.Contains(wo.Message, "did not finish") {
		t.Errorf("the retry does not say an unfinished write may be there: %v", err)
	}
	if _, err := spanWriteOver(t, app, c.ID, empty, 0); err != nil {
		t.Errorf("Overwrite, as the message says: %v", err)
	}
}

// A mirror that replaces a file that was missing or bad, and gets no confirmation,
// takes back the credit the earlier copy had there, also when it is the only file.
func TestDurableMirror_LostFileLosesCredit(t *testing.T) {
	for _, mode := range []string{"mirror", "back up changes"} {
		t.Run(mode, func(t *testing.T) {
			app, collID, src, vol := mirrorSetup(t, "DurLost", map[string]string{"only.txt": "first\n"})
			dest := t.TempDir()
			if _, err := app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
				t.Fatal(err)
			}
			if mode == "mirror" { // the drive lost it
				if err := os.Remove(filepath.Join(dest, "only.txt")); err != nil {
					t.Fatal(err)
				}
			} else { // the source changed
				writeTree(t, src, map[string]string{"only.txt": "second, changed\n"})
				if _, _, err := app.ScanFolder(collID, src, noProgMirror); err != nil {
					t.Fatal(err)
				}
			}
			on := true
			n := failPublishOf(t, &on, func(f string) bool { return f == "only.txt" })
			run := func() (failed int) {
				t.Helper()
				if mode == "mirror" {
					res, err := app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
					if err != nil {
						t.Fatal(err)
					}
					return res.Failed
				}
				res, err := app.BackupChanges(collID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
				if err != nil {
					t.Fatal(err)
				}
				if len(res.Collisions) != 0 {
					t.Errorf("Obelisk's own file is reported as a collision: %v", res.Collisions)
				}
				return res.Failed
			}
			if failed := run(); *n == 0 || failed != 1 {
				t.Fatalf("calls %d, failed %d, want the file to fail its flush", *n, failed)
			}
			if mirroredRel(t, app, collID, vol.ID, "only.txt") {
				t.Error("the file is still credited")
			}
			var catalog bytes.Buffer // the log is in it
			if err := app.Store.writePortableCatalog(&catalog); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(catalog.String(), "only.txt: not credited") {
				t.Error("the log does not say that the file was not credited, and why")
			}
			on = false
			if failed := run(); failed != 0 || !mirroredRel(t, app, collID, vol.ID, "only.txt") {
				t.Errorf("the retry: failed %d, credited %v", failed, mirroredRel(t, app, collID, vol.ID, "only.txt"))
			}
		})
	}
}

// "Back up changes" of a new file that was published and not confirmed: the retry
// credits it, rather than calling it someone else's file for good.
func TestDurableBackupChanges_RetryCreditsItsOwnFile(t *testing.T) {
	app, collID, _, vol := mirrorSetup(t, "DurInc", map[string]string{"sub/new.txt": "new bytes\n"})
	dest := t.TempDir()
	on := true
	calls := failPublishFlushUnder(t, dest, &on)
	run := func() *BackupChangesResult {
		t.Helper()
		res, err := app.BackupChanges(collID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for _, what := range []string{"the first run", "a retry while the flush still fails"} {
		*calls = 0
		if res := run(); *calls == 0 || res.Failed != 1 || res.Files != 0 || len(res.Collisions) != 0 {
			t.Errorf("%s: calls %d, %+v; want one failed file and no collision", what, *calls, res)
		}
		if mirroredRel(t, app, collID, vol.ID, "sub/new.txt") {
			t.Errorf("%s credited the file", what)
		}
	}
	on = false
	if res := run(); res.Files != 1 || res.Failed != 0 || len(res.Collisions) != 0 {
		t.Errorf("the retry with a working flush: %+v", res)
	}
	if !mirroredRel(t, app, collID, vol.ID, "sub/new.txt") {
		t.Error("the retry did not credit the file")
	}
}

// A plan's copy that was not confirmed is a failed copy, not an unreadable source,
// and the file it left is credited only once its name is flushed.
func TestDurablePlan_UnconfirmedCopyIsNotCredited(t *testing.T) {
	app := dockApp(t)
	destRoot := createdForTest(t, app, filepath.Join(t.TempDir(), "dest"))
	mount := t.TempDir()
	plan := compiledPlanForTest(t, app, mount, "DURPLAN",
		map[string]string{"a.jpg": "AAA"}, map[string]string{"a.jpg": "photos/a.jpg"}, destRoot)
	ha, _ := hashFileHex(filepath.Join(mount, "a.jpg"))
	on := true
	calls := failPublishFlushUnder(t, destRoot, &on)
	for _, what := range []string{"the first run", "a retry while the flush still fails"} {
		*calls = 0
		r, err := app.ExecutePlanFromDrive(plan.ID, mount, "DURPLAN", func(float64, string) {})
		if err != nil {
			t.Fatal(err)
		}
		if *calls == 0 || r.Copied != 0 || r.Adopted != 0 || r.Unreadable != 0 || testPlanMaps(t, app.Store, plan.ID).Satisfied[ha] {
			t.Errorf("%s: calls %d, %+v, satisfied %v", what, *calls, r, testPlanMaps(t, app.Store, plan.ID).Satisfied[ha])
		}
		if !strings.Contains(r.Message, "1 file(s) were not credited") {
			t.Errorf("%s: the message does not say a file failed: %s", what, r.Message)
		}
	}
	on = false
	r, err := app.ExecutePlanFromDrive(plan.ID, mount, "DURPLAN", func(float64, string) {})
	if err != nil || r.Adopted != 1 || r.Coverage.Pct != 100 {
		t.Errorf("the retry with a working flush: %+v, %v", r, err)
	}
}

// An automatic app backup that was not confirmed is looked at again at the next run,
// and finished: it is not taken as done because its name is there.
func TestDurableAutoExport_UnconfirmedIsFinishedNextTime(t *testing.T) {
	for _, part := range []string{".tar", ".sha256"} {
		t.Run(part, func(t *testing.T) {
			app, _ := compatApp(t)
			dir := t.TempDir()
			cfg := mustConfig(t, app)
			cfg.AutoExportDir, cfg.AutoExportCadence = dir, "daily"
			if err := writeConfigForTest(app, cfg); err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			name, _ := autoExportPeriodName("daily", now)
			on := true
			origPub, origName, calls := flushPublishedName, flushNameIn, 0
			flushPublishedName = func(s *destStage, parent *os.File, final string) error {
				if on && strings.HasSuffix(final, part) {
					calls++
					return errPublishFlushFault
				}
				return origPub(s, parent, final)
			}
			flushNameIn = func(r *os.Root, rel string) error {
				if on && strings.HasSuffix(rel, part) {
					calls++
					return errPublishFlushFault
				}
				return origName(r, rel)
			}
			t.Cleanup(func() { flushPublishedName, flushNameIn = origPub, origName })
			for i := 0; i < 2; i++ {
				calls = 0
				if err := app.maybeAutoExport(now); calls == 0 || !errors.Is(err, errPublishFlushFault) {
					t.Fatalf("run %d with the flush failing: calls %d, %v; want it reported", i+1, calls, err)
				}
			}
			on = false
			if err := app.maybeAutoExport(now); err != nil {
				t.Fatalf("the next run: %v", err)
			}
			sum := mustRead(t, filepath.Join(dir, name+".sha256"))
			if h, _ := hashFileHex(filepath.Join(dir, name)); !strings.HasPrefix(sum, h+"  ") {
				t.Errorf("the checksum file does not match the backup: %q, %s", sum, h)
			}
		})
	}
}

// The earlier version's kept name is on the drive before the new copy takes its
// place; when that cannot be confirmed, nothing is replaced.
func TestDurableMirror_KeptNameIsFlushedBeforeTheReplace(t *testing.T) {
	app, collID, vol, _, dest := keptScenario(t)
	orig, calls := flushNameIn, 0
	flushNameIn = func(r *os.Root, rel string) error {
		if strings.HasPrefix(rel, mirrorPreviousDir+"/") && strings.HasSuffix(rel, "/a.txt") {
			calls++
			return errPublishFlushFault
		}
		return orig(r, rel)
	}
	t.Cleanup(func() { flushNameIn = orig })
	res, err := app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
	if err != nil {
		t.Fatal(err)
	}
	if calls == 0 || res.Failed != 1 {
		t.Errorf("calls %d, failed %d, want the keep to fail its flush", calls, res.Failed)
	}
	if got := mustRead(t, filepath.Join(dest, "a.txt")); got != "alpha v1\n" {
		t.Errorf("the file was replaced although its kept name was not confirmed: %q", got)
	}
}

// A write over a copy that fails before anything there is replaced leaves the copy
// its credit, in the catalog on disk too.
func TestDurableWrite_FailureBeforeTheReplaceKeepsCredit(t *testing.T) {
	for _, spanned := range []bool{false, true} {
		app, _ := newTestApp(t, nativeTools(t))
		c, _ := privateChunk(t, app, "DUR-KEEPS", spanned)
		medium := t.TempDir()
		if spanned {
			medium = writeSpanSet(t, app, c.ID, t.TempDir(), "tape", 0)[0]
		} else if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
			t.Fatal(err)
		}
		c = rebuildPackage(t, app, app.Store.Chunk(c.ID))
		orig := beforeDestPublish
		beforeDestPublish = func(*os.Root, string, string) error { return errPublishFlushFault }
		t.Cleanup(func() { beforeDestPublish = orig })
		var err error
		if spanned {
			_, err = app.SpanWriteNextOver(c.ID, medium, 0, 0, 0, 0, noProg)
		} else {
			_, err = app.WriteChunkOver(c.ID, medium, 0, 0, 0, 0, noProg)
		}
		beforeDestPublish = orig
		if !errors.Is(err, errPublishFlushFault) {
			t.Fatalf("spanned %v: the publish was not stopped: %v", spanned, err)
		}
		app = reopened(t, app, func() {})
		if c = app.Store.Chunk(c.ID); c.VerifiedCopyCount() != 1 || c.Status != "VERIFIED" {
			t.Errorf("spanned %v: the untouched copy lost its credit (status %s): %+v", spanned, c.Status, c.Copies)
		}
	}
}
