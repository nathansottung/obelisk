//go:build makefrozen && !guionly

package main

// make_frozen_no_drive_test.go makes the two frozen fixtures that stand for a catalog
// whose volumes have no drive identity on record, written before a copy could be marked
// "drive not confirmed" (testdata/frozen/catalog-v9-no-drive-identity and
// catalog-v2-db-no-drive-identity). It is not part of any normal build. It is run, once per
// engine, by the code of the commit before that change (see testdata/frozen/README.md):
//
//	FIXTURE_OUT=<empty folder> OBELISK_CATALOG_ENGINE=json   go test -tags makefrozen -run TestMakeFrozenNoDrive .
//	FIXTURE_OUT=<empty folder> OBELISK_CATALOG_ENGINE=sqlite go test -tags makefrozen -run TestMakeFrozenNoDrive .
//
// It builds a plain package from one made-up file with the real tools and writes it once
// each to a hard drive volume with no identity, a hard drive volume whose serial is all
// zeros, and a disc volume, then copies the catalog out. No drive is probed.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMakeFrozenNoDrive(t *testing.T) {
	out := os.Getenv("FIXTURE_OUT")
	if out == "" {
		t.Skip("FIXTURE_OUT is not set")
	}
	driveSerialAt = func(string) string { return "" }
	partitionIDAt = func(string) string { return "" }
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
	for _, v := range []Volume{
		{Label: "FROZEN-NO-ID", Kind: "HDD"},
		{Label: "FROZEN-ZERO-SERIAL", Kind: "HDD", Serial: "000000000000"},
		{Label: "FROZEN-DISC", Kind: "OPTICAL"},
	} {
		vol := app.Store.AddVolume(v)
		if _, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, vol.ID, noProg); err != nil {
			t.Fatal(err)
		}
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
