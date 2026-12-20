//go:build !guionly

package main

// syspicker_test.go — the system folder dialog's rules. The real dialog never opens
// here: every test injects the facts and the dialog (App.pickerFactsFn, App.pickerRun).

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func goodPickerFacts() pickerFacts {
	return pickerFacts{GOOS: "windows", RequestLoopback: true, ListenLoopback: true, Session: true, Tool: "native"}
}

func TestPickerVerdict_Rules(t *testing.T) {
	cases := []struct {
		name   string
		edit   func(*pickerFacts)
		ok     bool
		reason string
	}{
		{"all true on Windows", func(f *pickerFacts) {}, true, ""},
		{"all true on Linux", func(f *pickerFacts) { f.GOOS, f.Tool = "linux", "/usr/bin/zenity" }, true, ""},
		{"all true on macOS", func(f *pickerFacts) { f.GOOS, f.Tool = "darwin", "/usr/bin/osascript" }, true, ""},
		{"request not from this machine", func(f *pickerFacts) { f.RequestLoopback = false }, false, pickerReasonRequest},
		{"listening beyond loopback", func(f *pickerFacts) { f.ListenLoopback = false }, false, pickerReasonListen},
		{"in a container", func(f *pickerFacts) { f.InContainer = true }, false, pickerReasonContainer},
		{"WSL", func(f *pickerFacts) { f.GOOS, f.WSL, f.Tool = "linux", true, "/usr/bin/zenity" }, false, pickerReasonWSL},
		{"SSH login", func(f *pickerFacts) { f.GOOS, f.Remote, f.Tool = "linux", true, "/usr/bin/zenity" }, false, pickerReasonRemote},
		{"Windows service session", func(f *pickerFacts) { f.Session = false }, false, pickerReasonSession},
		{"Linux without DISPLAY or WAYLAND_DISPLAY", func(f *pickerFacts) { f.GOOS, f.Session, f.Tool = "linux", false, "/usr/bin/zenity" }, false, pickerReasonSession},
		{"Linux without zenity or kdialog", func(f *pickerFacts) { f.GOOS, f.Tool = "linux", "" }, false, pickerReasonNoTool},
		{"another operating system", func(f *pickerFacts) { f.GOOS = "freebsd" }, false, pickerReasonOS},
	}
	for _, c := range cases {
		f := goodPickerFacts()
		c.edit(&f)
		ok, reason := pickerVerdict(f)
		if ok != c.ok || reason != c.reason {
			t.Errorf("%s: got (%v, %q), want (%v, %q)", c.name, ok, reason, c.ok, c.reason)
		}
	}
}

func TestInContainer_Marks(t *testing.T) {
	none := func(string) bool { return false }
	noRead := func(string) string { return "" }
	noEnv := func(string) string { return "" }
	if inContainer(noEnv, none, noRead) {
		t.Error("a plain machine was taken for a container")
	}
	if !inContainer(noEnv, func(p string) bool { return p == "/.dockerenv" }, noRead) {
		t.Error("/.dockerenv not recognised")
	}
	if !inContainer(noEnv, func(p string) bool { return p == "/run/.containerenv" }, noRead) {
		t.Error("/run/.containerenv not recognised")
	}
	if !inContainer(func(k string) string {
		if k == "KUBERNETES_SERVICE_HOST" {
			return "10.0.0.1"
		}
		return ""
	}, none, noRead) {
		t.Error("a Kubernetes pod not recognised")
	}
	if !inContainer(noEnv, none, func(p string) string {
		if p == "/proc/1/cgroup" {
			return "0::/docker/abc123"
		}
		return ""
	}) {
		t.Error("a docker cgroup not recognised")
	}
}

func TestExistingAbsFolder_OnlyAnExistingAbsoluteFolder(t *testing.T) {
	dir := t.TempDir()
	if got := existingAbsFolder(dir); got != filepath.Clean(dir) {
		t.Errorf("existing folder: got %q", got)
	}
	for _, bad := range []string{"", "relative/dir", "-rf", "--filename=/x", filepath.Join(dir, "missing"), dir + "\x00", strings.Repeat("a", 5000)} {
		if got := existingAbsFolder(bad); got != "" {
			t.Errorf("%q was accepted as a start folder: %q", bad, got)
		}
	}
}

// ---- the routes, through the real request chain -----------------------------------

type pickerRig struct {
	app    *App
	ts     *httptest.Server
	sess   *browserSession
	calls  atomic.Int32
	starts chan string
}

func newPickerRig(t *testing.T, facts func() pickerFacts, run func(ctx context.Context, tool string, file bool, start string) (string, error)) *pickerRig {
	t.Helper()
	r := &pickerRig{app: sessionTestApp(t), starts: make(chan string, 8)}
	r.app.pickerFactsFn = facts
	r.app.pickerRun = func(ctx context.Context, tool string, file bool, start string) (string, error) {
		r.calls.Add(1)
		r.starts <- start
		return run(ctx, tool, file, start)
	}
	auth, err := newSessionAuth("", 7821)
	if err != nil {
		t.Fatal(err)
	}
	r.ts = httptest.NewServer(serverHandler(r.app, auth))
	t.Cleanup(r.ts.Close)
	r.sess = signInCookie(t, r.ts.URL, auth)
	return r
}

func (r *pickerRig) post(t *testing.T, kind, body string, mutate func(*http.Request)) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, r.ts.URL+"/api/system-picker/"+kind, strings.NewReader(body))
	req.Header.Set(requestedByHeader, requestedByValue)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(r.sess.cookie)
	req.Header.Set(sessionKeyHeader, r.sess.key)
	if mutate != nil {
		mutate(req)
	}
	return doJSON(t, req)
}

func doJSON(t *testing.T, req *http.Request) (int, map[string]any) {
	t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return res.StatusCode, m
}

func fixedFacts(f pickerFacts) func() pickerFacts { return func() pickerFacts { return f } }

func chosen(path string) func(context.Context, string, bool, string) (string, error) {
	return func(context.Context, string, bool, string) (string, error) { return path, nil }
}

func TestSystemPicker_AvailabilityIsTheServersAnswer(t *testing.T) {
	r := newPickerRig(t, fixedFacts(goodPickerFacts()), chosen("x"))
	req, _ := http.NewRequest(http.MethodGet, r.ts.URL+"/api/system-picker", nil)
	req.Header.Set(requestedByHeader, requestedByValue)
	req.AddCookie(r.sess.cookie)
	req.Header.Set(sessionKeyHeader, r.sess.key)
	code, m := doJSON(t, req)
	if code != 200 || m["available"] != true {
		t.Fatalf("available facts: %d %v", code, m)
	}
	f := goodPickerFacts()
	f.InContainer = true
	r.app.pickerFactsFn = fixedFacts(f)
	code, m = doJSON(t, req.Clone(context.Background()))
	if code != 200 || m["available"] != false || m["reason"] != pickerReasonContainer {
		t.Fatalf("container: %d %v", code, m)
	}
}

func TestSystemPicker_ChosenReturnsThePathAndPassesAnExistingStart(t *testing.T) {
	dir := t.TempDir()
	want := filepath.Join(dir, "picked")
	r := newPickerRig(t, fixedFacts(goodPickerFacts()), chosen(want))
	code, m := r.post(t, "folder", `{"start":`+jsonString(dir)+`}`, nil)
	if code != 200 || m["status"] != "chosen" || m["path"] != want {
		t.Fatalf("chosen: %d %v", code, m)
	}
	if got := <-r.starts; got != filepath.Clean(dir) {
		t.Errorf("start passed to the dialog = %q, want the existing folder", got)
	}
	// A start that is not an existing folder, or holds text meant for a shell, is dropped.
	for _, bad := range []string{"`calc`", `"; calc; "`, "$(calc)", filepath.Join(dir, "nope"), "-x"} {
		code, m = r.post(t, "folder", `{"start":`+jsonString(bad)+`}`, nil)
		if code != 200 || m["status"] != "chosen" {
			t.Fatalf("start %q: %d %v", bad, code, m)
		}
		if got := <-r.starts; got != "" {
			t.Errorf("start %q reached the dialog as %q", bad, got)
		}
	}
	// The file kind goes through the same rule.
	var wasFile atomic.Bool
	r.app.pickerRun = func(_ context.Context, _ string, file bool, _ string) (string, error) {
		wasFile.Store(file)
		return want, nil
	}
	if code, m = r.post(t, "file", `{}`, nil); code != 200 || m["status"] != "chosen" || !wasFile.Load() {
		t.Fatalf("file kind: %d %v file=%v", code, m, wasFile.Load())
	}
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestSystemPicker_CancelledIsNotAnError(t *testing.T) {
	r := newPickerRig(t, fixedFacts(goodPickerFacts()), func(context.Context, string, bool, string) (string, error) {
		return "", errPickerCancelled
	})
	code, m := r.post(t, "folder", `{}`, nil)
	if code != 200 || m["status"] != "cancelled" || m["path"] != nil {
		t.Fatalf("cancel: %d %v", code, m)
	}
}

func TestSystemPicker_RefusedWhereTheRuleSaysNo(t *testing.T) {
	for name, edit := range map[string]func(*pickerFacts){
		"listening beyond loopback": func(f *pickerFacts) { f.ListenLoopback = false },
		"container":                 func(f *pickerFacts) { f.InContainer = true },
		"no desktop session":        func(f *pickerFacts) { f.Session = false },
		"no dialog program":         func(f *pickerFacts) { f.Tool = "" },
	} {
		f := goodPickerFacts()
		edit(&f)
		r := newPickerRig(t, fixedFacts(f), chosen("x"))
		code, m := r.post(t, "folder", `{}`, nil)
		if code != http.StatusForbidden || m["status"] != "unavailable" || r.calls.Load() != 0 {
			t.Errorf("%s: %d %v, dialog calls %d", name, code, m, r.calls.Load())
		}
	}
}

// A request that did not come from this machine, or that a proxy forwarded, gets no
// dialog. The route is called directly because the request chain would refuse a
// foreign Host before the route is reached.
func TestSystemPicker_RefusedForANonLoopbackRequest(t *testing.T) {
	app := sessionTestApp(t)
	app.pickerFactsFn = fixedFacts(goodPickerFacts())
	var calls atomic.Int32
	app.pickerRun = func(context.Context, string, bool, string) (string, error) { calls.Add(1); return "x", nil }
	mux, _ := newAppMux(app)
	for name, edit := range map[string]func(*http.Request){
		"remote address": func(r *http.Request) { r.RemoteAddr = "198.51.100.7:50000" },
		"IPv6 remote":    func(r *http.Request) { r.RemoteAddr = "[2001:db8::1]:50000" },
		"forwarded for": func(r *http.Request) {
			r.RemoteAddr = "127.0.0.1:50000"
			r.Header.Set("X-Forwarded-For", "198.51.100.7")
		},
		"forwarded":       func(r *http.Request) { r.RemoteAddr = "127.0.0.1:50000"; r.Header.Set("Forwarded", "for=198.51.100.7") },
		"unparsable addr": func(r *http.Request) { r.RemoteAddr = "garbage" },
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/system-picker/folder", strings.NewReader(`{}`))
		edit(req)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), pickerReasonRequest) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if calls.Load() != 0 {
		t.Errorf("the dialog opened %d times for a non-loopback request", calls.Load())
	}
	// Positive control through the same path.
	req := httptest.NewRequest(http.MethodPost, "/api/system-picker/folder", strings.NewReader(`{}`))
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || calls.Load() != 1 {
		t.Errorf("a loopback request: %d %s, calls %d", rec.Code, rec.Body.String(), calls.Load())
	}
}

func TestSystemPicker_SameChecksAsOtherPostRoutes(t *testing.T) {
	r := newPickerRig(t, fixedFacts(goodPickerFacts()), chosen("x"))
	// No X-Requested-By header.
	code, _ := r.post(t, "folder", `{}`, func(q *http.Request) { q.Header.Del(requestedByHeader) })
	if code != http.StatusForbidden {
		t.Errorf("missing CSRF header: %d, want 403", code)
	}
	// A foreign Origin.
	code, _ = r.post(t, "folder", `{}`, func(q *http.Request) { q.Header.Set("Origin", "http://evil.example") })
	if code != http.StatusForbidden {
		t.Errorf("foreign Origin: %d, want 403", code)
	}
	// No sign-in.
	code, _ = r.post(t, "folder", `{}`, func(q *http.Request) {
		q.Header.Del("Cookie")
		q.Header.Del(sessionKeyHeader)
	})
	if code != http.StatusUnauthorized {
		t.Errorf("no session: %d, want 401", code)
	}
	if r.calls.Load() != 0 {
		t.Errorf("the dialog opened %d times for refused requests", r.calls.Load())
	}
	// A GET is not a way to open it.
	req, _ := http.NewRequest(http.MethodGet, r.ts.URL+"/api/system-picker/folder", nil)
	req.Header.Set(requestedByHeader, requestedByValue)
	req.AddCookie(r.sess.cookie)
	req.Header.Set(sessionKeyHeader, r.sess.key)
	if code, _ = doJSON(t, req); code == 200 || r.calls.Load() != 0 {
		t.Errorf("GET opened or accepted the dialog: %d, calls %d", code, r.calls.Load())
	}
}

func TestSystemPicker_OnlyOneDialogAtATime(t *testing.T) {
	release := make(chan struct{})
	r := newPickerRig(t, fixedFacts(goodPickerFacts()), func(ctx context.Context, _ string, _ bool, _ string) (string, error) {
		select {
		case <-release:
			return "first", nil
		case <-ctx.Done():
			return "", errPickerCancelled
		}
	})
	type result struct {
		code int
		m    map[string]any
	}
	first := make(chan result, 1)
	go func() {
		c, m := r.post(t, "folder", `{}`, nil)
		first <- result{c, m}
	}()
	<-r.starts // the first dialog is open
	code, m := r.post(t, "folder", `{}`, nil)
	if code != http.StatusConflict || m["status"] != "busy" {
		t.Errorf("second request: %d %v, want 409 busy", code, m)
	}
	if code, m = r.post(t, "file", `{}`, nil); code != http.StatusConflict {
		t.Errorf("a file dialog beside a folder dialog: %d %v, want 409", code, m)
	}
	if r.calls.Load() != 1 {
		t.Errorf("%d dialogs opened, want 1", r.calls.Load())
	}
	close(release)
	if got := <-first; got.code != 200 || got.m["path"] != "first" {
		t.Errorf("first request: %d %v", got.code, got.m)
	}
	// The slot is free again.
	if code, _ = r.post(t, "folder", `{}`, nil); code != 200 {
		t.Errorf("after the first closed: %d", code)
	}
}

func TestSystemPicker_ClosedWhenTheRequestGoesAway(t *testing.T) {
	ended := make(chan struct{})
	r := newPickerRig(t, fixedFacts(goodPickerFacts()), func(ctx context.Context, _ string, _ bool, _ string) (string, error) {
		<-ctx.Done()
		close(ended)
		return "", errPickerCancelled
	})
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, r.ts.URL+"/api/system-picker/folder", strings.NewReader(`{}`))
	req.Header.Set(requestedByHeader, requestedByValue)
	req.AddCookie(r.sess.cookie)
	req.Header.Set(sessionKeyHeader, r.sess.key)
	done := make(chan struct{})
	go func() { _, _ = http.DefaultClient.Do(req); close(done) }()
	<-r.starts
	cancel() // the browser tab goes away
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the dialog was not told to close when the request went away")
	}
	<-done
}

func TestSystemPicker_ClosedWhenObeliskStops(t *testing.T) {
	ended := make(chan struct{})
	r := newPickerRig(t, fixedFacts(goodPickerFacts()), func(ctx context.Context, _ string, _ bool, _ string) (string, error) {
		<-ctx.Done()
		close(ended)
		return "", errPickerCancelled
	})
	go r.post(t, "folder", `{}`, nil)
	<-r.starts
	r.app.picker.cancelNow()
	r.app.picker.wait(3 * time.Second)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("stop did not close the dialog")
	}
}

// The dialog's own programs are fixed arguments: nothing from a request is spliced
// into a script (see syspicker_unix.go). Checked here on the argument builders.
func TestPickerArguments_StartFolderIsDataNotScript(t *testing.T) {
	hostile := `/tmp/x" & do shell script "calc" & "`
	for _, args := range [][]string{osascriptArgs(false, hostile), osascriptArgs(true, hostile)} {
		for _, a := range args[:len(args)-1] {
			if strings.Contains(a, "calc") || strings.Contains(a, "/tmp") {
				t.Errorf("start folder spliced into the script text: %q", a)
			}
		}
		if args[len(args)-1] != hostile {
			t.Errorf("start folder is not the final data argument: %v", args)
		}
	}
	if args := osascriptArgs(false, ""); len(args) != 2 || strings.Contains(args[1], "default location") {
		t.Errorf("no start folder: %v", args)
	}
	if args := zenityArgs(false, "/home/a b"); args[len(args)-1] != "--filename=/home/a b/" {
		t.Errorf("zenity: %v", args)
	}
	if args := kdialogArgs(false, "/home/a b"); args[len(args)-1] != "/home/a b" || args[0] != "--title" {
		t.Errorf("kdialog: %v", args)
	}
}
