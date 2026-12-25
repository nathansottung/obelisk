package main

// Windows reparse points by their tag, through the test seam, so the rules are
// exercised on every platform and without the right to create symbolic links.

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	tagSymlink    = 0xA000000C
	tagMountPoint = 0xA0000003
	tagCloud      = 0x9000601A
	tagDedup      = 0x80000013
)

func tagFiles(t *testing.T, tags map[string]uint32) {
	t.Helper()
	sourceReparseHook = func(p string) (uint32, bool) {
		tag, ok := tags[filepath.Base(p)]
		return tag, ok
	}
	t.Cleanup(func() { sourceReparseHook = nil })
}

func TestLinks_ReparseTags(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for tag, wantLink := range map[uint32]bool{tagSymlink: true, tagMountPoint: true, tagCloud: false, tagDedup: false} {
		tagFiles(t, map[string]uint32{"x": tag})
		mode, link, err := lstatSource(p)
		if err != nil || link != wantLink || !link && !mode.IsRegular() {
			t.Errorf("tag %#x: mode=%v link=%v err=%v", tag, mode, link, err)
		}
	}
	sourceReparseHook = nil
	if mode, link, err := lstatSource(p); err != nil || link || mode&fs.ModeType != 0 {
		t.Errorf("an ordinary file: mode=%v link=%v err=%v", mode, link, err)
	}
}

// Cloud and deduplicated files are the user's files: recorded, packed and
// mirrored like any other, as are hard links.
func TestLinks_CloudDedupAndHardLinkedFilesAreOrdinary(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	src := t.TempDir()
	writeTree(t, src, map[string]string{"cloud.txt": "online\n", "dedup.txt": "shared blocks\n", "one.txt": "one\n"})
	if err := os.Link(filepath.Join(src, "one.txt"), filepath.Join(src, "two.txt")); err != nil {
		t.Logf("hard links not tested on this drive: %v", err)
		writeTree(t, src, map[string]string{"two.txt": "one\n"})
	}
	tagFiles(t, map[string]uint32{"cloud.txt": tagCloud, "dedup.txt": tagDedup})
	coll := app.Store.AddCollection("Cloud")
	n, problems, err := app.ScanFolder(coll.ID, src, noProg)
	if err != nil || n != 4 || len(problems) != 0 {
		t.Fatalf("scan: n=%d problems=%+v err=%v", n, problems, err)
	}
	res, err := planAll(app, coll.ID)
	if err != nil {
		t.Fatal(err)
	}
	buildAll(t, app, res)
	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD"})
	m, err := app.MirrorToVolume(coll.ID, nil, t.TempDir(), vol.ID, 0, "", noProg)
	if err != nil || m.Mirrored != 4 {
		t.Fatalf("mirror: %+v %v", m, err)
	}
}

// A catalog made before links were skipped holds a record for a link to a file.
func TestLinks_OlderRecordForAFileLink(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "old-link.txt": "the target's bytes\n"})
	coll := app.Store.AddCollection("Old")
	if _, _, err := app.ScanFolder(coll.ID, src, noProg); err != nil {
		t.Fatal(err)
	}
	tagFiles(t, map[string]uint32{"old-link.txt": tagSymlink})
	_, err := planAll(app, coll.ID)
	wantRefusal(t, "the plan", err, "old-link.txt", "Rescan")
	rescanClean(t, app, coll.ID)
	if got := recordedPaths(t, app, coll.ID); got != "a.txt" {
		t.Errorf("recorded %q", got)
	}
	res, err := planAll(app, coll.ID)
	if err != nil {
		t.Fatal(err)
	}
	buildAll(t, app, res)
}

// The tar writer refuses a link that appeared after the build's own check.
func TestLinks_TarWriterRefusesALink(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	writeTree(t, out, map[string]string{"manifest": "m\n"})
	tagFiles(t, map[string]uint32{"a.txt": tagSymlink})
	err := writePackageTar(filepath.Join(out, "p.tar"), filepath.Join(out, "manifest"), src, []ChunkFileRef{{RelPath: "a.txt"}})
	if err == nil || !strings.Contains(err.Error(), "a.txt is a link") {
		t.Errorf("err = %v", err)
	}
}

func TestLinks_LinkAppearingDuringAMirrorIsNotFollowed(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "b.txt": "bravo\n"})
	coll := app.Store.AddCollection("Late")
	if _, _, err := app.ScanFolder(coll.ID, src, noProg); err != nil {
		t.Fatal(err)
	}
	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD"})
	dest := t.TempDir()
	res, err := app.MirrorToVolume(coll.ID, nil, dest, vol.ID, 0, "", func(_ float64, msg string) {
		if strings.Contains(msg, "b.txt") {
			tagFiles(t, map[string]uint32{"b.txt": tagSymlink})
		}
	})
	if err != nil || res.Mirrored != 1 || res.Failed != 1 {
		t.Fatalf("mirror: %+v %v", res, err)
	}
	if got := treeFileList(t, dest); strings.Contains(got, "b.txt") {
		t.Errorf("the link was copied: %s", got)
	}
}
