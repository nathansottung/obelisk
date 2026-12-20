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

// A share on this computer's own name is a folder on this computer, whatever the error
// says, so it can be in the way.
func TestRecoverCatalog_ShareOnThisComputer(t *testing.T) {
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	code := windows.ERROR_BAD_NET_NAME
	old := openSourceRoot
	openSourceRoot = func(p string) (*os.File, error) { return nil, &fs.PathError{Op: "open", Path: p, Err: code} }
	t.Cleanup(func() { openSourceRoot = old })
	for _, code = range []windows.Errno{windows.ERROR_BAD_NET_NAME, windows.ERROR_BAD_NETPATH} {
		share := `\\` + host + `\obelisk-no-such-share\Photos`
		from, sum := saveSources(t, Folder{Path: share})
		_, err := recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(t.TempDir(), "data"))
		if err == nil || !strings.Contains(err.Error(), "where it really is") {
			t.Errorf("%v, no volume recorded: err = %v", code, err)
		}
		from, sum = saveSources(t, Folder{Path: share, VolumeID: "old-machine-volume"})
		out, err := recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(t.TempDir(), "data"))
		if err != nil || !strings.Contains(out, "could not confirm") {
			t.Errorf("%v, another volume: err = %v, output %s", code, err, out)
		}
	}
}

func TestShareOnThisComputer(t *testing.T) {
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		`\\` + host + `\s\x`:                    true,
		`\\` + strings.ToLower(host) + `.lan\s`: true,
		`\\localhost\s\x`:                       true,
		`\\127.0.0.1\s`:                         true,
		`\\?\UNC\` + host + `\s\x`:              true,
		`//localhost/s/x`:                       true,
		`\\` + host + `x\s`:                     false,
		`\\nas\photos`:                          false,
		`\\192.0.2.1\photos`:                    false,
		`C:\Users`:                              false,
	} {
		if got := shareOnThisComputer(path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
}
