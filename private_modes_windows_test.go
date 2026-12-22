//go:build windows && !guionly

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// On Windows nothing is changed: the helpers report no change and leave modes alone,
// and the catalog and job files are made as before, inheriting their folder's
// rights, not given the owner-only protected ACL that secrets get.
func TestPrivateModes_WindowsUnchanged(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "catalog.json")
	if err := os.WriteFile(f, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(f)
	if n := tightenDataFolder(dir, "") + tightenTopFiles(dir); n != 0 {
		t.Errorf("changed %d entries on Windows, want 0", n)
	}
	after, _ := os.Stat(f)
	if before.Mode() != after.Mode() {
		t.Errorf("mode changed from %v to %v", before.Mode(), after.Mode())
	}
}

func TestPrivateModes_WindowsCatalogFilesKeepTheirRights(t *testing.T) {
	dir := t.TempDir()
	store, err := openTestStore(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	store.Log("test", "make the catalog write")
	if err := store.writeJobsRows(); err != nil {
		t.Fatal(err)
	}
	names := []string{catalogFileName()}
	if _, err := os.Stat(filepath.Join(dir, "jobs.json")); err == nil {
		names = append(names, "jobs.json")
	}
	for _, n := range names {
		if err := ownerOnlyACLForTest(filepath.Join(dir, n)); err == nil {
			t.Errorf("%s has the owner-only protected ACL; on main it inherits its folder's rights", n)
		}
	}
}
