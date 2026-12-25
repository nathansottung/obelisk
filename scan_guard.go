//go:build !guionly

package main

// scan_guard.go: a plan holds only the files recorded so far, so an archive is
// never scanned while its files are being planned or copied.
//
// Each archive is held in one of two ways: by scans (scan, and Rescan & compare)
// or by packing (plan, build, mirror, back up changes and its preview, compiling a
// saved plan that names the archive, and the structure export). Any number of one
// may run at once, as before, but not one of each; a request for the other is
// refused with 409. Other archives are not affected. The handler takes the hold
// before it changes anything, and a job keeps it until its work returns, fails or
// panics. Holds are in memory, so a crash leaves nothing to clear.
//
// Nothing else is held: writing, burning and exporting packages already planned,
// running or exporting a saved plan, the recovery kit, the catalog export and app
// backups.
//
// A plan also says how many of the archive's files it holds:
//
//   - files_total: the files the archive has on record;
//   - files_planned: those of them this plan or run holds;
//   - files_outside_scope: those outside the chosen folder or folders;
//   - files_already_packaged: (plan) those already listed in a package;
//   - files_not_needed: (back-up preview) those in scope that need no copy.
//
// It warns when the last scan or rescan of part of a folder did not finish, or
// could not read some of it. What no scan can read is left out: system folders at
// the root of a volume, and links whose target is missing. A warning is also kept
// when a later read finds no files at all where the archive has some on record, as
// an empty folder stands where a drive is not attached. It is read from the job
// board: a scan job records
// its archive and folder or scope when it starts, and jobs from before that are
// matched by their label.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// The two ways an archive is held, as prefixes of srcGate.readers keys.
const (
	archiveScanning = "archive-scan"
	archivePacking  = "archive-pack"
)

// Where a scan job records what it scans while it runs, and after it fails (the
// names differ from a finished job's, which the page offers to view), and what a
// finished rescan could not read.
const (
	scannedArchiveKey = "scanned_archive_id"
	scannedFolderKey  = "scanned_folder"
	scannedScopeKey   = "scanned_scope"
	unreadKey         = "unread"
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
	return refusal("This archive is being planned or copied, or its file list previewed or exported.", "A scan now would change the file list that work uses.", "Wait for it to finish, then scan again.",
		errors.New("this archive is being planned or copied, or its file list previewed or exported: a scan now would change the file list that work uses. Wait for it to finish, then scan again"))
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
// The plan is read again once they are held, so that a change in between does not
// leave the archives it now names unheld.
func holdSavedPlan(w http.ResponseWriter, app *App, planID int) (*archiveHold, bool) {
	named := func() []int {
		if p := app.Store.Plan(planID); p != nil {
			return p.ArchiveIDs
		}
		return nil
	}
	for range gateRetries {
		ids := slices.Clone(named())
		if savedPlanBeforeHold != nil {
			savedPlanBeforeHold()
		}
		hold, ok := holdFor(w, app, archivePacking, "A plan", ids...)
		if !ok || slices.Equal(ids, named()) {
			return hold, ok
		}
		hold.done()
	}
	jsonErr(w, http.StatusConflict, refusal("This saved plan kept changing.", "Its archives could not be held.", "Stop editing it, then compile again.",
		errors.New("this saved plan kept changing while it was being compiled: stop editing it, then compile again")))
	return nil, false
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
	return h.runCopying(kind, label, func(int) {}, fn)
}

func (h *archiveHold) runCopying(kind, label string, begun func(jobID int), fn func(func(float64, string)) (map[string]any, error)) (map[string]any, error) {
	return h.start(kind, label, begun, func(progress func(float64, string)) (map[string]any, error) {
		var warnings []string
		for _, id := range h.ids {
			warnings = append(warnings, h.app.scanWarnings(id)...)
		}
		var last string // a finished job shows the last thing it reported
		res, err := fn(func(p float64, msg string) { last = msg; progress(p, msg) })
		if kind == "mirror" && err == nil && len(warnings) > 0 {
			progress(1, last+" Warning: "+strings.Join(warnings, " "))
		}
		if res != nil && len(warnings) > 0 {
			if had, ok := res["warnings"].([]string); ok {
				warnings = append(had, warnings...)
			}
			res["warnings"] = warnings
		}
		return res, err
	})
}

// runCopy is runJob for a copy onto a volume. The job names the archive and the
// volume from the start, so that one that does not finish is still known.
func (h *archiveHold) runCopy(kind, label string, volumeID int, fn func(func(float64, string)) (map[string]any, error)) (map[string]any, error) {
	named := map[string]any{"collection_id": h.ids[0], "volume_id": volumeID}
	return h.runCopying(kind, label, func(jobID int) { h.app.Store.noteScanJob(jobID, named) },
		func(progress func(float64, string)) (map[string]any, error) {
			res, err := fn(progress)
			if res != nil {
				res["collection_id"], res["volume_id"] = h.ids[0], volumeID
			}
			return res, err
		})
}

// runScan is runJob for a scan of folder. The job records which archive and folder
// it is scanning, so that one that does not finish is still known after a restart.
func (h *archiveHold) runScan(kind, label, folder string, fn func(func(float64, string)) (map[string]any, error)) (map[string]any, error) {
	return h.start(kind, label, func(jobID int) {
		h.app.Store.noteScanJob(jobID, map[string]any{scannedArchiveKey: h.ids[0], scannedFolderKey: folder})
	}, fn)
}

// runRescan is runScan for a rescan of the part of the archive under scope, or all
// of it when scope is "".
func (h *archiveHold) runRescan(label, scope string, fn func(func(float64, string)) (map[string]any, error)) (map[string]any, error) {
	return h.start("reconcile", label, func(jobID int) {
		h.app.Store.noteScanJob(jobID, map[string]any{scannedArchiveKey: h.ids[0], scannedScopeKey: scope})
	}, fn)
}

// noteScanJob records on a running job what it scans or copies. A failed write leaves the
// note in memory, to be written when the job ends.
func (s *Store) noteScanJob(jobID int, note map[string]any) {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	for _, j := range s.jobs.rows {
		if j.ID == jobID && j.Status == "RUNNING" {
			j.Result = note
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

// unreadCount is what one folder's scan or rescan could not read.
type unreadCount struct {
	N       int    `json:"n"`
	Walk    bool   `json:"walk,omitempty"`    // a folder may be among them
	Root    bool   `json:"root,omitempty"`    // the folder itself
	Example string `json:"example,omitempty"` // one of them
	Empty   bool   `json:"empty,omitempty"`   // no file was found in the folder
}

// unreadFolders is that for each folder, by its ID.
type unreadFolders map[string]unreadCount

// add counts one entry that could not be read. A kind that would be there at every
// scan (a link, or another thing that is not a regular file) is not counted, nor is
// a system folder.
func (u unreadFolders) add(folderID int, folder, path, kind string) {
	if kind != "walk" && kind != "stat" && kind != "hash" || inSystemFolder(folder, path) {
		return
	}
	key := strconv.Itoa(folderID)
	c := u[key]
	c.N++
	if c.Example == "" {
		c.Example = path
	}
	if kind == "walk" {
		c.Walk = true
		c.Root = c.Root || normPath(path) == normPath(folder)
	}
	u[key] = c
}

// reconcileNoting is ReconcileCollection, also counting what it could not read.
func (a *App) reconcileNoting(collectionID int, scope string, progress func(float64, string)) (*DriftReport, unreadFolders, error) {
	paths := map[int]string{}
	for _, f := range a.Store.FoldersOf(collectionID) {
		paths[f.ID] = f.Path
	}
	unread, found := unreadFolders{}, map[int]bool{}
	d, err := a.reconcileCollection(collectionID, scope, progress, func(folderID int, path, kind string) {
		if kind == "found" {
			found[folderID] = true
			return
		}
		unread.add(folderID, paths[folderID], path, settledKind(paths[folderID], path, kind))
	})
	for id := range paths {
		if !found[id] {
			key := strconv.Itoa(id)
			c := unread[key]
			c.Empty = true
			unread[key] = c
		}
	}
	return d, unread, err
}

// noteRescanRead adds to a finished rescan's result what it covered and could not
// read.
func noteRescanRead(res map[string]any, scope string, unread unreadFolders) {
	res[scannedScopeKey] = scope
	if len(unread) > 0 {
		res[unreadKey] = unread
	}
}

// fromResult reads a job result value into out, whether the result was made in
// this run or read back from the job board.
func fromResult(v, out any) {
	if b, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(b, out) // leaves out as it was when v is absent
	}
}

// scanGap is a part of a folder whose last scan left it short: it did not finish,
// or (unread.N > 0) finished without reading everything.
type scanGap struct {
	where  string
	unread unreadCount
	empty  bool // a later read found no files there
}

// gapUnder reports whether path is where, or is under it.
func gapUnder(path, where string) bool {
	return underScopePrefix(filepath.ToSlash(path), filepath.ToSlash(where))
}

// keepEmptied handles a finished read of where that found no files. When the
// archive has files on record there, what was known to be short there stays so.
func (a *App) keepEmptied(gaps []scanGap, collectionID, folderID int, where string) bool {
	under := func(g scanGap) bool { return gapUnder(g.where, where) }
	if !slices.ContainsFunc(gaps, under) {
		return false
	}
	total, outside, err := a.countFiles(collectionID, []int{folderID}, filepath.ToSlash(where), nil)
	if err == nil && total == outside {
		return false
	}
	for i := range gaps {
		if under(gaps[i]) {
			gaps[i].empty = true
		}
	}
	return true
}

// cover records that a scan of where has ended. It replaces what was known of
// where and everything under it; a wider gap stays.
func cover(gaps []scanGap, where string, done bool, unread unreadCount) []scanGap {
	gaps = slices.DeleteFunc(gaps, func(g scanGap) bool { return gapUnder(g.where, where) })
	switch {
	case !done || unread.Root:
		unread = unreadCount{}
	case unread.N == 0:
		return gaps
	}
	for i, g := range gaps {
		if !g.empty && (g.unread.N > 0) == (unread.N > 0) && gapUnder(where, g.where) {
			gaps[i].unread.N = max(g.unread.N, unread.N) // already warned about
			gaps[i].unread.Example = unread.Example
			return gaps
		}
	}
	return append(gaps, scanGap{where: where, unread: unread})
}

// scanGaps is what the archive's folders are short of. Scans and rescans still
// running say nothing yet.
func (a *App) scanGaps(collectionID int) []scanGap {
	coll := a.Store.Collection(collectionID)
	if coll == nil {
		return nil
	}
	folders := a.Store.FoldersOf(collectionID)
	gaps := make([][]scanGap, len(folders))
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
			var problems []ScanProblem
			decoded := false // only a scan of one of these folders is read
			for i, f := range folders {
				same := archive == collectionID && normPath(root) == normPath(f.Path)
				if archive == 0 {
					same = labelIs(j.Label, "Scan "+f.Path)
				}
				if !same {
					continue
				}
				if !decoded {
					fromResult(j.Result["problems"], &problems)
					decoded = true
				}
				unread := unreadFolders{}
				for _, p := range problems {
					unread.add(f.ID, root, p.Path, p.Kind)
				}
				c := unread[strconv.Itoa(f.ID)]
				_, counted := j.Result["files"]
				if done && c.N == 0 && counted && resultID(j.Result, "files") == 0 && a.keepEmptied(gaps[i], collectionID, f.ID, f.Path) {
					continue
				}
				gaps[i] = cover(gaps[i], f.Path, done, c)
			}
		case "reconcile":
			if archive != collectionID && !(archive == 0 && labelIs(j.Label, "Rescan & compare "+coll.Name)) {
				continue
			}
			scope, _ := j.Result[scannedScopeKey].(string)
			if scoped, _ := j.Result["scoped"].(bool); done && scoped && scope == "" {
				continue // from before the scope was recorded: it clears nothing
			}
			var unread unreadFolders
			fromResult(j.Result[unreadKey], &unread)
			for i, f := range folders {
				where := f.Path
				if scope != "" && !underScopePrefix(filepath.ToSlash(f.Path), scope) {
					if !underScopePrefix(scope, filepath.ToSlash(f.Path)) {
						continue // the rescan did not touch this folder
					}
					where = filepath.FromSlash(scope)
				}
				c := unread[strconv.Itoa(f.ID)]
				if done && c.N == 0 && c.Empty && a.keepEmptied(gaps[i], collectionID, f.ID, where) {
					continue
				}
				gaps[i] = cover(gaps[i], where, done, c)
			}
		}
	}
	return slices.Concat(gaps...)
}

// andMore names the first of paths, and how many others there are.
func andMore(paths []string) string {
	if n := len(paths) - 1; n > 0 {
		return paths[0] + fmt.Sprintf(" and %d more folder(s)", n)
	}
	return paths[0]
}

// scanWarnings says why the archive's record of files may be short.
func (a *App) scanWarnings(collectionID int) []string {
	var out []string
	if a.Store.archiveHeld(archiveScanning, collectionID) {
		out = append(out, "This archive is being scanned, so files may be missing. Wait for the scan to finish, then try again.")
	}
	var unfinished, unread, empty []string
	n, walk, example := 0, false, ""
	for _, g := range a.scanGaps(collectionID) {
		if g.empty {
			empty = append(empty, g.where)
			continue
		}
		if g.unread.N == 0 {
			unfinished = append(unfinished, g.where)
			continue
		}
		unread = append(unread, g.where)
		n, walk = n+g.unread.N, walk || g.unread.Walk
		if example == "" {
			example = g.unread.Example
		}
	}
	if len(empty) > 0 {
		out = append(out, "No files were found in "+andMore(empty)+" when it was last read, but the archive has files on record there, so the record may not match the folder. Check the drive and folder, then run Rescan & compare. If you emptied it on purpose, this warning goes when a later scan finds a file there.")
	}
	if len(unfinished) > 0 {
		out = append(out, "The last scan of "+andMore(unfinished)+" did not finish, so files may be missing. Run Rescan & compare, then try again.")
	}
	if n > 0 {
		what := "file"
		if n > 1 {
			what = "files"
		}
		if walk {
			what += " or folder"
			if n > 1 {
				what += "s"
			}
		}
		where := andMore(unread)
		if example != "" {
			where += " (for example " + example + ")"
		}
		out = append(out, fmt.Sprintf("%d %s could not be read in the last scan of %s, so files may be missing. Check the drive, then run Rescan & compare.", n, what, where))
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
	}{PlanResult: res, Warnings: append(res.Warnings, a.scanWarnings(collectionID)...)}
	total, outside, err := a.countFiles(collectionID, nil, scope, nil)
	if err != nil {
		return out // the plan is made; only the count is left out
	}
	c := &planCounts{Total: total, Outside: outside}
	for _, p := range res.Chunks {
		c.Planned += p.FileCount
	}
	c.Already = max(total-outside-c.Planned-res.LeftOut, 0)
	c.FileText = fmt.Sprintf("%d of %d files on record in this plan.", c.Planned, c.Total)
	if c.Already > 0 {
		c.FileText += fmt.Sprintf(" %d already in a planned or built package.", c.Already)
	}
	if res.LeftOut > 0 {
		c.FileText += fmt.Sprintf(" %d left out as links.", res.LeftOut)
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
	}{BackupDelta: d, Warnings: append(slices.Clone(d.Warnings), a.scanWarnings(collectionID)...)}
	total, outside, err := a.countFiles(collectionID, folderIDs, scope, nil)
	if err != nil {
		return out
	}
	c := &deltaCounts{Planned: d.Files, Total: total, Outside: outside, NotNeeded: max(total-outside-d.Files-d.LeftOut, 0)}
	c.FileText = fmt.Sprintf("%d of %d files on record in this run.", c.Planned, c.Total)
	if c.NotNeeded > 0 {
		c.FileText += fmt.Sprintf(" %d need no copy.", c.NotNeeded)
	}
	if d.LeftOut > 0 {
		c.FileText += fmt.Sprintf(" %d left out as links.", d.LeftOut)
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
	out["files_text"] = fmt.Sprintf("%d of %d files on record in this run.", planned, total)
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
	text := fmt.Sprintf("%d of %d files on record in this plan.", planned, total)
	if outside > 0 {
		text += fmt.Sprintf(" %d outside the chosen folder.", outside)
	}
	if rest := total - outside - planned; rest > 0 {
		text += fmt.Sprintf(" %d not on a scanned drive, or with no place in the plan.", rest)
	}
	out["files_text"] = text
	return out
}
