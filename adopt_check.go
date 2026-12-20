package main

// adopt_check.go — what an adopted package's bytes are checked against. A hash taken
// now proves nothing about what the package was when it was made, so an adopted copy
// earns credit only from the records made with it: the payload hash in its manifest,
// the same hash in its RESTORE.txt, and the MD5 and length in its par2 set. Each counts
// only if it names this very payload file, and all that are there must agree.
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
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// What the check of an adopted payload found.
const (
	adoptVerified   = "verified"
	adoptUnverified = "not_verified" // its records do not settle it, or there are none
	adoptDamaged    = "damaged"      // it matches no record made with it
)

// adoptProof is the result of checking one adopted payload. The zero value means no
// check applied.
type adoptProof struct {
	State      string
	Reason     string // plain words for the user
	Next       string // what the user can do about it
	Want       string // a damaged payload's true SHA-256, when a record gives it
	Repairable bool   // damaged, and the par2 set beside it can repair it
}

func (p adoptProof) text() string {
	if p.Next == "" {
		return p.Reason
	}
	return p.Reason + ". " + p.Next
}

const useByHand = "Use another copy if you have one, or restore it by hand as its RESTORE.txt says and check the files yourself"

// payloadSums is what one read of a payload gives.
type payloadSums struct {
	SHA256, MD5 string
	Size        int64
}

// sumPayload reads the payload once for both the catalog's hash and par2's.
func sumPayload(path string) (payloadSums, error) {
	f, err := os.Open(path)
	if err != nil {
		return payloadSums{}, err
	}
	defer f.Close()
	sha, md := sha256.New(), md5.New()
	n, err := io.CopyBuffer(io.MultiWriter(sha, md), f, make([]byte, 8<<20))
	if err != nil {
		return payloadSums{}, err
	}
	return payloadSums{SHA256: hex.EncodeToString(sha.Sum(nil)), MD5: hex.EncodeToString(md.Sum(nil)), Size: n}, nil
}

// sumForCheck is the read a check of a package makes: one that Obelisk wrote needs only
// its SHA-256.
func sumForCheck(c *Chunk, payload string) (payloadSums, error) {
	if !c.Adopted || c.Mirror {
		h, err := hashFileHex(payload)
		return payloadSums{SHA256: h}, err
	}
	return sumPayload(payload)
}

// ---- the records ------------------------------------------------------------------

// manifestHash is the SHA-256 a manifest records for the payload file named base, or
// "". The builds before payload_file named every payload NAME.tar.gpg.
func manifestHash(m map[string]any, base string) string {
	if alg, _ := m["hash_alg"].(string); alg != "" && !strings.EqualFold(alg, "SHA256") {
		return ""
	}
	named, _ := m["payload_file"].(string)
	if named != base && (named != "" || !strings.HasSuffix(base, ".tar.gpg")) {
		return ""
	}
	stem := strings.TrimSuffix(strings.TrimSuffix(base, ".gpg"), ".tar")
	if name, _ := m["name"].(string); name != "" && !strings.EqualFold(name, stem) {
		return "" // another package's, put under this name
	}
	h, _ := m["ciphertext_hash"].(string)
	if b, err := hex.DecodeString(h); err != nil || len(b) != sha256.Size {
		return ""
	}
	return strings.ToLower(h)
}

// adoptNote is what the RESTORE.txt beside a payload records of it: its SHA-256 and the
// key it needs.
type adoptNote struct{ hash, key string }

var (
	adoptNoteFile = regexp.MustCompile(`(?m)^\s*par2 verify (\S.*?)\.par2\s*$`)
	adoptNoteHash = regexp.MustCompile(`(?m)^Integrity \(SHA256\): +(?:ciphertext|payload) ([0-9a-f]{64})\b`)
	adoptNoteKey  = regexp.MustCompile(`\bkey (K-[0-9A-Za-z]+)`)
)

// readAdoptNote reads the RESTORE.txt beside payload. One that gives the steps for
// another file says nothing about this one.
func readAdoptNote(payload string) adoptNote {
	f, err := os.Open(filepath.Join(filepath.Dir(payload), "RESTORE.txt"))
	if err != nil {
		return adoptNote{}
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	first := func(re *regexp.Regexp) string {
		if m := re.FindSubmatch(b); m != nil {
			return string(m[1])
		}
		return ""
	}
	if first(adoptNoteFile) != filepath.Base(payload) {
		return adoptNote{}
	}
	return adoptNote{hash: first(adoptNoteHash), key: first(adoptNoteKey)}
}

// adoptPar2Entry is what a par2 set records about one file it protects, and the par2
// file it was read from.
type adoptPar2Entry struct {
	File, MD5 string
	Size      int64
}

var (
	adoptPar2Magic    = []byte("PAR2\x00PKT")
	adoptPar2FileDesc = []byte("PAR 2.0\x00FileDesc")
)

// adoptPar2For is each different description of the payload, by its file name, in the
// par2 files beside it.
func adoptPar2For(payload string) []adoptPar2Entry {
	base := filepath.Base(payload)
	files := filesNamed(filepath.Dir(payload), false, base+".", ".par2")
	stem := strings.TrimSuffix(strings.TrimSuffix(base, ".gpg"), ".tar")
	for _, p := range filesNamed(filepath.Dir(payload), false, stem+".", ".par2") {
		if !slices.Contains(files, p) {
			files = append(files, p) // a set made by hand as NAME.par2
		}
	}
	var out []adoptPar2Entry
	for _, p := range files {
		e, ok := readAdoptPar2(p, base)
		if ok && !slices.ContainsFunc(out, func(x adoptPar2Entry) bool { return x.MD5 == e.MD5 && x.Size == e.Size }) {
			out = append(out, e)
		}
	}
	return out
}

// readAdoptPar2 reads one par2 file's packets up to the one that describes name. Each
// packet carries its own MD5, so a damaged description is never believed; the same
// descriptions are repeated in every file of a set.
func readAdoptPar2(path, name string) (adoptPar2Entry, bool) {
	f, err := os.Open(path)
	if err != nil {
		return adoptPar2Entry{}, false
	}
	defer f.Close()
	// Header: magic 8, packet length 8, packet MD5 16, set ID 16, type 16.
	// Description body: file ID 16, file MD5 16, first-16k MD5 16, length 8, name.
	const header, described, maxName = 64, 56, 1 << 16
	var h [header]byte
	for {
		if _, err := io.ReadFull(f, h[:]); err != nil || !bytes.Equal(h[:8], adoptPar2Magic) {
			return adoptPar2Entry{}, false
		}
		size := binary.LittleEndian.Uint64(h[8:16])
		if size < header || size%4 != 0 || size > 1<<62 {
			return adoptPar2Entry{}, false
		}
		n := int64(size - header)
		if !bytes.Equal(h[48:64], adoptPar2FileDesc) || n < described || n > described+maxName {
			if _, err := f.Seek(n, io.SeekCurrent); err != nil {
				return adoptPar2Entry{}, false
			}
			continue
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(f, body); err != nil {
			return adoptPar2Entry{}, false
		}
		sum := md5.Sum(append(bytes.Clone(h[32:]), body...))
		if bytes.Equal(sum[:], h[16:32]) && string(bytes.TrimRight(body[described:], "\x00")) == name {
			return adoptPar2Entry{File: path, MD5: hex.EncodeToString(body[16:32]),
				Size: int64(binary.LittleEndian.Uint64(body[48:56]))}, true
		}
	}
}

// adoptKeyRefs is the keys to try on an encrypted manifest: the ones named for the
// package first and then, with all, every other key the catalog or a keystore has (a
// fresh catalog knows none).
func (a *App) adoptKeyRefs(all bool, named ...string) []string {
	var refs []string
	add := func(ref string) {
		if ref != "" && !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	for _, ref := range named {
		add(ref)
	}
	if !all {
		return refs
	}
	for _, k := range a.Store.KeyMetas() {
		add(k.Ref)
	}
	if cfg, err := a.LoadConfig(); err == nil {
		for _, p := range cfg.KeystorePaths {
			if ks, err := readStore(p); err == nil {
				for _, k := range ks.Keys {
					ref, _ := k["key_ref"].(string)
					add(ref)
				}
			}
		}
	}
	return refs
}

// ---- the check ----------------------------------------------------------------------

// proveAdopted judges a payload already read by every record there is of it. manErr is
// why a manifest that is there could not be read.
func (a *App) proveAdopted(payload string, sums payloadSums, note adoptNote, sets []adoptPar2Entry, m map[string]any, manErr error, progress func(float64, string)) adoptProof {
	var yes, no, hashes []string
	judge := func(what string, matches bool) {
		if matches {
			yes = append(yes, what)
		} else {
			no = append(no, what)
		}
	}
	record := func(what, hash string) {
		if hash != "" {
			judge(what, hash == sums.SHA256)
			if !slices.Contains(hashes, hash) {
				hashes = append(hashes, hash)
			}
		}
	}
	record("the hash in its manifest", manifestHash(m, filepath.Base(payload)))
	record("the hash in its RESTORE.txt", note.hash)
	for _, e := range sets {
		judge("the checksum in its par2 set", e.MD5 == sums.MD5 && e.Size == sums.Size)
	}
	switch {
	case len(yes) > 0 && slices.Equal(yes, no):
		return adoptProof{State: adoptUnverified, Reason: "its records disagree: the par2 files beside it are from more than one build", Next: useByHand}
	case len(yes) > 0 && len(no) > 0:
		return adoptProof{State: adoptUnverified, Reason: "its records disagree: it matches " + yes[0] + " and does not match " + no[0],
			Next: "Use another copy if you have one, or restore this one, check its files yourself and package them again"}
	case len(yes) > 0:
		return adoptProof{State: adoptVerified, Reason: "it matches " + yes[0]}
	case len(no) > 0:
		p := adoptProof{State: adoptDamaged, Reason: "it does not match " + no[0]}
		if len(hashes) == 1 {
			p.Want = hashes[0]
		}
		return a.addRepair(p, payload, sets, progress)
	}
	p := adoptProof{State: adoptUnverified, Reason: "no manifest, RESTORE.txt or par2 set that could be read is for this file, so nothing recorded when it was made shows what it should be",
		Next: "If you have its records, put them back beside it and verify it. Package its files again if not: without them it can never count as a copy"}
	if manErr != nil {
		p.Reason = "its manifest could not be read (" + manErr.Error() + "), and no RESTORE.txt or par2 set for this file shows what it should be"
		if note.key != "" {
			p.Next = "Connect a keystore that holds key " + note.key + ", then verify it"
		} else if errors.Is(manErr, errNoManifestKey) {
			p.Next = "Connect the keystore that holds its key, then verify it"
		}
	}
	return p
}

// addRepair says whether the par2 set can repair a damaged payload, and how. A restore
// in the app uses only the set named after the payload, and needs the true hash.
func (a *App) addRepair(p adoptProof, payload string, sets []adoptPar2Entry, progress func(float64, string)) adoptProof {
	p.Next = useByHand
	switch len(sets) {
	case 0:
		p.Reason += ", and there is no par2 set to repair it"
		return p
	case 1:
	default:
		p.Reason += ", and the par2 files beside it are from more than one build, so which would repair it is not known"
		return p
	}
	if progress != nil {
		progress(0, "checking whether par2 can repair it")
	}
	can, err := a.par2RepairCheck(sets[0].File)
	switch {
	case err != nil:
		p.Reason += ", and Obelisk could not tell whether par2 can repair it (" + err.Error() + ")"
	case !can:
		p.Reason += ", and its par2 set cannot repair this much damage"
	default:
		p.Repairable = true
		p.Reason += ", and its par2 set can repair it"
		p.Next = "Copy its folder to another drive, run par2 repair " + filepath.Base(sets[0].File) + " in that copy, then adopt the copy"
		if p.Want != "" && sets[0].File == payload+".par2" {
			p.Next = "Restoring it repairs a copy and leaves this medium as it is"
		}
	}
	return p
}

// par2RepairCheck asks par2 whether the set can repair the damaged payload beside it.
// `par2 verify` writes nothing: it exits 1 when repair is possible and 2 when not.
func (a *App) par2RepairCheck(set string) (bool, error) {
	bin, err := a.tool("par2")
	if err != nil {
		return false, err
	}
	err = helperCommand(bin, "verify", set).Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && (exit.ExitCode() == 1 || exit.ExitCode() == 2) {
		return exit.ExitCode() == 1, nil
	}
	return false, fmt.Errorf("par2 gave no clear answer: %v", err)
}

// ---- packages on record ---------------------------------------------------------------

// provenMark is in the note of the passing check that proved an adopted payload. With
// it, a later match with the recorded hash is enough; without it (a package adopted
// before this check) the recorded hash is only what was on the medium that day.
func provenMark(hash string) string { return "proven sha256 " + hash }

// adoptNoteSep is between the parts of an event's note. The mark is a whole part.
const adoptNoteSep = " · "

// adoptedBeforeCheck is the note of an adoption that only hashed the payload.
const adoptedBeforeCheck = "adopt: payload hashed"

func adoptionProven(c *Chunk, hash string) bool {
	return hash != "" && slices.ContainsFunc(c.VerifyEvents, func(ev VerifyEvent) bool {
		return ev.OK && !ev.Advisory && slices.Contains(strings.Split(ev.Note, adoptNoteSep), provenMark(hash))
	})
}

// adoptedUnchecked is whether the package's hash may be of bytes that were already
// damaged: it was adopted before this check, and nothing has proven it since.
func adoptedUnchecked(c *Chunk) bool {
	return c.Adopted && !adoptionProven(c, c.EncHash) &&
		slices.ContainsFunc(c.VerifyEvents, func(ev VerifyEvent) bool { return ev.Note == adoptedBeforeCheck })
}

// checkAdoptedCopy is what Verify adds for an adopted package: sums is what was just
// read and want what the catalog recorded. A zero proof means the recorded hash settles
// it. When a record that needs no key settles it, the manifest is opened only with a
// key named for the package, in case it disagrees; with no key on record, every key is
// tried and the one that opens it is recorded.
func (a *App) checkAdoptedCopy(c *Chunk, payload string, sums payloadSums, want string, progress func(float64, string)) adoptProof {
	noKey := c.Encrypted && c.KeyRef == ""
	proven := sums.SHA256 == want && adoptionProven(c, want)
	if !c.Adopted || c.Mirror || (proven && !noKey) {
		return adoptProof{}
	}
	note, sets := readAdoptNote(payload), adoptPar2For(payload)
	settled := a.proveAdopted(payload, sums, note, sets, nil, nil, nil).State == adoptVerified
	m, kr, _, manErr := a.readAdoptManifest(filepath.Dir(payload), c.Name, a.adoptKeyRefs(!settled || noKey, note.key, c.KeyRef), progress)
	if noKey && kr != "" && manifestHash(m, filepath.Base(payload)) == sums.SHA256 {
		a.Store.RecordAdoptedKey(c, want, kr) // without it the package could not be restored
	}
	if proven {
		return adoptProof{}
	}
	p := a.proveAdopted(payload, sums, note, sets, m, manErr, progress)
	if enc, said := m["encrypted"].(bool); said && !enc && c.Encrypted && p.State == adoptDamaged {
		p.Next = "An older version recorded it as encrypted, which it is not, so Obelisk cannot restore it. " + useByHand
	} else if c.Encrypted && c.KeyRef == "" && p.State == adoptDamaged {
		p.Next = "No key is on record for it, so Obelisk cannot restore it. " + useByHand
	}
	switch {
	case sums.SHA256 == want || p.State == adoptDamaged:
	case p.State == adoptVerified:
		p.Reason, p.Next = "the file has changed since it was adopted, and now matches its own records", "Adopt this medium again if the file that is there now is not listed yet"
	case adoptionProven(c, want):
		p.Reason, p.Next = "it does not match the hash on record", useByHand
	default:
		p.Reason = "the file has changed since it was adopted, and nothing recorded when it was made says which is right"
		p.Next = "Adopt this medium again if the file that is there now is not listed yet"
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

// settled is whether what was read is known to be the package's own data, so that its
// repair files are worth checking.
func (p adoptProof) settled() bool { return p.State == "" || p.State == adoptVerified }

// note is what the check adds to an event.
func (p adoptProof) note(hash string) string {
	switch p.State {
	case "":
		return ""
	case adoptVerified:
		return adoptNoteSep + p.Reason + adoptNoteSep + provenMark(hash)
	}
	return adoptNoteSep + p.Reason
}

// lostCredit is why a check gave an adopted copy no credit and what to do next, or "".
// ok is whether the data passed; what its repair files lack is told apart from this.
func (p adoptProof) lostCredit(ok bool, credited int, why string) string {
	switch {
	case ok && credited == 0 && strings.HasPrefix(why, noCopyRead+". "): // an adopted one, already proven or not
		return why
	case p.State == "" || (ok && credited > 0):
		return ""
	case ok:
		return why
	case credited == 0 && strings.HasPrefix(why, noCopyRead):
		return p.Reason + ". This result changed no record: " + why
	}
	return p.text()
}

// recordsGive compares hash, of data read from payload or repaired from it, with the
// hashes the manifest and RESTORE.txt beside payload give. named: one of them matches.
// clean: none differs either, and they are this package's records, not those of another
// one with its name. The folder is this package's when the catalog recorded hash itself;
// or the tar hash its manifest gives; or, with no tar hash to compare, was, the hash of
// payload as it is.
func (a *App) recordsGive(c *Chunk, payload, was, hash string) (named, clean bool) {
	note := readAdoptNote(payload)
	m, _, _, _ := a.readAdoptManifest(filepath.Dir(payload), c.Name, a.adoptKeyRefs(false, note.key, c.KeyRef), nil)
	inManifest := manifestHash(m, filepath.Base(payload))
	tar := ""
	if inManifest != "" {
		tar, _ = m["tar_hash"].(string)
	}
	all := recordedValues(c)
	has := func(match func(CopyValues) bool) bool { return slices.ContainsFunc(all, match) }
	// The payload of a plain package is its tar.
	ours := has(func(v CopyValues) bool { return v.PayloadHash == hash || v.TarHash == hash })
	if tar != "" && has(func(v CopyValues) bool { return v.TarHash != "" }) {
		ours = ours || has(func(v CopyValues) bool { return strings.EqualFold(v.TarHash, tar) })
	} else {
		ours = ours || has(func(v CopyValues) bool { return v.PayloadHash == was })
	}
	named = hash != "" && (hash == inManifest || hash == note.hash)
	return named, named && ours && (inManifest == "" || inManifest == hash) && (note.hash == "" || note.hash == hash)
}

// foundDamaged is whether the last check of a current copy found its data bad.
func foundDamaged(c *Chunk) bool {
	return slices.ContainsFunc(c.Copies, func(cp Copy) bool {
		return !cp.Superseded && cp.VerifyOK != nil && !*cp.VerifyOK && !cp.repairFilesLost()
	})
}

const unprovenRestore = "Nothing has shown this copy to be intact, so some restored files may be damaged. Check them before you rely on them, and verify the package to see why."

const damagedRestore = "The last check found this copy damaged, so some restored files may be damaged. Check them before you rely on them."
