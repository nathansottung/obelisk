//go:build !guionly && !windows

package main

// second_user_unix_test.go: what a second account on the same machine can and
// cannot read. It runs only when OBELISK_SECOND_USER names an existing account
// (the CI job "second OS account" makes one); otherwise it skips, so a normal
// run is unaffected. It runs as the account that makes the files and asks the
// second account, through sudo, to read them.
//
//	OBELISK_SECOND_USER=<name>          the second account (the runner account must be able to run
//	                                    "sudo -n -u <name> cat" and "ls" without a password)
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
	"strings"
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

// requireDenied fails unless the second account is refused for a permission
// reason (not because sudo or the program failed some other way).
func requireDenied(t *testing.T, user, what string, argv ...string) {
	t.Helper()
	out, err := asSecondUser(user, argv...)
	if err == nil {
		t.Errorf("%s can read %s", user, what)
	} else if !strings.Contains(out, "Permission denied") {
		t.Errorf("%s was refused %s, but not with \"Permission denied\" (%v): %s", user, what, err, out)
	}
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

	// The data folder does not exist yet: the product makes it, and its mode is
	// checked below.
	dataDir := filepath.Join(base, "data")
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
			requireDenied(t, user, "the keystore "+p, "cat", p)
			fi, err := os.Stat(p)
			if err != nil {
				t.Errorf("keystore %s: %v", p, err)
			} else if fi.Mode().Perm()&0o077 != 0 {
				t.Errorf("keystore %s has mode %v, want no access for group or others", p, fi.Mode().Perm())
			}
		}
	})

	t.Run("data folder", func(t *testing.T) {
		if !strict {
			t.Skip("OBELISK_SECOND_USER_PRIVATE is not 1: the catalog and settings are not private until the private-file-modes change is in")
		}
		// The product made the folder private. Check that, and that the second
		// account is refused at the folder.
		if fi, err := os.Stat(dataDir); err != nil {
			t.Fatal(err)
		} else if fi.Mode().Perm() != 0o700 {
			t.Errorf("the data folder the product made has mode %v, want 0700", fi.Mode().Perm())
		}
		requireDenied(t, user, "the data folder", "ls", dataDir)

		// Then open every folder inside it to everyone, so each file is refused
		// by its own mode and not by a folder above it.
		var seen int
		var files []string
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
			if d.IsDir() {
				if err := os.Chmod(p, 0o755); err != nil {
					t.Errorf("opening %s for the file checks: %v", p, err)
				}
			} else {
				files = append(files, p)
			}
			return nil
		})
		if seen < 3 || len(files) == 0 {
			t.Errorf("only %d entries (%d files) in the data folder: the check did not see the catalog and settings", seen, len(files))
		}
		for _, p := range files {
			requireDenied(t, user, p, "cat", p)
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
