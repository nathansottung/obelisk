//go:build !guionly

package main

// rc1_b1_test.go: a copy must be credited only to the drive it is on.
//
// Every test whose name starts TestRC1_B1_ and does not end in _Control is expected
// to FAIL until the fix lands: today a write to a folder on another drive, or on the
// system disk, is recorded as a verified copy on the volume the person chose. The
// _Control tests pass today; they use the same fixture with the right drive, so a
// failure above cannot come from a broken fixture.
//
// No test probes a real disk: the drive behind a folder is whatever the test says it is.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rc1Identity makes the drive serial and partition behind a folder whatever of says.
func rc1Identity(t *testing.T, of func(path string) (serial, part string)) {
	t.Helper()
	ps, pp := driveSerialAt, partitionIDAt
	driveSerialAt = func(p string) string { s, _ := of(p); return s }
	partitionIDAt = func(p string) string { _, q := of(p); return q }
	t.Cleanup(func() { driveSerialAt, partitionIDAt = ps, pp })
}

// rc1Under reports whether path is root or inside it.
func rc1Under(path, root string) bool {
	p, r := normPath(path), normPath(root)
	if e, err := filepath.EvalSymlinks(root); err == nil && strings.HasPrefix(p, normPath(e)) {
		return true
	}
	return p == r || strings.HasPrefix(p, strings.TrimRight(r, "/")+"/")
}

// rc1Drive is one drive a test can put a folder on.
type rc1Drive struct{ serial, part string }

// rc1Folders makes each folder part of the drive given for it; any other path is the system disk.
func rc1Folders(t *testing.T, onto map[string]rc1Drive) {
	t.Helper()
	rc1Identity(t, func(p string) (string, string) {
		for root, d := range onto {
			if rc1Under(p, root) {
				return d.serial, d.part
			}
		}
		return "SER-SYSTEM", "PART-SYSTEM"
	})
}

func rc1CopiesOn(c *Chunk, vol int) (n int) {
	for _, cp := range c.Copies {
		if cp.VolumeID == vol && !cp.Superseded {
			n++
		}
	}
	return n
}

func rc1Files(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// B1 test 1: the folder is on drive B, the volume chosen is drive A. Both are known and
// different. The write is refused before any byte is written, the words name both
// drives, and no copy is recorded on A.
func TestRC1_B1_SwappedDriveIsRefusedAndNotCredited(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "SWAP-PKG", false)
	a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
	onB := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{onB: {"SER-B", "PART-B"}})

	_, err := app.WriteChunk(c.ID, onB, 0, 0, 0, a.ID, noProg)
	if err == nil {
		t.Fatalf("a write to drive B under volume A went through; copies: %+v", app.Store.Chunk(c.ID).Copies)
	}
	for _, want := range []string{"Elements A", "Passport B"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal must name both drives; missing %q in: %v", want, err)
		}
	}
	if files := rc1Files(t, onB); len(files) != 0 {
		t.Errorf("a refused write left files on the wrong drive: %v", files)
	}
	if n := rc1CopiesOn(app.Store.Chunk(c.ID), a.ID); n != 0 {
		t.Errorf("%d copy(ies) were recorded on Elements A, which holds none", n)
	}
}

// Control for test 1: the same write to a folder on drive A is credited to A.
func TestRC1_B1_SwappedDrive_Control(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "SWAP-PKG", false)
	a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
	onA := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{onA: {"SER-A", "PART-A"}})

	if _, err := app.WriteChunk(c.ID, onA, 0, 0, 0, a.ID, noProg); err != nil {
		t.Fatalf("the write to the right drive failed: %v", err)
	}
	got := app.Store.Chunk(c.ID)
	if n := rc1CopiesOn(got, a.ID); n != 1 || got.VerifiedCopyCount() != 1 {
		t.Errorf("a write to the right drive must count: %d on A, %d verified: %+v", n, got.VerifiedCopyCount(), got.Copies)
	}
	checkNoDriveMark(t, app.Store)
}

// B1 test 2: volume A is not plugged in, and its old path is now a plain folder on the
// system disk. The write is refused in words that say the drive is not plugged in, and
// no copy is recorded.
func TestRC1_B1_AbsentRemovableDriveIsRefused(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "ABSENT-PKG", false)
	a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	oldPath := t.TempDir() // where drive A used to be mounted; now the system disk
	rc1Folders(t, nil)     // everything resolves to the system disk; drive A is nowhere

	_, err := app.WriteChunk(c.ID, oldPath, 0, 0, 0, a.ID, noProg)
	if err == nil {
		t.Fatalf("a write to a folder on the system disk went through under volume Elements A; copies: %+v", app.Store.Chunk(c.ID).Copies)
	}
	msg := err.Error()
	if !strings.Contains(msg, "Elements A") || !strings.Contains(strings.ToLower(msg), "plugged in") {
		t.Errorf("the refusal must say Elements A is not plugged in; got: %v", err)
	}
	if files := rc1Files(t, oldPath); len(files) != 0 {
		t.Errorf("a refused write left files on the system disk: %v", files)
	}
	if n := rc1CopiesOn(app.Store.Chunk(c.ID), a.ID); n != 0 {
		t.Errorf("%d copy(ies) were recorded on Elements A while it was unplugged", n)
	}
}

// Control for test 2: with drive A plugged in at that path, the same write is credited.
func TestRC1_B1_AbsentRemovableDrive_Control(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "ABSENT-PKG", false)
	a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	path := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{path: {"SER-A", "PART-A"}})

	if _, err := app.WriteChunk(c.ID, path, 0, 0, 0, a.ID, noProg); err != nil {
		t.Fatalf("the write with the drive plugged in failed: %v", err)
	}
	if n := rc1CopiesOn(app.Store.Chunk(c.ID), a.ID); n != 1 {
		t.Errorf("a write to the plugged-in drive records %d copies on it, want 1", n)
	}
	checkNoDriveMark(t, app.Store)
}

// B1 test 3: a volume made from the Write window (an inline new_volume on
// POST /api/chunks/{id}/write) must be recorded with the serial and partition of the
// drive it was made for, as POST /api/volumes does when it is given a mount_path.
// Without them nothing can later tell that drive from another.
//
// The drive behind the folder is stubbed (see rc1Folders). A fix that reads the drive
// itself, through the real lookup, also passes: the test asks only that some identity
// was recorded.
func TestRC1_B1_VolumeMadeInWriteWindowGetsItsIdentity(t *testing.T) {
	oldFacts, oldVol := destFactsOf, volumeIdentityOf
	destFactsOf = func(string) destFacts { return destFacts{} }
	volumeIdentityOf = func(string, bool) (string, bool) { return "", false }
	t.Cleanup(func() { destFactsOf, volumeIdentityOf = oldFacts, oldVol })

	s := newIT(t)
	s.setConfig(nil)
	src := s.makeSource(map[string][]byte{"note.txt": []byte("a file to write\n")})
	pid := int(s.scanPlanBuild(src, 1, false, 10)["id"].(float64))
	dest := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{dest: {"SER-NEW", "PART-NEW"}})

	s.job(s.obj("POST", "/api/chunks/"+itoa(pid)+"/write", map[string]any{
		"dest_dir": dest, "new_volume": map[string]any{"label": "Made In Write", "kind": "HDD"},
	}))
	var made *Volume
	for _, v := range s.app.Store.Volumes() {
		if v.Label == "Made In Write" {
			made = v
		}
	}
	if made == nil {
		t.Fatal("the write did not make the volume it was asked to (broken fixture)")
	}
	if rc1CopiesOn(s.app.Store.Chunk(pid), made.ID) != 1 {
		t.Fatalf("the write is not recorded on the new volume (broken fixture): %+v", s.app.Store.Chunk(pid).Copies)
	}
	if made.Serial == "" && made.PartitionID == "" {
		t.Errorf("a volume made from the Write window has no serial and no partition: %+v", made)
	}
}

// B1 test 4: Mirror. A mirror to drive B under volume A is refused, writes nothing
// and records no copy on A.
func TestRC1_B1_MirrorToTheWrongDriveIsRefused(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	coll := app.Store.AddCollection("Photos")
	if n, _, err := app.ScanFolder(coll.ID, src, noProgMirror); err != nil || n != 2 {
		t.Fatalf("scan: n=%d err=%v", n, err)
	}
	a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
	onB := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{onB: {"SER-B", "PART-B"}})

	_, err := app.MirrorToVolume(coll.ID, nil, onB, a.ID, 0, "", noProgMirror)
	if err == nil {
		t.Fatalf("a mirror to drive B under volume A went through")
	}
	for _, want := range []string{"Elements A", "Passport B"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal must name both drives; missing %q in: %v", want, err)
		}
	}
	if files := rc1Files(t, onB); len(files) != 0 {
		t.Errorf("a refused mirror wrote files to the wrong drive: %v", files)
	}
	if got := mirrorChunksFor(app, coll.ID, a.ID); len(got) != 0 {
		t.Errorf("%d mirror(s) were recorded on Elements A, which holds none", len(got))
	}
}

// Control for test 4: a mirror to drive A is credited to A.
func TestRC1_B1_MirrorToTheWrongDrive_Control(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	coll := app.Store.AddCollection("Photos")
	if n, _, err := app.ScanFolder(coll.ID, src, noProgMirror); err != nil || n != 2 {
		t.Fatalf("scan: n=%d err=%v", n, err)
	}
	a := app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	onA := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{onA: {"SER-A", "PART-A"}})

	if _, err := app.MirrorToVolume(coll.ID, nil, onA, a.ID, 0, "", noProgMirror); err != nil {
		t.Fatalf("the mirror to the right drive failed: %v", err)
	}
	if got := mirrorChunksFor(app, coll.ID, a.ID); len(got) == 0 {
		t.Error("a mirror to the right drive must be recorded on it")
	}
	checkNoDriveMark(t, app.Store)
}

// rc1BackUpFixture is a scanned archive of three files, volumes "Elements A" and
// "Passport B" (both known), and the Back up changes request in mirror mode, made
// through the route the B4 tests use.
type rc1BackUpFixture struct {
	s    *itServer
	cid  int
	a    *Volume
	send func(t *testing.T, dest string) (status, text string)
}

func newRC1BackUpFixture(t *testing.T) *rc1BackUpFixture {
	t.Helper()
	rc1QuietDestinations(t)
	s := newIT(t)
	s.setConfig(nil)
	src := s.makeSource(map[string][]byte{"f0.txt": []byte("zero\n"), "f1.txt": []byte("one\n"), "f2.txt": []byte("two\n")})
	cid := int(s.obj("POST", "/api/collections", map[string]any{"name": "B1"})["id"].(float64))
	s.job(s.obj("POST", "/api/collections/"+itoa(cid)+"/scan", map[string]any{"path": src}))
	a := s.app.Store.AddVolume(Volume{Label: "Elements A", Kind: "HDD", Serial: "SER-A", PartitionID: "PART-A"})
	s.app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
	return &rc1BackUpFixture{s: s, cid: cid, a: a, send: func(t *testing.T, dest string) (string, string) {
		return rc1Requests()[1].send(t, s, cid, a.ID, dest)
	}}
}

// B1 test 5: Back up changes (mirror mode) to a folder on drive B under volume A is
// refused (an HTTP error, NOT_STARTED or a FAILED job), the words name both drives,
// nothing is copied, and nothing is recorded on A.
//
// Package mode is not a separate case: it only plans packages and writes nothing, and
// the packages are later written through the package write, which test 1 covers.
func TestRC1_B1_BackUpChangesToTheWrongDriveIsRefused(t *testing.T) {
	f := newRC1BackUpFixture(t)
	onB := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{onB: {"SER-B", "PART-B"}})

	status, text := f.send(t, onB)
	if status == "COMPLETED" {
		t.Errorf("Back up changes to drive B under volume A went through: %s", text)
	}
	for _, want := range []string{"Elements A", "Passport B"} {
		if !strings.Contains(text, want) {
			t.Errorf("the refusal must name both drives; missing %q in: %q", want, text)
		}
	}
	if files := rc1Files(t, onB); len(files) != 0 {
		t.Errorf("a refused Back up changes copied %d file(s) to the wrong drive: %v", len(files), files)
	}
	if got := mirrorChunksFor(f.s.app, f.cid, f.a.ID); len(got) != 0 {
		t.Errorf("%d mirror(s) were recorded on Elements A, which holds none", len(got))
	}
	if n := len(f.s.app.Store.BackupSessions(f.cid)); n != 0 {
		t.Errorf("%d backup session(s) were recorded for a refused request", n)
	}
}

// Control for test 5: the same request to a folder on drive A completes, and the files
// are there.
func TestRC1_B1_BackUpChangesToTheWrongDrive_Control(t *testing.T) {
	f := newRC1BackUpFixture(t)
	onA := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{onA: {"SER-A", "PART-A"}})

	status, text := f.send(t, onA)
	if status != "COMPLETED" {
		t.Fatalf("Back up changes to the right drive ended %q: %s", status, text)
	}
	n := 0
	for _, p := range rc1Files(t, onA) {
		if rc1UserFile.MatchString(filepath.Base(p)) {
			n++
		}
	}
	if n != 3 {
		t.Errorf("Back up changes to the right drive copied %d of 3 files: %v", n, rc1Files(t, onA))
	}
	checkNoDriveMark(t, f.s.app.Store)
}
