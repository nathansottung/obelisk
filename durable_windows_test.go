//go:build windows && !guionly

package main

// durable_windows_test.go — which answers to a folder flush mean "not offered here",
// what is then recorded, and the file systems where the file's own flush is what
// stores its name.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// answerFolderFlush makes every folder flush give err.
func answerFolderFlush(t *testing.T, err error) {
	t.Helper()
	orig := folderFlushCall
	folderFlushCall = func(windows.Handle) error { return err }
	t.Cleanup(func() { folderFlushCall = orig })
}

// Only an answer that says the operation is not offered lets a copy be credited, and
// then the result says the names are not confirmed. Any failure of the drive, the
// connection or the volume credits nothing.
func TestFolderFlush_WhichAnswersCount(t *testing.T) {
	for _, tc := range []struct {
		answer      error
		unsupported bool
	}{
		{windows.ERROR_INVALID_FUNCTION, true},
		{windows.ERROR_NOT_SUPPORTED, true},
		{windows.ERROR_INVALID_PARAMETER, true},
		{windows.ERROR_ACCESS_DENIED, true},
		{windows.ERROR_WRITE_PROTECT, false},
		{windows.ERROR_NOT_READY, false},
		{windows.ERROR_CRC, false},
		{windows.ERROR_SEEK, false},
		{windows.ERROR_WRITE_FAULT, false},
		{windows.ERROR_GEN_FAILURE, false},
		{windows.ERROR_IO_DEVICE, false},
		{windows.ERROR_DISK_FULL, false},
		{windows.ERROR_INVALID_HANDLE, false},
		{windows.ERROR_DEV_NOT_EXIST, false},
		{windows.ERROR_NETNAME_DELETED, false},
		{windows.ERROR_FILE_INVALID, false},
		{windows.ERROR_DEVICE_NOT_CONNECTED, false},
		{windows.ERROR_NO_SUCH_DEVICE, false},
	} {
		t.Run(fmt.Sprintf("%d", tc.answer), func(t *testing.T) {
			app, collID, _, vol := mirrorSetup(t, "Answers", map[string]string{"a.txt": "alpha\n"})
			dest := t.TempDir()
			answerFolderFlush(t, tc.answer)
			for i, what := range []string{"a new copy", "a file already there"} {
				res, err := app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
				if err != nil {
					t.Fatal(err)
				}
				noted := strings.Contains(strings.Join(res.DestinationNotes, "\n"), "not confirmed on this drive")
				if tc.unsupported && (res.Mirrored != 1 || res.Failed != 0 || !noted) {
					t.Errorf("%s, %v: mirrored %d, failed %d, noted %v; want it credited with a note", what, tc.answer, res.Mirrored, res.Failed, noted)
				}
				if !tc.unsupported && (res.Mirrored != 0 || res.Failed != 1 || noted) {
					t.Errorf("%s, %v: mirrored %d, failed %d, noted %v; want nothing credited and no note", what, tc.answer, res.Mirrored, res.Failed, noted)
				}
				if got := mirroredRel(t, app, collID, vol.ID, "a.txt"); got != tc.unsupported {
					t.Errorf("run %d, %v: credited %v", i+1, tc.answer, got)
				}
			}
		})
	}
}

// A package's record says only what is known: the flush that was not offered is in
// the copy's check note and in the job's result.
func TestFolderFlush_PackageRecordSaysNamesNotConfirmed(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "NOT-CONFIRMED")
	answerFolderFlush(t, windows.ERROR_INVALID_FUNCTION)
	res, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if notes, _ := res["destination_notes"].([]string); len(notes) != 1 || notes[0] != folderNamesNote {
		t.Errorf("the result's notes: %v", res["destination_notes"])
	}
	evs := app.Store.Chunk(c.ID).VerifyEvents
	if len(evs) == 0 || !strings.Contains(evs[len(evs)-1].Note, folderNamesNote) {
		t.Errorf("the copy's check note does not say it: %+v", evs)
	}
}

// The real answers on this PC's drive (NTFS): the flush works on a handle that may
// write, and is refused on one that may not. The refusal is why flushFolder opens the
// folder itself instead of taking "access denied" from the caller's read handle.
func TestFolderFlush_RealAnswers(t *testing.T) {
	dir := t.TempDir()
	d, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := flushFolder(d); err != nil {
		t.Errorf("flushing a folder on this drive: %v", err)
	}
	if err := windows.FlushFileBuffers(windows.Handle(d.Fd())); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Errorf("flushing through a read-only handle: %v, want access denied", err)
	}
}

// On exFAT and FAT a folder flush succeeds without writing the names in the folder,
// so a file credited in place, which an earlier run may have left unflushed, is
// flushed itself, unless the catalog already records it there.
func TestDurable_InPlaceCreditOnFATFlushesTheFile(t *testing.T) {
	app, collID, _, vol := mirrorSetup(t, "FatInPlace", map[string]string{"a.txt": "alpha\n", "b.txt": "bravo\n"})
	dest := t.TempDir()
	writeTree(t, dest, map[string]string{"a.txt": "alpha\n", "b.txt": "bravo\n"})
	withDestVolume(t, "exFAT", 0)
	chooseAnywayIfAsked(t, app, dest)
	flushed, fail, orig := []string{}, "b.txt", flushFileIn
	flushFileIn = func(r *os.Root, rel string) error {
		flushed = append(flushed, rel)
		if rel == fail {
			return errPublishFlushFault
		}
		return orig(r, rel)
	}
	t.Cleanup(func() { flushFileIn = orig })
	run := func() *MirrorResult {
		t.Helper()
		flushed = nil
		res, err := app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := run(); len(flushed) != 2 || res.Mirrored != 1 || res.Failed != 1 || mirroredRel(t, app, collID, vol.ID, "b.txt") {
		t.Errorf("flushed %v, mirrored %d, failed %d; want both flushed and only a.txt credited", flushed, res.Mirrored, res.Failed)
	}
	fail = ""
	if res := run(); len(flushed) != 1 || flushed[0] != "b.txt" || res.Mirrored != 2 || res.Failed != 0 {
		t.Errorf("flushed %v, mirrored %d, failed %d; want only b.txt, not recorded yet, flushed, and both credited", flushed, res.Mirrored, res.Failed)
	}
	if fi, err := os.Stat(filepath.Join(dest, "a.txt")); err != nil || fi.Size() != 6 {
		t.Errorf("a.txt after its flush: %v, %v", fi, err)
	}
}

// chooseAnywayIfAsked makes the user's "Use it anyway" choice for a drive that cannot
// record who may change files.
func chooseAnywayIfAsked(t *testing.T, app *App, dest string) {
	t.Helper()
	if c := app.Store.CheckDestination(dest); c != nil && c.Status == destStatusChoose {
		if _, err := app.Store.ChooseUseAnyway(dest, c.Fingerprint, destUseAnywayWord); err != nil {
			t.Fatalf("choosing %s: %v", dest, err)
		}
	}
}
