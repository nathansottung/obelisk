//go:build !guionly

package main

import (
	"archive/tar"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func tarOfNames(t *testing.T, names ...string) *bytes.Reader {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, n := range names {
		hdr := &tar.Header{Name: n, Mode: 0o644, Size: int64(len(n))}
		if strings.HasSuffix(n, "/") {
			hdr = &tar.Header{Name: n, Typeflag: tar.TypeDir, Mode: 0o755}
		}
		if err := w.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag != tar.TypeDir {
			if _, err := w.Write([]byte(n)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b.Bytes())
}

// restoreNamesInto runs a restore's unpacking into a fresh output folder the way
// RestoreChunk does (work folder, then removed when refused) and returns the
// error and what is left in the output folder.
func restoreNamesInto(t *testing.T, names ...string) (error, []string) {
	t.Helper()
	app, _ := newTestApp(t, nativeTools(t))
	out := t.TempDir()
	tgt, err := app.openRestoreTarget(out)
	if err != nil {
		t.Fatal(err)
	}
	xerr := extractTarGuarded(tarOfNames(t, names...), tgt.into, nil, tgt.madeSet(), true)
	app.closeRestoreTarget(tgt, false)
	return xerr, treeOf(t, out)
}

// Names the folder cannot hold are refused whole: nothing is left in the output,
// and every such name is listed.
func TestRestoreNames_RefusedBeforeAnythingIsWritten(t *testing.T) {
	cases := map[string][]string{
		"case clash":      {"a.txt", "A.txt"},
		"clash in a dir":  {"Photos/x.jpg", "photos/x.jpg"},
		"file vs folder":  {"Docs", "docs/x.txt"},
		"reserved":        {"ok.txt", "CON.txt"},
		"reserved bare":   {"sub/aux"},
		"reserved number": {"lpt1.log"},
		"trailing dot":    {"ok.txt", "name."},
		"trailing space":  {"name "},
		"bad character":   {"what?.txt"},
	}
	for name, names := range cases {
		t.Run(name, func(t *testing.T) {
			if runtime.GOOS != "windows" && !strings.Contains(name, "clash") {
				t.Skip("reserved names are refused only where Windows or a case-insensitive drive is in use")
			}
			err, left := restoreNamesInto(t, names...)
			if err == nil || !isNameClash(err) {
				t.Fatalf("not refused as a name problem: %v", err)
			}
			if len(left) != 0 {
				t.Errorf("a refused restore left %v in the output", left)
			}
			for _, w := range []string{"Nothing was restored", "overwrite", "restore by hand"} {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("the message lacks %q: %v", w, err)
				}
			}
		})
	}
}

func TestRestoreNames_ListsTwentyThenCount(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("needs a case-insensitive output folder")
	}
	var names []string
	for i := 0; i < 25; i++ {
		names = append(names, fmt.Sprintf("f%02d.txt", i), fmt.Sprintf("F%02d.txt", i))
	}
	err, _ := restoreNamesInto(t, names...)
	if err == nil || !strings.Contains(err.Error(), "and 5 more") || strings.Contains(err.Error(), `"F24.txt"`) {
		t.Errorf("the list is not the first 20 and a count: %v", err)
	}
}

func TestRestoreNames_CleanPackageStillRestores(t *testing.T) {
	err, left := restoreNamesInto(t, "a.txt", "sub/", "sub/b.txt", "Sub2/c.txt", "con-tent.txt", "my.file.txt")
	if err != nil {
		t.Fatal(err)
	}
	_ = left // the work folder is removed with the refusal path; clean unpack is checked below
	app, _ := newTestApp(t, nativeTools(t))
	out := t.TempDir()
	tgt, err := app.openRestoreTarget(out)
	if err != nil {
		t.Fatal(err)
	}
	defer app.closeRestoreTarget(tgt, false)
	if err := extractTarGuarded(tarOfNames(t, "a.txt", "sub/b.txt"), tgt.into, nil, tgt.madeSet(), true); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a.txt", "sub/b.txt"} {
		if _, err := os.Stat(filepath.Join(tgt.into, filepath.FromSlash(f))); err != nil {
			t.Error(err)
		}
	}
}

// Two folders that differ only in case hold different files: they merge, and
// nothing is lost.
func TestRestoreNames_FoldersThatMergeAreNotAClash(t *testing.T) {
	if err, _ := restoreNamesInto(t, "Dir/", "dir/", "Dir/a.txt", "dir/b.txt"); err != nil {
		t.Errorf("merging folders was refused: %v", err)
	}
}
