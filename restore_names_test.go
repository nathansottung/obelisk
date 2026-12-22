//go:build !guionly

package main

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	xerr := extractTarGuarded(tarOfNames(t, names...), tgt.into, nil, tgt.madeSet(), tgt.probeDir())
	app.closeRestoreTarget(tgt, false)
	return xerr, treeOf(t, out)
}

// rulesHere is what this machine's temp folder does with names.
func rulesHere(t *testing.T) nameRules {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	return probeNameRules(root)
}

// Names the folder cannot hold are refused whole: nothing is left in the output,
// and every such name is listed. The case clashes are tried only where the
// folder folds case; the Windows names only where they are refused.
func TestRestoreNames_RefusedBeforeAnythingIsWritten(t *testing.T) {
	r := rulesHere(t)
	clash := map[string][]string{
		"case clash":     {"a.txt", "A.txt"},
		"clash in a dir": {"Photos/x.jpg", "photos/x.jpg"},
		"file vs folder": {"Docs", "docs/x.txt"},
	}
	windows := map[string][]string{
		"reserved":        {"ok.txt", "CON.txt"},
		"reserved bare":   {"sub/aux"},
		"reserved number": {"lpt1.log"},
		"console device":  {"CONIN$"},
		"superscript":     {"COM\u00b9.txt"},
		"trailing dot":    {"ok.txt", "name."},
		"trailing space":  {"name "},
		"bad character":   {"what?.txt"},
	}
	run := func(t *testing.T, names []string) {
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
	}
	for name, names := range clash {
		t.Run(name, func(t *testing.T) {
			if !r.foldCase && !r.normalize {
				t.Skip("this folder tells upper and lower case apart")
			}
			run(t, names)
		})
	}
	for name, names := range windows {
		t.Run(name, func(t *testing.T) {
			if !r.windowsNames {
				t.Skip("this folder holds these names")
			}
			run(t, names)
		})
	}
}

// Where the folder tells case apart, a.txt and A.txt are two files and both come back.
func TestRestoreNames_CaseSensitiveFolderKeepsBoth(t *testing.T) {
	if r := rulesHere(t); r.foldCase || r.normalize {
		t.Skip("this folder does not tell upper and lower case apart")
	}
	app, _ := newTestApp(t, nativeTools(t))
	tgt, err := app.openRestoreTarget(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer app.closeRestoreTarget(tgt, false)
	if err := extractTarGuarded(tarOfNames(t, "a.txt", "A.txt"), tgt.into, nil, tgt.madeSet(), tgt.probeDir()); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a.txt", "A.txt"} {
		if _, err := os.Stat(filepath.Join(tgt.into, f)); err != nil {
			t.Error(err)
		}
	}
}

// The rules themselves, whatever machine this runs on.
func TestRestoreNames_RulesPerPlatform(t *testing.T) {
	bad := func(r nameRules, names ...string) []string {
		g := newNameGuard(r)
		for _, n := range names {
			g.ok(n, false)
		}
		return g.problems
	}
	if p := bad(nameRules{foldCase: true, windowsNames: true}, "a.txt", "A.txt"); len(p) != 1 {
		t.Errorf("case clash: %v", p)
	}
	if p := bad(nameRules{}, "a.txt", "A.txt", "CON", "x:y", "dot."); len(p) != 0 {
		t.Errorf("a case-sensitive folder refused names it can hold: %v", p)
	}
	// A Mac folds case but holds Windows' names.
	if p := bad(nameRules{foldCase: true, normalize: true}, "CON", "x:y", "dot."); len(p) != 0 {
		t.Errorf("a Mac refused names it can hold: %v", p)
	}
	if p := bad(nameRules{normalize: true}, "caf\u00e9", "cafe\u0301"); len(p) != 1 {
		t.Errorf("Unicode forms: %v", p)
	}
	if p := bad(nameRules{windowsNames: true}, "CONOUT$", "lpt\u00b2.txt", "NUL.tar.gz", "console.txt", "com10"); len(p) != 3 {
		t.Errorf("reserved names: %v", p)
	}
}

// After the first name the folder cannot hold, nothing more is written, yet every
// such name is still listed.
func TestRestoreNames_NothingWrittenAfterTheFirstClash(t *testing.T) {
	if r := rulesHere(t); !r.foldCase {
		t.Skip("this folder tells upper and lower case apart")
	}
	app, _ := newTestApp(t, nativeTools(t))
	tgt, err := app.openRestoreTarget(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer app.closeRestoreTarget(tgt, false)
	err = extractTarGuarded(tarOfNames(t, "a.txt", "A.txt", "z/after.txt", "b.txt", "B.txt"), tgt.into, nil, tgt.madeSet(), tgt.probeDir())
	if !isNameClash(err) || !strings.Contains(err.Error(), `"B.txt"`) {
		t.Fatalf("the later clash is not named: %v", err)
	}
	if got := treeOf(t, tgt.into); !equalStrings(got, []string{"a.txt"}) {
		t.Errorf("written after the first clash: %v", got)
	}
}

func TestRestoreNames_ListsTwentyThenCount(t *testing.T) {
	if r := rulesHere(t); !r.foldCase {
		t.Skip("needs a folder that folds case")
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
	if err := extractTarGuarded(tarOfNames(t, "a.txt", "sub/b.txt"), tgt.into, nil, tgt.madeSet(), tgt.probeDir()); err != nil {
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

// ---- through RestoreChunk, with a hand-written tar ----

func handTar(t *testing.T, names ...string) []byte {
	t.Helper()
	b, err := io.ReadAll(tarOfNames(t, names...))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// putPlainTar puts a hand-written tar in place of an adopted plain package's data.
func putPlainTar(t *testing.T, f *adoptFix, payload string, tarBytes []byte) {
	t.Helper()
	dropFiles(t, filepath.Dir(payload), dropRecords)
	mustWrite(t, payload, string(tarBytes))
	if err := runPar2Create(nativeTools(t)["par2"], "", 10, payload+".par2", payload); err != nil {
		t.Fatal(err)
	}
}

// putSealedTar puts a hand-written tar, encrypted with the package's own key, in place.
func putSealedTar(t *testing.T, f *adoptFix, payload, key string, tarBytes []byte) {
	t.Helper()
	dir := t.TempDir()
	plain, pass := filepath.Join(dir, "t.tar"), filepath.Join(dir, "pass")
	mustWrite(t, plain, string(tarBytes))
	phrase, err := f.app.Passphrase(key)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, pass, phrase)
	dropFiles(t, filepath.Dir(payload), dropRecords)
	removeNamed(t, payload)
	if err := run(nativeTools(t)["gpg"], "", "--batch", "--yes", "--pinentry-mode", "loopback", "--passphrase-file", pass, "-c", "-o", payload, plain); err != nil {
		t.Fatal(err)
	}
	if err := runPar2Create(nativeTools(t)["par2"], "", 10, payload+".par2", payload); err != nil {
		t.Fatal(err)
	}
}

func wantNameRefusal(t *testing.T, err error, out string) {
	t.Helper()
	if !isNameClash(err) {
		t.Fatalf("not refused as a name problem: %v", err)
	}
	if strings.HasPrefix(err.Error(), "tar extract failed") {
		t.Errorf("the message is wrapped as a tar failure: %v", err)
	}
	if got := treeOf(t, out); len(got) != 0 {
		t.Errorf("a refused restore left %v in the output", got)
	}
}

func TestRestoreNames_PlainPackageEndToEnd(t *testing.T) {
	if r := rulesHere(t); !r.foldCase {
		t.Skip("needs a folder that folds case")
	}
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, nil)
	c := f.oldAdoption(payload)
	putPlainTar(t, f, payload, handTar(t, "a.txt", "A.txt", "z/ok.txt"))
	out := t.TempDir()
	_, err := f.app.RestoreChunk(c.ID, "", out, nil, noProg)
	wantNameRefusal(t, err, out)

	// One good file of that package can still be restored by name.
	out2 := t.TempDir()
	if _, err := f.app.RestoreChunk(c.ID, "", out2, []string{"z/ok.txt"}, noProg); err != nil {
		t.Fatalf("a good member of a clashing package was refused: %v", err)
	}
	assertFileBytes(t, filepath.Join(out2, "z", "ok.txt"), "z/ok.txt")
}

func TestRestoreNames_EncryptedPackageEndToEnd(t *testing.T) {
	if r := rulesHere(t); !r.foldCase {
		t.Skip("needs a folder that folds case")
	}
	const key = "K-977128B4"
	f := newAdoptFix(t, false)
	f.keystore(1)
	payload := f.put(frozenEncDir, nil)
	c := f.oldAdoption(payload)
	c.KeyRef = key
	f.app.Store.UpdateChunk(c)
	putSealedTar(t, f, payload, key, handTar(t, "a.txt", "A.txt", "z/ok.txt"))
	out := t.TempDir()
	_, err := f.app.RestoreChunk(c.ID, "", out, nil, noProg)
	wantNameRefusal(t, err, out)

	out2 := t.TempDir()
	if _, err := f.app.RestoreChunk(c.ID, "", out2, []string{"z/ok.txt"}, noProg); err != nil {
		t.Fatalf("a good member of a clashing package was refused: %v", err)
	}
	assertFileBytes(t, filepath.Join(out2, "z", "ok.txt"), "z/ok.txt")
}

// Where the destination guard is not used (macOS, the BSDs), a restore makes a
// new folder and a private work folder inside it. The name probe must go in that
// work folder, and the folder around the new one, which is the user's, must not
// change.
func TestRestoreNames_ProbeStaysInFoldersTheRestoreMade(t *testing.T) {
	orig := destGuardAvailable
	destGuardAvailable = false
	t.Cleanup(func() { destGuardAvailable = orig })
	app, _ := newTestApp(t, nativeTools(t))
	parent := t.TempDir()
	tgt, err := app.openRestoreTarget(filepath.Join(parent, "restored"))
	if err != nil {
		t.Fatal(err)
	}
	if tgt.work.abs == "" || tgt.probeDir() != tgt.work.abs {
		t.Fatalf("probe folder %q, want the restore's work folder %q", tgt.probeDir(), tgt.work.abs)
	}
	xerr := extractTarGuarded(tarOfNames(t, "a.txt", "sub/b.txt"), tgt.into, nil, tgt.madeSet(), tgt.probeDir())
	if xerr != nil {
		t.Fatal(xerr)
	}
	n, _, perr := tgt.publish()
	app.closeRestoreTarget(tgt, perr == nil)
	if perr != nil || n != 2 {
		t.Fatalf("published %d files, err %v; want the 2 files and no probe file", n, perr)
	}
	ents, _ := os.ReadDir(parent)
	if len(ents) != 1 || ents[0].Name() != "restored" {
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Errorf("the folder around the restore changed: %v", names)
	}
	for _, f := range treeOf(t, filepath.Join(parent, "restored")) {
		if strings.Contains(f, ".obelisk-case-probe") {
			t.Errorf("probe file among the restored files: %s", f)
		}
	}
}
