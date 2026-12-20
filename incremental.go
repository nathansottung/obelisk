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
	if strings.TrimSpace(destDir) != "" {
		if free, ferr := diskFree(destDir); ferr == nil {
			d.FreeBytes, d.FreeKnown = free, true
			d.Fits = free >= d.Bytes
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
	// Differs: files on record in the mirror here whose content is not what was
	// recorded. They were left where they are, and the mirror does not count.
	Differs []string `json:"differs,omitempty"`
	// Unreadable: files already on the drive that could not be read. They were left
	// where they are; those this run was to write count as failed.
	Unreadable []string `json:"unreadable,omitempty"`
	// Read: files on record that the run read there and found right, so not copied.
	Read int `json:"read,omitempty"`
	// Dropped: files taken off the mirror's record because they are not on the drive.
	Dropped int `json:"dropped,omitempty"`
	// LabelsOnly: every file of a failed mirror is right, but a full check cannot
	// confirm it yet, because it holds more than one folder.
	LabelsOnly bool `json:"labels_only,omitempty"`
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

	known        int    // how many of Differs are another backup's
	unreadFailed int    // how many of Failed are in Unreadable
	wrongDrive   string // mirrorOnDrive.wrongDrive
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

	// The mirror already there: read in full unless it counts at this folder.
	tell := paced(func(i, n int, rel string) {
		progress(0.01, fmt.Sprintf("reading what is already on the drive, %d/%d — %s", i, n, rel))
	})
	onDrive, err := a.openMirror(dest, collectionID, vol, destDir, tell)
	if err != nil {
		return nil, err
	}
	files, atRoot := onDrive.leaveOut(files)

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
		if multi && !atRoot[f.ID] {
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
	earlier := onDrive.refs          // fileID -> its ref in the volume's record
	recordedAt := map[string][]int{} // path in the record -> the files recorded there
	for _, r := range earlier {
		recordedAt[r.RelPath] = append(recordedAt[r.RelPath], r.FileID)
	}
	// What is there now: Obelisk's own earlier copy is kept as a previous version
	// before its new copy takes the name; the same content is left alone.
	// A file there that cannot be read is left alone, and the run goes on.
	unread := map[string]error{}
	plan, err := a.planMirrorKeeps(dest, collectionID, vol.ID, files, mrels, shared, unread, tell)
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
		prev, ok := earlier[f.ID]
		// leftThere reports a file at mrel that the run neither reads nor replaces.
		leftThere := func(cause error) {
			if ok && !onDrive.other {
				onDrive.look(prev) // what it says of the mirror already there
			}
			switch {
			case cause != nil:
				a.Store.Log("incremental", cause.Error())
				res.Unreadable = append(res.Unreadable, mrel)
				res.Failed++
				res.unreadFailed++
			case onDrive.found[f.ID].state != refDiffers: // those are named in res.Differs
				res.Collisions = append(res.Collisions, mrel)
			}
		}
		if rerr := unread[mrel]; rerr != nil {
			leftThere(rerr)
			continue
		}
		if _, err := dest.Stat(mrel); err == nil {
			own := ok && prev.RelPath == f.RelPath && prev.Hash != ""
			var herr error
			if own {
				var h string
				h, herr = dest.HashRel(mrel)
				own = herr == nil && h == prev.Hash
			}
			at := recordedAt[mrel]
			if (!own || onDrive.other) && plan.same[mrel] && (len(at) == 0 || len(at) == 1 && at[0] == f.ID) {
				// Exactly this file's content, and no other file's recorded copy: an
				// earlier run put it there, then stopped and recorded nothing.
				sample, _ := dest.SampleHashRel(mrel)
				refs = append(refs, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: plan.sizes[mrel], Hash: plan.existing[mrel], SampleHash: sample})
				onDrive.labelled = onDrive.labelled || mrel != f.RelPath
				res.Files++
				continue
			}
			if !own {
				leftThere(herr)
				continue
			}
		}
		if i%25 == 0 || len(files) < 50 {
			report(fmt.Sprintf("backing up %d/%d — %s", i+1, len(files), f.RelPath))
		}
		if plan.same[mrel] { // its earlier copy is already this content
			continue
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
		onDrive.labelled = onDrive.labelled || mrel != f.RelPath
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
	if err := onDrive.mergeMirrorRefs(destDir, refs, res); err != nil {
		return nil, err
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
	if res.known, err = onDrive.anotherBackups(res.Differs); err != nil {
		return nil, err
	}
	res.wrongDrive = onDrive.wrongDrive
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

// paced passes on at most about one call a second, and the last.
func paced(tell func(i, n int, rel string)) func(i, n int, rel string) {
	var last time.Time
	return func(i, n int, rel string) {
		if now := time.Now(); i == n || now.Sub(last) > time.Second {
			last = now
			tell(i, n, rel)
		}
	}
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
