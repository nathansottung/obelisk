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
	"bufio"
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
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
	repairUnread     = "unreadable" // recorded files that could not be read now
	repairNoneFound  = "none_found" // not recorded, and a full check found none (repairFilesLabel)
)

// noRepairFilesFound is what a verify history says of a copy with no record whose full
// check found no repair files. repairFilesLabel reads it back, which tells such a copy
// from one no check has looked at.
const noRepairFilesFound = "none were found beside the data"

// repairCheck is the result of checking the repair files beside a payload.
type repairCheck struct {
	State   string
	Missing []string
	Damaged []string
	Unread  []string // there, but they could not be read now
	Why     string   // what is known of files that are not recorded
	// Record is the name and hash of each file par2 itself just found whole, for a
	// copy that has none recorded.
	Record map[string]string
}

// lost is whether the copy could not be repaired later.
func (r repairCheck) lost() bool {
	return r.State == repairMissing || r.State == repairDamaged || r.State == repairUnread
}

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
	return hashRepairSet(payloadName(c), dir)
}

// hashRepairSet is the name and hash of each file of the set par2 just made in dir.
func hashRepairSet(payload, dir string) (map[string]string, error) {
	names := repairFilesBeside(dir, payload)
	if lacks := repairSetLacks(payload, names); lacks != "" {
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

// mayHaveRepairFiles is whether a copy of the package should have repair files, as far
// as is known. An adopted package with no manifest does not say.
func mayHaveRepairFiles(c *Chunk) bool {
	return !c.Mirror && (c.Par2 > 0 || c.Adopted && c.TarHash == "")
}

// repairEntry is the file to give par2 for the set beside a payload: its index or,
// when that is gone, a file of repair blocks, which says the same of the set.
func repairEntry(payload string) (string, error) {
	_, err := os.Stat(payload + ".par2")
	if err == nil {
		return payload + ".par2", nil
	}
	if names := repairFilesBeside(filepath.Dir(payload), filepath.Base(payload)); errors.Is(err, fs.ErrNotExist) && len(names) > 0 {
		return filepath.Join(filepath.Dir(payload), names[0]), nil
	}
	return "", err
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
// found right. It only reads. progress (or nil) hears how far par2 is through a set
// that has no record.
func (a *App) checkRepairFiles(c *Chunk, sidecars map[string]string, payload string, progress func(float64)) repairCheck {
	dir, base := filepath.Dir(payload), filepath.Base(payload)
	names := repairFilesBeside(dir, base)
	if recorded := repairRecord(sidecars); len(recorded) > 0 {
		// A plain payload under its older name (legacyPayloadName) has a set made for
		// that name, which the record does not describe: par2 judges it instead.
		described := len(names) == 0
		for n := range recorded {
			described = described || strings.HasPrefix(n, base+".")
		}
		if described {
			return checkRecordedRepairFiles(recorded, dir)
		}
	}
	if !mayHaveRepairFiles(c) && !(c.Adopted && len(names) > 0) {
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
	if len(names) == 0 {
		return judged(false, false, noRepairFilesFound, base+".par2")
	}
	record, problem, unsure := a.judgeRepairSet(c, payload, names, progress)
	switch {
	case problem != "":
		return judged(true, true, "a check found a problem with "+problem, problem)
	case unsure != "":
		return judged(true, false, unsure, names...)
	}
	return repairCheck{State: repairOK, Record: record}
}

// judgeRepairSet checks a par2 set that has no record: record is the name and hash of
// each file of a whole set, problem what is wrong with it, and unsure why it could not
// be judged. par2's own verify says the set belongs to this payload, but it passes with
// repair blocks missing, damaged or of another set as long as the payload is right. So
// every packet is checked too: whole, of one set, and the blocks all there.
func (a *App) judgeRepairSet(c *Chunk, payload string, names []string, progress func(float64)) (record map[string]string, problem, unsure string) {
	dir, base := filepath.Dir(payload), filepath.Base(payload)
	if lacks := repairSetLacks(base, names); lacks != "" && !(c.Adopted && lacks == base+".par2") {
		return nil, lacks + " (missing)", ""
	}
	record = map[string]string{}
	set := newRepairScan()
	for _, n := range names { // the index sorts first, so its set is the one asked for
		h, blocks, err := set.read(filepath.Join(dir, n))
		switch {
		case errors.Is(err, errOtherRepairSet):
			return nil, n + " (it belongs to another set)", ""
		case errors.Is(err, errBadRepairFile):
			return nil, n, ""
		case err != nil:
			return nil, "", n + " could not be read"
		}
		if want, ok := blocksInName(n); ok && blocks != want {
			return nil, n, ""
		}
		record[n] = h
	}
	have, want, gap := set.blocks(c.Par2)
	switch short := fmt.Sprintf("%s.vol*.par2 (%d repair blocks of at least %d)", base, have, want); {
	case have == 0:
		return nil, base + ".vol*.par2 (no repair blocks)", ""
	case (gap || have < want) && !c.Adopted:
		return nil, short, ""
	case gap || have < want: // a set made by hand may have been made with fewer
		return nil, "", "some repair blocks may be missing: " + short
	case want == 0:
		return nil, "", "they do not say how many repair blocks there should be"
	}
	bin, err := a.tool("par2")
	if err != nil {
		return nil, "", "they could not be checked because par2 is not installed"
	}
	cmd := helperCommand(bin, "verify", filepath.Join(dir, names[0]))
	cmd.Stdout = repairProgress{progress}
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return record, "", ""
	case !errors.As(err, &exit):
		return nil, "", "they could not be checked because par2 did not start"
	case exit.ExitCode() != 1 && exit.ExitCode() != 2: // only these two are about the files
		return nil, "", fmt.Sprintf("they could not be checked because par2 stopped with an error (exit code %d)", exit.ExitCode())
	case c.Adopted: // a set made by hand may cover more files than this one
		return nil, "", "par2 did not accept them for this file alone"
	}
	return nil, names[0] + " (made for other data)", ""
}

// repairProgress passes on the percentages par2 prints.
type repairProgress struct{ to func(float64) }

var percentText = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)%`)

func (w repairProgress) Write(p []byte) (int, error) {
	if m := percentText.FindAllSubmatch(p, -1); len(m) > 0 && w.to != nil {
		if v, err := strconv.ParseFloat(string(m[len(m)-1][1]), 64); err == nil {
			w.to(v / 100)
		}
	}
	return len(p), nil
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
	repairMagic    = []byte("PAR2\x00PKT")
	repairBlockPkt = []byte("PAR 2.0\x00RecvSlic")
	repairMainPkt  = []byte("PAR 2.0\x00Main\x00\x00\x00\x00")
	repairFilePkt  = []byte("PAR 2.0\x00FileDesc")

	errBadRepairFile  = errors.New("the repair file holds damaged data")
	errOtherRepairSet = errors.New("the repair file belongs to another set")
)

// repairScan is what the packets of a par2 set say, gathered over its files.
type repairScan struct {
	setID  []byte
	slice  uint64              // bytes in a block
	files  map[[16]byte]uint64 // length of each file the set protects
	blockN map[uint32]bool     // number of each repair block found
}

func newRepairScan() *repairScan {
	return &repairScan{files: map[[16]byte]uint64{}, blockN: map[uint32]bool{}}
}

// read goes through one file once, checks the MD5 and the set of every packet, and
// returns the file's SHA-256 and how many repair blocks it holds. Every byte must belong
// to a good packet: 8 bytes of magic, 8 of length, 16 of MD5, then what the MD5 covers (a
// 16-byte set ID, a 16-byte type and the body). An error that is not errBadRepairFile or
// errOtherRepairSet says the file could not be read.
func (s *repairScan) read(path string) (sum string, blocks int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	whole := sha256.New()
	in := io.TeeReader(bufio.NewReaderSize(f, 1<<20), whole)
	short := func(err error) error { // the file ends inside a packet, or a read failed
		if err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return errBadRepairFile
		}
		return err
	}
	for n := 0; ; n++ {
		var head [64]byte
		if _, err := io.ReadFull(in, head[:]); err == io.EOF && n > 0 {
			return hex.EncodeToString(whole.Sum(nil)), blocks, nil
		} else if err != nil {
			return "", 0, short(err)
		}
		length := binary.LittleEndian.Uint64(head[8:16])
		if !bytes.Equal(head[:8], repairMagic) || length < 64 || length > 1<<62 {
			return "", 0, errBadRepairFile
		}
		md := md5.New()
		md.Write(head[32:])
		body := io.TeeReader(io.LimitReader(in, int64(length)-64), md)
		start := make([]byte, min(int64(length)-64, 56))
		if _, err := io.ReadFull(body, start); err != nil {
			return "", 0, short(err)
		}
		rest, err := io.Copy(io.Discard, body)
		if err != nil {
			return "", 0, err
		}
		if rest+int64(len(start)) != int64(length)-64 || !bytes.Equal(md.Sum(nil), head[16:32]) {
			return "", 0, errBadRepairFile
		}
		if s.setID == nil {
			s.setID = append([]byte(nil), head[32:48]...)
		} else if !bytes.Equal(s.setID, head[32:48]) {
			return "", 0, errOtherRepairSet
		}
		switch kind := head[48:64]; {
		case bytes.Equal(kind, repairBlockPkt) && len(start) >= 4:
			s.blockN[binary.LittleEndian.Uint32(start)] = true
			blocks++
		case bytes.Equal(kind, repairMainPkt) && len(start) >= 8:
			s.slice = binary.LittleEndian.Uint64(start)
		case bytes.Equal(kind, repairFilePkt) && len(start) >= 56:
			s.files[[16]byte(start[:16])] = binary.LittleEndian.Uint64(start[48:])
		}
	}
}

// blocks is how many different repair blocks the set has, the fewest a set of that
// percentage can have (0 when the set does not say how big its data is), and whether
// their numbers, which start at 0, leave one out.
func (s *repairScan) blocks(percent int) (have, want int, gap bool) {
	have = len(s.blockN)
	for i := 0; i < have; i++ {
		gap = gap || !s.blockN[uint32(i)]
	}
	if s.slice == 0 || len(s.files) == 0 {
		return have, 0, gap
	}
	var data uint64
	for _, size := range s.files {
		data += size / s.slice
		if size%s.slice != 0 {
			data++
		}
	}
	return have, max(1, int(data*uint64(max(percent, 0))/100)), gap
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
		return "Warning: repair files (par2) are not recorded, and " + r.Why
	case len(r.Record) > 0:
		return "repair files checked with par2"
	}
	return ""
}

// message is the same for the user: what happened, what it means, what to do next
// (next, from repairNextStep). credited says whether the read was of a copy on record.
func (r repairCheck) message(c *Chunk, credited bool, next string) string {
	switch {
	case r.lost() && c.Spanned:
		return fmt.Sprintf("The rejoined data of %s matches, so it can be restored. Repair files (par2) in this folder are %s, so this check changed no copy's record. Copy them here again from the set's last tape and verify again; if they are bad on the tape, %s", c.Name, r.problem(), next)
	case r.lost() && !credited:
		return fmt.Sprintf("The data of %s read here matches and can be restored today, but its repair files (par2) are %s, so it does not count as a verified copy. No copy on record was read here, so the catalog did not change.", c.Name, r.problem())
	case r.State == repairUnread:
		return fmt.Sprintf("The data on this copy of %s matches and can be restored today, but its repair files (par2) are %s, so it does not count as a verified copy for now. Close any program that has them open and verify again. If it says the same, %s", c.Name, r.problem(), next)
	case r.lost():
		return fmt.Sprintf("The data on this copy of %s matches and can be restored today, but its repair files (par2) are %s. Damage to it could not be repaired later, so it does not count as a verified copy. To make it whole, %s", c.Name, r.problem(), next)
	case r.State == repairUnrecorded && credited && r.Why == noRepairFilesFound:
		return fmt.Sprintf("The data on this copy of %s matches, and it still counts as a copy. Warning: the catalog has no record of its repair files (par2), and %s, so damage to it may not be repairable. To get a copy with repair files, %s", c.Name, r.Why, next)
	case r.State == repairUnrecorded && credited:
		return fmt.Sprintf("The data on this copy of %s matches, and it still counts as a copy. Warning: the catalog has no record of its repair files (par2), and %s, so damage to it may not be repairable. Verify it again later, or write a new copy.", c.Name, r.Why)
	}
	return ""
}

// addRepairResult puts what the check found of the repair files in a verify result. payloadOK
// says whether the data itself matched. What was read (at payload) may be no copy on
// record (the staging folder, say), and then nothing is said of a copy that counts.
func (a *App) addRepairResult(res map[string]any, r repairCheck, c *Chunk, payload string, payloadOK bool, credited int) {
	res["payload_ok"] = payloadOK
	if r.State == "" {
		return // the data did not match, so the repair files were not judged
	}
	res["repair_files"] = r.State
	next := ""
	if r.lost() || r.Why == noRepairFilesFound {
		next = a.repairNextStep(c, filepath.Dir(payload), r.lost())
	}
	if m := r.message(c, credited > 0, next); m != "" {
		res["message"] = m
	}
}

// repairNextStep is what makes a copy with repair files, given the state the package
// is in now. dir is the folder the copy was read from, and lost whether the copy is
// offered "Re-write" (it has no credit).
func (a *App) repairNextStep(c *Chunk, dir string, lost bool) string {
	if c.Spanned {
		return "put every tape's files in one folder, use Refill staging with it, and write the set again."
	}
	write := "use Re-write this copy."
	if !lost || filepath.Base(dir) != c.Name {
		write = "use Write to volume."
	}
	switch {
	case a.stagedPayloadPresent(c) && c.Par2 > 0 && checkStagedNotes(c) == nil:
		if len(repairRecord(c.Sidecars)) > 0 && chunkStagedForWrite(c) == nil {
			return write
		}
		return "use Make repair files again, then " + write
	case copyFillsStaging(c, dir):
		return "use Refill staging on this copy, then " + write
	}
	return "restore it to a folder and back those files up as a new package."
}

// copyFillsStaging is whether the copy in dir has the notes a package is written with.
func copyFillsStaging(c *Chunk, dir string) bool {
	for _, name := range requiredSidecars(c) {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	return filepath.Base(dir) == c.Name || noteIsFor(filepath.Join(dir, "RESTORE.txt"), c.Name)
}

// stagedRepairError is a package whose repair files in staging are not its build's. Its
// payload may well be good, so the package keeps its status: the files can be made again
// (MakeRepairFiles), put back, or the package built again.
type stagedRepairError struct{ msg string }

func (e *stagedRepairError) Error() string { return e.msg }

func stagedRepairRefusal(c *Chunk, what string) error {
	return &stagedRepairError{fmt.Sprintf("the repair files (par2) of %s in staging are %s. A copy written now could not be repaired later, so nothing was written. Use Make repair files again on the Packages tab, then write it", c.Name, what)}
}

// checkStagedRepairFiles requires a package's repair files in its staging folder, and
// unchanged since the build when the build recorded them. Without full it looks only
// for the files: a spanned set hashes them on its first tape and again as they are
// written, and not on every tape between.
func checkStagedRepairFiles(c *Chunk, full bool) error {
	unread := func(what string) error {
		return fmt.Errorf("the repair files (par2) of %s in staging could not be read: %s. Nothing was written and the package is unchanged. Close any program that has them open, then try again", c.Name, what)
	}
	if recorded := repairRecord(c.Sidecars); len(recorded) > 0 {
		if full {
			switch r := checkRecordedRepairFiles(recorded, c.StagedDir); {
			case r.State == repairUnread:
				return unread(joinCap(r.Unread, 3))
			case r.lost():
				return stagedRepairRefusal(c, r.problem())
			}
			return nil
		}
		for _, name := range sidecarNames(recorded) {
			if _, err := os.Stat(filepath.Join(c.StagedDir, name)); errors.Is(err, fs.ErrNotExist) {
				return stagedRepairRefusal(c, "missing: "+name)
			} else if err != nil {
				return unread(name)
			}
		}
		return nil
	}
	if c.Par2 <= 0 {
		return nil
	}
	payload := filepath.Base(payloadPathIn(c.StagedDir, c))
	if lacks := repairSetLacks(payload, repairFilesBeside(c.StagedDir, payload)); lacks != "" {
		return stagedRepairRefusal(c, "missing: "+lacks)
	}
	return nil
}

// settleStagedRepairFiles judges a staged set that has no record (the package was staged
// before repair files were recorded) and records it, so a write, span write or burn that
// follows holds staging and the copy to it.
func (a *App) settleStagedRepairFiles(c *Chunk, progress func(float64, string)) error {
	if c.Par2 <= 0 || len(repairRecord(c.Sidecars)) > 0 {
		return nil
	}
	payload := payloadPathIn(c.StagedDir, c)
	names := repairFilesBeside(c.StagedDir, filepath.Base(payload))
	record, problem, unsure := a.judgeRepairSet(c, payload, names, repairCheckProgress(progress, 0.01, 0, c.Name))
	if problem == "" && unsure == "" {
		return a.Store.SetStagedRepairFiles(c, record)
	}
	if h, err := hashFileHex(payload); err == nil && !strings.EqualFold(h, c.EncHash) {
		return nil // the data itself is damaged, which the write or read-back reports
	}
	if problem != "" {
		return stagedRepairRefusal(c, "damaged: "+problem)
	}
	return fmt.Errorf("the repair files (par2) of %s in staging could not be checked: %s. Nothing was written and the package is unchanged. Use Make repair files again on the Packages tab, then write it", c.Name, unsure)
}

// firstRepairCheckNotice is said once, in the result of the check that did it.
func firstRepairCheckNotice(n int) string {
	return fmt.Sprintf("The repair files (par2) of %d older cop%s were checked and recorded for the first time. That reads each copy twice; later checks read it once.", n, map[bool]string{true: "y", false: "ies"}[n == 1])
}

// repairCheckProgress tells a job how far par2 is through a set with no record, and why
// this check takes longer than the next one will.
func repairCheckProgress(progress func(float64, string), at, span float64, name string) func(float64) {
	if progress == nil {
		return nil
	}
	return func(done float64) {
		progress(at+done*span, fmt.Sprintf("checking the repair files of %s with par2: %.0f%% (first time only)", name, done*100))
	}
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
// although the package has some, or may have.
func (c *Chunk) repairFilesUnrecorded(cp *Copy) bool {
	return mayHaveRepairFiles(c) && len(repairRecord(c.valuesOf(cp).Sidecars)) == 0
}

// repairFilesLabel is the state of a copy's repair files for a list row: "lost",
// repairUnrecorded, repairNoneFound (its last full check looked and found none) or "".
func (c *Chunk) repairFilesLabel(cp *Copy) string {
	switch {
	case cp.repairFilesLost():
		return "lost"
	case c.repairFilesUnrecorded(cp):
		for _, ev := range c.VerifyEvents {
			if cp.LastCheckAt != nil && ev.At.Equal(*cp.LastCheckAt) && strings.Contains(ev.Note, noRepairFilesFound) {
				return repairNoneFound
			}
		}
		return repairUnrecorded
	}
	return ""
}

// repairLostText names the state where a list shows one copy's result.
const repairLostText = "data matches, but repair files (par2) are missing or damaged; not counted"
