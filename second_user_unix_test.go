//go:build !guionly && !windows

package main

// second_user_unix_test.go: what a second account on the same machine can and
// cannot read. It runs only when OBELISK_SECOND_USER names an existing account
// (the CI job "second OS account" makes one); otherwise it skips, so a normal
// run is unaffected. It runs as the account that makes the files and asks the
// second account, through sudo, to read them.
//
//	OBELISK_SECOND_USER=<name>          the second account (needs passwordless sudo for the runner)
//	OBELISK_SECOND_USER_PRIVATE=1       also require the catalog, settings and data folder to be
//	                                    private (needs the private-file-modes change; without it
//	                                    those checks are skipped with a message)
//
// What goes on the media stays readable by any account: a package written to a
// destination must open with par2, gpg and tar, so it is not made private.

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// asSecondUser runs argv as the second account and returns its output and error.
func asSecondUser(user string, argv ...string) (string, error) {
	cmd := exec.Command("sudo", append([]string{"-n", "-u", user, "--"}, argv...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func secondUserCanRead(user, path string) bool {
	_, err := asSecondUser(user, "cat", path)
	return err == nil
}

func TestSecondUser_PrivateFilesAndPackages(t *testing.T) {
	user := os.Getenv("OBELISK_SECOND_USER")
	if user == "" {
		t.Skip("OBELISK_SECOND_USER is not set; this test runs in the CI job that makes a second account")
	}
	strict := os.Getenv("OBELISK_SECOND_USER_PRIVATE") == "1"
	tools := nativeTools(t)

	// A base folder every account may enter, so a refusal below is about the
	// file or folder itself and not about a parent.
	base, err := os.MkdirTemp("", "second-user-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}

	// Control: the second account can read a plain file here. Without this a
	// "cannot read" below could just mean sudo is not working.
	control := filepath.Join(base, "control.txt")
	if err := os.WriteFile(control, []byte("visible\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !secondUserCanRead(user, control) {
		out, err := asSecondUser(user, "cat", control)
		t.Fatalf("the control file is not readable as %s, so the checks below would prove nothing: %v %s", user, err, out)
	}

	// The data folder is made private by its owner, as the product makes it.
	dataDir := filepath.Join(base, "data")
	if err := os.Mkdir(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := openTestStore(t, dataDir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	app := initializedTestApp(t, &App{DataDir: dataDir, Store: store})
	keyDir := filepath.Join(base, "keys") // a folder anyone may enter: the keystore's own mode must hold
	ks1, ks2 := filepath.Join(keyDir, "keystore1.json"), filepath.Join(base, "keys2", "keystore2.json")
	for _, p := range []string{ks1, ks2} {
		if err := writeStore(p, &keystoreFile{Marker: 1}); err != nil {
			t.Fatal(err)
		}
	}
	staging := filepath.Join(base, "staging")
	if err := os.Mkdir(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveConfig(map[string]any{
		"staging_dir": staging, "keystore_paths": []string{ks1, ks2}, "par2_redundancy": 5, "tools": tools,
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	// Open the folders to everyone but the files: the keystores are the only
	// files here that must stay private on their own.
	for _, d := range []string{keyDir, filepath.Dir(ks2)} {
		if err := os.Chmod(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("keystores", func(t *testing.T) {
		for _, p := range []string{ks1, ks2} {
			if secondUserCanRead(user, p) {
				t.Errorf("%s can read the keystore %s", user, p)
			}
			if fi, err := os.Stat(p); err != nil || fi.Mode().Perm()&0o077 != 0 {
				t.Errorf("keystore %s has mode %v, want no access for group or others (%v)", p, fi.Mode().Perm(), err)
			}
		}
	})

	t.Run("data folder", func(t *testing.T) {
		if !strict {
			t.Skip("OBELISK_SECOND_USER_PRIVATE is not 1: the catalog and settings are not private until the private-file-modes change is in")
		}
		if _, err := asSecondUser(user, "ls", dataDir); err == nil {
			t.Errorf("%s can list the data folder", user)
		}
		var seen int
		_ = filepath.WalkDir(dataDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				t.Errorf("walking %s: %v", p, err)
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				t.Errorf("%s: %v", p, err)
				return nil
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			seen++
			if fi.Mode().Perm()&0o077 != 0 {
				t.Errorf("%s has mode %v, want no access for group or others", p, fi.Mode().Perm())
			}
			if !d.IsDir() && secondUserCanRead(user, p) {
				t.Errorf("%s can read %s", user, p)
			}
			return nil
		})
		if seen < 3 {
			t.Errorf("only %d entries in the data folder: the check did not see the catalog and settings", seen)
		}
	})

	t.Run("package on a destination", func(t *testing.T) {
		c := builtTestChunk(t, app, "SECOND-USER")
		dest := filepath.Join(base, "dest")
		if err := os.Mkdir(dest, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := app.WriteChunk(c.ID, dest, 0, 0, 0, 0, noProg); err != nil {
			t.Fatalf("WriteChunk: %v", err)
		}
		pkg := filepath.Join(dest, c.Name)
		if _, err := asSecondUser(user, "ls", pkg); err != nil {
			t.Errorf("%s cannot list the package folder %s: the media must restore by hand from any account", user, pkg)
		}
		var files int
		_ = filepath.WalkDir(pkg, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			files++
			if !secondUserCanRead(user, p) {
				t.Errorf("%s cannot read the package file %s", user, p)
			}
			return nil
		})
		if files < 3 {
			t.Errorf("only %d files in the package folder; the check did not see the package", files)
		}
	})
}
