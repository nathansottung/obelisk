package main

// mirror_failed.go — "back up changes" onto a drive whose mirror failed its check. Every
// file on the mirror's record is read in the run's folder. One that is right is not
// copied again; one that is not is named and left there. The mirror counts again only
// when every file on its record is right and the drive confirmed that it is stored.

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

// copyFailed is whether a copy is known bad: its last check failed, or its package did.
func copyFailed(c *Chunk, cp Copy) bool {
	return c.Status == "FAILED" || (cp.VerifyOK != nil && !*cp.VerifyOK)
}

// failedMirror is what a run read of a mirror that failed its check; empty if none did.
type failedMirror struct {
	owed map[int]bool // files on its record not yet known to be right and stored
	skip map[int]bool // files the run does not copy: right already, or named in left
	left []string     // what differs from the record or cannot be read
}

// readFailedMirror reads the archive's mirror on the volume in dest, if it failed its
// check, at both paths a run may have given each file: plain, and below its folder's label.
func (a *App) readFailedMirror(dest *DestRoot, collectionID, volumeID int, folderPath map[int]string, flushed map[string]bool, res *BackupChangesResult, progress func(float64, string)) (failedMirror, error) {
	m := failedMirror{owed: map[int]bool{}, skip: map[int]bool{}}
	c := a.mirrorChunkOn(collectionID, volumeID)
	if c == nil || !slices.ContainsFunc(c.Copies, func(cp Copy) bool {
		return cp.VolumeID == volumeID && !cp.Superseded && copyFailed(c, cp)
	}) {
		return m, nil
	}
	every := map[int]bool{}
	for id := range folderPath {
		every[id] = true
	}
	labels := mirrorFolderLabels(every, folderPath)
	listed, err := a.Store.ChunkFiles(c.ID)
	for i, r := range listed {
		progress(0.01, fmt.Sprintf("reading the mirror on the drive %d/%d — %s", i+1, len(listed), r.RelPath))
		m.owed[r.FileID] = true
		at, now := []string{r.RelPath}, ""
		if f, ferr := a.Store.FileByID(r.FileID); ferr == nil && f != nil {
			at, now = append(at, labels[f.FolderID]+"/"+r.RelPath), f.Hash
		}
		held, wrong := "", []string{}
		for _, rel := range at {
			h, herr := dest.HashRel(rel)
			if herr == nil && h == r.Hash {
				held = rel
				break
			}
			// A file that is as the archive has it now is the run's to credit.
			if !errors.Is(herr, fs.ErrNotExist) && (herr != nil || h != now) {
				wrong = append(wrong, rel)
			}
		}
		if held == "" {
			m.left, m.skip[r.FileID] = append(m.left, wrong...), len(wrong) > 0
		} else if now == r.Hash { // otherwise the run copies the newer version, as usual
			m.skip[r.FileID] = true
			if ferr := dest.flushPresent(held, flushed, false); ferr != nil {
				a.Store.Log("incremental", fmt.Sprintf("%s: right, but the drive did not confirm that it is stored: %v", held, ferr))
				res.Failed++
				continue
			}
			delete(m.owed, r.FileID)
		}
	}
	return m, err
}

// mirrorMessage says what a run onto a mirror did, and one next step when something is
// left. clash is how many files share a path with another file of the same run.
func (a *App) mirrorMessage(dest *DestRoot, vol *Volume, m failedMirror, clash int, res *BackupChangesResult) (string, error) {
	msg := fmt.Sprintf("Backed up %d file(s) to %s.", res.Files, vol.Label)
	say := func(n int, text string, names []string) {
		if n > 0 {
			msg += fmt.Sprintf(" Warning: %d file(s) "+text, n, strings.Join(names[:min(3, len(names))], ", "))
		}
	}
	say(len(m.left), "there differ from the record or cannot be read, and were left as they are: %s.", m.left)
	say(len(res.Collisions), "were not copied, because another file has the same path: %s.", res.Collisions)
	say(res.Failed, "could not be copied or confirmed; the log says why.%s", nil)
	say(len(m.owed), "on this mirror's record are not known to be right, so it does not count as a copy.%s", nil)
	claimed, err := a.hashesOnVolume(vol.ID, true)
	owned, unread := false, false // what is at the paths named
	for _, rel := range slices.Concat(m.left, res.Collisions) {
		h, herr := dest.HashRel(rel)
		owned, unread = owned || herr == nil && claimed[h], unread || herr != nil
	}
	switch {
	case clash > 0:
		msg += " Rename one of the files that share a path, scan the archive, then run Back up changes again. It may take a second run."
	case owned:
		msg += " A backup on this drive has some of these on its record, so leave them there. Use Mirror backup to put this archive in a new folder on this drive."
	case len(m.left) == 0 && len(res.Collisions) > 0 && !unread:
		msg += " Mirror this archive to the same folder: that keeps the file that is there as an earlier version and copies the new one."
	case len(m.left)+len(res.Collisions) > 0:
		msg += " Look at each of these, move it out of this folder, then run Back up changes again."
	case len(m.owed) > 0:
		msg += " Check that the source and the drive are connected, then use Mirror backup to mirror the whole archive to this folder."
	case res.Failed > 0:
		msg += " Check that the source and the drive are connected, then run Back up changes again. A file deleted from the source cannot be copied."
	}
	return msg, err
}
