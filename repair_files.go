package main

// repair_files.go — the repair files (par2 set) of a package and of each copy.
//
// A build records the name and hash of every repair file it made in the same map as
// the package's other sidecars (Chunk.Sidecars), and each copy keeps that map as it
// was written (Copy.Sidecars). A write needs them in staging unchanged, and a full
// check reads them back from the medium.
//
// A copy whose payload is right but whose repair files are missing or damaged can be
// restored today and cannot be repaired later. It earns no credit, and is told apart
// from a copy whose data is bad (Copy.repairFilesLost).
//
// A copy with no record of its repair files was written before they were recorded, or
// adopted. It keeps its credit, with a warning, and nothing is judged. Adoption records
// none: a hash taken that day would not show that they were whole.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// What a check found of a copy's repair files.
const (
	repairOK         = "ok"         // all there and unchanged
	repairNone       = "none"       // the package was built with no repair files
	repairUnrecorded = "unrecorded" // the catalog has no record of them
	repairMissing    = "missing"
	repairDamaged    = "damaged"
	repairUnread     = "unreadable" // recorded files that could not be read now
)

// repairCheck is the result of checking the repair files beside a payload.
type repairCheck struct {
	State   string
	Missing []string
	Damaged []string
	Unread  []string // there, but they could not be read now
}

// lost is whether the copy could not be repaired later.
func (r repairCheck) lost() bool {
	return r.State == repairMissing || r.State == repairDamaged || r.State == repairUnread
}

// isRepairFile is whether a package's file is one of its par2 set.
func isRepairFile(name string) bool { return strings.HasSuffix(name, ".par2") }

// repairRecord is the repair files in a recorded sidecar map.
func repairRecord(sidecars map[string]string) map[string]string {
	out := map[string]string{}
	for name, h := range sidecars {
		if isRepairFile(name) {
			out[name] = h
		}
	}
	return out
}

// withoutRepairFiles is the manifest and RESTORE.txt in a recorded sidecar map. They
// are each build's own, so they also say which build a folder holds.
func withoutRepairFiles(sidecars map[string]string) map[string]string {
	out := map[string]string{}
	for name, h := range sidecars {
		if !isRepairFile(name) {
			out[name] = h
		}
	}
	return out
}

// withRepairRecord is a recorded sidecar map with its repair files replaced.
func withRepairRecord(sidecars, record map[string]string) map[string]string {
	out := withoutRepairFiles(sidecars)
	for name, h := range record {
		out[name] = h
	}
	return out
}

func sidecarNames(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// repairFilesBeside is the names of the repair files beside a payload in dir:
// <payload>.par2 and <payload>.vol*.par2.
func repairFilesBeside(dir, payload string) []string {
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && (n == payload+".par2" || strings.HasPrefix(n, payload+".vol") && isRepairFile(n)) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// hashRepairFiles is the name and hash of each repair file a build just made. With
// repair files switched off nothing is recorded, so nothing is asked of a copy.
func hashRepairFiles(c *Chunk, dir string) (map[string]string, error) {
	if c.Par2 <= 0 {
		return nil, nil
	}
	return hashRepairSet(payloadName(c), dir)
}

// hashRepairSet is the name and hash of each file of the set par2 just made in dir.
func hashRepairSet(payload, dir string) (map[string]string, error) {
	names := repairFilesBeside(dir, payload)
	if len(names) < 2 || names[0] != payload+".par2" { // an index, then repair blocks
		return nil, fmt.Errorf("par2 reported success but did not make a whole set for %s", payload)
	}
	out := map[string]string{}
	for _, n := range names {
		h, err := hashFileHex(filepath.Join(dir, n))
		if err != nil {
			return nil, err
		}
		out[n] = h
	}
	return out, nil
}

// mayHaveRepairFiles is whether a copy of the package should have repair files, as far
// as is known. An adopted package with no manifest does not say.
func mayHaveRepairFiles(c *Chunk) bool {
	return !c.Mirror && (c.Par2 > 0 || c.Adopted && c.TarHash == "")
}

// checkRecordedRepairFiles compares the repair files in dir with their record. A file
// that could not be read is neither whole nor shown to be damaged.
func checkRecordedRepairFiles(recorded map[string]string, dir string) repairCheck {
	r := repairCheck{State: repairOK}
	for _, name := range sidecarNames(recorded) {
		h, err := hashFileHex(filepath.Join(dir, name))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			r.Missing = append(r.Missing, name)
		case err != nil:
			r.Unread = append(r.Unread, name)
		case !strings.EqualFold(h, recorded[name]):
			r.Damaged = append(r.Damaged, name)
		}
	}
	switch {
	case len(r.Missing) > 0:
		r.State = repairMissing
	case len(r.Damaged) > 0:
		r.State = repairDamaged
	case len(r.Unread) > 0:
		r.State = repairUnread
	}
	return r
}

// checkRepairFiles checks the repair files beside a payload whose own bytes were just
// found right. It only reads.
func checkRepairFiles(c *Chunk, sidecars map[string]string, payload string) repairCheck {
	dir, base := filepath.Dir(payload), filepath.Base(payload)
	if recorded := repairRecord(sidecars); len(recorded) > 0 {
		// A plain payload under its older name (legacyPayloadName) has a set made for
		// that name, which the record does not describe.
		described := len(repairFilesBeside(dir, base)) == 0
		for n := range recorded {
			described = described || strings.HasPrefix(n, base+".")
		}
		if described {
			return checkRecordedRepairFiles(recorded, dir)
		}
	}
	if mayHaveRepairFiles(c) {
		return repairCheck{State: repairUnrecorded}
	}
	return repairCheck{State: repairNone}
}

// unreadOnly is repair files that could not be read, with none shown to be missing or
// damaged: they may read another time.
func (r repairCheck) unreadOnly() bool {
	return r.lost() && len(r.Missing) == 0 && len(r.Damaged) == 0
}

// problem is what is wrong with the files, in words.
func (r repairCheck) problem() string {
	var parts []string
	if len(r.Missing) > 0 {
		parts = append(parts, "missing: "+joinCap(r.Missing, 3))
	}
	if len(r.Damaged) > 0 {
		parts = append(parts, "damaged: "+joinCap(r.Damaged, 3))
	}
	if len(r.Unread) > 0 {
		parts = append(parts, "not readable just now: "+joinCap(r.Unread, 3))
	}
	return strings.Join(parts, "; ")
}

// note is the line for a package's verify history, or "" when there is nothing to say.
func (r repairCheck) note() string {
	switch {
	case r.lost():
		return "the data matched, but repair files (par2) are " + r.problem() + "; not counted as a verified copy"
	case r.State == repairUnrecorded:
		return "Warning: the catalog has no record of the repair files (par2), so they were not checked"
	}
	return ""
}

// message is the same for the user: what happened, what it means, what to do next
// (next, from repairNextStep). credited says whether the read was of a copy on record.
func (r repairCheck) message(c *Chunk, credited bool, next string) string {
	switch {
	case r.lost() && c.Spanned:
		return fmt.Sprintf("The rejoined data of %s matches, so it can be restored. Repair files (par2) in this folder are %s, so this check changed no copy's record. Copy them here again from the set's last tape and verify again. If they are bad on the tape, %s", c.Name, r.problem(), next)
	case r.lost() && !credited:
		return fmt.Sprintf("The data of %s read here matches and can be restored today, but its repair files (par2) are %s, so it does not count as a verified copy. No copy on record was read here, so the catalog did not change.", c.Name, r.problem())
	case r.State == repairUnread:
		return fmt.Sprintf("The data on this copy of %s matches and can be restored today, but its repair files (par2) are %s, so it does not count as a verified copy for now. Close any program that has them open and verify again. If it says the same, %s", c.Name, r.problem(), next)
	case r.lost():
		return fmt.Sprintf("The data on this copy of %s matches and can be restored today, but its repair files (par2) are %s. Damage to it could not be repaired later, so it does not count as a verified copy. To get a whole copy, %s", c.Name, r.problem(), next)
	case r.State == repairUnrecorded && credited:
		m := fmt.Sprintf("The data on this copy of %s matches, and it still counts as a copy. Warning: the catalog has no record of its repair files (par2), so they were not checked, and damage to it may not be repairable.", c.Name)
		switch {
		case c.Par2 > 0 && next != "":
			return m + " To make a copy that has them on record, " + next
		case c.Par2 > 0:
			return m
		case !c.Adopted:
			// Obelisk made this package, so it knows it was made without them.
			return m + " This package was made without repair files (par2 is 0%), so a new copy would not have them either."
		default:
			// An adopted package does not record its percentage; its set may be beside it.
			// A write from staging cannot give it repair files, so the step is a new package.
			return m + " Obelisk does not know whether this package has repair files. Restore it to a folder and back those files up as a new package."
		}
	}
	return ""
}

// addRepairResult puts what the check found of the repair files in a verify result.
// payloadOK says whether the data itself matched, and sideErr what is wrong with the
// manifest or RESTORE.txt, which fails the copy. What was read may be no copy on record
// (the staging folder, say), and then nothing is said of a copy that counts.
func (a *App) addRepairResult(res map[string]any, r repairCheck, c *Chunk, payloadOK bool, credited int, sideErr error) {
	res["payload_ok"] = payloadOK
	if r.State == "" {
		return // the data did not match, so the repair files were not checked
	}
	res["repair_files"] = r.State
	if sideErr != nil { // not a copy that counts, nor one that only lost its repair files
		if r.lost() {
			res["message"] = fmt.Sprintf("This copy of %s failed its check: %v, and repair files (par2) are %s. It does not count as a verified copy. To get a whole copy, %s", c.Name, sideErr, r.problem(), a.repairNextStep(c))
		}
		return
	}
	if m := r.message(c, credited > 0, a.repairNextStep(c)); m != "" {
		// The way on for a drive not known to be the one on record is said once, here.
		reason, _ := res["reason"].(string)
		if next, ok := strings.CutPrefix(reason, noCopyRead+". "); ok {
			m, res["reason"] = m+" "+next+".", ""
		}
		res["message"] = m
	}
}

// repairNextStep is what makes a copy with repair files, given the state the package
// is in now.
func (a *App) repairNextStep(c *Chunk) string {
	again := "restore this one to a folder and back those files up as a new package. If the restore stops at the repair files, RESTORE.txt beside the data says how to unpack it by hand."
	switch {
	case c.Spanned:
		return again
	case c.Par2 > 0 && a.stagedPayloadPresent(c) && checkStagedNotes(c) == nil:
		return "use Write to volume."
	case c.VerifiedCopyCount() > 0:
		return "use Refill staging on a copy that is verified, then use Write to volume."
	case chunkCanBuild(c, a.stagedPayloadPresent(c)):
		return "build the package again if its source files are still there, then use Write to volume. If they are gone, " + again
	}
	return again
}

// stagedRepairRefusal is a package whose repair files in staging are not its build's. Its
// payload may well be good, so the package keeps its status.
func stagedRepairRefusal(c *Chunk, what string) error {
	return fmt.Errorf("the repair files (par2) of %s in staging are %s. A copy written now could not be repaired later, so nothing was written. Use Make repair files again on the Packages tab, then write it", c.Name, what)
}

// checkStagedRepairFiles requires a package's recorded repair files in its staging
// folder, unchanged since they were made. Without full it looks only for the files: a
// spanned set hashes them on its first tape and again as they are written. A package
// with none recorded gets a new set first (remakeUnrecordedRepairFiles).
func checkStagedRepairFiles(c *Chunk, full bool) error {
	recorded := repairRecord(c.Sidecars)
	r := repairCheck{State: repairOK}
	if full {
		r = checkRecordedRepairFiles(recorded, c.StagedDir)
	} else {
		for _, name := range sidecarNames(recorded) {
			if _, err := os.Stat(filepath.Join(c.StagedDir, name)); errors.Is(err, fs.ErrNotExist) {
				r.State, r.Missing = repairMissing, append(r.Missing, name)
			} else if err != nil {
				r.State, r.Unread = repairUnread, append(r.Unread, name)
			}
		}
	}
	switch {
	case len(r.Missing)+len(r.Damaged) > 0:
		return stagedRepairRefusal(c, r.problem())
	case r.lost():
		return fmt.Errorf("the repair files (par2) of %s in staging could not be read: %s. Nothing was written and the package is unchanged. Close any program that has them open, then try again", c.Name, joinCap(r.Unread, 3))
	}
	return nil
}

// spanStarted is whether some tape of a spanned package's set is already written.
func spanStarted(c *Chunk) bool {
	for _, sg := range c.Segments {
		if sg.Status == "WRITTEN" || sg.Status == "VERIFIED" {
			return true
		}
	}
	return false
}

// spanTapeLeft is whether some tape of a spanned package's set is still to be written.
func spanTapeLeft(c *Chunk) bool {
	for _, sg := range c.Segments {
		if sg.Status == "PENDING" || sg.Status == "FAILED" {
			return true
		}
	}
	return false
}

// repairFilesLost is whether the last full check found this copy's payload right and
// its repair files missing or damaged: it has no credit (VerifyOK false) although the
// full content check passed (LastCheckOK). Nothing else records that pair at level B.
func (cp *Copy) repairFilesLost() bool {
	return cp.VerifyOK != nil && !*cp.VerifyOK &&
		cp.LastCheckLevel == VerifyB && cp.LastCheckOK != nil && *cp.LastCheckOK
}

// repairFilesUnrecorded is whether the catalog has no record of a copy's repair files
// although the package has some, or may have.
func (c *Chunk) repairFilesUnrecorded(cp *Copy) bool {
	return mayHaveRepairFiles(c) && len(repairRecord(c.valuesOf(cp).Sidecars)) == 0
}

// unidentifiedValues is what a read that fits no one copy is checked against: the current
// build. It may be of an older copy whose repair files were never recorded, so while there
// is one they are not judged.
func unidentifiedValues(c *Chunk) CopyValues {
	vals := CopyValues{KeyRef: c.KeyRef, PayloadHash: c.EncHash, TarHash: c.TarHash, Sidecars: c.Sidecars}
	for _, cp := range c.Copies {
		if !cp.Superseded && c.repairFilesUnrecorded(&cp) {
			vals.Sidecars = withoutRepairFiles(c.Sidecars)
			break
		}
	}
	return vals
}

// againNote says which of files a backup includes although the drive has them: they are in
// a copy that only lost its repair files, which does not count. "" when there are none.
func (a *App) againNote(volumeID int, files []*File) (string, error) {
	want, names := map[string]bool{}, []string{}
	for _, f := range files {
		want[f.Hash] = f.Hash != ""
	}
	for _, c := range a.Store.Chunks(0) {
		if !slices.ContainsFunc(c.Copies, func(cp Copy) bool {
			return cp.VolumeID == volumeID && !cp.Superseded && cp.repairFilesLost()
		}) {
			continue
		}
		listed, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return "", err
		}
		if slices.ContainsFunc(listed, func(r ChunkFileRef) bool { return want[r.Hash] }) {
			names = append(names, c.Name)
		}
	}
	if len(names) == 0 {
		return "", nil
	}
	return fmt.Sprintf(" Files that are also in %s on this drive were included again: its data matched, but its repair files (par2) are missing or damaged, so it does not count as a copy.", joinCap(names, 3)), nil
}

// repairFilesLabel is the state of a copy's repair files for a list row: "lost",
// repairUnrecorded or "".
func (c *Chunk) repairFilesLabel(cp *Copy) string {
	switch {
	case cp.repairFilesLost():
		return "lost"
	case c.repairFilesUnrecorded(cp):
		return repairUnrecorded
	}
	return ""
}

// repairLostText names the state where a list shows one copy's result.
const repairLostText = "data matches, but repair files (par2) are missing or damaged; not counted"
