package main

// damaged_check.go: what a check says about a damaged copy (what par2 reported, and one
// next step), which copy a check belongs to, what counts as a copy that could not be
// read, and what a restore that had to repair a copy records.

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Repair states: what par2 reported about a damaged copy. Claim no more.
const (
	repairYes     = "repairable"     // par2 says its repair files can repair it
	repairNo      = "not_repairable" // par2 says they cannot
	repairWhole   = "other_build"    // par2 finds the file whole: it is not this build's data
	repairUnknown = "unknown"        // par2 did not say
)

// repairVerdict is par2's word on a payload that did not match the catalog.
type repairVerdict struct {
	State string
	Why   string // for repairUnknown: why par2 did not say
}

// par2Verdict asks par2 once about the payload that was read (it only reads). Its exit
// code is the whole answer: 1 repairable, 2 not, 0 the file is whole against its own set.
func (a *App) par2Verdict(payload string) repairVerdict {
	set := payload + ".par2"
	if _, err := os.Stat(set); err != nil {
		return repairVerdict{State: repairUnknown, Why: "there are no par2 files beside it"}
	}
	bin, err := a.tool("par2")
	if err != nil {
		return repairVerdict{State: repairUnknown, Why: "par2 is not available"}
	}
	err = helperCommand(bin, "verify", set).Run()
	if err == nil {
		return repairVerdict{State: repairWhole}
	}
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 1:
			return repairVerdict{State: repairYes}
		case 2:
			return repairVerdict{State: repairNo}
		}
	}
	return repairVerdict{State: repairUnknown, Why: "par2 gave no clear answer"}
}

// verdictOfProof is the verdict of an adopted copy's own check, which looked at its par2
// set already.
func verdictOfProof(p adoptProof) repairVerdict {
	switch {
	case p.Repairable:
		return repairVerdict{State: repairYes}
	case strings.Contains(p.Reason, "cannot repair"):
		return repairVerdict{State: repairNo}
	}
	return repairVerdict{State: repairUnknown, Why: "its par2 set could not be used to tell"}
}

// damageLine is the sentence for a damaged copy. It states only what par2 reported.
func damageLine(v repairVerdict) string {
	switch v.State {
	case repairYes:
		return "Damaged, but par2 says its repair files can repair it."
	case repairNo:
		return "Damaged, and par2 says its repair files cannot repair it."
	case repairWhole:
		return "Does not match the catalog, but par2 finds this file whole. It may be another build."
	}
	why := v.Why
	if why == "" {
		why = "par2 did not say"
	}
	return "Damaged. Obelisk could not tell whether it can be repaired: " + why + "."
}

// damageNextStep is the one thing to do that works in Obelisk today. Obelisk never
// repairs a copy on a drive in place: a restore repairs a working copy and leaves the
// drive as it is. folder is the one to pick as the source.
func (a *App) damageNextStep(c *Chunk, v repairVerdict, folder string) string {
	again := "To make a whole copy again, restore the files and back them up as a new package."
	if a.stagedPayloadPresent(c) {
		again = "To make this copy whole again, use Re-write this copy."
	}
	if v.State == repairYes {
		return "To get your files back now, use Restore package on the Packages page and choose the folder " + folder +
			" as the source. Restore repairs the data with par2 as it goes and leaves this copy as it is. " + again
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

// addDamageResult adds to a check's result what par2 reported about a damaged copy and
// the one next step. verdict is par2's answer, already asked once; an adopted copy's own
// check gives the verdict and the step itself. It adds nothing for a copy that matched.
func (a *App) addDamageResult(res map[string]any, c *Chunk, payload string, damaged bool, rv repairVerdict, proof adoptProof) {
	if !damaged {
		return
	}
	next := proof.Next
	if proof.State == adoptDamaged {
		rv = verdictOfProof(proof)
	}
	if next == "" || proof.State != adoptDamaged {
		next = a.damageNextStep(c, rv, filepath.Dir(payload))
	}
	res["repair_state"] = rv.State
	res["damage"] = damageLine(rv)
	res["next_step"] = next
}

// ---- which copy a check belongs to ----

// copyRef names a copy as exactly as the catalog can: its volume and copy ID.
type copyRef struct {
	VolumeID int
	CopyID   string
}

// creditedBy runs a check's credit and returns which copies it recorded a result on.
func creditedBy(c *Chunk, credit func()) []copyRef {
	before := make([]*time.Time, len(c.Copies))
	for i := range c.Copies {
		before[i] = c.Copies[i].LastCheckAt
	}
	credit()
	var who []copyRef
	for i := range c.Copies {
		if i < len(before) && c.Copies[i].LastCheckAt != before[i] && !c.Copies[i].Superseded {
			who = append(who, copyRef{c.Copies[i].VolumeID, c.Copies[i].CopyID})
		}
	}
	return who
}

// addCopyRef names the one copy a check was recorded on in its result row, so a later
// reader of the row can tell which copy it was.
func addCopyRef(row map[string]any, who []copyRef) {
	if len(who) != 1 {
		return
	}
	row["volume_id"] = who[0].VolumeID
	if who[0].CopyID != "" {
		row["copy_id"] = who[0].CopyID
	}
}

// ---- a copy that could not be read ----

// folderReadable says whether a folder can be listed now.
func folderReadable(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.ReadDir(dir)
	return err == nil
}

// readFailure says what a failed read of a file means. A file that is gone while its
// folder and its drive can still be read is a copy that lost it: a failure. Anything
// else (the drive pulled, the folder gone, the file locked by another program, an I/O
// error) is a copy that could not be read, which says nothing of its data.
func readFailure(err error, file, root string) (gone bool) {
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	return folderReadable(filepath.Dir(file)) && folderReadable(root)
}

const couldNotRead = "could not be read, so not checked"

// ---- a restore that had to repair what it read ----

// restoreReadOf names the copy a restore is about to read, taken before any copy is
// made, so what is recorded after is recorded on that copy whatever is mounted there
// by then.
func (a *App) restoreReadOf(c *Chunk, sourceDir, enc string) CopyAt {
	at := CopyAt{Path: filepath.Dir(enc), Serial: driveSerialAt(sourceDir), Partition: partitionIDAt(sourceDir), Note: restoreNoteHash(filepath.Dir(enc))}
	a.identifyRead(c, &at)
	return at
}

// recordRestoreDamage records on the copy a restore read that its data was damaged:
// par2 repaired it (repairable), or said it cannot (not). It never fails the restore.
func (a *App) recordRestoreDamage(c *Chunk, at CopyAt, enc string, repairable bool) {
	release, err := a.Store.shareWork(packageWorkKey(c.ID), packageBeingBuilt(c))
	if err != nil {
		log.Printf("restore of %s: the package is busy, recording what the restore found goes on: %v", c.Name, err)
	} else {
		defer release()
	}
	credited, _ := a.creditPackageCheck(c, at, false, repairable)
	note := "restore: the data on this copy was damaged"
	if repairable {
		note += " and par2 repaired it · repairable with the par2 set on the medium"
	}
	a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: false, Path: enc, Note: note, Advisory: credited == 0})
	a.refreshChunkStatus(c)
	a.Store.UpdateChunk(c)
}

// payloadGone handles a check of a folder that can be read but no longer holds the
// package's payload: the copy there lost it, which is a failed check. It returns nil
// when no copy is recorded at that folder (a wrong folder says nothing of any copy), and
// then the caller reports the payload as not found.
func (a *App) payloadGone(c *Chunk, base string) map[string]any {
	folder := filepath.Join(base, c.Name)
	if st, err := os.Stat(folder); err != nil || !st.IsDir() {
		folder = base
	}
	if !folderReadable(folder) {
		return nil
	}
	at := CopyAt{Path: folder, Serial: driveSerialAt(base), Partition: partitionIDAt(base)}
	a.identifyRead(c, &at)
	var credited int
	var why string
	who := creditedBy(c, func() { credited, why = a.creditPackageCheck(c, at, false, false) })
	if credited == 0 {
		return nil
	}
	a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: false, Path: folder,
		Note: "media verify: the payload file is gone from this copy's folder"})
	a.refreshChunkStatus(c)
	a.Store.UpdateChunk(c)
	res := map[string]any{"chunk": c.Name, "path": folder, "verify_ok": false, "repairable": false, "credited": credited, "not_credited": why,
		"reason": "The payload file is gone from this copy's folder, though the folder can be read.", "status": c.Status, "verified_copies": c.VerifiedCopyCount()}
	addCopyRef(res, who)
	return res
}
