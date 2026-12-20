package main

// mirror_settle.go — what a "Back up changes" run may say about the mirror already on
// the drive. A mirror's record has one verified state for all its files, at one folder.
// A run adds to that state only what it knows:
//
//   - the record counts at this folder: the new files join it, as long as the run did
//     not find one of its files unreadable or different;
//   - the record does not count, or its folder is gone (a changed drive letter, say):
//     the run reads every file in it here, and it counts here only when all are right;
//   - the record is of another folder that is still there: it is left alone, and this
//     folder gets a record of its own.
//
// A file that differs from the record is named and left where it is. Nothing here
// writes to the drive.

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
)

// refState is what reading a recorded file on the drive found.
type refState int

const (
	refMissing refState = iota
	refHeld             // its recorded content is there
	refDiffers
	refUnreadable
)

type refFound struct {
	state refState
	rel   string // where on the destination
}

// mirrorOnDrive is the mirror record a run into one folder works from.
type mirrorOnDrive struct {
	a        *App
	dest     *DestRoot
	vol      *Volume
	archID   int
	c        *Chunk // nil when the archive has no mirror record on the volume
	refs     map[int]ChunkFileRef
	counts   bool // c has a copy that counts on the volume
	here     bool // c is recorded at this folder
	other    bool // c is of another folder, which is still there
	labels   map[int]string
	found    map[int]refFound
	labelled bool // the run put a file below its folder's label
	read     bool // every file in c was looked for here
	// wrongDrive says why the drive read is known not to be the volume, or is "".
	wrongDrive string
}

// countsHere is whether the run may add to the record without reading what it holds.
func (m *mirrorOnDrive) countsHere() bool { return m.c != nil && m.here && m.counts }

// openMirror finds the record and, unless it counts at this folder, reads every file
// in it there.
func (a *App) openMirror(dest *DestRoot, collectionID int, vol *Volume, destDir string, tell func(i, n int, rel string)) (*mirrorOnDrive, error) {
	m := &mirrorOnDrive{a: a, dest: dest, vol: vol, archID: collectionID, refs: map[int]ChunkFileRef{}, found: map[int]refFound{}}
	folders := map[int]string{}
	every := map[int]bool{}
	for _, f := range a.Store.FoldersOf(collectionID) {
		folders[f.ID], every[f.ID] = f.Path, true
	}
	m.labels = mirrorFolderLabels(every, folders)

	copyPath := func(c *Chunk) (path string, here bool) {
		for _, cp := range c.Copies {
			if cp.VolumeID == vol.ID && !cp.Superseded {
				if path = cp.Path; normPath(path) == normPath(destDir) {
					return path, true
				}
			}
		}
		return path, false
	}
	m.c = a.mirrorChunkOn(collectionID, vol.ID)
	at := ""
	if m.c != nil {
		at, m.here = copyPath(m.c)
	}
	if !m.here {
		if own := a.mirrorChunkAt(collectionID, vol.ID, destDir); own != nil {
			m.c = own
			at, m.here = copyPath(own)
		}
	}
	if m.c == nil {
		return m, nil
	}
	m.counts = m.c.countsOn(vol.ID)
	listed, err := a.Store.ChunkFiles(m.c.ID)
	if err != nil {
		return nil, err
	}
	for _, r := range listed {
		m.refs[r.FileID] = r
	}
	if m.countsHere() {
		return m, nil
	}
	if !m.here && stillThere(at, dest.Canonical()) {
		m.other = true
		return m, nil
	}
	// The partition decides when it is known: an enclosure can report its own serial.
	same, known := partitionCompare(partitionIDAt(dest.Canonical()), vol.PartitionID)
	if serial := driveSerialAt(dest.Canonical()); !known && serial != "" && vol.Serial != "" {
		same, known = strings.EqualFold(serial, vol.Serial), true
	}
	if known && !same {
		m.wrongDrive = fmt.Sprintf(" Warning: the drive at %s is not %s, by its partition or serial number, so nothing on it was counted as a copy. Plug in %s, or choose the volume this drive is.", destDir, vol.Label, vol.Label)
	}
	held, there := 0, 0
	for i, r := range listed {
		if tell != nil {
			tell(i+1, len(listed), r.RelPath)
		}
		got := m.look(r).state
		if got == refHeld {
			held++
		}
		if got != refMissing {
			there++
		}
	}
	// A folder it was not recorded at, without most of its files, is not that mirror.
	if !m.here && (held == 0 || there*2 <= len(listed)) {
		m.other, m.found = true, map[int]refFound{}
	}
	m.read = !m.other
	return m, nil
}

// stillThere is whether path is a folder that is there now, on the drive dest is on as
// far as can be told. A drive letter can have passed to another drive.
func stillThere(path, dest string) bool {
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		return false
	}
	same, known := partitionCompare(partitionIDAt(path), partitionIDAt(dest))
	return same || !known
}

// look reads a recorded file on the drive. The record holds its path in the archive; a
// run over several folders put it below its folder's label.
func (m *mirrorOnDrive) look(r ChunkFileRef) refFound {
	if got, ok := m.found[r.FileID]; ok {
		return got
	}
	got := refFound{rel: r.RelPath}
	try := func(rel string, strict bool) {
		if got.state == refHeld {
			return
		}
		h, err := m.dest.HashRel(rel)
		switch {
		case err == nil && r.Hash != "" && strings.EqualFold(h, r.Hash):
			got = refFound{refHeld, rel}
		case !strict || errors.Is(err, fs.ErrNotExist):
		case err != nil:
			if fi, serr := m.dest.Stat(rel); serr == nil && fi.IsDir() {
				got = refFound{refDiffers, rel}
			} else if serr == nil {
				got = refFound{refUnreadable, rel}
			}
		case got.state == refMissing:
			got = refFound{refDiffers, rel}
		}
	}
	try(r.RelPath, true)
	if got.state != refHeld {
		if f, err := m.a.Store.FileByID(r.FileID); err == nil && f != nil && m.labels[f.FolderID] != "" {
			label := m.labels[f.FolderID]
			try(label+"/"+r.RelPath, true)
			// A run over fewer folders may have used the plain name.
			if plain := strings.TrimSuffix(label, fmt.Sprintf("-%d", f.FolderID)); plain != label {
				try(plain+"/"+r.RelPath, false)
			}
		}
	}
	m.found[r.FileID] = got
	return got
}

// leaveOut is files without those just read here and found right. atRoot is the files
// to put back at their plain path: the rest of the mirror is there, although this run
// covers several folders.
func (m *mirrorOnDrive) leaveOut(files []*File) (out []*File, atRoot map[int]bool) {
	atRoot = map[int]bool{}
	if !m.read {
		return files, atRoot
	}
	paths, root, labelled := map[string]int{}, 0, 0
	for _, r := range m.refs {
		paths[r.RelPath]++
		if got := m.found[r.FileID]; got.state == refHeld {
			if got.rel == r.RelPath {
				root++
			} else {
				labelled++
			}
		}
	}
	for _, f := range files {
		r, ok := m.refs[f.ID]
		if ok && f.Hash != "" && r.Hash == f.Hash {
			if m.found[f.ID].state == refHeld {
				continue
			}
			atRoot[f.ID] = root > 0 && labelled == 0 && r.RelPath == f.RelPath && paths[r.RelPath] == 1
		}
		out = append(out, f)
	}
	return out, atRoot
}

// mergeMirrorRefs records the files a run put on the volume (deltaRefs), and settles
// what the run learned of the files already in the record.
func (m *mirrorOnDrive) mergeMirrorRefs(destDir string, deltaRefs []ChunkFileRef, res *BackupChangesResult) error {
	a, vol := m.a, m.vol
	if m.wrongDrive != "" {
		return nil
	}
	if m.c == nil || m.other {
		if len(deltaRefs) == 0 {
			return nil
		}
		root := ""
		if m.other {
			root = destDir // the record of one folder, as adopting a folder makes
		}
		_, err := a.upsertMirrorChunkAt(m.archID, vol, root, destDir, deltaRefs, "mirror", nil)
		return err
	}

	added := map[int]bool{}
	merged := map[int]ChunkFileRef{}
	for id, r := range m.refs {
		merged[id] = r
	}
	atLabels := m.labelled
	for _, r := range deltaRefs {
		merged[r.FileID], added[r.FileID] = r, true
	}
	var gone []int
	held, unread := 0, 0
	for id, got := range m.found {
		if added[id] {
			continue
		}
		switch got.state {
		case refHeld:
			held++
			atLabels = atLabels || got.rel != m.refs[id].RelPath
		case refDiffers:
			res.Differs = append(res.Differs, got.rel)
		case refUnreadable:
			unread++
			if !slices.Contains(res.Unreadable, got.rel) {
				res.Unreadable = append(res.Unreadable, got.rel)
			}
		default:
			gone = append(gone, id)
		}
	}
	sort.Strings(res.Differs)
	if m.read {
		res.Read = held
	}
	if len(deltaRefs) == 0 && len(m.found) == 0 {
		return nil
	}

	credit := m.countsHere() && len(res.Differs) == 0 && unread == 0
	if m.read && len(res.Differs) == 0 && unread == 0 && held+len(deltaRefs) > 0 {
		// What is not on the drive, and was not copied, leaves its record.
		for _, id := range gone {
			delete(merged, id)
		}
		res.Dropped = len(gone)
		// Re-verify looks for each file without its folder's label and would fail such
		// a mirror again, so a failed one does not get its credit back here.
		res.LabelsOnly = atLabels && !m.counts
		credit = !res.LabelsOnly
	}

	c, now, ok := m.c, time.Now().UTC(), true
	refs := make([]ChunkFileRef, 0, len(merged))
	var sum int64
	for _, r := range merged {
		refs = append(refs, r)
		sum += r.SizeBytes
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].RelPath < refs[j].RelPath })
	c.FileCount, c.EncBytes, c.DataBytes = len(refs), sum, sum
	if credit {
		c.WrittenDest, c.VerifiedAt, c.VerifyOK, c.Status = destDir, &now, &ok, StatusAdoptedVerified
	}
	if err := a.Store.SetChunkLists(c, refs, nil); err != nil {
		return err
	}
	switch {
	case credit:
		a.Store.RecordCopy(c, vol.ID, destDir, true)
		a.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: true, Path: destDir, Note: "incremental mirror backup"})
	case len(res.Differs) > 0 && m.counts:
		// A file it counted is not what was recorded: the credit goes at once.
		a.Store.CreditCopyCheck(c, CopyAt{VolumeID: vol.ID}, false, VerifyB)
		a.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: false, Path: destDir, Note: "incremental mirror backup: differs from the record: " + firstNames(res.Differs)})
		a.refreshChunkStatus(c)
		if _, err := a.Store.RecomputeProtection(nil); err != nil {
			log.Printf("refreshing the protection summary: %v", err) // a cached tally; the next refresh retries
		}
	}
	a.Store.UpdateChunk(c)
	return nil
}

// anotherBackups is how many of the paths hold content that some copy on the volume
// has on record, so belongs to another file or another archive's backup.
func (m *mirrorOnDrive) anotherBackups(rels []string) (n int, err error) {
	if len(rels) == 0 {
		return 0, nil
	}
	onVol, err := m.a.hashesOnVolume(m.vol.ID)
	if err != nil {
		return 0, err
	}
	for _, rel := range rels {
		if h, err := m.dest.HashRel(rel); err == nil {
			if _, known := onVol[h]; known {
				n++
			}
		}
	}
	return n, nil
}

// mirrorMessage is what a mirror run needs the user to know beyond its counts, or "".
func (r *BackupChangesResult) mirrorMessage(label string) string {
	var b strings.Builder
	say := func(n int, format string, args ...any) {
		if n > 0 {
			fmt.Fprintf(&b, " "+format, append([]any{n}, args...)...)
		}
	}
	say(r.Read+r.Identical, "%d file(s) were already on the drive. Obelisk read them, and they match.")
	say(r.Changed, "Warning: %d file(s) changed in the source after the last scan. The drive has them as they are now. Scan the archive, and check that you meant to change them.")
	const still = " Obelisk left them there, and this mirror does not count as a copy."
	if r.known > 0 {
		say(len(r.Differs), "Warning: %d file(s) on %s differ from this backup's record (%s), and %d of them belong to another backup."+still+" Back up this archive to another folder on this drive.", label, firstNames(r.Differs), r.known)
	} else {
		say(len(r.Differs), "Warning: %d file(s) on %s differ from the record (%s). They are damaged or were edited; Obelisk cannot tell which."+still+" Look at each one, move it out of this folder, then run Back up changes again.", label, firstNames(r.Differs))
	}
	say(len(r.Collisions), "Warning: %d file(s) were not backed up, because a different file has the same path on the drive (%s). Obelisk left it there. Back up to another folder on this drive.", firstNames(r.Collisions))
	say(len(r.Unreadable), "Warning: the drive could not read %d file(s) already on it (%s), so Obelisk left them there. The drive may be failing. Back up to another drive.", firstNames(r.Unreadable))
	say(r.Failed-r.unreadFailed, "Warning: %d file(s) could not be copied. Check that the source is connected and the files are still in it.")
	say(r.Dropped, "Warning: %d file(s) on record are no longer on the drive, and this run did not copy them. Obelisk took them off this mirror's record. Those still in the source are planned again by a run for the whole archive.")
	if r.LabelsOnly {
		b.WriteString(" Every file on record is there and right, but this mirror still shows its failed check and does not count as a copy. Re-verify cannot yet check a mirror of more than one folder, and would fail it again.")
	}
	b.WriteString(r.wrongDrive)
	b.WriteString(uncheckedNote(r.Unchecked))
	if b.Len() == 0 {
		return ""
	}
	return fmt.Sprintf("Backed up %d file(s) to %s.", r.Files, label) + b.String()
}

// firstNames is up to three of names, for a message.
func firstNames(names []string) string {
	if len(names) > 3 {
		return strings.Join(names[:3], ", ") + ", …"
	}
	return strings.Join(names, ", ")
}
