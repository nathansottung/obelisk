//go:build windows && !guionly

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// exFATTestFolder makes a folder for one test on a real exFAT volume. CI makes the
// volume (a small virtual disk) and sets OBELISK_EXFAT_TEST_DIR, and
// OBELISK_REQUIRE_EXFAT=1 makes a missing volume a failure, never a skip. elsewhere
// says what covers the test's subject where there is no such volume.
func exFATTestFolder(t *testing.T, elsewhere string) string {
	t.Helper()
	root := os.Getenv("OBELISK_EXFAT_TEST_DIR")
	if root == "" {
		if os.Getenv("OBELISK_REQUIRE_EXFAT") == "1" {
			t.Fatal("OBELISK_REQUIRE_EXFAT=1 but OBELISK_EXFAT_TEST_DIR is not set: the exFAT volume was not made")
		}
		t.Skip("SKIP (NOT TESTED): no exFAT volume here (set OBELISK_EXFAT_TEST_DIR); " + elsewhere)
	}
	f, err := os.Open(root)
	if err != nil {
		t.Fatalf("the exFAT test volume %s cannot be opened: %v", root, err)
	}
	fsName, _, err := destVolumeInformation(f)
	f.Close()
	if err != nil || !strings.EqualFold(fsName, "exFAT") {
		t.Fatalf("%s is %q (%v), not exFAT", root, fsName, err)
	}
	dest, err := os.MkdirTemp(root, "obelisk-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dest) }) // test cleanup of the test's own folder
	return dest
}

// On a real exFAT volume (no hard links), a mirror still keeps the older
// version: copied aside and checked before the new copy takes the name.
func TestMirrorKeep_OnExFAT(t *testing.T) {
	dest := exFATTestFolder(t, "the no-link path is tested on NTFS by TestMirrorKeep_KeepsTheOlderVersion")
	app, collID, vol, _, _ := keptScenarioAt(t, dest)
	res, err := app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dest, "a.txt")); got != "alpha v2, changed\n" {
		t.Errorf("the new copy is not in place: %q", got)
	}
	run := keptRunDir(t, dest)
	if got := mustRead(t, filepath.Join(run, "a.txt")); got != "alpha v1\n" {
		t.Errorf("the earlier version was not kept on exFAT: %q", got)
	}
	if len(res.KeptOwn) != 1 || runStatus(t, run) != "complete" {
		t.Errorf("kept report %+v, run %s", res.KeptSummary, runStatus(t, run))
	}
}

// On a real exFAT volume, an unencrypted package and a mirror go through the whole
// publish path, flushes included: both are recorded, both read back, and the package
// restores byte for byte. A file whose publish was not confirmed is credited in
// place by the next run.
func TestDurablePublish_OnExFAT(t *testing.T) {
	dest := exFATTestFolder(t, "the publish path is tested on NTFS by TestDurable*")
	if os.Getenv("OBELISK_REQUIRE_EXFAT") == "1" { // a missing tool may not turn into a skip
		for _, tool := range []string{"tar", "gpg", "par2"} {
			if _, err := exec.LookPath(tool); err != nil {
				t.Fatalf("OBELISK_REQUIRE_EXFAT=1 but %s is not on PATH, and building a package needs it: %v", tool, err)
			}
		}
	}
	logExFATFlushAnswers(t, dest)

	// The package.
	app, _ := newTestApp(t, nativeTools(t))
	chooseAnywayIfAsked(t, app, dest)
	c := builtTestChunk(t, app, "EXFAT-PKG")
	if c.Encrypted {
		t.Fatal("setup: the package should not be encrypted")
	}
	vol := app.Store.AddVolume(Volume{Label: "EXFAT-01", Kind: "HDD"})
	res, err := app.WriteChunk(c.ID, dest, 0, 0, 0, vol.ID, noProg)
	if err != nil {
		t.Fatalf("writing the package to exFAT: %v\n(a flush error here means exFAT gives an answer folderFlushUnsupported does not know, or the flush really failed; the answers are logged above)", err)
	}
	t.Logf("package result: verify_ok=%v, notes=%v", res["verify_ok"], res["destination_notes"])
	c = app.Store.Chunk(c.ID)
	if cp := copyOn(c, vol.ID); cp == nil || cp.VerifyOK == nil || !*cp.VerifyOK || c.Status != "VERIFIED" {
		t.Fatalf("the package's copy on exFAT is not recorded as verified: status %s, copies %+v", c.Status, c.Copies)
	}
	dir := filepath.Join(dest, c.Name)
	if h, err := hashFileHex(filepath.Join(dir, payloadName(c))); err != nil || h != c.EncHash {
		t.Errorf("the payload read back from exFAT hashes to %s (%v), the catalog has %s", h, err, c.EncHash)
	}
	for name, want := range c.Sidecars {
		if h, err := hashFileHex(filepath.Join(dir, name)); err != nil || h != want {
			t.Errorf("the sidecar %s read back from exFAT hashes to %s (%v), the catalog has %s", name, h, err, want)
		}
	}
	if v, err := app.VerifyChunk(c.ID, dest); err != nil || v["verify_ok"] != true {
		t.Errorf("Verify of the copy on exFAT: %v, %v", v, err)
	}
	back := t.TempDir()
	if _, err := app.RestoreChunk(c.ID, dir, back, nil, noProg); err != nil {
		t.Fatalf("restoring the package from exFAT: %v", err)
	}
	refs, err := app.Store.ChunkFiles(c.ID)
	if err != nil || len(refs) != 2 {
		t.Fatalf("setup: want the package's 2 files, got %v, %v", refs, err)
	}
	for _, r := range refs {
		a, aerr := os.ReadFile(filepath.Join(c.SrcRoot, filepath.FromSlash(r.RelPath)))
		b, berr := os.ReadFile(filepath.Join(back, filepath.FromSlash(r.RelPath)))
		if aerr != nil || berr != nil || string(a) != string(b) {
			t.Errorf("%s restored from exFAT is not the source byte for byte (%d and %d bytes; %v, %v)", r.RelPath, len(a), len(b), aerr, berr)
		}
	}
	// Those files, their folder, and the package's own list of hashes: nothing else.
	if got := strings.Join(treeOf(t, back), "|"); got != "hello.txt|manifest-sha256.txt|sub|sub/notes.txt" {
		t.Errorf("the restored tree is %s", got)
	}

	// The mirror, with folders to make, an empty file, and one file whose publish is
	// not confirmed the first time.
	files := map[string]string{"a.txt": "alpha\n", "sub/deep/b.txt": strings.Repeat("bravo\n", 50000), "sub/empty.txt": "", "c.txt": "charlie\n"}
	mapp, collID, _, mvol := mirrorSetup(t, "ExfatMirror", files)
	mdest := filepath.Join(dest, "mirror")
	if err := os.Mkdir(mdest, 0o755); err != nil {
		t.Fatal(err)
	}
	chooseAnywayIfAsked(t, mapp, mdest)
	on := true
	n := failPublishOf(t, &on, func(f string) bool { return f == "c.txt" })
	m, err := mapp.MirrorToVolume(collID, nil, mdest, mvol.ID, 0, "", noProgMirror)
	if err != nil {
		t.Fatalf("mirroring to exFAT: %v", err)
	}
	if *n != 1 || m.Mirrored != 3 || m.Failed != 1 || mirroredRel(t, mapp, collID, mvol.ID, "c.txt") {
		t.Errorf("mirror to exFAT: mirrored %d, failed %d, c.txt credited %v; want 3 credited and only c.txt, whose flush was made to fail, not", m.Mirrored, m.Failed, mirroredRel(t, mapp, collID, mvol.ID, "c.txt"))
	}
	on = false
	m, err = mapp.MirrorToVolume(collID, nil, mdest, mvol.ID, 0, "", noProgMirror)
	if err != nil || m.Mirrored != 4 || m.Failed != 0 || m.Identical != 4 {
		t.Errorf("the second mirror to exFAT should credit the 4 files in place: %+v, %v (a failure here is the flush of a file or folder already there)", m, err)
	}
	for rel, body := range files {
		if !mirroredRel(t, mapp, collID, mvol.ID, rel) {
			t.Errorf("%s on exFAT is not recorded", rel)
		}
		if b, err := os.ReadFile(filepath.Join(mdest, filepath.FromSlash(rel))); err != nil || string(b) != body {
			t.Errorf("%s read back from exFAT: %d bytes (%v), want the %d of the source", rel, len(b), err, len(body))
		}
	}
	assertNoStaging(t, mdest)
}

// logExFATFlushAnswers writes exFAT's own answers to the flushes Obelisk asks for
// into the test log: Microsoft documents none of them for a folder. A folder flush
// may work or be one known as not offered; a file's flush must work.
func logExFATFlushAnswers(t *testing.T, dest string) {
	t.Helper()
	root := filepath.VolumeName(dest) + `\`
	for _, dir := range []string{root, dest} {
		for _, access := range []uint32{windows.FILE_WRITE_DATA, windows.FILE_READ_ATTRIBUTES} {
			p, _ := windows.UTF16PtrFromString(dir)
			h, err := windows.CreateFile(p, access|windows.SYNCHRONIZE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
				windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
			if err != nil {
				t.Logf("exFAT: opening folder %s with access %#x: %v", dir, access, err)
				continue
			}
			err = windows.FlushFileBuffers(h)
			windows.CloseHandle(h)
			var no windows.Errno
			errors.As(err, &no)
			t.Logf("exFAT: FlushFileBuffers on folder %s opened with access %#x: error %d (%v)", dir, access, uint32(no), err)
			if access == windows.FILE_WRITE_DATA && err != nil && !folderFlushUnsupported(err) {
				t.Errorf("exFAT answers a folder flush on %s with error %d (%v), which Obelisk takes as a failed drive: every write to exFAT would fail", dir, uint32(no), err)
			}
		}
	}
	f, err := os.CreateTemp(dest, "flush-")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Sync(); err != nil {
		t.Errorf("exFAT: flushing a file: %v", err)
	}
}
