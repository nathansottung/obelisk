package main

// Links in a source folder are skipped and named at scan, never followed, and
// never packed, copied or credited.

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

// warningsOf is the "warnings" of a result, as a client reads it.
func warningsOf(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out.Warnings, " | ")
}

func wantWords(t *testing.T, what, got string, words ...string) {
	t.Helper()
	for _, w := range words {
		if !strings.Contains(got, w) {
			t.Errorf("%s lacks %q: %q", what, w, got)
		}
	}
}

// packedPaths is every path listed by a package of the archive that can still
// hold it.
func packedPaths(t *testing.T, app *App, id int) string {
	t.Helper()
	var out []string
	for _, c := range app.Store.Chunks(id) {
		if c.Status == "FAILED" {
			continue
		}
		files, err := app.Store.ChunkFiles(c.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			out = append(out, f.RelPath)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func scanned(t *testing.T, app *App, src string) int {
	t.Helper()
	coll := app.Store.AddCollection("Links")
	if _, _, err := app.ScanFolder(coll.ID, src, noProg); err != nil {
		t.Fatal(err)
	}
	return coll.ID
}

// A catalogued file, or a folder on the way to one, is a link by the time it is
// planned: the rest is packed, the file is named and keeps its record.
func TestLinks_PlanLeavesThemOutAndPacksTheRest(t *testing.T) {
	for name, at := range map[string]string{"the file": "sub/b.txt", "a folder on the way": "sub"} {
		t.Run(name, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			src := t.TempDir()
			writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
			id := scanned(t, app, src)
			replaceWithLink(t, filepath.Join(src, filepath.FromSlash(at)), map[string]string{"b.txt": "bravo\n"})
			for i := 0; i < 2; i++ {
				for _, it := range rescanClean(t, app, id).Items {
					if it.Path != "a.txt" {
						t.Errorf("rescan reports %s %s", it.Path, it.State)
					}
				}
			}
			if got := recordedPaths(t, app, id); got != "a.txt sub/b.txt" {
				t.Fatalf("a rescan dropped a record: %q", got)
			}

			res, err := planAll(app, id)
			if err != nil {
				t.Fatal(err)
			}
			wantWords(t, "the warning", warningsOf(t, res), "1 file(s) were left out", "b.txt", "link", "Put the real file back", "add the folder")
			buildAll(t, app, res)
			if got := packedPaths(t, app, id); got != "a.txt" {
				t.Errorf("packed %q", got)
			}
			_, err = planAll(app, id)
			wantRefusal(t, "a plan with nothing left but links", err, "nothing is left", "b.txt", "link")
		})
	}
}

func TestLinks_WarningNamesTenAndCountsTheRest(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	files := map[string]string{}
	for i := 0; i < 12; i++ {
		files[fmt.Sprintf("f%02d.txt", i)] = fmt.Sprintln(i)
	}
	writeTree(t, filepath.Join(src, "sub"), files)
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	id := scanned(t, app, src)
	replaceWithLink(t, filepath.Join(src, "sub"), files)
	res, err := planAll(app, id)
	if err != nil {
		t.Fatal(err)
	}
	w := warningsOf(t, res)
	wantWords(t, "the warning", w, "12 file(s)", "f00.txt", "f09.txt", "and 2 more")
	if strings.Contains(w, "f10.txt") {
		t.Errorf("more than ten names: %s", w)
	}
}

// The link appears after the plan: the build stops before it packs anything, the
// package is marked failed, and a new plan packs the rest.
func TestLinks_BuildRefusesAndRecovers(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	id := scanned(t, app, src)
	res, err := planAll(app, id)
	if err != nil || len(res.Chunks) != 1 {
		t.Fatalf("plan: %v", err)
	}
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	packed := false
	buildAfterTarHook = func(string) { packed = true }
	defer func() { buildAfterTarHook = nil }()

	wantRefusal(t, "the build", app.BuildChunk(res.Chunks[0].ID, noProg), "b.txt", "link", "plan again")
	if packed {
		t.Error("the build packed before it looked for links")
	}
	if c := app.Store.Chunk(res.Chunks[0].ID); c.Status != "FAILED" {
		t.Errorf("status %s, want FAILED", c.Status)
	}
	buildAfterTarHook = nil
	again, err := planAll(app, id)
	if err != nil {
		t.Fatalf("plan again: %v", err)
	}
	wantWords(t, "the warning", warningsOf(t, again), "b.txt")
	buildAll(t, app, again)
}

func TestLinks_MirrorAndBackUpChangesGoOnWithTheRest(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	id := scanned(t, app, src)
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})

	for name, run := range map[string]func(vol int, dest string) (any, int, error){
		"mirror": func(vol int, dest string) (any, int, error) {
			r, err := app.MirrorToVolume(id, nil, dest, vol, 0, "", noProg)
			if err != nil {
				return nil, 0, err
			}
			return r, r.Mirrored, nil
		},
		"back up changes": func(vol int, dest string) (any, int, error) {
			r, err := app.BackupChanges(id, nil, vol, BaseVolume, ModeMirror, dest, 0, "", noProg)
			if err != nil {
				return nil, 0, err
			}
			wantWords(t, "the message", r.Message, "b.txt", "link")
			return r, r.Files, nil
		},
	} {
		vol := app.Store.AddVolume(Volume{Label: name, Kind: "HDD"})
		dest := t.TempDir()
		res, n, err := run(vol.ID, dest)
		if err != nil || n != 1 {
			t.Fatalf("%s: files=%d err=%v", name, n, err)
		}
		wantWords(t, name, warningsOf(t, res), "b.txt", "link", "Put the real file back")
		if _, err := os.Stat(filepath.Join(dest, "sub", "b.txt")); err == nil {
			t.Errorf("%s copied the file behind the link", name)
		}
	}
	vol := app.Store.AddVolume(Volume{Label: "P", Kind: "HDD"})
	r, err := app.BackupChanges(id, nil, vol.ID, BaseVolume, ModePackage, t.TempDir(), 0, "", noProg)
	if err != nil || r.Files != 1 {
		t.Fatalf("into packages: %+v %v", r, err)
	}
	wantWords(t, "into packages", warningsOf(t, r), "b.txt")
}

func TestLinks_NothingLeftIsRefused(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"sub/b.txt": "bravo\n"})
	id := scanned(t, app, src)
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD"})
	dest := t.TempDir()

	_, err := planAll(app, id)
	wantRefusal(t, "the plan", err, "nothing is left", "b.txt", "link")
	_, err = app.MirrorToVolume(id, nil, dest, vol.ID, 0, "", noProg)
	wantRefusal(t, "the mirror", err, "nothing is left", "b.txt", "link")
	if got := treeFileList(t, dest); got != "" {
		t.Errorf("something was written: %s", got)
	}
}

// A file backed up as a real file and then replaced by a link keeps its record
// and its credit, and nothing newer is credited to it.
func TestLinks_BackedUpFileKeepsItsCredit(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	id := scanned(t, app, src)
	vol := app.Store.AddVolume(Volume{Label: "ONE", Kind: "HDD"})
	dest := t.TempDir()
	mirror := func(to string) *MirrorResult {
		r, err := app.MirrorToVolume(id, nil, to, vol.ID, 0, "", noProg)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	onRecord := func() string {
		rec, err := app.mirrorRecordOn(id, vol.ID)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rec.credited {
			out = append(out, r.RelPath)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	mirror(dest)
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	rescanClean(t, app, id)
	if _, err := planAll(app, id); err != nil {
		t.Errorf("plan: %v", err)
	}
	mirror(dest)
	if got := onRecord(); got != "a.txt sub/b.txt" {
		t.Errorf("the same folder still holds the real file: record %q", got)
	}
	mirror(t.TempDir())
	if got := onRecord(); got != "a.txt" {
		t.Errorf("a folder without the file was credited with it: record %q", got)
	}
}

// With two folders, one of them all links, the layout on the drive is the same.
func TestLinks_FolderLayoutStays(t *testing.T) {
	app := dockApp(t)
	one, two := filepath.Join(t.TempDir(), "one"), filepath.Join(t.TempDir(), "two")
	writeTree(t, one, map[string]string{"a.txt": "alpha\n"})
	writeTree(t, two, map[string]string{"sub/b.txt": "bravo\n"})
	id := scanned(t, app, one)
	if _, _, err := app.ScanFolder(id, two, noProg); err != nil {
		t.Fatal(err)
	}
	replaceWithLink(t, filepath.Join(two, "sub"), map[string]string{"b.txt": "bravo\n"})
	for _, run := range []func(vol int, dest string) error{
		func(vol int, dest string) error {
			_, err := app.MirrorToVolume(id, nil, dest, vol, 0, "", noProg)
			return err
		},
		func(vol int, dest string) error {
			_, err := app.BackupChanges(id, nil, vol, BaseVolume, ModeMirror, dest, 0, "", noProg)
			return err
		},
	} {
		vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD"})
		dest := t.TempDir()
		if err := run(vol.ID, dest); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dest, "one", "a.txt")); err != nil {
			t.Errorf("layout changed: %v", err)
		}
	}
}

// The plan's answer and the jobs' results carry the warnings, and a mirror job's
// closing text does too.
func TestLinks_WarningsReachTheAPI(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
	id := scanned(t, app, src)
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	mux := http.NewServeMux()
	api(mux, app)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	post := func(path string, body map[string]any) map[string]any {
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
		return out
	}
	finished := func(jobID int) *Job {
		for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			for _, j := range app.Store.Jobs() {
				if j.ID == jobID && j.Status != "RUNNING" {
					return j
				}
			}
		}
		t.Fatal("the job did not finish")
		return nil
	}

	plan := post("/api/plan", map[string]any{"collection_id": id, "media_kind": "CUSTOM", "target_gb": 1})
	wantWords(t, "the plan response", warningsOf(t, plan), "b.txt", "link")

	vol := app.Store.AddVolume(Volume{Label: "M", Kind: "HDD"})
	m := post("/api/mirror", map[string]any{"collection_id": id, "targets": []any{map[string]any{"dest_dir": t.TempDir(), "volume_id": vol.ID}}})
	j := finished(int(m["jobs"].([]any)[0].(map[string]any)["job_id"].(float64)))
	wantWords(t, "the mirror job result", warningsOf(t, j.Result), "b.txt", "link")
	wantWords(t, "the mirror job label", j.Label, "b.txt", "left out")

	vol = app.Store.AddVolume(Volume{Label: "I", Kind: "HDD"})
	b := post(fmt.Sprintf("/api/collections/%d/backup-changes", id), map[string]any{"volume_id": vol.ID, "mode": ModeMirror, "dest_dir": t.TempDir()})
	j = finished(int(b["job_id"].(float64)))
	wantWords(t, "the backup job result", warningsOf(t, j.Result), "b.txt", "link")
	message, _ := j.Result["message"].(string)
	wantWords(t, "the backup job message", message, "b.txt", "left out")
}

// The chosen folder may itself be a link: what is inside it is not behind one.
func TestLinks_ChosenFolderIsALink(t *testing.T) {
	t.Run("its target gone", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		chosen := filepath.Join(t.TempDir(), "photos")
		outside := replaceWithLink(t, chosen, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"})
		id := scanned(t, app, chosen)
		res, err := planAll(app, id)
		if err != nil {
			t.Fatal(err)
		}
		buildAll(t, app, res)
		if err := os.Rename(outside, outside+"-unplugged"); err != nil {
			t.Fatal(err)
		}
		if rep := rescanClean(t, app, id); rep.Counts["unknown"] != 2 {
			t.Errorf("counts=%v unread=%v", rep.Counts, rep.Unread)
		}
	})
	t.Run("the root of a drive", func(t *testing.T) {
		root := filepath.VolumeName(t.TempDir()) + string(os.PathSeparator)
		below := HostPathRules().key(filepath.ToSlash(root + "x/y.txt"))
		if k := unreadPathKey(root); !strings.HasPrefix(below, k+"/") {
			t.Errorf("an unread %q (key %q) does not cover %q", root, k, below)
		}
	})
	for _, when := range []string{"before the first scan", "after the scan"} {
		t.Run(when, func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			chosen := filepath.Join(t.TempDir(), "photos")
			files := map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n"}
			if when == "after the scan" {
				writeTree(t, chosen, files)
			} else {
				replaceWithLink(t, chosen, files)
			}
			coll := app.Store.AddCollection("Root")
			n, problems, err := app.ScanFolder(coll.ID, chosen, noProg)
			if err != nil || n != 2 || len(problems) != 0 {
				t.Fatalf("scan: n=%d problems=%+v err=%v", n, problems, err)
			}
			if when == "after the scan" {
				replaceWithLink(t, chosen, files)
			}
			if rep := rescanClean(t, app, coll.ID); len(rep.Unread) != 0 || rep.Counts["unknown"] != 0 {
				t.Errorf("rescan: unread=%v counts=%v", rep.Unread, rep.Counts)
			}
			res, err := planAll(app, coll.ID)
			if err != nil || warningsOf(t, res) != "" {
				t.Fatalf("plan: %v %q", err, warningsOf(t, res))
			}
			buildAll(t, app, res)
			vol := app.Store.AddVolume(Volume{Label: "A", Kind: "HDD"})
			m, err := app.MirrorToVolume(coll.ID, nil, t.TempDir(), vol.ID, 0, "", noProg)
			if err != nil || m.Mirrored != 2 || m.Failed != 0 {
				t.Fatalf("mirror: %+v %v", m, err)
			}
			vol = app.Store.AddVolume(Volume{Label: "B", Kind: "HDD"})
			b, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModeMirror, t.TempDir(), 0, "", noProg)
			if err != nil || b.Files != 2 || b.Failed != 0 {
				t.Fatalf("back up changes: %+v %v", b, err)
			}
		})
	}
}

func TestLinks_RescanSaysAnUnreadEntryIsALink(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	linkFolder(t, filepath.Join(src, "to-folder"), t.TempDir())
	id := scanned(t, app, src)
	rep := rescanClean(t, app, id)
	wantWords(t, "the report", strings.Join(rep.Unread, " "), "to-folder (a link, not followed)")
}

// A folder that becomes a link while a mirror runs is not followed.
func TestLinks_FolderSwappedDuringAMirrorIsNotFollowed(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n", "sub/b.txt": "bravo\n", "sub/c.txt": "charlie\n"})
	id := scanned(t, app, src)
	for _, mode := range []string{"mirror", "back up changes"} {
		vol := app.Store.AddVolume(Volume{Label: mode, Kind: "HDD"})
		dest, swapped := t.TempDir(), false
		onProgress := func(_ float64, msg string) {
			if !swapped && strings.Contains(msg, "sub/c.txt") {
				swapped = true
				replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n", "c.txt": "charlie\n"})
			}
		}
		var failed int
		if mode == "mirror" {
			r, err := app.MirrorToVolume(id, nil, dest, vol.ID, 0, "", onProgress)
			if err != nil {
				t.Fatal(err)
			}
			failed = r.Failed
		} else {
			r, err := app.BackupChanges(id, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", onProgress)
			if err != nil {
				t.Fatal(err)
			}
			failed = r.Failed
		}
		if _, err := os.Stat(filepath.Join(dest, "sub", "c.txt")); !swapped || failed != 1 || err == nil {
			t.Errorf("%s: swapped=%v failed=%d, c.txt on the drive: %v", mode, swapped, failed, err == nil)
		}
		// Put a real folder back for the next run.
		if err := os.Remove(filepath.Join(src, "sub")); err != nil {
			t.Fatal(err)
		}
		writeTree(t, src, map[string]string{"sub/b.txt": "bravo\n", "sub/c.txt": "charlie\n"})
	}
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
