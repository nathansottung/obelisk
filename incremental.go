package main

// incremental.go — "Back up what's new." An explicit incremental workflow layered
// over the existing delta machinery. It never keeps "last backup" bookkeeping: every
// run RECOMPUTES the delta from the catalog, so an interrupted or skipped run just
// self-heals on the next run. Two plainly-labeled bases:
//
//   - "volume"     → everything not yet on THIS volume (hashes absent from that
//                    volume's copies) — for rotating per-drive incrementals;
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
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	AlreadyDone  bool        `json:"already_current"` // true when the delta is empty and nothing was left out
	LeftOut      int         `json:"files_left_out,omitempty"`
	Warnings     []string    `json:"warnings,omitempty"` // the files left out
}

// normBase / normMode clamp to the known values (default: volume base, mirror mode).
func normBase(v string) string {
	if strings.EqualFold(v, BaseProtection) {
		return BaseProtection
	}
	return BaseVolume
}

// defaultModeForVolume picks mirror for hard drives, SSDs and flash drives, and
// for any kind it does not know, and package for tape and optical.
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

// onVolumeChunks calls fn for each file listed (Files, and with claimed also
// UnknownFiles) by a package with a current copy on a volume, and not in one that
// failed. claimed also takes failed copies and files held back: whatever some backup
// has on record.
func (a *App) onVolumeChunks(volumeID int, claimed bool, fn func(c *Chunk, r ChunkFileRef)) error {
	for _, c := range a.Store.Chunks(0) {
		on := false
		for _, cp := range c.Copies {
			if cp.VolumeID == volumeID && !cp.Superseded && (claimed || !copyFailed(c, cp)) {
				on = true
				break
			}
		}
		if !on {
			continue
		}
		listed, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return err
		}
		if claimed {
			unknown, err := a.Store.ChunkUnknownFiles(c.ID)
			if err != nil {
				return err
			}
			listed = append(listed, unknown...)
		}
		for _, r := range listed {
			fn(c, r)
		}
	}
	return nil
}

// hashesOnVolume is the set of content hashes some backup has on record on a volume,
// failed copies and files held back included: what may be at a path there, whichever
// file it was backed up as.
func (a *App) hashesOnVolume(volumeID int) (map[string]bool, error) {
	set := map[string]bool{}
	err := a.onVolumeChunks(volumeID, true, func(_ *Chunk, r ChunkFileRef) {
		if r.Hash != "" {
			set[r.Hash] = true
		}
	})
	return set, err
}

// fileVersion is one version of one catalog file.
type fileVersion struct {
	fileID int
	hash   string
}

// adoptedAt is bytes an adopted listing (one that names no catalog file) holds at a
// path, in one archive.
type adoptedAt struct {
	collectionID int
	rel, hash    string
}

// versionsOnVolume is what the "volume" base subtracts: the versions of files
// already recorded as a current copy on a volume, and not in one that failed. A file
// is on the volume only as the version a listing names, so a file whose bytes equal
// another file's is still copied. This base is about paths, unlike protection credit,
// which goes by content: a renamed file counts as protected, but a mirror copies it
// again to its new path. A listing of no catalog file (an adopted one) names a path
// and bytes, and counts for a file of the same archive at that path with those bytes.
// content is every (archive, hash, size) the volume holds under any path.
func (a *App) versionsOnVolume(volumeID int) (versions map[fileVersion]bool, adopted map[adoptedAt]bool, content map[contentKey]bool, err error) {
	versions, adopted, content = map[fileVersion]bool{}, map[adoptedAt]bool{}, map[contentKey]bool{}
	err = a.onVolumeChunks(volumeID, false, func(c *Chunk, r ChunkFileRef) {
		switch {
		case r.Hash == "":
		case r.FileID == 0:
			content[contentKey{c.CollectionID, r.Hash, r.SizeBytes}] = true
			adopted[adoptedAt{c.CollectionID, filepath.ToSlash(r.RelPath), r.Hash}] = true
		default:
			versions[fileVersion{r.FileID, r.Hash}] = true
			content[contentKey{c.CollectionID, r.Hash, r.SizeBytes}] = true
		}
	})
	return versions, adopted, content, err
}

// incrementalDelta computes the delta file set for a base over a collection, scoped
// to folderIDs (empty = whole archive) and, optionally, to a folder path prefix
// (scopePrefix; empty = no prefix filter — the Archives folder-tree scope). Only
// files with a resolvable source folder are eligible (they must be locatable on disk
// to copy). Stateless: recomputed every call, so it self-heals across
// interrupted/skipped runs.
func (a *App) incrementalDelta(collectionID int, folderIDs []int, volumeID int, base, scopePrefix string) ([]*File, error) {
	coll := a.Store.Collection(collectionID)
	if coll == nil {
		return nil, fmt.Errorf("archive %d not found", collectionID)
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

	gone := newGoneCheck(func(folderID int) string { return folderPath[folderID] })
	links := linkList{}

	var eligible func(f *File) bool
	switch normBase(base) {
	case BaseProtection:
		statuses, err := a.Store.FileStatuses(collectionID)
		if err != nil {
			return nil, err
		}
		eligible = func(f *File) bool {
			st := statuses[f.ID]
			return st != StatusComplete && st != StatusOverComplete
		}
	default: // volume
		onVol, adopted, content, err := a.versionsOnVolume(volumeID)
		if err != nil {
			return nil, err
		}
		eligible = func(f *File) bool {
			if f.Hash == "" {
				return true
			}
			if onVol[fileVersion{f.ID, f.Hash}] || adopted[adoptedAt{f.CollectionID, filepath.ToSlash(f.RelPath), f.Hash}] {
				return false
			}
			// Not at its own path on the volume. A file that has gone from its source
			// (renamed or deleted; a scan never drops its record) whose exact bytes the
			// volume holds under another path is backed up, and is not offered every run.
			// The same goes for a file that is now a link or below one.
			// A file still at its source is copied to its own path, whatever else the
			// volume holds. "Gone" means the source is demonstrably there and the file is
			// not (see goneCheck): a drive that is unplugged, a share that is unreachable
			// or an empty mount folder says nothing about the file, which stays in the delta.
			if content[contentKey{f.CollectionID, f.Hash, f.SizeBytes}] {
				return !gone.has(f) && !links.linked(folderPath[f.FolderID], f.RelPath)
			}
			return true
		}
	}

	var out []*File
	for f, err := range a.Store.FilesOf(collectionID) {
		if err != nil {
			return nil, err
		}
		if inScope(f) && eligible(f) {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out, nil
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
	files, err := a.incrementalDelta(collectionID, folderIDs, volumeID, base, scopePrefix)
	if err != nil {
		return nil, err
	}
	resolvedMode := ModeMirror
	if vol != nil {
		resolvedMode = normMode(mode, vol)
	} else if strings.EqualFold(strings.TrimSpace(mode), ModePackage) {
		resolvedMode = ModePackage
	}
	paths := folderPaths(a.Store.FoldersOf(collectionID))
	files, linked := splitLinked(files, paths)
	d := &BackupDelta{CollectionID: collectionID, VolumeID: volumeID, Base: normBase(base),
		Mode: resolvedMode, Dest: destDir, Files: len(files),
		LeftOut: len(linked), Warnings: linkWarnings(linked, paths)}
	for _, f := range files {
		d.Bytes += f.SizeBytes
	}
	d.Roles = a.roleBreakdown(files)
	d.AlreadyDone = len(files) == 0 && len(linked) == 0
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
	Dest       string   `json:"dest,omitempty"`
	Sidecar    string   `json:"sidecar,omitempty"`
	Planned    []string `json:"planned_packages,omitempty"` // package mode: the PLANNED chunks to build & write
	Name       string   `json:"name,omitempty"`
	Message    string   `json:"message,omitempty"`
	Warnings   []string `json:"warnings,omitempty"` // the files left out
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
	return a.BackupChangesSized("", collectionID, folderIDs, volumeID, base, mode, destDir, throttleMbps, scopePrefix, progress)
}

// BackupChangesSized is BackupChanges with the media type the person chose for a
// disc or tape volume (one of the presets, such as "BD-R25"); "" takes the default.
func (a *App) BackupChangesSized(mediaKind string, collectionID int, folderIDs []int, volumeID int, base, mode, destDir string, throttleMbps float64, scopePrefix string, progress func(float64, string)) (out *BackupChangesResult, err error) {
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

	files, err := a.incrementalDelta(collectionID, folderIDs, volumeID, base, scopePrefix)
	if err != nil {
		return nil, err
	}
	res := &BackupChangesResult{Base: base, Mode: mode, Dest: destDir}
	paths := folderPaths(a.Store.FoldersOf(collectionID))
	all := files // the layout on the drive counts the folders of what is left out too
	files, linked := splitLinked(files, paths)
	res.Warnings = linkWarnings(linked, paths)
	defer func() { // on every message below
		if out != nil && len(out.Warnings) > 0 {
			out.Message += " Warning: " + strings.Join(out.Warnings, " ")
		}
	}()
	if len(files) == 0 {
		res.Message = "Already current — nothing new to back up to " + vol.Label + "."
		if len(linked) > 0 {
			res.Message = "Nothing new to back up to " + vol.Label + "."
		}
		progress(1.0, res.Message)
		return res, nil
	}

	again, err := a.againNote(volumeID, files)
	if err != nil {
		return nil, err
	}
	if mode == ModePackage {
		planned, sizeNote, err := a.planDeltaPackages(coll, files, vol, destDir, mediaKind, progress)
		if err != nil {
			return nil, err
		}
		for _, c := range planned {
			res.Planned = append(res.Planned, c.Name)
			res.Files += c.FileCount
			res.Bytes += c.DataBytes
		}
		res.Message = fmt.Sprintf("Planned %d package(s) from %d changed file(s) — build & write them from Packages to land verified copies on %s.", len(planned), res.Files, vol.Label) + sizeNote + again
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
	driveUnconfirmed, driveRead, err := a.checkDriveMatch(volumeID, driveFolder(destDir), a.sourceFolders(collectionID))
	if err != nil {
		return nil, err
	}
	dest, err := a.Store.AuthorizeDestination(destDir)
	if err != nil {
		return nil, err
	}
	defer dest.Close()
	if err := dest.CheckFileSizes(fileSizes(files)); err != nil {
		return nil, err
	}
	res.DestinationNotes = dest.Notes()
	logDestinationNotes(a.Store, "backup", dest, 0)

	a.Store.BeginBatch()
	defer endBatchInto(a.Store, &err)
	defer logDestinationNotes(a.Store, "backup", dest, len(res.DestinationNotes))

	folderPath := map[int]string{}
	for _, f := range a.Store.FoldersOf(collectionID) {
		folderPath[f.ID] = f.Path
	}
	usedFolders := map[int]bool{}
	var totalBytes int64
	for _, f := range all {
		usedFolders[f.FolderID] = true
	}
	label := mirrorFolderLabels(usedFolders, folderPath)
	multi := len(usedFolders) > 1
	flushedDirs, unstored := map[string]bool{}, map[int]bool{} // as in MirrorToVolume
	failed, err := a.readFailedMirror(dest, collectionID, vol.ID, folderPath, flushedDirs, res, progress)
	if err != nil {
		return nil, err
	}
	files = slices.DeleteFunc(files, func(f *File) bool { return failed.skip[f.ID] })
	for _, f := range files {
		totalBytes += f.SizeBytes
	}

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
	rec, err := a.mirrorRecordOn(collectionID, vol.ID)
	if err != nil {
		return nil, err
	}
	recordedAt := map[string][]int{} // path in the record -> the files recorded there
	for _, r := range rec.earlier {
		recordedAt[r.RelPath] = append(recordedAt[r.RelPath], r.FileID)
	}
	// What is there now: Obelisk's own earlier copy is kept as a previous version
	// before its new copy takes the name; the same content is left alone.
	plan, err := a.planMirrorKeeps(dest, collectionID, vol.ID, files, mrels, shared)
	if err != nil {
		return nil, err
	}
	defer func() { // as in MirrorToVolume
		if !errors.Is(err, errMirrorCrashed) {
			err = errors.Join(err, a.settleRecord(collectionID, vol, plan, unstored, refs))
		}
	}()
	clash := 0
	for i, f := range files {
		srcRoot := folderPath[f.FolderID]
		srcPath := filepath.Join(srcRoot, filepath.FromSlash(f.RelPath))
		mrel := mrels[i]
		if shared[i] {
			clash++
			res.Collisions = append(res.Collisions, mrel)
			continue
		}
		if _, err := dest.Stat(mrel); err == nil {
			prev, ok := rec.earlier[f.ID]
			_, credited := rec.credited[f.ID]
			own := ok && prev.RelPath == f.RelPath && prev.Hash != ""
			if own {
				h, herr := dest.HashRel(mrel)
				own = herr == nil && h == prev.Hash
			}
			at := recordedAt[mrel]
			if !(own && credited) && plan.same[mrel] && (len(at) == 0 || len(at) == 1 && at[0] == f.ID) {
				// Exactly this file's content, and no other file's recorded copy: an
				// earlier run put it there, then stopped or could not get the drive to
				// confirm it, and recorded nothing. Credited once it is confirmed.
				if err := dest.flushPresent(mrel, flushedDirs, false); err != nil {
					a.Store.Log("incremental", fmt.Sprintf("%s: not credited: the file there has the right content, but the drive did not confirm that it is stored: %v", mrel, err))
					res.Failed++
					unstored[f.ID] = true
					continue
				}
				sample, _ := dest.SampleHashRel(mrel)
				refs = append(refs, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: plan.sizes[mrel], Hash: plan.existing[mrel], SampleHash: sample})
				res.Files++
				continue
			}
			if !own {
				res.Collisions = append(res.Collisions, mrel)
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
		if plan.takes[mrel] {
			if err := a.holdReplaced(plan); err != nil {
				a.Store.Log("incremental", fmt.Sprintf("%s: not replaced: %v", mrel, err))
				res.Failed++
				continue
			}
		}
		streamHash, n, cerr := copyVerifyKeeping(dest, plan, srcRoot, srcPath, mrel, f.ID, th, func(d int64) {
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
			unstored[f.ID] = errors.Is(cerr, errPublishedNotDurable)
			if stop := a.stopOnDestinationChange("backup", cerr, res.Files); stop != nil {
				return nil, stop
			}
			res.Failed++
			a.Store.Log("incremental", fmt.Sprintf("%s: not credited: %v", mrel, cerr))
			continue
		}
		if streamHash != f.Hash {
			res.Changed++ // faithful copy of the CURRENT source, which drifted from the catalog
		}
		sample, _ := dest.SampleHashRel(mrel)
		refs = append(refs, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: n, Hash: streamHash, SampleHash: sample})
		res.Files++
		res.Bytes += n
	}

	// The copies are recorded only if the destination is still the folder checked.
	if stop := a.stopOnDestinationChange("backup", dest.checkRoot(), res.Files); stop != nil {
		return nil, stop
	}
	if err := a.recheckDrive(volumeID, destDir, a.sourceFolders(collectionID), driveRead); err != nil {
		return nil, err
	}
	if err := a.settleRecord(collectionID, vol, plan, unstored, refs); err != nil {
		return nil, err
	}
	if err := a.finishKeeping(dest, vol, plan); err != nil {
		return nil, err
	}
	res.KeptSummary = plan.summary(dest)
	// The copies and this run's history entry are recorded together, before the
	// inventory files are written, so a stop while writing them never leaves
	// copies recorded without the backup that made them.
	res.DestinationNotes = dest.Notes()
	for _, r := range refs {
		delete(failed.owed, r.FileID)
	}
	counts := len(failed.owed) == 0
	if len(refs) > 0 || counts && len(failed.skip) > 0 {
		if err := a.mergeMirrorRefs(collectionID, vol, destDir, refs, counts, &driveUnconfirmed); err != nil {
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
	if res.Message, err = a.mirrorMessage(dest, vol, failed, clash, res); err != nil {
		return nil, err
	}
	res.Message += again
	if strings.Contains(res.Message, "Warning:") {
		a.Store.Log("incremental", coll.Name+": "+res.Message)
	}
	progress(1.0, res.Message)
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

// mergeMirrorRefs unions a delta's verified refs into the volume's mirror chunk
// (replacing entries for the same file, adding new ones) so the chunk always
// reflects the FULL set of files now on that volume — the incremental analogue of
// upsertMirrorChunk (which replaces wholesale for a full mirror). counts false only
// lists the files: the mirror failed its check, and not all of it is known to be right.
func (a *App) mergeMirrorRefs(archiveID int, vol *Volume, destDir string, deltaRefs []ChunkFileRef, counts bool, unconfirmed *bool) error {
	now := time.Now().UTC()
	ok := true
	for _, c := range a.Store.Chunks(archiveID) {
		if !c.Mirror || c.MirrorRoot != "" { // as mirrorChunkOn
			continue
		}
		onVol := false
		for _, cp := range c.Copies {
			if cp.VolumeID == vol.ID && !cp.Superseded {
				onVol = true
				break
			}
		}
		if !onVol {
			continue
		}
		listed, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return err
		}
		merged := map[int]ChunkFileRef{}
		for _, r := range listed {
			merged[r.FileID] = r
		}
		for _, r := range deltaRefs {
			merged[r.FileID] = r
		}
		refs := make([]ChunkFileRef, 0, len(merged))
		var sum int64
		for _, r := range merged {
			refs = append(refs, r)
			sum += r.SizeBytes
		}
		sort.Slice(refs, func(i, j int) bool { return refs[i].RelPath < refs[j].RelPath })
		c.FileCount, c.EncBytes, c.DataBytes = len(refs), sum, sum
		if counts {
			c.WrittenDest, c.VerifiedAt, c.VerifyOK, c.Status = destDir, &now, &ok, StatusAdoptedVerified
		}
		unknown, err := a.unknownWithout(archiveID, vol, deltaRefs)
		if err != nil {
			return err
		}
		if err := a.Store.SetChunkLists(c, refs, unknown); err != nil {
			return err
		}
		if counts {
			// A delta wrote and read only its own files: it may set "drive not
			// confirmed", and clears it only when that is the whole copy.
			mark := unconfirmed
			if mark != nil && !*mark && !holdsOnly(refs, deltaRefs) {
				mark = nil
			}
			a.Store.RecordCopyMark(c, vol.ID, destDir, true, mark)
			a.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: true, Path: destDir, Note: "incremental mirror backup"})
		}
		a.Store.UpdateChunk(c)
		return nil
	}
	// No mirror chunk on this volume yet — create one from the delta (same shape as a
	// first full mirror).
	_, err := a.upsertMirrorChunkMark(archiveID, vol, "", destDir, deltaRefs, "mirror", nil, unconfirmed)
	return err
}

// holdsOnly reports whether every file of refs is one of written.
func holdsOnly(refs, written []ChunkFileRef) bool {
	ids := map[int]bool{}
	for _, r := range written {
		ids[r.FileID] = true
	}
	for _, r := range refs {
		if !ids[r.FileID] {
			return false
		}
	}
	return true
}

// planDeltaPackages plans media-sized PLANNED packages from an explicit delta file
// set (for tape/optical incrementals), grouped by source root and batched by the
// volume's payload budget — the same shape Plan produces, but over the delta rather
// than the whole archive. The packages are then built & written by the normal engine.
func (a *App) planDeltaPackages(coll *Collection, files []*File, vol *Volume, destDir, chosen string, progress func(float64, string)) ([]*Chunk, string, error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, "", cfgErr
	}
	par2 := a.effectiveIntegrity(coll.ID, cfg).Par2Redundancy
	mediaKind, target, sizeNote, err := deltaPackageSize(vol, destDir, chosen, par2)
	if err != nil {
		return nil, "", err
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
	namer := a.newPackageNamer(coll, safeName(coll.Name), "INC")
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
			c, err := a.Store.AddChunkErr(Chunk{CollectionID: coll.ID, Name: namer.next(),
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
					return nil, "", err
				}
			}
			batch = append(batch, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
			size += f.SizeBytes
		}
		if err := flush(); err != nil {
			return nil, "", err
		}
	}
	sort.Slice(big, func(i, j int) bool { return big[i].RelPath < big[j].RelPath })
	for _, f := range big {
		segs := planSegments(f.SizeBytes+4096, target)
		c, err := a.Store.AddChunkErr(Chunk{CollectionID: coll.ID, Name: namer.next(),
			Status: "PLANNED", MediaKind: mediaKind, TargetBytes: target, DataBytes: f.SizeBytes,
			FileCount: 1, SrcRoot: folders[f.FolderID], HashAlg: "SHA256", Par2: par2, Spanned: true, Segments: segs,
			Files: []ChunkFileRef{{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash}}})
		if err != nil {
			return nil, "", err
		}
		out = append(out, c)
	}
	_ = cfg
	return out, sizeNote, nil
}

// deltaPackageSize is the media kind and package size for the packages of a
// "Back up changes" run onto vol. chosen is the media type the person picked for
// a disc or tape volume, and must fit the volume's kind. A volume named by a
// preset kind uses its size. Without a choice a disc is sized for a DVD-R and a
// tape for an LTO-8, the smallest of each; the note says which size was used,
// because a volume does not record its size. A drive is sized by the free space
// and file system of the folder, with a margin.
func deltaPackageSize(vol *Volume, destDir, chosen string, par2 int) (kind string, target int64, note string, err error) {
	k := strings.ToUpper(strings.TrimSpace(vol.Kind))
	if t := MediaPresets[k]; t > 0 {
		return k, t, "", nil
	}
	discs := []string{"DVD-R", "DVD-DL", "BD-R25", "BD-R50", "BD-R100"}
	tapes := []string{"LTO8", "LTO9"}
	pick := func(allowed []string, dflt string) (string, error) {
		c := strings.ToUpper(strings.TrimSpace(chosen))
		if c == "" {
			return dflt, nil
		}
		for _, a := range allowed {
			if a == c {
				return a, nil
			}
		}
		return "", fmt.Errorf("%q is not a media type for %s", chosen, vol.Label)
	}
	switch k {
	case "OPTICAL":
		m, perr := pick(discs, "DVD-R")
		if perr != nil {
			return "", 0, "", perr
		}
		return m, MediaPresets[m], fmt.Sprintf(" Packages are sized for a %s disc (%.1f GB). Choose another disc type in Back up changes if yours holds more.", m, float64(MediaPresets[m])/1e9), nil
	case "TAPE":
		m, perr := pick(tapes, "LTO8")
		if perr != nil {
			return "", 0, "", perr
		}
		return m, MediaPresets[m], fmt.Sprintf(" Packages are sized for an LTO-%s tape (%.1f TB). For LTO-7 or older, or any other size, plan the packages from Archives with a custom size.", strings.TrimPrefix(m, "LTO"), float64(MediaPresets[m])/1e12), nil
	}
	if destDir != "" {
		if free, ferr := pathFree(destDir); ferr == nil {
			if t, terr := driveTargetBytes(free, fileSystemAt(destDir), par2); terr == nil {
				return "CUSTOM", t, " Packages are sized to the free space of " + destDir + ".", nil
			}
		}
	}
	return "", 0, "", fmt.Errorf("Obelisk cannot tell how much %s holds, so it cannot size packages for it. Choose Mirror, or plan packages from Archives and give the size", vol.Label)
}

// fileSystemAt names the file system of the listed drive that holds path, or ""
// when it cannot be told. Only that one drive's volume information is read.
func fileSystemAt(path string) string {
	best := ""
	for _, r := range targetDriveRoots() {
		if underPath(path, r) && len(normPath(r)) > len(normPath(best)) {
			best = r
		}
	}
	if best == "" {
		return ""
	}
	if d, ok := probeWithin(best); ok {
		return d.FS
	}
	return ""
}

// checkMediaKind refuses a chosen media type that does not belong: it applies only to
// packages on a disc or tape volume, never to a drive or a mirror, and a disc type
// is for a disc volume, a tape type for a tape. Empty means none was chosen.
func checkMediaKind(chosen, volKind, mode string) error {
	c := strings.ToUpper(strings.TrimSpace(chosen))
	if c == "" {
		return nil
	}
	if MediaPresets[c] <= 0 {
		return fmt.Errorf("%q is not a media type", chosen)
	}
	k := strings.ToUpper(strings.TrimSpace(volKind))
	if mode == ModeMirror || (k != "OPTICAL" && k != "TAPE") {
		return fmt.Errorf("a media type applies only to packages on a disc or tape volume; a drive or a mirror is sized by its free space")
	}
	isTape := strings.HasPrefix(c, "LTO")
	if (k == "TAPE") != isTape {
		return fmt.Errorf("%s does not fit a %s volume", c, strings.ToLower(mediaVolumeWord(k)))
	}
	return nil
}

func mediaVolumeWord(k string) string {
	if k == "OPTICAL" {
		return "disc"
	}
	return "tape"
}

// goneCheck tells whether a catalog file has gone from its source folder, for the
// files a volume-base delta would offer. It says so only when the source is
// demonstrably there: the folder is a readable directory that is not empty (an unplugged
// drive, an unreachable share or an unmounted mount folder shows as missing or empty),
// and the file's folder, or the nearest folder above it that exists inside the source,
// can be read and does not list the file (or the missing folder). Any error along the
// way means unknown, and the file is kept. Each folder is looked at once.
type goneCheck struct {
	root     func(folderID int) string
	rules    PathRules
	mounted  map[int]bool
	names    map[string]map[string]bool // a folder's names as keys; nil value: not readable
	state    map[string]dirState        // what a folder is
	missing  map[string]bool            // a folder that is missing: is it gone for sure
	asked    map[string]int
	lstatMax int
}

type dirState int

const (
	dirUnknown dirState = iota
	dirThere
	dirMissing
)

func newGoneCheck(root func(folderID int) string) *goneCheck {
	return &goneCheck{root: root, rules: HostPathRules(), mounted: map[int]bool{}, names: map[string]map[string]bool{},
		state: map[string]dirState{}, missing: map[string]bool{}, asked: map[string]int{}, lstatMax: 32}
}

func (g *goneCheck) dirState(p string) dirState {
	if st, ok := g.state[p]; ok {
		return st
	}
	st := dirUnknown
	switch fi, err := os.Stat(p); {
	case err == nil && fi.IsDir():
		st = dirThere
	case errors.Is(err, fs.ErrNotExist):
		st = dirMissing
	}
	g.state[p] = st
	return st
}

// listing is the names in a folder, as comparison keys (nil when it cannot be read).
func (g *goneCheck) listing(dir string) map[string]bool {
	if names, ok := g.names[dir]; ok {
		return names
	}
	var names map[string]bool
	if ents, err := os.ReadDir(dir); err == nil {
		names = make(map[string]bool, len(ents))
		for _, e := range ents {
			names[g.rules.key(e.Name())] = true
		}
	}
	g.names[dir] = names
	return names
}

func (g *goneCheck) isMounted(folderID int) bool {
	if m, ok := g.mounted[folderID]; ok {
		return m
	}
	m := false
	if root := g.root(folderID); root != "" && g.dirState(root) == dirThere {
		if d, err := os.Open(root); err == nil {
			names, rerr := d.Readdirnames(1)
			m = rerr == nil && len(names) == 1 // not empty
			d.Close()
		}
	}
	g.mounted[folderID] = m
	return m
}

func (g *goneCheck) has(f *File) bool {
	if !g.isMounted(f.FolderID) {
		return false
	}
	root := g.root(f.FolderID)
	full := filepath.Join(root, filepath.FromSlash(f.RelPath))
	parent := filepath.Dir(full)
	switch g.dirState(parent) {
	case dirThere:
		// A few files of a folder are stat one by one (the folder may hold a million);
		// past that, the folder is read once.
		if _, read := g.names[parent]; !read && g.asked[parent] < g.lstatMax && isASCII(filepath.Base(full)) {
			g.asked[parent]++
			_, err := os.Lstat(full)
			return errors.Is(err, fs.ErrNotExist)
		}
		// A name with other letters is matched in the folder's listing: the same name can
		// be stored in two forms (see HostPathRules), which a stat tells apart.
		names := g.listing(parent)
		return names != nil && !names[g.rules.key(filepath.Base(full))]
	case dirMissing:
		if gone, ok := g.missing[parent]; ok {
			return gone
		}
		gone := g.missingFolderGone(root, parent)
		g.missing[parent] = gone
		return gone
	}
	return false
}

// missingFolderGone: the folder parent, inside root, does not exist. It is gone for
// sure when the nearest folder above it that exists can be read and does not list the
// name that leads down to it.
func (g *goneCheck) missingFolderGone(root, parent string) bool {
	for cur := parent; cur != root; {
		up := filepath.Dir(cur)
		if up == cur {
			return false
		}
		switch g.dirState(up) {
		case dirThere:
			names := g.listing(up)
			return names != nil && !names[g.rules.key(filepath.Base(cur))]
		case dirMissing:
			cur = up
		default:
			return false
		}
	}
	return false
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
