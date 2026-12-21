package main

// damaged_state.go: what a copy that failed a later check has to say wherever an
// earlier pass can still be read, and what a check says about a damaged copy.
//
// Nothing here is stored. A copy already records its last check (Copy.VerifyOK,
// LastCheckAt, Repairable), and the records of earlier checks (verify events, job
// rows) are history that stays as it was written. These helpers derive the flag
// from what is recorded, so an old pass is never rewritten, only qualified.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// copyFailedAt says whether a current copy's last check failed, and when. A copy
// that did not pass only because its repair files are missing or damaged read right,
// so it is not a failed one (see copyRepairLost). A check that could not read the
// drive records nothing on the copy, so it is never here.
func copyFailedAt(cp *Copy) (time.Time, bool) {
	if cp.Superseded || cp.Unidentified != "" || cp.VerifyOK == nil || *cp.VerifyOK || cp.repairFilesLost() {
		return time.Time{}, false
	}
	return copyLastCheckAt(cp), true
}

// copyLastCheckAt is when a copy was last checked at any level.
func copyLastCheckAt(cp *Copy) time.Time {
	switch {
	case cp.LastCheckAt != nil:
		return *cp.LastCheckAt
	case cp.LastVerifiedAt != nil:
		return *cp.LastVerifiedAt
	}
	return time.Time{}
}

// copyPassedAt is the date to show as "verified" for a copy: only a copy whose last
// full check passed has one. The date a failed check was made is not a date it was
// verified.
func copyPassedAt(cp *Copy) *time.Time {
	if cp.VerifyOK != nil && *cp.VerifyOK {
		return cp.LastVerifiedAt
	}
	return nil
}

// copyChecks is how a package's current copies stand after their last checks.
type copyChecks struct {
	Current    int
	Failed     int
	RepairLost int
	LastFailed time.Time // the newest failed check
	AllFailed  bool      // every current copy failed
	OnlyFailed bool      // the package has one current copy, and it failed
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
		} else if cp.repairFilesLost() {
			k.RepairLost++
		}
	}
	k.AllFailed = k.Failed > 0 && k.Failed == k.Current
	k.OnlyFailed = k.AllFailed && k.Current == 1
	return k
}

func dateOf(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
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
	case k.OnlyFailed:
		return "Its only copy failed its last check" + when + "."
	case k.AllFailed:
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
}

func viewOfChunk(c *Chunk) *chunkView {
	v := &chunkView{Chunk: c}
	k := c.copyChecks()
	if k.Failed == 0 {
		return v
	}
	v.CheckNote, v.FailedCopies = k.note(), k.Failed
	last := k.LastFailed
	v.LastFailedAt = &last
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

// LaterFailure says a copy a job read was checked again later and failed.
type LaterFailure struct {
	Package string `json:"package"`
	At      string `json:"at"`
}

// jobView is a job as the API serves it. LaterFailed lists the packages this job
// found good whose copy at the same place failed a check made after the job ended.
// The job's own record is not changed: it was true when it was written.
type jobView struct {
	*Job
	LaterFailed []LaterFailure `json:"later_failed,omitempty"`
}

// jobReads is each package and folder a finished verify or write job read, from its
// result: the single-package result and the campaign's rows.
func jobReads(j *Job) (names, paths []string) {
	r := j.Result
	if r == nil {
		return nil, nil
	}
	add := func(m map[string]any, passed bool) {
		name, _ := m["chunk"].(string)
		p, _ := m["path"].(string)
		if p == "" {
			p, _ = m["dest"].(string)
		}
		if name != "" && passed {
			names, paths = append(names, name), append(paths, p)
		}
	}
	switch j.Kind {
	case "write", "copy", "verify":
	default:
		return nil, nil
	}
	if ok, isBool := r["verify_ok"].(bool); isBool {
		add(r, ok)
	}
	if rows, ok := r["results"].([]any); ok {
		for _, x := range rows {
			if m, ok := x.(map[string]any); ok {
				pass, _ := m["ok"].(bool)
				add(m, pass)
			}
		}
	}
	if rows, ok := r["results"].([]map[string]any); ok {
		for _, m := range rows {
			pass, _ := m["ok"].(bool)
			add(m, pass)
		}
	}
	return names, paths
}

// viewOfJob adds what a copy's later failed check says about the job.
func (a *App) viewOfJob(j *Job, byName map[string]*Chunk) *jobView {
	v := &jobView{Job: j}
	if j.Status != "COMPLETED" || j.FinishedAt == nil {
		return v
	}
	names, paths := jobReads(j)
	seen := map[string]bool{}
	for i, name := range names {
		c := byName[name]
		if c == nil || seen[name] {
			continue
		}
		for _, cp := range c.Copies {
			at, failed := copyFailedAt(&cp)
			if !failed || !at.After(*j.FinishedAt) {
				continue
			}
			if paths[i] != "" && normPath(cp.Path) != normPath(paths[i]) && normPath(cp.Path) != normPath(parentDir(paths[i])) {
				continue
			}
			seen[name] = true
			v.LaterFailed = append(v.LaterFailed, LaterFailure{Package: name, At: dateOf(at)})
			break
		}
	}
	return v
}

func parentDir(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(p, "\\", "/"), "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return ""
}

func (a *App) jobViews(jobs []*Job) []*jobView {
	byName := map[string]*Chunk{}
	for _, c := range a.Store.Chunks(0) {
		byName[c.Name] = c
	}
	out := make([]*jobView, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, a.viewOfJob(j, byName))
	}
	return out
}

// ---- what a check says about a damaged copy ----

// Repair states: what par2 reported about a damaged copy. Claim no more.
const (
	repairYes     = "repairable"     // par2 says its repair files can repair it
	repairNo      = "not_repairable" // par2 says they cannot
	repairUnknown = "unknown"        // par2 did not say
)

// repairVerdict is par2's word on a damaged payload.
type repairVerdict struct {
	State string
	Why   string // for repairUnknown: why par2 did not say
}

// par2Verdict asks par2 about the payload that was read (it only reads). readErr is
// the error that stopped the payload being read at all, if one did.
func (a *App) par2Verdict(payload string, readErr error, repairable bool) repairVerdict {
	switch {
	case repairable:
		return repairVerdict{State: repairYes}
	case readErr != nil:
		return repairVerdict{State: repairUnknown, Why: "the file could not be read to the end"}
	}
	if _, err := os.Stat(payload + ".par2"); err != nil {
		return repairVerdict{State: repairUnknown, Why: "there are no par2 files beside it"}
	}
	can, err := a.par2RepairCheck(payload + ".par2")
	switch {
	case err != nil:
		return repairVerdict{State: repairUnknown, Why: "par2 gave no clear answer"}
	case can:
		return repairVerdict{State: repairYes}
	}
	return repairVerdict{State: repairNo}
}

// damageLine is the sentence for a damaged copy. It states only what par2 reported.
func damageLine(v repairVerdict) string {
	switch v.State {
	case repairYes:
		return "Damaged, but par2 says its repair files can repair it."
	case repairNo:
		return "Damaged, and par2 says its repair files cannot repair it."
	}
	why := v.Why
	if why == "" {
		why = "par2 did not say"
	}
	return "Damaged. Obelisk could not tell whether it can be repaired: " + why + "."
}

// damageNextStep is the one thing to do that works in Obelisk today. Obelisk never
// repairs a copy on a drive in place: a restore repairs a working copy and leaves the
// drive as it is.
func (a *App) damageNextStep(c *Chunk, v repairVerdict) string {
	if v.State == repairYes {
		return "To get the files back now, use Restore package on the Packages page and pick this medium as the source. Restore repairs the data with par2 as it goes, and leaves the copy on the drive as it is."
	}
	switch {
	case c.Spanned:
		return "Restore from another copy of this set if you have one."
	case a.stagedPayloadPresent(c):
		return "Use Re-write this copy on the Packages page to replace it from staging."
	case c.VerifiedCopyCount() > 0:
		return "Restore from a copy that passed its check, or use Refill staging on it and then Re-write this copy."
	}
	return "No other copy of this package passed its check and none is in staging, so Obelisk has nothing to replace it from. Use a copy you hold elsewhere."
}

// addDamageResult adds to a check's result what par2 reported about a damaged copy
// and the one next step. It adds nothing for a copy whose data matched.
func (a *App) addDamageResult(res map[string]any, c *Chunk, payload string, damaged bool, readErr error, repairable bool) {
	if !damaged {
		return
	}
	v := a.par2Verdict(payload, readErr, repairable)
	res["repair_state"] = v.State
	res["damage"] = damageLine(v)
	res["next_step"] = a.damageNextStep(c, v)
}

// RestoreChunk restores a package (see restoreChunk). A restore that had to repair the
// data it read has found that copy damaged, so the copy it read records a failed check
// like any other check would. The restore itself is unchanged.
func (a *App) RestoreChunk(id int, sourceDir, outputDir string, members []string, progress func(float64, string)) (map[string]any, error) {
	res, err := a.restoreChunk(id, sourceDir, outputDir, members, progress)
	if err == nil && res != nil && res["repaired"] == true {
		a.noteRestoreFoundDamage(id, sourceDir)
	}
	return res, err
}

// noteRestoreFoundDamage records on the copy a restore read that par2 had to repair
// it. Only a copy recorded at the folder read is touched; a read of staging, or of a
// folder no copy is recorded at, records nothing.
func (a *App) noteRestoreFoundDamage(id int, sourceDir string) {
	c := a.Store.Chunk(id)
	if c == nil {
		return
	}
	base := sourceDir
	if base == "" {
		base = c.WrittenDest
	}
	enc := findPayload(base, c)
	if enc == "" {
		return
	}
	at := CopyAt{Path: filepath.Dir(enc), Serial: driveSerialAt(base), Partition: partitionIDAt(base), Note: restoreNoteHash(filepath.Dir(enc))}
	a.identifyRead(c, &at)
	for _, cp := range c.Copies {
		if _, failed := copyFailedAt(&cp); failed && normPath(cp.Path) == normPath(at.Path) {
			return // already recorded as failed; nothing new to say
		}
	}
	if credited, _ := a.creditPackageCheck(c, at, false, true); credited == 0 {
		return
	}
	a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: false, Path: enc,
		Note: "restore: the data needed repair, so this copy is damaged · repairable with the par2 set on the medium"})
	a.refreshChunkStatus(c)
	a.Store.UpdateChunk(c)
}
