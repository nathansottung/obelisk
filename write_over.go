package main

// write_over.go — a package write never replaces what is already at its target.
//
// Before a plain write puts a package in <dest>/<name>, it looks at what is
// there. Four answers, each said plainly, and the write stops:
//
//   - intact:  the same build, whole: its payload and sidecars hash to what the
//     catalog records. Verify it instead; writing it again changes nothing.
//   - repair:  the same build and its data is whole, but repair files (par2) are
//     missing or damaged. Writing it again makes it whole.
//   - partial: a write of this build that stopped part-way (a payload shorter
//     than the build's, a sidecar missing, an unfinished stage), and nothing
//     there contradicts this build.
//   - other:   an earlier build of this package, or files that are not this
//     package's.
//
// Only then is the delete gate's "write-over" offered, which lists exactly the
// files it would replace and runs only after the typed word "Overwrite".

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// WriteOverError is a write that found something at its target.
type WriteOverError struct {
	State   string   `json:"state"` // intact | repair | partial | other
	Dir     string   `json:"dir"`
	Files   []string `json:"files"`
	Message string   `json:"message"`
}

func (e *WriteOverError) Error() string { return e.Message }

// inspectWriteTarget reports what is already in dir, the package's folder on
// the destination, or nil when it holds nothing.
func inspectWriteTarget(c *Chunk, dir string) *WriteOverError {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return nil
	}
	var files []string
	stage := false
	for _, e := range entries {
		files = append(files, e.Name())
		n := e.Name()
		if strings.HasPrefix(n, ".obelisk-stage") || strings.HasSuffix(n, mirrorTmpSuffix) || kindStage.match(n) {
			stage = true
		}
	}
	sort.Strings(files)
	wo := &WriteOverError{Dir: dir, Files: files}
	payload := payloadPathIn(dir, c)
	var payloadSize int64 = -1
	payloadOK := false
	if payload != "" {
		if fi, err := os.Stat(payload); err == nil && fi.Mode().IsRegular() {
			payloadSize = fi.Size()
			if payloadSize == c.EncBytes && c.EncHash != "" {
				h, err := hashFileHex(payload)
				payloadOK = err == nil && strings.EqualFold(h, c.EncHash)
			}
		}
	}
	sidecars := withoutRepairFiles(c.Sidecars)
	sidecarsOK, contradicts := len(sidecars) > 0, false
	for name, want := range sidecars {
		h, err := hashFileHex(filepath.Join(dir, name))
		switch {
		case os.IsNotExist(err):
			sidecarsOK = false
		case err != nil || !strings.EqualFold(h, want):
			sidecarsOK, contradicts = false, true
		}
	}
	there, repair := copyRecordedAt(c, dir), "" // the copy on record there; what is wrong with its repair files
	if payloadOK && sidecarsOK && !stage && (there == nil || !c.repairFilesUnrecorded(there)) {
		repair = checkRecordedRepairFiles(repairRecord(c.Sidecars), dir).problem()
	}
	switch {
	case repair != "":
		wo.State = "repair"
		wo.Message = fmt.Sprintf("%s already holds this build of %s. Its data matches and can be restored, but its repair files (par2) are %s, so damage to it could not be repaired later. Nothing was written; to make it whole, use Overwrite, which lists the %d file(s) it would replace", dir, c.Name, repair, len(files))
	case payloadOK && sidecarsOK && !stage && there == nil:
		wo.State = "intact"
		wo.Message = fmt.Sprintf("%s already holds this build of %s, intact (its payload and sidecars match the catalog), but no copy of it is recorded in this folder: the write that put it there may not have finished, or the drive did not confirm it. Nothing was written. To have it recorded, use Overwrite, which lists the %d file(s) there and writes the copy again", dir, c.Name, len(files))
	case payloadOK && sidecarsOK && !stage:
		wo.State = "intact"
		wo.Message = fmt.Sprintf("%s already holds this build of %s, intact (its payload and sidecars match the catalog). Nothing was written. Verify it instead; to write a new copy over it anyway, use Overwrite, which lists the %d file(s) it would replace", dir, c.Name, len(files))
	case !contradicts && (payloadOK || payload == "" || payloadSize < c.EncBytes):
		wo.State = "partial"
		wo.Message = fmt.Sprintf("%s holds a partial write of this build of %s from an earlier run (%d file(s); the payload is missing or short, or a sidecar is missing). Nothing was written. To write it again over what is there, use Overwrite, which lists those files", dir, c.Name, len(files))
	default:
		wo.State = "other"
		wo.Message = fmt.Sprintf("%s already holds %d file(s) that are not this build of %s (an earlier build, or other files). Nothing was written. Write to another folder, or use Overwrite, which lists those files", dir, len(files), c.Name)
	}
	return wo
}

// copyRecordedAt is the current copy of c the catalog records in dir, or nil: by the
// copy ID the folder holds, or at that path.
func copyRecordedAt(c *Chunk, dir string) *Copy {
	id, state := readCopyID(dir)
	for _, cp := range c.Copies {
		if !cp.Superseded && (state == "ok" && cp.CopyID == id || normPath(cp.Path) == normPath(dir)) {
			return &cp
		}
	}
	return nil
}

// packageWriteNames are the names a write of c puts in its folder: what its
// staged build holds for the medium, and the copy ID.
func packageWriteNames(c *Chunk) map[string]bool {
	out := map[string]bool{copyIDFile: true}
	entries, _ := os.ReadDir(c.StagedDir)
	for _, e := range entries {
		if !e.IsDir() && !stagedOnlyFile(c, e.Name()) {
			out[e.Name()] = true
		}
	}
	if c.Spanned {
		for _, sg := range c.Segments {
			out[fmt.Sprintf("%s.seg%03d", c.Name, sg.Index)] = true
		}
	}
	return out
}

// spanTapeWriteNames are the names the next tape's write of a spanned package
// may put in its folder: its own segment, the sidecars, the copy ID, and the
// par2 set (which rides the tape the plan puts it on).
func spanTapeWriteNames(c *Chunk) map[string]bool {
	out := map[string]bool{copyIDFile: true}
	for _, n := range requiredSidecars(c) {
		out[n] = true
	}
	for _, sg := range c.Segments {
		if sg.Status == "PENDING" || sg.Status == "FAILED" {
			out[fmt.Sprintf("%s.seg%03d", c.Name, sg.Index)] = true
			break
		}
	}
	entries, _ := os.ReadDir(c.StagedDir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".par2") {
			out[e.Name()] = true
		}
	}
	return out
}

// spanTargetConflict reports a tape folder that holds another set of this
// package (or files at its names that are not this set's), or nil.
func (a *App) spanTargetConflict(c *Chunk, dir string) *WriteOverError {
	p := priorBuildAt(c, dir)
	if !p.Present || (p.CopyID != "" && p.CopyID == a.Store.spanSetID(c)) {
		return nil
	}
	wo := inspectWriteTarget(c, dir)
	if wo == nil {
		return nil
	}
	wo.State = "other"
	if p.CopyID == "" {
		wo.Message = fmt.Sprintf("%s holds files of %s without a copy ID: part of a write that did not finish, another set, or other files at its names. Nothing was written. To write this tape again over what is there, use Overwrite, which lists the %d file(s) it would replace, or use another tape", dir, c.Name, len(wo.Files))
		return wo
	}
	wo.Message = fmt.Sprintf("%s holds another set of %s (or other files at its names). Nothing was written. Use another tape, or use Overwrite, which lists the %d file(s) it would replace", dir, c.Name, len(wo.Files))
	return wo
}

// writeOverResponse answers a write that found something at its target: 409,
// with what is there, so the screen can offer Verify or the gated Overwrite.
func writeOverResponse(w http.ResponseWriter, wo *WriteOverError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(409)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": wo.Message, "write_over": wo})
}
