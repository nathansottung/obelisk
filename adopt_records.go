package main

// adopt_records.go — reading what was recorded beside a package when it was made: its
// par2 set, its RESTORE.txt and its manifest. The medium may have been written by
// someone else, so every read is bounded and nothing is written.

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// adoptRecords is what lies beside a payload that needs no key.
type adoptRecords struct {
	note adoptNote
	par2 adoptPar2
}

func adoptRecordsFor(payload string) adoptRecords {
	return adoptRecords{note: readAdoptNote(filepath.Dir(payload), payloadStem(filepath.Base(payload))), par2: adoptPar2For(payload)}
}

// settled is whether a record that needs no key already matches the payload.
func (r adoptRecords) settled(sums payloadSums) bool {
	return r.note.hash == sums.SHA256 || r.par2.matches(sums)
}

func payloadStem(base string) string {
	return strings.TrimSuffix(strings.TrimSuffix(base, ".gpg"), ".tar")
}

// ---- the par2 set ---------------------------------------------------------------

// par2Entry is what a par2 set records about one file it protects. File is the par2
// file it was read from.
type par2Entry struct {
	File string
	MD5  string
	Size int64
}

// adoptPar2 is what the par2 files beside a payload say about it.
type adoptPar2 struct {
	entries  []par2Entry // each different description of the payload
	files    int         // par2 files that are there
	readable bool        // some file's description could be read, this one's or another's
}

// matches is whether any description fits: a stale par2 file left beside the good ones
// does not make a payload damaged.
func (s adoptPar2) matches(sums payloadSums) bool {
	return slices.ContainsFunc(s.entries, func(e par2Entry) bool { return e.MD5 == sums.MD5 && e.Size == sums.Size })
}

var (
	adoptPar2Magic    = []byte("PAR2\x00PKT")
	adoptPar2FileDesc = []byte("PAR 2.0\x00FileDesc")
)

// par2VolSuffix is what par2 adds to a set's name for each of its files.
var par2VolSuffix = regexp.MustCompile(`(?i)(\.vol\d+[+-]\d+)?\.par2$`)

// adoptPar2For finds the payload's descriptions, by its file name, in the par2 files
// beside it. A set that protects only other files says nothing about this one.
func adoptPar2For(payload string) adoptPar2 {
	base := filepath.Base(payload)
	files := filesNamed(filepath.Dir(payload), false, base+".", ".par2")
	for _, p := range filesNamed(filepath.Dir(payload), false, payloadStem(base)+".", ".par2") {
		if !strings.HasPrefix(filepath.Base(p), base+".") {
			files = append(files, p) // a set made by hand as NAME.par2
		}
	}
	out := adoptPar2{files: len(files)}
	for _, p := range files {
		e, found, readable := readPar2Entry(p, base)
		out.readable = out.readable || readable
		if found && !out.matches(payloadSums{MD5: e.MD5, Size: e.Size}) {
			out.entries = append(out.entries, e)
		}
	}
	return out
}

// readPar2Entry reads one par2 file's packets up to the one that describes name. Each
// packet carries its own MD5, so a damaged description is never believed, and reading
// goes on at the next packet after a damaged one. readable is whether any file's
// description was found whole.
func readPar2Entry(path, name string) (e par2Entry, found, readable bool) {
	f, err := os.Open(path)
	if err != nil {
		return par2Entry{}, false, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return par2Entry{}, false, false
	}
	// Header: magic 8, packet length 8, packet MD5 16, set ID 16, type 16.
	// Description body: file ID 16, file MD5 16, first-16k MD5 16, length 8, name.
	const header, described, maxName = 64, 56, 1 << 16
	var h [header]byte
	search := int64(256 << 20) // how much to look through for a packet after damage
	for pos := int64(0); pos+header <= st.Size(); {
		if _, err := f.ReadAt(h[:], pos); err != nil {
			return par2Entry{}, false, readable
		}
		size := binary.LittleEndian.Uint64(h[8:16])
		isDesc := bytes.Equal(h[48:64], adoptPar2FileDesc)
		whole := bytes.Equal(h[:8], adoptPar2Magic) && size >= header && size%4 == 0 && size <= uint64(st.Size()-pos) &&
			(!isDesc || (size >= header+described && size <= header+described+maxName))
		if whole && !isDesc {
			pos += int64(size)
			continue
		}
		if whole {
			body := make([]byte, size-header)
			if _, err := f.ReadAt(body, pos+header); err != nil {
				return par2Entry{}, false, readable
			}
			sum := md5.New()
			sum.Write(h[32:])
			sum.Write(body)
			if bytes.Equal(sum.Sum(nil), h[16:32]) {
				readable = true
				if string(bytes.TrimRight(body[described:], "\x00")) == name {
					return par2Entry{File: path, MD5: hex.EncodeToString(body[16:32]),
						Size: int64(binary.LittleEndian.Uint64(body[48:56]))}, true, true
				}
				pos += int64(size)
				continue
			}
		}
		if pos = nextPar2Packet(f, pos+1, &search); pos < 0 {
			break
		}
	}
	return par2Entry{}, false, readable
}

// nextPar2Packet is where the next packet starts at or after from, or -1. budget is how
// many bytes may still be looked through.
func nextPar2Packet(f io.ReaderAt, from int64, budget *int64) int64 {
	buf := make([]byte, 1<<20)
	for *budget > 0 {
		n, err := f.ReadAt(buf, from)
		if i := bytes.Index(buf[:n], adoptPar2Magic); i >= 0 {
			*budget -= int64(i + 1)
			return from + int64(i)
		}
		if err != nil {
			return -1
		}
		step := int64(n - len(adoptPar2Magic) + 1) // a packet's start may lie across two reads
		from += step
		*budget -= step
	}
	return -1
}

// ---- RESTORE.txt ------------------------------------------------------------------

// The most that is read of a file on a medium someone else may have written.
const (
	maxAdoptNote     = 1 << 20
	maxAdoptManifest = 512 << 20
)

// readCapped reads a file of at most limit bytes.
func readCapped(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(b)) > limit {
		return nil, fmt.Errorf("%s is larger than %d MiB, so it was not read", filepath.Base(path), limit>>20)
	}
	return b, err
}

// adoptNote is what a package's RESTORE.txt records: the SHA-256 of the payload as
// stored, and each key it names.
type adoptNote struct {
	hash string
	keys []string
}

var (
	adoptNoteTitle = regexp.MustCompile(`\AHOW TO RESTORE ([^\r\n]+?)(?: +\(SPANNED[^\r\n]*)?\r?\n`)
	adoptNoteHash  = regexp.MustCompile(`(?m)^Integrity \(SHA256\): +(?:ciphertext|payload) ([0-9a-f]{64})\b`)
	adoptNoteKey   = regexp.MustCompile(`(?:key|labelled)\s+(K-[0-9A-Za-z]+)`)
)

// readAdoptNote reads the RESTORE.txt in dir. One written for another package (a
// medium's root may hold several) says nothing about this one.
func readAdoptNote(dir, name string) adoptNote {
	b, err := readCapped(filepath.Join(dir, "RESTORE.txt"), maxAdoptNote)
	if err != nil {
		return adoptNote{}
	}
	if t := adoptNoteTitle.FindSubmatch(b); t == nil || string(t[1]) != name {
		return adoptNote{}
	}
	var n adoptNote
	if h := adoptNoteHash.FindSubmatch(b); h != nil {
		n.hash = string(h[1])
	}
	for _, k := range adoptNoteKey.FindAllSubmatch(b, -1) {
		if ref := string(k[1]); !slices.Contains(n.keys, ref) {
			n.keys = append(n.keys, ref)
		}
	}
	return n
}

// ---- the manifest -------------------------------------------------------------------

// adoptKeyNeeded says which key opens a manifest, by its reference only.
type adoptKeyNeeded struct{ ref string }

func (e adoptKeyNeeded) Error() string {
	return "it needs key " + e.ref + ", which no keystore here holds"
}

// maxAdoptKeys is how many keys are tried on one manifest when nothing names its key:
// each try runs gpg once and takes about a second.
const maxAdoptKeys = 10

// adoptKeys is the keys one job may try, read from the keystores once.
type adoptKeys struct {
	app    *App
	loaded bool
	refs   []string
	pass   map[string]string
	last   string // the key that opened a manifest last, tried first on the next
}

func (a *App) newAdoptKeys() *adoptKeys { return &adoptKeys{app: a} }

func (k *adoptKeys) load() {
	if k.loaded {
		return
	}
	k.loaded, k.pass = true, map[string]string{}
	cfg, err := k.app.LoadConfig()
	if err != nil {
		return
	}
	conflict := map[string]bool{}
	for _, p := range cfg.KeystorePaths {
		for _, file := range []string{p, p + keystorePrevSuffix} {
			if _, err := os.Lstat(file); err != nil {
				continue
			}
			ks, err := k.app.readExistingKeystore(file, false)
			if err != nil {
				continue
			}
			for _, key := range ks.Keys {
				ref, _ := key["key_ref"].(string)
				pass, _ := key["passphrase"].(string)
				if ref == "" || pass == "" {
					continue
				}
				if have, ok := k.pass[ref]; !ok {
					k.pass[ref] = pass
					k.refs = append(k.refs, ref)
				} else if have != pass {
					conflict[ref] = true // which is right is not known, so neither is used
				}
			}
		}
	}
	for ref := range conflict {
		delete(k.pass, ref)
	}
}

// readManifest loads NAME.manifest.json, or decrypts NAME.manifest.json.gpg. named is
// the keys the package's RESTORE.txt names and recorded the one the catalog has for
// it. With settled, the check does not depend on the manifest, and only those are tried.
func (k *adoptKeys) readManifest(dir, name string, named []string, recorded string, settled bool, progress func(float64, string)) (m map[string]any, keyRef string, found bool, err error) {
	b, e := readCapped(filepath.Join(dir, name+".manifest.json"), maxAdoptManifest)
	switch {
	case e == nil:
		if e := json.Unmarshal(b, &m); e != nil {
			return nil, "", true, fmt.Errorf("manifest is not valid JSON: %w", e)
		}
		return m, "", true, nil
	case !errors.Is(e, fs.ErrNotExist):
		return nil, "", true, e
	}
	encPath := filepath.Join(dir, name+".manifest.json.gpg")
	if _, e := os.Stat(encPath); e != nil {
		return nil, "", false, nil // no manifest at all
	}
	if recorded != "" && !slices.Contains(named, recorded) {
		named = append([]string{recorded}, named...)
	}
	if settled && len(named) == 0 {
		return nil, "", true, fmt.Errorf("it is encrypted and was not opened")
	}
	m, keyRef, err = k.openManifest(encPath, named, progress)
	return m, keyRef, true, err
}

// openManifest decrypts an encrypted manifest. When something names its key, no other
// key is tried.
func (k *adoptKeys) openManifest(path string, named []string, progress func(float64, string)) (map[string]any, string, error) {
	if st, err := os.Stat(path); err != nil || st.Size() > maxAdoptManifest {
		return nil, "", fmt.Errorf("it is encrypted, and too large or not readable")
	}
	gpgBin, err := k.app.tool("gpg")
	if err != nil {
		return nil, "", err
	}
	k.load()
	var try []string
	if len(named) > 0 {
		for _, ref := range named {
			if k.pass[ref] != "" {
				try = append(try, ref)
			}
		}
		if len(try) == 0 {
			return nil, "", adoptKeyNeeded{named[0]}
		}
	} else {
		if k.pass[k.last] != "" {
			try = append(try, k.last)
		}
		for _, ref := range k.refs {
			if k.pass[ref] != "" && ref != k.last {
				try = append(try, ref)
			}
		}
	}
	all := len(try)
	try = try[:min(all, maxAdoptKeys)]
	for i, ref := range try {
		if progress != nil {
			progress(0, fmt.Sprintf("trying key %s on its manifest (%d of %d)", ref, i+1, len(try)))
		}
		plain, err := gpgDecryptToMem(gpgBin, k.pass[ref], path)
		if err != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal(plain, &m) == nil {
			k.last = ref
			return m, ref, nil
		}
	}
	switch {
	case len(named) > 0:
		return nil, "", fmt.Errorf("key %s is here and does not open it", strings.Join(try, ", "))
	case all > len(try):
		return nil, "", fmt.Errorf("nothing beside it names its key, and the first %d of the %d keys here do not open it", len(try), all)
	}
	return nil, "", fmt.Errorf("found an encrypted manifest but no keystore passphrase decrypts it")
}
