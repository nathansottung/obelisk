package main

// adopt_check.go — what an adopted package's bytes are checked against. A hash taken
// now proves nothing about what the package was when it was made, so an adopted copy
// earns credit only from something recorded then:
//
//  1. the manifest beside it, whose ciphertext_hash is the SHA-256 of the payload as
//     stored, plain or encrypted. Every manifest format has had it. A private
//     medium's manifest is encrypted and is read only with its key here.
//  2. otherwise the par2 set beside it, which records the payload's length and MD5.
//     That is the same comparison `par2 verify` makes on an undamaged file, and it
//     needs no key and no second program. The par2 tool runs only on a payload known
//     to be damaged, to say whether the set can repair it.
//
// Everything here only reads the medium.

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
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
	Want       string // the payload's true SHA-256, when a manifest gives it
	Repairable bool   // damaged, and the par2 set beside it can repair it
}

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

// proveAdopted checks a payload already read (sums; MD5 may be empty, and is then
// read when it is needed) against its manifest, or failing that its par2 set.
// manErr is why a manifest that is there could not be read.
func (a *App) proveAdopted(payload string, sums payloadSums, m map[string]any, manErr error, progress func(float64, string)) (adoptProof, error) {
	base := filepath.Base(payload)
	wants := manifestPayloadHashes(m, base)
	for _, want := range wants {
		if want == sums.SHA256 {
			return adoptProof{State: adoptVerified, Reason: "it matches the hash in its manifest", Want: want}, nil
		}
	}
	set := par2EntryFor(payload)
	if set.File != "" && sums.MD5 == "" {
		var err error
		if sums, err = sumPayload(payload, nil); err != nil {
			return adoptProof{}, err
		}
	}
	intact := set.File != "" && set.MD5 == sums.MD5 && set.Size == sums.Size
	if len(wants) > 0 {
		if intact {
			return adoptProof{State: adoptUnverified,
				Reason: "its manifest and its par2 set disagree: the hash in the manifest does not match, and the par2 set finds no damage. They may come from two builds"}, nil
		}
		p := a.damagedProof(payload, set, "it does not match the hash in its manifest", progress)
		p.Want = wants[0]
		return p, nil
	}
	if intact {
		return adoptProof{State: adoptVerified, Reason: "it matches the checksum in its par2 set"}, nil
	}
	if set.File != "" {
		return a.damagedProof(payload, set, "it does not match the checksum in its par2 set", progress), nil
	}
	why := "there is no manifest with its hash"
	if manErr != nil {
		why = "its manifest could not be read (" + manErr.Error() + ")"
	}
	return adoptProof{State: adoptUnverified, Reason: why + " and no par2 set for it, so nothing recorded when it was made can show it is intact"}, nil
}

func (a *App) damagedProof(payload string, set par2Entry, why string, progress func(float64, string)) adoptProof {
	p := adoptProof{State: adoptDamaged}
	if set.File == "" {
		p.Reason = why + ". There is no par2 set for it, so it cannot be repaired"
		return p
	}
	can, err := a.par2RepairCheck(set.File, progress)
	switch {
	case err != nil:
		p.Reason = why + ". Obelisk could not tell whether par2 can repair it: " + err.Error()
	case can:
		p.Repairable = true
		p.Reason = why + ". Its par2 set can repair it"
	default:
		p.Reason = why + ". Its par2 set cannot repair this much damage"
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

// ---- reading a par2 set ---------------------------------------------------------

// par2Entry is what a par2 set records about one file it protects. File is the par2
// file it was read from, empty when no set describes the payload.
type par2Entry struct {
	File string
	MD5  string
	Size int64
}

var (
	par2Magic    = []byte("PAR2\x00PKT")
	par2FileDesc = []byte("PAR 2.0\x00FileDesc")
)

// par2EntryFor finds the payload's entry, by its file name, in the par2 files beside
// it. A set that protects only other files says nothing about this one.
func par2EntryFor(payload string) par2Entry {
	base := filepath.Base(payload)
	stem := strings.TrimSuffix(strings.TrimSuffix(base, ".gpg"), ".tar")
	files := filesNamed(filepath.Dir(payload), false, base+".", ".par2")
	for _, p := range filesNamed(filepath.Dir(payload), false, stem+".", ".par2") {
		if !strings.HasPrefix(filepath.Base(p), base+".") {
			files = append(files, p) // a set made by hand as NAME.par2
		}
	}
	for _, p := range files {
		if e, ok := readPar2Entry(p, base); ok {
			return e
		}
	}
	return par2Entry{}
}

// readPar2Entry reads one par2 file's packets up to the one that describes name. Each
// packet carries its own MD5, so a damaged description is never believed; the same
// descriptions are repeated in every file of a set.
func readPar2Entry(path, name string) (par2Entry, bool) {
	f, err := os.Open(path)
	if err != nil {
		return par2Entry{}, false
	}
	defer f.Close()
	// Header: magic 8, packet length 8, packet MD5 16, set ID 16, type 16.
	// Description body: file ID 16, file MD5 16, first-16k MD5 16, length 8, name.
	const header, described, maxName = 64, 56, 1 << 16
	var h [header]byte
	for {
		if _, err := io.ReadFull(f, h[:]); err != nil || !bytes.Equal(h[:8], par2Magic) {
			return par2Entry{}, false
		}
		size := binary.LittleEndian.Uint64(h[8:16])
		if size < header || size%4 != 0 || size > 1<<62 {
			return par2Entry{}, false
		}
		n := int64(size - header)
		if !bytes.Equal(h[48:64], par2FileDesc) || n < described || n > described+maxName {
			if _, err := f.Seek(n, io.SeekCurrent); err != nil {
				return par2Entry{}, false
			}
			continue
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(f, body); err != nil {
			return par2Entry{}, false
		}
		sum := md5.New()
		sum.Write(h[32:])
		sum.Write(body)
		if !bytes.Equal(sum.Sum(nil), h[16:32]) {
			continue
		}
		if string(bytes.TrimRight(body[described:], "\x00")) != name {
			continue
		}
		return par2Entry{File: path, MD5: hex.EncodeToString(body[16:32]),
			Size: int64(binary.LittleEndian.Uint64(body[48:56]))}, true
	}
}

// ---- verifying a package adopted earlier ------------------------------------------

// provenMark is in the note of the passing check that proved an adopted payload. With
// it, a later match with the recorded hash is enough; without it (a package adopted
// before this check) the recorded hash is only what was on the medium that day.
func provenMark(hash string) string { return "proven sha256 " + hash }

func adoptionProven(c *Chunk, hash string) bool {
	if hash == "" {
		return false
	}
	for _, ev := range c.VerifyEvents {
		if ev.OK && !ev.Advisory && strings.Contains(ev.Note, provenMark(hash)) {
			return true
		}
	}
	return false
}

// checkAdoptedCopy is what Verify adds for an adopted package: hash is what was just
// read and want what the catalog recorded. A zero proof means the recorded hash
// settles the check.
func (a *App) checkAdoptedCopy(c *Chunk, payload, hash, want string) adoptProof {
	if !c.Adopted || c.Mirror || adoptionProven(c, want) {
		return adoptProof{}
	}
	m, _, _, manErr := a.readAdoptManifest(filepath.Dir(payload), c.Name)
	p, err := a.proveAdopted(payload, payloadSums{SHA256: hash}, m, manErr, nil)
	if err != nil {
		return adoptProof{State: adoptUnverified, Reason: "it could not be read again: " + err.Error()}
	}
	if p.State == adoptVerified && hash != want && p.Want != want {
		p.Reason = "the file has changed since it was adopted, and now " + strings.TrimPrefix(p.Reason, "it ") + ". If you repaired it, adopt this medium again"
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
		at.Unproven = p.Reason
	}
	return ok, repairable
}

// note is what the check adds to a verify event.
func (p adoptProof) note(hash string) string {
	switch p.State {
	case "":
		return ""
	case adoptVerified:
		return " · " + p.Reason + " · " + provenMark(hash)
	}
	return " · " + p.Reason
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
