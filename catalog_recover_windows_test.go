//go:build windows && !guionly

package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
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

// linkFolder makes link another name for target: a junction, which needs no privilege.
func linkFolder(t *testing.T, link, target string) { mustJunction(t, link, target) }

// A source stored as \\folder, with no drive letter, is looked for on the new data
// folder's own drive.
func TestRecoverCatalog_SourceWithoutDriveLetter(t *testing.T) {
	photos := filepath.Join(t.TempDir(), "Photos")
	if err := os.Mkdir(photos, 0o755); err != nil {
		t.Fatal(err)
	}
	from, sum := saveSources(t, Folder{Path: photos[len(filepath.VolumeName(photos)):], VolumeID: pathVolumeID(photos)})
	if out, err := recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(photos, "data")); err == nil || !strings.Contains(err.Error(), "source") {
		t.Fatalf("err = %v %s", err, out)
	}
	mustBeEmpty(t, photos)
}

// A share that does not answer cannot hold a folder on this computer's own drive, so
// it does not stop a recovery there, whether or not its volume was recorded.
func TestRecoverCatalog_UnreachableShare(t *testing.T) {
	share := `\\server.invalid\photos`
	code := windows.ERROR_BAD_NETPATH
	old := openSourceRoot
	openSourceRoot = func(p string) (*os.File, error) { return nil, &fs.PathError{Op: "open", Path: p, Err: code} }
	t.Cleanup(func() { openSourceRoot = old })
	from, sum := saveSources(t, Folder{Path: share})
	out, err := recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(t.TempDir(), "data"))
	if err != nil { // read as a source that is away
		t.Fatalf("err = %v, output %s", err, out)
	}
	code = windows.ERROR_BAD_NET_NAME
	out, err = recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(t.TempDir(), "data"))
	if err != nil || !strings.Contains(out, share) {
		t.Fatalf("err = %v, output %s", err, out)
	}
}
