//go:build !guionly

package main

// drive_mark_frozen_test.go: catalogs written before a copy could be marked "drive not
// confirmed" (schema 9 of catalog.json, schema 2 of the catalog database), made by the
// code of that time (testdata/frozen/README.md), open on both engines with the copy and
// its volume as they were, and take the mark afterwards.

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
	for _, f := range []string{"catalog-v9-before-drive-mark/catalog.json", "catalog-v2-db-before-drive-mark/catalog.db",
		"catalog-v9-no-drive-identity/catalog.json", "catalog-v2-db-no-drive-identity/catalog.db"} {
		if _, err := os.Stat(filepath.Join("testdata", "frozen", f)); err != nil {
			t.Errorf("fixture missing: %v", err)
		}
	}
}

// marksByVolume is, for the made-up package of a no-drive-identity fixture, whether the
// copy on each volume is marked "drive not confirmed".
func marksByVolume(t *testing.T, st *Store) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, c := range st.Chunks(0) {
		for _, cp := range c.Copies {
			v := st.Volume(cp.VolumeID)
			if v == nil || cp.Superseded {
				t.Fatalf("a copy of the fixture is missing its volume or is retired: %+v", cp)
			}
			if cp.VerifyOK == nil || !*cp.VerifyOK {
				t.Errorf("%s: the copy must still count as a copy: %+v", v.Label, cp)
			}
			out[v.Label] = cp.DriveUnconfirmed
		}
	}
	return out
}

// A copy already on record on a volume with no drive identity cannot be confirmed, so the
// upgrade marks it: it stops counting as offsite or a second kind of media. A disc keeps
// its credit.
func TestFrozen_UpgradeMarksCopiesNoDriveCanConfirm(t *testing.T) {
	cases := []struct{ name, fixture, engine string }{
		{"catalog.json schema 9 on the json engine", "catalog-v9-no-drive-identity", "json"},
		{"catalog.json schema 9 moved to the database", "catalog-v9-no-drive-identity", "sqlite"},
		{"catalog database schema 2", "catalog-v2-db-no-drive-identity", "sqlite"},
	}
	want := map[string]bool{"FROZEN-NO-ID": true, "FROZEN-ZERO-SERIAL": true, "FROZEN-DISC": false}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, dir := openFrozenForMark(t, tc.fixture, tc.engine)
			if got := marksByVolume(t, st); !reflect.DeepEqual(got, want) {
				t.Errorf("marks after the upgrade: %v, want %v", got, want)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			again, err := openTestStore(t, dir)
			if err != nil {
				t.Fatalf("the catalog did not open again: %v", err)
			}
			if got := marksByVolume(t, again); !reflect.DeepEqual(got, want) {
				t.Errorf("marks after a restart: %v, want %v", got, want)
			}
		})
	}
}

// A stop inside the database upgrade, after its changes and before its commit, leaves the
// old database, and the next open runs the whole upgrade.
func TestFrozen_DriveMarkUpgradeInterrupted(t *testing.T) {
	t.Setenv("OBELISK_CATALOG_ENGINE", "sqlite")
	dir := t.TempDir()
	copyTree(t, filepath.Join("testdata", "frozen", "catalog-v2-db-no-drive-identity"), dir)
	prev := catalogDBMigrateHook
	catalogDBMigrateHook = func() error { return errors.New("interrupted (injected)") }
	t.Cleanup(func() { catalogDBMigrateHook = prev })
	if st, err := openTestStore(t, dir); err == nil {
		st.Close()
		t.Fatal("the interrupted upgrade must not open")
	}
	if got := dbFileSchema(filepath.Join(dir, catalogDBName)); got != 2 {
		t.Fatalf("after the stop the database is schema %d, want the old 2", got)
	}
	catalogDBMigrateHook = prev
	st, err := openTestStore(t, dir)
	if err != nil {
		t.Fatalf("the catalog did not open after the stop: %v", err)
	}
	if got := marksByVolume(t, st); !got["FROZEN-NO-ID"] || got["FROZEN-DISC"] {
		t.Errorf("marks after the second try: %v", got)
	}
}
