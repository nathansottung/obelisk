//go:build !guionly

package main

// syspicker.go — the operating system's own folder (or file) dialog, opened on
// the computer that runs Obelisk, for the Browse… buttons.
//
// The dialog is offered only when a person is plainly sitting at the machine that
// runs Obelisk; everything else keeps the page's own list (GET /api/browse). The
// rule is pickerVerdict, used by both the page (GET /api/system-picker) and the POST.
// The conditions, the helper programs and the limits are written down once, in
// docs/ARCHITECTURE.md ("System folder dialog").
//
// The request carries no text for a shell or script. A start folder is passed only
// as data and only after it is checked to be an existing absolute folder. The title
// is a fixed string. The result is only a path put in the box: the existing checks
// decide whether it can be used.

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Reasons the dialog is not offered. They are codes, not text for people.
const (
	pickerReasonRequest   = "request-not-loopback"
	pickerReasonListen    = "listening-beyond-loopback"
	pickerReasonContainer = "container"
	pickerReasonWSL       = "wsl"
	pickerReasonRemote    = "remote-login"
	pickerReasonSession   = "no-desktop-session"
	pickerReasonNoTool    = "no-dialog-program"
	pickerReasonOS        = "unsupported-os"
)

// pickerVerdict is the one rule. ok is true only when every condition holds.
func pickerVerdict(f pickerFacts) (ok bool, reason string) {
	switch {
	case !f.RequestLoopback:
		return false, pickerReasonRequest
	case !f.ListenLoopback:
		return false, pickerReasonListen
	case f.InContainer:
		return false, pickerReasonContainer
	case f.WSL:
		return false, pickerReasonWSL
	case f.Remote:
		return false, pickerReasonRemote
	case f.GOOS != "windows" && f.GOOS != "darwin" && f.GOOS != "linux":
		return false, pickerReasonOS
	case !f.Session:
		return false, pickerReasonSession
	case f.Tool == "":
		return false, pickerReasonNoTool
	}
	return true, ""
}

// requestFromThisMachine reports whether r arrived from a loopback address with no
// header saying a proxy forwarded it.
func requestFromThisMachine(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "Forwarded", "X-Real-IP", "X-Forwarded-Host"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// inContainer looks for the marks a container runtime leaves. exists and read are
// injected so a test can stand in for the file system.
func inContainer(getenv func(string) string, exists func(string) bool, read func(string) string) bool {
	if exists("/.dockerenv") || exists("/run/.containerenv") {
		return true
	}
	if getenv("container") != "" || getenv("KUBERNETES_SERVICE_HOST") != "" {
		return true
	}
	cg := read("/proc/1/cgroup")
	for _, mark := range []string{"docker", "kubepods", "containerd", "libpod"} {
		if strings.Contains(cg, mark) {
			return true
		}
	}
	return false
}

func osExists(p string) bool { _, err := os.Stat(p); return err == nil }

func osReadSmall(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, 4096)
	n, _ := f.Read(b)
	return string(b[:n])
}

// hostPickerFacts gathers the facts about this machine (not about a request).
func hostPickerFacts(listenLoopback bool) pickerFacts {
	f := pickerFacts{GOOS: runtime.GOOS, ListenLoopback: listenLoopback}
	f.InContainer = runtime.GOOS != "windows" && inContainer(os.Getenv, osExists, osReadSmall)
	f.Session, f.WSL, f.Remote, f.Tool = platformPickerFacts()
	return f
}

// pickerFactsFor is the facts for one request.
func (a *App) pickerFactsFor(r *http.Request) pickerFacts {
	var f pickerFacts
	if a.pickerFactsFn != nil {
		f = a.pickerFactsFn()
	} else {
		f = hostPickerFacts(a.listenLoopback)
	}
	f.RequestLoopback = requestFromThisMachine(r)
	return f
}

// existingAbsFolder returns start when it is an existing absolute folder, else "".
// It never errors: a start folder is a convenience. The check is bounded in time
// because a dead network folder can stall a stat.
func existingAbsFolder(start string) string {
	start = strings.TrimSpace(start)
	if start == "" || len(start) > 4096 || strings.ContainsRune(start, 0) || !filepath.IsAbs(start) {
		return ""
	}
	ok := make(chan bool, 1)
	go func() {
		fi, err := os.Stat(start)
		ok <- err == nil && fi.IsDir()
	}()
	select {
	case v := <-ok:
		if v {
			return filepath.Clean(start)
		}
	case <-time.After(2 * time.Second):
	}
	return ""
}

// errPickerCancelled is what a dialog function returns when nothing was chosen.
var errPickerCancelled = errors.New("cancelled")

func pickerRoutes(mux routeRegistrar, app *App) {
	// The page asks this once per click; the answer is the server's own rule.
	mux.HandleFunc("GET /api/system-picker", func(w http.ResponseWriter, r *http.Request) {
		ok, reason := pickerVerdict(app.pickerFactsFor(r))
		out := map[string]any{"available": ok}
		if !ok {
			out["reason"] = reason
		}
		jsonOut(w, out)
	})
	for _, kind := range []string{"folder", "file"} {
		isFile := kind == "file"
		// A POST so it passes the same authentication, X-Requested-By header and
		// Origin checks as every other state-changing route.
		mux.HandleFunc("POST /api/system-picker/"+kind, func(w http.ResponseWriter, r *http.Request) {
			facts := app.pickerFactsFor(r)
			if ok, reason := pickerVerdict(facts); !ok {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"the system dialog is not available here","status":"unavailable","reason":"` + reason + `"}` + "\n"))
				return
			}
			start, ok := readPickerStart(w, r)
			if !ok {
				return
			}
			ctx, end, ok := app.picker.begin(r.Context())
			if !ok {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"a folder window is already open on this computer","status":"busy"}` + "\n"))
				return
			}
			defer end()
			run := app.pickerRun
			if run == nil {
				run = systemDialog
			}
			path, err := run(ctx, facts.Tool, isFile, existingAbsFolder(start))
			switch {
			case errors.Is(err, errPickerCancelled) || ctx.Err() != nil:
				jsonOut(w, map[string]any{"status": "cancelled"})
			case errors.Is(err, errPickerUnavailable):
				// A dialog that could not be shown: the page opens its list instead.
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"the system dialog could not be shown","status":"unavailable","reason":"dialog-failed"}` + "\n"))
			case err != nil:
				jsonErr(w, http.StatusInternalServerError, errors.New("the system dialog could not open: "+err.Error()))
			case strings.TrimSpace(path) == "":
				jsonOut(w, map[string]any{"status": "cancelled"})
			default:
				jsonOut(w, map[string]any{"status": "chosen", "path": path})
			}
		})
	}
}

// readPickerStart reads the request body: an optional JSON object with "start". The
// body is limited to 16 KiB and read to its end; anything else is refused with 400.
func readPickerStart(w http.ResponseWriter, r *http.Request) (string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	dec := json.NewDecoder(r.Body)
	var in struct {
		Start string `json:"start"`
	}
	if err := dec.Decode(&in); err != nil {
		if errors.Is(err, io.EOF) { // no body: no start folder
			return "", true
		}
		jsonErr(w, http.StatusBadRequest, errors.New("the request body must be a JSON object"))
		return "", false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		jsonErr(w, http.StatusBadRequest, errors.New("the request body must be one JSON object"))
		return "", false
	}
	return in.Start, true
}
