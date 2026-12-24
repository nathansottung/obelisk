//go:build !guionly

package main

// scan_guard.go: a plan holds only the files recorded so far, so an archive is
// never scanned while its files are being planned or copied.
//
// Each archive is held in one of two ways: by scans (scan, and Rescan & compare)
// or by packing (plan, build, mirror, back up changes, listing exports). Any number
// of one may run at once, as before, but not one of each; a request for the other
// is refused with 409. Other archives are not affected. The handler takes the hold
// before it changes anything, and a job keeps it until its work returns, fails or
// panics. Holds are in memory, so a crash leaves nothing to clear.
//
// A plan also says how many of the archive's files it holds:
//
//   - files_total: the files the archive has on record;
//   - files_planned: those of them this plan or run holds;
//   - files_outside_scope: those outside the chosen folder or folders;
//   - files_already_packaged: (plan) those already listed in a package;
//   - files_not_needed: (back-up preview) those in scope that need no copy.
//
// It warns when the last scan of one of the archive's folders did not finish. That
// is read from the job board: a scan job records its archive and folder when it
// starts, and jobs from before that are matched by their label.

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// The two ways an archive is held, as prefixes of srcGate.readers keys.
const (
	archiveScanning = "archive-scan"
	archivePacking  = "archive-pack"
)

// Where a scan job records what it scans while it runs, and after it fails. The
// names differ from a finished job's, which the page offers to view.
const (
	scannedArchiveKey = "scanned_archive_id"
	scannedFolderKey  = "scanned_folder"
)

func archiveKey(use string, collectionID int) string {
	return fmt.Sprintf("%s:%d", use, collectionID)
}

func otherUse(use string) string {
	if use == archiveScanning {
		return archivePacking
	}
	return archiveScanning
}

// holdArchives holds every archive for use, or none when any is held the other way.
func (s *Store) holdArchives(use string, ids []int) (func(), bool) {
	s.srcGate.mu.Lock()
	defer s.srcGate.mu.Unlock()
	for _, id := range ids {
		if s.srcGate.readers[archiveKey(otherUse(use), id)] > 0 {
			return nil, false
		}
	}
	if s.srcGate.readers == nil {
		s.srcGate.readers = map[string]int{}
	}
	for _, id := range ids {
		s.srcGate.readers[archiveKey(use, id)]++
	}
	ids = append([]int(nil), ids...)
	return sync.OnceFunc(func() {
		s.srcGate.mu.Lock()
		defer s.srcGate.mu.Unlock()
		for _, id := range ids {
			key := archiveKey(use, id)
			if s.srcGate.readers[key]--; s.srcGate.readers[key] <= 0 {
				delete(s.srcGate.readers, key)
			}
		}
	}), true
}

// archiveHeld reports whether the archive is held for use now.
func (s *Store) archiveHeld(use string, collectionID int) bool {
	s.srcGate.mu.Lock()
	defer s.srcGate.mu.Unlock()
	return s.srcGate.readers[archiveKey(use, collectionID)] > 0
}

// archiveHold is one request's hold. done ends the request's part; a job started
// with runJob or runScan keeps the archive held until its work ends.
type archiveHold struct {
	app  *App
	use  string
	ids  []int
	done func()
}

func refusalArchiveScanned(made string) error {
	why := made + " made now would miss files."
	return refusal("This archive is being scanned.", why, "Wait for the scan to finish, then try again.",
		errors.New("this archive is being scanned: "+strings.ToLower(why[:1])+why[1:]+" Wait for the scan to finish, then try again"))
}

func refusalArchiveInUse() error {
	return refusal("This archive is being planned or copied.", "A scan now would change the file list that work uses.", "Wait for that job to finish, then scan again.",
		errors.New("this archive is being planned or copied: a scan now would change the file list that work uses. Wait for that job to finish, then scan again"))
}

// holdFor takes the hold, or answers 409.
func holdFor(w http.ResponseWriter, app *App, use, made string, ids ...int) (*archiveHold, bool) {
	release, ok := app.Store.holdArchives(use, ids)
	if !ok {
		err := refusalArchiveInUse()
		if use == archivePacking {
			err = refusalArchiveScanned(made)
		}
		jsonErr(w, http.StatusConflict, err)
		return nil, false
	}
	return &archiveHold{app: app, use: use, ids: ids, done: release}, true
}

// holdScan is holdFor for a scan or rescan.
func holdScan(w http.ResponseWriter, app *App, collectionID int) (*archiveHold, bool) {
	return holdFor(w, app, archiveScanning, "", collectionID)
}

// holdPacking is holdFor for work that plans or copies; made names what it makes,
// such as "A plan".
func holdPacking(w http.ResponseWriter, app *App, made string, collectionID int) (*archiveHold, bool) {
	return holdFor(w, app, archivePacking, made, collectionID)
}

// savedPlanBeforeHold is a test seam: it runs after a saved plan's archives are
// read and before they are held.
var savedPlanBeforeHold func()

// holdSavedPlan holds the archives a saved plan names. A plan that names none takes
// its files from scanned drives only, and holds nothing.
func holdSavedPlan(w http.ResponseWriter, app *App, planID int) (*archiveHold, bool) {
	var ids []int
	if p := app.Store.Plan(planID); p != nil {
		ids = p.ArchiveIDs
	}
	if savedPlanBeforeHold != nil {
		savedPlanBeforeHold()
	}
	return holdFor(w, app, archivePacking, "A plan", ids...)
}

// working is fn run under release, which is called however fn ends.
func working(release func(), fn func(func(float64, string)) (map[string]any, error)) func(func(float64, string)) (map[string]any, error) {
	return func(progress func(float64, string)) (map[string]any, error) {
		defer release()
		return fn(progress)
	}
}

// start runs fn as a job that holds the archive until fn ends. begun is called with
// the job's ID before fn.
func (h *archiveHold) start(kind, label string, begun func(jobID int), fn func(func(float64, string)) (map[string]any, error)) (map[string]any, error) {
	// Cannot be refused: the request still holds the same use.
	release, ok := h.app.Store.holdArchives(h.use, h.ids)
	if !ok {
		return nil, refusalArchiveInUse()
	}
	ids := make(chan int, 1)
	res, err := runJob(h.app, kind, label, working(release, func(progress func(float64, string)) (map[string]any, error) {
		begun(<-ids)
		return fn(progress)
	}))
	if err != nil {
		release() // no job was recorded, so none will run
		return nil, err
	}
	id, _ := res["job_id"].(int)
	ids <- id
	return res, nil
}

// runJob is runJob for work that copies the archive's files. Its result carries the
// unfinished-scan warning.
func (h *archiveHold) runJob(kind, label string, fn func(func(float64, string)) (map[string]any, error)) (map[string]any, error) {
	return h.start(kind, label, func(int) {}, func(progress func(float64, string)) (map[string]any, error) {
		var warnings []string
		for _, id := range h.ids {
			warnings = append(warnings, h.app.scanWarnings(id)...)
		}
		res, err := fn(progress)
		if res != nil && len(warnings) > 0 {
			if had, ok := res["warnings"].([]string); ok {
				warnings = append(had, warnings...)
			}
			res["warnings"] = warnings
		}
		return res, err
	})
}

// runScan is runJob for a scan of folder, or a rescan (folder ""). The job records
// which archive and folder it is scanning, so that one that does not finish is
// still known after a restart.
func (h *archiveHold) runScan(kind, label, folder string, fn func(func(float64, string)) (map[string]any, error)) (map[string]any, error) {
	return h.start(kind, label, func(jobID int) { h.app.Store.noteScanJob(jobID, h.ids[0], folder) }, fn)
}

// noteScanJob records on a running job what it scans. A failed write leaves the
// note in memory, to be written when the job ends.
func (s *Store) noteScanJob(jobID, collectionID int, folder string) {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	for _, j := range s.jobs.rows {
		if j.ID == jobID && j.Status == "RUNNING" {
			j.Result = map[string]any{scannedArchiveKey: collectionID}
			if folder != "" {
				j.Result[scannedFolderKey] = folder
			}
			_ = s.saveJobs()
			return
		}
	}
}

// scanJobs is every scan and rescan on the job board, oldest first.
func (s *Store) scanJobs() []*Job {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	var out []*Job
	for _, j := range s.jobs.rows {
		if j.Kind == "scan" || j.Kind == "reconcile" {
			out = append(out, j.snapshot())
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

// labelIs reports whether a job label is base, or base with a suffix added (its
// progress, error or scope).
func labelIs(label, base string) bool {
	return label == base || strings.HasPrefix(label, base+" — ")
}

// resultID reads an ID from a job result, as made or as read back from JSON.
func resultID(res map[string]any, key string) int {
	switch v := res[key].(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return 0
}

// unfinishedFolders is the archive's folders whose last scan did not finish. A
// finished scan of a folder, or a finished rescan of the whole archive, clears it.
// A scan still running says nothing yet.
func (a *App) unfinishedFolders(collectionID int) []string {
	coll := a.Store.Collection(collectionID)
	if coll == nil {
		return nil
	}
	folders := a.Store.FoldersOf(collectionID)
	unfinished := make([]bool, len(folders))
	for _, j := range a.Store.scanJobs() {
		if j.Status == "RUNNING" {
			continue
		}
		done := j.Status == "COMPLETED"
		archive := resultID(j.Result, scannedArchiveKey)
		if archive == 0 {
			archive = resultID(j.Result, "collection_id")
		}
		switch j.Kind {
		case "scan":
			root, _ := j.Result[scannedFolderKey].(string)
			if root == "" {
				root, _ = j.Result["path"].(string)
			}
			for i, f := range folders {
				same := archive == collectionID && normPath(root) == normPath(f.Path)
				if archive == 0 {
					same = labelIs(j.Label, "Scan "+f.Path)
				}
				if same {
					unfinished[i] = !done
				}
			}
		case "reconcile":
			if archive != collectionID && !(archive == 0 && labelIs(j.Label, "Rescan & compare "+coll.Name)) {
				continue
			}
			if scoped, _ := j.Result["scoped"].(bool); done && scoped {
				continue // only part of the archive was read again
			}
			for i := range unfinished {
				unfinished[i] = !done
			}
		}
	}
	var out []string
	for i, f := range folders {
		if unfinished[i] {
			out = append(out, f.Path)
		}
	}
	return out
}

// scanWarnings says why the archive's record of files may be short.
func (a *App) scanWarnings(collectionID int) []string {
	var out []string
	if a.Store.archiveHeld(archiveScanning, collectionID) {
		out = append(out, "This archive is being scanned, so files may be missing. Wait for the scan to finish, then try again.")
	}
	if paths := a.unfinishedFolders(collectionID); len(paths) > 0 {
		where := paths[0]
		if n := len(paths) - 1; n > 0 {
			where += fmt.Sprintf(" and %d more folder(s)", n)
		}
		out = append(out, "The last scan of "+where+" did not finish, so files may be missing. Run Rescan & compare, then try again.")
	}
	return out
}

// countFiles is the archive's files on record, and those of them outside the chosen
// folders (folderIDs, then the path prefix scope; empty means all). seen, when not
// nil, is called with each file inside.
func (a *App) countFiles(collectionID int, folderIDs []int, scope string, seen func(*File)) (total, outside int, err error) {
	paths := map[int]string{}
	for _, f := range a.Store.FoldersOf(collectionID) {
		paths[f.ID] = f.Path
	}
	chosen := map[int]bool{}
	for _, id := range folderIDs {
		chosen[id] = true
	}
	for f, ferr := range a.Store.FilesOf(collectionID) {
		if ferr != nil {
			return 0, 0, ferr
		}
		total++
		full := filepath.ToSlash(filepath.Join(paths[f.FolderID], filepath.FromSlash(f.RelPath)))
		switch {
		case len(chosen) > 0 && !chosen[f.FolderID], scope != "" && !underScopePrefix(full, scope):
			outside++
		case seen != nil:
			seen(f)
		}
	}
	return total, outside, nil
}

type planCounts struct {
	Planned  int    `json:"files_planned"`
	Total    int    `json:"files_total"`
	Already  int    `json:"files_already_packaged"`
	Outside  int    `json:"files_outside_scope"`
	FileText string `json:"files_text"`
}

// planAnswer is a new plan with its file counts and warnings. The caller still
// holds the archive, so the files counted are the ones planned from.
func (a *App) planAnswer(res *PlanResult, collectionID int, scope string) any {
	out := struct {
		*PlanResult
		*planCounts
		Warnings []string `json:"warnings,omitempty"`
	}{PlanResult: res, Warnings: a.scanWarnings(collectionID)}
	total, outside, err := a.countFiles(collectionID, nil, scope, nil)
	if err != nil {
		return out // the plan is made; only the count is left out
	}
	c := &planCounts{Total: total, Outside: outside}
	for _, p := range res.Chunks {
		c.Planned += p.FileCount
	}
	c.Already = max(total-outside-c.Planned, 0)
	c.FileText = fmt.Sprintf("%d of %d files in this plan.", c.Planned, c.Total)
	if c.Already > 0 {
		c.FileText += fmt.Sprintf(" %d already in a package.", c.Already)
	}
	if c.Outside > 0 {
		c.FileText += fmt.Sprintf(" %d outside the chosen folder.", c.Outside)
	}
	out.planCounts = c
	return out
}

type deltaCounts struct {
	Planned   int    `json:"files_planned"`
	Total     int    `json:"files_total"`
	NotNeeded int    `json:"files_not_needed"`
	Outside   int    `json:"files_outside_scope"`
	FileText  string `json:"files_text"`
}

// deltaAnswer is a back-up preview with its file counts and warnings.
func (a *App) deltaAnswer(d *BackupDelta, collectionID int, folderIDs []int, scope string) any {
	out := struct {
		*BackupDelta
		*deltaCounts
		Warnings []string `json:"warnings,omitempty"`
	}{BackupDelta: d, Warnings: a.scanWarnings(collectionID)}
	total, outside, err := a.countFiles(collectionID, folderIDs, scope, nil)
	if err != nil {
		return out
	}
	c := &deltaCounts{Planned: d.Files, Total: total, Outside: outside, NotNeeded: max(total-outside-d.Files, 0)}
	c.FileText = fmt.Sprintf("%d of %d files in this run.", c.Planned, c.Total)
	if c.NotNeeded > 0 {
		c.FileText += fmt.Sprintf(" %d need no copy.", c.NotNeeded)
	}
	if c.Outside > 0 {
		c.FileText += fmt.Sprintf(" %d outside the chosen folders.", c.Outside)
	}
	out.deltaCounts = c
	return out
}

// noteRunCounts adds to a "back up changes" job result how many of the archive's
// files the run holds. Files that failed or collided are reported by the run.
func (a *App) noteRunCounts(out map[string]any, collectionID int, folderIDs []int, scope string, planned int) {
	total, outside, err := a.countFiles(collectionID, folderIDs, scope, nil)
	if err != nil {
		return
	}
	out["files_planned"], out["files_total"], out["files_outside_scope"] = planned, total, outside
	out["files_text"] = fmt.Sprintf("%d of %d files in this run.", planned, total)
}

// notePlan adds file counts and warnings to a saved plan's response. A saved plan
// places files that a scanned drive holds, so files_planned is the files of its
// archives whose content the plan places. files is the plan's files when the
// caller has them. A plan that names no archive is left as it is.
func (a *App) notePlan(planID int, out map[string]any, files []PlanFile) map[string]any {
	plan := a.Store.Plan(planID)
	if plan == nil || len(plan.ArchiveIDs) == 0 {
		return out
	}
	var warnings []string
	for _, id := range plan.ArchiveIDs {
		warnings = append(warnings, a.scanWarnings(id)...)
	}
	if len(warnings) > 0 {
		out["warnings"] = warnings
	}
	if files == nil {
		var err error
		if files, err = a.planFiles(plan); err != nil {
			return out
		}
	}
	placed := map[string]bool{}
	for _, f := range files {
		if !f.Parked && f.Planned != "" {
			placed[f.Hash] = true
		}
	}
	planned, total, outside := 0, 0, 0
	for _, id := range plan.ArchiveIDs {
		t, o, err := a.countFiles(id, nil, plan.ScopePrefix, func(f *File) {
			if placed[f.Hash] {
				planned++
			}
		})
		if err != nil {
			return out
		}
		total, outside = total+t, outside+o
	}
	out["files_planned"], out["files_total"], out["files_outside_scope"] = planned, total, outside
	text := fmt.Sprintf("%d of %d files in this plan.", planned, total)
	if outside > 0 {
		text += fmt.Sprintf(" %d outside the chosen folder.", outside)
	}
	if rest := total - outside - planned; rest > 0 {
		text += fmt.Sprintf(" %d not on a scanned drive, or with no place in the plan.", rest)
	}
	out["files_text"] = text
	return out
}
