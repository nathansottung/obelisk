package main

// incremental.go — "Back up what's new." An explicit incremental workflow layered
// over the existing delta machinery. It never keeps "last backup" bookkeeping: every
// run RECOMPUTES the delta from the catalog, so an interrupted or skipped run just
// self-heals on the next run. Two plainly-labeled bases:
//
//   - "volume"     → everything not yet on THIS volume (hashes with no copy there
//                    that counts) — for rotating per-drive incrementals;
//   - "protection" → everything not fully protected (files below COMPLETE per their
//                    profile) — for topping up overall protection.
//
// Output follows the destination: mirror-style plain files (drives; the default,
// copy-then-verified and preserving tree) or package-style (tape/optical; media-sized
// packages planned from the delta, written/verified through the normal Packages
// engine). Either way each landed file records a verified Copy and refreshes the
// volume inventory sidecar, and the run is recorded as a named BackupSession that
// shows in Backup History and feeds Home's periodic-backup recognition.

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Backup bases and modes (small closed sets; the UI labels them in plain words).
const (
	BaseVolume     = "volume"     // everything not yet on THIS volume
	BaseProtection = "protection" // everything not fully protected (below COMPLETE)
	ModeMirror     = "mirror"     // plain files (drives)
	ModePackage    = "package"    // media-sized packages (tape/optical)
)

// DeltaRole is one row of the per-role breakdown shown before a run.
type DeltaRole struct {
	Role  string `json:"role"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

// BackupDelta is the "what would this run do" preview: counts, bytes, per-role
// breakdown, the chosen mode, and a fit check against the destination's free space.
type BackupDelta struct {
	CollectionID int         `json:"collection_id"`
	VolumeID     int         `json:"volume_id"`
	Base         string      `json:"base"`
	Mode         string      `json:"mode"`
	Files        int         `json:"files"`
	Bytes        int64       `json:"bytes"`
	Roles        []DeltaRole `json:"roles"`
	Dest         string      `json:"dest,omitempty"`
	FreeBytes    int64       `json:"free_bytes,omitempty"`
	FreeKnown    bool        `json:"free_known"`
	Fits         bool        `json:"fits"`
	AlreadyDone  bool        `json:"already_current"` // true when the delta is empty — nothing to do
	deltaNotes
	// RecheckFiles and RecheckBytes: planned files a mirror that no longer counts
	// holds at this destination. The run reads each and copies only those that no
	// longer match, so they are left out of the fit check.
	RecheckFiles int   `json:"recheck_files,omitempty"`
	RecheckBytes int64 `json:"recheck_bytes,omitempty"`
}

// deltaNotes is what the delta rests on that its file count does not say.
type deltaNotes struct {
	// NotCounted: files planned although this volume has a copy on record, because
	// that copy failed its check or cannot be relied on.
	NotCounted int `json:"not_counted,omitempty"`
	// Unchecked: files NOT planned whose only copy on this volume waits for a full
	// check (copyUnchecked), such as one written before copy IDs.
	Unchecked int `json:"unchecked,omitempty"`
	// UncheckedPlanned ("protection" base): files planned that have such a copy on
	// some volume. A full check of it may take them off the list.
	UncheckedPlanned int `json:"unchecked_planned,omitempty"`
}

// normBase / normMode clamp to the known values (default: volume base, mirror mode).
func normBase(v string) string {
	if strings.EqualFold(v, BaseProtection) {
		return BaseProtection
	}
	return BaseVolume
}

// defaultModeForVolume picks mirror for spinning/solid drives, package for tape/optical.
func defaultModeForVolume(v *Volume) string {
	switch strings.ToUpper(strings.TrimSpace(v.Kind)) {
	case "TAPE", "OPTICAL":
		return ModePackage
	default:
		return ModeMirror
	}
}

func normMode(v string, vol *Volume) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case ModeMirror:
		return ModeMirror
	case ModePackage:
		return ModePackage
	default:
		return defaultModeForVolume(vol)
	}
}

// volumeHashes is the content hashes on record on a volume, by the best standing of
// the copies there that hold them.
type volumeHashes map[string]copyStanding

// hashesOnVolume is what a volume's current copies hold (volumeID 0: every volume).
// Only a hash with a copy that counts is known to be there; see Chunk.standing.
func (a *App) hashesOnVolume(volumeID int) (volumeHashes, error) {
	set := volumeHashes{}
	for _, c := range a.Store.Chunks(0) {
		on, best := false, copyNotCounted
		for i := range c.Copies {
			cp := &c.Copies[i]
			if (volumeID != 0 && cp.VolumeID != volumeID) || cp.Superseded {
				continue
			}
			on, best = true, max(best, c.standing(cp))
		}
		if !on {
			continue
		}
		listed, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return nil, err
		}
		for _, r := range listed {
			if r.Hash != "" {
				set[r.Hash] = max(set[r.Hash], best)
			}
		}
	}
	return set, nil
}

// inDoubtAt is whether the package has a copy recorded at path on the volume and no
// copy there that counts.
func (c *Chunk) inDoubtAt(volumeID int, path string) bool {
	for i := range c.Copies {
		cp := &c.Copies[i]
		if cp.VolumeID == volumeID && !cp.Superseded && normPath(cp.Path) == normPath(path) {
			return !c.countsOn(volumeID)
		}
	}
	return false
}

// mirrorRecheck is how many of files, and how many bytes, the archive's mirror on the
// volume holds at destDir by its record, when that mirror does not count. A run reads
// them there and copies only those that no longer match.
func (a *App) mirrorRecheck(collectionID, volumeID int, destDir string, files []*File) (n int, bytes int64, err error) {
	c := a.mirrorChunkOn(collectionID, volumeID)
	if c == nil || strings.TrimSpace(destDir) == "" || !c.inDoubtAt(volumeID, destDir) {
		return 0, 0, nil
	}
	listed, err := a.Store.ChunkFiles(c.ID)
	if err != nil {
		return 0, 0, err
	}
	held := map[int]ChunkFileRef{}
	for _, r := range listed {
		held[r.FileID] = r
	}
	for _, f := range files {
		if r, ok := held[f.ID]; ok && f.Hash != "" && r.Hash == f.Hash && r.RelPath == f.RelPath {
			n++
			bytes += f.SizeBytes
		}
	}
	return n, bytes, nil
}

// incrementalDelta computes the delta file set for a base over a collection, scoped
// to folderIDs (empty = whole archive) and, optionally, to a folder path prefix
// (scopePrefix; empty = no prefix filter — the Archives folder-tree scope). Only
// files with a resolvable source folder are eligible (they must be locatable on disk
// to copy). Stateless: recomputed every call, so it self-heals across
// interrupted/skipped runs.
func (a *App) incrementalDelta(collectionID int, folderIDs []int, volumeID int, base, scopePrefix string) ([]*File, deltaNotes, error) {
	var notes deltaNotes
	coll := a.Store.Collection(collectionID)
	if coll == nil {
		return nil, notes, fmt.Errorf("archive %d not found", collectionID)
	}
	folderPath := map[int]string{}
	for _, f := range a.Store.FoldersOf(collectionID) {
		folderPath[f.ID] = f.Path
	}
	want := map[int]bool{}
	for _, id := range folderIDs {
		want[id] = true
	}
	inScope := func(f *File) bool {
		if len(want) > 0 && !want[f.FolderID] {
			return false
		}
		root := folderPath[f.FolderID]
		if root == "" {
			return false // must be locatable on disk
		}
		if scopePrefix != "" {
			full := filepath.ToSlash(filepath.Join(root, filepath.FromSlash(f.RelPath)))
			if !underScopePrefix(full, scopePrefix) {
				return false
			}
		}
		return true
	}

	onVol := volumeHashes{}
	if volumeID != 0 { // 0 is a volume not registered yet: it holds nothing
		var err error
		if onVol, err = a.hashesOnVolume(volumeID); err != nil {
			return nil, notes, err
		}
	}
	var eligible func(f *File) bool
	switch normBase(base) {
	case BaseProtection:
		statuses, err := a.Store.FileStatuses(collectionID)
		if err != nil {
			return nil, notes, err
		}
		anywhere, err := a.hashesOnVolume(0)
		if err != nil {
			return nil, notes, err
		}
		eligible = func(f *File) bool {
			if st := statuses[f.ID]; st == StatusComplete || st == StatusOverComplete {
				return false
			}
			if f.Hash != "" && anywhere[f.Hash] == copyUnchecked {
				notes.UncheckedPlanned++
			}
			return true
		}
	default: // volume
		eligible = func(f *File) bool {
			if f.Hash == "" {
				return true
			}
			switch onVol[f.Hash] {
			case copyCounts:
				return false
			case copyUnchecked:
				// Copying these again would make an upgrade re-copy whole drives; the
				// preview and the result say how many there are.
				notes.Unchecked++
				return false
			}
			return true
		}
	}

	var out []*File
	for f, err := range a.Store.FilesOf(collectionID) {
		if err != nil {
			return nil, notes, err
		}
		if inScope(f) && eligible(f) {
			out = append(out, f)
			if st, listed := onVol[f.Hash]; listed && f.Hash != "" && st == copyNotCounted {
				notes.NotCounted++
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out, notes, nil
}

// roleBreakdown tallies files+bytes per discipline-neutral role for the preview.
func (a *App) roleBreakdown(files []*File) []DeltaRole {
	reg := a.formatRegistry()
	agg := map[string]*DeltaRole{}
	order := []string{}
	for _, f := range files {
		role := f.Role
		if role == "" {
			role, _ = classifyRole(reg, f.RelPath)
		}
		if role == "" {
			role = "OTHER"
		}
		r := agg[role]
		if r == nil {
			r = &DeltaRole{Role: role}
			agg[role] = r
			order = append(order, role)
		}
		r.Files++
		r.Bytes += f.SizeBytes
	}
	sort.Strings(order)
	out := make([]DeltaRole, 0, len(order))
	for _, k := range order {
		out = append(out, *agg[k])
	}
	return out
}

// BackupDeltaPreview computes the "what would this do" summary — counts, bytes,
// per-role breakdown, resolved mode, and a fit check against destDir's free space.
func (a *App) BackupDeltaPreview(collectionID int, folderIDs []int, volumeID int, base, mode, destDir, scopePrefix string) (*BackupDelta, error) {
	// A not-yet-registered volume (id 0) is a valid preview target: it holds nothing,
	// so the "volume" base is the whole in-scope set. Mode then defaults to the passed
	// hint (or mirror), since there's no volume kind to read.
	vol := a.Store.Volume(volumeID)
	files, notes, err := a.incrementalDelta(collectionID, folderIDs, volumeID, base, scopePrefix)
	if err != nil {
		return nil, err
	}
	resolvedMode := ModeMirror
	if vol != nil {
		resolvedMode = normMode(mode, vol)
	} else if strings.EqualFold(strings.TrimSpace(mode), ModePackage) {
		resolvedMode = ModePackage
	}
	d := &BackupDelta{CollectionID: collectionID, VolumeID: volumeID, Base: normBase(base),
		Mode: resolvedMode, Dest: destDir, Files: len(files), deltaNotes: notes}
	for _, f := range files {
		d.Bytes += f.SizeBytes
	}
	d.Roles = a.roleBreakdown(files)
	d.AlreadyDone = len(files) == 0
	if resolvedMode == ModeMirror {
		if d.RecheckFiles, d.RecheckBytes, err = a.mirrorRecheck(collectionID, volumeID, destDir, files); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(destDir) != "" {
		if free, ferr := diskFree(destDir); ferr == nil {
			d.FreeBytes, d.FreeKnown = free, true
			d.Fits = free >= d.Bytes-d.RecheckBytes
		}
	}
	return d, nil
}

// BackupChangesResult is the outcome of a run (also the API/job return shape).
type BackupChangesResult struct {
	// What was kept instead of replaced (mirror_previous.go).
	KeptSummary
	SessionID int    `json:"session_id"`
	Base      string `json:"base"`
	Mode      string `json:"mode"`
	Files     int    `json:"files"`
	Bytes     int64  `json:"bytes"`
	Changed   int    `json:"changed"`
	Failed    int    `json:"failed"`
	Skipped   int    `json:"skipped"`
	// Collisions: files not copied or credited because another file would land
	// at the same path (by name, ignoring letter case and Unicode form).
	Collisions []string `json:"collisions,omitempty"`
	// Damaged: files whose copy here no longer matched its record, written again
	// after what was there was kept (KeptSummary).
	Damaged []string `json:"damaged,omitempty"`
	// Unreadable: files whose copy here could not be read, so could not be kept and
	// was not replaced. They count as failed.
	Unreadable []string `json:"unreadable,omitempty"`
	// Unconfirmed: files on record in this volume's mirror that this run did not
	// look at. While there are any, a mirror that did not count still does not.
	Unconfirmed int `json:"unconfirmed,omitempty"`
	// Unchecked is deltaNotes.Unchecked.
	Unchecked int      `json:"unchecked,omitempty"`
	Dest      string   `json:"dest,omitempty"`
	Sidecar   string   `json:"sidecar,omitempty"`
	Planned   []string `json:"planned_packages,omitempty"` // package mode: the PLANNED chunks to build & write
	Name      string   `json:"name,omitempty"`
	Message   string   `json:"message,omitempty"`
	// DestinationNotes lists warnings the mirror destination was accepted with and
	// checks that could not run on its filesystem (for example on exFAT or FAT32).
	DestinationNotes []string `json:"destination_notes,omitempty"`
}

// BackupChanges runs an incremental backup of the delta onto a volume. Mirror mode
// copies plain files (copy-then-verified, tree preserved) and records verified
// copies + refreshes the sidecar; package mode plans media-sized packages from the
// delta for the normal build/write engine. Either way a named BackupSession is
// recorded (unless the delta was empty).
func (a *App) BackupChanges(collectionID int, folderIDs []int, volumeID int, base, mode, destDir string, throttleMbps float64, scopePrefix string, progress func(float64, string)) (out *BackupChangesResult, err error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	coll := a.Store.Collection(collectionID)
	if coll == nil {
		return nil, fmt.Errorf("archive %d not found", collectionID)
	}
	vol := a.Store.Volume(volumeID)
	if vol == nil {
		return nil, fmt.Errorf("volume %d not found", volumeID)
	}
	base, mode = normBase(base), normMode(mode, vol)

	files, notes, err := a.incrementalDelta(collectionID, folderIDs, volumeID, base, scopePrefix)
	if err != nil {
		return nil, err
	}
	res := &BackupChangesResult{Base: base, Mode: mode, Dest: destDir, Unchecked: notes.Unchecked}
	if len(files) == 0 {
		res.Message = "Already current — nothing new to back up to " + vol.Label + "."
		if notes.Unchecked > 0 {
			res.Message = fmt.Sprintf("Nothing new to back up to %s.", vol.Label) + uncheckedNote(notes.Unchecked)
		}
		progress(1.0, res.Message)
		return res, nil
	}

	if mode == ModePackage {
		planned, err := a.planDeltaPackages(coll, files, vol, progress)
		if err != nil {
			return nil, err
		}
		for _, c := range planned {
			res.Planned = append(res.Planned, c.Name)
			res.Files += c.FileCount
			res.Bytes += c.DataBytes
		}
		res.Message = fmt.Sprintf("Planned %d package(s) from %d changed file(s) — build & write them from Packages to land verified copies on %s.", len(planned), res.Files, vol.Label) + uncheckedNote(notes.Unchecked)
		a.recordBackupSession(collectionID, vol, base, mode, res.Files, res.Bytes, folderIDs, scopePrefix, "", res)
		progress(1.0, res.Message)
		return res, nil
	}

	// ---- mirror mode ----
	if strings.TrimSpace(destDir) == "" {
		return nil, fmt.Errorf("dest_dir (the mirror target on the volume) required for a drive backup")
	}
	// SOURCE-SAFETY. Mirror-mode "back up changes" writes
	// payload files AND the inventory sidecar into destDir, through the same leaf
	// primitive a full mirror uses. It is authorized here on the identity of the
	// object actually opened, and every destination mutation below — payload,
	// read-back, sidecar, cleanup — goes through the returned handle. This is the
	// full set of this caller's destination effects, not just the shared helper.
	dest, err := a.Store.AuthorizeDestination(destDir)
	if err != nil {
		return nil, err
	}
	defer dest.Close()
	if err := dest.CheckFileSizes(fileSizes(files)); err != nil {
		return nil, err
	}
	res.DestinationNotes = dest.Notes()
	logDestinationNotes(a.Store, "backup", dest)

	a.Store.BeginBatch()
	defer endBatchInto(a.Store, &err)

	folderPath := map[int]string{}
	for _, f := range a.Store.FoldersOf(collectionID) {
		folderPath[f.ID] = f.Path
	}
	usedFolders := map[int]bool{}
	var totalBytes int64
	for _, f := range files {
		usedFolders[f.FolderID] = true
		totalBytes += f.SizeBytes
	}
	// Files a mirror that no longer counts should already hold here take no room
	// unless they are damaged; the plan below reads them and checks again.
	_, recheck, err := a.mirrorRecheck(collectionID, vol.ID, destDir, files)
	if err != nil {
		return nil, err
	}
	needBytes := totalBytes - recheck
	// Read-only query against the authorized canonical name; nothing is mutated
	// through it.
	if free, err := keepDiskFree(dest.Canonical()); err == nil && free < needBytes {
		return nil, fmt.Errorf("destination too small: need %.1f GB, free %.1f GB", float64(needBytes)/1e9, float64(free)/1e9)
	}
	label := mirrorFolderLabels(usedFolders, folderPath)
	multi := len(usedFolders) > 1

	if throttleMbps <= 0 {
		throttleMbps = cfg.ThrottleMbps
	}
	th := &throttler{bps: throttleMbps * 1e6, start: time.Now()}
	throttleBps := throttleMbps * 1e6 // fed to the Performance strip's destination row
	var doneBytes int64
	lastTick := time.Now()
	report := func(msg string) {
		frac := 0.0
		if totalBytes > 0 {
			frac = float64(doneBytes) / float64(totalBytes)
		}
		progress(0.02+frac*0.92, progStats(doneBytes, totalBytes, int64(res.Files), int64(len(files)), msg))
	}

	refs := make([]ChunkFileRef, 0, len(files))
	mrels := make([]string, len(files))
	for i, f := range files {
		mrels[i] = f.RelPath
		if multi {
			mrels[i] = label[f.FolderID] + "/" + f.RelPath
		}
	}
	// Two files that would land at one path: neither is copied or credited.
	shared := collidingPaths(mrels)
	// Nor is a file whose path the destination already holds, unless what is
	// there is this same file's earlier copy (its recorded hash): an earlier
	// run's copy of another file (folder labels can shift between runs) or
	// anything else there is never written over. The destination's own name
	// lookup decides, so a name that differs only in case collides where the
	// filesystem says it does.
	//
	// When the mirror recorded in this folder does not count (a check of it failed), what is at a
	// file's recorded path may be that file's copy gone bad. It is kept as a
	// previous version and written again, unless it is the content of another
	// file on record.
	earlier := map[int]ChunkFileRef{} // fileID -> its ref in the volume's record
	recorded := map[string]bool{}     // every hash in that record
	inDoubt := false
	if prior := a.mirrorChunkOn(collectionID, vol.ID); prior != nil {
		inDoubt = prior.inDoubtAt(vol.ID, destDir)
		priorFiles, err := a.Store.ChunkFiles(prior.ID)
		if err != nil {
			return nil, err
		}
		for _, r := range priorFiles {
			earlier[r.FileID] = r
			recorded[strings.ToLower(r.Hash)] = true
		}
	}
	// What is there now: Obelisk's own earlier copy is kept as a previous version
	// before its new copy takes the name; the same content is left alone.
	plan, err := a.planMirrorKeeps(dest, collectionID, vol.ID, files, mrels, shared)
	if err != nil {
		return nil, err
	}
	for i, f := range files {
		srcRoot := folderPath[f.FolderID]
		srcPath := filepath.Join(srcRoot, filepath.FromSlash(f.RelPath))
		mrel := mrels[i]
		if shared[i] {
			res.Collisions = append(res.Collisions, mrel)
			continue
		}
		if rerr := plan.unread[mrel]; rerr != nil {
			// It cannot be kept, so it is not replaced.
			a.Store.Log("incremental", rerr.Error())
			res.Unreadable = append(res.Unreadable, mrel)
			res.Failed++
			continue
		}
		if plan.same[mrel] { // already there, byte for byte: left alone and credited
			sample, _ := dest.SampleHashRel(mrel)
			refs = append(refs, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: plan.sizes[mrel], Hash: plan.existing[mrel], SampleHash: sample})
			continue
		}
		damaged := false
		if _, err := dest.Stat(mrel); err == nil {
			prev, ok := earlier[f.ID]
			own := ok && prev.RelPath == f.RelPath && prev.Hash != ""
			if own {
				h, herr := dest.HashRel(mrel)
				damaged = herr == nil && h != prev.Hash && inDoubt && !recorded[h]
				own = herr == nil && h == prev.Hash || damaged
			}
			if !own {
				res.Collisions = append(res.Collisions, mrel)
				continue
			}
		}
		if i%25 == 0 || len(files) < 50 {
			report(fmt.Sprintf("backing up %d/%d — %s", i+1, len(files), f.RelPath))
		}
		if _, keep := plan.existing[mrel]; keep {
			if err := a.startKeeping(dest, vol, collectionID, mode, plan); err != nil {
				// Nothing is kept or replaced for this file: it counts as failed,
				// and the file there is left exactly as it was.
				if stop := a.stopOnDestinationChange("mirror", err, -1); stop != nil {
					return nil, stop
				}
				a.Store.Log("mirror", fmt.Sprintf("%s: not replaced: %v", mrel, err))
				res.Failed++
				continue
			}
		}
		streamHash, n, cerr := copyVerifyKeeping(dest, plan, srcPath, mrel, f.ID, th, func(d int64) {
			doneBytes += d
			now := time.Now()
			// Feed the Performance strip: the source root and destination volume rows
			// both advance by the bytes just copied.
			a.Perf.Observe("src:"+srcRoot, "source", "", srcRoot, 0, d, now)
			a.Perf.Observe("dst:"+destDir, "dest", vol.Label, destDir, throttleBps, d, now)
			if now.Sub(lastTick) > 700*time.Millisecond {
				lastTick = now
				report(fmt.Sprintf("backing up %d/%d — %s", i+1, len(files), f.RelPath))
			}
		})
		if errors.Is(cerr, errMirrorCrashed) {
			return nil, cerr
		}
		if cerr != nil {
			if stop := a.stopOnDestinationChange("backup", cerr, res.Files); stop != nil {
				return nil, stop
			}
			res.Failed++
			continue
		}
		if streamHash != f.Hash {
			res.Changed++ // faithful copy of the CURRENT source, which drifted from the catalog
		}
		sample, _ := dest.SampleHashRel(mrel)
		refs = append(refs, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: n, Hash: streamHash, SampleHash: sample})
		if damaged {
			res.Damaged = append(res.Damaged, mrel)
		}
		res.Files++
		res.Bytes += n
	}

	// The copies are recorded only if the destination is still the folder checked.
	if stop := a.stopOnDestinationChange("backup", dest.checkRoot(), res.Files); stop != nil {
		return nil, stop
	}
	if err := a.finishKeeping(dest, vol, plan); err != nil {
		return nil, err
	}
	res.KeptSummary = plan.summary(dest)
	// The copies and this run's history entry are recorded together, before the
	// inventory files are written, so a stop while writing them never leaves
	// copies recorded without the backup that made them.
	if len(refs) > 0 {
		if res.Unconfirmed, err = a.mergeMirrorRefs(collectionID, vol, destDir, refs); err != nil {
			return nil, err
		}
	}
	if res.Files > 0 {
		a.recordBackupSession(collectionID, vol, base, mode, res.Files, res.Bytes, folderIDs, scopePrefix, destDir, res)
	}
	progress(0.96, "refreshing volume inventory sidecar")
	sc, serr := a.writeVolumeInventoryTo(dest, vol)
	if stop := a.stopOnDestinationChange("backup", serr, -1); stop != nil {
		return nil, stop
	}
	if serr == nil {
		res.Sidecar = sc
	}
	a.Store.Log("incremental", fmt.Sprintf("%s → %s (%s, base=%s): %d files (%.1f GB), %d changed, %d failed",
		coll.Name, vol.Label, destDir, base, res.Files, float64(res.Bytes)/1e9, res.Changed, res.Failed))
	res.Message = res.mirrorMessage(vol.Label)
	progress(1.0, fmt.Sprintf("backed up %d changed file(s) to %s", res.Files, vol.Label))
	return res, nil
}

// recordBackupSession appends the named history record and stamps its name onto res.
// When scopePrefix names a subfolder, the history name carries it so a scoped run is
// distinguishable from a whole-archive one.
func (a *App) recordBackupSession(collectionID int, vol *Volume, base, mode string, files int, bytes int64, folderIDs []int, scopePrefix, dest string, res *BackupChangesResult) {
	now := time.Now().UTC()
	name := fmt.Sprintf("Incremental to %s — %d file(s), %s, %s", vol.Label, files, humanBytes(bytes), now.Format("2006-01-02"))
	if scope := a.Store.scopeDisplay(collectionID, scopePrefix); scope != "" {
		name = fmt.Sprintf("Incremental to %s (%s) — %d file(s), %s, %s", vol.Label, scope, files, humanBytes(bytes), now.Format("2006-01-02"))
	}
	s := a.Store.AddBackupSession(&BackupSession{
		CollectionID: collectionID, VolumeID: vol.ID, VolumeLabel: vol.Label,
		Base: base, Mode: mode, Files: files, Bytes: bytes, FolderIDs: folderIDs, At: now, Name: name, Dest: dest,
	})
	res.SessionID, res.Name = s.ID, name
}

// uncheckedNote says that files were left out because of copies not checked yet.
func uncheckedNote(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" Warning: %d file(s) were left out because this volume has a copy of them, but Obelisk has not confirmed that copy. Run a full Verify of it to be sure; a tape set has to be written again.", n)
}

// mirrorMessage is what a mirror run needs the user to know beyond its counts, or "".
func (r *BackupChangesResult) mirrorMessage(label string) string {
	var b strings.Builder
	if r.Identical > 0 {
		fmt.Fprintf(&b, " %d file(s) were already there and match, so they were not copied.", r.Identical)
	}
	if n := len(r.Damaged); n > 0 {
		fmt.Fprintf(&b, " Warning: %d file(s) on %s no longer matched their backup (%s). Obelisk wrote them again and kept the old files under %s. Check that drive's health.", n, label, firstNames(r.Damaged), mirrorPreviousDir)
	}
	if n := len(r.Collisions); n > 0 {
		fmt.Fprintf(&b, " Warning: %d file(s) are not backed up, because a different file has the same path (%s). Nothing was replaced. Move or rename one of them, or back up to another folder.", n, firstNames(r.Collisions))
	}
	if n := len(r.Unreadable); n > 0 {
		fmt.Fprintf(&b, " Warning: the drive could not read %d file(s) already on it (%s), so they were not replaced. The drive may be failing. Back up to another drive.", n, firstNames(r.Unreadable))
	}
	if n := r.Failed - len(r.Unreadable); n > 0 {
		fmt.Fprintf(&b, " Warning: %d file(s) could not be copied. Run Back up changes again; if it keeps failing, check the source and the drive.", n)
	}
	if r.Unconfirmed > 0 {
		fmt.Fprintf(&b, " Warning: this drive's mirror failed an earlier check, and this run did not confirm %d of its files. Until it does, none of the mirror counts as a copy. Run Back up changes for the whole archive, with Everything not yet on this volume.", r.Unconfirmed)
	}
	b.WriteString(uncheckedNote(r.Unchecked))
	if b.Len() == 0 {
		return ""
	}
	return fmt.Sprintf("Backed up %d file(s) to %s.", r.Files, label) + b.String()
}

// firstNames is up to three of names, for a message.
func firstNames(names []string) string {
	if len(names) > 3 {
		return strings.Join(names[:3], ", ") + ", …"
	}
	return strings.Join(names, ", ")
}

// mergeMirrorRefs unions a delta's verified refs into the volume's mirror chunk
// (replacing entries for the same file, adding new ones) so the chunk always
// reflects the FULL set of files now on that volume — the incremental analogue of
// upsertMirrorChunk (which replaces wholesale for a full mirror).
//
// A mirror that does not count (a check of it failed) counts again only when every
// file in its record is among the refs. Otherwise its copy stays as it was and the
// number of files not among them is returned.
func (a *App) mergeMirrorRefs(archiveID int, vol *Volume, destDir string, deltaRefs []ChunkFileRef) (unconfirmed int, err error) {
	c := a.mirrorChunkOn(archiveID, vol.ID)
	if c == nil {
		// No mirror chunk on this volume yet — create one from the delta (same shape
		// as a first full mirror).
		_, err := a.upsertMirrorChunk(archiveID, vol, destDir, deltaRefs, "mirror")
		return 0, err
	}
	listed, err := a.Store.ChunkFiles(c.ID)
	if err != nil {
		return 0, err
	}
	merged := map[int]ChunkFileRef{}
	for _, r := range listed {
		merged[r.FileID] = r
	}
	inDelta := map[int]bool{}
	for _, r := range deltaRefs {
		merged[r.FileID], inDelta[r.FileID] = r, true
	}
	refs := make([]ChunkFileRef, 0, len(merged))
	var sum int64
	for id, r := range merged {
		refs = append(refs, r)
		sum += r.SizeBytes
		if !inDelta[id] {
			unconfirmed++
		}
	}
	if c.countsOn(vol.ID) {
		unconfirmed = 0
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].RelPath < refs[j].RelPath })
	now := time.Now().UTC()
	ok := true
	c.FileCount, c.EncBytes, c.DataBytes = len(refs), sum, sum
	if unconfirmed == 0 {
		c.WrittenDest, c.VerifiedAt, c.VerifyOK, c.Status = destDir, &now, &ok, StatusAdoptedVerified
	}
	if err := a.Store.SetChunkLists(c, refs, nil); err != nil {
		return 0, err
	}
	if unconfirmed == 0 {
		a.Store.RecordCopy(c, vol.ID, destDir, true)
		a.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: true, Path: destDir, Note: "incremental mirror backup"})
	}
	a.Store.UpdateChunk(c)
	return unconfirmed, nil
}

// planDeltaPackages plans media-sized PLANNED packages from an explicit delta file
// set (for tape/optical incrementals), grouped by source root and batched by the
// volume's payload budget — the same shape Plan produces, but over the delta rather
// than the whole archive. The packages are then built & written by the normal engine.
func (a *App) planDeltaPackages(coll *Collection, files []*File, vol *Volume, progress func(float64, string)) ([]*Chunk, error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	par2 := a.effectiveIntegrity(coll.ID, cfg).Par2Redundancy
	mediaKind := nonEmpty(vol.Kind, "LTO8")
	target := MediaPresets[mediaKind]
	if target <= 0 {
		target = MediaPresets["LTO8"]
	}
	payload := int64(float64(target) / (1 + float64(par2)/100) * 0.985)

	folders := map[int]string{}
	for _, f := range a.Store.FoldersOf(coll.ID) {
		folders[f.ID] = f.Path
	}
	byRoot := map[int][]*File{}
	var big []*File
	for _, f := range files {
		if f.SizeBytes > payload {
			big = append(big, f)
			continue
		}
		byRoot[f.FolderID] = append(byRoot[f.FolderID], f)
	}
	safe := safeName(coll.Name)
	if safe == "" {
		safe = "COLL"
	}
	seq := len(a.Store.Chunks(coll.ID))
	var out []*Chunk
	fids := make([]int, 0, len(byRoot))
	for fid := range byRoot {
		fids = append(fids, fid)
	}
	sort.Ints(fids)
	for _, fid := range fids {
		group := byRoot[fid]
		sort.Slice(group, func(i, j int) bool { return group[i].RelPath < group[j].RelPath })
		var batch []ChunkFileRef
		var size int64
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			seq++
			c, err := a.Store.AddChunkErr(Chunk{CollectionID: coll.ID, Name: fmt.Sprintf("%s-INC%04d", safe, seq),
				Status: "PLANNED", MediaKind: mediaKind, TargetBytes: target, DataBytes: size,
				FileCount: len(batch), SrcRoot: folders[fid], HashAlg: "SHA256", Par2: par2,
				Files: append([]ChunkFileRef{}, batch...)})
			if err != nil {
				return err
			}
			out = append(out, c)
			batch, size = nil, 0
			return nil
		}
		for _, f := range group {
			if len(batch) > 0 && size+f.SizeBytes > payload {
				if err := flush(); err != nil {
					return nil, err
				}
			}
			batch = append(batch, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
			size += f.SizeBytes
		}
		if err := flush(); err != nil {
			return nil, err
		}
	}
	sort.Slice(big, func(i, j int) bool { return big[i].RelPath < big[j].RelPath })
	for _, f := range big {
		seq++
		segs := planSegments(f.SizeBytes+4096, target)
		c, err := a.Store.AddChunkErr(Chunk{CollectionID: coll.ID, Name: fmt.Sprintf("%s-INC%04d", safe, seq),
			Status: "PLANNED", MediaKind: mediaKind, TargetBytes: target, DataBytes: f.SizeBytes,
			FileCount: 1, SrcRoot: folders[f.FolderID], HashAlg: "SHA256", Par2: par2, Spanned: true, Segments: segs,
			Files: []ChunkFileRef{{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash}}})
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	_ = cfg
	return out, nil
}
