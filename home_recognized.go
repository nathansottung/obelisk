package main

// home_recognized.go says how much of an archive each drive on Home's "Recognized
// backups" panel holds, and keeps a drive off it while the archive's copy there is
// not good: a current copy that earns no credit (its check failed, say), or a copy
// job that failed. Nothing here is stored.

import (
	"fmt"
	"time"
)

// sizedHash is a file's content: a hash and a size.
type sizedHash struct {
	hash string
	size int64
}

// archiveContent is what an archive's current files hold, each content once, with
// how many files have it. It is filled by the pass Home already makes over them.
type archiveContent struct {
	files        int
	byHash, byB3 map[sizedHash]int
	count        []int
}

func newArchiveContent() *archiveContent {
	return &archiveContent{byHash: map[sizedHash]int{}, byB3: map[sizedHash]int{}}
}

func (ac *archiveContent) add(f *File) {
	ac.files++
	if f.Hash == "" {
		return
	}
	k := sizedHash{f.Hash, f.SizeBytes}
	i, ok := ac.byHash[k]
	if !ok {
		i = len(ac.count)
		ac.count = append(ac.count, 0)
		ac.byHash[k] = i
		if f.Blake3 != "" {
			ac.byB3[sizedHash{f.Blake3, f.SizeBytes}] = i
		}
	}
	ac.count[i]++
}

// drivePair is one archive on one volume.
type drivePair struct{ vol, arch int }

// driveHolding is what the catalog says about one archive on one volume.
type driveHolding struct {
	content  *archiveContent
	seen     []bool    // by content: found on the drive
	held     int       // the archive's files whose content was found
	copies   int       // current copies of the archive's packages there
	bad      bool      // one of them earns no credit
	verified time.Time // the oldest last full check among them
}

func (d *driveHolding) found(byKey map[sizedHash]int, hash string, size int64) {
	if i, ok := byKey[sizedHash{hash, size}]; ok && !d.seen[i] {
		d.seen[i] = true
		d.held += d.content.count[i]
	}
}

// weighRecognized counts what each entry's drive holds of its archive, drops the
// entries that must not be shown and words the rest. The drive holds what its
// inventory lists and what its credited copies list.
func (a *App) weighRecognized(entries []HomeIncremental, contents map[int]*archiveContent,
	chunks []*Chunk, snapshots []*VolumeSnapshot) ([]HomeIncremental, error) {
	pairs := map[drivePair]*driveHolding{}
	for _, e := range entries {
		if c := contents[e.ArchiveID]; c != nil {
			pairs[drivePair{e.VolumeID, e.ArchiveID}] = &driveHolding{content: c, seen: make([]bool, len(c.count))}
		}
	}

	// ---- the copies on record ----
	for _, c := range chunks {
		var lists []*driveHolding // the drives holding a whole, credited copy
		for k, d := range pairs {
			if k.arch != c.CollectionID {
				continue
			}
			whole := false
			for _, cp := range c.Copies {
				if cp.Superseded || !copyOnAny(cp.VolumeID, cp.Segments, map[int]bool{k.vol: true}) {
					continue
				}
				d.copies++
				if c.Status == "FAILED" || cp.VerifyOK == nil || !*cp.VerifyOK || cp.Unidentified != "" {
					d.bad = true
					continue
				}
				var at time.Time
				if cp.LastVerifiedAt != nil {
					at = *cp.LastVerifiedAt
				}
				if d.copies == 1 || at.Before(d.verified) {
					d.verified = at
				}
				// A tape of a spanned set holds only part of the listing.
				whole = whole || len(cp.Segments) == 0
			}
			if whole {
				lists = append(lists, d)
			}
		}
		if len(lists) == 0 {
			continue
		}
		refs, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return nil, err
		}
		for _, r := range refs {
			for _, d := range lists {
				d.found(d.content.byHash, r.Hash, r.SizeBytes)
			}
		}
	}

	// ---- the drives' inventories ----
	for _, snap := range snapshots {
		var here []*driveHolding
		for k, d := range pairs {
			if k.vol == snap.VolumeID {
				here = append(here, d)
			}
		}
		if len(here) == 0 {
			continue
		}
		for sf, err := range a.Store.SnapshotFiles(snap.VolumeID) {
			if err != nil {
				return nil, err
			}
			for _, d := range here {
				if sf.Hash != "" {
					d.found(d.content.byHash, sf.Hash, sf.SizeBytes)
				} else if sf.Blake3 != "" {
					d.found(d.content.byB3, sf.Blake3, sf.SizeBytes)
				}
			}
		}
	}

	jobs := a.Store.lastCopyJobs()
	out := entries[:0]
	shown := map[int]int{} // archive -> drives shown
	for _, e := range entries {
		k := drivePair{e.VolumeID, e.ArchiveID}
		d := pairs[k]
		// Nothing of the archive there: a session that only planned packages, say.
		if d == nil || d.bad || d.held == 0 {
			continue
		}
		// A failed copy job stands until a later run, or a later full check of
		// every copy there.
		if j := jobs[k]; j != nil && copyJobFailed(j) {
			ended := j.CreatedAt
			if j.FinishedAt != nil {
				ended = *j.FinishedAt
			}
			if d.copies == 0 || !d.verified.After(ended) {
				continue
			}
		}
		e.ArchiveHeld, e.ArchiveFiles = d.held, d.content.files
		e.Partial = d.held < d.content.files
		shown[e.ArchiveID]++
		out = append(out, e)
	}
	for i := range out {
		e := &out[i]
		e.Periodic = e.repeats || shown[e.ArchiveID] >= 2
		switch {
		case e.Partial && e.Periodic:
			e.Badge = fmt.Sprintf("looks like partial periodic backups of %s", e.ArchiveName)
		case e.Partial:
			e.Badge = fmt.Sprintf("holds part of %s", e.ArchiveName)
		case e.Periodic:
			e.Badge = fmt.Sprintf("looks like periodic backups of %s", e.ArchiveName)
		default:
			e.Badge = fmt.Sprintf("looks like a backup of %s", e.ArchiveName)
		}
	}
	return out, nil
}

func copyJobFailed(j *Job) bool {
	return j.Status != "COMPLETED" || intField(j.Result, "failed") > 0
}

// lastCopyJobs is the newest finished copy job of each archive on each volume.
func (s *Store) lastCopyJobs() map[drivePair]*Job {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	out := map[drivePair]*Job{}
	for _, j := range s.jobs.rows {
		if j.Kind != "mirror" && j.Kind != "incremental" || j.Status == "RUNNING" {
			continue
		}
		k := drivePair{intField(j.Result, "volume_id"), intField(j.Result, "collection_id")}
		if k.vol == 0 || k.arch == 0 {
			continue
		}
		if last := out[k]; last == nil || j.ID > last.ID {
			out[k] = j.snapshot()
		}
	}
	return out
}
