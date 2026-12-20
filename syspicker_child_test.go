//go:build !guionly

package main

// syspicker_child_test.go — the child process that shows the Windows dialog, the way
// a dialog program's ending is read (all systems), and the first lines of main. No
// real dialog opens: the "programs" here are this test binary run as a stub.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const stubFlag = "--picker-stub"

// TestPickerStubProcess is not a test: when this binary is started with stubFlag it
// behaves as the program named by the next argument, then exits.
func TestPickerStubProcess(t *testing.T) {
	args := os.Args
	mode := ""
	for i, a := range args {
		if a == stubFlag && i+1 < len(args) {
			mode = args[i+1]
		}
	}
	if mode == "" {
		return
	}
	switch mode {
	case "json-chosen":
		_, _ = io.Copy(io.Discard, os.Stdin)
		fmt.Println(`{"status":"chosen","path":"C:\\picked"}`)
	case "echo-start":
		var in struct{ Kind, Start string }
		_ = json.NewDecoder(io.LimitReader(os.Stdin, 1<<16)).Decode(&in)
		b, _ := json.Marshal(map[string]string{"status": "chosen", "path": in.Kind + "|" + in.Start})
		fmt.Println(string(b))
	case "json-cancelled":
		fmt.Println(`{"status":"cancelled"}`)
	case "json-error":
		fmt.Println(`{"status":"error","error":"no"}`)
	case "garbage":
		fmt.Println("\x00\xff not json at all")
	case "silent":
	case "crash":
		fmt.Fprintln(os.Stderr, "boom")
		os.Exit(3)
	case "hang":
		time.Sleep(time.Hour)
	case "huge":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("x"), 200<<10))
	case "raw-path":
		fmt.Println("/tmp/picked/")
	case "exit1-empty":
		os.Exit(1)
	case "exit1-display":
		fmt.Fprintln(os.Stderr, "Gtk-WARNING **: cannot open display: :9")
		os.Exit(1)
	case "exit1-stderr":
		fmt.Fprintln(os.Stderr, "something went wrong")
		os.Exit(1)
	case "osa-cancel":
		fmt.Fprintln(os.Stderr, "execution error: User canceled. (-128)")
		os.Exit(1)
	}
	os.Exit(0)
}

func stubCmd(ctx context.Context, mode string) *exec.Cmd {
	exe, _ := os.Executable()
	return helperCommandContext(ctx, exe, "-test.run=^TestPickerStubProcess$", "--", stubFlag, mode)
}

func TestChildAnswer_ReadFromARealProcess(t *testing.T) {
	cases := []struct {
		mode      string
		wantPath  string
		wantErr   error // nil, errPickerCancelled or errPickerUnavailable
		anyFailed bool
	}{
		{"json-chosen", `C:\picked`, nil, false},
		{"json-cancelled", "", errPickerCancelled, false},
		{"json-error", "", errPickerUnavailable, false},
		{"garbage", "", errPickerUnavailable, false},
		{"silent", "", errPickerUnavailable, false},
		{"crash", "", errPickerUnavailable, false},
		{"huge", "", errPickerUnavailable, false},
	}
	for _, c := range cases {
		cmd := stubCmd(context.Background(), c.mode)
		got, err := runChildDialog(context.Background(), cmd, false, "")
		if got != c.wantPath || !errors.Is(err, c.wantErr) && !(c.wantErr == nil && err == nil) {
			t.Errorf("%s: got (%q, %v), want (%q, %v)", c.mode, got, err, c.wantPath, c.wantErr)
		}
	}
}

func TestChildDialog_StartFolderAndKindTravelAsData(t *testing.T) {
	hostile := `C:\x" & calc & "`
	got, err := runChildDialog(context.Background(), stubCmd(context.Background(), "echo-start"), true, hostile)
	if err != nil || got != "file|"+hostile {
		t.Errorf("got (%q, %v)", got, err)
	}
	for _, a := range stubCmd(context.Background(), "echo-start").Args {
		if strings.Contains(a, "calc") {
			t.Errorf("start folder on the command line: %q", a)
		}
	}
}

// Cancel kills the child and waits for it; a child that never answers does not hold
// the request.
func TestChildDialog_CancelKillsAndWaits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := stubCmd(ctx, "hang")
	done := make(chan error, 1)
	go func() { _, err := runChildDialog(ctx, cmd, false, ""); done <- err }()
	time.Sleep(700 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, errPickerCancelled) {
			t.Errorf("after cancel: %v, want cancelled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the request still waited after cancel")
	}
	if cmd.ProcessState == nil {
		t.Error("the child was not waited for")
	}
}

func TestChildMain_AnswersOneJSONLineAndRefusesAnythingElse(t *testing.T) {
	run := func(file bool, start string) (string, error) {
		return "D:\\a" + map[bool]string{true: "F", false: "D"}[file] + start, nil
	}
	var out bytes.Buffer
	if code := pickerChildMain([]string{pickerChildArg}, strings.NewReader(`{"kind":"folder","start":""}`), &out, run); code != 0 || strings.TrimSpace(out.String()) != `{"status":"chosen","path":"D:\\aD"}` {
		t.Errorf("folder: %d %q", code, out.String())
	}
	out.Reset()
	cancelled := func(bool, string) (string, error) { return "", errPickerCancelled }
	if code := pickerChildMain([]string{pickerChildArg}, strings.NewReader(`{"kind":"file"}`), &out, cancelled); code != 0 || strings.TrimSpace(out.String()) != `{"status":"cancelled"}` {
		t.Errorf("cancelled: %d %q", code, out.String())
	}
	for name, c := range map[string]struct {
		args  []string
		stdin string
	}{
		"extra argument": {[]string{pickerChildArg, "-data", "x"}, `{"kind":"folder"}`},
		"no argument":    {nil, `{"kind":"folder"}`},
		"unknown kind":   {[]string{pickerChildArg}, `{"kind":"save"}`},
		"bad json":       {[]string{pickerChildArg}, `{"kind":`},
		"empty input":    {[]string{pickerChildArg}, ``},
		"trailing":       {[]string{pickerChildArg}, `{"kind":"folder"} {}`},
		"huge input":     {[]string{pickerChildArg}, `{"kind":"folder","start":"` + strings.Repeat("a", 100<<10) + `"}`},
	} {
		out.Reset()
		called := false
		code := pickerChildMain(c.args, strings.NewReader(c.stdin), &out, func(bool, string) (string, error) { called = true; return "x", nil })
		if code == 0 || called || out.Len() != 0 {
			t.Errorf("%s: code %d, dialog called %v, output %q", name, code, called, out.String())
		}
	}
	// A start that is not an existing absolute folder is dropped before the dialog.
	var gotStart string
	out.Reset()
	pickerChildMain([]string{pickerChildArg}, strings.NewReader(`{"kind":"folder","start":"relative\\x"}`), &out, func(_ bool, s string) (string, error) { gotStart = s; return "", errPickerCancelled })
	if gotStart != "" {
		t.Errorf("a relative start reached the dialog: %q", gotStart)
	}
}

// main hands over to the child before it does anything else: no data folder, lock,
// config, listener or log is touched first.
func TestMain_ChildSubcommandComesFirst(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != "main" {
			continue
		}
		first, ok := fd.Body.List[0].(*ast.IfStmt)
		if !ok {
			t.Fatalf("main's first statement is %T, want the child subcommand check", fd.Body.List[0])
		}
		if !strings.Contains(string(src[first.Cond.Pos()-1:first.Cond.End()-1]), "pickerChildArg") {
			t.Error("main's first statement is not the pickerChildArg check")
		}
		return
	}
	t.Fatal("no func main")
}

// ---- how a dialog program's ending is read -------------------------------------------

func runStubProgram(t *testing.T, mode string, osascript bool) (string, error) {
	t.Helper()
	res, err := runHelper(context.Background(), stubCmd(context.Background(), mode), nil)
	if err != nil {
		t.Fatal(err)
	}
	return classifyProgramEnd(osascript, "stub", res)
}

// The rule itself, with the time a program ran given directly.
func TestProgramEnd_ExitOneIsCancelOnlyWhenItLooksLikeOne(t *testing.T) {
	slow, quick := time.Second, 50*time.Millisecond
	cases := []struct {
		name      string
		osascript bool
		res       helperResult
		path      string
		err       error
	}{
		{"a chosen path", false, helperResult{Stdout: []byte("/a/b/\n")}, "/a/b", nil},
		{"the root", false, helperResult{Stdout: []byte("/\n")}, "/", nil},
		{"cancel, nothing said, after a while", false, helperResult{Exit: 1, Elapsed: slow}, "", errPickerCancelled},
		{"cancel at once, nothing said", false, helperResult{Exit: 1, Elapsed: quick}, "", errPickerCancelled},
		{"cancel with a harmless GTK message", false, helperResult{Exit: 1, Elapsed: slow, Stderr: "Gtk-Message: Failed to load module \"canberra-gtk-module\""}, "", errPickerCancelled},
		{"cannot open display", false, helperResult{Exit: 1, Elapsed: slow, Stderr: "Gtk-WARNING **: cannot open display: :9"}, "", errPickerUnavailable},
		{"Wayland connection", false, helperResult{Exit: 1, Elapsed: slow, Stderr: "Failed to connect to Wayland display"}, "", errPickerUnavailable},
		{"initialisation", false, helperResult{Exit: 1, Elapsed: slow, Stderr: "gtk_init failed: initialization error"}, "", errPickerUnavailable},
		{"ended within 300 ms with text", false, helperResult{Exit: 1, Elapsed: quick, Stderr: "something went wrong"}, "", errPickerUnavailable},
		{"other exit code", false, helperResult{Exit: 3, Elapsed: slow}, "", errPickerUnavailable},
		{"nothing printed on success", false, helperResult{Exit: 0}, "", errPickerCancelled},
		{"osascript cancel", true, helperResult{Exit: 1, Elapsed: slow, Stderr: "execution error: User canceled. (-128)"}, "", errPickerCancelled},
		{"osascript other failure", true, helperResult{Exit: 1, Elapsed: slow, Stderr: "execution error: nope (-1708)"}, "", errPickerUnavailable},
		{"output too long", false, helperResult{Stdout: []byte("/a"), Overflow: true}, "", errPickerUnavailable},
	}
	for _, c := range cases {
		p, err := classifyProgramEnd(c.osascript, "stub", c.res)
		if p != c.path || !errors.Is(err, c.err) && !(c.err == nil && err == nil) {
			t.Errorf("%s: (%q, %v), want (%q, %v)", c.name, p, err, c.path, c.err)
		}
	}
}

// The same rule on real processes: exit codes, stderr and output are read as they are.
func TestProgramEnd_ReadFromARealProcess(t *testing.T) {
	if p, err := runStubProgram(t, "raw-path", false); err != nil || p != "/tmp/picked" {
		t.Errorf("a chosen path: (%q, %v)", p, err)
	}
	if _, err := runStubProgram(t, "exit1-empty", false); !errors.Is(err, errPickerCancelled) {
		t.Errorf("exit 1, nothing said: %v", err)
	}
	if _, err := runStubProgram(t, "exit1-display", false); !errors.Is(err, errPickerUnavailable) {
		t.Errorf("display failure: %v", err)
	}
	if _, err := runStubProgram(t, "osa-cancel", true); !errors.Is(err, errPickerCancelled) {
		t.Errorf("osascript cancel: %v", err)
	}
	if _, err := runStubProgram(t, "crash", false); !errors.Is(err, errPickerUnavailable) {
		t.Errorf("exit 3: %v", err)
	}
}

// ---- the request body ---------------------------------------------------------------

func TestSystemPicker_BadBodyIsRefused(t *testing.T) {
	app := sessionTestApp(t)
	app.pickerFactsFn = fixedFacts(goodPickerFacts())
	var calls int
	app.pickerRun = func(context.Context, string, bool, string) (string, error) { calls++; return "x", nil }
	mux, _ := newAppMux(app)
	do := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/system-picker/folder", strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	for name, body := range map[string]string{
		"not json":   `{"start":`,
		"trailing":   `{} {}`,
		"too big":    `{"start":"` + strings.Repeat("a", 40<<10) + `"}`,
		"wrong type": `{"start":5}`,
		"an array":   `[]`,
	} {
		if code := do(body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if calls != 0 {
		t.Errorf("the dialog opened %d times for a bad body", calls)
	}
	if code := do(``); code != 200 || calls != 1 {
		t.Errorf("an empty body: %d, calls %d", code, calls)
	}
	if code := do(`{"start":""}`); code != 200 {
		t.Errorf("a normal body: %d", code)
	}
}

// A dialog that failed to start is "not available": the page opens the list.
func TestSystemPicker_FailureMeansNotAvailable(t *testing.T) {
	r := newPickerRig(t, fixedFacts(goodPickerFacts()), func(context.Context, string, bool, string) (string, error) {
		return "", errPickerUnavailable
	})
	code, m := r.post(t, "folder", `{}`, nil)
	if code != http.StatusServiceUnavailable || m["status"] != "unavailable" {
		t.Errorf("%d %v, want 503 unavailable", code, m)
	}
}

// Stopping: the dialog is told first, the catalog is saved, then the wait is bounded.
func TestShutdown_ClosesTheDialogAndDoesNotWaitLong(t *testing.T) {
	app := &App{}
	ctx, end, ok := app.picker.begin(context.Background())
	if !ok {
		t.Fatal("begin")
	}
	defer end()
	start := time.Now()
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Error("Shutdown did not cancel the open dialog")
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("Shutdown waited %v for a dialog that never ended", d)
	}
}
