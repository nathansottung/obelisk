//go:build !guionly

package main

// durable_publish_test.go — a publish is durable before the catalog records the copy.
//
// The publish rename gives the staged file its final name. Until the folder that
// holds the name is on the medium (Unix: an fsync of the folder; Windows: a flush
// of the renamed file and of its folder), a power cut can lose the name even
// though the catalog has already committed the copy. These tests make that
// durability step fail through the flushPublishedName and flushNameIn seams and
// require that no copy is recorded. They set package-level seams, so they do not
// run in parallel.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var errPublishFlushFault = errors.New("injected publish flush failure")

// under reports whether p is root or inside it.
func under(p, root string) bool {
	p, root = filepath.Clean(p), filepath.Clean(root)
	return strings.EqualFold(p, root) || strings.HasPrefix(strings.ToLower(p), strings.ToLower(root)+string(filepath.Separator))
}

// failPublishFlushUnder makes every publish durability step (a publish, and a
// file credited in place) fail under root while *on is true, and restores the
// real steps when the test ends. It returns the number of failures injected.
func failPublishFlushUnder(t *testing.T, root string, on *bool) *int {
	t.Helper()
	calls := 0
	origPub, origName := flushPublishedName, flushNameIn
	flushPublishedName = func(s *destStage, parent *os.File, final string) error {
		if *on && under(parent.Name(), root) {
			calls++
			return errPublishFlushFault
		}
		return origPub(s, parent, final)
	}
	flushNameIn = func(r *os.Root, rel string) error {
		if *on && under(r.Name(), root) {
			calls++
			return errPublishFlushFault
		}
		return origName(r, rel)
	}
	t.Cleanup(func() { flushPublishedName, flushNameIn = origPub, origName })
	return &calls
}

// mirroredRel reports whether a mirror record on vol credits rel.
func mirroredRel(t *testing.T, app *App, collID, volID int, rel string) bool {
	t.Helper()
	for _, c := range mirrorChunksFor(app, collID, volID) {
		refs, err := app.Store.ChunkFiles(c.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range refs {
			if r.RelPath == rel {
				return true
			}
		}
	}
	return false
}

// A mirror whose publish could not be made durable records no copy of that file,
// counts it as failed, and leaves the file it published in place (a publish is
// never undone by deleting the destination). A second run finds the same bytes
// there and still credits nothing until their name can be flushed.
func TestDurablePublish_MirrorFlushFailureRecordsNoCopy(t *testing.T) {
	app, collID, src, vol := mirrorSetup(t, "Durable", map[string]string{"keep.txt": "durable bytes\n"})
	dest := t.TempDir()
	on := true
	calls := failPublishFlushUnder(t, dest, &on)

	res, err := app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
	if err != nil {
		t.Fatalf("the job itself should complete and report the per-file failure: %v", err)
	}
	if *calls == 0 {
		t.Fatal("the publish durability step was never reached")
	}
	if res.Mirrored != 0 || res.Failed != 1 {
		t.Errorf("mirrored=%d failed=%d skipped=%d, want 0/1/0: a publish that is not durable is not a copy", res.Mirrored, res.Failed, res.Skipped)
	}
	if mirroredRel(t, app, collID, vol.ID, "keep.txt") {
		t.Error("a copy of keep.txt was recorded although its publish was not made durable")
	}
	if b, err := os.ReadFile(filepath.Join(dest, "keep.txt")); err != nil || string(b) != "durable bytes\n" {
		t.Errorf("the published file must be left in place, not deleted: %q %v", b, err)
	}
	assertNoStaging(t, dest)
	if got := treeOf(t, src); len(got) != 1 || got[0] != "keep.txt" {
		t.Errorf("source must be untouched, got %v", got)
	}

	// Retry while the flush still fails: the bytes are already there, but their
	// name was never flushed, so they are not credited.
	*calls = 0
	res, err = app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if *calls == 0 || res.Mirrored != 0 || res.Failed != 1 {
		t.Errorf("retry with the flush failing: calls=%d mirrored=%d failed=%d, want >0/0/1", *calls, res.Mirrored, res.Failed)
	}
	if mirroredRel(t, app, collID, vol.ID, "keep.txt") {
		t.Error("a file already in place was credited although its name could not be flushed")
	}

	// Once the flush works the same file is credited.
	on = false
	res, err = app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
	if err != nil || res.Mirrored != 1 || res.Failed != 0 {
		t.Fatalf("retry with a working flush: mirrored=%d failed=%d err=%v, want 1/0", res.Mirrored, res.Failed, err)
	}
	if !mirroredRel(t, app, collID, vol.ID, "keep.txt") {
		t.Error("the copy was not credited once its name was flushed")
	}
}

// When a newer version is published over a kept earlier one and the flush fails,
// the earlier version is still recorded as kept: it is now only under its kept
// name, and the user must be able to find it.
func TestDurablePublish_KeptVersionRecordedWhenFlushFails(t *testing.T) {
	app, collID, vol, _, dest := keptScenario(t)
	// Only the publish of the new a.txt fails its flush; the run's own files
	// (RUN.json, the kept copy) are flushed as usual.
	calls := new(int)
	orig := flushPublishedName
	flushPublishedName = func(s *destStage, parent *os.File, final string) error {
		if final == "a.txt" && under(parent.Name(), dest) {
			*calls++
			return errPublishFlushFault
		}
		return orig(s, parent, final)
	}
	t.Cleanup(func() { flushPublishedName = orig })

	res, err := app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
	if err != nil {
		t.Fatalf("the job itself should complete and report the per-file failure: %v", err)
	}
	if *calls == 0 || res.Failed != 1 || res.Mirrored != 1 {
		t.Fatalf("calls=%d mirrored=%d failed=%d, want >0/1/1 (a.txt fails, sub/b.txt is credited)", *calls, res.Mirrored, res.Failed)
	}
	if got := mustRead(t, filepath.Join(dest, "a.txt")); got != "alpha v2, changed\n" {
		t.Errorf("the published file must be left in place: %q", got)
	}
	run := keptRunDir(t, dest)
	if got := mustRead(t, filepath.Join(run, "a.txt")); got != "alpha v1\n" {
		t.Errorf("the earlier version is not under its kept name: %q", got)
	}
	var found bool
	for _, s := range app.Store.KeptVersionRuns(collID) {
		for _, k := range s.KeptVersions {
			found = found || k.RelPath == "a.txt"
		}
	}
	if !found {
		t.Error("the earlier version of a.txt is not recorded as kept, so the user is never told where it went")
	}
	if len(res.KeptOwn)+len(res.KeptOther) == 0 || res.KeptRun == "" {
		t.Errorf("the report does not say an earlier version was kept or where: %+v", res.KeptSummary)
	}
}

// writeChunkFlushFails builds a package and writes it to a medium whose publish
// durability step fails, then retries into the same folder. Shared by the guarded and unguarded (macOS, BSD) write paths.
func writeChunkFlushFails(t *testing.T) {
	tools := nativeTools(t)
	app, _ := newTestApp(t, tools)
	src, refs := makeSource(t)

	c := app.Store.AddChunk(Chunk{
		Name: "DURABLE-PKG", Status: "PLANNED", MediaKind: "CUSTOM",
		TargetBytes: 1 << 30, DataBytes: 4096, FileCount: len(refs),
		SrcRoot: src, HashAlg: "SHA256", Par2: 5, Encrypted: false,
		Files: append([]ChunkFileRef{}, refs...),
	})
	if err := app.BuildChunk(c.ID, noProg); err != nil {
		t.Fatalf("BuildChunk: %v", err)
	}
	vol := app.Store.AddVolume(Volume{Label: "DURABLE-01", Kind: "HDD", Location: "office"})
	medium := t.TempDir()
	on := true
	calls := failPublishFlushUnder(t, medium, &on)

	res, err := app.WriteChunk(c.ID, medium, 0, 0, 0, vol.ID, noProg)
	if *calls == 0 {
		t.Fatalf("the publish durability step was never reached (err=%v)", err)
	}
	if err == nil {
		t.Fatal("WriteChunk must fail when a publish could not be made durable")
	}
	if !errors.Is(err, errPublishFlushFault) {
		t.Errorf("error = %v, want it to wrap the publish flush failure", err)
	}
	if res != nil {
		t.Errorf("no result map may be returned on a failed write, got %+v", res)
	}
	c = app.Store.Chunk(c.ID)
	if len(c.Copies) != 0 {
		t.Errorf("a copy was recorded for a publish that was not made durable: %+v", c.Copies)
	}
	if c.WrittenAt != nil {
		t.Errorf("package marked written at %v despite the failed publish flush", c.WrittenAt)
	}
	if c.Status != "STAGED" {
		t.Errorf("status = %s, want STAGED", c.Status)
	}

	// A retry into the same folder, flush working, finds the file the failed
	// attempt published and refuses before writing: still no copy recorded.
	on = false
	if _, err := app.WriteChunk(c.ID, medium, 0, 0, 0, vol.ID, noProg); err == nil {
		t.Error("a retry into a folder holding the failed attempt's file was not refused")
	}
	if c = app.Store.Chunk(c.ID); len(c.Copies) != 0 {
		t.Errorf("the refused retry recorded a copy: %+v", c.Copies)
	}
}

// A package write whose publish could not be made durable records no copy and
// leaves the package STAGED, the same as a failed final flush of its bytes.
func TestDurablePublish_WriteChunkFlushFailureRecordsNoCopy(t *testing.T) {
	writeChunkFlushFails(t)
}

// The same without the destination guard, the path macOS and the BSDs take.
func TestDurablePublish_WriteChunkWithoutGuardFlushFailureRecordsNoCopy(t *testing.T) {
	orig := destGuardAvailable
	destGuardAvailable = false
	t.Cleanup(func() { destGuardAvailable = orig })
	writeChunkFlushFails(t)
}
