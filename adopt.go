package main

// adopt.go — bring pre-existing media into the catalog without rewriting a byte.
//
// Archives written before Obelisk (or by hand: `tar` + `par2`) become
// first-class cataloged packages. We scan a mount for payload candidates
// (*.tar / *.tar.gpg), hash each, import its manifest if one rode along
// (decrypting via the keystores when it's a .gpg), and record an ADOPTED-VERIFIED
// package with a verified Copy on the operator's chosen volume. Adoption is
// idempotent: a payload whose hash is already cataloged is skipped, so re-running
// it — or pointing it at one of Obelisk's own written chunks — is a no-op
// beyond the report.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// adoptCand is one payload found on the medium plus where it lives.
type adoptCand struct {
	payloadPath string // absolute path to the .tar / .tar.gpg
	dir         string // folder holding the payload (+ its par2/manifest sidecars)
	name        string // payload base name (without .tar / .tar.gpg)
	encrypted   bool
}

// scanAdoptCandidates finds payloads directly under mount and one level deep
// (the NAME/NAME.tar folder layout Obelisk itself writes).
func scanAdoptCandidates(mount string) []adoptCand {
	var out []adoptCand
	consider := func(dir, fname string) {
		switch {
		case strings.HasSuffix(fname, ".tar.gpg"):
			out = append(out, adoptCand{filepath.Join(dir, fname), dir, strings.TrimSuffix(fname, ".tar.gpg"), true})
		case strings.HasSuffix(fname, ".tar"):
			out = append(out, adoptCand{filepath.Join(dir, fname), dir, strings.TrimSuffix(fname, ".tar"), false})
		}
	}
	ents, _ := os.ReadDir(mount)
	for _, e := range ents {
		if e.IsDir() {
			sub := filepath.Join(mount, e.Name())
			subents, _ := os.ReadDir(sub)
			for _, se := range subents {
				if !se.IsDir() {
					consider(sub, se.Name())
				}
			}
		} else {
			consider(mount, e.Name())
		}
	}
	return out
}

// hasPar2Set reports whether a par2 set accompanies the payload (either name).
func hasPar2Set(cand adoptCand) bool {
	for _, n := range []string{cand.name + ".tar", cand.name + ".tar.gpg"} {
		if m := filesNamed(cand.dir, false, n, ".par2"); len(m) > 0 {
			return true
		}
	}
	return false
}

var errNoManifestKey = errors.New("found an encrypted manifest but no keystore passphrase decrypts it")

// readAdoptManifest loads NAME.manifest.json (plaintext), or decrypts
// NAME.manifest.json.gpg by trying each key in refs. Returns the parsed
// manifest, the key_ref that decrypted it (if any), and whether one was found.
func (a *App) readAdoptManifest(dir, name string, refs []string, progress func(float64, string)) (m map[string]any, keyRef string, found bool, err error) {
	if b, e := os.ReadFile(filepath.Join(dir, name+".manifest.json")); e == nil {
		if e := json.Unmarshal(b, &m); e != nil {
			return nil, "", true, fmt.Errorf("manifest is not valid JSON: %w", e)
		}
		return m, "", true, nil
	}
	encPath := filepath.Join(dir, name+".manifest.json.gpg")
	if _, e := os.Stat(encPath); e != nil {
		return nil, "", false, nil // no manifest at all
	}
	gpgBin, e := a.tool("gpg")
	if e != nil {
		return nil, "", true, e
	}
	for i, ref := range refs {
		pass, pe := a.Passphrase(ref)
		if pe != nil {
			continue
		}
		if progress != nil {
			progress(float64(i)/float64(len(refs)), fmt.Sprintf("trying key %s on its manifest (%d of %d)", ref, i+1, len(refs)))
		}
		plain, de := gpgDecryptToMem(gpgBin, pass, encPath)
		if de != nil {
			continue
		}
		if e := json.Unmarshal(plain, &m); e == nil {
			return m, ref, true, nil
		}
	}
	return nil, "", true, errNoManifestKey
}

// filesFromManifest converts a manifest "files" array into ChunkFileRefs.
func filesFromManifest(m map[string]any) []ChunkFileRef {
	arr, _ := m["files"].([]any)
	refs := make([]ChunkFileRef, 0, len(arr))
	for _, it := range arr {
		fm, ok := it.(map[string]any)
		if !ok {
			continue
		}
		rel, _ := fm["rel_path"].(string)
		if rel == "" {
			continue
		}
		var size int64
		if s, ok := fm["size_bytes"].(float64); ok {
			size = int64(s)
		}
		hash, _ := fm["hash"].(string)
		refs = append(refs, ChunkFileRef{RelPath: rel, SizeBytes: size, Hash: hash})
	}
	return refs
}

// tocTime matches the HH:MM[:SS] field `tar -tvf` prints just before the path,
// across GNU tar and bsdtar. Everything after it is the member name.
var tocTime = regexp.MustCompile(`\s\d{1,2}:\d{2}(:\d{2})?\s`)

func parseTarTOC(output string) []ChunkFileRef {
	var refs []ChunkFileRef
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "d") {
			continue // blank or directory
		}
		loc := tocTime.FindStringIndex(line)
		if loc == nil {
			continue
		}
		path := strings.TrimSpace(line[loc[1]:])
		// tar renders hardlinks/symlinks as "name -> target"; keep just the name.
		if i := strings.Index(path, " -> "); i >= 0 {
			path = path[:i]
		}
		if path == "" || strings.HasSuffix(path, "/") {
			continue
		}
		var size int64
		for _, tok := range strings.Fields(line[:loc[0]]) {
			if n, err := strconv.ParseInt(tok, 10, 64); err == nil {
				size = n // last numeric field before the time is the byte size
			}
		}
		refs = append(refs, ChunkFileRef{RelPath: filepath.ToSlash(path), SizeBytes: size})
	}
	return refs
}

// payloadTOC streams the payload through `tar -tvf` to list its members without
// extracting. Plaintext tars stream directly; encrypted ones are piped through
// gpg first, which needs a known key passphrase.
func (a *App) payloadTOC(payloadPath, keyRef string, encrypted bool) ([]ChunkFileRef, error) {
	tarBin, err := a.tool("tar")
	if err != nil {
		return nil, err
	}
	if !encrypted {
		out, err := helperCommand(tarBin, "-tvf", payloadPath).CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("tar -tvf failed: %v: %s", err, tail(string(out), 300))
		}
		return parseTarTOC(string(out)), nil
	}
	if keyRef == "" {
		return nil, fmt.Errorf("encrypted payload needs a known key to list contents")
	}
	gpgBin, err := a.tool("gpg")
	if err != nil {
		return nil, err
	}
	pass, err := a.Passphrase(keyRef)
	if err != nil {
		return nil, err
	}
	gs, err := newGpgSession(gpgBin)
	if err != nil {
		return nil, err
	}
	defer gs.close()
	gpg := helperCommand(gpgBin, gs.decryptArgs(payloadPath)...)
	gpg.Stdin = strings.NewReader(pass)
	pipe, err := gpg.StdoutPipe()
	if err != nil {
		return nil, err
	}
	tarc := helperCommand(tarBin, "-tvf", "-")
	tarc.Stdin = pipe
	var out, tarErr bytes.Buffer
	tarc.Stdout, tarc.Stderr = &out, &tarErr
	if err := gpg.Start(); err != nil {
		return nil, err
	}
	if err := tarc.Start(); err != nil {
		return nil, err
	}
	terr := tarc.Wait()
	gerr := gpg.Wait()
	if gerr != nil {
		return nil, fmt.Errorf("gpg decrypt failed: %v", gerr)
	}
	if terr != nil {
		return nil, fmt.Errorf("tar -tvf failed: %v: %s", terr, tail(tarErr.String(), 300))
	}
	return parseTarTOC(out.String()), nil
}

// onRecordAt is the package on record whose copy is this very payload file, by volume,
// folder and file name, if its hash there is another one.
func (a *App) onRecordAt(cand adoptCand, volumeID int) *Chunk {
	for _, c := range a.Store.Chunks(0) {
		if c.Mirror || c.Name != cand.name || payloadPathIn(cand.dir, c) != cand.payloadPath {
			continue
		}
		for _, cp := range c.Copies {
			if !cp.Superseded && cp.VolumeID == volumeID && normPath(cp.Path) == normPath(cand.dir) {
				return c
			}
		}
	}
	return nil
}

// AdoptMedia catalogs every payload found under mountPath as a package with a Copy on
// volumeID, verified only when proveAdopted says so. A damaged payload is recorded under
// its true hash, and not at all when that is not known, so the catalog never holds a
// hash known to be bad. A payload already on record is skipped, its record untouched.
// deep=true enumerates manifest-less payloads via `tar -tvf` where possible.
// answered is set by the route when the person confirmed a drive that cannot be told.
func (a *App) AdoptMedia(mountPath string, collectionID, volumeID int, deep bool, progress func(float64, string), answered ...bool) (res map[string]any, err error) {
	started := a.checkSeq.Add(1) // before anything is read (burn_disc.go)
	if strings.TrimSpace(mountPath) == "" {
		return nil, fmt.Errorf("mount_path required")
	}
	if a.Store.Collection(collectionID) == nil {
		return nil, fmt.Errorf("archive %d not found", collectionID)
	}
	if _, err := os.Stat(mountPath); err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", mountPath, err)
	}
	// Batch catalog writes across the adoption (idempotent: already-cataloged
	// payloads are skipped by hash on a re-run).
	a.Store.BeginBatch()
	defer endBatchInto(a.Store, &err)
	if volumeID <= 0 {
		volumeID = a.Store.EnsureUnregistered().ID
	}
	vol := a.Store.Volume(volumeID)
	// The medium must be on the volume chosen (drive_match.go). A drive that cannot be
	// told leaves each copy "drive not confirmed"; only a check records its identity.
	sources := a.sourceFolders(collectionID)
	unsure, driveRead, err := a.checkDriveMatch(volumeID, driveFolder(mountPath), sources, true)
	if err != nil {
		return nil, err
	}
	// A volume with a drive on record is marked when this read says nothing, too: a
	// question asked before the job may have been answered by a read that worked.
	driveUnconfirmed := unsure && (driveRead.known() || vol != nil && volumeKnown(vol)) || len(answered) > 0 && answered[0]

	cands := scanAdoptCandidates(mountPath)
	if len(cands) == 0 {
		return nil, fmt.Errorf("no payload candidates (*.tar / *.tar.gpg) found under %s", mountPath)
	}

	// Idempotency index: payload hash -> already-cataloged package.
	seen := map[string]*Chunk{}
	for _, c := range a.Store.Chunks(0) {
		// Every build on record counts: a medium may hold an older one.
		for _, v := range recordedValues(c) {
			if v.PayloadHash != "" {
				seen[v.PayloadHash] = c
			}
		}
	}

	adopted := []map[string]any{}
	skipped := []map[string]any{}
	unreadable := []map[string]any{}
	notAdded := []map[string]any{} // damaged, and nothing gives the true hash
	counts := map[string]int{}

	// MEDIA READ-ONLY: adoption only READS the medium — os.Stat, the payload and the
	// records beside it (O_RDONLY), `par2 verify`, and (deep adopt) `tar -tvf` /
	// `gpg -d` streaming. It never writes to the mount; only the catalog changes.
	for i, cand := range cands {
		progress(float64(i)/float64(len(cands)), "hashing "+cand.name)
		where, lookup := locateBurnFolder(cand.dir) // before it is read: the drive may not answer after
		st, serr := os.Stat(cand.payloadPath)
		if serr != nil {
			unreadable = append(unreadable, map[string]any{"name": cand.name, "error": serr.Error()})
			continue
		}
		sums, herr := sumPayload(cand.payloadPath)
		if herr != nil {
			unreadable = append(unreadable, map[string]any{"name": cand.name, "error": herr.Error()})
			continue
		}
		h := sums.SHA256
		skip := func(of *Chunk, p adoptProof) {
			row := map[string]any{"name": cand.name, "payload_hash": h, "duplicate_of": of.Name}
			if p.Reason != "" {
				row["state"], row["reason"] = p.State, p.text()
			}
			skipped = append(skipped, row)
		}
		if dup := seen[h]; dup != nil {
			var p adoptProof
			if dup.Adopted && dup.VerifiedCopyCount() == 0 {
				p = adoptProof{State: adoptUnverified, Reason: "it is on record and has no verified copy", Next: "Verify it to check this one"}
				if adoptedUnchecked(dup) && foundDamaged(dup) {
					p = adoptProof{State: adoptDamaged, Reason: "it is on record and the last check found it damaged", Next: useByHand}
				}
			}
			skip(dup, p)
			continue
		}

		// The records that need no key are read first; the manifest is wanted anyway,
		// for its file list.
		checking := func(p float64, msg string) { progress((float64(i)+p)/float64(len(cands)), cand.name+": "+msg) }
		note, sets := readAdoptNote(cand.payloadPath), adoptPar2For(cand.payloadPath)
		m, kr, found, merr := a.readAdoptManifest(cand.dir, cand.name, a.adoptKeyRefs(true, note.key), checking)
		proof := a.proveAdopted(cand.payloadPath, sums, note, sets, m, merr, checking)
		counts[proof.State]++
		here, known := a.onRecordAt(cand, volumeID), seen[proof.Want]
		if proof.Want == "" {
			known = nil
		}
		if known == nil {
			known = here
		}
		switch {
		case proof.State == adoptDamaged && known != nil,
			// Nothing proves the bytes there now, and the ones on record were proven.
			proof.State == adoptUnverified && here != nil && (!here.Adopted || adoptionProven(here, here.EncHash)):
			proof.Reason = "it differs from the copy on record, which was not changed: " + proof.Reason
			proof.Next = "Verify the medium to update the record"
			if here == nil {
				proof.Next = "The package has no copy on record on this drive at this place, so this one does not count. " + connectWhereItWas(known, cand.dir)
			}
			skip(known, proof)
			continue
		case proof.State == adoptDamaged && proof.Want == "":
			notAdded = append(notAdded, map[string]any{"name": cand.name, "payload_hash": h, "state": proof.State, "reason": proof.text(), "repairable": proof.Repairable})
			continue
		}
		// The first builds named a plain payload .tar.gpg too: its manifest says so.
		if enc, said := m["encrypted"].(bool); said && !enc && manifestHash(m, filepath.Base(cand.payloadPath)) == nonEmpty(proof.Want, h) {
			cand.encrypted = false
		}

		// Manifest import (plaintext, or decrypted via keystores).
		var files []ChunkFileRef
		var keyRef, tarHash, listingSource string
		par2Pct := 0
		if found && merr == nil {
			files = filesFromManifest(m)
			if len(files) > 0 {
				listingSource = "manifest"
			}
			if kr != "" {
				keyRef = kr
			}
			if s, _ := m["key_ref"].(string); s != "" && keyRef == "" {
				keyRef = s
			}
			tarHash, _ = m["tar_hash"].(string)
			if p, ok := m["par2_redundancy_percent"].(float64); ok {
				par2Pct = int(p)
			}
		}

		if keyRef == "" && cand.encrypted {
			keyRef = note.key
		}

		// Deep adopt: enumerate contents from the tar TOC when no manifest listing.
		var deepNote string
		if len(files) == 0 && deep {
			if toc, terr := a.payloadTOC(cand.payloadPath, keyRef, cand.encrypted); terr == nil {
				files = toc
				listingSource = "tar-toc"
			} else {
				deepNote = "deep adopt skipped: " + terr.Error()
			}
		}

		// An encrypted manifest marks a private medium, even when no key here opens it:
		// seal and dock inventories must not list what it hides.
		_, gpgErr := os.Stat(filepath.Join(cand.dir, cand.name+".manifest.json.gpg"))
		c := Chunk{
			CollectionID:    collectionID,
			Name:            cand.name,
			Status:          "WRITTEN",
			MediaKind:       adoptMediaKind(vol),
			EncBytes:        st.Size(),
			EncHash:         nonEmpty(proof.Want, h),
			Encrypted:       cand.encrypted,
			PrivateManifest: gpgErr == nil,
			KeyRef:          keyRef,
			HashAlg:         "SHA256",
			TarHash:         tarHash,
			Par2:            par2Pct,
			Files:           files,
			FileCount:       len(files),
			Adopted:         true,
			WrittenDest:     cand.dir,
		}
		if len(files) == 0 {
			c.ListingUnknown = true
		}
		now := time.Now().UTC()
		c.WrittenAt = &now
		if proof.State != adoptUnverified {
			ok := proof.State == adoptVerified
			c.VerifyOK = &ok
			if ok {
				c.Status, c.VerifiedAt = StatusAdoptedVerified, &now
			}
		}

		if err := a.recheckDrive(volumeID, mountPath, sources, driveRead, true); err != nil {
			return nil, err
		}
		nc, err := a.Store.AddChunkErr(c)
		if err != nil {
			return nil, err
		}
		id, state := copyIDAt(nc, cand.dir)
		if state != "ok" {
			id = ""
		}
		spoiled := a.Store.RecordAdoptedCopy(nc, volumeID, cand.dir, id, nc.VerifyOK, proof.Repairable,
			func() bool { return a.burnWaits.overlapsRead(where, lookup, started) })
		if driveUnconfirmed {
			a.Store.SetCopyDriveMark(nc, volumeID, cand.dir, true)
		}
		if spoiled {
			a.Store.UpdateChunk(nc)
			counts[proof.State]--
			proof = adoptProof{State: adoptUnverified, Reason: "a disc was being burned while this was read", Next: "Verify it again"}
			counts[proof.State]++
		}
		// A payload nothing could check neither passed nor failed: its event is advisory.
		a.Store.AppendVerifyEvent(nc, VerifyEvent{At: now, OK: proof.State != adoptDamaged, Path: cand.payloadPath,
			Note: "adopt" + proof.note(h), Advisory: proof.State == adoptUnverified})
		seen[h], seen[nc.EncHash] = nc, nc // dedupe identical candidates within this same run

		rec := map[string]any{
			"name": nc.Name, "id": nc.ID, "encrypted": nc.Encrypted, "payload_hash": h,
			"files": nc.FileCount, "par2": hasPar2Set(cand), "listing": listingSourceLabel(listingSource),
			"state": proof.State, "reason": proof.text(), "repairable": proof.Repairable,
		}
		if cp := nc.Copies[len(nc.Copies)-1]; proof.State == adoptVerified {
			rec["repair_files"] = nc.repairFilesLabel(&cp)
		}
		if deepNote != "" {
			rec["note"] = deepNote
		}
		adopted = append(adopted, rec)
	}

	summary := fmt.Sprintf("adopted %d · verified %d · not verified %d · damaged %d · skipped-duplicate %d · unreadable %d",
		len(adopted), counts[adoptVerified], counts[adoptUnverified], counts[adoptDamaged], len(skipped), len(unreadable))
	a.Store.Log("adopt", mountPath+": "+summary)
	progress(1.0, summary)
	return map[string]any{
		"mount_path": mountPath, "volume_id": volumeID,
		"adopted": adopted, "skipped_duplicate": skipped, "unreadable": unreadable,
		"not_added": notAdded, "verified": counts[adoptVerified], "not_verified": counts[adoptUnverified], "damaged": counts[adoptDamaged],
		"summary": summary,
	}, nil
}

// AdoptFolder brings a folder of LOOSE files into a SOURCELESS archive: every file
// is hashed, folded into the archive's union (deduped by content hash), and
// recorded as a verified copy on the drive's volume. The union of all folders
// adopted this way IS the archive's file list — the union is the truth. A file
// present on N drives shows N copies across their locations; identical content is
// one union entry. READ-ONLY toward the folder (only hashes; the catalog changes).
func (a *App) AdoptFolder(mountPath string, collectionID, volumeID int, progress func(float64, string), answered ...bool) (res map[string]any, err error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	coll := a.Store.Collection(collectionID)
	if coll == nil {
		return nil, fmt.Errorf("archive %d not found", collectionID)
	}
	if !coll.IsSourceless() {
		return nil, fmt.Errorf("archive %q is a sourced archive — adopt a loose folder only into a SOURCELESS archive (for sourced archives use scan / mirror / dock)", coll.Name)
	}
	if strings.TrimSpace(mountPath) == "" {
		return nil, fmt.Errorf("mount_path (the drive/folder) required")
	}
	if fi, err := os.Stat(mountPath); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("cannot read folder %s", mountPath)
	}
	if volumeID <= 0 {
		return nil, fmt.Errorf("a volume (the drive these files live on) is required so the copy can be located")
	}
	vol := a.Store.Volume(volumeID)
	if vol == nil {
		return nil, fmt.Errorf("volume %d not found", volumeID)
	}
	if progress == nil {
		progress = func(float64, string) {}
	}
	a.Store.BeginBatch()
	defer endBatchInto(a.Store, &err)
	unsure, driveRead, err := a.checkDriveMatch(volumeID, driveFolder(mountPath), nil, true)
	if err != nil {
		return nil, err
	}
	// A volume with a drive on record is marked when this read says nothing, too: a
	// question asked before the job may have been answered by a read that worked.
	driveUnconfirmed := unsure && (driveRead.known() || vol != nil && volumeKnown(vol)) || len(answered) > 0 && answered[0]

	// Walk and hash the folder read-only, recording what it cannot read (the same
	// walk as the dock).
	snapFiles, gaps, unreadable, serr := a.scanTree(mountPath, cfg, func(done, total int) {
		progress(0.06+float64(done)/float64(max(total, 1))*0.72, progStats(0, 0, int64(done), int64(total), "hashing drive files"))
	}, nil)
	if serr != nil {
		return nil, fmt.Errorf("cannot read folder %s: %s", mountPath, scanReason(serr))
	}
	// A folder with no file that could be read is not adopted: there is nothing to
	// show what the drive holds, so nothing about its copy changes.
	if len(snapFiles) == 0 {
		if unreadable > 0 || len(gaps.unreadableFolders) > 0 {
			return nil, fmt.Errorf("no file under %s could be read (%d folder(s) and %d file(s) could not be); nothing was adopted", mountPath, len(gaps.unreadableFolders), len(gaps.unreadableFiles))
		}
		return nil, fmt.Errorf("no files found under %s", mountPath)
	}
	// The scan of the folder is recorded in the drive's scan history before the
	// archive changes, so a scan that cannot be recorded changes nothing. It does
	// not set the drive's snapshot: that describes the whole drive, from its root.
	snap := a.buildSnapshot(&DockSession{}, vol, nil, snapFiles, unreadable, gaps)
	snap.Root = mountPath
	if _, err := a.recordScan(snap, cfg.ScanHistoryRetained); err != nil {
		return nil, err
	}
	hashed := map[string]unionFile{}
	for _, sf := range snapFiles {
		hashed[sf.RelPath] = unionFile{RelPath: sf.RelPath, Hash: sf.Hash, Size: sf.SizeBytes, Role: sf.Role, ShotAt: sf.ShotAt, CameraSerial: sf.CameraSerial}
	}

	items := make([]unionFile, 0, len(hashed))
	for _, it := range hashed {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].RelPath < items[j].RelPath })

	// Fold into the archive's union (dedup by hash); new = files not seen on any
	// prior drive, duplicate = already in the union (the same content on another drive).
	if err := a.recheckDrive(volumeID, mountPath, nil, driveRead, true); err != nil {
		return nil, err
	}
	progress(0.85, "folding into union")
	ids, added, err := a.Store.UpsertUnionFiles(collectionID, items)
	if err != nil {
		return nil, err
	}
	dupInUnion := len(items) - added

	// One ref per distinct FileID for THIS drive (dedup identical content within
	// the drive), so the mirror package records exactly one copy per union file.
	seen := map[int]bool{}
	refs := make([]ChunkFileRef, 0, len(items))
	for i, it := range items {
		fid := ids[i]
		if seen[fid] {
			continue
		}
		seen[fid] = true
		refs = append(refs, ChunkFileRef{FileID: fid, RelPath: it.RelPath, SizeBytes: it.Size, Hash: it.Hash})
	}
	progress(0.92, "recording copies")
	// What a partial scan could not read is unknown, not gone: files an earlier
	// adopt recorded here, in places this scan did not read, are kept apart as
	// unknown (not counted as copies), as the dock does.
	var unknown []ChunkFileRef
	if prior := a.mirrorChunkAt(collectionID, vol.ID, mountPath); prior != nil && snap.Scan == ScanPartial {
		priorRefs, err := a.chunkListings(prior)
		if err != nil {
			return nil, err
		}
		for _, r := range priorRefs {
			if !seen[r.FileID] && !snap.Known(r.RelPath) && !containsRef(unknown, r.FileID) {
				unknown = append(unknown, r)
			}
		}
	}
	// A folder read in part may set the mark and never clear it.
	mark := &driveUnconfirmed
	if !driveUnconfirmed && (unsure || snap.Scan == ScanPartial) {
		mark = nil
	}
	_, err = a.upsertMirrorChunkMark(collectionID, vol, mountPath, mountPath, refs, "mirror-adopt", &unknown, mark)
	if err != nil {
		return nil, err
	}

	// Collision pass: same-logical-file/different-bytes across the union. Class-(a)
	// second-shooter frames auto-pass (noted); true conflicts (b/c) open a review item.
	progress(0.96, "checking for content conflicts")
	scan, err := a.DetectConflicts(collectionID)
	if err != nil {
		return nil, err
	}

	union, _, err := a.Store.FileStats(collectionID)
	if err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("adopted %d file(s) from %s — %d new to the union, %d already present · union now %d",
		len(refs), vol.Label, added, dupInUnion, union)
	if scan.SecondShooter > 0 {
		summary += fmt.Sprintf(" · %d second-shooter group(s) kept (different camera bodies)", scan.SecondShooter)
	}
	if scan.Open > 0 {
		summary += fmt.Sprintf(" · %d content conflict(s) need review", scan.Open)
	}
	a.Store.Log("adopt", coll.Name+": "+summary)
	progress(1.0, summary)
	return map[string]any{
		"archive": coll.Name, "volume_id": vol.ID, "volume": vol.Label,
		"files_on_drive": len(refs), "new_to_union": added, "duplicate_in_union": dupInUnion,
		"union_files": union, "unreadable": unreadable, "summary": summary,
		"scan": snap.Scan, "unreadable_folders": len(snap.UnreadableFolders),
		"conflicts": scan.Open, "new_conflicts": scan.New, "second_shooter": scan.SecondShooter,
	}, nil
}

func adoptMediaKind(v *Volume) string {
	if v != nil && v.Kind != "" && v.Kind != "OTHER" {
		return v.Kind
	}
	return "ADOPTED"
}

func listingSourceLabel(src string) string {
	switch src {
	case "manifest":
		return "from manifest"
	case "tar-toc":
		return "from tar TOC (hashes unknown)"
	default:
		return "unknown — restore to enumerate contents"
	}
}
