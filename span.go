package main

// span.go — spanning a single chunk whose payload is larger than one medium.
//
// Doctrine preserved: the payload (payloadName: <chunk>.tar.gpg when encrypted,
// <chunk>.tar when not) is byte-split into segment files <chunk>.segNNN sized to
// the medium; par2 is still computed over the WHOLE payload at build time;
// restore is rejoin (copy /b | cat) then the usual par2 -> gpg -> tar. Each
// segment is streamed through the ring buffer and read-back verified, so every
// tape proves it holds its verified bytes.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// segmentBytes is the usable payload per medium: the whole target minus a small
// reserve for the filesystem and the per-tape manifest + RESTORE.txt sidecars.
func segmentBytes(target int64) int64 {
	if target <= 0 {
		return 0
	}
	return int64(float64(target) * 0.98)
}

// planSegments splits payloadBytes into PENDING data segments no larger than one
// medium. Byte offsets are implicit (the cumulative sum of prior segment Bytes).
func planSegments(payloadBytes, target int64) []Segment {
	seg := segmentBytes(target)
	if seg <= 0 {
		seg = payloadBytes
	}
	n := int((payloadBytes + seg - 1) / seg)
	if n < 1 {
		n = 1
	}
	out := make([]Segment, 0, n)
	remaining := payloadBytes
	for i := 1; i <= n; i++ {
		b := seg
		if remaining < b {
			b = remaining
		}
		out = append(out, Segment{Index: i, Bytes: b, Status: "PENDING"})
		remaining -= b
	}
	return out
}

// par2SetFiles returns the par2 set beside the payload, whose names follow the
// payload (<payload>.par2, <payload>.volNNN+MM.par2). It tries the current
// payload name first, then the legacy .tar.gpg name so a plaintext package built
// before the rename still resolves its <name>.tar.gpg.par2 set.
func par2SetFiles(dir string, c *Chunk) []string {
	for _, n := range payloadNameCandidates(c) {
		if m := filesNamed(dir, false, n, ".par2"); len(m) > 0 {
			return m
		}
	}
	return nil
}

func par2SetSize(dir string, c *Chunk) int64 {
	var total int64
	for _, m := range par2SetFiles(dir, c) {
		if st, err := os.Stat(m); err == nil {
			total += st.Size()
		}
	}
	return total
}

// finalizeSegments computes the definitive segment plan once the real payload
// size and par2 set size are known (called from BuildChunk). The par2 volumes
// ride on the last data tape if they fit, otherwise they get their own tape.
func (a *App) finalizeSegments(c *Chunk, work string) error {
	segs := planSegments(c.EncBytes, c.TargetBytes)
	par2Total := par2SetSize(work, c)
	last := segs[len(segs)-1]
	const sidecarReserve = 512 * 1024 // manifest + RESTORE.txt cushion
	if last.Bytes+par2Total+sidecarReserve > c.TargetBytes {
		segs = append(segs, Segment{Index: len(segs) + 1, Bytes: par2Total, Status: "PENDING", Par2: true})
	}
	return a.Store.SetChunkSegments(c, segs)
}

// dataSegmentCount returns how many segments carry payload bytes (excludes a
// dedicated par2 tape).
func dataSegmentCount(segs []Segment) int {
	n := 0
	for _, s := range segs {
		if !s.Par2 {
			n++
		}
	}
	return n
}

// SpanWriteNext writes the next PENDING segment of a spanned chunk to destDir,
// streaming its byte range of the staged payload through the ring buffer (honoring
// throttle), then reads it back and verifies before marking VERIFIED. Sidecars
// (manifest + RESTORE.txt) land on every tape; the par2 set rides the last data
// tape or its own, per the build-time plan.
func (a *App) SpanWriteNext(id int, destDir string, bufferGB float64, blockMB int, throttleMbps float64, volumeID int, progress func(float64, string), opts ...PackageWriteOptions) (map[string]any, error) {
	return a.spanWriteNext(id, destDir, bufferGB, blockMB, throttleMbps, volumeID, progress, false, packageWriteOptions(opts))
}

// SpanWriteNextOver is SpanWriteNext onto a tape that holds another set of this
// package (or other files at its names), replacing them. Only the delete gate's
// "span-write-over" runs it, after the typed word (removal_rule_test.go, gateOnly).
func (a *App) SpanWriteNextOver(id int, destDir string, bufferGB float64, blockMB int, throttleMbps float64, volumeID int, progress func(float64, string), opts ...PackageWriteOptions) (map[string]any, error) {
	return a.spanWriteNext(id, destDir, bufferGB, blockMB, throttleMbps, volumeID, progress, true, packageWriteOptions(opts))
}

func (a *App) spanWriteNext(id int, destDir string, bufferGB float64, blockMB int, throttleMbps float64, volumeID int, progress func(float64, string), over bool, opts PackageWriteOptions) (map[string]any, error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	if bufferGB <= 0 {
		bufferGB = cfg.BufferGB
	}
	if blockMB <= 0 {
		blockMB = cfg.BlockMB
	}
	bufferGB, bufferNote, releaseBuffer := reserveBuffer(bufferGB, blockMB)
	defer releaseBuffer() // also on an early return; released as soon as the copy ends
	if throttleMbps <= 0 {
		throttleMbps = cfg.ThrottleMbps
	}
	c := a.Store.Chunk(id)
	if c == nil {
		return nil, fmt.Errorf("package %d not found", id)
	}
	if !c.Spanned || len(c.Segments) == 0 {
		return nil, fmt.Errorf("package %s is not a spanned package", c.Name)
	}
	repairSet, err := a.remakeUnrecordedRepairFiles(id, progress)
	if err != nil {
		return nil, err
	}
	// A rebuild would clear the folder this reads.
	releasePackage, err := a.Store.shareWork(packageWorkKey(id), fmt.Sprintf("package %s is already being built or burned; wait for that job to finish", c.Name))
	if err != nil {
		return nil, err
	}
	defer releasePackage()
	if c = a.Store.Chunk(id); c == nil || !c.Spanned || len(c.Segments) == 0 { // read again
		return nil, fmt.Errorf("package %d is no longer a spanned package", id)
	}
	if err := a.stagedEmptyRefusal(c); err != nil {
		return nil, err
	}
	if err := chunkStagedForWrite(c); err != nil {
		return nil, err
	}
	if strings.TrimSpace(destDir) == "" {
		return nil, fmt.Errorf("dest_dir (the mounted tape/drive) required")
	}
	// An encrypted package never goes to a drive that holds its key.
	keyNotice, err := a.checkKeyPlacement(c, destDir, cfg.KeystorePaths, opts.AllowKeyDrive)
	if err != nil {
		return nil, err
	}
	segIdx := -1
	for i := range c.Segments {
		if c.Segments[i].Status == "PENDING" || c.Segments[i].Status == "FAILED" {
			segIdx = i
			break
		}
	}
	if segIdx < 0 {
		return nil, fmt.Errorf("no pending segments in %s — all tapes written", c.Name)
	}
	if volumeID <= 0 {
		volumeID = a.Store.EnsureUnregistered().ID
	}
	// The segment is changed here and saved through the store (putSeg).
	seg := c.Segments[segIdx]
	seg.VolumeID = volumeID
	putSeg := func() error { return a.Store.UpdateSegment(c, segIdx, func(s *Segment) { *s = seg }) }
	N := len(c.Segments)
	payload := payloadPathIn(c.StagedDir, c)
	if payload == "" {
		return nil, fmt.Errorf("staged payload for %s missing under %s", c.Name, c.StagedDir)
	}
	// The medium is decided by where it really is, and every file is written
	// beneath the folder that was decided about (see outfolder.go).
	// The tape or drive must be the volume chosen, checked before anything is written.
	sources := append(a.sourceFolders(c.CollectionID), c.SrcRoot)
	driveRead, err := a.checkSpanDrive(volumeID, driveFolder(filepath.Join(destDir, c.Name)), sources)
	if err != nil {
		return nil, err
	}
	openOut := a.openOutFolder
	if over {
		openOut = a.openOutFolderOver
	}
	out, err := openOut(destDir)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	destChunk := out.Join(c.Name)
	// A tape holding another set of this package (or files at its names that are
	// not this set's) is never written over by a plain span write: it says so,
	// and replacing it is the delete gate's "span-write-over".
	if !over {
		if wo := a.spanTargetConflict(c, destChunk); wo != nil {
			return nil, wo
		}
	}
	if err := out.MkdirAll(c.Name); err != nil {
		return nil, err
	}
	prior := priorBuildAt(c, destChunk) // which build this tape holds, before anything is written
	prior.Gone = a.goneCopyFolders(c)
	// One ID for the whole set write, on every tape: the one its written tapes hold,
	// or a fresh one for a new set.
	setID := a.Store.spanSetID(c)
	if setID == "" {
		id, err := newCopyID()
		if err != nil {
			return nil, err
		}
		setID, seg.Replaced = id, prior.CopyID
	} else if prior.CopyID != "" && prior.CopyID != setID {
		seg.Replaced = prior.CopyID
	}
	seg.CopyID = setID
	// Before the first file on the tape is replaced, and not while a segment is still
	// streaming, a set it belongs to stops counting, on disk: a kill after that does not
	// leave it credited.
	credit := &replacedCredit{s: a.Store, c: c, status: func() { a.refreshChunkStatus(c) },
		clear: func() bool { return a.Store.retireOverwrittenSpanLocked(c, volumeID, destDir, prior) }}
	if over && prior.Present {
		out.onReplace(credit.take)
	}
	// A set this write replaced no longer counts, and the package shows it at once.
	retire := func() {
		credit.settle(func() bool { return a.Store.retireOverwrittenSpanLocked(c, volumeID, destDir, prior) })
		a.refreshChunkStatus(c)
		a.Store.UpdateChunk(c)
	}
	set := func(status string) { seg.Status, seg.Dest = status, destDir; _ = putSeg() }
	fail := func(err error) (map[string]any, error) {
		credit.settle(nil) // nothing was replaced, or retire has settled it
		seg.Status, seg.Dest = "FAILED", destDir
		_ = putSeg()
		a.Store.AppendVerifyEvent(c, VerifyEvent{At: time.Now().UTC(), OK: false, Path: destChunk, Note: fmt.Sprintf("span segment %d/%d: %v", seg.Index, N, err)})
		return nil, err
	}
	set("WRITING")
	if err := a.recheckDrive(volumeID, destChunk, sources, driveRead); err != nil {
		return fail(err)
	}

	if seg.Par2 {
		// Dedicated par2 tape.
		progress(0.1, fmt.Sprintf("writing par2 set (tape %d/%d)", seg.Index, N))
		wrote, err := copyPar2Set(c.StagedDir, out, c)
		// Even a failed copy may have replaced part of an older set's par2 files; one
		// that replaced none has changed nothing.
		if wrote > 0 {
			retire()
		}
		if err != nil {
			return fail(err)
		}
	} else {
		// Data segment: stream its byte range of the payload.
		var offset int64
		for i := 0; i < segIdx; i++ {
			if !c.Segments[i].Par2 {
				offset += c.Segments[i].Bytes
			}
		}
		segRel := fmt.Sprintf("%s/%s.seg%03d", c.Name, c.Name, seg.Index)
		progress(0.05, fmt.Sprintf("writing segment %d/%d (%d bytes)", seg.Index, N, seg.Bytes))
		tmp, f, err := out.Create(segRel)
		if err != nil {
			return fail(err)
		}
		streamHash, stats, err := ringCopyTo(payload, f, offset, seg.Bytes, blockMB, bufferGB, throttleMbps,
			func(done, total int64) {
				frac := 0.0
				if total > 0 {
					frac = float64(done) / float64(total)
				}
				progress(0.05+frac*0.6, progBytes(done, total, fmt.Sprintf("writing segment %d/%d", seg.Index, N)))
			},
			a.ringPerfLive(payload, destChunk, volumeID, throttleMbps))
		releaseBuffer() // the ring is done: do not hold the memory through the read-back
		c.RingStats = &stats
		// A ringCopy read error (including a short/truncated source segment) is
		// reported as the I/O error it is — checked BEFORE the read-back hash
		// comparison below, so a read failure never manifests as a hash mismatch.
		if err != nil {
			out.Discard(tmp)
			return fail(err)
		}
		// The segment gets its name only once it reads back as the bytes streamed.
		progress(0.7, fmt.Sprintf("read-back verify segment %d/%d", seg.Index, N))
		if err := out.Commit(tmp, segRel, 0o644, streamHash); err != nil {
			if errors.Is(err, errPublishedNotDurable) {
				retire() // the segment has its name: what it replaced is gone
			}
			if errors.Is(err, errStageMismatch) {
				err = fmt.Errorf("segment %d read-back mismatch: %w", seg.Index, err)
			}
			return fail(err)
		}
		seg.Hash = streamHash
		retire()
		set("WRITTEN")
		// par2 rides the last data tape when it wasn't given its own.
		if seg.Index == dataSegmentCount(c.Segments) && !c.Segments[N-1].Par2 {
			progress(0.85, "writing par2 set alongside last segment")
			if _, err := copyPar2Set(c.StagedDir, out, c); err != nil {
				return fail(err)
			}
		}
	}

	// manifest + RESTORE.txt on EVERY tape (copied verbatim from the staged build).
	if err := copySidecars(c.StagedDir, out, c); err != nil {
		return fail(err)
	}
	if err := writeCopyIDFile(out, c.Name, setID); err != nil {
		return fail(err)
	}

	// The drive must still be the one checked before this tape is recorded.
	if err := a.recheckDrive(volumeID, destChunk, sources, driveRead); err != nil {
		return fail(err)
	}
	now := time.Now().UTC()
	seg.Status, seg.Dest = "VERIFIED", destDir
	if err := putSeg(); err != nil {
		return nil, err
	}
	unconfirmed := ""
	if n := out.unconfirmedNames(); n != "" {
		unconfirmed = "; " + n
		a.Store.Log("span", destChunk+": "+n)
	}
	// Awareness: this segment's tape may have been written with drive-level AES on.
	a.noteTapeDriveEncryption(volumeID, cfg)
	a.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: true, Path: destChunk, Note: fmt.Sprintf("span segment %d/%d read-back verified%s", seg.Index, N, unconfirmed)})

	done := 0
	for _, sg := range c.Segments {
		if sg.Status == "VERIFIED" {
			done++
		}
	}
	label := fmt.Sprintf("label this tape %s-tape-%d-of-%d", c.Name, seg.Index, N)
	if done == N {
		// The set is one copy only if the segments as written join into the
		// package: each must be its range of a staged payload that still hashes
		// to the package's hash. Otherwise no copy is recorded and the package is
		// rebuilt.
		if err := spanSetMatches(c, payload); err != nil {
			c.Status, c.Error = "FAILED", storedErrorText(err.Error())
			a.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: false, Path: destChunk, Note: "span set check: " + err.Error()})
			a.Store.UpdateChunk(c)
			return nil, fmt.Errorf("all %d segments of %s were written, but the set does not check: %w; nothing was recorded as a copy, rebuild the package and write the set again", N, c.Name, err)
		}
		c.Error = ""
		c.WrittenDest, c.WrittenAt, c.VerifiedAt = destDir, &now, &now
		// The whole spanned set is one verified copy; record it against the
		// volume of the first segment as representative (each tape's own volume
		// is on its Segment.VolumeID for the Volumes view).
		firstVol := volumeID
		for _, sg := range c.Segments {
			if sg.VolumeID != 0 {
				firstVol = sg.VolumeID
				break
			}
		}
		a.Store.RecordSpanCopy(c, firstVol, fmt.Sprintf("spanned across %d media", N))
		a.refreshChunkStatus(c)
		a.Store.UpdateChunk(c)
		a.Store.Log("span", fmt.Sprintf("%s fully written across %d media", c.Name, N))
	} else {
		a.refreshChunkStatus(c)
		a.Store.UpdateChunk(c)
	}
	msg := fmt.Sprintf("Segment %d/%d verified — eject and %s, mount the next tape, then continue.", seg.Index, N, label)
	if done == N {
		msg = fmt.Sprintf("Segment %d/%d verified — %s. ALL %d tapes done; package %s.", seg.Index, N, label, N, c.Status)
	}
	progress(1.0, msg)
	res := map[string]any{"chunk": c.Name, "segment": seg.Index, "of": N, "done": done, "complete": done == N, "message": msg}
	if keyNotice != "" {
		res["key_drive_notice"] = keyNotice
	}
	if bufferNote != "" {
		res["buffer_note"] = bufferNote
	}
	if n := out.unconfirmedNames(); n != "" {
		res["destination_notes"] = []string{n}
	}
	if repairSet != "" {
		res["repair_set"] = repairSet
	}
	return res, nil
}

// copyPar2Set copies the package's par2 set into its folder on the medium. Each
// file is named only once it reads back as the staged original (CopyIn).
// spanSetMatches checks a spanned package's whole set in one read of the staged
// payload: it must hash to the package's hash, and each data segment's recorded
// hash (of the bytes written to its tape) must be the hash of its range.
func spanSetMatches(c *Chunk, payload string) error {
	f, err := os.Open(payload)
	if err != nil {
		return err
	}
	defer f.Close()
	whole := sha256.New()
	for _, sg := range c.Segments {
		if sg.Par2 {
			continue
		}
		h := sha256.New()
		if _, err := io.CopyN(io.MultiWriter(whole, h), f, sg.Bytes); err != nil {
			return fmt.Errorf("reading segment %d's range of the staged payload: %w", sg.Index, err)
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != sg.Hash {
			return fmt.Errorf("segment %d as written is not its range of the package", sg.Index)
		}
	}
	// Nothing may be left over: bytes on no tape are not part of the copy.
	if n, err := io.Copy(whole, f); err != nil {
		return err
	} else if n > 0 {
		return fmt.Errorf("the segments leave %d byte(s) of the package on no tape", n)
	}
	if got := hex.EncodeToString(whole.Sum(nil)); got != c.EncHash {
		return fmt.Errorf("the staged payload no longer hashes to the package's hash")
	}
	return nil
}

func copyPar2Set(stagedDir string, out *outFolder, c *Chunk) (wrote int, err error) {
	files := par2SetFiles(stagedDir, c)
	if len(files) == 0 {
		return 0, fmt.Errorf("no par2 files found in staged dir for %s", c.Name)
	}
	recorded := repairRecord(c.Sidecars)
	for _, src := range files {
		sum, err := out.CopyIn(src, c.Name+"/"+filepath.Base(src), 0o644)
		if err != nil {
			if errors.Is(err, errPublishedNotDurable) {
				wrote++ // it has replaced what was there
			}
			if errors.Is(err, errStageMismatch) {
				return wrote, fmt.Errorf("par2 file %s read-back mismatch", filepath.Base(src))
			}
			return wrote, err
		}
		wrote++
		if want, ok := recorded[filepath.Base(src)]; ok && sum != want {
			return wrote, fmt.Errorf("repair file %s in staging changed since it was made. Use Make repair files again, then write this tape again", filepath.Base(src))
		}
		delete(recorded, filepath.Base(src))
	}
	if len(recorded) > 0 {
		return wrote, fmt.Errorf("repair files are missing from staging: %s. Use Make repair files again, then write this tape again", joinCap(sidecarNames(recorded), 3))
	}
	return wrote, nil
}

// copySidecars copies the package's sidecars (the manifest it ships, encrypted
// on private media, and RESTORE.txt) to the medium. Each must be in staging,
// and is named on the medium only once it reads back; one that changed since
// the build is refused.
func copySidecars(stagedDir string, out *outFolder, c *Chunk) error {
	for _, base := range requiredSidecars(c) {
		sum, err := out.CopyIn(filepath.Join(stagedDir, base), c.Name+"/"+base, 0o644)
		if err != nil {
			return fmt.Errorf("sidecar %s: %w", base, err)
		}
		if want, ok := c.Sidecars[base]; ok && sum != want {
			return fmt.Errorf("staged sidecar %s changed since the build; %s", base, restageStep(c))
		}
	}
	return nil
}

// spanViewFor is the package as the tape set under sourceDir recorded it: the set
// whose number of data tapes matches the segment files found there. The bytes are
// still checked after the rejoin.
func spanViewFor(c *Chunk, sourceDir string) *Chunk {
	segs := segmentFilesUnder(sourceDir, c.Name)
	if dataSegmentCount(c.Segments) != len(segs) {
		for i := range c.Copies {
			if cs := c.Copies[i].Segments; len(cs) > 0 && dataSegmentCount(cs) == len(segs) {
				return c.withSegments(cs)
			}
		}
	}
	return c.withSegments(c.Segments)
}

// filesNamed is the plain files directly in dir (or, with sub, in dir's
// subfolders) whose names start with prefix and end with suffix, sorted. Names are
// compared as text: a medium's path may hold pattern characters such as '['.
func filesNamed(dir string, sub bool, prefix, suffix string) []string {
	var out []string
	scan := func(d string) {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if n := e.Name(); !e.IsDir() && strings.HasPrefix(n, prefix) && strings.HasSuffix(n, suffix) {
				out = append(out, filepath.Join(d, n))
			}
		}
	}
	if !sub {
		scan(dir)
	} else {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				scan(filepath.Join(dir, e.Name()))
			}
		}
	}
	sort.Strings(out)
	return out
}

// segmentFilesUnder is the package's segment files in dir, or failing that in
// dir's subfolders (one per tape), sorted. Names are matched as text, never as a
// pattern: a mount path may hold pattern characters such as '['.
func segmentFilesUnder(dir, name string) []string {
	in := func(d string) []string {
		var out []string
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), name+".seg") {
				out = append(out, filepath.Join(d, e.Name()))
			}
		}
		return out
	}
	segs := in(dir)
	if len(segs) == 0 {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				segs = append(segs, in(filepath.Join(dir, e.Name()))...)
			}
		}
	}
	sort.Strings(segs)
	return segs
}

// rejoinSegments concatenates <chunk>.segNNN files found in sourceDir into
// outputDir/<payload> and copies the par2 set beside it, so the existing restore
// path (par2 -> gpg -> tar) runs unchanged. This is the automated form of the
// `cat seg* > payload` step RESTORE.txt documents by hand. The joined file is
// named after whichever par2 set is present (current <payload>.par2, or a legacy
// <name>.tar.gpg.par2 set) so `par2 verify <payload>.par2` matches either way.
func rejoinSegments(sourceDir, outputDir string, c *Chunk, progress func(float64, string)) (string, []string, error) {
	var warnings []string
	segs := segmentFilesUnder(sourceDir, c.Name) // in sourceDir, or in per-tape subfolders
	if len(segs) == 0 {
		return "", nil, fmt.Errorf("no segment files (%s.segNNN) found under %s — copy every tape's segment into one folder first", c.Name, sourceDir)
	}
	sort.Strings(segs) // segNNN zero-padded => lexical order == segment order
	want := dataSegmentCount(c.Segments)
	if want > 0 && len(segs) != want {
		return "", nil, fmt.Errorf("found %d segment files but package needs %d — some tapes are missing", len(segs), want)
	}
	// Pick the payload base name from the par2 set actually on the media.
	base := payloadName(c)
	for _, cand := range payloadNameCandidates(c) {
		if m := filesNamed(sourceDir, false, cand, ".par2"); len(m) > 0 {
			base = cand
			break
		}
		if m := filesNamed(sourceDir, true, cand, ".par2"); len(m) > 0 {
			base = cand
			break
		}
	}
	joined := filepath.Join(outputDir, base)
	// Joined into a new staging file, created exclusively, and renamed into place:
	// a file already at the joined name is never written through.
	out, err := createStage(joined, 0o644)
	if err != nil {
		return "", nil, err
	}
	tmp := out.Name()
	failJoin := func(err error) (string, []string, error) {
		out.Close()
		_ = removeStage(tmp)
		return "", nil, err
	}
	buf := make([]byte, 8<<20)
	for i, sp := range segs {
		progress(float64(i)/float64(len(segs))*0.2, fmt.Sprintf("rejoin %d/%d", i+1, len(segs)))
		in, err := os.Open(sp)
		if err != nil {
			return failJoin(err)
		}
		if _, err := io.CopyBuffer(out, in, buf); err != nil {
			in.Close()
			return failJoin(err)
		}
		in.Close()
	}
	if err := finalizeWrite(out, joined); err != nil {
		return failJoin(err)
	}
	// outputDir is a folder this restore or refill just made: nothing else is in
	// it, and nothing is replaced.
	if err := publishNoReplace(tmp, joined); err != nil {
		return failJoin(err)
	}
	// Bring the par2 set next to the joined payload for verify/repair. A failure here
	// is NOT swallowed: the payload rejoined fine, but without its par2 set the
	// restore can no longer repair damage — a warning the operator must see (surfaced
	// on the restore job and in the event log), not a silent omission.
	par2Copied := 0
	for _, sub := range []bool{false, true} {
		if m := filesNamed(sourceDir, sub, base, ".par2"); len(m) > 0 {
			for _, p := range m {
				if err := copyFile(p, filepath.Join(outputDir, filepath.Base(p))); err != nil {
					warnings = append(warnings, fmt.Sprintf("par2 file %s could not be placed beside the rejoined payload (%v) — the payload is intact, but it cannot be repaired if damaged", filepath.Base(p), err))
					continue
				}
				par2Copied++
			}
			break
		}
	}
	if par2Copied == 0 && c.Par2 > 0 {
		warnings = append(warnings, "no par2 recovery set was found beside the segments — the payload rejoined, but it cannot be repaired if it is damaged")
	}
	return joined, warnings, nil
}
