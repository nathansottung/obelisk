package main

import (
	"io/fs"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A real junction: Go reports no directory, and its tag marks it as a link.
func TestLinks_JunctionTag(t *testing.T) {
	link := filepath.Join(t.TempDir(), "j")
	mustJunction(t, link, t.TempDir())
	tag, err := reparseTag(link)
	if err != nil || tag != tagMountPoint {
		t.Fatalf("tag=%#x err=%v", tag, err)
	}
	if _, isLink, err := lstatSource(link); err != nil || !isLink {
		t.Errorf("link=%v err=%v", isLink, err)
	}
}

// An entry of a known special kind that no other program can open (an app
// shortcut, a Linux special file) is listed as unsupported, not counted as unread
// for ever. Everything else that fails to open is unread, whatever its tag.
func TestLinks_EntriesNoProgramCanRead(t *testing.T) {
	const cantAccess, providerDown = syscall.Errno(1920), syscall.Errno(362)
	app := dockApp(t)
	src := t.TempDir()
	files := map[string]string{"a.txt": "a", "alias.exe": "", "fifo": "", "offline.txt": "o", "gone.txt": "g", "dedup.txt": "d", "chr": "", "blk": "", "unknown.txt": "u"}
	writeTree(t, src, files)
	tagFiles(t, map[string]uint32{"alias.exe": 0x8000001B, "fifo": 0x80000024, "offline.txt": tagCloud, "gone.txt": tagCloud, "dedup.txt": tagDedup, "chr": 0x80000025, "blk": 0x80000026, "unknown.txt": 0x80000099})
	fails := map[string]error{"alias.exe": cantAccess, "fifo": cantAccess, "offline.txt": providerDown, "gone.txt": cantAccess, "dedup.txt": cantAccess, "chr": cantAccess, "blk": cantAccess, "unknown.txt": cantAccess}
	real := hashSourceFile
	hashSourceFile = func(p string) (string, string, error) {
		if err := fails[filepath.Base(p)]; err != nil {
			return "", "", &fs.PathError{Op: "open", Path: p, Err: err}
		}
		return real(p)
	}
	t.Cleanup(func() { hashSourceFile = real })
	coll := app.Store.AddCollection("Special")
	n, problems, err := app.ScanFolder(coll.ID, src, noProg)
	if err != nil || n != 1 || len(problems) != 8 {
		t.Fatalf("scan: n=%d problems=%+v err=%v", n, problems, err)
	}
	for _, p := range problems {
		name, want := filepath.Base(p.Path), "hash"
		if name == "alias.exe" || name == "fifo" || name == "chr" || name == "blk" {
			want = "unsupported"
			if !strings.Contains(p.Err, "no other program can open") {
				t.Errorf("%s: %q", name, p.Err)
			}
		}
		if p.Kind != want {
			t.Errorf("%s: kind %q, want %q (%s)", name, p.Kind, want, p.Err)
		}
	}
}

// An entry whose tag a scan cannot read is counted as unread, not called a link.
func TestLinks_ScanOfAnUnreadableTagIsUnread(t *testing.T) {
	app := dockApp(t)
	src, outside := t.TempDir(), t.TempDir()
	writeTree(t, outside, map[string]string{"x.txt": "x"})
	mustJunction(t, filepath.Join(src, "j"), outside)
	real := readReparseTag
	readReparseTag = func(string) (uint32, error) { return 0, syscall.ERROR_ACCESS_DENIED }
	t.Cleanup(func() { readReparseTag = real })
	coll := app.Store.AddCollection("Tag")
	n, problems, err := app.ScanFolder(coll.ID, src, noProg)
	if err != nil || n != 0 || len(problems) != 1 || problems[0].Kind != "stat" || strings.Contains(problems[0].Err, "a link") {
		t.Errorf("scan: n=%d problems=%+v err=%v", n, problems, err)
	}
}

// An entry whose tag cannot be read is not followed.
func TestLinks_UnreadableTagIsNotFollowed(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	writeTree(t, outside, map[string]string{"x.txt": "x"})
	mustJunction(t, filepath.Join(root, "j"), outside)
	real := readReparseTag
	readReparseTag = func(string) (uint32, error) { return 0, syscall.ERROR_ACCESS_DENIED }
	t.Cleanup(func() { readReparseTag = real })
	if !(linkFinder{}).linked(root, "j/x.txt") {
		t.Error("followed an entry that could not be identified")
	}
	plain, linked := splitLinked([]*File{{FolderID: 1, RelPath: "j/x.txt"}}, map[int]string{1: root})
	if len(plain) != 0 || len(linked) != 1 {
		t.Errorf("plain=%d linked=%d", len(plain), len(linked))
	}
}
