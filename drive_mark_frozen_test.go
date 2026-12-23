//go:build !guionly

package main

// drive_mark_frozen_test.go: catalogs written before a copy could be marked "drive not
// confirmed" (schema 9 of catalog.json, schema 2 of the catalog database), made by the
// code of that time (testdata/frozen/README.md), open on both engines with the copy and
// its volume as they were, and take the mark afterwards.

import (
	"os"
	"path/filepath"
	"testing"
)

func openFrozenForMark(t *testing.T, fixture, engine string) (*Store, string) {
	t.Helper()
	t.Setenv("OBELISK_CATALOG_ENGINE", engine)
	dir := t.TempDir()
	copyTree(t, filepath.Join("testdata", "frozen", fixture), dir)
	st, err := openTestStore(t, dir)
	if err != nil {
		t.Fatalf("the old catalog did not open on the %s engine: %v", engine, err)
	}
	return st, dir
}

func checkOldCatalogForMark(t *testing.T, st *Store) (*Chunk, *Volume) {
	t.Helper()
	var c *Chunk
	for _, ch := range st.Chunks(0) {
		if ch.Name == "FROZEN-PKG" {
			c = ch
		}
	}
	if c == nil || len(c.Copies) != 1 {
		t.Fatalf("the old package or its copy is missing: %+v", c)
	}
	v := st.Volume(c.Copies[0].VolumeID)
	if v == nil || v.Label != "FROZEN-DRIVE" || v.Serial != "FROZEN-SERIAL" || v.PartitionID != "FROZEN-PARTITION" {
		t.Fatalf("the old volume changed: %+v", v)
	}
	cp := c.Copies[0]
	if cp.DriveUnconfirmed || cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Errorf("an old copy must read as before, not marked: %+v", cp)
	}
	return c, v
}

func TestFrozen_OldCatalogsTakeTheDriveMark(t *testing.T) {
	cases := []struct{ name, fixture, engine string }{
		{"catalog.json schema 9 on the json engine", "catalog-v9-before-drive-mark", "json"},
		{"catalog.json schema 9 moved to the database", "catalog-v9-before-drive-mark", "sqlite"},
		{"catalog database schema 2", "catalog-v2-db-before-drive-mark", "sqlite"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, dir := openFrozenForMark(t, tc.fixture, tc.engine)
			c, _ := checkOldCatalogForMark(t, st)
			st.SetCopyDriveMark(c, c.Copies[0].VolumeID, c.Copies[0].Path, true)
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			again, err := openTestStore(t, dir)
			if err != nil {
				t.Fatalf("the catalog did not open again: %v", err)
			}
			var got *Chunk
			for _, ch := range again.Chunks(0) {
				if ch.Name == "FROZEN-PKG" {
					got = ch
				}
			}
			if got == nil || !got.Copies[0].DriveUnconfirmed {
				t.Errorf("the mark did not survive a restart: %+v", got)
			}
		})
	}
}

func TestFrozen_DriveMarkFixturesAreInTheList(t *testing.T) {
	for _, f := range []string{"catalog-v9-before-drive-mark/catalog.json", "catalog-v2-db-before-drive-mark/catalog.db"} {
		if _, err := os.Stat(filepath.Join("testdata", "frozen", f)); err != nil {
			t.Errorf("fixture missing: %v", err)
		}
	}
}
