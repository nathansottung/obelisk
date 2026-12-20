package main

// adopt_check.go — what an adopted package's bytes are checked against. A hash taken
// now proves nothing about what the package was when it was made, so an adopted copy
// earns credit only from something recorded then (read by adopt_records.go):
//
//   - the manifest beside it, whose ciphertext_hash is the SHA-256 of the payload as
//     stored, plain or encrypted. Every manifest format has had it. A private
//     medium's manifest is encrypted and is read only with its key here;
//   - the same hash in plain text in RESTORE.txt, also on a private medium;
//   - the par2 set beside it, which records the payload's length and MD5. That is the
//     same comparison `par2 verify` makes on an undamaged file, and it needs no key
//     and no second program. The par2 tool runs only on a payload known to be
//     damaged, to say whether the set can repair it.
//
// Every record that is there must agree: a payload that matches one and not another is
// not verified. Everything here only reads the medium.

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What the check of an adopted payload found.
const (
	adoptVerified   = "verified"
	adoptUnverified = "not_verified" // nothing recorded when it was made settles it
	adoptDamaged    = "damaged"
)

// adoptProof is the result of checking one adopted payload. The zero value means no
// check applied.
type adoptProof struct {
	State      string
	Reason     string // plain words for the user
	Next       string // what the user can do about it
	Want       string // the payload's true SHA-256, when a record gives it
	Repairable bool   // damaged, and a par2 set beside it can repair it
	Set        string // a par2 file of that set
}

// text is the reason and the next step.
func (p adoptProof) text() string {
	if p.Next == "" {
		return p.Reason
	}
	return p.Reason + ". " + p.Next
}

const useAnotherCopy = "Use another copy of it if you have one"

// payloadSums is what one read of a payload gives.
type payloadSums struct {
	SHA256, MD5 string
	Size        int64
}

// sumPayload reads the payload once for both the catalog's hash and par2's.
func sumPayload(path string, progress func(done int64)) (payloadSums, error) {
	f, err := os.Open(path)
	if err != nil {
		return payloadSums{}, err
	}
	defer f.Close()
	sha, md := sha256.New(), md5.New()
	n, err := io.CopyBuffer(&sumWriter{to: []hash.Hash{sha, md}, progress: progress}, f, make([]byte, 8<<20))
	if err != nil {
		return payloadSums{}, err
	}
	return payloadSums{SHA256: hex.EncodeToString(sha.Sum(nil)), MD5: hex.EncodeToString(md.Sum(nil)), Size: n}, nil
}

type sumWriter struct {
	to       []hash.Hash
	done     int64
	progress func(int64)
}

func (w *sumWriter) Write(p []byte) (int, error) {
	for _, h := range w.to {
		h.Write(p)
	}
	w.done += int64(len(p))
	if w.progress != nil {
		w.progress(w.done)
	}
	return len(p), nil
}

// manifestPayloadHashes is the SHA-256 a manifest records for the payload file named
// base: the first is the payload as stored. Empty when it records none that applies.
func manifestPayloadHashes(m map[string]any, base string) []string {
	if alg, _ := m["hash_alg"].(string); alg != "" && !strings.EqualFold(alg, "SHA256") {
		return nil
	}
	if named, _ := m["payload_file"].(string); named != "" && named != base {
		return nil // the manifest describes another file
	}
	var out []string
	add := func(key string) {
		h, _ := m[key].(string)
		if b, err := hex.DecodeString(h); err == nil && len(b) == sha256.Size {
			out = append(out, strings.ToLower(h))
		}
	}
	add("ciphertext_hash")
	if enc, said := m["encrypted"].(bool); (said && !enc) || !strings.HasSuffix(base, ".gpg") {
		add("tar_hash") // the payload is the tar itself
	}
	return out
}

// proveAdopted judges a payload already read by every record there is of it. m is its
// manifest, and manErr is why one that is there could not be read.
func (a *App) proveAdopted(payload string, sums payloadSums, rec adoptRecords, m map[string]any, manErr error, progress func(float64, string)) adoptProof {
	var yes, no []string
	var p adoptProof
	judge := func(what string, matches bool) {
		if matches {
			yes = append(yes, what)
		} else {
			no = append(no, what)
		}
	}
	if wants := manifestPayloadHashes(m, filepath.Base(payload)); len(wants) > 0 {
		judge("the hash in its manifest", slices.Contains(wants, sums.SHA256))
		p.Want = wants[0]
	}
	if rec.note.hash != "" {
		judge("the hash in its RESTORE.txt", rec.note.hash == sums.SHA256)
		p.Want = nonEmpty(p.Want, rec.note.hash)
	}
	if len(rec.par2.entries) > 0 {
		judge("the checksum in its par2 set", rec.par2.matches(sums))
	}
	switch {
	case len(yes) > 0 && len(no) > 0:
		return adoptProof{State: adoptUnverified,
			Reason: "its records disagree: it matches " + yes[0] + " and does not match " + no[0],
			Next:   "Use another copy if you have one, or restore this one, check its files yourself and package them again"}
	case len(yes) > 0:
		p.State, p.Reason = adoptVerified, "it matches "+yes[0]
		return p
	case len(no) > 0:
		return a.damagedProof(p, rec.par2, "it does not match "+no[0], progress)
	}
	why := "there is no manifest with its hash"
	next := "If you have its manifest or par2 set, put it back beside the package and adopt it again. Package its files again if not: without either it can never count as a copy"
	if manErr != nil {
		why = "its manifest could not be read (" + manErr.Error() + ")"
		var need adoptKeyNeeded
		if errors.As(manErr, &need) {
			next = "Add the keystore that holds key " + need.ref + " in Settings, then adopt this medium again"
		}
	}
	set := "there is no par2 set for it"
	switch {
	case rec.par2.files > 0 && !rec.par2.readable:
		set = "its par2 files could not be read"
	case rec.par2.files > 0:
		set = "the par2 files beside it are for another file"
	}
	return adoptProof{State: adoptUnverified, Next: next,
		Reason: why + " and " + set + ", so nothing recorded when it was made can show it is intact"}
}

// damagedProof adds whether a par2 set beside a damaged payload can repair it. Each
// set that describes the payload is asked in turn.
func (a *App) damagedProof(p adoptProof, set adoptPar2, why string, progress func(float64, string)) adoptProof {
	p.State, p.Next = adoptDamaged, useAnotherCopy
	if len(set.entries) == 0 {
		p.Reason = why + ", and there is no par2 set that can repair it"
		return p
	}
	var failed error
	for _, e := range set.entries {
		can, err := a.par2RepairCheck(e.File, progress)
		if can {
			p.Repairable, p.Set = true, e.File
			p.Reason, p.Next = why+", and its par2 set can repair it", "Restoring it repairs a copy and leaves this medium as it is"
			return p
		}
		if err != nil {
			failed = err
		}
	}
	p.Reason = why + ", and its par2 set cannot repair this much damage"
	if failed != nil {
		p.Reason = why + ", and Obelisk could not tell whether par2 can repair it (" + failed.Error() + ")"
	}
	return p
}

var par2Percent = regexp.MustCompile(`(\d+(?:\.\d+)?)%`)

// par2ProgressWriter reads the percentages par2 prints as it scans.
type par2ProgressWriter struct{ progress func(float64, string) }

func (w par2ProgressWriter) Write(p []byte) (int, error) {
	if m := par2Percent.FindAllSubmatch(p, -1); len(m) > 0 && w.progress != nil {
		if v, err := strconv.ParseFloat(string(m[len(m)-1][1]), 64); err == nil {
			w.progress(v/100, "checking whether par2 can repair it")
		}
	}
	return len(p), nil
}

// par2RepairCheck asks par2 whether the set can repair the damaged payload beside it.
// `par2 verify` writes nothing: it exits 1 when repair is possible and 2 when not.
func (a *App) par2RepairCheck(set string, progress func(float64, string)) (bool, error) {
	bin, err := a.tool("par2")
	if err != nil {
		return false, err
	}
	if progress != nil {
		progress(0, "checking whether par2 can repair it")
	}
	cmd := helperCommand(bin, "verify", set)
	cmd.Stdout = par2ProgressWriter{progress}
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 1:
			return true, nil
		case 2:
			return false, nil
		}
	}
	if err == nil {
		return false, fmt.Errorf("par2 found no damage")
	}
	return false, fmt.Errorf("par2 could not check it: %w", err)
}

// ---- verifying a package adopted earlier ------------------------------------------

// provenMark is in the note of the passing check that proved an adopted payload. With
// it, a later match with the recorded hash is enough; without it (a package adopted
// before this check) the recorded hash is only what was on the medium that day.
// damagedMark is in the note of a check that found bytes with that hash damaged, so
// they are never taken for good ones once the record that showed it is gone.
func provenMark(hash string) string  { return "proven sha256 " + hash }
func damagedMark(hash string) string { return "damaged sha256 " + hash }

// noteSep is between the parts of a verify event's note. A mark is a whole part.
const noteSep = " · "

func noteHas(note, part string) bool { return slices.Contains(strings.Split(note, noteSep), part) }

func adoptionProven(c *Chunk, hash string) bool {
	return hash != "" && slices.ContainsFunc(c.VerifyEvents, func(ev VerifyEvent) bool {
		return ev.OK && !ev.Advisory && noteHas(ev.Note, provenMark(hash))
	})
}

// adoptionDamaged is whether an earlier check found bytes with this hash damaged.
func adoptionDamaged(c *Chunk, hash string) bool {
	return hash != "" && !adoptionProven(c, hash) && slices.ContainsFunc(c.VerifyEvents, func(ev VerifyEvent) bool {
		return !ev.OK && noteHas(ev.Note, damagedMark(hash))
	})
}

// sumForCheck reads a payload once for a check: an adopted one also for the records
// beside it.
func sumForCheck(c *Chunk, payload string, progress func(float64, string)) (payloadSums, error) {
	if !c.Adopted || c.Mirror {
		h, err := hashFileHex(payload)
		return payloadSums{SHA256: h}, err
	}
	return sumWithProgress(payload, "reading "+c.Name, progress)
}

func sumWithProgress(path, msg string, progress func(float64, string)) (payloadSums, error) {
	if progress == nil {
		return sumPayload(path, nil)
	}
	st, err := os.Stat(path)
	if err != nil {
		return payloadSums{}, err
	}
	return sumPayload(path, func(done int64) {
		progress(float64(done)/float64(max(st.Size(), 1)), progBytes(done, st.Size(), msg))
	})
}

// adoptProofOf judges the payload of a package on record. The records that need no key
// come first: when one settles it, the manifest is opened only with a key already
// named for this package, in case it disagrees.
func (a *App) adoptProofOf(c *Chunk, payload string, sums payloadSums, keys *adoptKeys, progress func(float64, string)) adoptProof {
	if sums.MD5 == "" { // a package Obelisk wrote: only its SHA-256 was taken
		var err error
		if sums, err = sumPayload(payload, nil); err != nil {
			return adoptProof{State: adoptUnverified, Reason: "it could not be read again: " + err.Error()}
		}
	}
	rec := adoptRecordsFor(payload)
	m, _, _, manErr := keys.readManifest(filepath.Dir(payload), c.Name, rec.note.keys, c.KeyRef, rec.settled(sums), progress)
	p := a.proveAdopted(payload, sums, rec, m, manErr, progress)
	if p.State == adoptUnverified && adoptionDamaged(c, sums.SHA256) {
		return adoptProof{State: adoptDamaged, Reason: "an earlier check found these same bytes damaged", Next: useAnotherCopy}
	}
	return p
}

const notAsRecorded = "it does not match the hash on record for this copy"

// checkAdoptedCopy is what Verify adds for an adopted package: sums is what was just
// read and want what the catalog recorded. A zero proof means the recorded hash
// settles the check.
func (a *App) checkAdoptedCopy(c *Chunk, payload string, sums payloadSums, want string, keys *adoptKeys, progress func(float64, string)) adoptProof {
	if !c.Adopted || c.Mirror || (sums.SHA256 == want && adoptionProven(c, want)) {
		return adoptProof{}
	}
	p := a.adoptProofOf(c, payload, sums, keys, progress)
	switch {
	case sums.SHA256 == want || p.State == adoptDamaged:
	case p.State == adoptVerified:
		p.Reason = "the file has changed since it was adopted, and now " + strings.TrimPrefix(p.Reason, "it ")
		p.Next = "If you repaired it, adopt this medium again"
	default:
		p.Reason, p.Next = notAsRecorded, useAnotherCopy
	}
	return p
}

// apply lays the check over Verify's own result: damage fails it, and a match nothing
// proves earns no credit.
func (p adoptProof) apply(at *CopyAt, ok, repairable bool) (bool, bool) {
	switch {
	case p.State == adoptDamaged:
		return false, p.Repairable
	case p.State == adoptUnverified && ok:
		at.Unproven = p.text()
	}
	return ok, repairable
}

// note is what the check adds to a verify event.
func (p adoptProof) note(hash string) string {
	switch p.State {
	case "":
		return ""
	case adoptVerified:
		return noteSep + p.Reason + noteSep + provenMark(hash)
	case adoptDamaged:
		return noteSep + p.Reason + noteSep + damagedMark(hash)
	}
	return noteSep + p.Reason
}

// checkReason is why a package check gave its copy no credit, with the next step, and
// empty when it did. failed is the check's own words for a failure.
func checkReason(p adoptProof, ok bool, credited int, why, failed string) string {
	switch {
	case ok && credited > 0:
		return ""
	case ok:
		return why
	case p.State == adoptDamaged:
		return p.text()
	case p.State != "" && strings.HasPrefix(failed, "hash mismatch"):
		return p.text()
	}
	return failed + ". Verify it again, and write a new copy if it still fails"
}

// ---- adopting a medium again ---------------------------------------------------------

// recordedCopy is a copy on record, with the payload hash it was written with.
type recordedCopy struct {
	c      *Chunk
	cp     Copy
	moved  bool // it has no ID, and its recorded folder on this volume is gone
	volume int  // the volume a check of it names, 0 when its copy ID finds it
}

// copyOnRecord finds the copy a candidate is: by its copy ID wherever it is mounted
// now, otherwise by place and name, otherwise as this volume's one copy of the same
// bytes whose recorded folder is no longer there. A folder with the ID of a verified
// copy that is still in its own place is a duplicate of it, and changes nothing there.
func (a *App) copyOnRecord(cand adoptCand, volumeID int, hash string) *recordedCopy {
	id, state := readCopyID(cand.dir)
	var found, gone []recordedCopy
	for _, r := range a.Store.packageCopies() {
		switch {
		case state == "ok":
			if r.cp.CopyID == id && !(r.credited() && heldElsewhere(r.cp, cand.dir)) {
				found = append(found, r)
			}
		case r.cp.VolumeID != volumeID || r.c.Name != cand.name:
		case normPath(r.cp.Path) == normPath(cand.dir):
			r.volume = volumeID
			found = append(found, r)
		case r.cp.CopyID == "" && r.cp.PayloadHash == hash && !a.Store.isUnregistered(volumeID):
			if _, err := os.Stat(r.cp.Path); errors.Is(err, fs.ErrNotExist) {
				r.volume, r.moved = volumeID, true
				gone = append(gone, r)
			}
		}
	}
	for i := range found {
		if found[i].cp.PayloadHash == hash {
			return &found[i]
		}
	}
	switch {
	case len(found) > 0:
		return &found[0]
	case len(gone) == 1:
		return &gone[0]
	}
	return nil
}

func (r *recordedCopy) credited() bool {
	return r.cp.VerifyOK != nil && *r.cp.VerifyOK && r.cp.Unidentified == ""
}

// heldElsewhere is whether the copy's recorded folder is another one than dir and
// holds the copy's ID now.
func heldElsewhere(cp Copy, dir string) bool {
	if normPath(cp.Path) == normPath(dir) {
		return false
	}
	id, state := readCopyID(cp.Path)
	return state == "ok" && id == cp.CopyID
}

// settledAt is whether adopting the same bytes again says nothing new about the copy.
func (r *recordedCopy) settledAt(dir, hash string) bool {
	return r.cp.PayloadHash == hash && r.credited() && normPath(r.cp.Path) == normPath(dir)
}

// recheckAdopted records what adopting a medium again found on the copy it already
// has. handled is false when the folder now holds other bytes that their own records
// prove: the old copy has lost its credit, and the caller records what is there now.
func (a *App) recheckAdopted(r *recordedCopy, cand adoptCand, mount string, sums payloadSums, keys *adoptKeys, progress func(float64, string)) (p adoptProof, handled bool, err error) {
	c := r.c
	at := CopyAt{Path: cand.dir, VolumeID: r.volume, Serial: driveSerialAt(mount), Partition: partitionIDAt(mount),
		Hash: sums.SHA256, Note: restoreNoteHash(cand.dir)}
	a.identifyRead(c, &at)
	ok, replaced := sums.SHA256 == r.cp.PayloadHash, false
	if ok {
		p = a.checkAdoptedCopy(c, cand.payloadPath, sums, r.cp.PayloadHash, keys, progress)
	} else {
		p = a.adoptProofOf(c, cand.payloadPath, sums, keys, progress)
		switch p.State {
		case adoptVerified:
			replaced = true
		case adoptUnverified:
			p = adoptProof{State: adoptDamaged, Reason: notAsRecorded, Next: useAnotherCopy}
		}
	}
	ok, repairable := p.apply(&at, ok, false)
	if r.moved {
		a.Store.moveCopy(c, r.cp, cand.dir)
	}
	now := time.Now().UTC()
	credited, why := a.Store.CreditPackageCheck(c, at, ok, repairable)
	note := "adopted again"
	if replaced {
		note += noteSep + "its folder now holds other bytes than this copy had"
	} else {
		note += p.note(sums.SHA256)
	}
	if credited == 0 {
		note += noteSep + "no copy was credited: " + why
	}
	if ok && credited > 0 {
		c.VerifiedAt = &now
	}
	a.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: ok, Path: cand.payloadPath, Note: note, Advisory: credited == 0})
	a.refreshChunkStatus(c)
	switch {
	case ok && credited > 0:
		p = adoptProof{State: adoptVerified, Reason: nonEmpty(p.Reason, "it matches the hash on record for this copy")}
	case ok && at.Unproven == "": // read correctly, but which copy it is was not settled
		p = adoptProof{State: adoptUnverified, Reason: why, Next: "Open the package to see its copies and what to do"}
	}
	return p, !replaced, a.Store.UpdateChunkErr(c)
}

// ---- restoring ---------------------------------------------------------------------

// openAdopted checks an adopted payload before a restore reads it. It returns the file
// to read: the payload itself, or a copy repaired in the folder work. Damage that
// cannot be repaired is refused, and a payload nothing proves comes with a warning.
func (a *App) openAdopted(c *Chunk, enc, work string, progress func(float64, string)) (file string, vals CopyValues, repaired bool, warn string, err error) {
	fail := func(err error) (string, CopyValues, bool, string, error) { return "", CopyValues{}, false, "", err }
	sums, err := sumWithProgress(enc, "checking "+c.Name, func(p float64, m string) { progress(0.05+0.1*p, m) })
	if err != nil {
		return fail(err)
	}
	all := recordedValues(c)
	i := slices.IndexFunc(all, func(v CopyValues) bool { return v.PayloadHash == sums.SHA256 })
	vals = all[max(i, 0)]
	if i >= 0 && adoptionProven(c, sums.SHA256) {
		return enc, vals, false, "", nil
	}
	p := a.adoptProofOf(c, enc, sums, a.newAdoptKeys(), func(_ float64, m string) { progress(0.15, m) })
	switch {
	case p.State == adoptDamaged && !p.Repairable:
		return fail(fmt.Errorf("%s is damaged, so nothing was restored: %s. %s", c.Name, p.Reason, p.Next))
	case p.State == adoptDamaged:
		progress(0.18, "par2 repair (on a copy)")
		bin, err := a.tool("par2")
		if err != nil {
			return fail(err)
		}
		copied, err := copyForRepair(enc, work, p.Set)
		if err != nil {
			return fail(fmt.Errorf("copying the package for repair: %w", err))
		}
		if err := run(bin, "", "repair", filepath.Join(work, filepath.Base(p.Set))); err != nil {
			return fail(fmt.Errorf("par2 repair failed: %v", err))
		}
		if p.Want != "" {
			if h, err := hashFileHex(copied); err != nil || h != p.Want {
				return fail(fmt.Errorf("%s is damaged, and what par2 repaired does not match the hash recorded when it was made. Nothing was restored. %s", c.Name, useAnotherCopy))
			}
		}
		return copied, vals, true, "", nil
	case i < 0 && (p.State != adoptVerified || len(all) > 1):
		return fail(fmt.Errorf("the payload at %s is not a copy of %s on record: its hash matches no copy on record", enc, c.Name))
	case p.State == adoptUnverified:
		warn = "This package is not verified: " + p.Reason + ". Check the restored files before you rely on them."
	}
	return enc, vals, false, warn, nil
}

// ---- segments -----------------------------------------------------------------------

var adoptSegment = regexp.MustCompile(`^(.+)\.seg\d{3,}$`)

// spannedPartsUnder names the spanned packages with a segment file under mount, flat
// or one folder deep. One part of a set cannot be adopted.
func spannedPartsUnder(mount string) []string {
	var names []string
	seen := map[string]bool{}
	for _, p := range append(filesNamed(mount, false, "", ""), filesNamed(mount, true, "", "")...) {
		if m := adoptSegment.FindStringSubmatch(filepath.Base(p)); m != nil && !seen[m[1]] {
			seen[m[1]] = true
			names = append(names, m[1])
		}
	}
	return names
}
