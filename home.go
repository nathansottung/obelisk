package main

// home.go — the Home overview answers ONE question in a single screen: "what does
// this tool know about ALL my data?" — and it must read correctly no matter how
// organized the user is. A NAS-centric user (source folders, packages, drift), a
// shoebox user (a stack of adopted drives and nothing else), and a mixed user all
// get a truthful picture:
//
//   1. Totals — distinct content known (deduped by hash across archives AND drive
//      snapshots), bytes, drives/volumes (connected now vs known only from an offline
//      snapshot), locations, last activity.
//   2. Your data — every archive as a card with its protection rollup, PLUS a
//      distinct card for UNGROUPED data: content known only from ingested drives that
//      belongs to no archive yet. Grouping only ever organizes the CATALOG; it never
//      moves a byte on any drive — the card says so.
//   3. Health — under-protected, drift alarms, verify-due, failing-SMART volumes,
//      unresolved conflicts; each a click-through.
//   4. Incremental-backup recognition — an adopted drive that is a near-subset of a
//      SOURCED archive (high content overlap) is characterized as a backup of that
//      archive, not mystery data; several such drives read as "periodic backups."
//
// Everything here is computed from the catalog (pure and testable); the only live
// probe — which volumes are connected right now — is injected by the handler so the
// core stays deterministic under test.

import (
	"fmt"
	"sort"
	"time"
)

// incrementalContainThreshold: a drive whose content is at least this fraction inside
// one SOURCED archive is read as a backup OF that archive rather than unknown data.
const incrementalContainThreshold = 0.85

// HomeTotals is the top strip: what the tool knows, in totals.
type HomeTotals struct {
	FilesKnown       int    `json:"files_known"` // distinct content across archives + drive snapshots (deduped by hash)
	BytesKnown       int64  `json:"bytes_known"`
	Archives         int    `json:"archives"`
	VolumesKnown     int    `json:"volumes_known"`
	VolumesOnline    int    `json:"volumes_online"`   // connected right now (live probe; 0 when not determined)
	VolumesSnapshot  int    `json:"volumes_snapshot"` // known from an offline inventory snapshot and NOT currently connected
	Locations        int    `json:"locations"`
	OnlinePending    bool   `json:"online_pending,omitempty"` // connected-now not looked up yet; ask /api/home/online
	OnlineUnsure     bool   `json:"online_unsure,omitempty"`  // some drive could not be identified, so "connected" may be incomplete
	LastActivityAt   string `json:"last_activity_at,omitempty"`
	LastActivityWhat string `json:"last_activity_what,omitempty"`
}

// HomeArchiveCard is one archive in the "Your data" panel.
type HomeArchiveCard struct {
	ID                int            `json:"id"`
	Name              string         `json:"name"`
	Sourceless        bool           `json:"sourceless"`
	Files             int            `json:"files"`
	Bytes             int64          `json:"bytes"`
	Protection        map[string]int `json:"protection"` // status -> file count
	UnderProt         int            `json:"under_protected"`
	Protected         int            `json:"protected"`
	DriftChanges      int            `json:"drift_changes"`
	DriftUnknown      int            `json:"drift_unknown,omitempty"`       // packaged files the last rescan could not read
	Packages          int            `json:"packages,omitempty"`            // packages of this archive
	PackagesDue       int            `json:"packages_due,omitempty"`        // of those, needing attention
	PackageGoal       int            `json:"package_goal,omitempty"`        // checked copies wanted per package
	PackagesOldFailed int            `json:"packages_old_failed,omitempty"` // enough good copies, plus an old copy that failed its check
	GoalFrom          string         `json:"goal_from,omitempty"`           // "settings" or "profile"
}

// HomeUngrouped is the distinct card for content known only from drives, in no
// archive yet.
type HomeUngrouped struct {
	Files  int      `json:"files"`
	Bytes  int64    `json:"bytes"`
	Drives int      `json:"drives"`
	Labels []string `json:"labels,omitempty"` // a few contributing drive labels
}

// HomeIncremental characterizes an adopted drive as a backup of a sourced archive.
type HomeIncremental struct {
	VolumeID    int     `json:"volume_id"`
	Label       string  `json:"label"`
	ArchiveID   int     `json:"archive_id"`
	ArchiveName string  `json:"archive_name"`
	MatchFiles  int     `json:"match_files"`
	ContainPct  float64 `json:"contain_pct"`
	AsOf        string  `json:"as_of,omitempty"` // newest file mtime on the drive ≈ when this backup was taken
	Periodic    bool    `json:"periodic"`        // 2+ adopted drives back up the same archive
	Badge       string  `json:"badge"`           // ready-to-show one-liner
}

// HomeHealth is the health strip — every field a click-through in the UI.
type HomeHealth struct {
	UnderProtected int               `json:"under_protected"`
	NotBackedUp    int               `json:"not_backed_up"` // files with no copy at all (part of under_protected)
	GoalNotMet     int               `json:"goal_not_met"`  // files with a copy that does not meet their profile yet (part of under_protected)
	OutOfPolicy    int               `json:"out_of_policy"` // files needing a new check, or on media the profile does not allow (part of under_protected)
	Unassigned     int               `json:"unassigned"`    // files no protection profile covers yet
	Packages       HomePackageHealth `json:"packages"`
	DriftAlarms    int               `json:"drift_alarms"`
	DriftUnknown   int               `json:"drift_unknown,omitempty"` // packaged files the last rescans could not read
	DriftArchives  int               `json:"drift_archives"`
	VerifyDue      int               `json:"verify_due"`
	FailingVolumes int               `json:"failing_volumes"`
	OpenConflicts  int               `json:"open_conflicts"`
}

// HomeData is the whole overview payload.
type HomeData struct {
	Empty       bool              `json:"empty"` // truly nothing known yet → getting-started
	Totals      HomeTotals        `json:"totals"`
	Archives    []HomeArchiveCard `json:"archives"`
	Ungrouped   *HomeUngrouped    `json:"ungrouped,omitempty"`
	Incremental []HomeIncremental `json:"incremental,omitempty"`
	Health      HomeHealth        `json:"health"`
	Setup       SetupFacts        `json:"setup"`
}

// SetupFacts are the facts the getting-started checklist needs, read without the
// whole Home overview: nothing here walks files.
type SetupFacts struct {
	Empty        bool `json:"empty"`         // no archive, drive or snapshot yet
	Archives     int  `json:"archives"`      // archives that are not retired
	Scanned      bool `json:"scanned"`       // an archive holds at least one scanned file
	Packages     int  `json:"packages"`      // packages and mirrors on record
	Planned      int  `json:"planned"`       // packages planned here for an active archive: not mirrors, adopted ones or those of a removed archive
	Built        bool `json:"built"`         // a package was built (staged or written)
	VerifiedCopy bool `json:"verified_copy"` // at least one copy on a medium passed its check
}

func (a *App) setupFacts() SetupFacts {
	var f SetupFacts
	colls := a.Store.Collections()
	active := map[int]bool{}
	for _, c := range colls {
		if c.Retired {
			continue
		}
		active[c.ID] = true
		f.Archives++
		if !f.Scanned {
			if files, _, err := a.Store.FileStats(c.ID); err == nil && files > 0 {
				f.Scanned = true
			}
		}
	}
	for _, c := range a.Store.Chunks(0) {
		f.Packages++
		if !c.Mirror && !c.Adopted && active[c.CollectionID] {
			f.Planned++
		}
		switch c.Status {
		case "STAGED", "WRITING", "WRITTEN", "VERIFIED":
			f.Built = true
		}
		if c.StagedDir != "" {
			f.Built = true
		}
		if c.VerifiedCopyCount() > 0 {
			f.VerifiedCopy = true
		}
	}
	f.Empty = len(colls) == 0 && len(a.Store.Volumes()) == 0 && len(a.Store.VolumeSnapshots()) == 0
	return f
}

// HomeOverview computes the whole Home picture from the catalog. onlineVolumeIDs is
// the set of volumes connected RIGHT NOW (may be nil in tests / when not probed).
func (a *App) HomeOverview(onlineVolumeIDs map[int]bool) (HomeData, error) {
	return retrySnapshotRead(func() (HomeData, error) { return a.homeOverviewOnce(onlineVolumeIDs) })
}

func (a *App) homeOverviewOnce(onlineVolumeIDs map[int]bool) (HomeData, error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return HomeData{}, cfgErr
	}
	archives := a.Store.Collections()
	snapshots := a.Store.VolumeSnapshots()
	volumes := a.Store.Volumes()
	chunks := a.Store.Chunks(0)

	// Retired archives stop asking for attention. `retired` (either tier) hides the
	// archive as an entity (card, count, health nags, incremental feed); `hidden` (the
	// firm tier) additionally drops it from the global Files/Data-known totals. In BOTH
	// tiers the dedup grouping index below still includes their files, so a drive
	// holding them never reads as mystery. Active archives (for the incremental feed)
	// exclude retired.
	retired := map[int]bool{}
	hidden := map[int]bool{}
	activeArchives := make([]*Collection, 0, len(archives))
	for _, c := range archives {
		if c.Retired {
			retired[c.ID] = true
			if c.RetireHidden {
				hidden[c.ID] = true
			}
			continue
		}
		activeArchives = append(activeArchives, c)
	}

	var data HomeData
	data.Totals.Archives = len(activeArchives)
	data.Totals.VolumesKnown = len(volumes)
	data.Totals.Locations = distinctLocations(a.Store.Locations(), volumes)
	data.Totals.VolumesOnline = len(onlineVolumeIDs)

	// ---- grouped-hash index + per-archive hash sets ----
	// "grouped" content = anything an archive knows: its current files, retained prior
	// versions, and packaged bytes. A drive file matching any of these is not mystery
	// data. Per-archive SHA sets drive the incremental-backup containment test.
	groupedSha := map[string]bool{}
	groupedB3 := map[string]bool{}
	archiveSha := map[int]map[string]bool{}
	archiveB3 := map[int]map[string]bool{}
	for _, coll := range archives {
		sset := map[string]bool{}
		bset := map[string]bool{}
		for f, err := range a.Store.FilesOf(coll.ID) {
			if err != nil {
				return HomeData{}, err
			}
			if f.Hash != "" {
				sset[f.Hash] = true
				groupedSha[f.Hash] = true
			}
			if f.Blake3 != "" {
				bset[f.Blake3] = true
				groupedB3[f.Blake3] = true
			}
			for _, v := range f.Versions {
				if v.Hash != "" {
					sset[v.Hash] = true
					groupedSha[v.Hash] = true
				}
			}
		}
		archiveSha[coll.ID] = sset
		archiveB3[coll.ID] = bset
	}
	for _, c := range chunks {
		listed, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return HomeData{}, err
		}
		for _, ref := range listed {
			if ref.Hash == "" {
				continue
			}
			groupedSha[ref.Hash] = true
			if s := archiveSha[c.CollectionID]; s != nil {
				s[ref.Hash] = true
			}
		}
	}

	// ---- totals: distinct content known across archives + drives ----
	seen := map[string]bool{}
	addContent := func(hash string, size int64) {
		if hash == "" {
			data.Totals.FilesKnown++
			data.Totals.BytesKnown += size
			return
		}
		if !seen[hash] {
			seen[hash] = true
			data.Totals.FilesKnown++
			data.Totals.BytesKnown += size
		}
	}
	for _, coll := range archives {
		if hidden[coll.ID] {
			continue // firm-tier retired: excluded from the headline totals
		}
		for f, err := range a.Store.FilesOf(coll.ID) {
			if err != nil {
				return HomeData{}, err
			}
			addContent(f.Hash, f.SizeBytes)
		}
	}
	for _, snap := range snapshots {
		for sf, err := range a.Store.SnapshotFiles(snap.VolumeID) {
			if err != nil {
				return HomeData{}, err
			}
			addContent(sf.Hash, sf.SizeBytes)
		}
	}

	// ---- volumes: snapshot-only (offline) vs connected now ----
	for _, snap := range snapshots {
		if !onlineVolumeIDs[snap.VolumeID] {
			data.Totals.VolumesSnapshot++
		}
	}

	// ---- last activity ----
	if la := a.Store.LastAudit(); la != nil {
		data.Totals.LastActivityAt = la.At.Format(time.RFC3339)
		what := la.Action
		if la.Detail != "" {
			what = la.Detail
		}
		data.Totals.LastActivityWhat = what
	}

	// ---- archive cards + protection rollup ----
	archInfo := map[int]homeArch{}
	for _, coll := range archives {
		if retired[coll.ID] {
			continue // retired archives are hidden as an entity (and their under-protected nags with them)
		}
		prot, err := a.Store.Protection(coll.ID)
		if err != nil {
			return HomeData{}, err
		}
		cardProt := map[string]int{}
		for k, v := range prot.Summary {
			cardProt[k] = v
		}
		// A file with no profile and no copy counts as having no backup on the card too.
		cardProt[StatusNotBackedUp] += prot.UnassignedNoCopy
		cardProt[StatusUnassigned] -= prot.UnassignedNoCopy
		card := HomeArchiveCard{ID: coll.ID, Name: coll.Name, Sourceless: coll.IsSourceless(),
			Protection: cardProt}
		files, bytes, err := a.Store.FileStats(coll.ID)
		if err != nil {
			return HomeData{}, err
		}
		card.Files, card.Bytes = files, bytes
		card.UnderProt = cardProt[StatusNotBackedUp] + cardProt[StatusPartial] + cardProt[StatusOutOfPolicy]
		card.Protected = prot.Summary[StatusComplete] + prot.Summary[StatusOverComplete]
		if dr := a.Store.DriftReport(coll.ID); dr != nil {
			card.DriftChanges = dr.Changes()
			card.DriftUnknown = dr.Unknown()
		}
		data.Archives = append(data.Archives, card)
		data.Health.UnderProtected += card.UnderProt
		// A file with no profile and no copy has no backup, whatever its profile.
		data.Health.NotBackedUp += prot.Summary[StatusNotBackedUp] + prot.UnassignedNoCopy
		data.Health.GoalNotMet += prot.Summary[StatusPartial]
		data.Health.OutOfPolicy += prot.Summary[StatusOutOfPolicy]
		data.Health.Unassigned += prot.Summary[StatusUnassigned] - prot.UnassignedNoCopy
		ai := homeArch{Files: files}
		if prot.ArchiveProfile != nil {
			ai.ProfileCopies = prot.ArchiveProfile.RequiredCopies
		}
		pj := a.Store.packageProtection(coll.ID)
		ai.PkgStatus, ai.PkgMissing, ai.MirrorStatus, ai.MirrorMissing = pj.Status, pj.Missing, pj.MirrorStatus, pj.MirrorMissing
		ai.PkgAdds, ai.PkgOverdueOnly, ai.MirrorAdds, ai.MirrorOverdueOnly = pj.Adds, pj.OverdueOnly, pj.MirrorAdds, pj.MirrorOverdue
		// The files decide for an archive with files, but only when every count was read
		// and agrees: any file under-protected or without a profile means "not met".
		ai.FilesMet = homeFilesMet(files, prot, card.UnderProt)
		archInfo[coll.ID] = ai
	}

	// For a failed copy in an archive with files, ask once which packages hold nothing but
	// what the archive's current files cover.
	var failedIDs []int
	for _, c := range chunks {
		if ai, ok := archInfo[c.CollectionID]; !ok || ai.Files == 0 || retired[c.CollectionID] {
			continue
		}
		for _, cp := range c.Copies {
			if !cp.Superseded && cp.VerifyOK != nil && !*cp.VerifyOK {
				failedIDs = append(failedIDs, c.ID)
				break
			}
		}
	}
	if len(failedIDs) > 0 {
		covered := a.Store.packagesCovered(failedIDs)
		for _, c := range chunks {
			if covered[c.ID] {
				ai := archInfo[c.CollectionID]
				if ai.Covered == nil {
					ai.Covered = map[int]bool{}
				}
				ai.Covered[c.ID] = true
				archInfo[c.CollectionID] = ai
			}
		}
	}

	var pkgPer map[int]homeArchPackages
	data.Health.Packages, pkgPer = homePackageHealth(chunks, retired, cfg.RequiredCopies, archInfo, a.volumesByID())
	for i := range data.Archives {
		ap := pkgPer[data.Archives[i].ID]
		data.Archives[i].Packages, data.Archives[i].PackagesDue = ap.Packages, ap.Due
		data.Archives[i].PackagesOldFailed = ap.OldFailed
		data.Archives[i].PackageGoal, data.Archives[i].GoalFrom = ap.Goal, ap.GoalFrom
	}

	// ---- ungrouped data: drive content in no archive ----
	ungroupedSeen := map[string]bool{}
	ungroupedVols := map[int]string{}
	ung := &HomeUngrouped{}
	for _, snap := range snapshots {
		for sf, err := range a.Store.SnapshotFiles(snap.VolumeID) {
			if err != nil {
				return HomeData{}, err
			}
			grouped := (sf.Hash != "" && groupedSha[sf.Hash]) || (sf.Blake3 != "" && groupedB3[sf.Blake3])
			if grouped {
				continue
			}
			ungroupedVols[snap.VolumeID] = nonEmpty(snap.Label, fmt.Sprintf("vol#%d", snap.VolumeID))
			key := sf.Hash
			if key == "" {
				key = fmt.Sprintf("v%d|%s", snap.VolumeID, sf.RelPath)
			}
			if !ungroupedSeen[key] {
				ungroupedSeen[key] = true
				ung.Files++
				ung.Bytes += sf.SizeBytes
			}
		}
	}
	if ung.Files > 0 {
		ung.Drives = len(ungroupedVols)
		labels := make([]string, 0, len(ungroupedVols))
		for _, l := range ungroupedVols {
			labels = append(labels, l)
		}
		sort.Strings(labels)
		if len(labels) > 4 {
			labels = labels[:4]
		}
		ung.Labels = labels
		data.Ungrouped = ung
	}

	// ---- incremental-backup recognition ----
	// Two feeds, merged: content-containment against adopted-drive snapshots, PLUS the
	// explicit incremental "back up changes" sessions (which name their target volume
	// and archive directly — no heuristic needed).
	inc, err := a.detectIncrementalBackups(activeArchives, snapshots, archiveSha, archiveB3)
	if err != nil {
		return HomeData{}, err
	}
	data.Incremental = inc
	data.Incremental = append(data.Incremental, a.sessionIncrementals(activeArchives, data.Incremental)...)
	sort.Slice(data.Incremental, func(i, j int) bool {
		if data.Incremental[i].ArchiveName != data.Incremental[j].ArchiveName {
			return data.Incremental[i].ArchiveName < data.Incremental[j].ArchiveName
		}
		return data.Incremental[i].AsOf < data.Incremental[j].AsOf
	})

	// ---- remaining health signals ----
	drifted := map[int]bool{}
	for _, dr := range a.Store.DriftReports() {
		if retired[dr.CollectionID] {
			continue // no drift nags for a retired archive
		}
		if ch := dr.Changes(); ch > 0 {
			data.Health.DriftAlarms += ch
			drifted[dr.CollectionID] = true
		}
		data.Health.DriftUnknown += dr.Unknown()
	}
	data.Health.DriftArchives = len(drifted)
	months := cfg.VerifyDueMonths
	if months <= 0 {
		months = 12
	}
	cutoff := time.Now().AddDate(0, -months, 0)
	for _, c := range chunks {
		if retired[c.CollectionID] {
			continue // no verify-due nags for a retired archive's packages
		}
		if chunkVerifyDue(c, cutoff) {
			data.Health.VerifyDue++
		}
	}
	for _, v := range volumes {
		if volumeSmartFailing(v) {
			data.Health.FailingVolumes++
		}
	}
	data.Health.OpenConflicts = a.Store.OpenConflictCount(0)

	data.Setup = a.setupFacts()

	data.Empty = len(archives) == 0 && len(volumes) == 0 && len(snapshots) == 0
	return data, nil
}

// detectIncrementalBackups characterizes adopted drives that are near-subsets of a
// SOURCED archive. Several drives backing up the same archive read as "periodic
// backups"; one reads as "a backup." Purely descriptive — nothing is moved.
func (a *App) detectIncrementalBackups(archives []*Collection, snapshots []*VolumeSnapshot,
	archiveSha map[int]map[string]bool, archiveB3 map[int]map[string]bool) ([]HomeIncremental, error) {
	sourced := map[int]*Collection{}
	for _, c := range archives {
		if !c.IsSourceless() {
			sourced[c.ID] = c
		}
	}
	if len(sourced) == 0 {
		return nil, nil
	}
	var out []HomeIncremental
	perArchive := map[int]int{} // archiveID -> how many drives back it up
	for _, snap := range snapshots {
		if snap.TotalFiles < 3 {
			continue
		}
		bestAID, bestMatch := 0, 0
		var bestMax time.Time
		// One read of the drive's files, matched against every sourced archive.
		matched, maxMT := map[int]int{}, map[int]time.Time{}
		for sf, err := range a.Store.SnapshotFiles(snap.VolumeID) {
			if err != nil {
				return nil, err
			}
			for aid := range sourced {
				if (sf.Hash != "" && archiveSha[aid][sf.Hash]) || (sf.Blake3 != "" && archiveB3[aid][sf.Blake3]) {
					matched[aid]++
					if sf.ModTime.After(maxMT[aid]) {
						maxMT[aid] = sf.ModTime
					}
				}
			}
		}
		for aid := range sourced {
			if matched[aid] > bestMatch {
				bestAID, bestMatch, bestMax = aid, matched[aid], maxMT[aid]
			}
		}
		if bestAID == 0 {
			continue
		}
		contain := float64(bestMatch) / float64(snap.TotalFiles)
		if contain < incrementalContainThreshold {
			continue
		}
		perArchive[bestAID]++
		e := HomeIncremental{VolumeID: snap.VolumeID, Label: nonEmpty(snap.Label, fmt.Sprintf("vol#%d", snap.VolumeID)),
			ArchiveID: bestAID, ArchiveName: sourced[bestAID].Name, MatchFiles: bestMatch,
			ContainPct: round1(contain * 100)}
		if !bestMax.IsZero() {
			e.AsOf = bestMax.Format("2006-01-02")
		}
		out = append(out, e)
	}
	// Second pass: set periodic + badge text now that per-archive counts are known.
	for i := range out {
		out[i].Periodic = perArchive[out[i].ArchiveID] >= 2
		if out[i].Periodic {
			out[i].Badge = fmt.Sprintf("looks like periodic backups of %s", out[i].ArchiveName)
		} else {
			out[i].Badge = fmt.Sprintf("looks like a backup of %s", out[i].ArchiveName)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ArchiveName != out[j].ArchiveName {
			return out[i].ArchiveName < out[j].ArchiveName
		}
		return out[i].AsOf < out[j].AsOf
	})
	return out, nil
}

// sessionIncrementals turns explicit incremental "back up changes" sessions into
// recognized backups — natively, since each session already names its volume and the
// SOURCED archive it copied from. Skips (volume,archive) pairs already recognized by
// the snapshot-containment feed so a drive is never listed twice. Periodic when a
// volume received 2+ sessions, or when 2+ volumes back the same archive.
func (a *App) sessionIncrementals(archives []*Collection, existing []HomeIncremental) []HomeIncremental {
	sourced := map[int]*Collection{}
	for _, c := range archives {
		if !c.IsSourceless() {
			sourced[c.ID] = c
		}
	}
	if len(sourced) == 0 {
		return nil
	}
	type key struct{ vol, arch int }
	agg := map[key]*HomeIncremental{}
	sessCount := map[key]int{}
	archVols := map[int]map[int]bool{}
	for _, s := range a.Store.BackupSessions(0) {
		c := sourced[s.CollectionID]
		if c == nil {
			continue
		}
		k := key{s.VolumeID, s.CollectionID}
		e := agg[k]
		if e == nil {
			e = &HomeIncremental{VolumeID: s.VolumeID, Label: nonEmpty(s.VolumeLabel, fmt.Sprintf("vol#%d", s.VolumeID)),
				ArchiveID: s.CollectionID, ArchiveName: c.Name, ContainPct: 100}
			agg[k] = e
		}
		e.MatchFiles += s.Files
		if d := s.At.Format("2006-01-02"); d > e.AsOf {
			e.AsOf = d
		}
		sessCount[k]++
		if archVols[s.CollectionID] == nil {
			archVols[s.CollectionID] = map[int]bool{}
		}
		archVols[s.CollectionID][s.VolumeID] = true
	}
	seen := map[key]bool{}
	for _, e := range existing {
		seen[key{e.VolumeID, e.ArchiveID}] = true
	}
	var out []HomeIncremental
	for k, e := range agg {
		if seen[k] {
			continue
		}
		e.Periodic = sessCount[k] >= 2 || len(archVols[k.arch]) >= 2
		if e.Periodic {
			e.Badge = "looks like periodic backups of " + e.ArchiveName
		} else {
			e.Badge = "looks like a backup of " + e.ArchiveName
		}
		out = append(out, *e)
	}
	return out
}

// chunkVerifyDue mirrors the UI's verify-due rule server-side: a VERIFIED (or
// ADOPTED-VERIFIED) package whose most recent OK verify is older than the window (or
// never recorded) is due for a re-check.
func chunkVerifyDue(c *Chunk, cutoff time.Time) bool {
	if c.Status != "VERIFIED" && c.Status != StatusAdoptedVerified {
		return false
	}
	// The newest pass of a copy that passes now. A copy that failed since keeps its
	// older pass in the verify events, which must not count.
	var latest time.Time
	for _, cp := range c.Copies {
		if at := copyPassedAt(&cp); at != nil && !cp.Superseded && at.After(latest) {
			latest = *at
		}
	}
	if latest.IsZero() && c.copyChecks().Failed == 0 {
		for _, ev := range c.VerifyEvents {
			if ev.OK && ev.At.After(latest) {
				latest = ev.At
			}
		}
	}
	if latest.IsZero() && c.VerifyOK != nil && *c.VerifyOK && c.VerifiedAt != nil && c.copyChecks().Failed == 0 {
		latest = *c.VerifiedAt
	}
	if latest.IsZero() {
		return true
	}
	return latest.Before(cutoff)
}

// volumeSmartFailing reports whether a volume's latest SMART reading is failing or
// carries a migrate-off advisory.
func volumeSmartFailing(v *Volume) bool {
	if v == nil || len(v.SmartHistory) == 0 {
		return false
	}
	last := v.SmartHistory[len(v.SmartHistory)-1]
	return last.Advisory || (last.Passed != nil && !*last.Passed)
}
