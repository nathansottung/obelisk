//go:build !guionly

package main

// rc1_b4_test.go: a scan or rescan of an archive and the work that plans or copies
// its files do not run at the same time; a plan says how many of the archive's files
// it holds, and warns when the last scan of a folder did not finish.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type b4Rig struct {
	t   *testing.T
	app *App
	url string
}

func b4NewRig(t *testing.T, tools map[string]string) *b4Rig {
	t.Helper()
	app, _ := newTestApp(t, tools)
	mux := http.NewServeMux()
	api(mux, app)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return &b4Rig{t: t, app: app, url: ts.URL}
}

func (g *b4Rig) do(method, path string, body any) (int, []byte) {
	g.t.Helper()
	body = confirmDriveForTests(method, path, body)
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, g.url+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (g *b4Rig) obj(method, path string, body any) (int, map[string]any) {
	g.t.Helper()
	code, b := g.do(method, path, body)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return code, m
}

// ok is a request that must succeed.
func (g *b4Rig) ok(method, path string, body any) map[string]any {
	g.t.Helper()
	code, m := g.obj(method, path, body)
	if code != http.StatusOK {
		g.t.Fatalf("%s %s: %d %v", method, path, code, m)
	}
	return m
}

// finish waits for the job a response names to end, however it ends.
func (g *b4Rig) finish(m map[string]any) *Job {
	g.t.Helper()
	ids := []int{}
	if id, ok := m["job_id"].(float64); ok {
		ids = append(ids, int(id))
	}
	if jobs, ok := m["jobs"].([]any); ok {
		for _, j := range jobs {
			if id, ok := j.(map[string]any)["job_id"].(float64); ok {
				ids = append(ids, int(id))
			}
		}
	}
	if len(ids) == 0 {
		g.t.Fatalf("expected a job, got %v", m)
	}
	var last *Job
	for _, id := range ids {
		deadline := time.Now().Add(60 * time.Second)
		for {
			last = g.app.Store.Job(id)
			if last != nil && last.Status != "RUNNING" {
				break
			}
			if time.Now().After(deadline) {
				g.t.Fatalf("job %d did not end", id)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	return last
}

// b4Source makes a folder of n small files.
func b4Source(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	b4AddFiles(t, dir, "", n)
	return dir
}

func b4AddFiles(t *testing.T, dir, prefix string, n int) {
	t.Helper()
	files := map[string]string{}
	for i := range n {
		files[fmt.Sprintf("%sf%02d.txt", prefix, i)] = fmt.Sprintf("content %s %s %d\n", dir, prefix, i)
	}
	writeTree(t, dir, files)
}

// b4Archive is an archive whose folder of n files has been scanned.
func (g *b4Rig) archive(name string, n int) (int, string) {
	g.t.Helper()
	coll := g.app.Store.AddCollection(name)
	src := b4Source(g.t, n)
	j := g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", coll.ID), map[string]any{"path": src}))
	if j.Status != "COMPLETED" {
		g.t.Fatalf("first scan: %s %s", j.Status, j.Label)
	}
	return coll.ID, src
}

type b4Pause struct {
	entered chan struct{}
	open    func()
}

// b4PauseHashing holds every scan or rescan inside its hashing of a file under dir
// until open is called.
func b4PauseHashing(t *testing.T, dirs ...string) []b4Pause {
	t.Helper()
	pauses := make([]b4Pause, len(dirs))
	gates := make([]chan struct{}, len(dirs))
	for i := range dirs {
		entered, gate := make(chan struct{}), make(chan struct{})
		var onceIn, onceOut sync.Once
		gates[i] = gate
		pauses[i] = b4Pause{entered: entered, open: func() { onceOut.Do(func() { close(gate) }) }}
		dir := dirs[i]
		pauses[i].entered = entered
		signal := func() { onceIn.Do(func() { close(entered) }) }
		prev := scanFaultHook
		scanFaultHook = func(p string) string {
			if strings.HasPrefix(p, dir+string(filepath.Separator)) {
				signal()
				<-gate
			}
			if prev != nil {
				return prev(p)
			}
			return ""
		}
	}
	t.Cleanup(func() {
		for _, p := range pauses {
			p.open()
		}
		scanFaultHook = nil
	})
	return pauses
}

func b4Wait(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(30 * time.Second):
		t.Fatal("the job never reached the pause")
	}
}

// b4Refused asserts a busy refusal in the three-line shape.
func b4Refused(t *testing.T, code int, m map[string]any, what string) {
	t.Helper()
	if code != http.StatusConflict {
		t.Fatalf("status %d, want 409: %v", code, m)
	}
	if s, _ := m["what"].(string); !strings.Contains(s, what) {
		t.Fatalf("what = %q, want it to say %q: %v", m["what"], what, m)
	}
	for _, k := range []string{"why", "todo", "error"} {
		if s, _ := m[k].(string); s == "" {
			t.Fatalf("no %s line: %v", k, m)
		}
	}
}

func b4PlanBody(cid int) map[string]any {
	return map[string]any{"collection_id": cid, "media_kind": "CUSTOM", "target_gb": 1, "encrypted": false}
}

func TestB4_PackingIsRefusedWhileTheArchiveIsScanned(t *testing.T) {
	for _, kind := range []string{"scan", "reconcile"} {
		t.Run(kind, func(t *testing.T) {
			g := b4NewRig(t, nil)
			cid, src := g.archive("Photos", 3)
			// A package planned before, so there is something to build.
			planned := g.ok("POST", "/api/plan", b4PlanBody(cid))
			pkg := int(planned["chunks_created"].([]any)[0].(map[string]any)["id"].(float64))
			saved, err := g.app.Store.AddPlanErr(&Plan{Name: "move", ArchiveIDs: []int{cid}, TemplateID: g.app.Store.Templates()[0].ID})
			if err != nil {
				t.Fatal(err)
			}

			b4AddFiles(t, src, "new-", 4)
			pause := b4PauseHashing(t, src)[0]
			var running map[string]any
			if kind == "scan" {
				running = g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src})
			} else {
				running = g.ok("POST", fmt.Sprintf("/api/collections/%d/reconcile", cid), map[string]any{})
			}
			b4Wait(t, pause.entered)

			packages, volumes, jobs := len(g.app.Store.Chunks(cid)), len(g.app.Store.Volumes()), len(g.app.Store.Jobs())
			vol := map[string]any{"label": "Spare", "kind": "HDD"}
			dest, out := t.TempDir(), t.TempDir()
			for _, c := range []struct {
				name, method, path string
				body               any
			}{
				{"plan", "POST", "/api/plan", b4PlanBody(cid)},
				{"build", "POST", fmt.Sprintf("/api/chunks/%d/build", pkg), map[string]any{}},
				{"build by the package path", "POST", fmt.Sprintf("/api/packages/%d/build", pkg), map[string]any{}},
				{"mirror", "POST", "/api/mirror", map[string]any{"collection_id": cid, "targets": []any{map[string]any{"dest_dir": dest, "new_volume": vol}}}},
				{"back up changes", "POST", fmt.Sprintf("/api/collections/%d/backup-changes", cid), map[string]any{"new_volume": vol, "dest_dir": dest}},
				{"back up changes, by the archive path", "POST", fmt.Sprintf("/api/archives/%d/backup-changes", cid), map[string]any{"new_volume": vol, "dest_dir": dest}},
				{"back-up preview", "POST", fmt.Sprintf("/api/collections/%d/backup-delta", cid), map[string]any{}},
				{"saved plan compile", "POST", fmt.Sprintf("/api/plans/%d/compile", saved.ID), map[string]any{}},
				{"structure export", "GET", fmt.Sprintf("/api/collections/%d/structure-export", cid), nil},
				{"structure export to a folder", "POST", fmt.Sprintf("/api/collections/%d/structure-export-save", cid), map[string]any{"dir": out}},
			} {
				code, m := g.obj(c.method, c.path, c.body)
				if code != http.StatusConflict {
					t.Errorf("%s during a %s: status %d, want 409: %.300v", c.name, kind, code, m)
					continue
				}
				b4Refused(t, code, m, "being scanned")
			}
			if n := len(g.app.Store.Chunks(cid)); n != packages {
				t.Errorf("a refused request made packages: %d, was %d", n, packages)
			}
			if n := len(g.app.Store.Volumes()); n != volumes {
				t.Errorf("a refused request registered a volume: %d, was %d", n, volumes)
			}
			if n := len(g.app.Store.Jobs()); n != jobs {
				t.Errorf("a refused request started a job: %d, was %d", n, jobs)
			}

			pause.open()
			g.finish(running)
			res := g.ok("POST", "/api/plan", b4PlanBody(cid))
			if res["files_planned"] != float64(4) || res["files_total"] != float64(7) {
				t.Errorf("after the %s: %v of %v files, want 4 of 7", kind, res["files_planned"], res["files_total"])
			}
		})
	}
}

func TestB4_AnotherArchiveIsNotHeldByAScan(t *testing.T) {
	g := b4NewRig(t, nil)
	a, srcA := g.archive("A", 3)
	b, srcB := g.archive("B", 2)
	pause := b4PauseHashing(t, srcA)[0]
	running := g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", a), map[string]any{"path": srcA})
	b4Wait(t, pause.entered)

	g.ok("POST", "/api/plan", b4PlanBody(b))
	g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", b), map[string]any{"path": srcB}))
	code, m := g.obj("POST", "/api/plan", b4PlanBody(a))
	b4Refused(t, code, m, "being scanned")

	pause.open()
	g.finish(running)
}

func TestB4_AScanStartedTwiceHoldsUntilBothEnd(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, first := g.archive("Photos", 3)
	second := b4Source(t, 2)
	pauses := b4PauseHashing(t, first, second)
	one := g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": first})
	two := g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": second})
	b4Wait(t, pauses[0].entered)
	b4Wait(t, pauses[1].entered)

	pauses[0].open()
	g.finish(one)
	code, m := g.obj("POST", "/api/plan", b4PlanBody(cid))
	b4Refused(t, code, m, "being scanned")

	pauses[1].open()
	g.finish(two)
	g.ok("POST", "/api/plan", b4PlanBody(cid))
}

func TestB4_AFailedScanOrRescanLetsGo(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, _ := g.archive("Photos", 3)
	j := g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": filepath.Join(t.TempDir(), "gone")}))
	if j.Status != "FAILED" {
		t.Fatalf("scan of a missing folder: %s", j.Status)
	}
	g.ok("POST", "/api/plan", b4PlanBody(cid))

	empty := g.app.Store.AddCollection("Empty")
	j = g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/reconcile", empty.ID), map[string]any{}))
	if j.Status != "FAILED" {
		t.Fatalf("rescan of an archive with no folders: %s", j.Status)
	}
	// Planning is refused only because it has no files, not because it is held.
	if code, m := g.obj("POST", "/api/plan", b4PlanBody(empty.ID)); code != http.StatusBadRequest {
		t.Fatalf("after a failed rescan: %d %v", code, m)
	}
}

// b4ScansRefused asserts a scan and a rescan of the archive are both refused.
func (g *b4Rig) scansRefused(cid int, src string) {
	g.t.Helper()
	code, m := g.obj("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src})
	if code != http.StatusConflict {
		g.t.Errorf("a scan was accepted: %d %v", code, m)
		g.finish(m)
	} else {
		b4Refused(g.t, code, m, "planned or copied")
	}
	code, m = g.obj("POST", fmt.Sprintf("/api/collections/%d/reconcile", cid), map[string]any{})
	if code != http.StatusConflict {
		g.t.Errorf("a rescan was accepted: %d %v", code, m)
		g.finish(m)
	} else {
		b4Refused(g.t, code, m, "planned or copied")
	}
}

func TestB4_ScanIsRefusedWhileTheArchiveIsCopied(t *testing.T) {
	for _, kind := range []string{"mirror", "back up changes"} {
		t.Run(kind, func(t *testing.T) {
			g := b4NewRig(t, nil)
			cid, src := g.archive("Photos", 3)
			other, otherSrc := g.archive("Other", 1)

			entered, gate := make(chan struct{}), make(chan struct{})
			var once sync.Once
			open := sync.OnceFunc(func() { close(gate) })
			destBeforeReserve = func() {
				once.Do(func() { close(entered) })
				<-gate
			}
			t.Cleanup(func() { open(); destBeforeReserve = nil })

			dest, vol := t.TempDir(), map[string]any{"label": "Spare", "kind": "HDD"}
			var running map[string]any
			if kind == "mirror" {
				running = g.ok("POST", "/api/mirror", map[string]any{"collection_id": cid, "targets": []any{map[string]any{"dest_dir": dest, "new_volume": vol}}})
			} else {
				running = g.ok("POST", fmt.Sprintf("/api/collections/%d/backup-changes", cid), map[string]any{"new_volume": vol, "dest_dir": dest})
			}
			b4Wait(t, entered)

			g.scansRefused(cid, src)
			// Planning the same archive, and scanning another, are still allowed.
			g.ok("POST", "/api/plan", b4PlanBody(cid))
			g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", other), map[string]any{"path": otherSrc}))

			open()
			if j := g.finish(running); j.Status != "COMPLETED" {
				t.Fatalf("%s: %s %s", kind, j.Status, j.Label)
			}
			g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src}))
		})
	}
}

func TestB4_ScanIsRefusedWhileAPackageIsBuiltAndAnotherBuildIsNot(t *testing.T) {
	g := b4NewRig(t, nativeTools(t))
	cid, src := g.archive("Photos", 3)
	first := g.ok("POST", "/api/plan", b4PlanBody(cid))
	b4AddFiles(t, src, "new-", 2)
	g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src}))
	second := g.ok("POST", "/api/plan", b4PlanBody(cid))
	id := func(m map[string]any) int {
		return int(m["chunks_created"].([]any)[0].(map[string]any)["id"].(float64))
	}

	entered, gate := make(chan struct{}), make(chan struct{})
	var once sync.Once
	open := sync.OnceFunc(func() { close(gate) })
	prev := buildAfterTarHook
	buildAfterTarHook = func(string) {
		held := false
		once.Do(func() { held = true; close(entered) })
		if held {
			<-gate
		}
	}
	t.Cleanup(func() { open(); buildAfterTarHook = prev })

	running := g.ok("POST", fmt.Sprintf("/api/chunks/%d/build", id(first)), map[string]any{})
	b4Wait(t, entered)
	g.scansRefused(cid, src)
	if j := g.finish(g.ok("POST", fmt.Sprintf("/api/chunks/%d/build", id(second)), map[string]any{})); j.Status != "COMPLETED" {
		t.Fatalf("second build in the archive: %s %s", j.Status, j.Label)
	}
	g.scansRefused(cid, src) // the first build still holds the archive

	open()
	if j := g.finish(running); j.Status != "COMPLETED" {
		t.Fatalf("first build: %s %s", j.Status, j.Label)
	}
	g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src}))
}

// b4Warnings is the warnings of a response, joined.
func b4Warnings(m map[string]any) string {
	list, _ := m["warnings"].([]any)
	var out []string
	for _, w := range list {
		out = append(out, fmt.Sprint(w))
	}
	return strings.Join(out, "\n")
}

func TestB4_AnUnfinishedScanIsWarnedAbout(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 3)
	other, _ := g.archive("Other", 1)
	warned := func(id int) string {
		t.Helper()
		return b4Warnings(g.ok("POST", "/api/plan", b4PlanBody(id)))
	}
	if w := warned(cid); w != "" {
		t.Fatalf("warned after a finished scan: %s", w)
	}

	// The folder is away: its scan fails.
	away := src + "-away"
	if err := os.Rename(src, away); err != nil {
		t.Fatal(err)
	}
	if j := g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src})); j.Status != "FAILED" {
		t.Fatalf("scan: %s", j.Status)
	}
	if err := os.Rename(away, src); err != nil {
		t.Fatal(err)
	}
	if w := warned(cid); !strings.Contains(w, "did not finish") || !strings.Contains(w, src) {
		t.Fatalf("after a failed scan: %q", w)
	}
	if w := warned(other); w != "" {
		t.Fatalf("another archive was warned: %s", w)
	}
	if w := b4Warnings(g.ok("POST", fmt.Sprintf("/api/collections/%d/backup-delta", cid), map[string]any{})); !strings.Contains(w, "did not finish") {
		t.Fatalf("back-up preview after a failed scan: %q", w)
	}
	j := g.finish(g.ok("POST", "/api/mirror", map[string]any{"collection_id": cid,
		"targets": []any{map[string]any{"dest_dir": t.TempDir(), "new_volume": map[string]any{"label": "M", "kind": "HDD"}}}}))
	if w := fmt.Sprint(j.Result["warnings"]); !strings.Contains(w, "did not finish") {
		t.Fatalf("mirror result after a failed scan: %v", j.Result)
	}

	// A finished scan of that folder clears it.
	g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src}))
	if w := warned(cid); w != "" {
		t.Fatalf("still warned after a finished scan: %s", w)
	}

	// A scan of a folder that never became a source says nothing about the archive.
	g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": filepath.Join(t.TempDir(), "typo")}))
	if w := warned(cid); w != "" {
		t.Fatalf("warned for a folder that is not the archive's: %s", w)
	}
}

// Jobs the app closed on are read back as INTERRUPTED. Records from before this
// name their folder or archive only in the label.
func TestB4_AnInterruptedScanOrRescanIsWarnedAbout(t *testing.T) {
	for _, c := range []struct{ kind, label string }{
		{"scan", "Scan {folder}"},
		{"scan", "Scan {folder} — hashing source files"},
		{"reconcile", "Rescan & compare Photos"},
	} {
		t.Run(c.label, func(t *testing.T) {
			g := b4NewRig(t, nil)
			cid, src := g.archive("Photos", 3)
			j, err := g.app.Store.NewJob(c.kind, strings.ReplaceAll(c.label, "{folder}", src))
			if err != nil {
				t.Fatal(err)
			}
			if err := g.app.Store.SetJob(j.ID, -1, "", "INTERRUPTED"); err != nil {
				t.Fatal(err)
			}
			if w := b4Warnings(g.ok("POST", "/api/plan", b4PlanBody(cid))); !strings.Contains(w, "did not finish") {
				t.Fatalf("after an interrupted %s: %q", c.kind, w)
			}
			// A whole rescan that finishes clears it.
			g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/reconcile", cid), map[string]any{}))
			if w := b4Warnings(g.ok("POST", "/api/plan", b4PlanBody(cid))); w != "" {
				t.Fatalf("still warned after a finished rescan: %s", w)
			}
		})
	}
}

// A running scan's job says what it scans.
func TestB4_ARunningScanRecordsItsArchiveAndFolder(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 3)
	pause := b4PauseHashing(t, src)[0]
	running := g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src})
	b4Wait(t, pause.entered)
	j := g.app.Store.Job(int(running["job_id"].(float64)))
	if fmt.Sprint(j.Result["scanned_archive_id"]) != fmt.Sprint(cid) || j.Result["scanned_folder"] != src {
		t.Errorf("running scan records %v", j.Result)
	}
	pause.open()
	g.finish(running)
}

func TestB4_EveryPlanSaysHowManyFilesItHolds(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 3)
	check := func(name string, m map[string]any, planned, total, already, outside int) {
		t.Helper()
		for k, want := range map[string]int{"files_planned": planned, "files_total": total,
			"files_already_packaged": already, "files_outside_scope": outside} {
			if m[k] != float64(want) {
				t.Errorf("%s: %s = %v, want %d", name, k, m[k], want)
			}
		}
		if text, _ := m["files_text"].(string); !strings.Contains(text, fmt.Sprintf("%d of %d files", planned, total)) {
			t.Errorf("%s: files_text = %q", name, text)
		}
	}
	check("first plan", g.ok("POST", "/api/plan", b4PlanBody(cid)), 3, 3, 0, 0)

	b4AddFiles(t, src, "sub/", 2)
	b4AddFiles(t, src, "other/", 4)
	g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src}))
	body := b4PlanBody(cid)
	body["scope_prefix"] = filepath.ToSlash(filepath.Join(src, "sub"))
	check("scoped plan", g.ok("POST", "/api/plan", body), 2, 9, 0, 7)
	check("next plan", g.ok("POST", "/api/plan", b4PlanBody(cid)), 4, 9, 5, 0)
	check("nothing left", g.ok("POST", "/api/plan", b4PlanBody(cid)), 0, 9, 9, 0)

	preview := g.ok("POST", fmt.Sprintf("/api/collections/%d/backup-delta", cid), map[string]any{"scope_prefix": body["scope_prefix"]})
	if preview["files_total"] != float64(9) || preview["files"] != float64(2) || preview["files_outside_scope"] != float64(7) {
		t.Errorf("back-up preview: %v", preview)
	}
	j := g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/backup-changes", cid), map[string]any{
		"new_volume": map[string]any{"label": "Spare", "kind": "HDD"}, "dest_dir": t.TempDir(), "scope_prefix": body["scope_prefix"]}))
	if fmt.Sprint(j.Result["files_total"]) != "9" || fmt.Sprint(j.Result["files_planned"]) != "2" {
		t.Errorf("back-up result: %v", j.Result)
	}

	// A saved plan places files that a scanned drive holds: here, none.
	saved, err := g.app.Store.AddPlanErr(&Plan{Name: "move", ArchiveIDs: []int{cid}, TemplateID: g.app.Store.Templates()[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]map[string]any{
		"saved plan":         g.ok("GET", fmt.Sprintf("/api/plans/%d", saved.ID), nil),
		"saved plan compile": g.ok("POST", fmt.Sprintf("/api/plans/%d/compile", saved.ID), map[string]any{}),
	} {
		if m["files_planned"] != float64(0) || m["files_total"] != float64(9) {
			t.Errorf("%s: %v of %v", name, m["files_planned"], m["files_total"])
		}
	}
}

// The hold a job runs under ends when its work panics, and when no job could be
// recorded to run it.
func TestB4_TheHoldEndsOnPanicAndWhenNoJobStarts(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 3)

	release, ok := g.app.Store.holdArchives(archiveScanning, []int{cid})
	if !ok {
		t.Fatal("could not hold")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("no panic")
			}
		}()
		_, _ = working(release, func(func(float64, string)) (map[string]any, error) { panic("scan") })(nil)
	}()
	if g.app.Store.archiveHeld(archiveScanning, cid) {
		t.Fatal("still held after a panic")
	}
	g.ok("POST", "/api/plan", b4PlanBody(cid))

	g.app.Store.failSaveJobs = func() error { return errors.New("the board cannot be written (injected)") }
	code, m := g.obj("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src})
	g.app.Store.failSaveJobs = nil
	if code != http.StatusServiceUnavailable {
		t.Fatalf("scan with no job board: %d %v", code, m)
	}
	if g.app.Store.archiveHeld(archiveScanning, cid) {
		t.Fatal("still held after a job that never started")
	}
}

// b4FailReading makes reading the named files under dir fail, for scans and rescans
// started while it is set.
func b4FailReading(t *testing.T, dir, kind string, names ...string) (restore func()) {
	t.Helper()
	fail := map[string]bool{}
	for _, n := range names {
		fail[filepath.Join(dir, filepath.FromSlash(n))] = true
	}
	scanFaultHook = func(p string) string {
		if fail[p] {
			return kind
		}
		return ""
	}
	t.Cleanup(func() { scanFaultHook = nil })
	return func() { scanFaultHook = nil }
}

// scanned runs a scan of src to its end.
func (g *b4Rig) scanned(cid int, src string) {
	g.t.Helper()
	if j := g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src})); j.Status != "COMPLETED" {
		g.t.Fatalf("scan: %s %s", j.Status, j.Label)
	}
}

// rescanned runs a rescan to its end, of the whole archive when scope is "".
func (g *b4Rig) rescanned(cid int, scope string) {
	g.t.Helper()
	body := map[string]any{}
	if scope != "" {
		body["scope_prefix"] = filepath.ToSlash(scope)
	}
	if j := g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/reconcile", cid), body)); j.Status != "COMPLETED" {
		g.t.Fatalf("rescan: %s %s", j.Status, j.Label)
	}
}

func (g *b4Rig) warnings(cid int) string {
	g.t.Helper()
	return b4Warnings(g.ok("POST", "/api/plan", b4PlanBody(cid)))
}

func TestB4_ARescanThatCouldNotReadTheFolderClearsNothing(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 3)
	b4AddFiles(t, src, "new-", 10)
	j, err := g.app.Store.NewJob("scan", "Scan "+src)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.app.Store.SetJob(j.ID, -1, "", "INTERRUPTED"); err != nil {
		t.Fatal(err)
	}
	away := src + "-away"
	if err := os.Rename(src, away); err != nil {
		t.Fatal(err)
	}
	g.rescanned(cid, "")
	if w := g.warnings(cid); !strings.Contains(w, "did not finish") || !strings.Contains(w, src) {
		t.Fatalf("after a rescan with the folder away: %q", w)
	}
	if err := os.Rename(away, src); err != nil {
		t.Fatal(err)
	}
	g.rescanned(cid, "")
	if w := g.warnings(cid); w != "" {
		t.Fatalf("still warned after a clean rescan: %s", w)
	}
}

func TestB4_FilesThatCouldNotBeReadAreWarnedAbout(t *testing.T) {
	for _, by := range []string{"scan", "rescan"} {
		t.Run(by, func(t *testing.T) {
			g := b4NewRig(t, nil)
			cid, src := g.archive("Photos", 1)
			b4AddFiles(t, src, "new-", 3)
			read := func() {
				if by == "scan" {
					g.scanned(cid, src)
				} else {
					g.rescanned(cid, "")
				}
			}
			warned := func(want string) {
				t.Helper()
				w := g.warnings(cid)
				if want == "" && w != "" {
					t.Fatalf("warned: %s", w)
				}
				if !strings.Contains(w, want) || (want != "" && !strings.Contains(w, src)) {
					t.Fatalf("warnings = %q, want %q", w, want)
				}
			}
			restore := b4FailReading(t, src, "hash", "new-f00.txt", "new-f01.txt", "new-f02.txt")
			read()
			warned("3 files could not be read")
			restore()

			restore = b4FailReading(t, src, "stat", "new-f00.txt")
			read() // itself incomplete: it does not clear
			warned("1 file could not be read")
			restore()

			read()
			warned("")

			// The other kind of read clears it too.
			restore = b4FailReading(t, src, "hash", "new-f00.txt")
			read()
			restore()
			if by == "scan" {
				g.rescanned(cid, "")
			} else {
				g.scanned(cid, src)
			}
			warned("")
		})
	}
}

// A link the scan cannot catalog would be there at every scan: no warning.
func TestB4_AnUnsupportedEntryIsNotWarnedAbout(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 2)
	mustDirLink(t, filepath.Join(src, "link"), b4Source(t, 1))
	j := g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src}))
	problems, _ := j.Result["problems"].([]ScanProblem)
	if len(problems) != 1 || problems[0].Kind != "unsupported" {
		t.Skipf("this system does not report a folder link as unsupported: %v", problems)
	}
	if w := g.warnings(cid); w != "" {
		t.Fatalf("after a scan: %s", w)
	}
	g.rescanned(cid, "")
	if w := g.warnings(cid); w != "" {
		t.Fatalf("after a rescan: %s", w)
	}
}

func TestB4_CountsSayTheyAreOfFilesOnRecord(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, _ := g.archive("Photos", 3)
	saved, err := g.app.Store.AddPlanErr(&Plan{Name: "move", ArchiveIDs: []int{cid}, TemplateID: g.app.Store.Templates()[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	text := func(m map[string]any) string { s, _ := m["files_text"].(string); return s }
	preview := g.ok("POST", fmt.Sprintf("/api/collections/%d/backup-delta", cid), map[string]any{})
	plan := g.ok("POST", "/api/plan", b4PlanBody(cid))
	again := g.ok("POST", "/api/plan", b4PlanBody(cid))
	view := g.ok("GET", fmt.Sprintf("/api/plans/%d", saved.ID), nil)
	run := g.finish(g.ok("POST", fmt.Sprintf("/api/collections/%d/backup-changes", cid), map[string]any{
		"new_volume": map[string]any{"label": "Spare", "kind": "HDD"}, "dest_dir": t.TempDir()}))
	for name, s := range map[string]string{"plan": text(plan), "preview": text(preview), "saved plan": text(view),
		"run": fmt.Sprint(run.Result["files_text"])} {
		if !strings.Contains(s, "files on record") {
			t.Errorf("%s: %q does not say the total is files on record", name, s)
		}
	}
	// A package that was only planned is not one that exists.
	if s := text(again); !strings.Contains(s, "3 already in a planned or built package") {
		t.Errorf("second plan: %q", s)
	}
}

// b4Restart closes the catalog with a job paused, as when the app closes, opens it
// again, and lets the old job end against the closed catalog.
func (g *b4Rig) b4Restart(open func(), running map[string]any) *b4Rig {
	g.t.Helper()
	dir := g.app.DataDir
	if err := g.app.Store.Close(); err != nil {
		g.t.Fatal(err)
	}
	store, err := openTestStore(g.t, dir)
	if err != nil {
		g.t.Fatalf("reopen: %v", err)
	}
	open()
	g.finish(running)
	scanFaultHook = nil
	app := initializedTestApp(g.t, &App{DataDir: dir, Store: store})
	mux := http.NewServeMux()
	api(mux, app)
	ts := httptest.NewServer(mux)
	g.t.Cleanup(ts.Close)
	return &b4Rig{t: g.t, app: app, url: ts.URL}
}

func TestB4_AScanTheAppClosedOnIsWarnedAboutAfterARestart(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 3)
	pause := b4PauseHashing(t, src)[0]
	running := g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src})
	b4Wait(t, pause.entered)
	g = g.b4Restart(pause.open, running)

	j := g.app.Store.Job(int(running["job_id"].(float64)))
	if j.Status != "INTERRUPTED" || fmt.Sprint(j.Result["scanned_archive_id"]) != fmt.Sprint(cid) {
		t.Fatalf("job after restart: %s %v", j.Status, j.Result)
	}
	if w := g.warnings(cid); !strings.Contains(w, "did not finish") || !strings.Contains(w, src) {
		t.Fatalf("after a restart: %q", w)
	}
}

func TestB4_AnInterruptedRescanOfASubfolderKeepsToIt(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 1)
	b4AddFiles(t, src, "sub/", 2)
	b4AddFiles(t, src, "other/", 2)
	g.scanned(cid, src)
	second := b4Source(t, 2)
	g.scanned(cid, second)
	sub := filepath.Join(src, "sub")

	pause := b4PauseHashing(t, sub)[0]
	running := g.ok("POST", fmt.Sprintf("/api/collections/%d/reconcile", cid), map[string]any{"scope_prefix": filepath.ToSlash(sub)})
	b4Wait(t, pause.entered)
	g = g.b4Restart(pause.open, running)

	warned := func() {
		t.Helper()
		w := g.warnings(cid)
		if !strings.Contains(w, "did not finish") || !strings.Contains(filepath.ToSlash(w), filepath.ToSlash(sub)) {
			t.Fatalf("want a warning about %s: %q", sub, w)
		}
		if strings.Contains(w, "more folder") || strings.Contains(w, second) {
			t.Fatalf("an unrelated folder is flagged: %q", w)
		}
	}
	warned()
	g.rescanned(cid, filepath.Join(src, "other")) // elsewhere: it clears nothing
	warned()
	g.rescanned(cid, sub) // the same scope
	if w := g.warnings(cid); w != "" {
		t.Fatalf("still warned after the same rescan finished: %s", w)
	}
}

func TestB4_ARescanOfPartClearsOnlyThatPart(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 1)
	b4AddFiles(t, src, "a/b/", 2)
	g.scanned(cid, src)
	a, b := filepath.Join(src, "a"), filepath.Join(src, "a", "b")

	restore := b4FailReading(t, src, "hash", "a/b/f00.txt")
	g.rescanned(cid, a)
	restore()
	if w := g.warnings(cid); !strings.Contains(w, "1 file could not be read") {
		t.Fatalf("after an incomplete rescan of a part: %q", w)
	}
	g.rescanned(cid, b) // narrower than what was incomplete
	if w := g.warnings(cid); !strings.Contains(w, "could not be read") {
		t.Fatalf("a narrower rescan cleared it: %q", w)
	}
	g.rescanned(cid, src) // wider
	if w := g.warnings(cid); w != "" {
		t.Fatalf("still warned after a wider rescan: %s", w)
	}
}

// b4Watch runs seen when the response body is sent.
type b4Watch struct {
	*httptest.ResponseRecorder
	seen func()
}

func (w b4Watch) Write(b []byte) (int, error) {
	w.seen()
	return w.ResponseRecorder.Write(b)
}

func TestB4_TheExportLetsGoBeforeItIsSent(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, _ := g.archive("Photos", 3)
	mux := http.NewServeMux()
	api(mux, g.app)
	held, sent := false, false
	w := b4Watch{httptest.NewRecorder(), func() {
		sent = true
		held = held || g.app.Store.archiveHeld(archivePacking, cid)
	}}
	mux.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/api/collections/%d/structure-export", cid), nil))
	if w.Code != http.StatusOK || !sent {
		t.Fatalf("export: %d", w.Code)
	}
	if held {
		t.Error("the archive is still held while the export is sent")
	}
}

// The refusal of a scan does not say a job holds the archive when a preview or an
// export may.
func TestB4_TheScanRefusalCoversRequestsThatAreNotJobs(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 1)
	release, ok := g.app.Store.holdArchives(archivePacking, []int{cid})
	if !ok {
		t.Fatal("could not hold")
	}
	defer release()
	code, m := g.obj("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src})
	b4Refused(t, code, m, "planned or copied")
	if s := fmt.Sprint(m["what"]); !strings.Contains(s, "export") {
		t.Errorf("what = %q", s)
	}
	if s := fmt.Sprint(m["todo"]); strings.Contains(s, "job") {
		t.Errorf("todo = %q", s)
	}
}

func TestB4_ASavedPlanHoldsTheArchivesItCompiles(t *testing.T) {
	g := b4NewRig(t, nil)
	a, _ := g.archive("A", 1)
	b, srcB := g.archive("B", 1)
	saved, err := g.app.Store.AddPlanErr(&Plan{Name: "move", ArchiveIDs: []int{a}, TemplateID: g.app.Store.Templates()[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	pause := b4PauseHashing(t, srcB)[0]
	running := g.ok("POST", fmt.Sprintf("/api/collections/%d/scan", b), map[string]any{"path": srcB})
	b4Wait(t, pause.entered)

	// The plan's archives change between the read and the hold.
	// Changed in the store, not over HTTP: the seam runs on the server's goroutine,
	// where a test cannot be stopped.
	var once sync.Once
	savedPlanBeforeHold = func() {
		once.Do(func() {
			p := g.app.Store.Plan(saved.ID)
			p.ArchiveIDs = []int{b}
			if err := g.app.Store.ChangePlan(p, PlanChange{ClearMapping: true}); err != nil {
				t.Error(err)
			}
		})
	}
	t.Cleanup(func() { savedPlanBeforeHold = nil })
	code, m := g.obj("POST", fmt.Sprintf("/api/plans/%d/compile", saved.ID), map[string]any{})
	b4Refused(t, code, m, "being scanned")
	if p := g.app.Store.Plan(saved.ID); p.Status == PlanCompiled {
		t.Error("the plan was compiled while its archive was scanned")
	}
	pause.open()
	g.finish(running)
}

// b4VolumeRoot is the root of the volume the test runs on.
func b4VolumeRoot(t *testing.T) string {
	return filepath.VolumeName(t.TempDir()) + string(filepath.Separator)
}

func TestB4_SystemFoldersAtAVolumeRootAreNotCounted(t *testing.T) {
	var names []string
	switch runtime.GOOS {
	case "windows":
		names = []string{"System Volume Information", "system volume information", "$RECYCLE.BIN", "$Recycle.Bin"}
	case "linux":
		names = []string{"lost+found"}
	default:
		t.Skip("no system folder is left out on this system")
	}
	root, plain := b4VolumeRoot(t), t.TempDir()
	count := func(folder, path, kind string) int {
		u := unreadFolders{}
		u.add(1, folder, path, kind)
		return u["1"].N
	}
	for _, name := range names {
		for _, kind := range []string{"walk", "stat", "hash"} {
			if n := count(root, filepath.Join(root, name), kind); n != 0 {
				t.Errorf("%s at the volume root (%s) is counted", name, kind)
			}
			if n := count(root, filepath.Join(root, name, "S-1", "x"), kind); n != 0 {
				t.Errorf("a file under %s at the volume root (%s) is counted", name, kind)
			}
			// A folder of the person's own by that name counts.
			if n := count(plain, filepath.Join(plain, name), kind); n != 1 {
				t.Errorf("a folder named %s below the root (%s) is not counted", name, kind)
			}
		}
	}
	if n := count(root, filepath.Join(root, "Photos"), "walk"); n != 1 {
		t.Error("an ordinary folder at the volume root is not counted")
	}
}

func TestB4_AFolderNamedLikeASystemFolderStillWarns(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 1)
	b4AddFiles(t, src, "System Volume Information/", 1)
	restore := b4FailReading(t, src, "hash", "System Volume Information/f00.txt")
	g.scanned(cid, src)
	restore()
	if w := g.warnings(cid); !strings.Contains(w, "1 file could not be read") {
		t.Fatalf("warnings = %q", w)
	}
}

func TestB4_ADeadLinkIsNotWarnedAbout(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 2)
	target := filepath.Join(t.TempDir(), "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	mustDirLink(t, filepath.Join(src, "link"), target)
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	g.scanned(cid, src)
	if w := g.warnings(cid); w != "" {
		t.Fatalf("after a scan: %s", w)
	}
	g.rescanned(cid, "")
	if w := g.warnings(cid); w != "" {
		t.Fatalf("after a rescan: %s", w)
	}
}

// A file that goes away between being listed and being read is not a dead link.
func TestB4_AFileThatGoesAwayDuringAScanIsWarnedAbout(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 2)
	gone := filepath.Join(src, "f01.txt")
	scanFaultHook = func(p string) string {
		if p == gone {
			_ = os.Remove(p)
		}
		return ""
	}
	t.Cleanup(func() { scanFaultHook = nil })
	g.scanned(cid, src)
	scanFaultHook = nil
	if w := g.warnings(cid); !strings.Contains(w, "1 file could not be read") {
		t.Fatalf("warnings = %q", w)
	}
}

func TestB4_TheUnreadWarningNamesAnExample(t *testing.T) {
	for _, by := range []string{"scan", "rescan"} {
		t.Run(by, func(t *testing.T) {
			g := b4NewRig(t, nil)
			cid, src := g.archive("Photos", 2)
			restore := b4FailReading(t, src, "hash", "f01.txt")
			if by == "scan" {
				g.scanned(cid, src)
			} else {
				g.rescanned(cid, "")
			}
			restore()
			if w := g.warnings(cid); !strings.Contains(w, filepath.Join(src, "f01.txt")) {
				t.Fatalf("warnings = %q", w)
			}
		})
	}
}

func TestB4_AnEmptyFolderInTheSourcesPlaceClearsNothing(t *testing.T) {
	for _, by := range []string{"scan", "rescan"} {
		t.Run(by, func(t *testing.T) {
			g := b4NewRig(t, nil)
			cid, src := g.archive("Photos", 3)
			read := func() {
				if by == "scan" {
					g.scanned(cid, src)
				} else {
					g.rescanned(cid, "")
				}
			}
			away := src + "-away"
			if err := os.Rename(src, away); err != nil {
				t.Fatal(err)
			}
			g.rescanned(cid, "") // the folder is not there: a warning
			if err := os.Mkdir(src, 0o755); err != nil {
				t.Fatal(err)
			}
			read()
			w := g.warnings(cid)
			if !strings.Contains(w, "No files were found in "+src) || !strings.Contains(w, "on purpose") {
				t.Fatalf("after reading an empty folder: %q", w)
			}
			// What the warning says clears it: a later read that finds a file.
			b4AddFiles(t, src, "later-", 1)
			read()
			if w := g.warnings(cid); w != "" {
				t.Fatalf("still warned after a file was found: %s", w)
			}
		})
	}
}

// An empty folder with no earlier warning gets none: Rescan & compare already
// lists its files as missing.
func TestB4_AnEmptiedFolderWithNoEarlierWarningIsNotWarnedAbout(t *testing.T) {
	g := b4NewRig(t, nil)
	cid, src := g.archive("Photos", 2)
	for _, name := range []string{"f00.txt", "f01.txt"} {
		if err := os.Remove(filepath.Join(src, name)); err != nil {
			t.Fatal(err)
		}
	}
	g.rescanned(cid, "")
	if w := g.warnings(cid); w != "" {
		t.Fatalf("warnings = %q", w)
	}
}
