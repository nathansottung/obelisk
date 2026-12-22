//go:build !windows && !guionly

package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// modesAreWider lists every file and folder under dir (dir included) whose mode lets
// another account in.
func modesAreWider(t *testing.T, dir string) []string {
	t.Helper()
	var wide []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink == 0 && fi.Mode().Perm()&0o077 != 0 {
			wide = append(wide, p+" "+fi.Mode().Perm().String())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return wide
}

func withUmask(t *testing.T, mask int) {
	t.Helper()
	old := umaskForTest(mask)
	t.Cleanup(func() { umaskForTest(old) })
}

// A new data folder is owner-only, and so are the catalog, the settings, a daily
// backup, an app backup and a catalog export made in it, even under a umask that
// would leave files open.
func TestPrivateModes_NewDataFolder(t *testing.T) {
	withUmask(t, 0o022)
	dir := filepath.Join(t.TempDir(), "data")
	store, err := openTestStore(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	app := initializedTestApp(t, &App{DataDir: dir, Store: store})
	if _, err := app.SaveConfig(map[string]any{"buffer_gb": 4}); err != nil {
		t.Fatal(err)
	}
	store.Log("test", "make the catalog write")
	store.waitBackups()
	out := filepath.Join(t.TempDir(), "exports")
	if err := os.Mkdir(out, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ExportAppBackup(out, false); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ExportPortableCatalog(out); err != nil {
		t.Fatal(err)
	}
	if wide := modesAreWider(t, dir); len(wide) > 0 {
		t.Errorf("data folder entries open to other accounts: %s", strings.Join(wide, "; "))
	}
	if wide := modesAreWider(t, out); len(wide) > 0 {
		t.Errorf("exports open to other accounts: %s", strings.Join(wide, "; "))
	}
	for _, name := range []string{"config.json", catalogFileName()} {
		if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v, want 0600", name, fi, err)
		}
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("data folder: %v, %v, want 0700", fi, err)
	}
}

// A staging folder set to <data>/scans (or above it) is left alone.
func TestPrivateModes_StagingInsideKeptFolderIsLeftAlone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	scans := filepath.Join(dir, "scans")
	if err := os.MkdirAll(scans, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{dir, scans} {
		if err := os.Chmod(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pkg := filepath.Join(scans, "pkg.tar")
	if err := os.WriteFile(pkg, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(pkg, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, staging := range []string{scans, filepath.Join(scans, "work")} {
		if n := tightenDataFolder(dir, "", staging); n != 1 { // only the data folder itself
			t.Errorf("staging %s: tightened %d entries, want 1", staging, n)
		}
		for p, want := range map[string]os.FileMode{scans: 0o755, pkg: 0o644} {
			if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
				t.Errorf("%s: %v, %v, want %v", p, fi, err, want)
			}
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// An existing data folder made with the old modes is tightened, once: the folder,
// its plain files and the folders Obelisk keeps in it. Staging, an export folder and
// a symlink's target are left as they are.
func TestPrivateModes_ExistingFolderIsTightened(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sub := filepath.Join(dir, "scans")
	staging := filepath.Join(dir, "staging")
	exports := filepath.Join(dir, "exports")
	for _, d := range []string{dir, sub, staging, exports} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mk := func(p string) string {
		if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cat, scan := mk(filepath.Join(dir, "catalog.json")), mk(filepath.Join(sub, "s1.json"))
	pkg, exp := mk(filepath.Join(staging, "pkg.tar")), mk(filepath.Join(exports, "b.tar"))
	nested := filepath.Join(sub, "pkg")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	nestedPkg := mk(filepath.Join(nested, "pkg.tar"))
	outside := mk(filepath.Join(t.TempDir(), "elsewhere.txt"))
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}

	if n := tightenDataFolder(dir, ""); n != 4 {
		t.Errorf("tightened %d entries, want 4 (the folder, scans, catalog.json, scans/s1.json)", n)
	}
	if n := tightenDataFolder(dir, ""); n != 0 {
		t.Errorf("a second pass changed %d entries, want 0", n)
	}
	for p, want := range map[string]os.FileMode{dir: 0o700, sub: 0o700, cat: 0o600, scan: 0o600,
		pkg: 0o644, exp: 0o644, nestedPkg: 0o644, nested: 0o755, outside: 0o644, staging: 0o755, exports: 0o755} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v, want %v", p, fi, err, want)
		}
	}
}

// The escrow cache is tightened only where it is configured: a cache set elsewhere
// is left to the code that fills it.
func TestPrivateModes_EscrowCacheOnlyWhereConfigured(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	cache := filepath.Join(dir, "escrow-cache")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if n := tightenDataFolder(dir, filepath.Join(t.TempDir(), "other")); n != 0 {
		t.Errorf("changed %d entries with the cache configured elsewhere, want 0", n)
	}
	if n := tightenDataFolder(dir, ""); n != 1 {
		t.Errorf("changed %d entries for the default cache, want 1", n)
	}
}

// A package Obelisk writes to a destination keeps its normal mode, so another
// account can read it by hand; the destination folder is not changed.
func TestPrivateModes_DestinationKeepsNormalModes(t *testing.T) {
	withUmask(t, 0o022)
	dest := filepath.Join(t.TempDir(), "dest")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "src.bin")
	if err := os.WriteFile(src, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dest, "copy.bin")
	if err := copyFile(src, target); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(target); err != nil || fi.Mode().Perm() != 0o644 {
		t.Errorf("package file: %v, %v, want 0644", fi, err)
	}
	if fi, err := os.Stat(dest); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("destination folder: %v, %v, want 0755", fi, err)
	}
}
