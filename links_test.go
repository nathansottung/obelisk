package main

// Links in a source folder are skipped and named at scan, never followed, and
// never packed, copied or credited.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fileLink makes a symbolic link, or skips with the reason. The junction tests
// cover the same rules where Windows refuses symbolic links.
func fileLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("SKIP (NOT TESTED): this account cannot create symbolic links: %v", err)
	}
}

// replaceWithLink removes path (in a test's own folder) and puts a folder link
// (a junction on Windows, which needs no privilege) there, to a new folder
// holding files.
func replaceWithLink(t *testing.T, path string, files map[string]string) string {
	t.Helper()
	outside := t.TempDir()
	writeTree(t, outside, files)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	linkFolder(t, path, outside)
	return outside
}

func linkProblems(problems []ScanProblem) map[string]string {
	m := map[string]string{}
	for _, p := range problems {
		if p.Kind == "unsupported" && strings.HasPrefix(p.Err, "skipped: a link") {
			m[filepath.Base(p.Path)] = p.Err
		}
	}
	return m
}

func recordedPaths(t *testing.T, app *App, id int) string {
	t.Helper()
	files, err := collectFiles(app.Store.FilesOf(id))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		out = append(out, f.RelPath)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func rescanClean(t *testing.T, app *App, id int) *DriftReport {
	t.Helper()
	rep, err := app.ReconcileCollection(id, "", noProg)
	if err != nil {
		t.Fatalf("rescan: %v", err)
	}
	for _, it := range rep.Items {
		if it.State == "MISSING" || it.State == "MODIFIED" {
			t.Errorf("rescan calls %s %s", it.Path, it.State)
		}
	}
	return rep
}

func planAll(app *App, id int) (*PlanResult, error) {
	return app.Plan(id, "CUSTOM", 1, 5, false, "")
}

func buildAll(t *testing.T, app *App, res *PlanResult) {
	t.Helper()
	for _, c := range res.Chunks {
		if err := app.BuildChunk(c.ID, noProg); err != nil {
			t.Fatalf("build %s: %v", c.Name, err)
		}
	}
}

func wantRefusal(t *testing.T, what string, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s must be refused", what)
	}
	for _, w := range words {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%s: refusal lacks %q: %v", what, w, err)
		}
	}
}

func TestLinks_FileLinkIsSkippedNamedAndNeverPacked(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	src, outside := t.TempDir(), t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	writeTree(t, outside, map[string]string{"secret.txt": "outside the chosen folder\n"})
	fileLink(t, filepath.Join(outside, "secret.txt"), filepath.Join(src, "to-file.txt"))

	coll := app.Store.AddCollection("Links")
	for round := 0; round < 2; round++ {
		n, problems, err := app.ScanFolder(coll.ID, src, noProg)
		if err != nil || n != 1 {
			t.Fatalf("scan: n=%d err=%v", n, err)
		}
		if why := linkProblems(problems)["to-file.txt"]; !strings.Contains(why, "a link to a file") {
			t.Errorf("the link is not named as a link to a file: %+v", problems)
		}
	}
	if got := recordedPaths(t, app, coll.ID); got != "a.txt" {
		t.Errorf("recorded %q, want only a.txt", got)
	}
	res, err := planAll(app, coll.ID)
	if err != nil {
		t.Fatal(err)
	}
	buildAll(t, app, res)
	for i := 0; i < 2; i++ {
		if rep := rescanClean(t, app, coll.ID); len(rep.Items) != 0 {
			t.Errorf("rescan reports the skipped link: %+v", rep.Items)
		}
	}
}

func TestLinks_FolderAndBrokenLinksAreNamed(t *testing.T) {
	app := dockApp(t)
	src, outside, gone := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "gone")
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	writeTree(t, outside, map[string]string{"b.txt": "bravo\n"})
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	linkFolder(t, filepath.Join(src, "to-folder"), outside)
	linkFolder(t, filepath.Join(src, "broken"), gone)
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	coll := app.Store.AddCollection("Links")
	n, problems, err := app.ScanFolder(coll.ID, src, noProg)
	if err != nil || n != 1 {
		t.Fatalf("scan: n=%d err=%v", n, err)
	}
	named := linkProblems(problems)
	if !strings.Contains(named["to-folder"], "a link to a folder") {
		t.Errorf("folder link: %+v", problems)
	}
	if !strings.Contains(named["broken"], "not there") {
		t.Errorf("broken link: %+v", problems)
	}
	for _, it := range rescanClean(t, app, coll.ID).Items {
		if it.Path != "a.txt" { // not packed yet, so reported as new
			t.Errorf("rescan reports a skipped link: %+v", it)
		}
	}
}

// A catalogued file, or a folder on the way to one, is a link by the time it is
// planned: the plan says so, and after a rescan the rest is packed.
func TestLinks_PlanRefusesAndRescanClears(t *testing.T) {
	for name, at := range map[string]string{"the file": "sub/b.txt", "a folder on the way": "sub"} {
		t.Run(name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			src := t.TempDir()
			writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
			coll := app.Store.AddCollection("Links")
			if _, _, err := app.ScanFolder(coll.ID, src, noProg); err != nil {
				t.Fatal(err)
			}
			replaceWithLink(t, filepath.Join(src, filepath.FromSlash(at)), map[string]string{"b.txt": "bravo\n"})

			_, err := planAll(app, coll.ID)
			wantRefusal(t, "the plan", err, "b.txt", "link", "Rescan")
			if n := len(app.Store.Chunks(coll.ID)); n != 0 {
				t.Fatalf("a refused plan made %d package(s)", n)
			}
			rescanClean(t, app, coll.ID)
			if got := recordedPaths(t, app, coll.ID); got != "a.txt" {
				t.Errorf("after the rescan the catalog records %q, want a.txt", got)
			}
			res, err := planAll(app, coll.ID)
			if err != nil {
				t.Fatalf("plan after the rescan: %v", err)
			}
			buildAll(t, app, res)
		})
	}
}

// The link appears after the plan: the build stops before it packs anything, the
// package is marked failed, and a rescan and a new plan pack the rest.
func TestLinks_BuildRefusesAndRecovers(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	coll := app.Store.AddCollection("Links")
	if _, _, err := app.ScanFolder(coll.ID, src, noProg); err != nil {
		t.Fatal(err)
	}
	res, err := planAll(app, coll.ID)
	if err != nil || len(res.Chunks) != 1 {
		t.Fatalf("plan: %v", err)
	}
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	packed := false
	buildAfterTarHook = func(string) { packed = true }
	defer func() { buildAfterTarHook = nil }()

	wantRefusal(t, "the build", app.BuildChunk(res.Chunks[0].ID, noProg), "b.txt", "link", "Rescan")
	if packed {
		t.Error("the build packed before it looked for links")
	}
	if c := app.Store.Chunk(res.Chunks[0].ID); c.Status != "FAILED" {
		t.Errorf("status %s, want FAILED", c.Status)
	}
	buildAfterTarHook = nil
	rescanClean(t, app, coll.ID)
	again, err := planAll(app, coll.ID)
	if err != nil {
		t.Fatalf("plan after the rescan: %v", err)
	}
	buildAll(t, app, again)
}

func TestLinks_MirrorAndBackUpChangesRefuseBeforeCopying(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	coll := app.Store.AddCollection("Links")
	if _, _, err := app.ScanFolder(coll.ID, src, noProg); err != nil {
		t.Fatal(err)
	}
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD"})
	dest := t.TempDir()

	_, err := app.MirrorToVolume(coll.ID, nil, dest, vol.ID, 0, "", noProg)
	wantRefusal(t, "the mirror", err, "b.txt", "link", "Rescan")
	_, err = app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProg)
	wantRefusal(t, "back up changes", err, "b.txt", "link", "Rescan")
	_, err = app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModePackage, dest, 0, "", noProg)
	wantRefusal(t, "back up changes into packages", err, "b.txt", "link", "Rescan")
	if got := treeFileList(t, dest); got != "" {
		t.Errorf("something was written: %s", got)
	}
}

// A file backed up as a real file and then replaced by a link keeps its record.
// Back up changes to another drive copies the rest and names it; a mirror of
// everything says what to do.
func TestLinks_BackedUpFileThatBecameALink(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	coll := app.Store.AddCollection("Links")
	if _, _, err := app.ScanFolder(coll.ID, src, noProg); err != nil {
		t.Fatal(err)
	}
	first := app.Store.AddVolume(Volume{Label: "ONE", Kind: "HDD"})
	if _, err := app.MirrorToVolume(coll.ID, nil, t.TempDir(), first.ID, 0, "", noProg); err != nil {
		t.Fatal(err)
	}
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	rescanClean(t, app, coll.ID)
	if got := recordedPaths(t, app, coll.ID); got != "a.txt sub/b.txt" {
		t.Fatalf("the rescan dropped a backed-up record: %q", got)
	}
	if _, err := planAll(app, coll.ID); err != nil {
		t.Errorf("a file already backed up must not stop a plan of the rest: %v", err)
	}

	second := app.Store.AddVolume(Volume{Label: "TWO", Kind: "HDD"})
	dest := t.TempDir()
	res, err := app.BackupChanges(coll.ID, nil, second.ID, BaseVolume, ModeMirror, dest, 0, "", noProg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 1 || !strings.Contains(res.Message, "b.txt") || !strings.Contains(res.Message, "link") {
		t.Errorf("files=%d message=%q", res.Files, res.Message)
	}
	if _, err := os.Stat(filepath.Join(dest, "sub", "b.txt")); err == nil {
		t.Error("the file behind the link was copied")
	}
	_, err = app.MirrorToVolume(coll.ID, nil, t.TempDir(), second.ID, 0, "", noProg)
	wantRefusal(t, "a mirror of everything", err, "b.txt", "Put the real file back")
}

// A drive adopted or docked with a link on it does not credit what the link
// points to.
func TestLinks_DriveScanDoesNotFollow(t *testing.T) {
	app := dockApp(t)
	drive, outside := t.TempDir(), t.TempDir()
	writeTree(t, drive, map[string]string{"a.txt": "alpha\n"})
	writeTree(t, outside, map[string]string{"b.txt": "bravo\n"})
	linkFolder(t, filepath.Join(drive, "to-folder"), outside)
	files, gaps, _, err := app.scanTree(drive, Config{}, func(int, int) {}, nil)
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%d err=%v", len(files), err)
	}
	if len(gaps.unreadableFiles) != 1 || !strings.Contains(gaps.unreadableFiles[0].Reason, "link") {
		t.Errorf("gaps: %+v", gaps.unreadableFiles)
	}
}

// treeFileList is the files under root, space-separated.
func treeFileList(t *testing.T, root string) string {
	t.Helper()
	var out []string
	if err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, filepath.Base(p))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, " ")
}
