package main

// drift.go — inventory reconciliation. Compare a collection's source folders as
// they are NOW against what its chunks actually hold, and classify every path
// with the shared classifier (classify.go): UNCHANGED, NEW, MODIFIED, MISSING,
// MOVED, or UNKNOWN for a packaged file in a folder or file the rescan could not
// read. Paths are compared by this platform's rules (letter case is ignored on
// Windows and macOS; names are compared in one Unicode form). The NEW state (a file present on
// disk but not yet in any package) is surfaced to users as UNARCHIVED; the
// stored state value stays "NEW" so old drift reports keep loading — the UI/docs
// map it for display. Different file types drift for different reasons, so the
// per-extension table is the headline and sidecar types (e.g. .xmp) are muted
// out of the alarm totals.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// chunkVolumes renders a chunk's restore-from pointers: which volumes (label +
// location) hold a copy, plus any spanned-segment volumes.
func chunkVolumes(c *Chunk, volm map[int]*Volume) []string {
	var out []string
	for _, cp := range c.Copies {
		label := fmt.Sprintf("vol#%d", cp.VolumeID)
		loc := ""
		if v := volm[cp.VolumeID]; v != nil {
			label, loc = v.Label, v.Location
		}
		s := label
		if loc != "" {
			s += " (" + loc + ")"
		}
		if cp.VerifyOK != nil && *cp.VerifyOK {
			s += " ✓"
		}
		if cp.DriveUnconfirmed {
			s += " · drive not confirmed"
		}
		out = append(out, s)
	}
	seen := map[int]bool{}
	for _, sg := range c.allTapes() {
		if sg.VolumeID != 0 && !seen[sg.VolumeID] {
			seen[sg.VolumeID] = true
			if v := volm[sg.VolumeID]; v != nil {
				out = append(out, fmt.Sprintf("%s (holds seg %d)", v.Label, sg.Index))
			}
		}
	}
	return out
}

// ReconcileCollection rescans the source folders and compares against the chunked
// state. The rescan refreshes the File table (via the shared parallel pool) so a
// later Plan naturally re-backs-up NEW and MODIFIED files, while the comparison uses
// the chunked hashes as the reference.
//
// scopePrefix confines the whole operation to files under a folder-tree path prefix
// (empty = whole archive). A whole-archive run PERSISTS the DriftReport (driving the
// Archives drift badge); a SCOPED run returns a transient report and leaves the
// archive-level report/badge untouched — it only refreshes catalog hashes for the
// files it actually rescanned.
func (a *App) ReconcileCollection(collectionID int, scopePrefix string, progress func(float64, string)) (*DriftReport, error) {
	return a.reconcileCollection(collectionID, scopePrefix, progress, nil)
}

// reconcileCollection is ReconcileCollection that also tells seen, when not nil,
// each file it found (kind "found") and each entry it could not read. Unlike the
// report's Unread it is not capped and says what failed. It is not called from two
// goroutines at once.
func (a *App) reconcileCollection(collectionID int, scopePrefix string, progress func(float64, string), seen func(folderID int, path, kind string)) (*DriftReport, error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	coll := a.Store.Collection(collectionID)
	if coll == nil {
		return nil, fmt.Errorf("archive %d not found", collectionID)
	}
	persist := strings.TrimSpace(scopePrefix) == ""
	folders := a.Store.FoldersOf(collectionID)
	if len(folders) == 0 {
		return nil, fmt.Errorf("archive %q has no scanned folders — scan one first", coll.Name)
	}
	a.Store.SetVersionsRetained(cfg.VersionsRetained) // cap file-version history per config
	infoExt := map[string]bool{}
	for _, e := range cfg.DriftInformational {
		infoExt[strings.ToLower(strings.TrimSpace(e))] = true
	}
	folderPath := map[int]string{}
	for _, fo := range folders {
		folderPath[fo.ID] = fo.Path
	}

	// Snapshot the File table BEFORE the rescan overwrites hashes — used only as a
	// legacy fallback for chunks planned before ChunkFileRef.Hash existed.
	preHash := map[int]string{}
	// probed holds the hash of each audio or video file ffprobe need not read
	// again while the bytes are the same: its record has a role and no earlier
	// version. A record an older rescan made has no role, and one it saw an edit
	// of has a version and may keep the old bytes' date; both are probed. Images
	// are always read: the rescan reads every byte of them anyway.
	type source struct {
		folder int
		rel    string
	}
	probed := map[source]string{}
	fileFolder := map[int]int{}
	fileRel := map[int]string{}
	for f, err := range a.Store.FilesOf(collectionID) {
		if err != nil {
			return nil, err
		}
		preHash[f.ID], fileFolder[f.ID], fileRel[f.ID] = f.Hash, f.FolderID, f.RelPath
		if k := mediaKindOf(f.RelPath); (k == "audio" || k == "video") && f.Role != "" && len(f.Versions) == 0 {
			probed[source{f.FolderID, f.RelPath}] = f.Hash
		}
	}
	volm := map[int]*Volume{}
	for _, v := range a.Store.Volumes() {
		volm[v.ID] = v
	}

	type backed struct {
		abs, rel, hash, chunk string
		vols                  []string
		fileID                int
	}
	backedByPath := map[string]*backed{}
	for _, c := range a.Store.Chunks(collectionID) {
		if c.Status == "FAILED" {
			continue
		}
		vols := chunkVolumes(c, volm)
		listed, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return nil, err
		}
		for _, cf := range listed {
			// Adopted packages carry file listings with no source-folder linkage
			// (no File record, so FileID 0 → empty folder path). They describe
			// contents ON media, not files on disk, so they take no part in the
			// disk-vs-backup drift comparison — skip them to avoid bogus MISSING.
			folder := folderPath[fileFolder[cf.FileID]]
			if folder == "" {
				continue
			}
			h := cf.Hash
			if h == "" {
				h = preHash[cf.FileID]
			}
			rel := cf.RelPath
			if rel == "" {
				rel = fileRel[cf.FileID]
			}
			abs := filepath.Join(folder, filepath.FromSlash(rel))
			if !persist && !underScopePrefix(filepath.ToSlash(abs), scopePrefix) {
				continue // scoped rescan: only compare backed files under the prefix
			}
			b := &backed{abs: abs, rel: rel, hash: h, chunk: c.Name, vols: vols, fileID: cf.FileID}
			backedByPath[abs] = b
		}
	}

	// Walk + hash the current disk (and refresh the File table).
	// SOURCE READ-ONLY: the rescan WalkDir-traverses the source folders and hashes
	// (os.Open O_RDONLY via hashFileHex/parallelHash). Only the catalog's File
	// table and the drift report are written — never the source files.
	progress(0.02, "listing files")
	var paths []string
	var unread []string      // folders and files the rescan could not read (path-rule keys)
	var unreadShown []string // the same, as found, for the report (at most 200)
	noteUnread := func(p string) {
		p = filepath.Clean(p) // the chosen folder, when a link, is walked with a separator
		unread = append(unread, unreadPathKey(p))
		if _, link, _ := lstatSource(p); link {
			p += " (a link, not followed)"
		}
		if len(unreadShown) < 200 {
			unreadShown = append(unreadShown, p)
		}
	}
	perFolder := map[string]int{}
	for _, fo := range folders {
		// Scoped rescan: skip a scanned root that can't intersect the prefix, and prune
		// directories off the path to it — so a subfolder rescan stays cheap.
		if !persist && !pathRelated(fo.Path, scopePrefix) {
			continue
		}
		_ = filepath.WalkDir(walkFrom(fo.Path), func(p string, d os.DirEntry, err error) error {
			if err != nil {
				// Not read: what it holds is unknown, not missing.
				noteUnread(p)
				if seen != nil {
					seen(fo.ID, p, "walk")
				}
				return nil
			}
			if d.IsDir() {
				if !persist && !pathRelated(p, scopePrefix) {
					return filepath.SkipDir // neither an ancestor of nor inside the scope
				}
				return nil
			}
			if !persist && !underScopePrefix(filepath.ToSlash(p), scopePrefix) {
				return nil
			}
			paths = append(paths, p)
			perFolder[p] = fo.ID
			if seen != nil {
				seen(fo.ID, p, "found")
			}
			return nil
		})
	}
	total := len(paths)
	type cur struct {
		hash string
		size int64
	}
	curByAbs := map[string]*cur{}
	var mu sync.Mutex
	var recordErr error // the first file the catalog could not record, under mu
	reg := a.formatRegistry()
	parallelHashBelow(func(p string) string { return folderPath[perFolder[p]] }, paths, func(dd int) {
		if total > 0 {
			progress(0.05+0.7*float64(dd)/float64(total), progStats(0, 0, int64(dd), int64(total), "hashing changed files"))
		}
	}, func(p, sha, b3 string, size int64, mtime time.Time) {
		mu.Lock()
		curByAbs[p] = &cur{hash: sha, size: size}
		mu.Unlock()
		fol := perFolder[p]
		if rel, e := filepath.Rel(folderPath[fol], p); e == nil {
			f, metaRead := sourceFile(reg, cfg, p, rel, File{CollectionID: collectionID, FolderID: fol,
				SizeBytes: size, Hash: sha, Blake3: b3, ModTime: mtime},
				probed[source{fol, filepath.ToSlash(rel)}] != sha)
			if _, err := a.Store.UpsertScannedFile(f, metaRead); err != nil {
				mu.Lock()
				if recordErr == nil {
					recordErr = err
				}
				mu.Unlock()
			}
		}
	}, func(p, kind, msg string) {
		mu.Lock()
		noteUnread(p)
		if seen != nil {
			seen(perFolder[p], p, kind)
		}
		mu.Unlock()
	})
	if recordErr != nil {
		return nil, fmt.Errorf("the catalog could not record a rescanned file: %w", recordErr)
	}
	if err := a.Store.FlushPending(); err != nil { // not batched: its save is reported here
		return nil, fmt.Errorf("the rescan finished but the catalog could not be saved, so it is NOT recorded: %w", err)
	}

	progress(0.82, "comparing")
	counts := map[string]int{}
	info := map[string]int{}
	extAgg := map[string]*ExtDrift{}
	var items []DriftItem
	add := func(it DriftItem) {
		it.Ext = strings.ToLower(filepath.Ext(it.Path))
		it.Informational = infoExt[it.Ext]
		if it.State == "NEW" || it.State == "MODIFIED" {
			it.NeedsBackup = true
		}
		e := extAgg[it.Ext]
		if e == nil {
			e = &ExtDrift{Ext: it.Ext, Informational: it.Informational}
			extAgg[it.Ext] = e
		}
		switch it.State {
		case "MISSING":
			e.Missing++
		case "MODIFIED":
			e.Modified++
		case "NEW":
			e.New++
		case "MOVED":
			e.Moved++
		case "UNKNOWN":
			e.Unknown++
		}
		if it.Informational {
			info[strings.ToLower(it.State)]++
		} else {
			counts[strings.ToLower(it.State)]++
		}
		items = append(items, it)
	}

	// Compare with the shared classifier: the packaged files are the reference and
	// what is on disk now the other set. A packaged file in a folder (or a file)
	// the rescan could not read is UNKNOWN, never MISSING.
	rules := HostPathRules()
	relOf := func(abs string) string {
		if rel, e := filepath.Rel(folderPath[perFolder[abs]], abs); e == nil {
			return filepath.ToSlash(rel)
		}
		return abs
	}
	var refSide, curSide ClassSide
	for abs, b := range backedByPath {
		refSide.Files = append(refSide.Files, ClassFile{Path: filepath.ToSlash(abs), Hash: b.hash})
	}
	for abs, c := range curByAbs {
		curSide.Files = append(curSide.Files, ClassFile{Path: filepath.ToSlash(abs), Hash: c.hash, Size: c.size})
	}
	curSide.Known = func(p string) bool {
		k := rules.key(p)
		for _, u := range unread {
			if k == u || strings.HasPrefix(k, u+"/") {
				return false
			}
		}
		return true
	}
	for _, r := range Classify(refSide, curSide, rules).Results {
		b := backedByPath[filepath.FromSlash(r.RefPath)]
		switch r.State {
		case ClassSame:
			counts["unchanged"]++
		case ClassChanged:
			it := DriftItem{State: "MODIFIED", Path: b.rel, Hash: r.Hash, Chunk: b.chunk, Volumes: b.vols, FileID: b.fileID, PriorHash: b.hash}
			loc, lerr := a.priorVersionLocator(b.fileID, b.hash)
			if lerr != nil {
				return nil, lerr
			}
			it.PriorVersion = loc
			add(it)
		case ClassMoved:
			add(DriftItem{State: "MOVED", Path: relOf(filepath.FromSlash(r.Path)), Hash: r.Hash, MovedFrom: b.rel})
		case ClassNew:
			add(DriftItem{State: "NEW", Path: relOf(filepath.FromSlash(r.Path)), Hash: r.Hash})
		case ClassMissing:
			add(DriftItem{State: "MISSING", Path: b.rel, Hash: b.hash, Chunk: b.chunk, Volumes: b.vols})
		case ClassUnknown:
			if b != nil {
				add(DriftItem{State: "UNKNOWN", Path: b.rel, Hash: b.hash, Chunk: b.chunk, Volumes: b.vols})
			}
		}
	}

	byExt := make([]ExtDrift, 0, len(extAgg))
	for _, e := range extAgg {
		byExt = append(byExt, *e)
	}
	sort.Slice(byExt, func(i, j int) bool { return byExt[i].Ext < byExt[j].Ext })
	sort.Slice(items, func(i, j int) bool {
		if items[i].State != items[j].State {
			return items[i].State < items[j].State
		}
		return items[i].Path < items[j].Path
	})

	infoTotal := info["new"] + info["modified"] + info["missing"] + info["moved"]
	rep := &DriftReport{At: time.Now().UTC(), CollectionID: collectionID,
		Counts: counts, InfoCounts: info, ByExt: byExt, Items: items, Unread: unreadShown}
	if persist {
		// A whole-archive run drives the Archives drift badge.
		if err := a.Store.ReplaceDriftReport(rep); err != nil {
			return nil, fmt.Errorf("saving the reconcile report: %w", err)
		}
		a.Store.Log("reconcile", fmt.Sprintf("archive %d: %d change(s), %d informational", collectionID, rep.Changes(), infoTotal))
	} else {
		a.Store.Log("reconcile", fmt.Sprintf("archive %d (scope %s): %d change(s), %d informational — scoped, badge untouched", collectionID, scopePrefix, rep.Changes(), infoTotal))
	}
	progress(1.0, fmt.Sprintf("%d changes · %d informational", rep.Changes(), infoTotal))
	return rep, nil
}

// driftLabel names a drift report by its changes and its unknown files.
func driftLabel(d *DriftReport) string {
	l := fmt.Sprintf("Drift report — %d change(s)", d.Changes())
	if n := d.Unknown(); n > 0 {
		l += fmt.Sprintf(", %d unknown (could not be read)", n)
	}
	return l
}
