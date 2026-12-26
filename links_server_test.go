//go:build !guionly

package main

// What the server's answers and jobs say about links.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
		raw, _ := json.Marshal(confirmDriveForTests("POST", path, body))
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

// The preview's answer carries the warning, and counts the file as left out
// rather than as needing no copy.
func TestLinks_PreviewAnswerNamesWhatIsLeftOut(t *testing.T) {
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"sub/b.txt": "bravo\n"})
	id := scanned(t, app, src)
	replaceWithLink(t, filepath.Join(src, "sub"), map[string]string{"b.txt": "bravo\n"})
	d, err := app.BackupDeltaPreview(id, nil, 0, BaseVolume, ModeMirror, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	answer := app.deltaAnswer(d, id, nil, "")
	wantWords(t, "the preview", warningsOf(t, answer), "b.txt", "left out")
	raw, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	wantWords(t, "the counts", string(raw), "1 left out as links")
	if strings.Contains(string(raw), "need no copy") {
		t.Errorf("counted as needing no copy: %s", raw)
	}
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
		raw, _ := json.Marshal(confirmDriveForTests("POST", path, body))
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
