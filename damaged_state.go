package main

// damaged_state.go: what a copy that failed a later check has to say wherever an
// earlier pass can still be read.
//
// Nothing here is stored. A copy already records its last check (Copy.VerifyOK,
// LastCheckAt, Repairable), and the records of earlier checks (verify events, job
// rows) are history that stays as it was written. These helpers derive the flag
// from what is recorded, so an old pass is never rewritten, only qualified.

import (
	"fmt"
	"time"
)

// copyFailure says whether a copy's last check failed, and the date of that check
// (zero when the record does not hold it). A copy that did not pass only because its
// repair files are missing or damaged read right, so it is not a failed one. A copy
// whose check could not read the drive records nothing, so it never comes here.
//
// Where the date lives: a failed check at any level sets LastCheckOK false and
// LastCheckAt to its date. A later advisory pass overwrites both and leaves VerifyOK
// false, so the failure's date is then known only for a full (B) check, whose
// LastVerifiedAt is that date.
func copyFailure(cp *Copy) (time.Time, bool) {
	if cp.Unidentified != "" || cp.VerifyOK == nil || *cp.VerifyOK || cp.repairFilesLost() {
		return time.Time{}, false
	}
	switch {
	case cp.LastCheckOK != nil && !*cp.LastCheckOK && cp.LastCheckAt != nil:
		return *cp.LastCheckAt, true
	case (cp.LastCheckAt == nil || cp.LastCheckLevel == "" || cp.LastCheckLevel == VerifyB) && cp.LastVerifiedAt != nil:
		return *cp.LastVerifiedAt, true
	}
	return time.Time{}, true
}

// copyFailedAt is copyFailure for a current copy.
func copyFailedAt(cp *Copy) (time.Time, bool) {
	if cp.Superseded {
		return time.Time{}, false
	}
	return copyFailure(cp)
}

// copyFailedAtAny is when a copy's last check failed (a replaced copy included), or nil
// when it did not or the record does not hold the date.
func copyFailedAtAny(cp *Copy) *time.Time {
	if at, failed := copyFailure(cp); failed {
		return timePtr(at)
	}
	return nil
}

// copyPassedAt is the date to show as "verified" for a copy: only a copy whose last
// full check passed has one. The date of a failed check is not a date it was verified.
func copyPassedAt(cp *Copy) *time.Time {
	if cp.VerifyOK != nil && *cp.VerifyOK {
		return cp.LastVerifiedAt
	}
	return nil
}

func dateOf(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

// timePtr is nil for a time that is not known, so it is left out of the JSON.
func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// copyChecks is how a package's current copies stand after their last checks.
type copyChecks struct {
	Current    int
	Failed     int
	LastFailed time.Time // the newest known date of a failed check; zero when none is known
}

func (c *Chunk) copyChecks() copyChecks {
	var k copyChecks
	for _, cp := range c.Copies {
		if cp.Superseded {
			continue
		}
		k.Current++
		if at, failed := copyFailedAt(&cp); failed {
			k.Failed++
			if at.After(k.LastFailed) {
				k.LastFailed = at
			}
		}
	}
	return k
}

// note says in one plain sentence what the last checks of the copies found, or ""
// when none failed. A package that is VERIFIED because another copy passed says so
// plainly, so the green does not hide the one that failed.
func (k copyChecks) note() string {
	if k.Failed == 0 {
		return ""
	}
	when := ""
	if d := dateOf(k.LastFailed); d != "" {
		when = " on " + d
	}
	switch {
	case k.Current == 1:
		return "Its only copy failed its last check" + when + "."
	case k.Failed == k.Current:
		return fmt.Sprintf("All %d copies failed their last check%s.", k.Current, when)
	}
	return fmt.Sprintf("%d of %d copies failed %s last check%s.", k.Failed, k.Current, plural(k.Failed, "its", "their"), when)
}

// chunkView is a package as the API serves it: the record, and what its copies' last
// checks mean for it. CheckNote and FailedCopies are derived at read time.
type chunkView struct {
	*Chunk
	CheckNote    string     `json:"check_note,omitempty"`
	FailedCopies int        `json:"failed_copies,omitempty"`
	LastFailedAt *time.Time `json:"last_failed_check_at,omitempty"`
	// VerifiedBeforeFailureAt is the date a package last passed when no copy passes
	// now; VerifiedAt is left out then, so the old date is not read as current.
	VerifiedBeforeFailureAt *time.Time `json:"verified_before_failure_at,omitempty"`
	// VerifiedPlaces is how many verified copies protect the package, two volumes of
	// one drive counted once; nil when the volumes were not looked at.
	VerifiedPlaces *int `json:"verified_places,omitempty"`
}

// placedChunk is viewOfChunk with the verified copies counted.
func placedChunk(c *Chunk, vols map[int]*Volume) *chunkView {
	return viewOfChunk(c).place(vols)
}

func (v *chunkView) place(vols map[int]*Volume) *chunkView {
	n := v.verifiedPlaces(vols)
	v.VerifiedPlaces = &n
	return v
}

func viewOfChunk(c *Chunk) *chunkView {
	v := &chunkView{Chunk: c}
	k := c.copyChecks()
	if k.Failed == 0 {
		return v
	}
	v.CheckNote, v.FailedCopies, v.LastFailedAt = k.note(), k.Failed, timePtr(k.LastFailed)
	if c.VerifiedCopyCount() == 0 && c.VerifiedAt != nil {
		cc := *c
		cc.VerifiedAt = nil
		v.Chunk, v.VerifiedBeforeFailureAt = &cc, c.VerifiedAt
	}
	return v
}

func viewsOfChunks(cs []*Chunk) []*chunkView {
	out := make([]*chunkView, 0, len(cs))
	for _, c := range cs {
		out = append(out, viewOfChunk(c))
	}
	return out
}

// ---- jobs ----

// LaterFailure says a copy a job read was checked again later and failed.
type LaterFailure struct {
	Package string `json:"package"`
	At      string `json:"at,omitempty"`
}

// jobView is a job as the API serves it. LaterFailed lists the packages this job
// found good whose copy failed a check made after the job ended. The job's own record
// is not changed: it was true when it was written.
type jobView struct {
	*Job
	LaterFailed []LaterFailure `json:"later_failed,omitempty"`
}

// jobRead is one copy a finished job found good: which package, and which copy as
// exactly as the result says.
type jobRead struct {
	Chunk    string
	VolumeID int
	CopyID   string
	Path     string
}

// resultRows is the row maps of a job result value, however it was built or loaded.
func resultRows(v any) []map[string]any {
	switch rows := v.(type) {
	case []map[string]any:
		return rows
	case []any:
		var out []map[string]any
		for _, x := range rows {
			if m, ok := x.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

func intField(m map[string]any, k string) int {
	switch n := m[k].(type) {
	case int:
		return n
	case float64:
		return int(n)
	}
	return 0
}

// jobReads is each copy a finished write or verify job found good: the result itself
// (a write, or one package) and every row of a campaign or mirror check.
func jobReads(j *Job) []jobRead {
	switch j.Kind {
	case "write", "copy", "verify":
	default:
		return nil
	}
	var out []jobRead
	add := func(m map[string]any) {
		name, _ := m["chunk"].(string)
		pass, _ := m["ok"].(bool)
		if v, isBool := m["verify_ok"].(bool); isBool {
			pass = v
		}
		if name == "" || !pass {
			return
		}
		p, _ := m["path"].(string)
		if p == "" {
			p, _ = m["dest"].(string)
		}
		id, _ := m["copy_id"].(string)
		out = append(out, jobRead{Chunk: name, VolumeID: intField(m, "volume_id"), CopyID: id, Path: p})
	}
	add(j.Result)
	for _, k := range []string{"results", "mirror_results"} {
		for _, m := range resultRows(j.Result[k]) {
			add(m)
		}
	}
	return out
}

// copyFailedAfter says whether the copy a job read has since failed a check.
// It finds the copy by the copy ID the result recorded, else by the volume and
// folder; for a result from before those were recorded, only when exactly one copy,
// a replaced one included, ever had that folder. A replaced copy that failed still
// counts: writing a new copy to the place does not make the old result true again.
func copyFailedAfter(r jobRead, snaps []copySnap, finished time.Time) (time.Time, bool) {
	var hit []copySnap
	switch {
	case r.CopyID != "":
		for _, s := range snaps {
			if s.CopyID == r.CopyID {
				hit = append(hit, s)
			}
		}
	default:
		var here []copySnap
		for _, s := range snaps {
			if r.Path != "" && (normPath(s.Path) == normPath(r.Path) || normPath(s.Path) == normPath(parentDir(r.Path))) {
				here = append(here, s)
			}
		}
		if r.VolumeID != 0 {
			for _, s := range here {
				if s.VolumeID == r.VolumeID {
					hit = append(hit, s)
				}
			}
		} else if len(here) == 1 {
			hit = here
		}
	}
	for _, s := range hit {
		// A copy written after the job is another copy, whatever sits at its place.
		if s.WrittenAt != nil && s.WrittenAt.After(finished) {
			continue
		}
		// A failure whose date the record does not hold still contradicts the job.
		if s.Failed && (s.FailedAt.IsZero() || s.FailedAt.After(finished)) {
			return s.FailedAt, true
		}
	}
	return time.Time{}, false
}

func parentDir(p string) string {
	for i := len(p) - 1; i > 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			return p[:i]
		}
	}
	return ""
}

// jobViews adds to each finished job what a copy's later failed check says about it.
func (a *App) jobViews(jobs []*Job) []*jobView {
	snaps := a.Store.copySnapshots()
	out := make([]*jobView, 0, len(jobs))
	for _, j := range jobs {
		v := &jobView{Job: j}
		if j.Status == "COMPLETED" && j.FinishedAt != nil {
			seen := map[string]bool{}
			for _, r := range jobReads(j) {
				if seen[r.Chunk] {
					continue
				}
				if at, failed := copyFailedAfter(r, snaps[r.Chunk], *j.FinishedAt); failed {
					seen[r.Chunk] = true
					v.LaterFailed = append(v.LaterFailed, LaterFailure{Package: r.Chunk, At: dateOf(at)})
				}
			}
		}
		out = append(out, v)
	}
	return out
}
