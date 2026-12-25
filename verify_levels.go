package main

// verify_levels.go — tiered verification so huge mirror sets can be checked at
// practical cost without ever weakening what "verified" means.
//
// Exactly three levels:
//
//	A  Census  file exists + size matches catalog          seconds/TB   advisory only
//	B  Full    complete content hash equals catalog hash    full read    the ONLY level that satisfies COMPLETE
//	C  Sample  exists + size + hash of first & last 4 MiB   fast         advisory only
//
// Levels A and C are advisory: they record intact-so-far evidence but never flip
// a file to COMPLETE and never refresh the verify-due clock — only a level-B pass
// does. Package payload verification and write read-back are ALWAYS level B.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	VerifyA = "A" // census
	VerifyB = "B" // full
	VerifyC = "C" // sample

	sampleWindow = 4 << 20 // 4 MiB head + 4 MiB tail
)

// normLevel canonicalises a requested level; anything unrecognised is treated as
// B (full) so the strong default is never silently downgraded.
func normLevel(l string) string {
	switch strings.ToUpper(strings.TrimSpace(l)) {
	case "A":
		return VerifyA
	case "C":
		return VerifyC
	default:
		return VerifyB
	}
}

// levelName is the human word for a level (census / full / sample).
func levelName(l string) string {
	switch normLevel(l) {
	case VerifyA:
		return "census"
	case VerifyC:
		return "sample"
	default:
		return "full"
	}
}

// levelTag renders a level for a verify note, e.g. "B, full" / "C, sample".
func levelTag(l string) string { return normLevel(l) + ", " + levelName(l) }

// levelSatisfiesComplete reports whether a level counts toward protection — only B.
func levelSatisfiesComplete(l string) bool { return normLevel(l) == VerifyB }

// verifyLevelsMeta is the canonical table (kept in one place for the API + docs).
func verifyLevelsMeta() []map[string]any {
	return []map[string]any{
		{"level": "A", "name": "Census", "checks": "file exists + size matches catalog", "cost": "seconds/TB", "satisfies_complete": false},
		{"level": "B", "name": "Full", "checks": "complete content hash equals catalog hash", "cost": "full read", "satisfies_complete": true},
		{"level": "C", "name": "Sample", "checks": "exists + size + hash of first and last 4 MiB", "cost": "fast", "satisfies_complete": false},
	}
}

// sampleHashHex is the level-C fingerprint: SHA-256 over the file size plus its
// first and last 4 MiB. It deliberately never reads the middle — which is exactly
// why a mid-file corruption is invisible to level C. Small files (< one window)
// are hashed once, whole.
func sampleHashHex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return sampleHashOpen(f)
}

// sampleHashOpen is sampleHashHex over an already-open file — the one
// implementation, so the level-C fingerprint taken through an authorized
// destination handle (DestRoot.SampleHashRel) is the same fingerprint a later
// verify computes by pathname.
func sampleHashOpen(f *os.File) (string, error) {
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := st.Size()
	h := sha256.New()
	fmt.Fprintf(h, "%d\n", size) // size is part of the fingerprint
	head := sampleWindow
	if size < int64(head) {
		head = int(size)
	}
	buf := make([]byte, sampleWindow)
	if _, err := io.ReadFull(f, buf[:head]); err != nil && err != io.ErrUnexpectedEOF {
		return "", err
	}
	h.Write(buf[:head])
	if size > int64(sampleWindow) {
		if _, err := f.Seek(size-int64(sampleWindow), io.SeekStart); err != nil {
			return "", err
		}
		n, err := io.ReadFull(f, buf)
		if err != nil && err != io.ErrUnexpectedEOF {
			return "", err
		}
		h.Write(buf[:n])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// A file's check has three outcomes. A file that could not be read (locked by another
// program, an I/O error, the drive pulled) says nothing about its data, so it is
// neither good nor bad.
const (
	fileGood = iota
	fileBad
	fileUnread
)

// verifyFileState checks one plain file on a medium against its catalog record at the
// given level. wantSample may be empty for legacy records — level C then degrades to
// exists+size (best-effort, still advisory). err is the read error behind fileUnread.
func verifyFileState(path string, wantSize int64, wantHash, wantSample, level string) (int, string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return fileUnread, "missing/unreadable", err
	}
	if st.Size() != wantSize {
		return fileBad, fmt.Sprintf("size %d≠%d", st.Size(), wantSize), nil
	}
	switch normLevel(level) {
	case VerifyA:
		return fileGood, "exists · size ok", nil
	case VerifyC:
		if strings.TrimSpace(wantSample) == "" {
			return fileGood, "exists · size ok · no sample baseline", nil
		}
		s, err := sampleHashHex(path)
		if err != nil {
			return fileUnread, "sample read error", err
		}
		if s != wantSample {
			return fileBad, "sample (ends) mismatch", nil
		}
		return fileGood, "exists · size · ends ok", nil
	default: // B
		if strings.TrimSpace(wantHash) == "" {
			return fileBad, "no catalog hash to compare", nil
		}
		h, err := hashFileHex(path)
		if err != nil {
			return fileUnread, "read error", err
		}
		if h != wantHash {
			return fileBad, "content hash mismatch", nil
		}
		return fileGood, "full content ok", nil
	}
}

// mirrorCheck is the result of checking a mirror package's files in a folder.
type mirrorCheck struct {
	Checked    int
	Bad        int    // files whose data was wrong, gone from a readable folder, or unreadable by the drive
	ReadErrors int    // of Bad, the files the drive reported an error reading
	Unread     int    // files that could not be checked: neither good nor bad
	FirstBad   string // the first file counted in Bad
	SysErr     string // the system's text for the first error met
	Unreadable bool   // the folder could not be read, or holds nothing: nothing was checked
}

// OK is whether every file read matched. NotChecked is whether the check says nothing
// about the copy: its folder could not be read, or the only trouble was files that could
// not be checked.
func (m mirrorCheck) OK() bool         { return m.Bad == 0 && !m.NotChecked() }
func (m mirrorCheck) NotChecked() bool { return m.Unreadable || (m.Bad == 0 && m.Unread > 0) }

// checkMirror checks every file of a mirror package at (base + rel path) against the
// catalog at the given level. Each file's result is decided by decideCheck. A folder that
// cannot be read, or holds nothing, before the check or after it, says nothing.
func checkMirror(files []ChunkFileRef, base, level string) mirrorCheck {
	var m mirrorCheck
	if !rootAnswers(base) {
		m.Unreadable = true
		return m
	}
	retry := &driveRetry{}
	for _, ref := range files {
		p := filepath.Join(base, filepath.FromSlash(ref.RelPath))
		out := decideCheck(checkMeet{File: p, Root: base, GoneOK: true, Retry: retry, Read: func() (bool, error) {
			if e := faultFor(p); e != nil {
				return false, e
			}
			state, _, err := verifyFileState(p, ref.SizeBytes, ref.Hash, ref.SampleHash, level)
			return state == fileGood, err
		}})
		m.Checked++
		if out.SysErr != "" && m.SysErr == "" {
			m.SysErr = out.SysErr
		}
		switch {
		case out.Failed():
			m.Bad++
			if out.Reason == failReadError {
				m.ReadErrors++
			}
			if m.FirstBad == "" {
				m.FirstBad = ref.RelPath
			}
		case out.NotChecked():
			m.Unread++
		}
	}
	if !rootAnswers(base) { // pulled during the check: what was read says nothing
		m.Unreadable = true
	}
	return m
}

// VerifyMirrorVolume re-verifies the mirror package(s) with a current copy on a
// volume at the chosen level. B is full-content and the only level that can
// satisfy COMPLETE / refresh verify-due; A and C are advisory. mount overrides
// where the files are read from (else the recorded copy path).
func (a *App) VerifyMirrorVolume(volumeID int, mount, level string, progress func(float64, string)) (map[string]any, error) {
	level = normLevel(level)
	vol := a.Store.Volume(volumeID)
	if vol == nil {
		return nil, fmt.Errorf("volume %d not found", volumeID)
	}
	// The check is credited to this volume's copies only, so the drive the files are
	// read from, at the mount given or at the recorded folder, must not be another one
	// (the rules of drive_match.go).
	run := &driveRun{}
	wrongRead := func(folder string, r DriveRead) error {
		if !drivesApart(vol) || !r.known() {
			return nil
		}
		verdict, other := judgeDrive(a.Store.Volumes(), vol, r)
		if other != nil && verdict != driveSame {
			return fmt.Errorf("the drive at %s is %s, not %s", folder, other.Label, vol.Label)
		}
		if verdict == driveDiffers {
			return fmt.Errorf("the drive at %s is not %s (%s, recorded %s)", folder, vol.Label, driveWords(r.Serial, r.Part), driveWords(vol.Serial, vol.PartitionID))
		}
		return nil
	}
	otherDrive := func(folder string) (DriveRead, error) {
		r := run.read(driveFolder(folder))
		return r, wrongRead(folder, r)
	}
	if m := strings.TrimSpace(mount); m != "" {
		if _, err := otherDrive(m); err != nil {
			return nil, err
		}
	}
	type target struct {
		c    *Chunk
		base string
	}
	var targets []target
	leftOut := 0 // records of single folders, which a check at a mount does not read
	for _, c := range a.Store.Chunks(0) {
		if !c.Mirror {
			continue
		}
		// A record of one adopted folder is read at its folder, never at an
		// overriding mount (that is the drive's, or another folder's). The record an import
		// made of locations it did not credit has no folder of its own: the mount is its root.
		onVolume := false
		for _, cp := range c.Copies {
			if cp.VolumeID == volumeID && !cp.Superseded {
				onVolume = true
			}
		}
		if strings.TrimSpace(mount) != "" && c.MirrorRoot != "" && c.MirrorRoot != importedUnverifiedRoot {
			if onVolume {
				leftOut++
			}
			continue
		}
		for _, cp := range c.Copies {
			if cp.VolumeID == volumeID && !cp.Superseded {
				base := strings.TrimSpace(mount)
				if base == "" {
					base = cp.Path
				}
				targets = append(targets, target{c, base})
				break
			}
		}
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("no mirror packages with a current copy on %s", vol.Label)
	}
	results := make([]map[string]any, 0, len(targets))
	okAll := true
	unreadable := 0
	for ti, t := range targets {
		if progress != nil {
			progress(float64(ti)/float64(len(targets)), "verify "+t.c.Name)
		}
		listed, err := a.Store.ChunkFiles(t.c.ID)
		if err != nil {
			return nil, err
		}
		live, werr := otherDrive(t.base)
		if werr != nil {
			unreadable++
			results = append(results, map[string]any{"chunk": t.c.Name, "ok": false, "unreadable": true,
				"skipped": "Not checked: " + werr.Error(), "level": level, "path": t.base, "volume_id": volumeID})
			continue
		}
		m := checkMirror(listed, t.base, level)
		// Read outside what the job keeps: the drive may have been swapped since.
		later, same := readAgain(driveFolder(t.base), live)
		if same && !live.known() { // the first read said nothing: the later one may name another drive
			if werr = wrongRead(t.base, later); werr != nil {
				unreadable++
				results = append(results, map[string]any{"chunk": t.c.Name, "ok": false, "unreadable": true,
					"skipped": "Not checked: " + werr.Error(), "level": level, "path": t.base, "volume_id": volumeID})
				continue
			}
		}
		if !same {
			unreadable++
			results = append(results, map[string]any{"chunk": t.c.Name, "ok": false, "unreadable": true,
				"skipped": driveChangedSkip, "level": level, "path": t.base, "volume_id": volumeID})
			continue
		}
		if m.NotChecked() {
			// Nothing was read that says anything about the copy: nothing is recorded.
			unreadable++
			results = append(results, map[string]any{"chunk": t.c.Name, "ok": false, "unreadable": true, "skipped": couldNotRead,
				"error": m.SysErr, "level": level, "path": t.base, "volume_id": volumeID})
			continue
		}
		ok, checked, bad, firstBad := m.OK(), m.Checked, m.Bad, m.FirstBad
		if !ok {
			okAll = false
		}
		now := time.Now().UTC()
		note := fmt.Sprintf("mirror re-verify (%s): %d/%d ok", levelTag(level), checked-bad, checked)
		if !ok {
			note += " · first bad: " + firstBad
		}
		if m.ReadErrors > 0 {
			note += fmt.Sprintf(" · the drive reported an error reading %d file(s): %s", m.ReadErrors, m.SysErr)
		}
		a.creditCopyCheck(t.c, CopyAt{VolumeID: volumeID, Serial: live.Serial, Partition: live.Part}, ok, level, run)
		if ok && level == VerifyB {
			t.c.VerifiedAt = &now
		}
		// A check that changed a copy is always followed by its event, the package's status
		// and a save: a copy found damaged loses its credit at once.
		saveErr := a.recordCheck(t.c, VerifyEvent{At: now, OK: ok, Path: t.base, Note: note, Level: level, Advisory: !levelSatisfiesComplete(level)})
		row := map[string]any{"chunk": t.c.Name, "ok": ok, "level": level,
			"checked": checked, "bad": bad, "advisory": !levelSatisfiesComplete(level), "path": t.base, "volume_id": volumeID}
		if m.ReadErrors > 0 {
			row["read_error"], row["reason"] = m.SysErr, driveReadErrorText
		}
		noteNotSaved(row, saveErr)
		results = append(results, row)
	}
	// A full check or a failed one can change protection; refresh the dashboard tally.
	if level == VerifyB || !okAll {
		if _, err := a.Store.RecomputeProtection(nil); err != nil {
			log.Printf("refreshing the protection summary: %v", err) // a cached tally; the next refresh retries
		}
	}
	if progress != nil {
		progress(1.0, "done")
	}
	a.Store.Log("mirror-verify", fmt.Sprintf("%s: level %s over %d mirror(s), all_ok=%v", vol.Label, level, len(targets), okAll))
	out := map[string]any{"level": level, "advisory": !levelSatisfiesComplete(level), "all_ok": okAll && unreadable == 0, "unreadable": unreadable, "results": results}
	if leftOut > 0 {
		out["left_out"] = leftOut
		out["left_out_note"] = fmt.Sprintf("%d mirror record(s) of single folders on this volume were not checked: they are read at their own folders, not at this mount.", leftOut)
	}
	return out, nil
}
