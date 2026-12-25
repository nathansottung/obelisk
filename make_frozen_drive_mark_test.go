//go:build makefrozen && !guionly

package main

// make_frozen_drive_mark_test.go makes the two frozen fixtures that stand for a catalog
// written before a copy could be marked "drive not confirmed"
// (testdata/frozen/catalog-v9-before-drive-mark and catalog-v2-db-before-drive-mark). It is
// not part of any normal build. It is run, once per engine, by the code of the commit
// before that change (see testdata/frozen/README.md):
//
//	FIXTURE_OUT=<empty folder> OBELISK_CATALOG_ENGINE=json   go test -tags makefrozen -run TestMakeFrozenDriveMark .
//	FIXTURE_OUT=<empty folder> OBELISK_CATALOG_ENGINE=sqlite go test -tags makefrozen -run TestMakeFrozenDriveMark .
//
// It builds a plain package from one made-up file with the real tools, writes it to a
// folder on a volume that has a drive identity, and copies the catalog out.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMakeFrozenDriveMark(t *testing.T) {
	out := os.Getenv("FIXTURE_OUT")
	if out == "" {
		t.Skip("FIXTURE_OUT is not set")
	}
	app, _ := newTestApp(t, nativeTools(t))
	body := []byte(strings.Repeat("a made-up file for a frozen catalog\n", 100))
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "note.txt"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	c := app.Store.AddChunk(Chunk{Name: "FROZEN-PKG", Status: "PLANNED", MediaKind: "CUSTOM", TargetBytes: 1 << 30,
		DataBytes: int64(len(body)), FileCount: 1, SrcRoot: src, HashAlg: "SHA256", Par2: 10,
		Files: []ChunkFileRef{{RelPath: "note.txt", SizeBytes: int64(len(body))}}})
	if err := app.BuildChunk(c.ID, noProg); err != nil {
		t.Fatal(err)
	}
	v := app.Store.AddVolume(Volume{Label: "FROZEN-DRIVE", Kind: "HDD", Serial: "FROZEN-SERIAL", PartitionID: "FROZEN-PARTITION"})
	if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, v.ID, noProg); err != nil {
		t.Fatal(err)
	}
	if err := app.Store.Close(); err != nil {
		t.Fatal(err)
	}
	name := catalogFileName()
	b, err := os.ReadFile(filepath.Join(app.DataDir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, name), b, 0o644); err != nil {
		t.Fatal(err)
	}
}
