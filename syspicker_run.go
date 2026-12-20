//go:build !guionly

package main

// syspicker_run.go — starting the dialog's helper and reading how it ended. Shared by
// every system: the Windows dialog runs in a child copy of Obelisk (below), the macOS
// and Linux dialogs are other programs, and both are read the same bounded way.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// errPickerUnavailable means the dialog could not be shown or gave no usable answer
// (a crash, rubbish, no answer, a display that cannot be opened). The page opens the
// list instead.
var errPickerUnavailable = errors.New("the system dialog is not available")

const (
	helperOutputMax = 16 << 10        // most output read from a helper
	helperWaitDelay = 2 * time.Second // after a helper is killed, how long its pipes may hold up the wait
	quickExit       = 300 * time.Millisecond
)

type helperResult struct {
	Stdout   []byte
	Stderr   string
	Exit     int
	Elapsed  time.Duration
	Overflow bool // more output than helperOutputMax: the rest was dropped
}

// cappedBuffer keeps at most max bytes and drops the rest, still reporting the write
// as done so the helper never blocks on a full pipe.
type cappedBuffer struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	room := c.max - c.buf.Len()
	if len(p) > room {
		c.over = true
		if room < 0 {
			room = 0
		}
		c.buf.Write(p[:room])
		return len(p), nil
	}
	return c.buf.Write(p)
}

// runHelper runs cmd (built by helperCommandContext), feeds it stdin, and reads
// bounded output. An exit code is a result, not an error. When ctx ends the helper
// is killed and waited for, and ctx's error is returned.
func runHelper(ctx context.Context, cmd *exec.Cmd, stdin []byte) (helperResult, error) {
	var out, errb cappedBuffer
	out.max, errb.max = helperOutputMax, helperOutputMax
	cmd.Stdout, cmd.Stderr = &out, &errb
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	cmd.WaitDelay = helperWaitDelay
	start := time.Now()
	err := cmd.Run()
	res := helperResult{Stdout: out.buf.Bytes(), Stderr: errb.buf.String(), Elapsed: time.Since(start), Overflow: out.over}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return res, err // it did not start
		}
		res.Exit = ee.ExitCode()
	}
	return res, nil
}

// pickerFailureText matches the stderr of a dialog program that could not get a
// display or start up, as opposed to one that merely printed a warning.
var pickerFailureText = regexp.MustCompile(`(?i)cannot open display|can't open display|could not open display|failed to open display|unable to init|gtk_init|no protocol specified|no display|(?:failed to connect|cannot connect|could not connect)[^\n]*(?:display|wayland|x server|x11)|(?:display|wayland)[^\n]*(?:initiali[sz]|failed to connect|cannot connect)|initiali[sz][^\n]*(?:display|wayland)`)

// classifyProgramEnd reads the end of a macOS or Linux dialog program. Exit 1 is
// "cancelled" for zenity and kdialog, but also what a zenity that cannot open the
// display ends with, so it counts as a failure when stderr names a display or start
// up error, or when the program ended within quickExit with text on stderr. Not for
// any stderr: GTK prints warnings on a normal cancel.
func classifyProgramEnd(osascript bool, tool string, res helperResult) (string, error) {
	fail := func(why string) (string, error) {
		return "", fmt.Errorf("%w: %s: %s", errPickerUnavailable, tool, cleanToolText(why, 200))
	}
	if res.Overflow {
		return fail("too much output")
	}
	switch res.Exit {
	case 0:
		p := strings.TrimRight(string(res.Stdout), "\r\n")
		if p == "" {
			return "", errPickerCancelled
		}
		if len(p) > 1 && strings.HasSuffix(p, "/") {
			if p = strings.TrimRight(p, "/"); p == "" {
				p = "/"
			}
		}
		return p, nil
	case 1:
		if osascript {
			if strings.Contains(res.Stderr, "-128") { // "User canceled."
				return "", errPickerCancelled
			}
			return fail(res.Stderr)
		}
		if pickerFailureText.MatchString(res.Stderr) ||
			(res.Elapsed < quickExit && strings.TrimSpace(res.Stderr) != "") {
			return fail(res.Stderr)
		}
		return "", errPickerCancelled
	}
	return fail(fmt.Sprintf("exit %d %s", res.Exit, res.Stderr))
}

// ---- the Windows child -----------------------------------------------------------------

// pickerChildArg is the hidden command line that makes Obelisk act as the dialog
// helper and nothing else (see pickerChildMain). It is not a flag and is not in the
// help text. main handles it before anything else.
const pickerChildArg = "--system-dialog-child"

type childRequest struct {
	Kind  string `json:"kind"`
	Start string `json:"start"`
}

type childAnswer struct {
	Status string `json:"status"`
	Path   string `json:"path,omitempty"`
	Error  string `json:"error,omitempty"`
}

const childInputMax = 8 << 10

// pickerChildMain is the whole of the helper: one request on stdin, one JSON line on
// stdout. It is run before main touches a data folder, lock, config, listener or
// log, and it refuses anything but exactly pickerChildArg. It returns the exit code.
func pickerChildMain(args []string, stdin io.Reader, stdout io.Writer, dialog func(file bool, start string) (string, error)) int {
	if len(args) != 1 || args[0] != pickerChildArg {
		return 2
	}
	dec := json.NewDecoder(io.LimitReader(stdin, childInputMax))
	var req childRequest
	if err := dec.Decode(&req); err != nil {
		return 2
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return 2
	}
	if req.Kind != "folder" && req.Kind != "file" {
		return 2
	}
	path, err := dialog(req.Kind == "file", req.Start) // the server has already checked the start folder
	ans := childAnswer{Status: "chosen", Path: path}
	switch {
	case errors.Is(err, errPickerCancelled):
		ans = childAnswer{Status: "cancelled"}
	case err != nil:
		ans = childAnswer{Status: "error", Error: cleanToolText(err.Error(), 200)}
	case strings.TrimSpace(path) == "":
		ans = childAnswer{Status: "cancelled"}
	}
	b, _ := json.Marshal(ans)
	_, _ = stdout.Write(append(b, '\n'))
	return 0
}

// runChildDialog runs cmd (this program started with pickerChildArg) and reads its
// one-line answer. A child that crashes, prints rubbish or ends without an answer is
// "not available". Cancel kills the child and waits for it.
func runChildDialog(ctx context.Context, cmd *exec.Cmd, file bool, start string) (string, error) {
	kind := "folder"
	if file {
		kind = "file"
	}
	in, _ := json.Marshal(childRequest{Kind: kind, Start: start})
	res, err := runHelper(ctx, cmd, in)
	if err != nil {
		if ctx.Err() != nil {
			return "", errPickerCancelled
		}
		return "", fmt.Errorf("%w: %v", errPickerUnavailable, err)
	}
	if res.Exit != 0 || res.Overflow {
		return "", fmt.Errorf("%w: the helper ended with code %d", errPickerUnavailable, res.Exit)
	}
	var ans childAnswer
	if err := json.Unmarshal(bytes.TrimSpace(res.Stdout), &ans); err != nil {
		return "", fmt.Errorf("%w: no usable answer", errPickerUnavailable)
	}
	switch {
	case ans.Status == "chosen" && ans.Path != "":
		return ans.Path, nil
	case ans.Status == "cancelled":
		return "", errPickerCancelled
	}
	return "", fmt.Errorf("%w: the helper gave no path", errPickerUnavailable)
}
