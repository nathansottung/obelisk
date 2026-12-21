package main

import (
	"path/filepath"
	"testing"
)

func TestPackages_SameDiskAsSource(t *testing.T) {
	roots := []string{`C:\`, `D:\`, `D:\mnt\usb`}
	cases := []struct {
		name, dest  string
		sources     []string
		same, known bool
	}{
		{"same drive", `C:\backup`, []string{`C:\data`}, true, true},
		{"other drive", `D:\backup`, []string{`C:\data`}, false, true},
		{"nested mount is another disk", `D:\mnt\usb\x`, []string{`D:\data`}, false, true},
		{"one of two sources", `D:\b`, []string{`C:\data`, `D:\more`}, true, true},
		{"dest on no known drive", `Z:\b`, []string{`C:\data`}, false, false},
		{"source on no known drive", `C:\b`, []string{`Z:\data`}, false, false},
		{"no sources", `C:\b`, nil, false, false},
	}
	for _, tc := range cases {
		same, known := sameDiskAsSource(tc.dest, tc.sources, roots)
		if same != tc.same || known != tc.known {
			t.Errorf("%s: same=%v known=%v, want %v %v", tc.name, same, known, tc.same, tc.known)
		}
	}
}

func TestPackages_SpaceAdviceFlagsSameDisk(t *testing.T) {
	app := newSetupApp(t)
	coll := app.Store.AddCollectionKind("Work", ArchiveSourced)
	src := t.TempDir()
	writeFile(t, src, "a.txt", "alpha")
	scanInto(t, app, coll.ID, src)
	c := app.Store.AddChunk(Chunk{CollectionID: coll.ID, Name: "P", Status: "PLANNED", DataBytes: 5})
	dest := t.TempDir()
	root := filepath.VolumeName(src) + string(filepath.Separator)
	old := targetDriveRoots
	defer func() { targetDriveRoots = old }()
	flag := func() any {
		out, err := app.SpaceAdvice(0, c.ID, dest)
		if err != nil {
			t.Fatal(err)
		}
		return out["dest"].(map[string]any)["same_disk_as_source"]
	}
	targetDriveRoots = func() []string { return []string{root} }
	if flag() != true {
		t.Error("a destination on the drive of the source must be flagged")
	}
	targetDriveRoots = func() []string { return nil }
	if flag() != nil {
		t.Error("when the drives cannot be told apart nothing is claimed")
	}
}
