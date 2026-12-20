//go:build windows && !guionly

package main

import (
	"path/filepath"
	"testing"
)

// On a clean machine the drives the catalog's sources were on are usually not
// attached. That does not stop a recovery.
func TestRecoverCatalog_SourceDriveNotAttached(t *testing.T) {
	letter := unusedDriveLetter(t)
	from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion,
		Collections: []*Collection{{ID: 1, Name: "Photos"}},
		Folders: []*Folder{
			{ID: 1, CollectionID: 1, Path: filepath.Join(letter, "Photos"), VolumeID: "old-machine-volume"},
			{ID: 2, CollectionID: 1, Path: letter},
			{ID: 3, CollectionID: 1, Path: "/home/me/Pictures"}, // a catalog made on Linux
		}})
	if _, err := recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(t.TempDir(), "data")); err != nil {
		t.Fatal(err)
	}
}
