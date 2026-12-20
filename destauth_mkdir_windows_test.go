//go:build windows && !guionly

package main

// destauth_mkdir_windows_test.go — creating a folder where a junction to a missing
// folder stands. Go's os.Root.Mkdir followed such a junction before 1.26.9 and
// 1.27.2 (GO-2026-6604) and made the missing folder outside the root. The guard
// relies on Mkdir not doing that, so these tests fail on an affected Go release.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// mkdirOutside makes a junction at link to a folder that does not exist, outside
// the folder under test, and returns a check that it still does not exist.
func mkdirOutside(t *testing.T, link string) (notCreated func()) {
	t.Helper()
	outside := t.TempDir()
	target := filepath.Join(outside, "missing")
	mustJunction(t, link, target)
	return func() {
		t.Helper()
		if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a folder was created outside the destination, through the junction: %s (%v)", target, err)
		}
		if got := treeOf(t, outside); len(got) != 0 {
			t.Errorf("the folder outside the destination changed: %v", got)
		}
	}
}

func TestDestAuth_MkdirThroughDanglingJunction(t *testing.T) {
	// The junction is the last folder asked for, and one on the way to it: the
	// guard creates one component at a time, so both reach Mkdir on the junction.
	for _, rel := range []string{"link", "link/below", "sub/link"} {
		t.Run("destination "+rel, func(t *testing.T) {
			app := dockApp(t)
			dest := t.TempDir()
			if rel == "sub/link" {
				if err := os.Mkdir(filepath.Join(dest, "sub"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			link := filepath.Join(dest, "link")
			if rel == "sub/link" {
				link = filepath.Join(dest, "sub", "link")
			}
			d, err := app.Store.AuthorizeDestination(dest)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			notCreated := mkdirOutside(t, link)
			if err := d.MkdirAll(rel); err == nil {
				t.Errorf("MkdirAll(%q) through a junction succeeded", rel)
			}
			notCreated()
			// An ordinary folder beside it is still made.
			if err := d.MkdirAll("plain/below"); err != nil {
				t.Errorf("MkdirAll of an ordinary folder: %v", err)
			}
		})
	}

	// The folder writer used where the destination guard is not available.
	t.Run("unguarded folder", func(t *testing.T) {
		app := dockApp(t)
		dir := t.TempDir()
		o, err := app.openOutFolderUnguarded(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer o.Close()
		notCreated := mkdirOutside(t, filepath.Join(dir, "link"))
		if err := o.MkdirAll("link"); err == nil {
			t.Error("MkdirAll through a junction succeeded")
		}
		notCreated()
	})
}

// The junction appears after the path was checked and before its folder is made.
func TestDestAuth_CreateDestinationJunctionSubstituted(t *testing.T) {
	app := dockApp(t)
	dest := filepath.Join(t.TempDir(), "new")
	c := app.Store.CheckDestination(dest)
	if c.Status != destStatusCreate {
		t.Fatalf("precondition: status %q, want %q (%s)", c.Status, destStatusCreate, c.Reason)
	}
	var notCreated func()
	old := bootstrapMkdir
	defer func() { bootstrapMkdir = old }()
	bootstrapMkdir = func(r *os.Root, component string) error {
		if notCreated == nil {
			notCreated = mkdirOutside(t, dest)
		}
		return old(r, component)
	}
	_, err := app.Store.CreateDestination(dest, c.Folder, true)
	if notCreated == nil {
		t.Fatal("the junction was never put in place")
	}
	if err == nil {
		t.Error("a destination was created through a junction")
	}
	notCreated()
}
