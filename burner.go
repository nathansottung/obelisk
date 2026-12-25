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
	"strings"
	"time"
)

type BurnDisc struct {
	ChunkID  int        `json:"chunk_id"`
	Status   string     `json:"status"` // PENDING BURNING VERIFYING DONE FAILED
	Detail   string     `json:"detail"`
	BurnedAt *time.Time `json:"burned_at,omitempty"`
}

type BurnQueue struct {
	ID        int         `json:"id"`
	Name      string      `json:"name"`
	MediaKind string      `json:"media_kind"`
	CreatedAt time.Time   `json:"created_at"`
	Discs     []*BurnDisc `json:"discs"`
}

// isOpen reports whether the queue still has work — any disc not yet DONE.
// Chunks in open queues are excluded when gathering a new queue.
func (q *BurnQueue) isOpen() bool {
	for _, d := range q.Discs {
		if d.Status != "DONE" {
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
	m := map[int]bool{}
	for _, q := range s.c.BurnQueues {
		if !q.isOpen() {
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
	for _, c := range a.Store.Chunks(collectionID) {
		if c.MediaKind != mediaKind || inOpen[c.ID] {
			continue
		}
		switch c.Status {
		case "STAGED", "WRITTEN", "VERIFIED":
			discs = append(discs, &BurnDisc{ChunkID: c.ID, Status: "PENDING"})
		}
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

// moveManifestAside moves the plaintext manifest out of a folder being burned,
// never over a file already in the hold. A variable so a test can present a move
// that fails.
var moveManifestAside = renameNew

// moveManifestBack puts it back, never over a file. A variable for the same reason.
var moveManifestBack = renameNew

// BurnNext burns the first PENDING disc: shell out to the configured burn
// command (with {SRC}/{LABEL} substituted), then optionally hash-verify the
// burned payload against the chunk's enc_hash before marking DONE.
func (a *App) BurnNext(id int, progress func(float64, string)) (map[string]any, error) {
	return a.BurnNextOn(id, BurnVolume{}, progress)
}

// BurnVolume is the volume the person gave the disc being burned: an existing one
// (ID), or a new one to make only once the burn is done (New). With neither, the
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
	if bv.ID > 0 {
		if v := a.Store.Volume(bv.ID); v == nil || v.Label == "(unregistered)" {
			return nil, fmt.Errorf("volume %d not found", bv.ID)
		}
		if v := a.Store.Volume(bv.ID); v.Sealed {
			return nil, fmt.Errorf("volume %q is SEALED (ready to store away) — unseal it first to write; unseal is audit-logged", v.Label)
		}
	}
	if bv.New != nil {
		if strings.TrimSpace(bv.New.Label) == "" {
			return nil, fmt.Errorf("a new volume needs a label")
		}
		if a.Store.VolumeLabelTaken(bv.New.Label) {
			return nil, fmt.Errorf("a volume named %q already exists: choose it from the list, or use another name", strings.TrimSpace(bv.New.Label))
		}
		if k, ok := validVolumeKind(nonEmpty(bv.New.Kind, "OPTICAL")); ok {
			bv.New.Kind = k
		} else {
			return nil, fmt.Errorf("%q is not a kind of volume", bv.New.Kind)
		}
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
		return nil, fmt.Errorf("no PENDING discs left in %q", q.Name)
	}
	set := func(st, detail string) {
		disc.Status, disc.Detail = st, storedErrorText(detail)
		a.Store.UpdateBurnQueue(q)
	}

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
	defer func() {
		if err := putBack(); err != nil {
			note := fmt.Sprintf("staged files of %s could not be put back in its folder: %v", c.Name, err)
			a.Store.Log("burn", note)
			if disc.Detail != "" { // keep why the burn itself failed
				note = disc.Detail + "; " + note
			}
			set(disc.Status, note)
		}
	}()
	argv, err := burnArgv(cfg.BurnCommand, c.StagedDir, c.Name)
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
		defer func() { _ = removeMadePath(idPath, id) }()
	}
	copyPath := strings.TrimSpace(cfg.BurnVerifyMount)
	if copyPath == "" {
		copyPath = "optical disc " + c.Name
	}
	// A disc is never read back from the system disk, a source disk or another
	// volume's drive: checked before the burn and again before it is recorded.
	discVol := &Volume{Label: "the disc", Kind: "OPTICAL"}
	if v := a.Store.Volume(bv.ID); bv.ID > 0 && v != nil {
		discVol = v
	} else if bv.New != nil {
		nv := *bv.New
		discVol = &nv
	}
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
	holds, onDisc, herr := a.holdDiscCredit(c, bv.ID, mount)
	if herr != nil {
		set("FAILED", "nothing was burned: "+herr.Error())
		return nil, errors.New(disc.Detail)
	}
	prior := priorBuild{NotAPlace: true, CopyID: onDisc}
	if err := runBurnProgram(argv); err != nil {
		var ns *burnNotStarted
		if errors.As(err, &ns) { // the disc was not touched: the copies keep their credit
			holds.settle(nil)
			set("FAILED", "burn command failed: "+err.Error())
			return nil, err
		}
		set("FAILED", "burn command failed: "+err.Error()+a.afterFailure(holds, c, mount))
		return nil, err
	}

	// A disc is recorded on "(unregistered)" with every other such disc, and they
	// count as one copy, unless the person gave it a volume. That volume is used (or
	// made) only when the burn is done, so a failed burn leaves nothing behind.
	// recordBurnCopy records the burn result on the disc's copy and re-derives the
	// package status. A bad burn fails the DISC (a coaster — re-burn), and marks
	// only THIS copy failed; it never marks the package FAILED while staging or
	// another verified copy survives.
	repairLost := false // the disc's data read back right and its repair files did not
	madeVolume, volumeNote := 0, ""
	recordBurnCopy := func(ok, done bool) {
		volID := a.Store.EnsureUnregistered().ID
		switch {
		case done && bv.ID > 0:
			volID = bv.ID
		case done && bv.New != nil:
			if madeVolume == 0 {
				nv := *bv.New
				nv.Notes = nonEmpty(nv.Notes, "a disc burned by Obelisk")
				if v, err := a.Store.AddVolumeNamed(nv); err == nil {
					madeVolume = v.ID
				} else { // the name was taken meanwhile: the good burn is still recorded
					volumeNote = fmt.Sprintf("The disc is recorded on (unregistered), because %v.", err)
				}
			}
			if madeVolume != 0 {
				volID = madeVolume
			}
		}
		a.Store.recordWrittenCopy(c, volID, copyPath, ok, repairLost, copyID, prior)
		a.refreshChunkStatus(c)
		a.Store.UpdateChunk(c)
	}

	verified := false
	if mount != "" {
		set("VERIFYING", "")
		progress(0.7, "verify "+c.Name)
		payload := findPayload(mount, c)
		if payload == "" {
			set("FAILED", fmt.Sprintf("burned disc unreadable: no payload (%s, flat or in a %s/ folder) found (is the disc mounted at %s?)",
				strings.Join(payloadNameCandidates(c), " or "), c.Name, mount)+a.afterFailure(holds, c, mount))
			a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: false, Path: mount, Note: "burn verify: unreadable"})
			recordBurnCopy(false, false)
			return nil, errors.New(disc.Detail)
		}
		h, err := hashFileHex(payload)
		if err != nil {
			set("FAILED", "cannot hash burned payload: "+err.Error()+a.afterFailure(holds, c, mount))
			a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: false, Path: payload, Note: "burn verify: " + err.Error()})
			recordBurnCopy(false, false)
			return nil, err
		}
		if h != c.EncHash {
			set("FAILED", fmt.Sprintf("verify mismatch — disc=%s expected=%s (bad burn; re-burn on a fresh blank)", h, c.EncHash)+a.afterFailure(holds, c, mount))
			a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: false, Path: payload, Note: "burn verify: hash mismatch"})
			recordBurnCopy(false, false)
			return nil, errors.New(disc.Detail)
		}
		if id, _ := copyIDAt(c, filepath.Dir(payload)); id != copyID {
			set("FAILED", "the disc read back is not the one just burned: its copy ID differs"+a.afterFailure(holds, c, mount))
			a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: false, Path: payload, Note: "burn verify: another disc's copy ID"})
			recordBurnCopy(false, false)
			return nil, errors.New(disc.Detail)
		}
		note := "burn verify"
		repair := checkRepairFiles(c, c.Sidecars, payload)
		if n := repair.note(); n != "" {
			note += ": " + n
		}
		a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: !repair.lost(), Path: payload, Note: note})
		if repair.lost() {
			repairLost = true
			gone := holds.retire(c) // the disc was burned and reads back: what it held is gone
			set("FAILED", strings.TrimSpace(fmt.Sprintf("the data on the disc matches and can be restored, but its repair files (par2) are %s. Damage to the disc could not be repaired later, so it does not count as a verified copy. Re-burn on a fresh blank. ", repair.problem())+gone))
			if gone != "" {
				a.Store.Log("burn", gone)
			}
			recordBurnCopy(true, false)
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

	unconfirmed, err := discDrive(mount)
	if err != nil {
		set("FAILED", a.burnedNotRecorded(discVol, mount)+a.afterFailure(holds, c, mount))
		return nil, errors.New(disc.Detail)
	}
	prior.DriveUnconfirmed = unconfirmed
	now := time.Now().UTC()
	disc.BurnedAt = &now
	// verify_ok reflects whether a mount read-back actually happened.
	recordBurnCopy(verified, true)
	gone := ""
	if verified {
		gone = holds.retire(c) // the disc was read back as the new burn: what it held is gone
		volumeNote = strings.TrimSpace(volumeNote + " " + gone)
	} else {
		volumeNote = strings.TrimSpace(volumeNote + " This burn was not read back, so it is not counted. Set the verify folder in Settings and burn it again.")
		if len(holds) > 0 {
			volumeNote += " " + holds.heldNotes(c)
		}
	}
	set("DONE", volumeNote)
	a.Store.Log("burn", fmt.Sprintf("%s burned in %q", c.Name, q.Name))
	if gone != "" {
		a.Store.Log("burn", gone)
	}
	progress(1.0, "done")
	return map[string]any{"queue": q.Name, "chunk": c.Name, "status": "DONE", "repair_set": repairSet, "volume_note": volumeNote}, nil
}

// ResetBurnQueue returns every FAILED disc to PENDING for a retry.
func (a *App) ResetBurnQueue(id int) (int, error) {
	q := a.Store.BurnQueue(id)
	if q == nil {
		return 0, fmt.Errorf("burn queue %d not found", id)
	}
	n := 0
	for _, d := range q.Discs {
		if d.Status == "FAILED" {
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

// burnedNotRecorded says what happened when the disc was burned and the folder it was to
// be checked in turned out not to be the disc.
func (a *App) burnedNotRecorded(v *Volume, mount string) string {
	where := "on the system disk or a source disk"
	if _, other := judgeDrive(a.Store.Volumes(), v, readDrive(driveFolder(mount))); other != nil {
		where = "on the drive of " + other.Label
	}
	return fmt.Sprintf("the disc was burned but not recorded as a copy: the burn verify folder %s is %s. Set the burn verify folder to your disc drive in Settings, then burn the package again on a new disc", mount, where)
}
