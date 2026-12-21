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

// CreateStaging makes a staging folder that does not exist yet, and only that: empty folders,
// one at a time below the nearest one that exists, only once the user has confirmed the folder
// the check showed. Nothing that exists is changed, emptied or taken over, and a file at the
// path is an error. The rules on where staging may be are decided again at this moment, against
// the sources as they are now and held while the folders are made. The destination guard is
// not used: it is for backup destinations. The folders made are logged, and returned as a count.
func (s *Store) CreateStaging(path, folder string, confirmed bool) (StagingCheck, map[string]any, error) {
	c := s.CheckStaging(path)
	switch c.Status {
	case "exists":
		return c, map[string]any{"made": 0}, nil // nothing to create, and nothing is touched
	case "missing":
	default:
		return c, nil, errors.New(stagingRefusal(c))
	}
	if normPath(folder) != normPath(c.Folder) {
		return c, nil, fmt.Errorf("that confirmation was for %s, not %s; check the staging folder again", folder, c.Folder)
	}
	if !confirmed {
		return c, nil, fmt.Errorf("confirm Create this folder before Obelisk makes %s", c.Folder)
	}
	abs := c.Folder
	snap, release, err := s.reserveOutputPathSnap(abs)
	if err != nil {
		return c, nil, err
	}
	defer release()
	existing, missing, err := stagingDeepest(abs)
	if err != nil {
		return c, nil, errors.New(stagingRefusal(s.CheckStaging(path)))
	}
	root, err := os.OpenRoot(existing)
	if err != nil {
		return c, nil, fmt.Errorf("cannot open %s: %w", existing, err)
	}
	canon, err := rootCanonicalPath(root)
	if err != nil {
		root.Close()
		return c, nil, fmt.Errorf("cannot establish the real location of %s: %w; nothing was made", existing, err)
	}
	var created []string
	for _, name := range missing {
		fail := func(err error) (StagingCheck, map[string]any, error) {
			root.Close()
			return c, nil, withCreatedNote(err, removeMadeFolders(created, folderIdentities(created)))
		}
		if _, err := destRel(name); err != nil {
			return fail(err)
		}
		if err := snap.decide(filepath.Join(canon, name), c.Path); err != nil {
			return fail(err)
		}
		if err := bootstrapMkdir(root, name); err != nil {
			return fail(fmt.Errorf("cannot create the staging folder component %q: %w", name, err))
		}
		created = append(created, filepath.Join(canon, name))
		sub, err := root.OpenRoot(name)
		root.Close()
		if err != nil {
			root = nil
			return c, nil, withCreatedNote(fmt.Errorf("cannot open the new folder %q: %w", name, err), removeMadeFolders(created, folderIdentities(created)))
		}
		root = sub
		if canon, err = rootCanonicalPath(root); err != nil {
			return fail(err)
		}
		if err := snap.decide(canon, c.Path); err != nil {
			return fail(err)
		}
	}
	root.Close()
	if err := s.CheckOutsideSources(abs); err != nil {
		return c, nil, withCreatedNote(err, removeMadeFolders(created, folderIdentities(created)))
	}
	s.Log("staging", "created "+strings.Join(created, ", "))
	return s.CheckStaging(path), map[string]any{"made": len(created), "folders": created}, nil
}

// stagingRefusal is the reason a staging folder cannot be made or used, in the user's words.
func stagingRefusal(c StagingCheck) string {
	if c.Reason != "" {
		return c.Reason
	}
	return "The staging folder cannot be used."
}

func stagingRoutes(mux routeRegistrar, app *App) {
	// Read-only: what a staging folder path is, and whether it may be used.
	mux.HandleFunc("POST /api/staging/check", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.Store.CheckStaging(s(body(r), "path")))
	})
	// The user clicked "Create this folder": make the empty folder(s), nothing else.
	mux.HandleFunc("POST /api/staging/create", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		confirmed, _ := b["confirm"].(bool)
		c, made, err := app.Store.CreateStaging(s(b, "path"), s(b, "folder"), confirmed)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		made["status"], made["path"] = c.Status, c.Path
		jsonOut(w, made)
	})
}
