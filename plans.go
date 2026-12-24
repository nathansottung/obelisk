package main

// plans.go — the keystone. A Plan authors a FUTURE file structure against drive
// SNAPSHOTS while the drives sit unplugged, then executes it later, serial-bound
// and in ANY order, over weeks.
//
// The whole design is content-addressed: every in-scope file is mapped BY HASH to
// a planned destination path (template routes + Events + EXIF supply the tokens),
// so a hash that lives on several drives is copied exactly ONCE — the first drive
// to carry it satisfies it; later drives merely confirm. Manual drag overrides win
// over the template and survive template edits. A dry-run compile gate refuses
// unless every file is routed (or parked) and no conflicts remain in scope.
// Execution is copy-then-hash-verify into the planned tree, re-checking each source
// file against its snapshot hash as it reads (a mismatch loudly flags a drive that
// drifted from its snapshot and skips the file — never guessed), resumable across
// restarts via the persisted Satisfied set. Sources are strictly read-only and are
// never wiped; the destination is only ever created under DestinationRoot.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---- mapping (hash → planned path) -------------------------------------

// PlanDrive is one drive that physically holds a plan file (by its snapshot).
type PlanDrive struct {
	VolumeID int    `json:"volume_id"`
	Serial   string `json:"serial,omitempty"`
	Label    string `json:"label,omitempty"`
	RelPath  string `json:"rel_path"`
}

// PlanFile is one unique content hash in a plan's scope: where it lives (across
// drives), what it would be routed to, and whether it's already satisfied.
type PlanFile struct {
	Hash       string      `json:"hash"`
	RelPath    string      `json:"rel_path"` // representative source path (for {orig_name})
	SizeBytes  int64       `json:"size_bytes"`
	Role       string      `json:"role,omitempty"`
	Planned    string      `json:"planned,omitempty"` // "" = unrouted
	Overridden bool        `json:"overridden,omitempty"`
	Parked     bool        `json:"parked,omitempty"`
	Satisfied  bool        `json:"satisfied,omitempty"`
	Drives     []PlanDrive `json:"drives"`
}

// planFiles enumerates a plan's file universe from the drive snapshots, deduped by
// content hash, each enriched with its planned destination path. For a COMPILED/
// EXECUTING plan the frozen Mapping is authoritative; for a DRAFT the path is
// routed live (manual overrides always win).
func (a *App) planFiles(plan *Plan) ([]PlanFile, error) {
	m, err := a.Store.PlanMaps(plan.ID)
	if err != nil {
		return nil, err
	}
	return retrySnapshotRead(func() ([]PlanFile, error) { return a.planFilesWith(plan, m) })
}

// planFilesWith is planFiles with the plan's maps already read.
func (a *App) planFilesWith(plan *Plan, m *PlanMaps) ([]PlanFile, error) {
	frozen := plan.Status == PlanCompiled || plan.Status == PlanExecuting

	// In-scope hashes (empty archive scope = every snapshot file). An optional folder-
	// tree scope (ScopePrefix) narrows the universe to files under a path prefix within
	// the scoped archive(s) — the content-addressed analogue of the mirror/backup scope.
	useScope := len(plan.ArchiveIDs) > 0
	scope := map[string]bool{}
	if useScope {
		folderPath := map[int]string{}
		if plan.ScopePrefix != "" {
			for _, aid := range plan.ArchiveIDs {
				for _, fo := range a.Store.FoldersOf(aid) {
					folderPath[fo.ID] = fo.Path
				}
			}
		}
		for _, aid := range plan.ArchiveIDs {
			for f, err := range a.Store.FilesOf(aid) {
				if err != nil {
					return nil, err
				}
				if f.Hash == "" {
					continue
				}
				if plan.ScopePrefix != "" {
					full := filepath.ToSlash(filepath.Join(folderPath[f.FolderID], filepath.FromSlash(f.RelPath)))
					if !underScopePrefix(full, plan.ScopePrefix) {
						continue
					}
				}
				scope[f.Hash] = true
			}
		}
	}
	// hash → event / role, from archive files (content-addressed metadata).
	hashEvent := map[string]int{}
	hashRole := map[string]string{}
	for f, err := range a.Store.AllFiles() {
		if err != nil {
			return nil, err
		}
		if f.Hash == "" {
			continue
		}
		if f.EventID != 0 && hashEvent[f.Hash] == 0 {
			hashEvent[f.Hash] = f.EventID
		}
		if f.Role != "" && hashRole[f.Hash] == "" {
			hashRole[f.Hash] = f.Role
		}
	}

	type acc struct {
		pf     PlanFile
		shotAt time.Time
		serial string
	}
	byHash := map[string]*acc{}
	for _, snap := range a.Store.VolumeSnapshots() {
		for sf, err := range a.Store.SnapshotFiles(snap.VolumeID) {
			if err != nil {
				return nil, err
			}
			if sf.Hash == "" || (useScope && !scope[sf.Hash]) {
				continue
			}
			ac := byHash[sf.Hash]
			if ac == nil {
				ac = &acc{pf: PlanFile{Hash: sf.Hash, RelPath: sf.RelPath, SizeBytes: sf.SizeBytes, Role: sf.Role},
					shotAt: sf.ShotAt, serial: sf.CameraSerial}
				byHash[sf.Hash] = ac
			} else {
				if sf.RelPath < ac.pf.RelPath { // lexically-smallest = stable representative
					ac.pf.RelPath = sf.RelPath
				}
				if ac.pf.Role == "" {
					ac.pf.Role = sf.Role
				}
				if ac.shotAt.IsZero() {
					ac.shotAt = sf.ShotAt
				}
				if ac.serial == "" {
					ac.serial = sf.CameraSerial
				}
			}
			ac.pf.Drives = append(ac.pf.Drives, PlanDrive{VolumeID: snap.VolumeID, Serial: snap.Serial, Label: snap.Label, RelPath: sf.RelPath})
		}
	}

	tmpl := a.Store.Template(plan.TemplateID)
	reg := a.formatRegistry()
	events := map[int]*Event{}
	for _, e := range a.Store.Events(0) {
		events[e.ID] = e
	}

	out := make([]PlanFile, 0, len(byHash))
	for h, ac := range byHash {
		pf := ac.pf
		pf.Parked = m.Parked[h]
		pf.Satisfied = m.Satisfied[h]
		if ov, ok := m.Overrides[h]; ok {
			pf.Planned, pf.Overridden = normalisePlanned(ov), true
		} else if frozen {
			pf.Planned = m.Mapping[h]
		} else if tmpl != nil {
			role := pf.Role
			if role == "" {
				if role = hashRole[h]; role == "" {
					role, _ = classifyRole(reg, pf.RelPath)
				}
			}
			f := &File{RelPath: pf.RelPath, Role: role, ShotAt: ac.shotAt, CameraSerial: ac.serial, EventID: hashEvent[h]}
			if dest, ok := routeForFile(tmpl, reg, f, events[hashEvent[h]]); ok {
				pf.Planned = normalisePlanned(dest)
			}
		}
		out = append(out, pf)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Planned != out[j].Planned {
			return out[i].Planned < out[j].Planned
		}
		return out[i].RelPath < out[j].RelPath
	})
	return out, nil
}

// PlanUnrouted lists the files a plan cannot place — the bucket the operator clears
// by editing routes, dragging, or parking before the plan can compile.
func (a *App) planUnrouted(files []PlanFile) []PlanFile {
	var out []PlanFile
	for _, f := range files {
		if f.Planned == "" && !f.Parked {
			out = append(out, f)
		}
	}
	return out
}

// planStatusSeverity ranks a plan node's rollup: PENDING outranks SATISFIED so a
// folder with any un-copied file shows as pending.
func planStatusSeverity(s string) int {
	if s == "PENDING" {
		return 1
	}
	return 0
}

// planTree computes one browsable level of a plan's VIRTUAL destination tree —
// built entirely from the mapping, never the disk — colored by satisfied/pending.
// dirPath "" is the destination root. Unrouted/parked files are excluded (they live
// in the Unrouted bucket, not the tree).
func (a *App) planTree(plan *Plan, dirPath string) (TreemapResult, error) {
	files, err := a.planFiles(plan)
	if err != nil {
		return TreemapResult{}, err
	}
	res := TreemapResult{Name: plan.Name, Path: dirPath, ColorBy: "plan", StatusBytes: map[string]int64{}}
	P := strings.TrimRight(filepath.ToSlash(dirPath), "/")
	nP := normPath(P)
	atRoot := P == ""

	children := map[string]*treemapAgg{}
	get := func(key, name, cpath string, isDir bool) *treemapAgg {
		ag := children[key]
		if ag == nil {
			ag = &treemapAgg{name: name, path: cpath, isDir: isDir, worstSev: -1, statusBytes: map[string]int64{}}
			children[key] = ag
		}
		return ag
	}
	for _, f := range files {
		if f.Planned == "" || f.Parked {
			continue
		}
		full := filepath.ToSlash(f.Planned)
		var childName, childPath string
		var childIsDir bool
		if atRoot {
			if i := strings.IndexByte(full, '/'); i >= 0 {
				childName, childPath, childIsDir = full[:i], full[:i], true
			} else {
				childName, childPath, childIsDir = full, full, false
			}
		} else {
			nFull := normPath(full)
			if nFull != nP && !strings.HasPrefix(nFull, nP+"/") {
				continue
			}
			if len(full) <= len(P)+1 {
				continue
			}
			rest := full[len(P)+1:]
			if i := strings.IndexByte(rest, '/'); i >= 0 {
				childName, childPath, childIsDir = rest[:i], P+"/"+rest[:i], true
			} else {
				childName, childPath, childIsDir = rest, full, false
			}
		}
		st := "PENDING"
		if f.Satisfied {
			st = "SATISFIED"
		}
		res.Size += f.SizeBytes
		res.Files++
		res.StatusBytes[st] += f.SizeBytes
		ag := get(normPath(childPath), childName, childPath, childIsDir)
		ag.size += f.SizeBytes
		ag.statusBytes[st] += f.SizeBytes
		if childIsDir {
			ag.files++
		} else {
			ag.files = 1
		}
		if sv := planStatusSeverity(st); sv > ag.worstSev {
			ag.worstSev, ag.worst = sv, st
		}
	}

	all := make([]*treemapAgg, 0, len(children))
	for _, ag := range children {
		all = append(all, ag)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].size != all[j].size {
			return all[i].size > all[j].size
		}
		return all[i].name < all[j].name
	})
	for _, ag := range all {
		res.Children = append(res.Children, ag.node())
	}
	res.Crumbs = snapshotCrumbs(plan.Name, P)
	return res, nil
}

// ---- overrides (drag) & park -------------------------------------------

// uncompileLocked-style helper: any edit to a compiled plan reverts it to DRAFT so
// the frozen mapping can't drift from the operator's intent (recompile required).
func (a *App) touchPlanDraft(plan *Plan, ch *PlanChange) {
	if plan.Status == PlanCompiled {
		plan.Status = PlanDraft
		ch.ClearMapping = true
		plan.CompiledAt = nil
	}
}

// SetOverride records (or clears) a manual placement for a hash — the persist of a
// drag in the virtual tree. Empty dest clears the override. Reverts a compiled plan
// to draft. dest is a planned rel path (folder ending in "/" appends the filename).
func (a *App) SetOverride(planID int, hash, dest string) error {
	plan := a.Store.Plan(planID)
	if plan == nil {
		return fmt.Errorf("plan not found")
	}
	dest = strings.TrimSpace(filepath.ToSlash(dest))
	var ch PlanChange
	a.touchPlanDraft(plan, &ch)
	if dest != "" {
		if strings.HasSuffix(dest, "/") { // dropped onto a folder — keep the filename
			rel, err := planRelForHash(a, plan, hash)
			if err != nil {
				return err
			}
			dest += path.Base(rel)
		}
		if _, err := planRel(dest); err != nil {
			return fmt.Errorf("%q is not a path inside the plan's destination: %w", dest, err)
		}
	}
	ch.Overrides = map[string]string{hash: dest} // empty clears it
	return a.Store.ChangePlan(plan, ch)
}

// MoveFolder re-homes every file currently planned under srcPrefix to dstPrefix (a
// folder drag), writing per-hash overrides so it survives template edits.
func (a *App) MoveFolder(planID int, srcPrefix, dstPrefix string) (int, error) {
	plan := a.Store.Plan(planID)
	if plan == nil {
		return 0, fmt.Errorf("plan not found")
	}
	srcPrefix = strings.Trim(filepath.ToSlash(srcPrefix), "/")
	dstPrefix = strings.Trim(filepath.ToSlash(dstPrefix), "/")
	if srcPrefix == "" {
		return 0, fmt.Errorf("source folder required")
	}
	if dstPrefix != "" {
		if _, err := planRel(dstPrefix); err != nil {
			return 0, fmt.Errorf("%q is not a folder inside the plan's destination: %w", dstPrefix, err)
		}
	}
	files, err := a.planFiles(plan)
	if err != nil {
		return 0, err
	}
	ch := PlanChange{Overrides: map[string]string{}}
	a.touchPlanDraft(plan, &ch)
	n := 0
	for _, f := range files {
		if f.Planned == "" {
			continue
		}
		p := strings.Trim(f.Planned, "/")
		if p == srcPrefix || strings.HasPrefix(p, srcPrefix+"/") {
			rest := strings.TrimPrefix(p, srcPrefix)
			ch.Overrides[f.Hash] = strings.Trim(dstPrefix+rest, "/")
			n++
		}
	}
	if err := a.Store.ChangePlan(plan, ch); err != nil {
		return 0, err
	}
	return n, nil
}

// SetParked marks/unmarks a hash as parked (deliberately left out of this move).
func (a *App) SetParked(planID int, hash string, parked bool) error {
	plan := a.Store.Plan(planID)
	if plan == nil {
		return fmt.Errorf("plan not found")
	}
	ch := PlanChange{Parked: map[string]bool{hash: parked}}
	a.touchPlanDraft(plan, &ch)
	return a.Store.ChangePlan(plan, ch)
}

func planRelForHash(a *App, plan *Plan, hash string) (string, error) {
	files, err := a.planFiles(plan)
	if err != nil {
		return "", err
	}
	for _, f := range files {
		if f.Hash == hash {
			if f.Planned != "" {
				return f.Planned, nil
			}
			return f.RelPath, nil
		}
	}
	return hash, nil
}

// ---- compile gate + report ---------------------------------------------

// DriveWorkload is one source drive's share of a compiled plan.
type DriveWorkload struct {
	VolumeID        int    `json:"volume_id"`
	Serial          string `json:"serial,omitempty"`
	Label           string `json:"label"`
	Files           int    `json:"files"`
	Bytes           int64  `json:"bytes"`
	TopOverlapLabel string `json:"top_overlap_label,omitempty"`
	TopOverlapFiles int    `json:"top_overlap_files,omitempty"`
}

// PlanReport is the dry-run compile summary: whether the plan can compile, the
// totals, per-source-drive workload, and how much is saved by cross-drive overlap.
type PlanReport struct {
	PlanID      int             `json:"plan_id"`
	Compilable  bool            `json:"compilable"`
	Files       int             `json:"files"`
	Bytes       int64           `json:"bytes"`
	Unrouted    int             `json:"unrouted"`
	Parked      int             `json:"parked"`
	Conflicts   int             `json:"conflicts"`
	DedupeFiles int             `json:"dedupe_files"`
	DedupeBytes int64           `json:"dedupe_bytes"`
	Drives      []DriveWorkload `json:"drives"`
	Notes       []string        `json:"notes,omitempty"`
}

// scopeOpenConflicts counts unresolved conflicts across the plan's archive scope.
func (a *App) scopeOpenConflicts(plan *Plan) int {
	if len(plan.ArchiveIDs) == 0 {
		return a.Store.OpenConflictCount(0)
	}
	n := 0
	for _, aid := range plan.ArchiveIDs {
		n += a.Store.OpenConflictCount(aid)
	}
	return n
}

// planReportFrom builds the compile report from an already-computed file list.
func (a *App) planReportFrom(plan *Plan, files []PlanFile) PlanReport {
	rep := PlanReport{PlanID: plan.ID}
	rep.Conflicts = a.scopeOpenConflicts(plan)

	drive := map[int]*DriveWorkload{}
	label := map[int]string{}
	pair := map[int]map[int]int{} // volID → peerVolID → shared planned files
	for _, f := range files {
		if f.Parked {
			rep.Parked++
			continue
		}
		if f.Planned == "" {
			rep.Unrouted++
			continue
		}
		rep.Files++
		rep.Bytes += f.SizeBytes
		if len(f.Drives) > 1 {
			rep.DedupeFiles++
			rep.DedupeBytes += f.SizeBytes
		}
		for _, d := range f.Drives {
			w := drive[d.VolumeID]
			if w == nil {
				w = &DriveWorkload{VolumeID: d.VolumeID, Serial: d.Serial, Label: d.Label}
				drive[d.VolumeID] = w
				label[d.VolumeID] = d.Label
			}
			w.Files++
			w.Bytes += f.SizeBytes
		}
		for i := 0; i < len(f.Drives); i++ {
			for j := 0; j < len(f.Drives); j++ {
				if i == j {
					continue
				}
				m := pair[f.Drives[i].VolumeID]
				if m == nil {
					m = map[int]int{}
					pair[f.Drives[i].VolumeID] = m
				}
				m[f.Drives[j].VolumeID]++
			}
		}
	}
	for id, w := range drive {
		for peer, n := range pair[id] {
			if n > w.TopOverlapFiles {
				w.TopOverlapFiles, w.TopOverlapLabel = n, label[peer]
			}
		}
		rep.Drives = append(rep.Drives, *w)
	}
	sort.Slice(rep.Drives, func(i, j int) bool {
		if rep.Drives[i].Files != rep.Drives[j].Files {
			return rep.Drives[i].Files > rep.Drives[j].Files
		}
		return rep.Drives[i].Label < rep.Drives[j].Label
	})
	rep.Compilable = rep.Unrouted == 0 && rep.Conflicts == 0
	for _, w := range rep.Drives {
		note := fmt.Sprintf("%s owes %s files / %s", orDash(w.Label), commaInt(w.Files), humanBytes(w.Bytes))
		if w.TopOverlapFiles > 0 {
			note += fmt.Sprintf(" · %s satisfied by overlap with %s", commaInt(w.TopOverlapFiles), w.TopOverlapLabel)
		}
		rep.Notes = append(rep.Notes, note)
	}
	return rep
}

// PlanPreview returns the live compile report for a plan without freezing anything.
func (a *App) PlanPreview(planID int) (PlanReport, error) {
	plan := a.Store.Plan(planID)
	if plan == nil {
		return PlanReport{}, fmt.Errorf("plan not found")
	}
	files, err := a.planFiles(plan)
	if err != nil {
		return PlanReport{}, err
	}
	return a.planReportFrom(plan, files), nil
}

// CompilePlan runs the dry-run gate: it compiles only when unrouted == 0 (parked
// excepted) and no unresolved conflicts sit in scope. On success it FREEZES the
// hash → path mapping so the plan is stable against later template edits.
func (a *App) CompilePlan(planID int) (PlanReport, error) {
	plan := a.Store.Plan(planID)
	if plan == nil {
		return PlanReport{}, fmt.Errorf("plan not found")
	}
	// Recompute from scratch (draft view) even if previously compiled.
	var revert PlanChange
	if plan.Status == PlanCompiled {
		plan.Status = PlanDraft
		revert.ClearMapping = true
	}
	files, err := a.planFiles(plan)
	if err != nil {
		return PlanReport{}, err
	}
	rep := a.planReportFrom(plan, files)
	if !rep.Compilable {
		return rep, a.Store.ChangePlan(plan, revert)
	}
	mapping := make(map[string]string, rep.Files)
	var outside []string
	for _, f := range files {
		if f.Parked || f.Planned == "" {
			continue
		}
		if _, err := planRel(f.Planned); err != nil {
			outside = append(outside, f.Planned)
			continue
		}
		mapping[f.Hash] = f.Planned
	}
	if shared := mappingCollisions(mapping); len(shared) > 0 {
		if err := a.Store.ChangePlan(plan, revert); err != nil {
			return rep, err
		}
		shown := shared
		if len(shown) > 3 {
			shown = shown[:3]
		}
		return rep, fmt.Errorf("plan %q not compiled: %d planned file(s) would share the same path with another file (%s; letter case and accents count as the same). Neither would be placed. Change the template route so each file has its own name, then compile again", plan.Name, len(shared), strings.Join(shown, ", "))
	}
	if len(outside) > 0 {
		if err := a.Store.ChangePlan(plan, revert); err != nil {
			return rep, err
		}
		sort.Strings(outside)
		shown := outside
		if len(shown) > 3 {
			shown = shown[:3]
		}
		return rep, fmt.Errorf("plan %q not compiled: %d planned path(s) are not inside the destination (%s). Fix the template route or the placement, then compile again", plan.Name, len(outside), strings.Join(shown, ", "))
	}
	now := time.Now().UTC()
	plan.Status, plan.CompiledAt = PlanCompiled, &now
	if err := a.Store.ChangePlan(plan, PlanChange{Mapping: mapping}); err != nil {
		return rep, err
	}
	a.Store.Log("plan", fmt.Sprintf("plan %q compiled: %d files (%s), %d de-duped",
		plan.Name, rep.Files, humanBytes(rep.Bytes), rep.DedupeFiles))
	return rep, nil
}

// ---- destination pre-adopt ---------------------------------------------

// AdoptDestination scans an already-partially-populated destination root and marks
// any plan hash already present there as satisfied (by content), so an interrupted
// or hand-started move isn't redone. Read-only toward the destination.
func (a *App) AdoptDestination(planID int, progress func(float64, string)) (map[string]any, error) {
	plan := a.Store.Plan(planID)
	if plan == nil {
		return nil, fmt.Errorf("plan not found")
	}
	m, err := a.Store.PlanMaps(plan.ID)
	if err != nil {
		return nil, err
	}
	if len(m.Mapping) == 0 {
		return nil, fmt.Errorf("compile the plan before adopting its destination")
	}
	root := plan.DestinationRoot
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return map[string]any{"present": 0, "note": "destination does not exist yet — nothing to adopt"}, nil
	}
	want := map[string]bool{}
	for h := range m.Mapping {
		want[h] = true
	}
	var paths []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipDockDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		paths = append(paths, p)
		return nil
	})
	present := 0
	newly := map[string]bool{}
	parallelHash(paths, func(int) {}, func(_, sha, _ string, _ int64, _ time.Time) {
		if want[sha] && !m.Satisfied[sha] {
			m.Satisfied[sha], newly[sha] = true, true
			present++
		}
	})
	if _, err := a.Store.EditPlan(plan.ID, PlanChange{Satisfied: newly}, nil); err != nil {
		return nil, err
	}
	a.Store.Log("plan", fmt.Sprintf("plan %q: adopted %d already-present destination file(s)", plan.Name, present))
	cov, err := a.PlanCoverage(plan)
	if err != nil {
		return nil, err
	}
	return map[string]any{"present": present, "coverage": cov}, nil
}

// ---- execution ---------------------------------------------------------

// PlanExecResult is one drive's execution outcome.
type PlanExecResult struct {
	PlanID       int          `json:"plan_id"`
	VolumeID     int          `json:"volume_id"`
	Drive        string       `json:"drive"`
	Copied       int          `json:"copied"`
	Confirmed    int          `json:"confirmed"` // already satisfied by an earlier drive
	Bytes        int64        `json:"bytes"`
	DriveDiffers int          `json:"drive_differs"` // source bytes != snapshot hash — skipped to review
	Unreadable   int          `json:"unreadable"`
	Failed       int          `json:"failed"`          // the destination did not take the copy, or did not confirm it is stored: not credited
	Adopted      int          `json:"adopted"`         // already at its planned path with the planned content: credited, not copied
	Refused      int          `json:"refused"`         // planned path not confined to the destination, or already taken
	Notes        []string     `json:"notes,omitempty"` // destination notes (e.g. permissions not checked)
	Coverage     PlanCoverage `json:"coverage"`
	Message      string       `json:"message"`
}

// ExecutePlanFromDrive runs the compiled plan's pending work that THIS docked drive
// can supply. It copies each pending file the drive holds into its planned path via
// copy-then-hash-verify, re-checking the source against its snapshot hash as it
// reads (a mismatch flags the drive as differing from its snapshot and skips the
// file). Any-order and resumable: a hash already satisfied by an earlier drive is
// confirmed, not recopied. Sources are read-only; only the destination is written.
func (a *App) ExecutePlanFromDrive(planID int, mountPath, serial string, progress func(float64, string)) (out *PlanExecResult, err error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	plan := a.Store.Plan(planID)
	if plan == nil {
		return nil, fmt.Errorf("plan not found")
	}
	if plan.Status != PlanCompiled && plan.Status != PlanExecuting {
		return nil, fmt.Errorf("plan %q is %s — compile it before executing", plan.Name, plan.Status)
	}
	m, err := a.Store.PlanMaps(plan.ID)
	if err != nil {
		return nil, err
	}
	// A plan compiled before paths were checked for sharing is checked here.
	if shared := mappingCollisions(m.Mapping); len(shared) > 0 {
		return nil, fmt.Errorf("plan %q puts %d file(s) at the same path as another file (%s); compile it again", plan.Name, len(shared), shared[0])
	}
	if strings.TrimSpace(plan.DestinationRoot) == "" {
		return nil, fmt.Errorf("plan has no destination_root")
	}
	if fi, err := os.Stat(mountPath); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("cannot read source drive %s", mountPath)
	}

	serial = strings.TrimSpace(serial)
	part := partitionIDAt(mountPath)
	var vol *Volume
	if serial != "" || part != "" {
		vol = a.Store.VolumeByIdentity(serial, part)
	}
	if vol == nil {
		if id, err := resolveDeviceIdentity(mountPath); err == nil && (id.Serial != "" || id.Partition != "") {
			vol = a.Store.VolumeByIdentity(id.Serial, id.Partition)
		}
	}
	if vol == nil {
		return nil, fmt.Errorf("this drive isn't a known volume — dock-ingest it first so it has a snapshot")
	}
	snap := a.Store.VolumeSnapshot(vol.ID)
	if snap == nil {
		return nil, fmt.Errorf("no snapshot for %s — dock-ingest the drive first", vol.Label)
	}

	// The destination is written only through the destination guard: it is opened
	// and checked against every registered source by its real identity, every
	// write goes through that handle, and a missing folder must have been created
	// (and a shared one chosen) by the user first.
	dest, err := a.Store.AuthorizeDestination(plan.DestinationRoot)
	if err != nil {
		return nil, err
	}
	defer dest.Close()
	res := &PlanExecResult{PlanID: plan.ID, VolumeID: vol.ID, Drive: vol.Label}
	res.Notes = dest.Notes()
	logDestinationNotes(a.Store, "plan", dest, 0)
	known := len(res.Notes)
	// The destination must be on the plan's volume, by the rules of a write.
	driveRead, driveUnconfirmed, sources, err := a.planDrive(plan, mountPath)
	if err != nil {
		return nil, err
	}
	a.ensurePlanDestVolume(plan, driveRead, sources)
	// The run's start is saved before anything is copied: the destination volume,
	// so a run that stops here does not make another, and the executing status.
	// The run changes only these fields of the stored header, so a change made
	// while it runs (a close, a new scope) is kept.
	destVol := plan.DestVolumeID
	if plan, err = a.Store.EditPlan(plan.ID, PlanChange{}, func(p *Plan) {
		p.DestVolumeID = destVol
		if p.Status == PlanCompiled {
			p.Status = PlanExecuting
		}
	}); err != nil {
		return nil, err
	}
	a.Store.BeginBatch()
	defer endBatchInto(a.Store, &err)
	defer logDestinationNotes(a.Store, "plan", dest, known)
	// The hashes this run marks satisfied, saved every few copies and at the end.
	newly := map[string]bool{}
	persist := func(edit func(p *Plan)) error {
		p, err := a.Store.EditPlan(plan.ID, PlanChange{Satisfied: newly}, edit)
		if err == nil {
			plan, newly = p, map[string]bool{}
		}
		return err
	}
	satisfy := func(h string) { m.Satisfied[h], newly[h] = true, true }

	th := &throttler{bps: cfg.ThrottleMbps * 1e6, start: time.Now()}
	var refs []ChunkFileRef
	// Deterministic order so resume is stable and progress reads sensibly.
	work, err := retrySnapshotRead(func() ([]SnapFile, error) { return a.Store.SnapshotFileList(vol.ID) })
	if err != nil {
		return nil, err
	}
	sort.Slice(work, func(i, j int) bool { return work[i].RelPath < work[j].RelPath })
	total := len(work)
	// unplace takes back what this run marked as placed, when its copies are not recorded.
	unplace := func(stop error) error {
		undo := map[string]bool{}
		for _, r := range refs {
			undo[r.Hash] = false
		}
		if _, err := a.Store.EditPlan(plan.ID, PlanChange{Satisfied: undo}, nil); err != nil {
			return errors.Join(stop, err)
		}
		return stop
	}
	for i, sf := range work {
		if sf.Hash == "" {
			continue
		}
		planned, ok := m.Mapping[sf.Hash]
		if !ok {
			continue // not in this plan (parked / unrouted / out of scope)
		}
		progress(0.02+float64(i)/float64(maxInt(total, 1))*0.94, progStats(res.Bytes, 0, int64(res.Copied), int64(total), "executing "+sf.RelPath))
		if m.Satisfied[sf.Hash] {
			res.Confirmed++ // an earlier drive already placed this content
			continue
		}
		// Both paths come from the catalog or an imported plan; each must stay
		// inside its root.
		srcRel, serr := planRel(sf.RelPath)
		rel, perr := planRel(planned)
		if serr != nil || perr != nil {
			res.Refused++
			a.Store.Log("plan", fmt.Sprintf("refused %s → %q: the path is not inside its folder (%v)", sf.RelPath, planned, errors.Join(serr, perr)))
			continue
		}
		src := filepath.Join(mountPath, filepath.FromSlash(srcRel))
		// Copy-then-verify into a new file only. The source is re-checked against
		// its snapshot hash as it streams, and an existing file at the planned
		// path is never replaced.
		var meta *fileMeta
		if fi, serr := os.Stat(src); serr == nil {
			meta = &fileMeta{mode: fi.Mode().Perm()}
		}
		_, n, err := copyVerifyNewToRoot(dest, src, rel, sf.Hash, meta, th, func(int64) {})
		switch {
		case errors.Is(err, errSourceDiffers):
			res.DriveDiffers++
			a.Store.Log("plan", fmt.Sprintf("%s DIFFERS FROM ITS SNAPSHOT at %s — skipped to review", vol.Label, sf.RelPath))
			continue
		case errors.Is(err, fs.ErrExist):
			// Never replaced. If it is exactly the planned content (a run that
			// placed it and stopped before recording it, say), it is credited:
			// it is only read for that.
			if h, herr := dest.HashRel(rel); herr == nil && strings.EqualFold(h, sf.Hash) {
				if ferr := dest.flushPresent(rel, nil, false); ferr != nil {
					res.Failed++
					a.Store.Log("plan", fmt.Sprintf("%s: not credited: the planned content is at %s, but the drive did not confirm that it is stored: %v", sf.RelPath, rel, ferr))
					continue
				}
				satisfy(sf.Hash)
				res.Adopted++
				if fi, serr := dest.Stat(rel); serr == nil {
					refs = append(refs, ChunkFileRef{RelPath: rel, SizeBytes: fi.Size(), Hash: sf.Hash})
				}
				continue
			}
			res.Refused++
			a.Store.Log("plan", fmt.Sprintf("refused %s: a different file is already at %s and is never replaced. Move it aside and run the plan again", sf.RelPath, rel))
			continue
		case err != nil:
			if stop := a.stopOnDestinationChange("plan", err, res.Copied); stop != nil {
				// This run's copies are not recorded: they are no longer known to
				// be in the folder that was checked.
				return nil, unplace(stop)
			}
			if errors.Is(err, errCopySource) {
				res.Unreadable++
			} else {
				res.Failed++
			}
			a.Store.Log("plan", fmt.Sprintf("%s: not copied to %s: %v", sf.RelPath, rel, err))
			continue
		}
		satisfy(sf.Hash)
		res.Copied++
		res.Bytes += n
		refs = append(refs, ChunkFileRef{RelPath: rel, SizeBytes: n, Hash: sf.Hash})
		if res.Copied%25 == 0 {
			if err := persist(nil); err != nil { // periodic persist → resumable mid-drive
				return nil, err
			}
		}
	}

	if len(refs) > 0 {
		if err := a.recheckDrive(plan.DestVolumeID, plan.DestinationRoot, sources, driveRead); err != nil {
			return nil, unplace(err)
		}
	}
	a.recordPlanDestCopies(plan, refs, driveUnconfirmed)
	var finish func(p *Plan)
	if cov, _ := a.planCoverageWith(m); cov.Pct >= 100 {
		now := time.Now().UTC()
		finish = func(p *Plan) {
			if p.Status == PlanExecuting {
				p.Status, p.ClosedAt = PlanClosed, &now
			}
		}
	}
	if err := persist(finish); err != nil {
		return nil, err
	}
	if res.Coverage, err = a.PlanCoverage(plan); err != nil {
		return nil, err
	}
	res.Message = fmt.Sprintf("%s: copied %d, confirmed %d, %d differ from snapshot. Plan %q %.0f%% complete.",
		vol.Label, res.Copied, res.Confirmed, res.DriveDiffers, plan.Name, res.Coverage.Pct)
	if res.Adopted > 0 {
		res.Message += fmt.Sprintf(" %d file(s) were already in place with the planned content and are credited.", res.Adopted)
	}
	if res.Refused > 0 {
		res.Message += fmt.Sprintf(" %d file(s) refused (a path outside the destination, or a file already there); see the log.", res.Refused)
	}
	if res.Failed > 0 {
		res.Message += fmt.Sprintf(" %d file(s) were not credited: the destination did not take them or did not confirm that they are stored. See the log, check the drive, then run the plan again.", res.Failed)
	}
	if res.Unreadable > 0 {
		res.Message += fmt.Sprintf(" %d file(s) could not be read from %s; see the log.", res.Unreadable, vol.Label)
	}
	res.Notes = dest.Notes()
	if len(res.Coverage.RemainingDrives) > 0 {
		res.Message += " Remaining files live on: " + strings.Join(res.Coverage.RemainingDrives, ", ") + "."
	}
	a.Store.Log("plan", res.Message)
	return res, nil
}

// normalisePlanned tidies a planned path from a template route or a placement:
// backslashes become slashes, and a leading slash, "." parts and empty parts are
// dropped, since they all name the same folder inside the destination. ".." and
// drive letters are kept, so planRel still refuses them.
func normalisePlanned(p string) string {
	var parts []string
	for _, el := range strings.Split(strings.ReplaceAll(p, `\`, "/"), "/") {
		if el != "" && el != "." {
			parts = append(parts, el)
		}
	}
	return strings.Join(parts, "/")
}

// planRel validates a plan path: a planned path below the destination root, or
// a file's path on its source drive. It must be relative and stay inside its
// root (see destRel). A backslash is treated as a separator on every host, so a
// plan made on Windows cannot climb out of its root when run elsewhere.
func planRel(p string) (string, error) {
	return destRel(strings.ReplaceAll(p, `\`, "/"))
}

// planDrive is the drive check for running a plan from the drive at mountPath: the
// destination is compared with the plan's destination volume, or the one about to be made.
func (a *App) planDrive(plan *Plan, mountPath string) (r DriveRead, unconfirmed bool, sources []string, err error) {
	sources = []string{mountPath}
	for _, aid := range plan.ArchiveIDs {
		sources = append(sources, a.sourceFolders(aid)...)
	}
	v := a.planDestVolume(plan)
	r = readDrive(driveFolder(plan.DestinationRoot))
	unconfirmed, err = a.assessDrive(v, r, sources)
	return r, unconfirmed, sources, err
}

// planDestVolume is the plan's destination volume, or the one a run would make.
func (a *App) planDestVolume(plan *Plan) *Volume {
	if v := a.Store.Volume(plan.DestVolumeID); plan.DestVolumeID != 0 && v != nil {
		return v
	}
	return &Volume{Label: plan.Name + " — destination", Kind: kindOrUnknown(plan.DestinationRoot),
		Notes: "reorganized destination for plan #" + fmt.Sprint(plan.ID)}
}

// ensurePlanDestVolume lazily creates the volume the reorganized copies are recorded
// on (so protection/coverage count the destination), once per plan.
func (a *App) ensurePlanDestVolume(plan *Plan, r DriveRead, sources []string) {
	if plan.DestVolumeID != 0 && a.Store.Volume(plan.DestVolumeID) != nil {
		return
	}
	nv := *a.planDestVolume(plan)
	if a.recordableDrive(&nv, r, sources) {
		nv.Serial, nv.PartitionID = r.Serial, r.Part
	}
	plan.DestVolumeID = a.Store.AddVolume(nv).ID
}

// recordPlanDestCopies records the just-copied files as verified copies on the
// destination volume, per in-scope archive (content-addressed by hash), so coverage
// credits the reorganized destination. Source drives keep their historical copies —
// nothing is ever removed. Best-effort: with no archive scope there's nothing to
// credit and it no-ops.
func (a *App) recordPlanDestCopies(plan *Plan, refs []ChunkFileRef, unconfirmed bool) error {
	if len(refs) == 0 || plan.DestVolumeID == 0 || len(plan.ArchiveIDs) == 0 {
		return nil
	}
	vol := a.Store.Volume(plan.DestVolumeID)
	if vol == nil {
		return nil
	}
	byHash := map[string]ChunkFileRef{}
	for _, r := range refs {
		byHash[r.Hash] = r
	}
	for _, aid := range plan.ArchiveIDs {
		var ar []ChunkFileRef
		for f, err := range a.Store.FilesOf(aid) {
			if err != nil {
				return err
			}
			if r, ok := byHash[f.Hash]; ok {
				ar = append(ar, ChunkFileRef{FileID: f.ID, RelPath: r.RelPath, SizeBytes: r.SizeBytes, Hash: f.Hash})
			}
		}
		if len(ar) > 0 {
			sort.Slice(ar, func(i, j int) bool { return ar[i].RelPath < ar[j].RelPath })
			if _, err := a.upsertMirrorChunkMark(aid, vol, "", plan.DestinationRoot, ar, "mirror", nil, &unconfirmed); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- coverage ----------------------------------------------------------

// PlanCoverage is the plan's progress and where the remaining work still lives.
type PlanCoverage struct {
	Total           int      `json:"total"`
	Satisfied       int      `json:"satisfied"`
	Remaining       int      `json:"remaining"`
	Pct             float64  `json:"pct"`
	RemainingDrives []string `json:"remaining_drives,omitempty"`
}

// PlanCoverage computes how much of a compiled plan is done and which drives still
// hold unsatisfied content.
func (a *App) PlanCoverage(plan *Plan) (PlanCoverage, error) {
	m, err := a.Store.PlanMaps(plan.ID)
	if err != nil {
		return PlanCoverage{}, err
	}
	return retrySnapshotRead(func() (PlanCoverage, error) { return a.planCoverageWith(m) })
}

// planCoverageWith is PlanCoverage with the plan's maps already read.
func (a *App) planCoverageWith(m *PlanMaps) (PlanCoverage, error) {
	cov := PlanCoverage{Total: len(m.Mapping)}
	for h := range m.Mapping {
		if m.Satisfied[h] {
			cov.Satisfied++
		}
	}
	cov.Remaining = cov.Total - cov.Satisfied
	if cov.Total > 0 {
		cov.Pct = round1(float64(cov.Satisfied) / float64(cov.Total) * 100)
	}
	if cov.Remaining == 0 {
		return cov, nil // no drive holds pending work
	}
	seen := map[string]bool{}
	for _, snap := range a.Store.VolumeSnapshots() {
		for sf, err := range a.Store.SnapshotFiles(snap.VolumeID) {
			if err != nil {
				return PlanCoverage{}, err
			}
			if _, ok := m.Mapping[sf.Hash]; ok && !m.Satisfied[sf.Hash] {
				name := snap.Label
				if name == "" {
					name = fmt.Sprintf("vol#%d", snap.VolumeID)
				}
				if !seen[name] {
					seen[name] = true
					cov.RemainingDrives = append(cov.RemainingDrives, name)
				}
				break
			}
		}
	}
	sort.Strings(cov.RemainingDrives)
	return cov, nil
}

// ClosePlan finalizes a plan (final report), leaving sources untouched.
func (a *App) ClosePlan(planID int) (*Plan, error) {
	plan := a.Store.Plan(planID)
	if plan == nil {
		return nil, fmt.Errorf("plan not found")
	}
	now := time.Now().UTC()
	plan.Status, plan.ClosedAt = PlanClosed, &now
	if err := a.Store.UpdatePlan(plan); err != nil {
		return nil, err
	}
	return plan, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// PlanWorkItem is a compiled/executing plan that a specific docked drive can make
// progress on — surfaced by the dock watcher as "Execute plan work from this drive."
type PlanWorkItem struct {
	PlanID  int    `json:"plan_id"`
	Name    string `json:"name"`
	Pending int    `json:"pending"`
}

// plansPendingForVolume returns the plans this volume (by its snapshot) still has
// unsatisfied work for — the hook the dock uses to offer execution when the drive
// with pending work is inserted.
func (a *App) plansPendingForVolume(volumeID int) ([]PlanWorkItem, error) {
	return retrySnapshotRead(func() ([]PlanWorkItem, error) { return a.plansPendingOnce(volumeID) })
}

func (a *App) plansPendingOnce(volumeID int) ([]PlanWorkItem, error) {
	if a.Store.VolumeSnapshot(volumeID) == nil {
		return nil, nil
	}
	var plans []*Plan
	for _, p := range a.Store.Plans() {
		if p.Status == PlanCompiled || p.Status == PlanExecuting {
			plans = append(plans, p)
		}
	}
	if len(plans) == 0 {
		return nil, nil
	}
	have := map[string]bool{}
	for sf, err := range a.Store.SnapshotFiles(volumeID) {
		if err != nil {
			return nil, err
		}
		if sf.Hash != "" {
			have[sf.Hash] = true
		}
	}
	var out []PlanWorkItem
	for _, p := range plans {
		m, err := a.Store.PlanMaps(p.ID)
		if err != nil {
			return nil, err
		}
		pending := 0
		for h := range m.Mapping {
			if have[h] && !m.Satisfied[h] {
				pending++
			}
		}
		if pending > 0 {
			out = append(out, PlanWorkItem{PlanID: p.ID, Name: p.Name, Pending: pending})
		}
	}
	return out, nil
}

// mappingCollisions lists the planned paths that more than one file would take
// (by strictPathRules), sorted.
func mappingCollisions(mapping map[string]string) []string {
	paths := make([]string, 0, len(mapping))
	for _, p := range mapping {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var out []string
	for i := range collidingPaths(paths) {
		out = append(out, paths[i])
	}
	sort.Strings(out)
	return out
}
