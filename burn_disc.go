package main

// burn_disc.go — what happens to a disc after the burner is done with it: waiting
// for the drive to load it again, reading it back, and checking it later.
//
// A queued disc is PENDING, BURNING, VERIFYING (being waited for and read), UNREAD
// (burned, not read back yet), FAILED or DONE. FAILED with a burn time was read
// back and was wrong; without one, the burn failed. Only a disc that was read,
// with the copy ID of its burn, is ever called wrong: a drive that shows nothing,
// another disc, or old contents says nothing about the disc that was burned.
//
// The copy is recorded, unverified, before the wait, so closing Obelisk loses
// nothing. The copy and the queued disc are tied by the time of the burn
// (Copy.WrittenAt is BurnDisc.BurnedAt).

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// discUnread is the status of a disc that was burned and has not been read back.
const discUnread = "UNREAD"

// burnDiscWaitFor is how long a burn waits for its disc to be readable again, and
// burnCheckWaitFor how long Check this disc does. Variables so tests can set them.
var (
	burnDiscWaitFor  = 5 * time.Minute
	burnCheckWaitFor = 30 * time.Second
)

// burnDiscPause waits between two looks at the drive; stop ends it early. A variable
// so a test can change what the drive shows, without sleeping.
var burnDiscPause = func(stop <-chan struct{}) {
	t := time.NewTimer(2 * time.Second)
	defer t.Stop()
	select {
	case <-stop:
	case <-t.C:
	}
}

// What a look at the drive found.
const (
	discNotRead    = iota // nothing can be said about the disc
	discGood              // this disc, read whole
	discWrong             // this disc, and its data is not what was burned
	discRepairLost        // this disc: the data is right and the repair files are not
)

type discLook struct {
	found   int
	why     string // discNotRead: what was seen instead
	payload string
	id      string
	hash    string
	repair  repairCheck
}

// lookAtDisc reads the disc in the drive once. mine says whether a copy ID is the
// one the disc being looked for carries.
func lookAtDisc(c *Chunk, vals CopyValues, mount string, mine func(string) bool) discLook {
	not := func(format string, args ...any) discLook {
		return discLook{found: discNotRead, why: fmt.Sprintf(format, args...)}
	}
	entries, err := os.ReadDir(mount)
	if err != nil {
		return not("no disc can be read at %s", mount)
	}
	payload := findPayload(mount, c)
	if payload == "" {
		// The disc that was burned, without its package file, is a bad disc.
		for _, dir := range []string{mount, filepath.Join(mount, c.Name)} {
			if id, state := readCopyID(dir); state == "ok" && mine(id) && payloadGone(c, dir) {
				return discLook{found: discWrong, id: id, payload: filepath.Join(dir, payloadName(c))}
			}
		}
		if len(entries) == 0 {
			return not("%s is empty", mount)
		}
		return not("%s does not show this package (another disc, or what the drive held before)", mount)
	}
	id, state, err := readCopyIDErr(filepath.Dir(payload))
	switch {
	case err != nil:
		return not("the drive could not read %s: %v", copyIDFile, err)
	case state != "ok":
		return not("the disc at %s has no copy ID that can be read", mount)
	case !mine(id):
		return not("the disc at %s is another disc: its copy ID differs", mount)
	}
	if err = faultFor(payload); err == nil {
		var h string
		if h, err = hashFileHex(payload); err == nil {
			l := discLook{found: discGood, payload: payload, id: id, hash: h}
			if h != vals.PayloadHash {
				l.found = discWrong
			} else if l.repair = checkRepairFiles(c, vals.Sidecars, payload); l.repair.lost() {
				// A file that only could not be read just now says nothing yet.
				if len(l.repair.Missing) == 0 && len(l.repair.Damaged) == 0 {
					return not("the drive could not read the repair files: %s", l.repair.problem())
				}
				l.found = discRepairLost
			}
			if l.found != discGood && !rootAnswers(mount) {
				return not("the drive stopped answering while the disc was read")
			}
			return l
		}
	}
	return not("the drive could not read the disc: %v", err)
}

// payloadGone is whether the folder is listed and holds none of the package's
// payload names. A file that only cannot be looked at is not gone.
func payloadGone(c *Chunk, dir string) bool {
	for _, n := range payloadNameCandidates(c) {
		if _, err := os.Stat(filepath.Join(dir, n)); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
	}
	return true
}

// waitForDisc looks until the disc has been read, the time is up, or stop closes.
func waitForDisc(c *Chunk, vals CopyValues, mount string, mine func(string) bool, waitFor time.Duration,
	stop <-chan struct{}, progress func(float64, string)) (l discLook, stopped bool) {
	start := time.Now()
	for {
		progress(0.7, "Close the tray to check this disc")
		l = lookAtDisc(c, vals, mount, mine)
		if l.found != discNotRead || time.Since(start) >= waitFor {
			return l, false
		}
		burnDiscPause(stop)
		select {
		case <-stop:
			return l, true
		default:
		}
	}
}

// burnWaits are the waits for a disc in progress, by queue.
type burnWaits struct {
	mu   sync.Mutex
	stop map[int]chan struct{}
}

func (a *App) beginBurnWait(queueID int) (stop <-chan struct{}, end func()) {
	a.burnWaits.mu.Lock()
	defer a.burnWaits.mu.Unlock()
	if a.burnWaits.stop == nil {
		a.burnWaits.stop = map[int]chan struct{}{}
	}
	ch := make(chan struct{})
	a.burnWaits.stop[queueID] = ch
	return ch, func() {
		a.burnWaits.mu.Lock()
		defer a.burnWaits.mu.Unlock()
		if a.burnWaits.stop[queueID] == ch {
			delete(a.burnWaits.stop, queueID)
		}
	}
}

// StopBurnWait stops waiting for a queue's disc, and says whether one was waited
// for. The disc stays burned and not read back.
func (a *App) StopBurnWait(queueID int) bool {
	a.burnWaits.mu.Lock()
	defer a.burnWaits.mu.Unlock()
	ch, ok := a.burnWaits.stop[queueID]
	if ok {
		close(ch)
		delete(a.burnWaits.stop, queueID)
	}
	return ok
}

// setBurnDisc changes a queued disc and saves it.
func (s *Store) setBurnDisc(d *BurnDisc, status, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d.Status, d.Detail = status, storedErrorText(detail)
	_ = s.save()
}

// burnCopyIndexLocked is the current copy a burn at burnedAt recorded, or -1.
func burnCopyIndexLocked(c *Chunk, burnedAt *time.Time) int {
	if burnedAt == nil {
		return -1
	}
	for i := range c.Copies {
		cp := c.Copies[i]
		if !cp.Superseded && len(cp.Segments) == 0 && cp.WrittenAt != nil && cp.WrittenAt.Equal(*burnedAt) {
			return i
		}
	}
	return -1
}

func (s *Store) burnCopy(c *Chunk, burnedAt *time.Time) (Copy, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := burnCopyIndexLocked(c, burnedAt); i >= 0 {
		return c.Copies[i], true
	}
	return Copy{}, false
}

// copyIDKnown is whether any package has a copy with this ID on record.
func (s *Store) copyIDKnown(id string) bool {
	for _, c := range s.Chunks(0) {
		s.mu.Lock()
		known := slices.ContainsFunc(c.Copies, func(cp Copy) bool { return cp.CopyID == id })
		s.mu.Unlock()
		if known {
			return true
		}
	}
	return false
}

// resolveUnreadDiscs marks done each disc of this package waiting to be read whose
// copy another check has since verified (Verify a medium).
func (s *Store) resolveUnreadDiscs(c *Chunk) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, q := range s.c.BurnQueues {
		for _, d := range q.Discs {
			if d.ChunkID != c.ID || d.Status != discUnread {
				continue
			}
			if i := burnCopyIndexLocked(c, d.BurnedAt); i >= 0 && c.Copies[i].VerifyOK != nil && *c.Copies[i].VerifyOK {
				d.Status, d.Detail, changed = "DONE", "", true
			}
		}
	}
	if changed {
		_ = s.save()
	}
}

// unreadAfterRestart turns a disc that was burned and being waited for when
// Obelisk closed into one not read back, and says whether it did.
func unreadAfterRestart(d *BurnDisc) bool {
	// A disc has a burn time only once the burner is done with it.
	if (d.Status != "BURNING" && d.Status != "VERIFYING") || d.BurnedAt == nil {
		return false
	}
	d.Status = discUnread
	d.Detail = "Obelisk closed before this disc was read back. Keep this disc: close the tray, then use Verify a medium on the verify folder."
	return true
}

// checkableFailure is whether a failed disc may be one an earlier version marked
// failed only because it read the drive before the disc was back.
func checkableFailure(d *BurnDisc) bool {
	return d.Status == "FAILED" && d.BurnedAt == nil &&
		(strings.HasPrefix(d.Detail, "burned disc unreadable") || strings.HasPrefix(d.Detail, "the disc read back is not the one"))
}

// BurnDiscView is a queued disc with what it came to.
type BurnDiscView struct {
	BurnDisc
	// Result is pending, burning, verified, burned_unchecked (no verify folder),
	// done (no record to tell which), not_read, wrong or burn_failed.
	Result   string `json:"result"`
	CanCheck bool   `json:"can_check"`
}

// BurnQueueView is a burn queue with its counts.
type BurnQueueView struct {
	ID        int            `json:"id"`
	Name      string         `json:"name"`
	MediaKind string         `json:"media_kind"`
	CreatedAt time.Time      `json:"created_at"`
	AllDone   bool           `json:"all_done"`
	Waiting   int            `json:"waiting_to_read"`
	Failed    int            `json:"failed"`
	Discs     []BurnDiscView `json:"discs"`
}

// BurnQueueViews is every burn queue as the page shows it.
func (a *App) BurnQueueViews() []BurnQueueView {
	chunks := map[int]*Chunk{}
	for _, c := range a.Store.Chunks(0) {
		chunks[c.ID] = c
	}
	s := a.Store
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []BurnQueueView{}
	for _, q := range s.c.BurnQueues {
		v := BurnQueueView{ID: q.ID, Name: q.Name, MediaKind: q.MediaKind, CreatedAt: q.CreatedAt,
			AllDone: !q.isOpen(), Discs: []BurnDiscView{}}
		for _, d := range q.Discs {
			dv := BurnDiscView{BurnDisc: *d}
			switch d.Status {
			case "PENDING":
				dv.Result = "pending"
			case "BURNING", "VERIFYING":
				dv.Result = "burning"
			case discUnread:
				dv.Result, dv.CanCheck = "not_read", true
				v.Waiting++
			case "FAILED":
				dv.Result, dv.CanCheck = "burn_failed", checkableFailure(d)
				if d.BurnedAt != nil {
					dv.Result = "wrong"
				}
				v.Failed++
			case "DONE":
				// Only the burn's own copy says whether it was read: a disc an earlier
				// version burned, or one since written over, has none to ask.
				dv.Result = "done"
				if c := chunks[d.ChunkID]; c != nil {
					if i := burnCopyIndexLocked(c, d.BurnedAt); i >= 0 {
						switch ok := c.Copies[i].VerifyOK; {
						case ok == nil:
							dv.Result = "burned_unchecked"
						case *ok:
							dv.Result = "verified"
						}
					}
				}
			}
			v.Discs = append(v.Discs, dv)
		}
		out = append(out, v)
	}
	return out
}

// queuedDisc finds a queue's disc of one package.
func (a *App) queuedDisc(queueID, chunkID int) (*BurnQueue, *BurnDisc, error) {
	q := a.Store.BurnQueue(queueID)
	if q == nil {
		return nil, nil, fmt.Errorf("burn queue %d not found", queueID)
	}
	for _, d := range q.Discs {
		if d.ChunkID == chunkID {
			return q, d, nil
		}
	}
	return nil, nil, fmt.Errorf("no disc of package %d in %q", chunkID, q.Name)
}

func (a *App) claimQueue(q *BurnQueue) (func(), error) {
	return a.Store.claimWork(fmt.Sprintf("burn-queue:%d", q.ID), fmt.Sprintf("%q is already busy with a disc; wait for it to finish", q.Name))
}

// BurnDiscAgain puts a disc that was not read back in line for a new blank, for one
// that never reads. Its copy stays on record, unverified.
func (a *App) BurnDiscAgain(queueID, chunkID int) error {
	q, d, err := a.queuedDisc(queueID, chunkID)
	if err != nil {
		return err
	}
	release, err := a.claimQueue(q)
	if err != nil {
		return err
	}
	defer release()
	if d.Status != discUnread {
		return fmt.Errorf("only a disc that has not been read back can be set to burn again")
	}
	a.Store.mu.Lock()
	d.Status, d.Detail, d.BurnedAt = "PENDING", "set to burn again", nil
	err = a.Store.save()
	a.Store.mu.Unlock()
	a.Store.Log("burnqueue", fmt.Sprintf("%s: a disc not read back was set to burn again", q.Name))
	return err
}

// CheckBurnDisc reads a disc that was burned and not read back, and counts it when
// all of it matches. A volume given here is the one the disc is recorded on, a new
// one made only if the disc reads good.
func (a *App) CheckBurnDisc(queueID, chunkID int, bv BurnVolume, progress func(float64, string)) (map[string]any, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return nil, err
	}
	mount := strings.TrimSpace(cfg.BurnVerifyMount)
	if mount == "" {
		return nil, fmt.Errorf("the verify folder is not set, so the disc cannot be read. Set it in Settings to where the disc drive shows its files")
	}
	if err := a.checkBurnVolume(bv); err != nil {
		return nil, err
	}
	q, d, err := a.queuedDisc(queueID, chunkID)
	if err != nil {
		return nil, err
	}
	release, err := a.claimQueue(q)
	if err != nil {
		return nil, err
	}
	defer release()
	legacy := checkableFailure(d)
	if d.Status != discUnread && !legacy {
		return nil, fmt.Errorf("this disc is not waiting to be read")
	}
	c := a.Store.Chunk(chunkID)
	if c == nil {
		return nil, fmt.Errorf("package %d not found", chunkID)
	}
	releasePackage, err := a.Store.claimWork(packageWorkKey(c.ID), fmt.Sprintf("package %s is being built, written or burned; wait for that job to finish", c.Name))
	if err != nil {
		return nil, err
	}
	defer releasePackage()

	var vals CopyValues
	var mine func(string) bool
	if legacy { // an earlier version kept no ID: any this catalog does not know
		vals = unidentifiedValues(c)
		mine = func(id string) bool { return !a.Store.copyIDKnown(id) }
	} else {
		cp, ok := a.Store.burnCopy(c, d.BurnedAt)
		if !ok {
			return nil, fmt.Errorf("the record of this burn is no longer current, so the disc cannot be matched to it. Verify it from the package, or burn it again")
		}
		vals = c.valuesOf(&cp)
		mine = func(id string) bool { return id == cp.CopyID }
	}
	stop, end := a.beginBurnWait(q.ID)
	defer end()
	l, _ := waitForDisc(c, vals, mount, mine, burnCheckWaitFor, stop, progress)

	if l.found == discNotRead {
		msg := fmt.Sprintf("This disc has not been read back: %s. It does not count as a copy until it is. Put the disc of %s in the drive, close the tray and check again.", l.why, c.Name)
		if !legacy { // an earlier failure keeps the reason that lets it be checked
			a.Store.setBurnDisc(d, discUnread, msg)
		}
		return nil, errors.New(msg)
	}
	note := "burn verify: check this disc"
	if n := l.repair.note(); n != "" {
		note += " · " + n
	}
	if legacy && l.found == discRepairLost {
		return nil, errors.New(burnRepairLostText(l.repair))
	}
	if legacy && l.found != discGood {
		return nil, fmt.Errorf("the disc in the drive does not match %s, so nothing was changed. Check that it is the right disc, or burn it again", c.Name)
	}
	a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: l.found == discGood, Path: l.payload, Note: note})

	volID, volumeNote := 0, ""
	if l.found == discGood {
		switch {
		case bv.ID > 0:
			volID = bv.ID
		case bv.New != nil:
			nv := *bv.New
			nv.Notes = nonEmpty(nv.Notes, "a disc burned by Obelisk")
			if v, verr := a.Store.AddVolumeNamed(nv); verr == nil {
				volID = v.ID
			} else {
				volumeNote = fmt.Sprintf("The disc stays where it was recorded, because %v.", verr)
			}
		}
	}
	unreg := a.Store.EnsureUnregistered().ID
	if legacy {
		on := volID
		if on == 0 {
			on = unreg
		}
		a.Store.recordWrittenCopy(c, on, mount, true, false, l.id, priorBuild{NotAPlace: true})
		a.Store.mu.Lock()
		for i := range c.Copies {
			if c.Copies[i].CopyID == l.id && c.Copies[i].WrittenAt != nil {
				at := *c.Copies[i].WrittenAt
				d.BurnedAt = &at
			}
		}
		a.Store.mu.Unlock()
	} else {
		a.Store.settleBurnCopy(c, d.BurnedAt, l.found, volID, unreg, priorBuild{NotAPlace: true})
	}
	a.refreshChunkStatus(c)
	a.Store.UpdateChunk(c)

	switch l.found {
	case discWrong:
		msg := fmt.Sprintf("verify mismatch — disc=%s expected=%s (bad burn; re-burn on a fresh blank)", nonEmpty(l.hash, "no package file"), vals.PayloadHash)
		a.Store.setBurnDisc(d, "FAILED", msg)
		return nil, errors.New(msg)
	case discRepairLost:
		msg := burnRepairLostText(l.repair)
		a.Store.setBurnDisc(d, "FAILED", msg)
		return nil, errors.New(msg)
	}
	a.Store.setBurnDisc(d, "DONE", volumeNote)
	a.Store.Log("burn", fmt.Sprintf("%s: disc read back in %q", c.Name, q.Name))
	progress(1.0, "done")
	return map[string]any{"queue": q.Name, "chunk": c.Name, "status": "DONE", "volume_note": volumeNote}, nil
}

// burnRepairLostText says a disc's data is right and its repair files are not.
func burnRepairLostText(r repairCheck) string {
	return fmt.Sprintf("the data on the disc matches and can be restored, but its repair files (par2) are %s. Damage to the disc could not be repaired later, so it does not count as a verified copy. Re-burn on a fresh blank.", r.problem())
}
