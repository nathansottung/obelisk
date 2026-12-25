package main

// What is left to do once files have become links, how a plan looks for them, and
// a folder swapped for a link while it is being read.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Once only linked files remain, Back up changes ends well every time, says so
// and writes nothing; its preview says the same.
func TestLinks_OnlyLinkedFilesLeftCompletes(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"sub/b.txt": "bravo\n"})
	id := scanned(t, app, src)
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD"})
	dest := t.TempDir()
	for _, mode := range []string{ModeMirror, ModePackage} {
		for run := 1; run <= 3; run++ {
			r, err := app.BackupChanges(id, nil, vol.ID, BaseVolume, mode, dest, 0, "", noProg)
			if err != nil {
				t.Fatalf("%s, run %d: %v", mode, run, err)
			}
			wantWords(t, mode+" message", r.Message, "Nothing new to back up", "b.txt", "left out")
			if r.Files != 0 || len(r.Warnings) == 0 {
				t.Errorf("%s, run %d: %+v", mode, run, r)
			}
		}
	}
	d, err := app.BackupDeltaPreview(id, nil, vol.ID, BaseVolume, ModeMirror, dest, "")
	if err != nil || !d.AlreadyDone || d.Files != 0 {
		t.Errorf("preview: %+v %v", d, err)
	}
	wantWords(t, "the preview", warningsOf(t, app.deltaAnswer(d, id, nil, "")), "b.txt", "left out")
	if got := treeFileList(t, dest); got != "" {
		t.Errorf("something was written: %s", got)
	}
	rec, err := app.mirrorRecordOn(id, vol.ID)
	if err != nil || len(rec.credited) != 0 {
		t.Errorf("credited: %+v %v", rec.credited, err)
	}
}

// Following the advice ends it: once the volume holds the bytes from the folder
// they now live in, the old entry is not offered or warned about again.
func TestLinks_AddingTheRealFolderSettlesBackUpChanges(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"sub/b.txt": "bravo\n"})
	id := scanned(t, app, src)
	real := replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	if _, _, err := app.ScanFolder(id, real, noProg); err != nil {
		t.Fatal(err)
	}
	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD"})
	dest := t.TempDir()
	for run := 1; run <= 3; run++ {
		r, err := app.BackupChanges(id, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProg)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if run == 1 {
			if r.Files != 1 || r.Failed != 0 {
				t.Errorf("run 1: %+v", r)
			}
		} else if r.Files != 0 || len(r.Warnings) != 0 {
			t.Errorf("run %d: %+v", run, r)
		}
		d, err := app.BackupDeltaPreview(id, nil, vol.ID, BaseVolume, ModeMirror, dest, "")
		if err != nil || !d.AlreadyDone || warningsOf(t, d) != "" {
			t.Errorf("preview after run %d: %+v %v", run, d, err)
		}
	}
}

// A plan that has nothing left does not ask for a folder that was already added.
func TestLinks_PlanRefusalKnowsTheContentIsElsewhere(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	src := t.TempDir()
	writeTree(t, src, map[string]string{"sub/b.txt": "bravo\n"})
	id := scanned(t, app, src)
	real := replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	if _, _, err := app.ScanFolder(id, real, noProg); err != nil {
		t.Fatal(err)
	}
	res, err := planAll(app, id)
	if err != nil {
		t.Fatal(err)
	}
	buildAll(t, app, res)
	for run := 2; run <= 3; run++ {
		_, err := planAll(app, id)
		wantRefusal(t, "the plan", err, "nothing is left", "b.txt", "recorded at another path")
		if err != nil && strings.Contains(err.Error(), "add the folder") {
			t.Errorf("advice already followed: %v", err)
		}
	}
}

// listings counts how often each folder is listed; a folder in fail cannot be.
func listings(t *testing.T, fail ...string) map[string]int {
	t.Helper()
	seen := map[string]int{}
	real := listSourceDir
	listSourceDir = func(dir string) ([]os.DirEntry, error) {
		seen[filepath.Clean(dir)]++
		if slices.Contains(fail, filepath.Clean(dir)) {
			return nil, os.ErrPermission
		}
		return real(dir)
	}
	t.Cleanup(func() { listSourceDir = real })
	return seen
}

func TestLinks_PlanListsEachFolderOnce(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a/1": "1", "a/2": "2", "a/b/3": "3", "c/4": "4", "c/5": "5"})
	id := scanned(t, app, src)
	seen := listings(t)
	if _, err := planAll(app, id); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"", "a", "a/b", "c"} {
		if n := seen[filepath.Join(src, d)]; n != 1 {
			t.Errorf("folder %q listed %d times", d, n)
		}
	}
	if len(seen) != 4 {
		t.Errorf("listed %v", seen)
	}
}

// A folder that cannot be listed is unknown, not free of links: its files stay in
// the plan, nothing below it is asked, and the build decides.
func TestLinks_UnlistableFolderIsLeftToTheBuild(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a/b/3.txt": "three\n"})
	id := scanned(t, app, src)
	replaceWithLink(t, filepath.Join(src, "a", "b"), map[string]string{"3.txt": "three\n"})
	seen := listings(t, filepath.Join(src, "a"))
	res, err := planAll(app, id)
	if err != nil {
		t.Fatal(err)
	}
	if got := packedPaths(t, app, id); got != "a/b/3.txt" || seen[filepath.Join(src, "a")] != 1 || seen[filepath.Join(src, "a", "b")] != 0 {
		t.Errorf("planned %q, listed %v", got, seen)
	}
	for _, c := range res.Chunks {
		wantRefusal(t, "the build", app.BuildChunk(c.ID, noProg), "link", "3.txt")
	}
}

// swapDuringRead puts a link to a folder holding files in place of dir as the
// first file under it is about to be read.
func swapDuringRead(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	done := false
	scanFaultHook = func(p string) string {
		if !done && strings.HasPrefix(p, dir+string(os.PathSeparator)) {
			done = true
			replaceWithLink(t, dir, files)
		}
		return ""
	}
	t.Cleanup(func() { scanFaultHook = nil })
}

func TestLinks_FolderSwappedDuringAScanIsNotFollowed(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"sub/x.txt": "mine\n"})
	swapDuringRead(t, filepath.Join(src, "sub"), map[string]string{"x.txt": "outside\n"})
	coll := app.Store.AddCollection("Swap")
	n, problems, err := app.ScanFolder(coll.ID, src, noProg)
	if err != nil || n != 0 || recordedPaths(t, app, coll.ID) != "" {
		t.Fatalf("recorded through a link: n=%d err=%v", n, err)
	}
	if len(problems) != 1 || problems[0].Kind != "unsupported" || !strings.Contains(problems[0].Err, "link") {
		t.Errorf("problems: %+v", problems)
	}
}

func TestLinks_FolderSwappedDuringARescanIsNotFollowed(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	src := t.TempDir()
	writeTree(t, src, map[string]string{"sub/x.txt": "mine\n"})
	id := scanned(t, app, src)
	res, err := planAll(app, id)
	if err != nil {
		t.Fatal(err)
	}
	buildAll(t, app, res)
	swapDuringRead(t, filepath.Join(src, "sub"), map[string]string{"x.txt": "outside\n"})
	if rep := rescanClean(t, app, id); rep.Counts["unknown"] != 1 {
		t.Errorf("counts=%v unread=%v", rep.Counts, rep.Unread)
	}
}

func TestLinks_TarWriterRefusesAFileBelowALink(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	writeTree(t, out, map[string]string{"manifest": "m\n"})
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "outside\n"})
	err := writePackageTar(filepath.Join(out, "p.tar"), filepath.Join(out, "manifest"), src, []ChunkFileRef{{RelPath: "sub/b.txt"}})
	wantRefusal(t, "the tar writer", err, "link", "sub/b.txt")
}

// A mirror says how many files it no longer records, and shows that it is reading
// the kept copies.
func TestLinks_MirrorSaysWhatItNoLongerRecords(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	id := scanned(t, app, src)
	vol := app.Store.AddVolume(Volume{Label: "ONE", Kind: "HDD"})
	dest := t.TempDir()
	var steps []string
	mirror := func(to string) *MirrorResult {
		steps = nil
		r, err := app.MirrorToVolume(id, nil, to, vol.ID, 0, "", func(_ float64, msg string) { steps = append(steps, msg) })
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	mirror(dest)
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	if r := mirror(dest); strings.Contains(strings.Join(r.Warnings, " "), "no longer") {
		t.Errorf("nothing was dropped: %v", r.Warnings)
	}
	wantWords(t, "progress", strings.Join(steps, "\n"), "checking the kept copy")
	r := mirror(t.TempDir())
	wantWords(t, "the warnings", strings.Join(r.Warnings, " "), "1 file(s) are no longer on this volume's mirror record")
}

// A mirror job's closing text carries the unfinished-scan warning too.
func TestLinks_MirrorJobClosesWithTheScanWarning(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "bad.txt": "bad\n"})
	coll := app.Store.AddCollection("Unread")
	mux := http.NewServeMux()
	api(mux, app)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	run := func(path string, body map[string]any, jobID func(map[string]any) any) *Job {
		raw, _ := json.Marshal(body)
		resp, err := http.Post(ts.URL+path, "application/json", bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out := map[string]any{}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %d %v %v", path, resp.StatusCode, out, err)
		}
		id := int(jobID(out).(float64))
		for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			for _, j := range app.Store.Jobs() {
				if j.ID == id && j.Status != "RUNNING" {
					return j
				}
			}
		}
		t.Fatal("the job did not finish")
		return nil
	}
	scanFaultHook = func(p string) string {
		if filepath.Base(p) == "bad.txt" {
			return "hash"
		}
		return ""
	}
	t.Cleanup(func() { scanFaultHook = nil })
	run(fmt.Sprintf("/api/collections/%d/scan", coll.ID), map[string]any{"path": src}, func(m map[string]any) any { return m["job_id"] })
	vol := app.Store.AddVolume(Volume{Label: "M", Kind: "HDD"})
	j := run("/api/mirror", map[string]any{"collection_id": coll.ID, "targets": []any{map[string]any{"dest_dir": t.TempDir(), "volume_id": vol.ID}}},
		func(m map[string]any) any { return m["jobs"].([]any)[0].(map[string]any)["job_id"] })
	wantWords(t, "the mirror job label", j.Label, "Warning:", "could not be read")
}
