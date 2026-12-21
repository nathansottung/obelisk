//go:build !guionly

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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

func stagingCreate(t *testing.T, app *App, path, folder string, confirm bool) (int, map[string]any) {
	return stagingCall(t, app, "POST", "/api/staging/create", map[string]any{"path": path, "folder": folder, "confirm": confirm})
}

func TestCreateStaging_OnlyAfterTheClickAndOnlyEmptyFolders(t *testing.T) {
	app := sessionTestApp(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "a", "b", "stage")
	// not confirmed: nothing is made
	if code, _ := stagingCreate(t, app, target, target, false); code != 400 {
		t.Errorf("unconfirmed create answered %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); err == nil {
		t.Fatal("an unconfirmed request made a folder")
	}
	// a confirmation shown for another place does not create this one
	if code, _ := stagingCreate(t, app, target, filepath.Join(dir, "other"), true); code != 400 {
		t.Errorf("a confirmation for another folder answered %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); err == nil {
		t.Fatal("a mismatched confirmation made a folder")
	}
	code, out := stagingCreate(t, app, target, target, true)
	if code != 200 || out["status"] != "exists" || out["made"] != float64(3) {
		t.Fatalf("create: %d %v", code, out)
	}
	ents, err := os.ReadDir(target)
	if err != nil || len(ents) != 0 {
		t.Errorf("the new folder is not empty: %v %v", ents, err)
	}
	// an existing folder is left alone: nothing is changed, emptied or taken over
	keep := filepath.Join(target, "keep.txt")
	_ = os.WriteFile(keep, []byte("mine"), 0o600)
	code, out = stagingCreate(t, app, target, target, true)
	if code != 200 || out["made"] != float64(0) {
		t.Errorf("existing folder: %d %v", code, out)
	}
	if b, _ := os.ReadFile(keep); string(b) != "mine" {
		t.Error("an existing folder's contents changed")
	}
}

func TestCreateStaging_Refusals(t *testing.T) {
	app := sessionTestApp(t)
	dir := t.TempDir()
	// a file in the way
	file := filepath.Join(dir, "f.txt")
	_ = os.WriteFile(file, []byte("x"), 0o600)
	if code, out := stagingCreate(t, app, file, file, true); code != 400 || !strings.Contains(out["error"].(string), "is a file") {
		t.Errorf("file: %d %v", code, out)
	}
	if b, _ := os.ReadFile(file); string(b) != "x" {
		t.Error("the file was changed")
	}
	under := filepath.Join(file, "sub")
	if code, _ := stagingCreate(t, app, under, under, true); code != 400 {
		t.Errorf("below a file: %d", code)
	}
	// inside a source folder
	src := filepath.Join(dir, "src")
	_ = os.Mkdir(src, 0o755)
	coll := app.Store.AddCollection("Live")
	app.Store.AddFolder(coll.ID, src)
	in := filepath.Join(src, "stage")
	if code, out := stagingCreate(t, app, in, in, true); code != 400 || out["error"] == "" {
		t.Errorf("inside a source: %d %v", code, out)
	}
	if _, err := os.Stat(in); err == nil {
		t.Error("a folder was made inside a source")
	}
	// the drive is away: said so, and no folder is attempted
	old, oldMk := stagingDeepest, bootstrapMkdir
	tried := false
	stagingDeepest = func(string) (string, []string, error) { return "", nil, errNoExistingParent }
	bootstrapMkdir = func(*os.Root, string) error { tried = true; return nil }
	defer func() { stagingDeepest, bootstrapMkdir = old, oldMk }()
	away := filepath.Join(dir, "x")
	if code, out := stagingCreate(t, app, away, away, true); code != 400 || !strings.Contains(out["error"].(string), "not available") || tried {
		t.Errorf("away: %d %v tried=%v", code, out, tried)
	}
}

func TestCreateStaging_FailureLeavesNothingAndSaysWhy(t *testing.T) {
	app := sessionTestApp(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "p", "stage")
	oldMk := bootstrapMkdir
	n := 0
	bootstrapMkdir = func(r *os.Root, name string) error {
		n++
		if n == 2 {
			return os.ErrPermission
		}
		return r.Mkdir(name, 0o755)
	}
	defer func() { bootstrapMkdir = oldMk }()
	code, out := stagingCreate(t, app, target, target, true)
	if code != 400 || !strings.Contains(out["error"].(string), "cannot create") {
		t.Fatalf("failure: %d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "p")); err == nil {
		t.Error("the folder made before the failure was left behind")
	}
}

// The new routes sit behind the page header and the sign-in, like their neighbours.
func TestStagingRoutes_NeedTheHeaderAndASession(t *testing.T) {
	app := sessionTestApp(t)
	auth, _ := newSessionAuth("", 7821)
	ts := httptest.NewServer(serverHandler(app, auth))
	defer ts.Close()
	dir := t.TempDir()
	target := filepath.Join(dir, "made")
	req := func(path string, header bool, s *browserSession) int {
		b, _ := json.Marshal(map[string]any{"path": target, "folder": target, "confirm": true})
		r, _ := http.NewRequest("POST", ts.URL+path, strings.NewReader(string(b)))
		r.Header.Set("Content-Type", "application/json")
		if header {
			r.Header.Set(requestedByHeader, requestedByValue)
		}
		if s != nil {
			r.AddCookie(s.cookie)
			r.Header.Set(sessionKeyHeader, s.key)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for _, p := range []string{"/api/staging/check", "/api/staging/create"} {
		if c := req(p, false, nil); c != http.StatusForbidden {
			t.Errorf("%s without the page header: %d", p, c)
		}
		if c := req(p, true, nil); c != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", p, c)
		}
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("a refused request made a folder")
	}
	c := signInCookie(t, ts.URL, auth)
	if code := req("/api/staging/create", true, c); code != 200 {
		t.Errorf("with a session: %d", code)
	}
	if st, err := os.Stat(target); err != nil || !st.IsDir() {
		t.Errorf("the signed-in request did not make the folder: %v", err)
	}
}

// A path that is not a full path would be resolved against wherever Obelisk was started:
// it is refused, by the check and by the create.
func TestStaging_AFolderThatIsNotAFullPathIsRefused(t *testing.T) {
	app := sessionTestApp(t)
	wd, _ := os.Getwd()
	for _, p := range []string{`rel` + string(filepath.Separator) + `x-stage-test`, "x-stage-test", "~/x-stage-test", "C:relc-stage-test", `\x-stage-test`} {
		_, out := stagingCall(t, app, "POST", "/api/staging/check", map[string]any{"path": p})
		if filepath.IsAbs(p) {
			continue
		}
		if out["status"] != "error" || out["relative"] != true || !strings.Contains(out["reason"].(string), "full path") {
			t.Errorf("check %q: %v", p, out)
		}
		code, cout := stagingCreate(t, app, p, filepath.Join(wd, p), true)
		if code != 400 || !strings.Contains(cout["error"].(string), "full path") {
			t.Errorf("create %q: %d %v", p, code, cout)
		}
	}
	for _, p := range []string{"x-stage-test", "rel"} {
		if _, err := os.Stat(filepath.Join(wd, p)); err == nil {
			t.Errorf("a folder %q was made where Obelisk was started", p)
			_ = os.RemoveAll(filepath.Join(wd, p))
		}
	}
}

func TestCheckStaging_NamesWindowsRefusesGetNoButton(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("name rules differ off Windows")
	}
	app := sessionTestApp(t)
	for _, n := range []string{"trailing.", "a:b"} {
		_, out := stagingCall(t, app, "POST", "/api/staging/check", map[string]any{"path": filepath.Join(t.TempDir(), n)})
		if out["status"] != "error" || !strings.Contains(out["reason"].(string), "Windows does not allow this name") {
			t.Errorf("%q: %v", n, out)
		}
	}
}

func TestCheckStaging_PlugInFirstHintUnderMountPoints(t *testing.T) {
	for _, p := range []string{"/mnt/usb/stage", "/media/me/usb/stage", "/run/media/me/usb/x", "/Volumes/Backup/stage"} {
		if !strings.Contains(stagingHint(p), "plug it in first") {
			t.Errorf("%s: no hint", p)
		}
	}
	if stagingHint("/home/me/stage") != "" {
		t.Error("a hint for an ordinary folder")
	}
}

// The undo removes only the folders Obelisk made: one swapped for another empty folder
// meanwhile is left, and said so.
func TestCreateStaging_UndoLeavesAFolderThatWasSwapped(t *testing.T) {
	app := sessionTestApp(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "a", "b", "stage")
	oldMk := bootstrapMkdir
	n := 0
	swapped := false
	bootstrapMkdir = func(r *os.Root, name string) error {
		n++
		if n == 2 {
			// replace the first folder (empty, made by us) with another empty one
			a := filepath.Join(dir, "a")
			if err := os.Remove(a); err != nil {
				swapped = false
				return os.ErrPermission
			}
			if err := os.Mkdir(a, 0o755); err != nil {
				return err
			}
			swapped = true
			return os.ErrPermission
		}
		return r.Mkdir(name, 0o755)
	}
	defer func() { bootstrapMkdir = oldMk }()
	code, out := stagingCreate(t, app, target, target, true)
	if code != 400 {
		t.Fatalf("answered %d %v", code, out)
	}
	if !swapped {
		t.Skip("this system will not let a folder in use be replaced, so the swap could not be staged")
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); err != nil {
		t.Error("a folder that was not the one Obelisk made was removed")
	}
	if !strings.Contains(out["error"].(string), "could not remove it. Check what is in it before you delete it.") {
		t.Errorf("no plain note about the kept folder: %v", out["error"])
	}
}
