package main

// store_copies.go — which copy a write replaced and which copy a check read. A copy
// written with a copy ID (copy_id.go) is found by that ID and nothing else. A copy
// from before copy IDs is found only at the exact folder and volume it was recorded
// at; anything less certain costs it its credit until a check, and never retires it.

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// priorBuild is what a package folder on a medium held before a write to it.
type priorBuild struct {
	Present     bool // the folder held some file of this package
	Note        string
	PayloadHash string          // read only when the note names no build on record
	SegHashes   map[string]bool // likewise, for a tape's segment files
	// CopyID is the ID the folder's copy ID file held, if it could be read.
	CopyID string
	// Gone is each folder of this package's copies (normPath) found missing before
	// the write. Only a copy whose own folder is gone can be the one a write to
	// another folder replaced.
	Gone map[string]bool
	// refused, when set, is asked under the store's lock before a good read is recorded.
	refused func() bool
	// NotAPlace: the path the copy is recorded at does not name one medium (a disc
	// drive's mount, which every burned disc shares), so no copy is found by it.
	NotAPlace bool
	// Serial and Partition are of the drive written to, when they could be found.
	Serial, Partition string
	// DriveUnconfirmed: the drive written to could not be compared with the volume's.
	DriveUnconfirmed bool
}

// setAsideHere is whether the folder written to is a medium the user set aside as a
// duplicate of cp: it holds cp's ID, but it is not cp's medium. bySerial says the
// drive's serial shows it; when only the place does, the kept medium itself may be
// mounted there now.
func setAsideHere(cp *Copy, volumeID int, path string, prior priorBuild) (aside, bySerial bool) {
	at := CopyAt{Path: path, VolumeID: volumeID, Serial: prior.Serial, Partition: prior.Partition}
	if kept, decided := keptByDrive(cp, at); decided {
		return !kept, true
	}
	for _, l := range cp.SetAside {
		if sameLocation(l, at) {
			return true, false
		}
	}
	return false, false
}

func (p priorBuild) names(vals CopyValues) bool {
	return (p.Note != "" && vals.Sidecars["RESTORE.txt"] == p.Note) ||
		(p.PayloadHash != "" && vals.PayloadHash == p.PayloadHash)
}

// copyFolders is every folder and tape mount the package's current copies are
// recorded at, for a caller to look for outside the catalog lock.
func (s *Store) copyFolders(c *Chunk) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, cp := range c.Copies {
		if cp.Superseded {
			continue
		}
		out = append(out, cp.Path)
		for _, sg := range cp.Segments {
			out = append(out, sg.Dest)
		}
	}
	return out
}

// replacedByWriteLocked is which current copies (not spanned sets) a write to path
// on the volume replaces. sure: the copy whose ID the folder held, and an ID-less
// copy recorded at exactly that folder. unsure: copies that may have been there but
// cannot be told, which lose their credit and are not retired.
func (s *Store) replacedByWriteLocked(c *Chunk, volumeID int, path string, prior priorBuild) (sure, unsure []int) {
	exactLegacy := false
	for i := range c.Copies {
		cp := &c.Copies[i]
		if cp.Superseded || len(cp.Segments) > 0 {
			continue
		}
		if prior.CopyID != "" && cp.CopyID == prior.CopyID {
			switch aside, bySerial := setAsideHere(cp, volumeID, path, prior); {
			case !aside:
				sure = append(sure, i)
			case !bySerial:
				unsure = append(unsure, i) // the write may have been to the kept medium
			}
			continue
		}
		if prior.NotAPlace || cp.VolumeID != volumeID || normPath(cp.Path) != normPath(path) {
			continue
		}
		if cp.CopyID == "" {
			sure, exactLegacy = append(sure, i), true
		} else {
			// Recorded here with an ID the folder did not hold: its medium has moved
			// or its ID file is gone.
			unsure = append(unsure, i)
		}
	}
	if prior.CopyID == "" && prior.Present && !exactLegacy && !s.isUnregisteredLocked(volumeID) {
		for i := range c.Copies {
			cp := &c.Copies[i]
			if cp.Superseded || len(cp.Segments) > 0 || cp.CopyID != "" || cp.VolumeID != volumeID {
				continue
			}
			if filepath.Base(cp.Path) == c.Name && prior.Gone[normPath(cp.Path)] {
				unsure = append(unsure, i)
			}
		}
	}
	return sure, unsure
}

// copyValuesByID is what the copy with this ID was written with.
func (s *Store) copyValuesByID(c *Chunk, copyID string) (CopyValues, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range c.Copies {
		if c.Copies[i].CopyID == copyID {
			return c.valuesOf(&c.Copies[i]), true
		}
	}
	return CopyValues{}, false
}

// currentCopyIDs are the IDs of c's current copies that have one, and of those on
// volumeID (0 for none), for a burn that is about to replace what a disc holds.
func (s *Store) currentCopyIDs(c *Chunk, volumeID int) (all map[string]bool, onVolume []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all = map[string]bool{}
	for i := range c.Copies {
		cp := &c.Copies[i]
		if cp.Superseded || len(cp.Segments) > 0 {
			continue
		}
		if cp.CopyID != "" {
			all[cp.CopyID] = true
			if volumeID > 0 && cp.VolumeID == volumeID {
				onVolume = append(onVolume, cp.CopyID)
			}
		}
	}
	return all, onVolume
}

// uncreditVolumeCopiesLocked takes the credit of c's current copies (not spanned
// sets) on a volume. A disc volume holds one copy of a package, so a burn onto it
// replaces that copy whether or not its ID could be read.
func (s *Store) uncreditVolumeCopiesLocked(c *Chunk, volumeID int) bool {
	var idx []int
	for i := range c.Copies {
		if cp := &c.Copies[i]; !cp.Superseded && len(cp.Segments) == 0 && cp.VolumeID == volumeID {
			idx = append(idx, i)
		}
	}
	clearCopyCredit(c, idx)
	return len(idx) > 0
}

// retireTaken makes history of the copies whose credit was held back: the burn that
// held it replaced them and was read back. A copy something else has recorded on
// since, or checked after since, is left as it is. It returns how many it retired.
func (r *replacedCredit) retireTaken(since time.Time, spoiled func(copyID string) bool) (n int) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	after := func(at *time.Time) bool { return at != nil && at.After(since) }
	for i, was := range r.taken {
		if i >= len(r.c.Copies) {
			continue
		}
		cp := &r.c.Copies[i]
		held := creditOf(cp) == (copyCredit{superseded: was.superseded, unidentified: was.unidentified}) && !after(cp.LastVerifiedAt) && !after(cp.LastCheckAt)
		if held || cp.VerifyOK != nil && !*cp.VerifyOK && spoiled(cp.CopyID) {
			r.c.stampIfBare(cp)
			cp.Superseded = true
			n++
		}
	}
	if len(r.taken) > 0 {
		r.taken = nil
		r.refreshStatus()
		_ = r.s.save()
	}
	return n
}

// clearCopyCredit takes the verified credit from copies a write may have replaced
// when nothing says which it was. None is called failed: a full check settles it.
func clearCopyCredit(c *Chunk, idx []int) {
	for _, i := range idx {
		c.Copies[i].VerifyOK, c.Copies[i].Repairable = nil, false
	}
}

// retireOverwrittenCopyLocked runs once a write's payload is on the medium. The copy
// it replaced is history at once if its bytes differ; one of the same bytes is still
// good until the write is recorded (RecordWrittenCopy). A copy that may have been
// there loses its credit until checked. It reports whether anything changed.
func (s *Store) retireOverwrittenCopyLocked(c *Chunk, volumeID int, path string, prior priorBuild) bool {
	sure, unsure := s.replacedByWriteLocked(c, volumeID, path, prior)
	changed := len(unsure) > 0
	for _, i := range sure {
		if c.valuesOf(&c.Copies[i]).PayloadHash != c.EncHash {
			c.stampIfBare(&c.Copies[i])
			c.Copies[i].Superseded, changed = true, true
		}
	}
	clearCopyCredit(c, unsure)
	return changed
}

// uncreditReplacedCopyLocked takes the credit from the copies a write to path
// replaces. One of the same bytes too: what earned its credit is the file that was
// there before.
func (s *Store) uncreditReplacedCopyLocked(c *Chunk, volumeID int, path string, prior priorBuild) bool {
	sure, unsure := s.replacedByWriteLocked(c, volumeID, path, prior)
	idx := append(sure, unsure...)
	clearCopyCredit(c, idx)
	return len(idx) > 0
}

// replacedCredit is the credit of the copies a write over a medium replaces, held back
// while it replaces them. take is on disk before anything is replaced, so a job killed
// after that leaves no credit for a payload that is gone. The copies stay current, and
// a check settles them.
type replacedCredit struct {
	s     *Store
	c     *Chunk
	clear func() bool // takes the credit of the copies the write replaces; caller holds s.mu
	// status, when set, works out the package's status from its copies.
	status func()
	asked  bool
	taken  map[int]copyCredit
}

// copyCredit is what decides whether a copy counts.
type copyCredit struct {
	superseded, repairable bool
	unidentified           string
	ok                     *bool
}

func creditOf(cp *Copy) copyCredit {
	return copyCredit{cp.Superseded, cp.Repairable, cp.Unidentified, cp.VerifyOK}
}

// take holds the credit back, once, and writes that to disk now, whatever other jobs
// are doing. When it cannot be written the credit is as it was, and nothing may be
// replaced.
func (r *replacedCredit) take() error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if r.asked {
		return nil
	}
	was := make([]copyCredit, len(r.c.Copies))
	for i := range r.c.Copies {
		was[i] = creditOf(&r.c.Copies[i])
	}
	r.clear()
	r.taken = map[int]copyCredit{}
	for i := range was {
		if cp := &r.c.Copies[i]; creditOf(cp) != was[i] {
			cp.Superseded, cp.VerifyOK, cp.Repairable = was[i].superseded, nil, false
			r.taken[i] = was[i]
		}
	}
	if len(r.taken) > 0 {
		r.refreshStatus()
		if err := r.s.saveNowLocked(); err != nil {
			r.giveBackLocked()
			return fmt.Errorf("the catalog could not be saved, so nothing was replaced: %w", err)
		}
	}
	r.asked = true
	return nil
}

// giveBackLocked returns the credit, except on a copy something else has recorded on
// since (a check, say).
func (r *replacedCredit) giveBackLocked() {
	for i, was := range r.taken {
		if i < len(r.c.Copies) && creditOf(&r.c.Copies[i]) == (copyCredit{superseded: was.superseded, unidentified: was.unidentified}) {
			r.c.Copies[i].VerifyOK, r.c.Copies[i].Repairable = was.ok, was.repairable
		}
	}
	if len(r.taken) > 0 {
		r.taken = nil
		r.refreshStatus()
	}
}

func (r *replacedCredit) refreshStatus() {
	if r.status != nil {
		r.status()
	}
}

// settle returns the credit and, in the same step, runs then (nil when nothing was
// replaced), which decides what the replaced copies are from now on. Nothing can save
// the returned credit between the two.
func (r *replacedCredit) settle(then func() bool) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	r.asked = true // what the rest of the write replaces is this write's to record
	changed := len(r.taken) > 0
	r.giveBackLocked()
	if then != nil && then() {
		changed = true
	}
	if changed {
		_ = r.s.save()
	}
}

// RecordWrittenCopy records a write of the package's current build to path on the
// volume, with the ID it wrote beside it.
//   - A failed read-back published nothing, so a copy already at that path is left
//     exactly as it was, and otherwise a failed copy is recorded.
//   - Otherwise the copy the write replaced is kept as history and the new copy is
//     added; copies that may have been there lose their credit until checked.
func (s *Store) RecordWrittenCopy(c *Chunk, volumeID int, path string, ok bool, id string, prior priorBuild) {
	s.recordWrittenCopy(c, volumeID, path, ok, false, id, prior)
}

// recordWrittenCopy is RecordWrittenCopy, where repairLost says the payload read back
// right (ok) and its repair files did not: the copy is recorded without credit.
func (s *Store) recordWrittenCopy(c *Chunk, volumeID int, path string, ok, repairLost bool, id string, prior priorBuild) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok && prior.refused != nil && prior.refused() {
		return
	}
	now := time.Now().UTC()
	v := ok
	if !ok || repairLost {
		// Recorded once for a place: each try at a disc would otherwise leave another.
		for i := range c.Copies {
			cp := &c.Copies[i]
			if !cp.Superseded && cp.VolumeID == volumeID && normPath(cp.Path) == normPath(path) && (!ok || cp.repairFilesLost()) {
				_ = s.save()
				return
			}
		}
	}
	if ok {
		sure, unsure := s.replacedByWriteLocked(c, volumeID, path, prior)
		for _, i := range sure {
			c.stampIfBare(&c.Copies[i])
			c.Copies[i].Superseded = true
		}
		clearCopyCredit(c, unsure)
	}
	fresh := Copy{VolumeID: volumeID, Path: path, WrittenAt: &now, LastVerifiedAt: &now, VerifyOK: &v, DriveUnconfirmed: prior.DriveUnconfirmed}
	if ok {
		fresh.CopyID = id
		if repairLost {
			credit, matched := false, true
			fresh.VerifyOK = &credit
			fresh.LastCheckAt, fresh.LastCheckLevel, fresh.LastCheckOK = &now, VerifyB, &matched // repairFilesLost
		}
	}
	c.stampCopy(&fresh)
	c.Copies = append(c.Copies, fresh)
	_ = s.save()
}

// RecordAdoptedCopy records a medium adopted into the catalog, with the copy ID it
// holds ("" for a medium written before copy IDs). verified is what the check of its
// bytes found: true, false for damage, or nil when nothing could check them.
// refused is asked under the store's lock before a good result is recorded; true
// records the copy unverified, and is returned.
func (s *Store) RecordAdoptedCopy(c *Chunk, volumeID int, path, id string, verified *bool, repairable bool, refused func() bool) (unverified bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if verified != nil && *verified && refused() {
		verified, unverified = nil, true
		c.VerifyOK, c.VerifiedAt, c.Status = nil, nil, "WRITTEN"
	}
	now := time.Now().UTC()
	fresh := Copy{VolumeID: volumeID, Path: path, WrittenAt: &now, CopyID: id}
	if verified != nil {
		ok := *verified
		fresh.LastVerifiedAt, fresh.VerifyOK, fresh.Repairable = &now, &ok, !ok && repairable
	}
	c.stampCopy(&fresh)
	c.Copies = append(c.Copies, fresh)
	_ = s.save()
	return unverified
}

// retireOverwrittenSpanLocked runs once a write has replaced files on a tape. A set
// whose ID the tape held is history at once if it is another build, and loses its
// credit if it is the same build: that tape will hold the new set's ID. For a tape with
// no ID, only a set from before copy IDs can have been there: the one recorded at
// exactly that mount, or the one set on that volume the tape's old contents name. It
// reports whether anything changed.
func (s *Store) retireOverwrittenSpanLocked(c *Chunk, volumeID int, dest string, prior priorBuild) bool {
	changed, exact := false, false
	var named, others []int
	retire := func(i int) {
		if c.valuesOf(&c.Copies[i]).PayloadHash != c.EncHash {
			c.stampIfBare(&c.Copies[i])
			c.Copies[i].Superseded = true
		} else {
			clearCopyCredit(c, []int{i})
		}
		changed = true
	}
	for i := range c.Copies {
		cp := &c.Copies[i]
		if cp.Superseded || len(cp.Segments) == 0 {
			continue
		}
		onVolume, here, holds, gone := false, false, false, false
		for _, sg := range cp.Segments {
			if sg.VolumeID != volumeID {
				continue
			}
			onVolume = true
			here = here || normPath(sg.Dest) == normPath(dest)
			holds = holds || (sg.Hash != "" && prior.SegHashes[sg.Hash])
			gone = gone || prior.Gone[normPath(sg.Dest)]
		}
		if prior.CopyID != "" {
			if cp.CopyID == prior.CopyID {
				retire(i)
			}
			continue
		}
		if cp.CopyID != "" {
			if here { // recorded here, but the tape held no ID: moved, or its ID file is gone
				clearCopyCredit(c, []int{i})
				changed = true
			}
			continue
		}
		if c.valuesOf(cp).PayloadHash == c.EncHash {
			continue // the same bytes, still good until the new set is recorded
		}
		switch {
		case here:
			retire(i)
			exact = true
		case !onVolume || !prior.Present:
		case holds || prior.names(c.valuesOf(cp)):
			named = append(named, i)
		case gone:
			others = append(others, i)
		}
	}
	switch {
	case exact:
	case len(named) == 1:
		retire(named[0])
	case len(named) > 1:
		clearCopyCredit(c, named)
		changed = true
	case len(others) > 0 && !s.isUnregisteredLocked(volumeID):
		clearCopyCredit(c, others)
		changed = true
	}
	return changed
}

// RecordSpanCopy records a whole spanned set as one verified copy with its tapes and
// the set's ID. Each set it was written over is kept as history: one whose ID a tape
// held, and one from before copy IDs recorded on exactly these tapes.
func (s *Store) RecordSpanCopy(c *Chunk, volumeID int, path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	ok := true
	segs := append([]Segment(nil), c.Segments...)
	id := ""
	replaced := map[string]bool{}
	tapes := map[string]bool{}
	for i, sg := range segs {
		if i == 0 {
			id = sg.CopyID
		} else if sg.CopyID != id {
			id = ""
		}
		if sg.Replaced != "" {
			replaced[sg.Replaced] = true
		}
		if !s.isUnregisteredLocked(sg.VolumeID) {
			tapes[fmt.Sprintf("%d|%s", sg.VolumeID, normPath(sg.Dest))] = true
		}
	}
	for i := range c.Copies {
		cp := &c.Copies[i]
		if cp.Superseded || len(cp.Segments) == 0 {
			continue
		}
		over := cp.CopyID != "" && replaced[cp.CopyID]
		if cp.CopyID == "" {
			for _, sg := range cp.Segments {
				over = over || tapes[fmt.Sprintf("%d|%s", sg.VolumeID, normPath(sg.Dest))]
			}
		}
		if over {
			c.stampIfBare(cp)
			cp.Superseded = true
		}
	}
	fresh := Copy{VolumeID: volumeID, Path: path, WrittenAt: &now, LastVerifiedAt: &now, VerifyOK: &ok, Segments: segs, CopyID: id}
	if id == "" { // some tape was written before copy IDs
		fresh.VerifyOK, fresh.Unidentified = nil, idNone
	}
	c.stampCopy(&fresh)
	c.Copies = append(c.Copies, fresh)
	_ = s.save()
}

// spanSetID is the ID the set being written carries: the one its written tapes hold,
// or "" when none is written yet.
func (s *Store) spanSetID(c *Chunk) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sg := range c.Segments {
		if (sg.Status == "WRITTEN" || sg.Status == "VERIFIED") && sg.CopyID != "" {
			return sg.CopyID
		}
	}
	return ""
}

// copyPathWithID is where the current copy with that ID is recorded, or "".
func (s *Store) copyPathWithID(c *Chunk, id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, cp := range c.Copies {
		if !cp.Superseded && id != "" && cp.CopyID == id {
			return cp.Path
		}
	}
	return ""
}

// sameLocation is whether a check at at read the place l.
func sameLocation(l CopyLocation, at CopyAt) bool {
	return normPath(l.Path) == normPath(at.Path) && (l.VolumeID == 0 || at.VolumeID == 0 || l.VolumeID == at.VolumeID)
}

// sameDrive is whether the drive read at at is the one recorded in l, when both
// serials are known.
func sameDrive(l *CopyLocation, at CopyAt) (same, known bool) {
	if l == nil || l.Serial == "" || at.Serial == "" {
		return false, false
	}
	if !strings.EqualFold(l.Serial, at.Serial) {
		return false, true
	}
	p, pk := partitionCompare(l.Partition, at.Partition)
	return !pk || p, true
}

// keptByDrive says, for a copy whose conflict was settled, whether the drive read is
// the medium the user kept. decided is false when the drives cannot be told apart by
// serial (none known, or the one set aside shares it); then places decide.
func keptByDrive(cp *Copy, at CopyAt) (kept, decided bool) {
	if cp.Kept == nil || cp.Kept.Serial == "" || at.Serial == "" {
		return false, false
	}
	for i := range cp.SetAside {
		if same, known := sameDrive(&cp.SetAside[i], CopyAt{Serial: cp.Kept.Serial, Partition: cp.Kept.Partition}); known && same {
			return false, false
		}
	}
	same, _ := sameDrive(cp.Kept, at)
	return same, true
}

// CreditPackageCheck records a full check of a package folder on the copy it read,
// and returns how many copies it credited and, when none, why.
//
// A folder that holds a copy ID is the copy with that ID, wherever it is mounted now:
// a retired copy's ID credits nothing and blames nothing, and an ID another medium
// still holds is a conflict the user settles. A copy whose ID file is missing or
// unreadable earns no credit. A folder with no ID can only be a copy from before copy
// IDs recorded at exactly that folder; one found elsewhere is credited only when the
// drive is known by its serial and partition and the bytes read are that copy's.
func (s *Store) CreditPackageCheck(c *Chunk, at CopyAt, ok, repairable bool) (int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	serialOf, partOf := map[int]string{}, map[int]string{}
	for _, v := range s.c.Volumes {
		serialOf[v.ID], partOf[v.ID] = v.Serial, v.PartitionID
	}
	contradicts := func(cp *Copy) bool {
		if at.VolumeID > 0 && cp.VolumeID != at.VolumeID {
			return true
		}
		d, _ := compareIdentity(serialOf[cp.VolumeID], partOf[cp.VolumeID], at.Serial, at.Partition)
		return d == driveDiffers
	}
	fits := func(cp *Copy) bool { return normPath(cp.Path) == normPath(at.Path) && !contradicts(cp) }
	now := time.Now().UTC()
	checked := func(i int) {
		v := ok || at.RepairLost // the content matched, whatever its repair files are
		c.Copies[i].LastCheckAt, c.Copies[i].LastCheckLevel, c.Copies[i].LastCheckOK = &now, VerifyB, &v
	}
	refused := 0 // good reads that a burner overlapped (burn_disc.go)
	credit := func(i int) {
		if at.overlapped != nil && at.overlapped(&c.Copies[i], ok) && ok {
			refused++
			return
		}
		checked(i)
		v := ok
		cp := &c.Copies[i]
		s.judgeCheckedCopyLocked(cp, at, ok && at.Unproven == "")
		if ok && at.Unproven != "" { // read and identified, but nothing proves the bytes
			cp.VerifyOK, cp.Unidentified, cp.Repairable = nil, "", false
			return
		}
		cp.LastVerifiedAt, cp.VerifyOK, cp.Unidentified, cp.Repairable = &now, &v, "", !ok && repairable
	}
	mark := func(i int, why string) {
		checked(i)
		cp := &c.Copies[i]
		cp.VerifyOK, cp.Unidentified, cp.Repairable = nil, why, false
	}
	done := func(n int, why string) (int, string) {
		if n -= refused; refused > 0 && n <= 0 {
			n, why = 0, burnOverlapText
		}
		_ = s.save()
		if n > 0 && ok && at.Unproven != "" {
			return 0, at.Unproven
		}
		return n, why
	}

	if at.IDState == "ok" {
		var match []int
		retired := false
		for i := range c.Copies {
			if c.Copies[i].CopyID == at.CopyID {
				if c.Copies[i].Superseded {
					retired = true
				} else {
					match = append(match, i)
				}
			}
		}
		switch {
		case len(match) == 0 && retired:
			return 0, "this medium holds a copy that has since been replaced"
		case len(match) == 0:
			marked := false
			if here := onePlaceCopies(c, fits); len(here) == 1 {
				mark(here[0], idMismatch)
				marked = true
			}
			if !marked {
				return 0, "this medium holds a copy ID the catalog has no record of"
			}
			return done(0, "this folder holds another copy's ID")
		case len(match) > 1:
			for _, i := range match {
				mark(i, idConflict)
			}
			return done(0, "more than one copy on record has this ID")
		}
		i := match[0]
		cp := &c.Copies[i]
		const setAside = "this medium was set aside as a duplicate of the copy; write a new copy to it to give it its own ID"
		kept, decided := keptByDrive(cp, at)
		switch {
		case decided && !kept:
			return 0, setAside
		case decided && kept:
			// The kept drive, wherever it is mounted: the folder elsewhere that holds
			// the same ID is the medium set aside.
			if !fits(cp) {
				cp.Path = at.Path
			}
			credit(i)
			return done(1, "")
		}
		for _, l := range cp.SetAside {
			if sameLocation(l, at) {
				return 0, setAside
			}
		}
		if cp.Conflict != nil {
			return 0, "two media hold this copy's ID; choose which one is the copy"
		}
		if fits(cp) {
			credit(i)
			return done(1, "")
		}
		if at.RecordedHolds || contradicts(cp) {
			cp.Conflict = &CopyLocation{VolumeID: at.VolumeID, Path: at.Path, Serial: at.Serial, Partition: at.Partition}
			recorded := CopyLocation{VolumeID: cp.VolumeID, Path: cp.Path, Serial: at.RecordedSerial, Partition: at.RecordedPartition}
			if !at.RecordedHolds {
				recorded.Serial, recorded.Partition = serialOf[cp.VolumeID], partOf[cp.VolumeID]
			}
			cp.ConflictRecorded = &recorded
			mark(i, idConflict)
			return done(0, "another medium holds this copy's ID; choose which one is the copy")
		}
		cp.Path = at.Path // the drive is mounted somewhere else now
		credit(i)
		return done(1, "")
	}

	// No readable ID in the folder. A copy with an ID is marked only when it is the
	// one copy recorded here: a disc drive's mount holds each burned disc in turn.
	var legacy []int
	marked := false
	withID := onePlaceCopies(c, fits)
	for i := range c.Copies {
		cp := &c.Copies[i]
		if cp.Superseded || !fits(cp) {
			continue
		}
		switch {
		case cp.CopyID != "" || at.IDState == idUnreadable:
			if len(withID) <= 1 {
				mark(i, nonEmpty(at.IDState, idMissing))
				marked = true
			}
		default:
			legacy = append(legacy, i)
		}
	}
	if !marked && len(legacy) == 0 && len(withID) > 1 {
		return 0, "more than one copy is recorded at this mount and the medium in it has no readable copy ID"
	}
	if marked && len(legacy) == 0 {
		return done(0, "the copy ID file in this folder is "+nonEmpty(at.IDState, idMissing))
	}
	if len(legacy) == 0 {
		// A copy from before copy IDs on a drive now mounted somewhere else: only the
		// one the drive's serial and partition and the bytes read all point to.
		// An adopted one can be found so and still fail: its hash on record may be of
		// damaged bytes.
		if !(ok || at.RepairLost || c.Adopted) || at.Hash == "" || at.Serial == "" || at.Partition == "" || filepath.Base(at.Path) != c.Name {
			return 0, noCopyReadHere(c, at)
		}
		found := -1
		for i := range c.Copies {
			cp := &c.Copies[i]
			if cp.Superseded || cp.CopyID != "" || len(cp.Segments) > 0 || (at.VolumeID > 0 && cp.VolumeID != at.VolumeID) {
				continue
			}
			vs := serialOf[cp.VolumeID]
			same, known := partitionCompare(partOf[cp.VolumeID], at.Partition)
			if vs == "" || !strings.EqualFold(vs, at.Serial) || !known || !same || c.valuesOf(cp).PayloadHash != at.Hash {
				continue
			}
			if found >= 0 {
				return 0, "the drive holds more than one copy this could be"
			}
			found = i
		}
		if found < 0 {
			return 0, noCopyReadHere(c, at)
		}
		c.Copies[found].Path = at.Path
		credit(found)
		return done(1, "")
	}
	if len(legacy) > 1 {
		var same []int
		for _, i := range legacy {
			vals := c.valuesOf(&c.Copies[i])
			if (at.Hash != "" && vals.PayloadHash == at.Hash) || (at.Note != "" && vals.Sidecars["RESTORE.txt"] == at.Note) {
				same = append(same, i)
			}
		}
		if len(same) == 0 {
			if !ok {
				clearCopyCredit(c, legacy)
				return done(0, "more than one copy is recorded here and nothing says which was read")
			}
			return 0, "more than one copy is recorded here and nothing says which was read"
		}
		legacy = same
	}
	for _, i := range legacy {
		credit(i)
	}
	return done(len(legacy), "")
}

const noCopyRead = "no copy on record was read here"

// noCopyReadHere is that reason, with the way on for an adopted package.
func noCopyReadHere(c *Chunk, at CopyAt) string {
	if next := connectWhereItWas(c, at.Path); c.Adopted && !c.Mirror && next != "" {
		return noCopyRead + ". " + next
	}
	return noCopyRead
}

// connectWhereItWas is how to check a drive that cannot be told to be the one on record.
func connectWhereItWas(c *Chunk, here string) string {
	for _, cp := range c.Copies {
		if !cp.Superseded && normPath(cp.Path) != normPath(here) {
			return "If this is the drive on record, connect it so that the package is at " + cp.Path + " again, and verify it there"
		}
	}
	return ""
}

// RecordAdoptedKey records the key that opened an adopted package's own manifest, on the
// package and its copies of that payload.
func (s *Store) RecordAdoptedKey(c *Chunk, payloadHash, ref string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.KeyRef = ref
	for i := range c.Copies {
		if cp := &c.Copies[i]; cp.KeyRef == "" && cp.PayloadHash == payloadHash {
			cp.KeyRef = ref
		}
	}
	_ = s.save()
}

// onePlaceCopies is the current copies with an ID that fit a check's place.
func onePlaceCopies(c *Chunk, fits func(*Copy) bool) []int {
	var out []int
	for i := range c.Copies {
		if cp := &c.Copies[i]; !cp.Superseded && cp.CopyID != "" && fits(cp) {
			out = append(out, i)
		}
	}
	return out
}

// SettleCopyConflict settles a copy whose ID two media hold (see App.SettleCopyConflict).
func (s *Store) SettleCopyConflict(c *Chunk, copyID, keep string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range c.Copies {
		cp := &c.Copies[i]
		if cp.Superseded || copyID == "" || cp.CopyID != copyID {
			continue
		}
		if cp.Conflict == nil {
			return fmt.Errorf("the copy with ID %s has no conflict to settle", copyID)
		}
		recorded := CopyLocation{VolumeID: cp.VolumeID, Path: cp.Path}
		if cp.ConflictRecorded != nil {
			recorded = *cp.ConflictRecorded
		}
		found := *cp.Conflict
		switch keep {
		case "recorded":
			cp.SetAside = append(cp.SetAside, found)
			cp.Kept = &recorded
		case "found":
			cp.SetAside = append(cp.SetAside, recorded)
			cp.Kept = &found
			cp.Path = found.Path
			if found.VolumeID > 0 {
				cp.VolumeID = found.VolumeID
			}
		default:
			return fmt.Errorf("keep must be \"recorded\" or \"found\", not %q", keep)
		}
		cp.Conflict, cp.ConflictRecorded, cp.Unidentified, cp.VerifyOK = nil, nil, idUnchecked, nil
		return s.save()
	}
	return fmt.Errorf("no current copy of %s has ID %s", c.Name, copyID)
}

// MarkCopyEmpty records that the package on the copy at that volume and path holds no
// files: that copy, and no other, no longer counts as verified.
func (s *Store) MarkCopyEmpty(c *Chunk, volumeID int, path string) {
	s.mu.Lock()
	bad, now, hit := false, time.Now().UTC(), false
	for i := range c.Copies {
		if cp := &c.Copies[i]; cp.VolumeID == volumeID && normPath(cp.Path) == normPath(path) && !cp.Superseded {
			cp.VerifyOK, hit = &bad, true
		}
	}
	s.mu.Unlock()
	if hit {
		s.AppendVerifyEvent(c, VerifyEvent{At: now, OK: false, Path: path, Note: "the package on this copy holds no files"})
	}
}

// ClearCopyCredits takes the verified credit from every copy of a package, and the date of
// a check that never happened here: its copies were listed, not read.
func (s *Store) ClearCopyCredits(c *Chunk) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range c.Copies {
		c.Copies[i].VerifyOK, c.Copies[i].Repairable, c.Copies[i].LastVerifiedAt = nil, false, nil
	}
	c.VerifyOK, c.VerifiedAt = nil, nil
	_ = s.save()
}

// copySnap is what a job view needs of a copy, copied under the store's lock.
type copySnap struct {
	VolumeID   int
	CopyID     string
	Path       string
	Superseded bool
	Failed     bool
	FailedAt   time.Time  // zero when the record does not hold it
	WrittenAt  *time.Time // when the copy was written
}

// copyStamps is when each copy of a package was last checked, read under the lock, so a
// caller can tell which copies a check recorded a result on.
func (s *Store) copyStamps(c *Chunk) []*time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*time.Time, len(c.Copies))
	for i := range c.Copies {
		out[i] = c.Copies[i].LastCheckAt
	}
	return out
}

// copiesChecked says which current copies have a different last check than stamps, read
// under the lock.
func (s *Store) copiesChecked(c *Chunk, stamps []*time.Time) []copyRef {
	s.mu.Lock()
	defer s.mu.Unlock()
	var who []copyRef
	for i := range c.Copies {
		if i < len(stamps) && c.Copies[i].LastCheckAt != stamps[i] && !c.Copies[i].Superseded {
			who = append(who, copyRef{c.Copies[i].VolumeID, c.Copies[i].CopyID})
		}
	}
	return who
}

// copySnapshots reads every package's copies, by package name, under the lock: a view
// of the jobs never reads a live package.
func (s *Store) copySnapshots() map[string][]copySnap {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]copySnap{}
	for _, c := range s.c.Chunks {
		for _, cp := range c.Copies {
			at, failed := copyFailure(&cp)
			out[c.Name] = append(out[c.Name], copySnap{VolumeID: cp.VolumeID, CopyID: cp.CopyID, Path: cp.Path,
				Superseded: cp.Superseded, Failed: failed, FailedAt: at, WrittenAt: cp.WrittenAt})
		}
	}
	return out
}

// copiesOn is the current copies of c on the volume, a spanned set's included when one of
// its tapes is there, read under the lock.
func (s *Store) copiesOn(c *Chunk, volumeID int) []Copy {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Copy
	for _, cp := range c.Copies {
		if !cp.Superseded && copyOnAny(cp.VolumeID, cp.Segments, map[int]bool{volumeID: true}) {
			out = append(out, cp)
		}
	}
	return out
}

// currentCopiesOf is c's current copies, read under the lock.
func (s *Store) currentCopiesOf(c *Chunk) []Copy {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Copy
	for _, cp := range c.Copies {
		if !cp.Superseded {
			out = append(out, cp)
		}
	}
	return out
}

// copiesOfID is the current copies of c with that copy ID, read under the lock.
func (s *Store) copiesOfID(c *Chunk, id string) []Copy {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Copy
	for _, cp := range c.Copies {
		if !cp.Superseded && id != "" && cp.CopyID == id {
			out = append(out, cp)
		}
	}
	return out
}

// SetCopyDriveMark sets or clears "drive not confirmed" on the current copy of c at
// path on the volume.
func (s *Store) SetCopyDriveMark(c *Chunk, volumeID int, path string, unconfirmed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i := range c.Copies {
		cp := &c.Copies[i]
		if cp.VolumeID == volumeID && !cp.Superseded && normPath(cp.Path) == normPath(path) && cp.DriveUnconfirmed != unconfirmed {
			cp.DriveUnconfirmed, changed = unconfirmed, true
		}
	}
	if changed {
		_ = s.save()
	}
}

// driveMarkOf names a current copy of c by its volume and place.
type driveMarkOf struct {
	c      *Chunk
	volume int
	path   string
}

// MarkDriveUnconfirmed marks the copies named "drive not confirmed", all in one write
// that is on disk when it returns.
func (s *Store) MarkDriveUnconfirmed(marks []driveMarkOf) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.heldLocked(); err != nil {
		return err
	}
	for _, m := range marks {
		for i := range m.c.Copies {
			cp := &m.c.Copies[i]
			if cp.VolumeID == m.volume && !cp.Superseded && normPath(cp.Path) == normPath(m.path) {
				cp.DriveUnconfirmed = true
			}
		}
	}
	return s.saveNowLocked()
}

// judgeCheckedCopyLocked is what a check that read cp on the drive at says of the mark
// "drive not confirmed" (the rules of drive_match.go). whole: the whole copy was read
// and was right.
//   - A volume with a drive on record: a whole read on a drive that matches it clears the
//     mark. A drive that cannot be told from it (the same partition with another serial,
//     or a serial more than one volume holds) sets it.
//   - A volume with none: a copy read on the system disk, a source disk or another
//     volume's drive is marked. The volume takes the drive read only when every current
//     copy on it was found there by copy ID (at.LearnVolume); a whole read then clears
//     the mark. Nothing is guessed from a path.
func (s *Store) judgeCheckedCopyLocked(cp *Copy, at CopyAt, whole bool) {
	r := DriveRead{Serial: at.Serial, Part: at.Partition}
	var vol *Volume
	for _, v := range s.c.Volumes {
		if v.ID == cp.VolumeID {
			vol = v
		}
	}
	if vol == nil || !drivesApart(vol) || !r.known() {
		return
	}
	verdict, other := judgeDrive(s.c.Volumes, vol, r)
	if !volumeKnown(vol) {
		switch {
		case at.SystemDisk || other != nil:
			cp.DriveUnconfirmed = true
			return
		case !whole || at.LearnVolume != vol.ID:
			return
		}
		vol.Serial, vol.PartitionID = usableSerial(r.Serial), r.Part
		now := time.Now().UTC()
		vol.DeviceAt = &now
		cp.DriveUnconfirmed = false
		return
	}
	switch {
	case verdict == driveSame:
		// A spanned set is read as reassembled files, which shows nothing of the drives
		// its segments are on, so a check never clears its mark.
		if whole && len(cp.Segments) == 0 {
			cp.DriveUnconfirmed = false
		}
	case compareDrive(vol, r) == driveSame: // a serial more than one volume holds
		cp.DriveUnconfirmed = true
	default:
		vs, rs := usableSerial(vol.Serial), usableSerial(r.Serial)
		if same, known := partitionCompare(vol.PartitionID, r.Part); known && same && vs != "" && rs != "" {
			cp.DriveUnconfirmed = true // another serial for the same partition
		}
	}
}
