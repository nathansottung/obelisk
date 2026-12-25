package main

// burner.go — the optical burn queue.
//
// Optical burns can't stream through the RAM ring like tape/HDD: you feed
// one blank disc, click, wait, label it, repeat. So a burn is a persistent
// QUEUE of discs (one per chunk) that survives reboots — if the machine dies
// mid-burn, store open resets that disc to PENDING and the operator re-burns
// on a fresh blank. v1 advances only on an explicit "burn next" click; we do
// NOT try to auto-detect disc insertion.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type BurnDisc struct {
	ChunkID int    `json:"chunk_id"`
	Status  string `json:"status"` // PENDING BURNING VERIFYING UNREAD DONE FAILED (burn_disc.go)
	Detail  string `json:"detail"`
	// BurnedAt is when the burner finished writing this disc. It is set before the
	// disc is read back and kept when it reads wrong, so it does not say the disc is
	// good. An earlier version set it only on a disc that was done.
	BurnedAt *time.Time `json:"burned_at,omitempty"`
}

// burnAgainDetail marks a disc the person asked to burn again on a new blank.
const burnAgainDetail = "set to burn again"

type BurnQueue struct {
	ID        int         `json:"id"`
	Name      string      `json:"name"`
	MediaKind string      `json:"media_kind"`
	CreatedAt time.Time   `json:"created_at"`
	Discs     []*BurnDisc `json:"discs"`
}

// isOpen reports whether the queue still has work — any disc not yet DONE. A
// package split into parts is never burned, so its disc is not work.
// Chunks in open queues are excluded when gathering a new queue.
func (q *BurnQueue) isOpen(split map[int]bool) bool {
	for _, d := range q.Discs {
		if d.Status != "DONE" && !split[d.ChunkID] {
			return true
		}
	}
	return false
}

// ---- store persistence (catalog.json, same flat-file style) ------------

func (s *Store) AddBurnQueue(q BurnQueue) *BurnQueue {
	s.mu.Lock()
	defer s.mu.Unlock()
	nq := q
	nq.ID = s.next("burnqueue")
	nq.CreatedAt = time.Now().UTC()
	s.c.BurnQueues = append(s.c.BurnQueues, &nq)
	_ = s.save()
	return &nq
}

func (s *Store) BurnQueues() []*BurnQueue {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*BurnQueue{}, s.c.BurnQueues...)
}

func (s *Store) BurnQueue(id int) *BurnQueue {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.c.BurnQueues {
		if q.ID == id {
			return q
		}
	}
	return nil
}

func (s *Store) UpdateBurnQueue(q *BurnQueue) { s.mu.Lock(); defer s.mu.Unlock(); _ = s.save() }

// ChunksInOpenBurnQueues answers "which chunks are already queued for burning?"
func (s *Store) ChunksInOpenBurnQueues() map[int]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, split := map[int]bool{}, map[int]bool{}
	for _, c := range s.c.Chunks {
		if c.Spanned {
			split[c.ID] = true
		}
	}
	for _, q := range s.c.BurnQueues {
		if !q.isOpen(split) {
			continue
		}
		for _, d := range q.Discs {
			m[d.ChunkID] = true
		}
	}
	return m
}

// ---- queue operations --------------------------------------------------

// CreateBurnQueue gathers every burnable chunk of one media kind (STAGED,
// WRITTEN, or VERIFIED) not already sitting in an open queue, one disc each.
func (a *App) CreateBurnQueue(collectionID int, mediaKind, name string) (*BurnQueue, error) {
	mediaKind = strings.TrimSpace(mediaKind)
	if mediaKind == "" {
		return nil, fmt.Errorf("media_kind required")
	}
	inOpen := a.Store.ChunksInOpenBurnQueues()
	var discs []*BurnDisc
	var spanned []string
	for _, c := range a.Store.Chunks(collectionID) {
		if c.MediaKind != mediaKind || inOpen[c.ID] {
			continue
		}
		switch c.Status {
		case "STAGED", "WRITTEN", "VERIFIED":
			if c.Spanned { // a disc holds a whole package
				spanned = append(spanned, c.Name)
				continue
			}
			discs = append(discs, &BurnDisc{ChunkID: c.ID, Status: "PENDING"})
		}
	}
	if len(discs) == 0 && len(spanned) > 0 {
		return nil, refusalSpannedBurn(spanned...)
	}
	if len(discs) == 0 {
		return nil, fmt.Errorf("no burnable %s packages (STAGED/WRITTEN/VERIFIED, not already queued) found", mediaKind)
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("%s burn %s", mediaKind, time.Now().UTC().Format("2006-01-02"))
	}
	q := a.Store.AddBurnQueue(BurnQueue{Name: name, MediaKind: mediaKind, Discs: discs})
	a.Store.Log("burnqueue", fmt.Sprintf("%s: %d disc(s) of %s", q.Name, len(discs), mediaKind))
	return q, nil
}

// spannedLeftOut names the packages of a media kind that a new burn queue leaves out
// because they are split into parts.
func (a *App) spannedLeftOut(collectionID int, mediaKind string) []string {
	var names []string
	for _, c := range a.Store.Chunks(collectionID) {
		if c.Spanned && c.MediaKind == strings.TrimSpace(mediaKind) && (c.Status == "STAGED" || c.Status == "WRITTEN" || c.Status == "VERIFIED") {
			names = append(names, c.Name)
		}
	}
	return names
}

// moveManifestAside moves the plaintext manifest out of a folder being burned,
// never over a file already in the hold. A variable so a test can present a move
// that fails.
var moveManifestAside = renameNew

// moveManifestBack puts it back, never over a file. A variable for the same reason.
var moveManifestBack = renameNew

// BurnNext burns the first PENDING disc: shell out to the configured burn
// command (with {SRC}/{LABEL} substituted; see discLabel), then, with a verify folder, wait for
// the disc to be readable and hash the burned payload against the chunk's
// enc_hash before marking it DONE.
func (a *App) BurnNext(id int, progress func(float64, string)) (map[string]any, error) {
	return a.BurnNextOn(id, BurnVolume{}, progress)
}

// checkBurnVolume refuses a volume a disc cannot be recorded on.
func (a *App) checkBurnVolume(bv BurnVolume) error {
	if bv.ID > 0 {
		if v := a.Store.Volume(bv.ID); v == nil || v.Label == "(unregistered)" {
			return fmt.Errorf("volume %d not found", bv.ID)
		}
		if v := a.Store.Volume(bv.ID); v.Sealed {
			return fmt.Errorf("volume %q is SEALED (ready to store away) — unseal it first to write; unseal is audit-logged", v.Label)
		}
	}
	if bv.New != nil {
		if strings.TrimSpace(bv.New.Label) == "" {
			return fmt.Errorf("a new volume needs a label")
		}
		if a.Store.VolumeLabelTaken(bv.New.Label) {
			return fmt.Errorf("a volume named %q already exists: choose it from the list, or use another name", strings.TrimSpace(bv.New.Label))
		}
		if k, ok := validVolumeKind(nonEmpty(bv.New.Kind, "OPTICAL")); ok {
			bv.New.Kind = k
		} else {
			return fmt.Errorf("%q is not a kind of volume", bv.New.Kind)
		}
	}
	return nil
}

// BurnVolume is the volume the person gave the disc being burned: an existing one
// (ID), or a new one to make only once the disc is done (New). With neither, the
// disc is recorded on "(unregistered)" with every other such disc, and they count
// as one copy, because Obelisk cannot tell them apart.
type BurnVolume struct {
	ID  int
	New *Volume
}

// BurnNextOn is BurnNext with the volume the person gave the disc.
func (a *App) BurnNextOn(id int, bv BurnVolume, progress func(float64, string)) (map[string]any, error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	if strings.TrimSpace(cfg.BurnCommand) == "" {
		return nil, fmt.Errorf("burn_command is not configured (Settings)")
	}
	if err := a.checkBurnVolume(bv); err != nil {
		return nil, err
	}
	q := a.Store.BurnQueue(id)
	if q == nil {
		return nil, fmt.Errorf("burn queue %d not found", id)
	}
	// One burn per queue, so two requests cannot pick the same disc.
	releaseQueue, err := a.Store.claimWork(fmt.Sprintf("burn-queue:%d", id), fmt.Sprintf("%q is already burning a disc; wait for it to finish", q.Name))
	if err != nil {
		return nil, err
	}
	defer releaseQueue()
	var disc *BurnDisc
	for _, d := range q.Discs {
		if d.Status == "PENDING" {
			disc = d
			break
		}
	}
	if disc == nil {
		waiting := ""
		if slices.ContainsFunc(q.Discs, func(d *BurnDisc) bool { return d.Status == discUnread || readFailed(d) }) {
			waiting = ". A burned disc is still waiting to be read: check that disc; it needs no new blank"
		}
		return nil, fmt.Errorf("no PENDING discs left in %q%s", q.Name, waiting)
	}
	set := func(st, detail string) { a.Store.setBurnDisc(disc, st, detail) }
	if c := a.Store.Chunk(disc.ChunkID); c != nil && c.Spanned { // queued by an earlier version
		err := refusalSpannedBurn(c.Name)
		st := "FAILED"
		if disc.Detail == burnAgainDetail && disc.BurnedAt != nil {
			st = discUnread // the disc burned before can still be checked
		}
		set(st, "nothing was burned: "+err.Error())
		return nil, err
	}
	// A burn time from an earlier try at this disc says nothing about this one, except
	// which disc the person gave up.
	a.Store.mu.Lock()
	if disc.Detail == burnAgainDetail && disc.BurnedAt != nil {
		a.burnWaits.giveUp(q.ID, disc.ChunkID, *disc.BurnedAt)
	}
	disc.BurnedAt = nil
	a.Store.mu.Unlock()

	c := a.Store.Chunk(disc.ChunkID)
	if c == nil {
		set("FAILED", fmt.Sprintf("package %d not found in catalog", disc.ChunkID))
		return nil, errors.New(disc.Detail)
	}
	// A build of this package would clear the folder being burned.
	releasePackage, err := a.Store.claimWork(packageWorkKey(c.ID), fmt.Sprintf("package %s is already being built, written or burned; wait for that job to finish", c.Name))
	if err != nil {
		return nil, err
	}
	defer releasePackage()
	// The same gate as a write: the package's last build succeeded and its payload
	// and sidecars are in staging, unchanged.
	err = a.stagedEmptyRefusal(c)
	if err == nil {
		err = burnStagedCheck(c)
	}
	if err != nil {
		set("FAILED", err.Error())
		return nil, errors.New(disc.Detail)
	}
	repairSet := ""
	if needsRepairSet(c) { // staged before repair files were recorded
		made, err := a.makeRepairFiles(c, progress)
		if err != nil {
			set("FAILED", err.Error())
			return nil, errors.New(disc.Detail)
		}
		repairSet = repairSetMade(made)
	}
	if _, err := os.Stat(c.StagedDir); err != nil {
		set("FAILED", "staged folder is unreadable: "+c.StagedDir)
		return nil, errors.New(disc.Detail)
	}

	// The burn moves the private manifest out of the staged folder and back, and the
	// disc's ECC is written there: neither folder may become a source meanwhile.
	releaseStaging, err := a.Store.reserveOutputPaths(c.StagedDir, cfg.StagingDir)
	if err != nil {
		set("FAILED", err.Error())
		return nil, errors.New(disc.Detail)
	}
	defer releaseStaging()

	set("BURNING", "")
	progress(0.05, "burning "+c.Name)
	// The burn command copies the whole staged folder, so what must stay off the disc
	// is moved out of it during the burn, then restored. A disc already burned stays
	// good if the move back fails, so that is reported on the disc, and the next burn
	// of this package tries again.
	putBack, err := holdStagedOnlyFiles(c)
	if err != nil {
		set("FAILED", "nothing was burned: "+err.Error())
		return nil, errors.New(disc.Detail)
	}
	// Once the burner is done the staged folder goes back to how it was, before any
	// wait for the disc.
	ownID := func() string { return "" }
	restored, restoreNote := false, ""
	restore := func() {
		if restored {
			return
		}
		restored = true
		var notes []string
		if note := ownID(); note != "" {
			notes = append(notes, note)
		}
		if err := putBack(); err != nil {
			notes = append(notes, fmt.Sprintf("staged files of %s could not be put back in its folder: %v", c.Name, err))
		}
		if restoreNote = strings.Join(notes, "; "); restoreNote != "" {
			a.Store.Log("burn", restoreNote)
		}
	}
	defer func() {
		restore()
		if restoreNote != "" {
			note := restoreNote
			if disc.Detail != "" { // keep why the burn itself failed
				note = disc.Detail + "; " + note
			}
			set(disc.Status, note)
		}
	}()
	argv, err := burnArgv(cfg.BurnCommand, c.StagedDir, discLabel(c.Name))
	if err != nil {
		set("FAILED", "burn command refused: "+err.Error())
		return nil, err
	}
	// The disc gets its own copy ID, in the staged folder only while it burns.
	copyID, err := newCopyID()
	if err != nil {
		set("FAILED", "nothing was burned: "+err.Error())
		return nil, err
	}
	// COPY-ID.txt is a name Obelisk keeps for itself inside the staged package it
	// built; one an earlier burn left (a crash) is replaced.
	idPath := filepath.Join(c.StagedDir, copyIDFile)
	idTmp, err := writeStage(idPath, copyIDContent(copyID), 0o644)
	if err == nil {
		if err = renameReplacing(idTmp, idPath); err != nil {
			_ = removeStage(idTmp)
		}
	}
	if err != nil {
		set("FAILED", "nothing was burned: "+err.Error())
		return nil, err
	}
	if id, err := ownFileIdentity(idPath); err == nil {
		ownID = func() string { return removeBurnID(idPath, id) }
	}
	copyPath := strings.TrimSpace(cfg.BurnVerifyMount)
	if copyPath == "" {
		copyPath = "optical disc " + c.Name
	}
	// A disc is never read back from the system disk, a source disk or another
	// volume's drive: checked before the burn and again before it is recorded.
	discVol := a.burnDiscVolume(bv, 0)
	sources := append(a.sourceFolders(c.CollectionID), c.SrcRoot)
	discDrive := func(mount string) (bool, error) {
		if mount == "" {
			return false, nil
		}
		return a.assessDrive(discVol, readDrive(driveFolder(mount)), sources)
	}
	// A verify folder holding files on another volume's drive stops the burn before a
	// blank is used, also when no volume is named for the disc. An empty folder, or one
	// on the system disk, may be where the disc mounts: the check after the burn judges it.
	if mount := strings.TrimSpace(cfg.BurnVerifyMount); mount != "" && discVol.Label != "(unregistered)" {
		if files, err := os.ReadDir(mount); err == nil && len(files) > 0 {
			r := readDrive(driveFolder(mount))
			if _, other := judgeDrive(a.Store.Volumes(), discVol, r); other != nil && !onSystemOrSource(r, nil) {
				set("FAILED", fmt.Sprintf("nothing was burned: the burn verify folder %s is on the drive of %s. Change the burn verify folder in Settings to your disc drive, then burn again", mount, other.Label))
				return nil, errors.New(disc.Detail)
			}
		}
	}
	// The disc in the drive is about to be written over: the credit of the copies it
	// may hold is held back first (burn_hold.go).
	mount := strings.TrimSpace(cfg.BurnVerifyMount)
	heldAt := time.Now().UTC()
	holds, mayOverwrite, onDisc, herr := a.holdDiscCredit(c, bv.ID, mount)
	if herr != nil {
		set("FAILED", "nothing was burned: "+herr.Error())
		return nil, errors.New(disc.Detail)
	}
	prior := priorBuild{NotAPlace: true, CopyID: onDisc}
	var bar *burnBar
	spoiled := func(copyID string) bool { return a.burnWaits.spoiled(bar, copyID) }
	bar = a.barBurner(mayOverwrite, mount, heldAt)
	err = runBurnProgram(argv)
	ended := time.Now().UTC() // a medium checked from here on is not the one written over
	var ns *burnNotStarted
	if errors.As(err, &ns) {
		a.burnWaits.drop(bar)
	} else {
		a.burnWaits.ended(bar, a.checkSeq.Add(1))
	}
	if err != nil {
		if ns != nil { // the disc was not touched: the copies keep their credit
			holds.settle(nil)
			set("FAILED", "burn command failed: "+err.Error())
			return nil, err
		}
		set("FAILED", "burn command failed: "+err.Error()+a.afterFailure(bar, mayOverwrite, c, mount))
		return nil, err
	}

	restore()
	link := a.burnWaits.noteBurn(q.ID, c.ID, copyID, onDisc)

	// A verify folder that turns out not to be the disc's: nothing is recorded, and
	// nothing it shows says anything about the discs the burner may have written over.
	made := 0 // the volume made for this disc; it stays, whatever the disc comes to
	leftEmpty := func() string {
		if made == 0 {
			return ""
		}
		return fmt.Sprintf(" Volume %q holds nothing from this disc; choose it for the next disc.", strings.TrimSpace(bv.New.Label))
	}
	notRecorded := func() error {
		set("FAILED", a.burnedNotRecorded(discVol, mount)+a.afterFailure(bar, mayOverwrite, c, "")+leftEmpty())
		return errors.New(disc.Detail)
	}
	if hasFiles(mount) {
		if _, err := discDrive(mount); err != nil {
			return nil, notRecorded()
		}
	}

	// The disc is burned. It is recorded at once, unverified, on the volume the person
	// chose, so nothing is lost if it cannot be read yet or Obelisk is closed.
	unreg := a.Store.EnsureUnregistered().ID
	volID := unreg
	if bv.ID > 0 {
		volID = bv.ID
	}
	if err := a.Store.recordUnreadBurn(c, disc, volID, copyPath, copyID); err != nil {
		// Not a bad disc: it has not been read.
		set(discUnread, "The disc was burned, but the catalog could not record it, so it does not count as a copy: "+err.Error()+". Keep this disc, and check it once the catalog saves again.")
		return nil, errors.New(disc.Detail)
	}
	recorded := func() {
		a.refreshChunkStatus(c)
		a.Store.UpdateChunk(c)
	}
	recorded()

	// The volume named for this disc is made now, so it is kept if Obelisk is closed
	// while it waits. Obelisk never deletes it: by then it may have been edited, or
	// chosen for another disc.
	volumeNote := ""
	if bv.New != nil {
		nv := *bv.New
		nv.Notes = nonEmpty(nv.Notes, "a disc burned by Obelisk")
		if v, err := a.Store.AddVolumeNamed(nv); err != nil { // the name was taken meanwhile: the disc is still recorded
			volumeNote = fmt.Sprintf("The disc is recorded on (unregistered), because %v.", err)
		} else {
			made = v.ID
			a.Store.moveBurnCopy(c, disc.BurnedAt, made)
			_ = a.Store.SaveNow() // a save that fails leaves the disc recorded as it was
			recorded()
		}
	}
	verified, started := false, int64(0)
	if mount != "" {
		unreadText := func(why string) string {
			msg := fmt.Sprintf("The disc was burned but has not been read back: %s. It does not count as a copy until it is. Keep this disc: close the tray, then use Check this disc.", why)
			if made > 0 {
				msg += fmt.Sprintf(" It is recorded on the new volume %q, not verified.", strings.TrimSpace(bv.New.Label))
			} else if volumeNote != "" {
				msg += " " + volumeNote
			}
			for _, h := range holds {
				msg += " " + h.note(c)
			}
			return msg
		}
		// Said if Obelisk is closed while it waits.
		set("VERIFYING", "")
		w, end := a.beginBurnWait(q.ID)
		defer end()
		started = a.checkSeq.Add(1) // after this burn's own bar, before anything is read
		l, stopped := a.waitForDisc(c, c.valuesOf(&Copy{}), mount, func(id string) bool { return id == copyID }, burnDiscWaitFor, w, progress)
		end() // what follows cannot be stopped, so Stop says so
		if l.found != discNotRead {
			unconfirmed, err := discDrive(mount)
			if err != nil {
				a.Store.dropBurnCopy(c, disc)
				recorded()
				return nil, notRecorded()
			}
			prior.DriveUnconfirmed = unconfirmed
		}
		switch l.found {
		case discNotRead:
			why := l.why
			if stopped {
				why = "waiting for the disc was stopped"
			}
			set(discUnread, unreadText(why))
			a.Store.Log("burn", fmt.Sprintf("%s burned in %q, not read back yet", c.Name, q.Name))
			return nil, errors.New(disc.Detail)
		case discWrong, discReadError:
			a.Store.settleBurnCopy(c, disc.BurnedAt, l.found, 0, unreg, copyPath, prior, nil)
			recorded()
			empty := ""
			if l.found == discWrong { // one not read whole keeps its copy on the volume
				empty = leftEmpty()
			}
			set("FAILED", burnWrongText(l, c.EncHash)+a.afterFailure(bar, mayOverwrite, c, mount)+empty)
			why := "burn verify: hash mismatch"
			if l.found == discReadError {
				why = "burn verify: " + l.readErr
			}
			a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: false, Path: l.payload, Note: why})
			return nil, errors.New(disc.Detail)
		}
		note := "burn verify"
		if n := l.repair.note(); n != "" {
			note += ": " + n
		}
		a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: l.found == discGood, Path: l.payload, Note: note})
		if l.found == discRepairLost {
			gone := holds.retire(c, ended, spoiled) // the disc was burned and reads back: what it held is gone
			a.Store.settleBurnCopy(c, disc.BurnedAt, discRepairLost, 0, unreg, copyPath, prior, nil)
			recorded()
			set("FAILED", strings.TrimSpace(burnRepairLostText(l.repair)+" "+gone)+leftEmpty())
			if gone != "" {
				a.Store.Log("burn", gone)
			}
			return nil, errors.New(disc.Detail)
		}
		verified = true
	}

	// Optional disc-level ECC (dvdisaster). Only after a proven-readable disc — there
	// is no point protecting a disc we haven't verified. Fully non-fatal: a missing
	// tool, unknown device, or encode failure forfeits only the extra layer, never the
	// burn (par2 repair of the payload works regardless).
	if verified && cfg.burnEccOn() {
		if eccPath, err := a.generateDiscEcc(c, cfg, progress); err == nil && eccPath != "" && cfg.BurnEccCarry {
			a.carryEccToNextDisc(q, disc, c, eccPath)
		}
	}

	gone := ""
	if verified {
		overlapped := func(cp *Copy) bool { return a.burnWaits.overlaps(c.ID, cp, true, started) }
		if !a.Store.settleBurnCopy(c, disc.BurnedAt, discGood, made, unreg, copyPath, prior, overlapped) {
			if made > 0 {
				a.Store.moveBurnCopy(c, disc.BurnedAt, made)
			}
			msg := "This disc does not count yet: " + burnOverlapText + "."
			for _, h := range holds { // what the disc held before, as for any disc not read back
				msg += " " + h.note(c)
			}
			set(discUnread, msg)
			return nil, errors.New(disc.Detail)
		}
		a.Store.retireGivenUp(c, link.givenUp)
		gone = holds.retire(c, ended, spoiled) // the disc was read back as the new burn: what it held is gone
		volumeNote = strings.TrimSpace(volumeNote + " " + gone)
	} else {
		if made > 0 {
			a.Store.moveBurnCopy(c, disc.BurnedAt, made)
		}
		volumeNote = strings.TrimSpace(volumeNote + " " + burnUncheckedNote)
		if len(holds) > 0 {
			volumeNote += " " + holds.heldNotes(c)
		}
	}
	recorded()
	set("DONE", volumeNote)
	a.Store.Log("burn", fmt.Sprintf("%s burned in %q", c.Name, q.Name))
	if gone != "" {
		a.Store.Log("burn", gone)
	}
	progress(1.0, "done")
	return map[string]any{"queue": q.Name, "chunk": c.Name, "status": "DONE", "repair_set": repairSet, "volume_note": volumeNote}, nil
}

// removeBurnID takes the copy ID file out of staging again, trying for a moment if
// something holds it. A file that stays is said: the folder then carries the ID of
// the disc.
func removeBurnID(idPath string, id fileIdent) string {
	err := removeMadePath(idPath, id)
	for i := 0; err != nil && i < 4; i++ {
		sleepFn(500 * time.Millisecond)
		err = removeMadePath(idPath, id)
	}
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%s could not be removed from %s: %v. That folder now carries this disc's ID, so close what holds the file and delete that one file",
		copyIDFile, filepath.Dir(idPath), err)
}

// ResetBurnQueue returns every FAILED disc to PENDING for a retry.
func (a *App) ResetBurnQueue(id int) (int, error) {
	q := a.Store.BurnQueue(id)
	if q == nil {
		return 0, fmt.Errorf("burn queue %d not found", id)
	}
	n := 0
	for _, d := range q.Discs {
		// A disc that could not be read, or may only have been read too soon, is not
		// burned again unless that is asked for.
		if c := a.Store.Chunk(d.ChunkID); c != nil && c.Spanned {
			continue // it would only be refused again
		}
		if d.Status == "FAILED" && !readFailed(d) && !checkableFailure(d) {
			d.Status, d.Detail = "PENDING", "retry after reset"
			n++
		}
	}
	a.Store.UpdateBurnQueue(q)
	a.Store.Log("burnqueue", fmt.Sprintf("%s: reset %d failed disc(s) to PENDING", q.Name, n))
	return n, nil
}

// carryEccToNextDisc copies a freshly-generated .ecc into the NEXT pending disc's
// staged folder so it is burned onto the following disc in the set (a disc's ECC
// can never live on the disc it protects — it is computed only after that disc is
// done). Best-effort and non-fatal: if there is no next disc or its staged folder
// is gone, the .ecc simply stays in staging.
func (a *App) carryEccToNextDisc(q *BurnQueue, current *BurnDisc, c *Chunk, eccPath string) {
	var next *BurnDisc
	seen := false
	for _, d := range q.Discs {
		if d == current {
			seen = true
			continue
		}
		if seen && d.Status == "PENDING" {
			next = d
			break
		}
	}
	if next == nil {
		a.Store.Log("ecc", c.Name+": no next disc to carry ECC onto — kept in staging")
		return
	}
	nc := a.Store.Chunk(next.ChunkID)
	if nc == nil || nc.StagedDir == "" {
		a.Store.Log("ecc", c.Name+": next disc has no staged folder yet — ECC kept in staging")
		return
	}
	releaseNext, err := a.Store.reserveOutputPath(nc.StagedDir)
	if err != nil {
		a.Store.Log("ecc", fmt.Sprintf("%s: could not carry ECC onto %s (%v) — kept in staging", c.Name, nc.Name, err))
		return
	}
	defer releaseNext()
	dst := filepath.Join(nc.StagedDir, filepath.Base(eccPath))
	// The next package's staged folder is Obelisk's own build; an earlier carried
	// copy of this ECC there is replaced.
	if err := copyFileOver(eccPath, dst); err != nil {
		a.Store.Log("ecc", fmt.Sprintf("%s: could not carry ECC onto %s (%v) — kept in staging", c.Name, nc.Name, err))
		return
	}
	a.Store.Log("ecc", fmt.Sprintf("%s: ECC carried onto next disc %s (%s)", c.Name, nc.Name, dst))
}

// burnStagedCheck is the write gate a burn applies (chunkStagedForWrite). A
// variable so the burn-command tests, which stage no real package, can run.
var burnStagedCheck = chunkStagedForWrite

// burnDiscVolume is the volume a disc is judged against for the drive rules: the one
// given, else the one it is recorded on (on), else a disc of no volume.
func (a *App) burnDiscVolume(bv BurnVolume, on int) *Volume {
	if v := a.Store.Volume(bv.ID); bv.ID > 0 && v != nil {
		return v
	}
	if bv.New != nil {
		nv := *bv.New
		return &nv
	}
	if v := a.Store.Volume(on); v != nil && v.Label != "(unregistered)" {
		return v
	}
	return &Volume{Label: "the disc", Kind: "OPTICAL"}
}

// hasFiles is whether the folder can be listed and holds something.
func hasFiles(dir string) bool {
	if dir == "" {
		return false
	}
	es, err := os.ReadDir(dir)
	return err == nil && len(es) > 0
}

// notRecordedPrefix starts the detail of a disc that was burned and not recorded.
const notRecordedPrefix = "the disc was burned but not recorded"

// burnedNotRecorded says what happened when the disc was burned and the folder it was to
// be checked in turned out not to be the disc.
func (a *App) burnedNotRecorded(v *Volume, mount string) string {
	where := "on the system disk or a source disk"
	if _, other := judgeDrive(a.Store.Volumes(), v, readDrive(driveFolder(mount))); other != nil {
		where = "on the drive of " + other.Label
	}
	return fmt.Sprintf(notRecordedPrefix+" as a copy: the burn verify folder %s is %s. Set the burn verify folder to your disc drive in Settings, then burn the package again on a new disc", mount, where)
}
