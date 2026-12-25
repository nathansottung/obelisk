package main

// profiles.go — user-customizable protection Profiles and the canonical
// six-status protection model.
//
// The real 3-2-1 rule has THREE dimensions, and a Profile expresses all three:
//   copies       — how many independent physical copies (the "3")
//   media kinds  — across how many DISTINCT kinds of medium (the "2")
//   offsite      — how many of those copies live somewhere else (the "1")
//
// A copy marked "drive not confirmed" (Copy.DriveUnconfirmed) counts as a copy, but not
// toward offsite, a second kind of media or separate locations until a check confirms
// its drive: it may not be where its volume says.
//
// Only Level-B-verified copies count toward requirements. With tiered
// verification (see verify_levels.go), a copy's VerifyOK/LastVerifiedAt are set
// only by a full-content (level-B) pass — advisory A/C checks never touch them —
// so keying qualification on VerifyOK==true is exactly "Level-B-verified".
// Offsite is a property of the Volume, not the Profile, because
// "is this copy in another building?" is a fact about the physical medium.

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Profile is a named protection policy. Built-ins are immutable but duplicatable
// as a starting point for custom ones. MediaKindsAllowed empty means "any kind".
type Profile struct {
	ID                         string   `json:"id"`
	Name                       string   `json:"name"`
	Description                string   `json:"description"`
	RequiredCopies             int      `json:"required_copies"`
	RequiredDistinctMediaKinds int      `json:"required_distinct_media_kinds"`
	RequiredOffsiteCopies      int      `json:"required_offsite_copies"`
	MediaKindsAllowed          []string `json:"media_kinds_allowed"` // empty = any
	VerifyDueMonths            int      `json:"verify_due_months"`
	Builtin                    bool     `json:"builtin"`
}

// Assignment binds a profile to an Archive (Path "") or a folder path within it.
// Resolution is nearest-ancestor-wins: a folder without its own assignment
// inherits the closest ancestor's, ultimately the Archive's.
type Assignment struct {
	CollectionID int    `json:"collection_id"`
	Path         string `json:"path"` // "" = archive-level; else a folder path within the archive
	ProfileID    string `json:"profile_id"`
}

// DefaultProfileID is assigned to every new Archive — the canonical 3-2-1 rule.
const DefaultProfileID = "3-2-1-standard"

// builtinProfiles are the three shipped profiles. Kept canonical on every store
// open (they are immutable); users duplicate one to start a custom profile.
func builtinProfiles() []*Profile {
	return []*Profile{
		{ID: "single-copy", Name: "Single Copy",
			Description:    "low-value / re-creatable data",
			RequiredCopies: 1, RequiredDistinctMediaKinds: 1, RequiredOffsiteCopies: 0,
			VerifyDueMonths: 12, Builtin: true},
		{ID: DefaultProfileID, Name: "3-2-1 Standard",
			Description:    "the canonical rule; default for new Archives",
			RequiredCopies: 3, RequiredDistinctMediaKinds: 2, RequiredOffsiteCopies: 1,
			VerifyDueMonths: 12, Builtin: true},
		{ID: "pre-deletion-hold", Name: "Pre-Deletion Hold",
			Description:    "over-protect data whose SOURCE is about to be deleted",
			RequiredCopies: 4, RequiredDistinctMediaKinds: 2, RequiredOffsiteCopies: 1,
			VerifyDueMonths: 6, Builtin: true},
	}
}

// The six canonical protection statuses. Every file gets exactly one; a folder
// takes the worst status among its descendant files.
const (
	StatusUnassigned   = "UNASSIGNED"    // no profile resolves
	StatusNotBackedUp  = "NOT_BACKED_UP" // 0 qualifying copies
	StatusPartial      = "PARTIAL"       // some protection, at least one dimension short
	StatusComplete     = "COMPLETE"      // all three dimensions met, all verifies current
	StatusOverComplete = "OVER_COMPLETE" // exceeds requirements
	StatusOutOfPolicy  = "OUT_OF_POLICY" // disallowed media, stale verify, or invalidated compliance
)

// AllStatuses is the canonical order (best → worst) for stable UI rendering.
var AllStatuses = []string{
	StatusComplete, StatusOverComplete, StatusPartial,
	StatusNotBackedUp, StatusOutOfPolicy, StatusUnassigned,
}

// statusSeverity ranks statuses for folder worst-of-children aggregation: higher
// is worse (less protected). OVER_COMPLETE is better than COMPLETE, so a folder
// mixing the two reports COMPLETE.
func statusSeverity(s string) int {
	switch s {
	case StatusOverComplete:
		return 0
	case StatusComplete:
		return 1
	case StatusUnassigned:
		return 2
	case StatusPartial:
		return 3
	case StatusOutOfPolicy:
		return 4
	case StatusNotBackedUp:
		return 5
	}
	return 2
}

// slugify turns a profile name into a stable, url-safe id fragment.
func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// pathIsAncestor reports whether anc names an ancestor of (or equals) p. An empty
// anc is the archive-level root and is an ancestor of everything. Comparison is
// path-normalised (case-folded on Windows, forward-slashed).
func pathIsAncestor(anc, p string) bool {
	if strings.TrimSpace(anc) == "" {
		return true
	}
	a, b := normPath(anc), normPath(p)
	return a == b || strings.HasPrefix(b, a+"/")
}

// containsFold reports whether list contains s (case-insensitive).
func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(s)) {
			return true
		}
	}
	return false
}

// isVerifyStale reports whether a verification at t is older than months. A nil
// time (never recorded) counts as stale; months <= 0 disables staleness.
func isVerifyStale(t *time.Time, months int) bool {
	if months <= 0 {
		return false
	}
	if t == nil {
		return true
	}
	return t.Before(time.Now().AddDate(0, -months, 0))
}

// ---- status derivation --------------------------------------------------

// physCopy is one independent physical instance of a package's payload, as it
// bears on protection: which media kind(s) it touches, whether it is offsite,
// and when it last verified. A non-spanned copy touches one volume (one kind); a
// spanned copy touches its segment volumes (usually all one kind).
type physCopy struct {
	kinds      map[string]bool
	offsite    bool
	locations  map[int]bool // distinct Location IDs this copy touches (0 = unassigned)
	vols       []int        // the volumes this copy sits on, sorted, for the shares-no-volume rule across packages
	verifiedAt *time.Time
	// unconfirmed: the copy is marked "drive not confirmed".
	unconfirmed bool
}

// putCopy adds pc under its place. A marked copy never replaces a confirmed one there.
func putCopy(m map[string]physCopy, sig string, pc physCopy) {
	if have, ok := m[sig]; ok && pc.unconfirmed && !have.unconfirmed {
		return
	}
	m[sig] = pc
}

// chunkPhysCopies returns the verified physical copies of a chunk, keyed by a
// signature that dedups the same volume across chunks. Only VerifyOK copies (and
// fully-verified spanned chunks) qualify — the "counts toward requirements" bar.
// offsite-ness and location come from each volume's Location (see volumeOffsite).
func chunkPhysCopies(ch *Chunk, vols map[int]*Volume, locs map[int]*Location) map[string]physCopy {
	out := map[string]physCopy{}
	if ch.Spanned {
		// A spanned set is ONE logical copy spread across its segment media. A rebuild
		// leaves older sets standing, each its own copy.
		byKey := map[string]physCopy{}
		var found []placeSet
		for _, set := range ch.spanSets() {
			allVerified := len(set) > 0
			kinds := map[string]bool{}
			locationSet := map[int]bool{}
			offsite := false
			var segVols []int
			for _, sg := range set {
				if sg.Status != "VERIFIED" {
					allVerified = false
				}
				if v := vols[sg.VolumeID]; v != nil {
					kinds[normalizeKind(v.Kind)] = true
					locationSet[v.LocationID] = true
					if volumeOffsite(v, locs) {
						offsite = true
					}
					segVols = append(segVols, sg.VolumeID)
				}
			}
			if allVerified && len(kinds) > 0 {
				ps := newPlaceSet(segVols, true)
				if _, dup := byKey[ps.Key]; !dup {
					byKey[ps.Key] = physCopy{kinds: kinds, offsite: offsite, locations: locationSet, verifiedAt: ch.VerifiedAt}
					found = append(found, ps)
				}
			}
		}
		// A set counts only if it shares no tape's volume with one already counted.
		for _, ps := range disjointPlaces(found) {
			pc := byKey[ps.Key]
			pc.vols = sharedPlaces(ps.Vols, vols)
			out[ps.Key] = pc
		}
		return out
	}
	for _, cp := range ch.Copies {
		if cp.Superseded || cp.VerifyOK == nil || !*cp.VerifyOK {
			continue
		}
		v := vols[cp.VolumeID]
		if v == nil {
			continue
		}
		putCopy(out, strconv.Itoa(cp.VolumeID), physCopy{
			kinds:       map[string]bool{normalizeKind(v.Kind): true},
			offsite:     volumeOffsite(v, locs),
			locations:   map[int]bool{v.LocationID: true},
			vols:        sharedPlaces([]int{cp.VolumeID}, vols),
			verifiedAt:  cp.LastVerifiedAt,
			unconfirmed: cp.DriveUnconfirmed,
		})
	}
	return out
}

// sharedPlaces adds to a copy's volumes a place of its own for each other volume recorded
// for the same drive, so that copies on two such volumes count once (disjointPlaces).
func sharedPlaces(on []int, vols map[int]*Volume) []int {
	out := append([]int(nil), on...)
	for _, id := range on {
		v := vols[id]
		if v == nil || !drivesApart(v) || !volumeKnown(v) {
			continue
		}
		for _, w := range vols {
			if w.ID != id && drivesApart(w) && oneDrive(v, w) {
				lo, hi := min(id, w.ID), max(id, w.ID)
				out = append(out, -(lo*1_000_000 + hi)) // negative: no volume's ID
			}
		}
	}
	return out
}

// verifiedPlaces is VerifiedCopyCount with copies on volumes recorded for one drive
// counted once. It is the count shown to the user.
func (c *Chunk) verifiedPlaces(vols map[int]*Volume) int {
	var in []placeSet
	for _, cp := range c.Copies {
		if !cp.Superseded && cp.VerifyOK != nil && *cp.VerifyOK && cp.Unidentified == "" {
			p := copyPlace(cp)
			p.Vols = sharedPlaces(p.Vols, vols)
			in = append(in, p)
		}
	}
	return len(disjointPlaces(in))
}

// volumesByID is the registered volumes by ID.
func (a *App) volumesByID() map[int]*Volume {
	out := map[int]*Volume{}
	for _, v := range a.Store.Volumes() {
		out[v.ID] = v
	}
	return out
}

// oneDrive reports whether two volumes are recorded for one drive.
func oneDrive(v, w *Volume) bool {
	d, _ := compareIdentity(v.Serial, v.PartitionID, w.Serial, w.PartitionID)
	return d == driveSame
}

// fileDims are a file's protection numbers, evaluated across the three 3-2-1
// dimensions plus the two out-of-policy triggers.
type fileDims struct {
	copies     int
	kinds      int
	offsite    int
	locations  int  // distinct physical locations holding a qualifying copy
	disallowed bool // a qualifying copy sits on a disallowed media kind
	stale      bool // a qualifying copy's verify is older than verify_due_months
	// What kinds and offsite would be with every marked copy's drive confirmed, to
	// say why a number is short.
	kindsConfirmed, offsiteConfirmed int
}

// driveHides reports whether confirming a drive would raise a number that is short.
func (d fileDims) driveHides(prof *Profile) (kinds, offsite bool) {
	return d.kinds < prof.RequiredDistinctMediaKinds && d.kindsConfirmed > d.kinds,
		d.offsite < prof.RequiredOffsiteCopies && d.offsiteConfirmed > d.offsite
}

func dimsFromCopies(cps map[string]physCopy, prof *Profile) fileDims {
	d := fileDims{}
	// prof may be nil (no profile resolves → UNASSIGNED); then the copy counts
	// still matter for display but the profile-relative checks are skipped, and
	// statusFor(nil, …) short-circuits to UNASSIGNED. Guarding here keeps every
	// caller (Search, Protection) crash-safe for archives with no assignment.
	cps = disjointCopies(cps)
	kindSet, markedKinds := map[string]bool{}, map[string]bool{}
	unknownKind := false
	locSet := map[int]bool{}
	for _, pc := range cps {
		d.copies++
		if pc.offsite {
			d.offsiteConfirmed++
			if !pc.unconfirmed {
				d.offsite++
			}
		}
		if !pc.unconfirmed {
			for lid := range pc.locations {
				locSet[lid] = true
			}
		}
		if prof != nil && isVerifyStale(pc.verifiedAt, prof.VerifyDueMonths) {
			d.stale = true
		}
		for k := range pc.kinds {
			switch {
			case isUnknownKind(k):
				unknownKind = true
			case pc.unconfirmed: // counts like an unknown kind: never a second one
				markedKinds[k], unknownKind = true, true
			default:
				kindSet[k] = true
			}
			if prof != nil && len(prof.MediaKindsAllowed) > 0 && !containsFold(normalizeKinds(prof.MediaKindsAllowed), k) {
				d.disallowed = true
			}
		}
	}
	d.kinds = len(kindSet)
	for k := range kindSet {
		markedKinds[k] = true
	}
	d.kindsConfirmed = len(markedKinds)
	// Drives of unknown kind (OTHER) are not a kind of their own: they never make a
	// second kind. With no known kind they count as one, so a goal of one kind is met.
	if d.kinds == 0 && unknownKind {
		d.kinds = 1
	}
	if d.kindsConfirmed == 0 && unknownKind {
		d.kindsConfirmed = 1
	}
	d.locations = len(locSet)
	return d
}

// disjointCopies keeps, of the verified copies a file has across all its packages,
// those that share no volume with one already kept (disjointPlaces), so a mirror on
// volume 1 and a spanned set on volumes 1 and 2 in another package are one place.
// The same rule as within one package, and independent of order.
func disjointCopies(cps map[string]physCopy) map[string]physCopy {
	if len(cps) < 2 {
		return cps
	}
	in := make([]placeSet, 0, len(cps))
	for k, pc := range cps {
		in = append(in, placeSet{Key: k, Vols: pc.vols})
	}
	out := make(map[string]physCopy, len(cps))
	for _, p := range disjointPlaces(in) {
		out[p.Key] = cps[p.Key]
	}
	return out
}

// statusFor derives the single canonical status for a resolved profile + dims.
func statusFor(prof *Profile, d fileDims) string {
	if prof == nil {
		return StatusUnassigned
	}
	if d.copies == 0 {
		return StatusNotBackedUp
	}
	if d.disallowed || d.stale {
		return StatusOutOfPolicy
	}
	metC := d.copies >= prof.RequiredCopies
	metK := d.kinds >= prof.RequiredDistinctMediaKinds
	metO := d.offsite >= prof.RequiredOffsiteCopies
	if metC && metK && metO {
		if d.copies > prof.RequiredCopies || d.kinds > prof.RequiredDistinctMediaKinds || d.offsite > prof.RequiredOffsiteCopies {
			return StatusOverComplete
		}
		return StatusComplete
	}
	return StatusPartial
}

// statusDetail is the human breakdown the UI shows next to the status, e.g.
// "2/3 copies · kinds ok · 0/1 offsite". For met dimensions it reads "… ok".
func statusDetail(prof *Profile, d fileDims, status string) string {
	switch status {
	case StatusUnassigned:
		return "no profile assigned"
	case StatusNotBackedUp:
		return "0 qualifying copies"
	case StatusOutOfPolicy:
		reasons := []string{}
		if d.disallowed {
			reasons = append(reasons, "copy on disallowed media")
		}
		if d.stale {
			reasons = append(reasons, "verify overdue")
		}
		if len(reasons) == 0 {
			reasons = append(reasons, "compliance invalidated by a profile/assignment change")
		}
		return strings.Join(reasons, " · ")
	}
	dim := func(have, req int, label string) string {
		if have >= req {
			return label + " ok"
		}
		return strconv.Itoa(have) + "/" + strconv.Itoa(req) + " " + label
	}
	parts := []string{
		dim(d.copies, prof.RequiredCopies, "copies"),
		dim(d.kinds, prof.RequiredDistinctMediaKinds, "kinds"),
		dim(d.offsite, prof.RequiredOffsiteCopies, "offsite"),
	}
	if k, o := d.driveHides(prof); k || o {
		parts = append(parts, "drive not confirmed")
	}
	if d.locations > 1 { // informational: copies span multiple physical places
		parts = append(parts, strconv.Itoa(d.locations)+" locations")
	}
	return strings.Join(parts, " · ")
}

// ---- per-collection computation -----------------------------------------

// ProtectionNode is one directory in an archive's protection tree.
type ProtectionNode struct {
	Path        string         `json:"path"`         // full logical path
	Name        string         `json:"name"`         // last segment, for display
	Depth       int            `json:"depth"`        // segments below the scanned root
	ProfileID   string         `json:"profile_id"`   // resolved profile ("" = unassigned)
	ProfileName string         `json:"profile_name"` // resolved profile name
	Inherited   bool           `json:"inherited"`    // true = inherited from an ancestor, not explicit here
	Status      string         `json:"status"`       // worst status among descendant files
	Detail      string         `json:"detail"`       // breakdown for the worst status
	Files       int            `json:"files"`        // files in this subtree
	Counts      map[string]int `json:"counts"`       // status -> file count in subtree
}

// ProtectionSummary is the persisted, lightweight per-collection status tally —
// what the dashboard reads and the recompute job diffs for its "newly PARTIAL /
// OUT_OF_POLICY" toast.
type ProtectionSummary struct {
	CollectionID int            `json:"collection_id"`
	At           time.Time      `json:"at"`
	Files        map[string]int `json:"files"` // status -> file count
}

// ProtectionResult is the full computed view for one collection.
type ProtectionResult struct {
	CollectionID   int               `json:"collection_id"`
	ArchiveProfile *Profile          `json:"archive_profile"` // resolved archive-level profile (nil = unassigned)
	Summary        map[string]int    `json:"summary"`         // file status counts
	FolderCounts   map[string]int    `json:"folder_counts"`   // emitted-folder status counts
	Nodes          []*ProtectionNode `json:"nodes"`
	TotalFiles     int               `json:"total_files"`
	// UnassignedNoCopy is how many UNASSIGNED files also have no copy at all.
	UnassignedNoCopy int `json:"unassigned_no_copy,omitempty"`
}

type dirAgg struct {
	root      string // the scanned folder root this dir belongs under
	counts    map[string]int
	files     int
	example   map[string]string // status -> a representative detail
	profile   *Profile
	inherited bool
}

// Protection computes the six-status protection view for one collection: a
// per-file status derived against each file's RESOLVED profile across all three
// 3-2-1 dimensions, aggregated up the directory tree (folders take the worst
// status among their descendants). Acquires the store lock and reads the catalog
// directly, like Search.
func (s *Store) Protection(collectionID int) (ProtectionResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// The copies credited to files (across every non-FAILED package of the archive).
	fileCopies, _, err := s.creditsLocked(collectionID)
	if err != nil {
		return ProtectionResult{}, err
	}

	folderPath := map[int]string{}
	for _, fo := range s.c.Folders {
		if fo.CollectionID == collectionID {
			folderPath[fo.ID] = filepath.ToSlash(fo.Path)
		}
	}

	unassignedNoCopy := 0
	summary := map[string]int{}
	dirs := map[string]*dirAgg{}
	total := 0
	profCache := map[string]*Profile{}
	resolve := func(p string) *Profile {
		if v, ok := profCache[p]; ok {
			return v
		}
		v := s.resolveProfileLocked(collectionID, p)
		profCache[p] = v
		return v
	}

	// Files in one directory share its profile and its ancestors' aggregates, so
	// those are worked out once per directory (keyed by folder and the path's
	// directory part) rather than once per file.
	type dirKey struct {
		folderID int
		relDir   string
	}
	type dirInfo struct {
		prof      *Profile
		ancestors []*dirAgg
	}
	dirInfos := map[dirKey]*dirInfo{}
	infoFor := func(f *File) *dirInfo {
		rel := f.RelPath
		cut := len(rel) - 1
		for cut >= 0 && !os.IsPathSeparator(rel[cut]) {
			cut--
		}
		key := dirKey{f.FolderID, ""}
		if cut >= 0 {
			key.relDir = rel[:cut]
		}
		if base := rel[cut+1:]; base == "." || base == ".." || base == "" {
			key.folderID = -1 // a path whose last element is not a name: not shared
		}
		if di := dirInfos[key]; di != nil && key.folderID != -1 {
			return di
		}
		root := folderPath[f.FolderID]
		fileDir := path.Dir(filepath.ToSlash(filepath.Join(root, rel)))
		di := &dirInfo{prof: resolve(fileDir)}
		for _, d := range dirAncestors(fileDir, root) {
			ag := dirs[d]
			if ag == nil {
				ag = &dirAgg{root: root, counts: map[string]int{}, example: map[string]string{}, profile: resolve(d)}
				ag.inherited = !s.hasExplicitAssignmentLocked(collectionID, d)
				dirs[d] = ag
			}
			di.ancestors = append(di.ancestors, ag)
		}
		if key.folderID != -1 {
			dirInfos[key] = di
		}
		return di
	}

	if err := s.eachFileLocked(fileQuery{CollectionID: collectionID, PathsOnly: true, HashToo: true}, func(f *File) error {
		if f.CollectionID != collectionID {
			return nil
		}
		di := infoFor(f)
		prof := di.prof
		dims := dimsFromCopies(fileCopies.of(f), prof)
		st := statusFor(prof, dims)
		summary[st]++
		total++
		if st == StatusUnassigned && dims.copies == 0 {
			unassignedNoCopy++
		}
		var detail string
		for _, ag := range di.ancestors {
			ag.counts[st]++
			ag.files++
			if _, seen := ag.example[st]; !seen {
				if detail == "" {
					detail = statusDetail(prof, dims, st)
				}
				ag.example[st] = detail
			}
		}
		return nil
	}); err != nil {
		return ProtectionResult{}, err
	}

	// Emit nodes: every scanned root, everything within two levels of a root, and
	// any directory carrying its own explicit assignment (so assigned subfolders
	// are always visible however deep).
	folderCounts := map[string]int{}
	nodes := make([]*ProtectionNode, 0, len(dirs))
	for dp, ag := range dirs {
		depth := segDepth(dp, ag.root)
		if depth > 2 && ag.inherited {
			continue
		}
		st := worstStatus(ag.counts)
		node := &ProtectionNode{
			Path: dp, Name: path.Base(dp), Depth: depth,
			Inherited: ag.inherited, Status: st, Detail: ag.example[st],
			Files: ag.files, Counts: ag.counts,
		}
		if ag.profile != nil {
			node.ProfileID, node.ProfileName = ag.profile.ID, ag.profile.Name
		}
		nodes = append(nodes, node)
		folderCounts[st]++
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Path < nodes[j].Path })

	return ProtectionResult{
		CollectionID:     collectionID,
		ArchiveProfile:   s.resolveProfileLocked(collectionID, ""),
		Summary:          summary,
		UnassignedNoCopy: unassignedNoCopy,
		FolderCounts:     folderCounts,
		Nodes:            nodes,
		TotalFiles:       total,
	}, nil
}

// fileDimsForCollection returns per-file protection dims (copies, kinds, offsite,
// distinct locations) keyed by file ID — the numbers behind the six-status model,
// exposed for diagnostics and tests (notably the sourceless-union coverage test).
func (s *Store) fileDimsForCollection(collectionID int) (map[int]fileDims, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fileCopies, _, err := s.creditsLocked(collectionID)
	if err != nil {
		return nil, err
	}
	prof := s.resolveProfileLocked(collectionID, "")
	out := map[int]fileDims{}
	err = s.eachFileLocked(fileQuery{CollectionID: collectionID, PathsOnly: true, HashToo: true}, func(f *File) error {
		if cps := fileCopies.of(f); len(cps) > 0 {
			out[f.ID] = dimsFromCopies(cps, prof)
		}
		return nil
	})
	return out, err
}

// FileStatuses returns the six-status protection verdict for every file in a
// collection, keyed by file ID — the per-file view behind the "everything not fully
// protected" incremental base. Same derivation the Protection tree uses, so the two
// never disagree.
func (s *Store) FileStatuses(collectionID int) (map[int]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fileCopies, _, err := s.creditsLocked(collectionID)
	if err != nil {
		return nil, err
	}
	folderPath := map[int]string{}
	for _, fo := range s.c.Folders {
		if fo.CollectionID == collectionID {
			folderPath[fo.ID] = filepath.ToSlash(fo.Path)
		}
	}
	out := map[int]string{}
	if err := s.eachFileLocked(fileQuery{CollectionID: collectionID, PathsOnly: true, HashToo: true}, func(f *File) error {
		if f.CollectionID != collectionID {
			return nil
		}
		st, _, _ := s.fileProtectionLocked(f, fileCopies, folderPath)
		out[f.ID] = st
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// fileProtectionLocked derives the six-status + detail + resolved profile for one
// file, given precomputed volume/copy/folder-path maps. Caller holds s.mu. Shared
// by the protection view and search so both speak the same six-status language.
func (s *Store) fileProtectionLocked(f *File, fileCopies *fileCredits, folderPath map[int]string) (string, string, *Profile) {
	root := folderPath[f.FolderID]
	full := filepath.ToSlash(filepath.Join(root, f.RelPath))
	prof := s.resolveProfileLocked(f.CollectionID, path.Dir(full))
	dims := dimsFromCopies(fileCopies.of(f), prof)
	st := statusFor(prof, dims)
	return st, statusDetail(prof, dims, st), prof
}

func (s *Store) hasExplicitAssignmentLocked(collectionID int, p string) bool {
	np := normPath(p)
	for _, a := range s.c.Assignments {
		if a.CollectionID == collectionID && normPath(a.Path) == np {
			return true
		}
	}
	return false
}

// worstStatus returns the highest-severity status present in a counts map.
func worstStatus(counts map[string]int) string {
	best, bestSev := StatusComplete, -1
	for st, n := range counts {
		if n == 0 {
			continue
		}
		if sv := statusSeverity(st); sv > bestSev {
			bestSev, best = sv, st
		}
	}
	return best
}

// dirAncestors returns fileDir and each of its ancestors up to (and including)
// root — the directories whose subtree contains a file living in fileDir.
func dirAncestors(fileDir, root string) []string {
	root = filepath.ToSlash(root)
	nroot := normPath(root)
	out := []string{}
	d := fileDir
	for {
		out = append(out, d)
		if normPath(d) == nroot {
			break
		}
		parent := path.Dir(d)
		if parent == d || len(normPath(parent)) < len(nroot) {
			break
		}
		d = parent
	}
	return out
}

// segDepth counts how many path segments dir sits below root (0 = the root).
func segDepth(dir, root string) int {
	dn, rn := normPath(dir), normPath(root)
	if dn == rn {
		return 0
	}
	rest := strings.TrimPrefix(dn, rn+"/")
	if rest == dn {
		return 0
	}
	return strings.Count(rest, "/") + 1
}

// ---- persisted summaries + recompute ------------------------------------

func (s *Store) ProtectionSummaries() []*ProtectionSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*ProtectionSummary{}, s.c.Protection...)
}

func (s *Store) ProtectionSummaryOf(collectionID int) *ProtectionSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.c.Protection {
		if p.CollectionID == collectionID {
			return p
		}
	}
	return nil
}

func (s *Store) replaceProtectionSummary(sum *ProtectionSummary) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.c.Protection[:0]
	for _, p := range s.c.Protection {
		if p.CollectionID != sum.CollectionID {
			out = append(out, p)
		}
	}
	s.c.Protection = append(out, sum)
	_ = s.save()
}

// RecomputeProtection recomputes every collection's status summary and returns
// the fresh totals plus the deltas since the last run — the numbers the UI turns
// into a "N newly PARTIAL, M newly OUT_OF_POLICY" toast. Never silent.
func (s *Store) RecomputeProtection(progress func(float64, string)) (map[string]any, error) {
	cols := s.Collections()
	prev := map[int]map[string]int{}
	for _, p := range s.ProtectionSummaries() {
		prev[p.CollectionID] = p.Files
	}
	totals := map[string]int{}
	deltas := map[string]int{}
	for i, c := range cols {
		res, err := s.Protection(c.ID)
		if err != nil {
			return nil, err
		}
		s.replaceProtectionSummary(&ProtectionSummary{CollectionID: c.ID, At: time.Now().UTC(), Files: res.Summary})
		for st, n := range res.Summary {
			totals[st] += n
		}
		old := prev[c.ID]
		for _, st := range []string{StatusPartial, StatusOutOfPolicy, StatusNotBackedUp} {
			if d := res.Summary[st] - old[st]; d > 0 {
				deltas[st] += d
			}
		}
		if progress != nil {
			progress(float64(i+1)/float64(len(cols)+1), c.Name)
		}
	}
	if progress != nil {
		progress(1, "done")
	}
	return map[string]any{"totals": totals, "deltas": deltas}, nil
}

// recomputeJob recomputes protection as a visible Job and returns its totals +
// deltas so the caller can surface "N newly PARTIAL, M newly OUT_OF_POLICY" in a
// toast — never silent. Recompute is a fast in-memory pass, so it runs inline and
// the job row lands COMPLETED immediately (Jobs shows it happened).
func (a *App) recomputeJob() map[string]any {
	j, jerr := a.Store.NewJob("recompute", "Recompute protection status")
	if jerr != nil {
		// The board could not record the job. Recompute is a pure in-memory pass over
		// state the catalog already holds, so the totals below are still correct and
		// worth returning — but no job_id is handed back, because there is no recorded
		// job to look up, and the reason is reported instead (OB-002).
		res, err := a.Store.RecomputeProtection(func(float64, string) {})
		if err != nil {
			return map[string]any{"error": err.Error(), "job_error": jerr.Error()}
		}
		res["job_error"] = jerr.Error()
		return res
	}
	defer a.awake.hold()()
	res, rerr := a.Store.RecomputeProtection(func(p float64, msg string) {
		l := "Recompute protection status"
		if msg != "" {
			l += " — " + msg
		}
		_ = a.Store.SetJob(j.ID, p, l, "") // progress only: in-memory, never persisted
	})
	if rerr != nil {
		if serr := a.Store.SetJob(j.ID, 1, "Recompute protection status — "+rerr.Error(), "FAILED"); serr != nil {
			a.noteUnrecordedJob(j.ID, "FAILED", serr)
		}
		return map[string]any{"error": rerr.Error(), "job_id": j.ID}
	}
	if serr := a.Store.SetJob(j.ID, 1, "Recompute protection status", "COMPLETED"); serr != nil {
		a.noteUnrecordedJob(j.ID, "COMPLETED", serr)
		res["job_error"] = serr.Error()
	}
	res["job_id"] = j.ID
	return res
}
