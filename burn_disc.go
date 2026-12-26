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
	"math"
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
	discReadError         // this disc, and the drive could not read all of it
)

// burnReadErrorText is what a disc with a read error says. It marks the disc as one
// that can be checked again: a read error, unlike a wrong hash, may pass.
//
// The words are stored state: readFailed knows a saved disc by the start of its
// detail. Changing them turns every saved read error into a bad disc, so a new
// wording must go on recognising this one.
const burnReadErrorText = "The drive could not read all of this disc. Clean it or try another drive, then check again."

// readFailed is whether a disc failed only because the drive could not read it.
func readFailed(d *BurnDisc) bool {
	return d.Status == "FAILED" && d.BurnedAt != nil && strings.HasPrefix(d.Detail, burnReadErrorText)
}

type discLook struct {
	found   int
	why     string // discNotRead: what was seen instead
	other   bool   // discNotRead: the drive is readable and shows something else
	tried   bool   // the disc was known by its copy ID and its data was read
	readErr string // discReadError: what the drive reported
	payload string
	id      string
	hash    string
	repair  repairCheck
}

// isStaging is whether dir is the package's own staged folder, by whatever name it
// is reached: the one on record, or the one the staging setting names, where a moved
// folder is found. What is there is what was to be burned, not a disc.
func (a *App) isStaging(c *Chunk, dir string) bool {
	return isStagedDir(c, dir) || a.isConfiguredStaging(c, dir)
}

func isStagedDir(c *Chunk, dir string) bool {
	return c.StagedDir != "" && sameRealFolder(dir, c.StagedDir)
}

func (a *App) isConfiguredStaging(c *Chunk, dir string) bool {
	cfg, err := a.LoadConfig()
	return err == nil && cfg.StagingDir != "" && sameRealFolder(dir, filepath.Join(cfg.StagingDir, c.Name))
}

// stagingRefusal is whether a check of at gives nothing: at is staging, so a copy ID
// found there is another medium's. A copy on record in that very folder is the
// exception: damage to it is recorded, and where the setting alone names the folder
// it is a real copy and counts.
func (a *App) stagingRefusal(c *Chunk, at CopyAt, ok bool) bool {
	if at.IDState != "ok" {
		return false
	}
	staged := isStagedDir(c, at.Path)
	if !staged && !a.isConfiguredStaging(c, at.Path) {
		return false
	}
	p := a.Store.copyPathWithID(c, at.CopyID)
	return p == "" || !sameRealFolder(p, at.Path) || staged && ok
}

// sameRealFolder is whether two paths are one folder: by the folder's identity, so a
// junction, a substituted drive, letter case and long path forms do not matter.
func sameRealFolder(a, b string) bool {
	x, errX := locateForGate(a)
	y, errY := locateForGate(b)
	if errX != nil || errY != nil {
		return normPath(a) == normPath(b)
	}
	if len(x.chain) > 0 && len(y.chain) > 0 && x.chain[0].id.idx != 0 && x.chain[0].id == y.chain[0].id {
		return true
	}
	return normPath(x.canonical) == normPath(y.canonical)
}

// lookAtDisc reads the disc in the drive once. mine says whether a copy ID is the
// one the disc being looked for carries. reading is called before the data of that
// disc is read; false stops short of it.
func (a *App) lookAtDisc(c *Chunk, vals CopyValues, mount string, mine func(string) bool, reading func() bool) discLook {
	not := func(format string, args ...any) discLook {
		return discLook{found: discNotRead, why: fmt.Sprintf(format, args...)}
	}
	other := func(format string, args ...any) discLook {
		l := not(format, args...)
		l.other = true
		return l
	}
	staging := func() discLook {
		return not("%s is where Obelisk stages this package, not a disc; set the verify folder to the disc drive", mount)
	}
	if a.isStaging(c, mount) {
		return staging()
	}
	entries, err := os.ReadDir(mount)
	if err != nil {
		return not("no disc can be read at %s", mount)
	}
	payload := findPayload(mount, c)
	if payload != "" && a.isStaging(c, filepath.Dir(payload)) {
		return staging()
	}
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
		return other("%s does not show this package (another disc, or what the drive held before)", mount)
	}
	id, state, err := readCopyIDErr(filepath.Dir(payload))
	switch {
	case err != nil:
		return not("the drive could not read %s: %v", copyIDFile, err)
	case state != "ok":
		return other("the disc at %s has no copy ID that can be read", mount)
	case !mine(id):
		return other("the disc at %s is another disc: its copy ID differs", mount)
	}
	if !reading() {
		return not("waiting for the disc was stopped")
	}
	// The disc is the one looked for, so what reading it meets is about that disc.
	var h string
	read := decideCheck(checkMeet{File: payload, Root: mount, Read: func() (bool, error) {
		if e := faultFor(payload); e != nil {
			return false, e
		}
		var e error
		h, e = hashFileHex(payload)
		return e == nil && h == vals.PayloadHash, e
	}})
	unread := func(format string, args ...any) discLook {
		l := not(format, args...)
		l.tried = true
		return l
	}
	l := discLook{found: discGood, tried: true, payload: payload, id: id, hash: h}
	switch {
	case read.NotChecked():
		return unread("the drive could not read the disc: %s", read.SysErr)
	case read.Failed() && read.Reason == failReadError:
		l.found, l.readErr = discReadError, read.SysErr
	case read.Failed():
		l.found = discWrong
	default:
		if l.repair = checkRepairFiles(c, vals.Sidecars, payload); l.repair.lost() {
			// A file that only could not be read just now says nothing yet.
			l.found = discRepairLost
			if len(l.repair.Missing) == 0 && len(l.repair.Damaged) == 0 {
				sys := driveReadError(vals, filepath.Dir(payload), mount, l.repair.Unread)
				if sys == "" {
					return unread("the drive could not read the repair files: %s", l.repair.problem())
				}
				l.found, l.readErr = discReadError, sys
			}
		}
	}
	if l.found != discGood && !rootAnswers(mount) {
		return unread("the drive stopped answering while the disc was read")
	}
	return l
}

// driveReadError is the error the drive reports reading one of these repair files,
// judged as Verify judges the payload, or "".
func driveReadError(vals CopyValues, dir, mount string, names []string) string {
	recorded := repairRecord(vals.Sidecars)
	for _, name := range names {
		p := filepath.Join(dir, name)
		out := decideCheck(checkMeet{File: p, Root: mount, Read: func() (bool, error) {
			if e := faultFor(p); e != nil {
				return false, e
			}
			h, e := hashFileHex(p)
			return e == nil && strings.EqualFold(h, recorded[name]), e
		}})
		if out.Failed() && out.Reason == failReadError {
			return out.SysErr
		}
	}
	return ""
}

// burnWrongText says a disc was read back and is not what was burned.
func burnWrongText(l discLook, expected string) string {
	if l.found == discReadError {
		return fmt.Sprintf("%s (The drive reported: %s)", burnReadErrorText, l.readErr)
	}
	return fmt.Sprintf("verify mismatch — disc=%s expected=%s (bad burn; re-burn on a fresh blank)", nonEmpty(l.hash, "no package file"), expected)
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

// waitForDisc looks until the disc has been read, the time is up, or the wait is
// stopped. A disc is read through once: a read that fails is not tried again here.
func (a *App) waitForDisc(c *Chunk, vals CopyValues, mount string, mine func(string) bool, waitFor time.Duration,
	w *burnWait, progress func(float64, string)) (l discLook, stopped bool) {
	const closeTray = "Close the tray to check this disc"
	start := time.Now()
	progress(0.7, closeTray)
	for {
		l = a.lookAtDisc(c, vals, mount, mine, func() bool {
			if !a.burnWaits.startRead(w) {
				stopped = true
				return false
			}
			progress(0.7, "Reading "+c.Name+" back")
			return true
		})
		if stopped || l.found != discNotRead || l.tried || time.Since(start) >= waitFor {
			return l, stopped
		}
		if l.other {
			progress(0.7, "Take the disc out and put it back in to check it")
		} else {
			progress(0.7, closeTray)
		}
		burnDiscPause(w.stop)
		select {
		case <-w.stop:
			return l, true
		default:
		}
	}
}

// burnWait is one wait for a disc. Once the disc is being read it cannot be stopped.
type burnWait struct {
	stop    chan struct{}
	reading bool
}

// burnWaits are the waits for a disc in progress, by queue, and what each burn of
// this run may replace once its disc reads good.
type burnWaits struct {
	mu      sync.Mutex
	queue   map[int]*burnWait
	givenUp map[[2]int][]time.Time // queue and package -> burns given up for a new blank
	links   map[string]burnLink    // by the new copy ID
	bars    []*burnBar
	jobs    map[int]int // queue -> the job last started on it
}

// runningJobs are the IDs of the jobs still going.
func (s *Store) runningJobs() map[int]bool {
	out := map[int]bool{}
	for _, j := range s.Jobs() {
		if j.Status == "RUNNING" {
			out[j.ID] = true
		}
	}
	return out
}

// burnJobStarted notes the job just started on a queue, so the page matches it by queue
// and not by name. A second one, refused because the first is going, does not replace it.
// What it returns takes runJob's answer and passes it on.
func (a *App) burnJobStarted(queueID int) func(map[string]any, error) (map[string]any, error) {
	return func(res map[string]any, err error) (map[string]any, error) {
		a.noteBurnJob(queueID, res)
		return res, err
	}
}

func (a *App) noteBurnJob(queueID int, res map[string]any) {
	if id, ok := res["job_id"].(int); ok {
		running := a.Store.runningJobs()
		b := &a.burnWaits
		b.mu.Lock()
		defer b.mu.Unlock()
		if !running[b.jobs[queueID]] {
			if b.jobs == nil {
				b.jobs = map[int]int{}
			}
			b.jobs[queueID] = id
		}
	}
}

// jobOf is the running job of a queue, else 0.
func (b *burnWaits) jobOf(queueID int, running map[int]bool) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if id := b.jobs[queueID]; running[id] {
		return id
	}
	return 0
}

// burnLink is what a burn may replace: the copy ID the drive showed before it, and
// the discs the person gave up.
type burnLink struct {
	onDisc  string
	givenUp []time.Time
}

// startRead marks a wait as reading its disc, unless it was stopped.
func (b *burnWaits) startRead(w *burnWait) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	select {
	case <-w.stop:
		return false
	default:
		w.reading = true
		return true
	}
}

// giveUp keeps the burn of a disc the person gave up, until another reads good.
func (b *burnWaits) giveUp(queueID, chunkID int, burnedAt time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.givenUp == nil {
		b.givenUp = map[[2]int][]time.Time{}
	}
	k := [2]int{queueID, chunkID}
	b.givenUp[k] = append(b.givenUp[k], burnedAt)
}

// noteBurn keeps what a burn that worked may replace, for when its disc is read.
func (b *burnWaits) noteBurn(queueID, chunkID int, copyID, onDisc string) burnLink {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.links == nil {
		b.links = map[string]burnLink{}
	}
	l := burnLink{onDisc: onDisc, givenUp: slices.Clone(b.givenUp[[2]int{queueID, chunkID}])}
	b.links[copyID] = l
	return l
}

func (b *burnWaits) link(copyID string) burnLink {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.links[copyID]
}

func (a *App) beginBurnWait(queueID int) (w *burnWait, end func()) {
	a.burnWaits.mu.Lock()
	defer a.burnWaits.mu.Unlock()
	if a.burnWaits.queue == nil {
		a.burnWaits.queue = map[int]*burnWait{}
	}
	w = &burnWait{stop: make(chan struct{})}
	a.burnWaits.queue[queueID] = w
	return w, func() {
		a.burnWaits.mu.Lock()
		defer a.burnWaits.mu.Unlock()
		if a.burnWaits.queue[queueID] == w {
			delete(a.burnWaits.queue, queueID)
		}
	}
}

// StopBurnWait stops waiting for a queue's disc, and says whether it did: not when
// nothing waits, nor once the disc is being read. The disc stays burned and not
// read back.
func (a *App) StopBurnWait(queueID int) bool {
	a.burnWaits.mu.Lock()
	defer a.burnWaits.mu.Unlock()
	w, ok := a.burnWaits.queue[queueID]
	if !ok || w.reading {
		return false
	}
	close(w.stop)
	delete(a.burnWaits.queue, queueID)
	return true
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

// burnUncheckedNote is what a disc burned with no verify folder says.
const burnUncheckedNote = "This burn was not read back, so it is not counted. Set the verify folder in Settings, then check this disc."

// resolveUnreadDiscs settles each queued disc of this package that another check has
// since read (Verify a medium): one waiting to be read, or failed after its burn, is
// done when its own copy verifies. checked is the copy ID that check recorded on, and
// readErr that it could not read all it needed to.
func (s *Store) resolveUnreadDiscs(c *Chunk, checked string, readErr bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, q := range s.c.BurnQueues {
		for _, d := range q.Discs {
			if d.ChunkID != c.ID || (d.Status != discUnread && d.Status != "DONE" && d.Status != "FAILED") {
				continue
			}
			i := burnCopyIndexLocked(c, d.BurnedAt)
			if i < 0 || c.Copies[i].VerifyOK == nil {
				continue
			}
			cp := c.Copies[i]
			wrong := "this disc was read back and does not match what was burned (bad burn; re-burn on a fresh blank)"
			if cp.repairFilesLost() {
				wrong = "this disc was read back and its repair files (par2) are not whole, so it does not count. Re-burn on a fresh blank."
			}
			mine := cp.CopyID != "" && checked == cp.CopyID // this check recorded on it
			switch {
			case *cp.VerifyOK && (d.Status == discUnread || d.Status == "FAILED" && cp.CopyID != ""):
				d.Status, d.Detail, changed = "DONE", "", true
			case d.Status == "DONE" && !*cp.VerifyOK && readErr && mine: // it can be checked again
				d.Status, d.Detail, changed = "FAILED", burnReadErrorText, true
			case d.Status == discUnread:
				d.Status, d.Detail, changed = "FAILED", wrong, true
				if readErr {
					d.Detail = burnReadErrorText
				}
			case readFailed(d) && !*cp.VerifyOK && !readErr && mine: // read now, and wrong
				d.Detail, changed = wrong, true
			case d.Status == "DONE" && *cp.VerifyOK && strings.Contains(d.Detail, burnUncheckedNote):
				d.Detail, changed = strings.TrimSpace(strings.Replace(d.Detail, burnUncheckedNote, "", 1)), true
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
	d.Detail = "Obelisk closed before this disc was read back. Keep this disc: close the tray, then use Check this disc."
	return true
}

// checkableFailure is whether a failed disc may be one an earlier version marked
// failed only because it read the drive before the disc was back.
func checkableFailure(d *BurnDisc) bool {
	return d.Status == "FAILED" && d.BurnedAt == nil && slices.ContainsFunc(
		[]string{"burned disc unreadable", "cannot hash burned payload", "the disc read back is not the one"},
		func(p string) bool { return strings.HasPrefix(d.Detail, p) })
}

// BurnDiscView is a queued disc with what it came to.
type BurnDiscView struct {
	BurnDisc
	// Result is pending, burning, verified, burned_unchecked (no verify folder),
	// not_recorded (the verify folder was not the disc drive),
	// check_failed (a later check of the disc failed), done (no record to tell which),
	// not_read, read_error (the drive could not read it all), wrong, burn_failed or
	// split (a package split into parts, which is not burned).
	Result   string `json:"result"`
	CanCheck bool   `json:"can_check"`
	// VolumeID is the volume the burn's copy is on; 0 for none of its own.
	VolumeID int `json:"volume_id,omitempty"`
	// Label is the disc label a burn of this package is given (discLabel), when it
	// is not the package name.
	Label string `json:"label,omitempty"`
	// Split marks a package split into parts: it is never burned (again).
	Split bool `json:"split,omitempty"`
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
	// JobID is the running job of this queue, else 0.
	JobID int `json:"job_id,omitempty"`
}

// BurnQueueViews is every burn queue as the page shows it.
func (a *App) BurnQueueViews() []BurnQueueView {
	chunks := map[int]*Chunk{}
	for _, c := range a.Store.Chunks(0) {
		chunks[c.ID] = c
	}
	s := a.Store
	running := s.runningJobs()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []BurnQueueView{}
	for _, q := range s.c.BurnQueues {
		v := BurnQueueView{ID: q.ID, Name: q.Name, MediaKind: q.MediaKind, CreatedAt: q.CreatedAt,
			AllDone: true, Discs: []BurnDiscView{}, JobID: a.burnWaits.jobOf(q.ID, running)}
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
				if strings.HasPrefix(d.Detail, notRecordedPrefix) {
					dv.Result = "not_recorded"
				} else if readFailed(d) {
					dv.Result, dv.CanCheck = "read_error", true
				} else if d.BurnedAt != nil {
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
							dv.Result, dv.CanCheck = "burned_unchecked", true
						case *ok:
							dv.Result = "verified"
						default:
							dv.Result = "check_failed"
							dv.Detail = "A later check of this disc failed, so it no longer counts as a copy. Burn the package again on a new blank."
						}
					}
				}
			}
			if c := chunks[d.ChunkID]; c != nil {
				if l := discLabel(c.Name); l != c.Name {
					dv.Label = l
				}
			}
			if c := chunks[d.ChunkID]; c != nil && c.Spanned {
				dv.Split = true
				if d.Status == "FAILED" && !dv.CanCheck {
					dv.Result = "split"
				}
			}
			// Nothing more can be done with a split package's failed disc.
			if d.Status != "DONE" && dv.Result != "split" {
				v.AllDone = false
			}
			dv.VolumeID = s.burnVolumeLocked(chunks[d.ChunkID], d)
			v.Discs = append(v.Discs, dv)
		}
		out = append(out, v)
	}
	return out
}

// burnVolumeLocked is the volume of its own that a disc's burn is recorded on, else 0.
func (s *Store) burnVolumeLocked(c *Chunk, d *BurnDisc) int {
	if c == nil {
		return 0
	}
	i := burnCopyIndexLocked(c, d.BurnedAt)
	if i < 0 {
		return 0
	}
	for _, v := range s.c.Volumes {
		if v.ID == c.Copies[i].VolumeID && v.Label != "(unregistered)" {
			return v.ID
		}
	}
	return 0
}

// errNoBurnDisc is a queue, or a package in it, that does not exist.
var errNoBurnDisc = errors.New("no such queued disc")

// queuedDisc finds a queue's disc of one package.
func (a *App) queuedDisc(queueID, chunkID int) (*BurnQueue, *BurnDisc, error) {
	q := a.Store.BurnQueue(queueID)
	if q == nil {
		return nil, nil, fmt.Errorf("burn queue %d not found: %w", queueID, errNoBurnDisc)
	}
	for _, d := range q.Discs {
		if d.ChunkID == chunkID {
			return q, d, nil
		}
	}
	return nil, nil, fmt.Errorf("no disc of package %d in %q: %w", chunkID, q.Name, errNoBurnDisc)
}

func (a *App) claimQueue(q *BurnQueue) (func(), error) {
	return a.Store.claimWork(fmt.Sprintf("burn-queue:%d", q.ID), fmt.Sprintf("%q is already busy with a disc; wait for it to finish", q.Name))
}

// BurnDiscAgain puts a disc that was not read back, or not read whole, in line for a
// new blank, for one that never reads. Its copy stays until another reads good.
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
	if c := a.Store.Chunk(chunkID); c != nil && c.Spanned {
		return refusalSpannedBurn(c.Name)
	}
	if err := a.Store.setUnreadToBurnAgain(d); err != nil {
		return err
	}
	a.Store.Log("burnqueue", fmt.Sprintf("%s: a disc not read back was set to burn again", q.Name))
	return nil
}

// CheckBurnDisc reads a disc that was burned and not read back, and counts it when
// all of it matches. A volume given here is the one the disc is recorded on, a new
// one made only if the disc reads good.
// confirmed is set when the person said to go on with a drive that cannot be told.
func (a *App) CheckBurnDisc(queueID, chunkID int, bv BurnVolume, progress func(float64, string), confirmed ...bool) (map[string]any, error) {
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
	c := a.Store.Chunk(chunkID)
	if c == nil {
		return nil, fmt.Errorf("package %d not found", chunkID)
	}
	// A disc burned with no verify folder is done, and its copy was never read.
	unchecked := false
	if d.Status == "DONE" {
		cp, ok := a.Store.burnCopy(c, d.BurnedAt)
		unchecked = ok && cp.VerifyOK == nil
	}
	if d.Status != discUnread && !legacy && !unchecked && !readFailed(d) {
		return nil, fmt.Errorf("this disc is not waiting to be read")
	}
	releasePackage, err := a.Store.claimWork(packageWorkKey(c.ID), fmt.Sprintf("package %s is being built, written or burned; wait for that job to finish", c.Name))
	if err != nil {
		return nil, err
	}
	defer releasePackage()

	var vals CopyValues
	var mine func(string) bool
	prior := priorBuild{NotAPlace: true}
	var givenUp []time.Time
	on := 0     // the volume the burn's copy is on
	if legacy { // an earlier version kept no ID: any this catalog does not know
		vals = unidentifiedValues(c)
		mine = func(id string) bool { return !a.Store.copyIDKnown(id) }
	} else {
		cp, ok := a.Store.burnCopy(c, d.BurnedAt)
		if !ok {
			return nil, fmt.Errorf("the record of this burn is no longer current, so the disc cannot be matched to it. Verify it from the package, or burn it again")
		}
		at := CopyAt{Path: mount, Serial: driveSerialAt(mount), Partition: partitionIDAt(mount)}
		if err := a.Store.burnCheckRefusal(c, d.BurnedAt, at); err != nil {
			return nil, err
		}
		on = cp.VolumeID
		vals = c.valuesOf(&cp)
		mine = func(id string) bool { return id == cp.CopyID }
		link := a.burnWaits.link(cp.CopyID)
		givenUp = link.givenUp
		// The disc written over may since have been read somewhere: then it was not.
		if link.onDisc != "" && !a.Store.checkedSince(c, link.onDisc, *d.BurnedAt) {
			prior.CopyID = link.onDisc
		}
	}
	w, end := a.beginBurnWait(q.ID)
	defer end()
	started := a.checkSeq.Add(1)             // before anything is read
	where, lookup := locateBurnFolder(mount) // likewise: the drive may not answer after
	l, _ := a.waitForDisc(c, vals, mount, mine, burnCheckWaitFor, w, progress)
	end()

	if l.found == discNotRead {
		msg := fmt.Sprintf("This disc has not been read back: %s. It does not count as a copy until it is. Put the disc of %s in the drive, close the tray and check again.", l.why, c.Name)
		if d.Status == discUnread { // any other keeps what it says, which lets it be checked
			a.Store.setBurnDisc(d, discUnread, msg)
		}
		return nil, errors.New(msg)
	}
	// The drive rules of a burn hold here too (drive_match.go).
	discVol := a.burnDiscVolume(bv, on)
	unconfirmed, derr := a.assessDrive(discVol, readDrive(driveFolder(mount)), append(a.sourceFolders(c.CollectionID), c.SrcRoot))
	if derr != nil {
		derr = a.discNotCounted(discVol, mount)
	} else if unconfirmed && l.found == discGood && !(len(confirmed) > 0 && confirmed[0]) {
		derr = unconfirmedRefusal(discVol.Label)
	}
	if derr != nil {
		if d.Status == discUnread {
			a.Store.setBurnDisc(d, discUnread, derr.Error())
		}
		return nil, derr
	}
	prior.DriveUnconfirmed = unconfirmed
	note := "burn verify: check this disc"
	if n := l.repair.note(); n != "" {
		note += " · " + n
	}
	if legacy && l.found == discRepairLost {
		return nil, errors.New(burnRepairLostText(l.repair))
	}
	if legacy && l.found == discReadError {
		return nil, errors.New(burnReadErrorText)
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
		prior.refused = func() bool { return a.burnWaits.overlapsRead(where, lookup, started) }
		a.Store.recordWrittenCopy(c, on, mount, true, false, l.id, prior)
		if !a.Store.copyIDKnown(l.id) {
			return nil, errors.New("This disc does not count yet: " + burnOverlapText + ".")
		}
		a.Store.retireFailedBurnCopy(c, unreg, mount)
		a.Store.mu.Lock()
		for i := range c.Copies {
			if c.Copies[i].CopyID == l.id && c.Copies[i].WrittenAt != nil {
				at := *c.Copies[i].WrittenAt
				d.BurnedAt = &at
			}
		}
		a.Store.mu.Unlock()
	} else {
		overlapped := func(cp *Copy) bool { return a.burnWaits.overlaps(c.ID, cp, true, started) }
		if !a.Store.settleBurnCopy(c, d.BurnedAt, l.found, volID, unreg, mount, prior, overlapped) {
			if volID > 0 {
				a.Store.moveBurnCopy(c, d.BurnedAt, volID)
			}
			return nil, errors.New("This disc does not count yet: " + burnOverlapText + ".")
		}
		if l.found == discGood {
			a.Store.retireGivenUp(c, givenUp)
		}
	}
	a.refreshChunkStatus(c)
	a.Store.UpdateChunk(c)

	switch l.found {
	case discWrong, discReadError:
		msg := burnWrongText(l, vals.PayloadHash)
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

// discNotCounted says why a disc read in the verify folder does not count: the folder
// is not the disc's.
func (a *App) discNotCounted(v *Volume, mount string) error {
	r := readDrive(driveFolder(mount))
	where := "on the system disk or a source disk"
	if _, other := judgeDrive(a.Store.Volumes(), v, r); other != nil {
		where = "on the drive of " + other.Label
	} else if drivesApart(v) && compareDrive(v, r) == driveDiffers {
		where = "not on the drive of " + v.Label
	}
	return &driveRefusal{code: "wrong_drive", err: fmt.Errorf("this disc does not count yet: the burn verify folder %s is %s. Set the burn verify folder to your disc drive in Settings, then check this disc again", mount, where)}
}

// checkDiscDrive is asked before Check this disc starts: a folder that holds files on
// another drive is refused, and a drive that cannot be told is asked about once. An
// empty folder, or one on the system disk, may be where the disc mounts: the check
// judges it once the disc is read.
func (a *App) checkDiscDrive(queueID, chunkID int, bv BurnVolume, confirmed bool) error {
	cfg, err := a.LoadConfig()
	if err != nil {
		return err
	}
	mount := strings.TrimSpace(cfg.BurnVerifyMount)
	_, d, err := a.queuedDisc(queueID, chunkID)
	c := a.Store.Chunk(chunkID)
	if mount == "" || err != nil || c == nil {
		return nil // the check says what is wrong
	}
	on := 0
	if cp, ok := a.Store.burnCopy(c, d.BurnedAt); ok {
		on = cp.VolumeID
	}
	v := a.burnDiscVolume(bv, on)
	sources := append(a.sourceFolders(c.CollectionID), c.SrcRoot)
	r := readDrive(driveFolder(mount))
	unconfirmed, err := a.assessDrive(v, r, sources)
	switch {
	case err != nil && hasFiles(mount) && !onSystemOrSource(r, sources):
		return a.discNotCounted(v, mount)
	case err == nil && unconfirmed && !confirmed:
		return unconfirmedRefusal(v.Label)
	}
	return nil
}

// burnRepairLostText says a disc's data is right and its repair files are not.
func burnRepairLostText(r repairCheck) string {
	return fmt.Sprintf("the data on the disc matches and can be restored, but its repair files (par2) are %s. Damage to the disc could not be repaired later, so it does not count as a verified copy. Re-burn on a fresh blank.", r.problem())
}

// locateBurnFolder finds where a folder a disc is read from really is. A test seam.
var locateBurnFolder = locateForGate

// The rule for anything that reads a disc and may give credit: it takes a check
// number (App.checkSeq) before it reads, and the bars are asked under the store lock
// that gives the credit. While a burner runs, no good result counts for a copy it may
// be writing over, and a read that began before the burner ended never does.

// burnBar is what one burn's burner may have written over.
type burnBar struct {
	ended  int64             // the check number when the burner ended; the highest while it runs
	shows  bool              // a verify folder is set
	mount  gateFolder        // where it is; empty when it could not be located
	copies map[int]barTarget // by package
	failed map[string]bool   // copy IDs that an overlapping check found bad
}

// barTarget is one package's copies on the disc: by the ID it shows, and by the
// volume picked for the burn.
type barTarget struct {
	ids []string
	vol int
}

// bar puts up the bar of a burner that is about to run.
func (b *burnWaits) bar(holds burnHolds, mount string) *burnBar {
	x := &burnBar{ended: math.MaxInt64, copies: map[int]barTarget{}, failed: map[string]bool{}, shows: mount != ""}
	if x.shows {
		// A folder that cannot be located (an empty drive) is not guessed from its name:
		// a short name or a junction would not match it.
		if where, err := locateBurnFolder(mount); err == nil {
			x.mount = where
		}
	}
	for _, h := range holds {
		x.copies[h.ch.ID] = barTarget{h.ids, h.vol}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.bars = append(b.bars, x)
	return x
}

// ended gives a bar the number at which its burner ended.
func (b *burnWaits) ended(x *burnBar, at int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	x.ended = at
}

// drop takes down the bar of a burner that never started.
func (b *burnWaits) drop(x *burnBar) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.bars = slices.DeleteFunc(b.bars, func(o *burnBar) bool { return o == x })
}

// lift takes one package off a bar: its disc was read and found unchanged.
func (b *burnWaits) lift(x *burnBar, chunkID int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(x.copies, chunkID)
}

// overlaps is whether the check numbered started read this copy while a burner may
// have been writing over it. ok is what the check found; a bad result is kept in mind
// for the burn to make history of the copy. The caller holds the store's lock.
func (b *burnWaits) overlaps(chunkID int, cp *Copy, ok bool, started int64) (over bool) {
	if len(cp.Segments) > 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, x := range b.bars {
		t, on := x.copies[chunkID]
		if !on || !(cp.CopyID != "" && slices.Contains(t.ids, cp.CopyID) || t.vol > 0 && cp.VolumeID == t.vol) {
			continue
		}
		switch {
		case started < x.ended:
			over = true
			if !ok && cp.CopyID != "" {
				x.failed[cp.CopyID] = true
			}
		case !ok:
			delete(x.failed, cp.CopyID) // read again since, and still bad: its own medium
		}
	}
	return over
}

// overlapsFolder is whether the check numbered started read a folder a burner may
// have been writing over. A verify folder that could not be located may be any folder.
func (b *burnWaits) overlapsFolder(where gateFolder, started int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.ContainsFunc(b.bars, func(x *burnBar) bool {
		return started < x.ended && x.shows && (x.mount.canonical == "" || where.overlaps(x.mount))
	})
}

// overlapsRead is overlapsFolder for a folder that was looked up before it was read. One
// that could not be found may be any folder, the burner's included.
func (b *burnWaits) overlapsRead(where gateFolder, lookup error, started int64) bool {
	if lookup == nil {
		return b.overlapsFolder(where, started)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.ContainsFunc(b.bars, func(x *burnBar) bool { return started < x.ended && x.shows })
}

// spoiled is whether an overlapping check found this copy bad.
func (b *burnWaits) spoiled(x *burnBar, copyID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return x.failed[copyID]
}

// burnOverlapText says why a good read does not count.
const burnOverlapText = "a disc was being burned while this was read, so it may not be what was read. Verify it again"
