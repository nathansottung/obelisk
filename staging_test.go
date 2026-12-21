//go:build !guionly

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stagingCall(t *testing.T, app *App, method, path string, body any) (int, map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	api(mux, app)
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(string(b))))
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// The real route tells a missing folder, a file and a folder apart. A missing folder is not
// "existing" because a parent of it is.
func TestPathInfo_OnlyAFolderExists(t *testing.T) {
	app := sessionTestApp(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path   string
		exists bool
	}{{dir, true}, {filepath.Join(dir, "gone", "deeper"), false}, {file, false}} {
		code, out := stagingCall(t, app, "GET", "/api/pathinfo?path="+c.path, nil)
		if code != 200 || out["exists"] != c.exists {
			t.Errorf("%s: %d exists=%v, want %v", c.path, code, out["exists"], c.exists)
		}
		if _, ok := out["free_bytes"]; !ok {
			t.Errorf("%s: no free_bytes", c.path)
		}
	}
}

func TestCheckStaging_ReadsWithoutCreating(t *testing.T) {
	app := sessionTestApp(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "f.txt")
	_ = os.WriteFile(file, []byte("x"), 0o600)
	cases := []struct {
		name, path, want string
	}{
		{"a real folder", dir, "exists"},
		{"a missing folder", filepath.Join(dir, "a", "b", "c"), "missing"},
		{"a file in the way", file, "file"},
		{"empty", "  ", "error"},
	}
	for _, c := range cases {
		code, out := stagingCall(t, app, "POST", "/api/staging/check", map[string]any{"path": c.path})
		if code != 200 || out["status"] != c.want {
			t.Errorf("%s: %d %v, want %s", c.name, code, out, c.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); err == nil {
		t.Error("checking created a folder")
	}
	_, out := stagingCall(t, app, "POST", "/api/staging/check", map[string]any{"path": filepath.Join(dir, "a", "b", "c")})
	if out["parents"] != float64(2) {
		t.Errorf("parents = %v, want 2", out["parents"])
	}
}

func TestCheckStaging_RefusedInsideASource(t *testing.T) {
	app := sessionTestApp(t)
	src := t.TempDir()
	coll := app.Store.AddCollection("Live")
	if app.Store.AddFolder(coll.ID, src) == nil {
		t.Fatal("cannot add a source")
	}
	for _, p := range []string{filepath.Join(src, "stage"), src} {
		_, out := stagingCall(t, app, "POST", "/api/staging/check", map[string]any{"path": p})
		if out["status"] != "refused" || out["reason"] == "" {
			t.Errorf("%s: %v, want refused with a reason", p, out)
		}
	}
}

func TestCheckStaging_DriveAway(t *testing.T) {
	app := sessionTestApp(t)
	old := stagingDeepest
	stagingDeepest = func(abs string) (string, []string, error) {
		return "", nil, errNoExistingParent
	}
	defer func() { stagingDeepest = old }()
	_, out := stagingCall(t, app, "POST", "/api/staging/check", map[string]any{"path": filepath.Join(t.TempDir(), "x")})
	if out["status"] != "away" || !strings.Contains(out["reason"].(string), "not available") {
		t.Errorf("away: %v", out)
	}
}
