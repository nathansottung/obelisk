package main

// repair_files.go — the repair files (par2 set) of a package and of each copy.
//
// A build records the name and hash of every repair file it made in the same map as
// the package's other sidecars (Chunk.Sidecars), and each copy keeps that map as it
// was written (Copy.Sidecars). A write needs them in staging unchanged, and a full
// check reads them back from the medium.
//
// A copy whose payload is right but whose repair files are missing or damaged can be
// restored today and cannot be repaired later. It earns no credit, so it never counts
// as one of the copies an archive needs, and it is told apart from a copy whose data
// is bad (Copy.repairFilesLost).
//
// A copy with no record of its repair files follows unrecordedRepairRule, and nothing
// else decides it.

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// What a check found of a copy's repair files.
const (
	repairOK         = "ok"         // all there and unchanged
	repairNone       = "none"       // the package was built with no repair files
	repairUnrecorded = "unrecorded" // the catalog cannot say whether they are whole
	repairMissing    = "missing"
	repairDamaged    = "damaged"
)

// repairCheck is the result of checking the repair files beside a payload.
type repairCheck struct {
	State   string
	Missing []string
	Damaged []string
	Why     string // what is known of files that are not recorded
	// Record is the name and hash of each file par2 itself just found whole, for a
	// copy that has none recorded.
	Record map[string]string
}

// lost is whether the copy could not be repaired later.
func (r repairCheck) lost() bool { return r.State == repairMissing || r.State == repairDamaged }

// unrecordedRepairRule is the rule for a copy with no record of its repair files:
// written before they were recorded, or adopted.
//
// INTERIM, not yet confirmed by the owner: such a copy keeps its credit, with a
// warning, unless repair files are beside it and are shown to be bad. To take the
// credit from these copies instead, return repairMissing where this returns
// repairUnrecorded.
func unrecordedRepairRule(foundFiles, shownBad bool) string {
	if foundFiles && shownBad {
		return repairDamaged
	}
	return repairUnrecorded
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

// repairSetLacks is what a set with these names lacks, or "". A set is an index
// (<payload>.par2) and at least one file of repair blocks.
func repairSetLacks(payload string, names []string) string {
	index, blocks := false, false
	for _, n := range names {
		if n == payload+".par2" {
			index = true
		} else {
			blocks = true
		}
	}
	switch {
	case !index:
		return payload + ".par2"
	case !blocks:
		return payload + ".vol*.par2"
	}
	return ""
}

// hashRepairFiles is the name and hash of each repair file a build just made. With
// repair files switched off nothing is recorded, so nothing is asked of a copy.
func hashRepairFiles(c *Chunk, dir string) (map[string]string, error) {
	if c.Par2 <= 0 {
		return nil, nil
	}
	names := repairFilesBeside(dir, payloadName(c))
	if lacks := repairSetLacks(payloadName(c), names); lacks != "" {
		return nil, fmt.Errorf("par2 reported success but made no %s", lacks)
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

// checkRecordedRepairFiles compares the repair files in dir with their record.
func checkRecordedRepairFiles(recorded map[string]string, dir string) repairCheck {
	r := repairCheck{State: repairOK}
	for _, name := range sidecarNames(recorded) {
		h, err := hashFileHex(filepath.Join(dir, name))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			r.Missing = append(r.Missing, name)
		case err != nil || !strings.EqualFold(h, recorded[name]):
			r.Damaged = append(r.Damaged, name)
		}
	}
	switch {
	case len(r.Missing) > 0:
		r.State = repairMissing
	case len(r.Damaged) > 0:
		r.State = repairDamaged
	}
	return r
}

// checkRepairFiles checks the repair files beside a payload whose own bytes were just
// found right. It only reads.
func (a *App) checkRepairFiles(c *Chunk, sidecars map[string]string, payload string) repairCheck {
	dir, base := filepath.Dir(payload), filepath.Base(payload)
	names := repairFilesBeside(dir, base)
	if recorded := repairRecord(sidecars); len(recorded) > 0 {
		// A plain payload under its older name (legacyPayloadName) has a set made for
		// that name, which the record does not describe: par2 judges it instead.
		_, described := recorded[base+".par2"]
		if described || len(names) == 0 {
			return checkRecordedRepairFiles(recorded, dir)
		}
	}
	// An adopted package's percentage may not be known, so files beside it are checked.
	if c.Par2 <= 0 && !(c.Adopted && len(names) > 0) {
		return repairCheck{State: repairNone}
	}
	// judged is the rule's answer, naming files when it takes the credit.
	judged := func(foundFiles, shownBad bool, why string, files ...string) repairCheck {
		r := repairCheck{State: unrecordedRepairRule(foundFiles, shownBad), Why: why}
		switch r.State {
		case repairMissing:
			r.Missing = files
		case repairDamaged:
			r.Damaged = files
		}
		return r
	}
	bad := func(what string) repairCheck {
		return judged(true, true, "a check found a problem with "+what, what)
	}
	if len(names) == 0 {
		return judged(false, false, "none were found beside the data", base+".par2")
	}
	problem, unsure := a.unrecordedSetProblem(c, payload, names)
	if problem != "" {
		return bad(problem)
	}
	if unsure != "" {
		return judged(true, false, unsure, names...)
	}
	record := map[string]string{}
	for _, n := range names {
		h, err := hashFileHex(filepath.Join(dir, n))
		if err != nil {
			return bad(n)
		}
		record[n] = h
	}
	return repairCheck{State: repairOK, Record: record}
}

// unrecordedSetProblem checks a par2 set that has no record: problem is what is wrong
// with it, and unsure why it could not be judged. par2's own verify says the set
// belongs to this payload, but it passes with repair blocks missing or damaged as long
// as the payload is right, so each file's packets are checked too.
func (a *App) unrecordedSetProblem(c *Chunk, payload string, names []string) (problem, unsure string) {
	dir, base := filepath.Dir(payload), filepath.Base(payload)
	if lacks := repairSetLacks(base, names); lacks != "" {
		return lacks + " (missing)", ""
	}
	blocks := 0
	for _, n := range names {
		got, err := par2FileBlocks(filepath.Join(dir, n))
		if err != nil {
			return n, ""
		}
		if want, ok := blocksInName(n); ok && got != want {
			return n, ""
		}
		blocks += got
	}
	if blocks == 0 {
		return base + ".vol*.par2 (no repair blocks)", ""
	}
	bin, err := a.tool("par2")
	if err != nil {
		return "", "they could not be checked because par2 is not installed"
	}
	var exit *exec.ExitError
	switch err := helperCommand(bin, "verify", payload+".par2").Run(); {
	case err == nil:
		return "", ""
	case errors.As(err, &exit) && !c.Adopted:
		return base + ".par2 (made for other data)", ""
	case errors.As(err, &exit): // a set made by hand may cover more files than this one
		return "", "par2 did not accept them for this file alone"
	}
	return "", "they could not be checked because par2 did not start"
}

var par2VolName = regexp.MustCompile(`\.vol[0-9]+\+([0-9]+)\.par2$`)

// blocksInName is how many repair blocks a volume's name says it holds.
func blocksInName(name string) (int, bool) {
	m := par2VolName.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

var (
	par2Magic     = []byte("PAR2\x00PKT")
	par2BlockType = []byte("PAR 2.0\x00RecvSlic")
)

// par2FileBlocks reads a par2 file through, checks the MD5 each packet carries, and
// returns how many repair blocks it holds. Every byte must belong to a good packet:
// 8 bytes of magic, 8 of length, 16 of MD5, then what the MD5 covers (a 16-byte set
// ID, a 16-byte type and the body).
func par2FileBlocks(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	blocks := 0
	for n := 0; ; n++ {
		var head [64]byte
		if _, err := io.ReadFull(f, head[:]); err == io.EOF && n > 0 {
			return blocks, nil
		} else if err != nil {
			return 0, fmt.Errorf("%s ends part-way through: %w", filepath.Base(path), err)
		}
		length := binary.LittleEndian.Uint64(head[8:16])
		if !bytes.Equal(head[:8], par2Magic) || length < 64 || length > 1<<62 {
			return 0, fmt.Errorf("%s holds damaged data", filepath.Base(path))
		}
		h := md5.New()
		h.Write(head[32:])
		got, err := io.Copy(h, io.LimitReader(f, int64(length)-64))
		if err != nil {
			return 0, err
		}
		if got != int64(length)-64 || !bytes.Equal(h.Sum(nil), head[16:32]) {
			return 0, fmt.Errorf("%s holds damaged data", filepath.Base(path))
		}
		if bytes.Equal(head[48:64], par2BlockType) {
			blocks++
		}
	}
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
	return strings.Join(parts, "; ")
}

// note is the line for a package's verify history, or "" when there is nothing to say.
func (r repairCheck) note() string {
	switch {
	case r.lost():
		return "the data matched, but repair files (par2) are " + r.problem() + "; not counted as a verified copy"
	case r.State == repairUnrecorded:
		return "Warning: repair files (par2) are not recorded, and " + r.Why
	case len(r.Record) > 0:
		return "repair files checked with par2"
	}
	return ""
}

// message is the same for the user: what happened, what it means, what to do next.
func (r repairCheck) message(c *Chunk) string {
	switch {
	case r.lost() && c.Spanned:
		return fmt.Sprintf("The rejoined data of %s matches, so it can be restored. Repair files (par2) in this folder are %s, so this check changed no copy's record. Copy them here again from the set's last tape and verify again; if they are bad on the tape, write the set again.", c.Name, r.problem())
	case r.lost():
		return fmt.Sprintf("The data on this copy of %s matches and can be restored today, but its repair files (par2) are %s. Damage to it could not be repaired later, so it does not count as a verified copy. Write this copy again; if staging is gone, build the package again first.", c.Name, r.problem())
	case r.State == repairUnrecorded:
		return fmt.Sprintf("The data on this copy of %s matches, and it still counts as a copy. Warning: the catalog has no record of its repair files (par2), and %s, so damage to it may not be repairable. To be sure, write a new copy.", c.Name, r.Why)
	}
	return ""
}

// addTo puts what the check found of the repair files in a verify result. payloadOK
// says whether the data itself matched. What was read may be no copy on record (the
// staging folder, say), and then nothing is said of a copy that counts.
func (r repairCheck) addTo(res map[string]any, c *Chunk, payloadOK bool, credited int) {
	res["payload_ok"] = payloadOK
	if r.State == "" {
		return // the data did not match, so the repair files were not judged
	}
	res["repair_files"] = r.State
	if m := r.message(c); m != "" && (r.lost() || credited > 0) {
		res["message"] = m
	}
}

// stagedRepairError is a package whose repair files in staging are not its build's.
type stagedRepairError struct{ msg string }

func (e *stagedRepairError) Error() string { return e.msg }

// checkStagedRepairFiles requires a package's repair files in its staging folder, and
// unchanged since the build when the build recorded them. Without full it looks only
// for the files: a spanned set hashes them on its first tape and again as they are
// written, and not on every tape between.
func checkStagedRepairFiles(c *Chunk, full bool) error {
	refuse := func(what string) error {
		return &stagedRepairError{fmt.Sprintf("the repair files (par2) of %s in staging are %s. A copy written now could not be repaired later, so nothing was written. Build the package again, or refill staging from a verified copy, then write it", c.Name, what)}
	}
	if recorded := repairRecord(c.Sidecars); len(recorded) > 0 {
		if full {
			if r := checkRecordedRepairFiles(recorded, c.StagedDir); r.lost() {
				return refuse(r.problem())
			}
			return nil
		}
		for _, name := range sidecarNames(recorded) {
			if _, err := os.Stat(filepath.Join(c.StagedDir, name)); err != nil {
				return refuse("missing: " + name)
			}
		}
		return nil
	}
	if c.Par2 <= 0 {
		return nil
	}
	payload := filepath.Base(payloadPathIn(c.StagedDir, c))
	if lacks := repairSetLacks(payload, repairFilesBeside(c.StagedDir, payload)); lacks != "" {
		return refuse("missing: " + lacks)
	}
	return nil
}

// refusedStaging returns err. When it says the staged repair files are bad and the
// package has no copy yet, staging is all there is of it, so the package is marked
// FAILED, which lets it be built again.
func (a *App) refusedStaging(c *Chunk, err error) error {
	var bad *stagedRepairError
	if errors.As(err, &bad) && c.Status == "STAGED" {
		c.Status, c.Error = "FAILED", storedErrorText(err.Error())
		a.Store.UpdateChunk(c)
	}
	return err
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

// repairFilesLost is whether the last full check found this copy's payload right and
// its repair files missing or damaged. The copy has no credit (VerifyOK false), while
// LastCheckOK says the full content check itself passed; nothing else records that
// pair at level B.
func (cp *Copy) repairFilesLost() bool {
	return cp.VerifyOK != nil && !*cp.VerifyOK &&
		cp.LastCheckLevel == VerifyB && cp.LastCheckOK != nil && *cp.LastCheckOK
}

// repairFilesUnrecorded is whether the catalog has no record of a copy's repair files
// although the package has some.
func (c *Chunk) repairFilesUnrecorded(cp *Copy) bool {
	return c.Par2 > 0 && !c.Mirror && len(repairRecord(c.valuesOf(cp).Sidecars)) == 0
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
