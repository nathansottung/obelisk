//go:build !guionly

package main

// staging.go — the staging folder: where packages are built before they are written.
//
// It is a work folder, not a backup destination. The destination guard asks who else
// may change a folder and refuses outright on macOS; none of that applies here, so
// the staging folder has its own check. What does apply is where it may be: never
// inside a source folder (CheckOutsideSources). This file only reads, except for
// CreateStaging, which makes empty folders and only on the user's explicit click.

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// StagingCheck is what is known about a staging folder path, read without changing anything.
type StagingCheck struct {
	Path   string `json:"path"`
	Status string `json:"status"` // exists, missing, file, refused, away, error
	Reason string `json:"reason,omitempty"`
	// For "missing": the folder that would be made, and how many folders above it are made too.
	Folder  string `json:"folder,omitempty"`
	Parents int    `json:"parents,omitempty"`
}

// stagingDeepest is a test seam for the drive-away answer.
var stagingDeepest = deepestExistingDir

// CheckStaging reads a staging folder path. It never creates anything.
func (s *Store) CheckStaging(path string) StagingCheck {
	display := strings.TrimSpace(path)
	out := StagingCheck{Path: display}
	if display == "" {
		out.Status, out.Reason = "error", "Enter a staging folder."
		return out
	}
	abs, err := filepath.Abs(display)
	if err != nil {
		out.Status, out.Reason = "error", fmt.Sprintf("cannot resolve %s: %v", display, err)
		return out
	}
	abs = filepath.Clean(abs)
	if st, err := os.Stat(abs); err == nil && !st.IsDir() {
		out.Status, out.Reason = "file", fmt.Sprintf("%s is a file, not a folder. Obelisk never replaces a file; choose another folder.", display)
		return out
	}
	_, missing, err := stagingDeepest(abs)
	if err != nil {
		if errors.Is(err, errNoExistingParent) {
			out.Status, out.Reason = "away", fmt.Sprintf("The drive or share for %s is not available now. Plug it in or reconnect it first; Obelisk does not make a drive.", display)
			return out
		}
		out.Status, out.Reason = "error", err.Error()
		return out
	}
	if err := s.CheckOutsideSources(abs); err != nil {
		out.Status, out.Reason = "refused", err.Error()
		return out
	}
	if len(missing) == 0 {
		out.Status = "exists"
		return out
	}
	out.Status, out.Folder, out.Parents = "missing", abs, len(missing)-1
	return out
}

func stagingRoutes(mux routeRegistrar, app *App) {
	// Read-only: what a staging folder path is, and whether it may be used.
	mux.HandleFunc("POST /api/staging/check", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.Store.CheckStaging(s(body(r), "path")))
	})
}
