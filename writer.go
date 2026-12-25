package main

// writer.go — RAM ring buffer (goroutines + a bounded channel), read-back
// verify, and the three-tool restore. This is the file that would host a
// raw-tape (/dev/nst0) backend later; everything above it is agnostic.

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

type RingStats struct {
	BufferBlocks  int     `json:"buffer_blocks"`
	BlockBytes    int     `json:"block_bytes"`
	MinFill       int     `json:"min_fill"`
	StarvedEvents int     `json:"starved_events"`
	Bytes         int64   `json:"bytes"`
	Seconds       float64 `json:"seconds"`
	ReadMBps      float64 `json:"read_mbps"`
	WriteMBps     float64 `json:"write_mbps"`
}

// ringCopy streams src -> dst through a bounded channel of blocks,
// hashing on the READ side (so the hash proves what left the source).
//
// throttleMbps > 0 paces the WRITER (drain) side only — the reader keeps
// filling the ring unpaced, which is the whole point of the buffer: read fast,
// write at a steady capped rate (e.g. to keep an SSD from overheating). Pacing
// is against cumulative bytes vs elapsed time, so it self-corrects into a
// smooth, steady rate instead of bursts.
// offset/length select a byte range of src; length <= 0 means "from offset to
// EOF". This lets a spanned chunk stream one segment's range through the same
// ring buffer as a whole-file write.
// live, when non-nil, is called each drained block with the current cumulative read
// (source) and written (destination) byte counts, the buffer fill percentage, and the
// live stall count — feeding the Performance strip's ring gauge. It must be cheap and
// non-blocking; pass nil when no live telemetry is wanted.
//
// dst is written as a new staging file beside it, created exclusively, and given
// the name dst only once it is flushed and only if nothing is at dst: a file
// already there is never replaced or written through.
func ringCopy(src, dst string, offset, length int64, blockMB int, bufferGB, throttleMbps float64, progress func(done, total int64), live func(read, written int64, fillPct, stalls int)) (string, RingStats, error) {
	out, err := createStage(dst, 0o644)
	if err != nil {
		return "", RingStats{}, err
	}
	tmp := out.Name()
	hash, stats, err := ringCopyTo(src, out, offset, length, blockMB, bufferGB, throttleMbps, progress, live)
	if err == nil {
		// The payload is not written until the medium says it is (see finalizeWrite).
		err = finalizeWrite(out, dst)
	}
	if err == nil {
		err = publishNoReplace(tmp, dst)
	}
	if err != nil {
		out.Close()
		_ = removeStage(tmp)
		return "", stats, err
	}
	return hash, stats, nil
}

// ringCopyTo is ringCopy into out, an open file the caller owns: it writes the
// stream and returns its hash, and leaves flushing, closing and naming the file to
// the caller.
func ringCopyTo(src string, out *os.File, offset, length int64, blockMB int, bufferGB, throttleMbps float64, progress func(done, total int64), live func(read, written int64, fillPct, stalls int)) (string, RingStats, error) {
	block := blockMB << 20
	depth := ringBlocks(bufferGB, blockMB)
	stats := RingStats{BufferBlocks: depth, BlockBytes: block, MinFill: depth}

	in, err := os.Open(src)
	if err != nil {
		return "", stats, err
	}
	defer in.Close()
	if offset > 0 {
		if _, err := in.Seek(offset, io.SeekStart); err != nil {
			return "", stats, err
		}
	}
	total := length
	if total <= 0 {
		if st, err := in.Stat(); err == nil {
			total = st.Size() - offset
		}
	}
	ch := make(chan []byte, depth)
	errCh := make(chan error, 1)
	h := sha256.New()
	var readBytes int64
	var readSecs float64
	var readerDone int32 // set when the reader has produced its last block

	go func() {
		t0 := time.Now()
		remaining := length // when > 0, read exactly this many bytes
		for {
			nb := block
			if length > 0 {
				if remaining <= 0 {
					break
				}
				if int64(nb) > remaining {
					nb = int(remaining)
				}
			}
			b := make([]byte, nb)
			n, err := io.ReadFull(in, b)
			if n > 0 {
				h.Write(b[:n])
				ch <- b[:n]
				atomic.AddInt64(&readBytes, int64(n)) // atomic: the writer loop reads it live
				remaining -= int64(n)
			}
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				// A bounded (byte-range) copy that reaches EOF before the requested
				// length has a TRUNCATED source — that is a read failure, not a clean
				// end. Surface it as the real I/O error so the caller reports the read
				// error, instead of silently streaming a short payload whose hash then
				// fails downstream and manifests as a misleading "hash mismatch".
				// (For a whole-file copy, length<=0, EOF is the normal end of stream.)
				if length > 0 && remaining > 0 {
					errCh <- fmt.Errorf("short read from %s: source ended %d byte(s) before the expected %d", src, remaining, length)
				}
				break
			}
			if err != nil {
				errCh <- err
				break
			}
		}
		readSecs = time.Since(t0).Seconds()
		atomic.StoreInt32(&readerDone, 1)
		close(ch)
	}()

	throttleBps := throttleMbps * 1e6
	start := time.Now()
	var written int64
	for b := range ch {
		fill := len(ch)
		// Sample buffer occupancy only in steady state: skip the first block
		// (buffer still warming) and everything after the reader has finished
		// (the tail always drains to empty — counting it would peg min at 0 and
		// hide whether the writer ever actually starved mid-stream).
		if written > 0 && atomic.LoadInt32(&readerDone) == 0 {
			if fill < stats.MinFill {
				stats.MinFill = fill
				if fill == 0 {
					stats.StarvedEvents++
				}
			}
		}
		if _, err := out.Write(b); err != nil {
			return "", stats, err
		}
		written += int64(len(b))
		if total > 0 {
			progress(written, total)
		}
		if live != nil {
			pct := 0
			if depth > 0 {
				pct = fill * 100 / depth
			}
			live(atomic.LoadInt64(&readBytes), written, pct, stats.StarvedEvents)
		}
		// Writer-side pacing only: sleep until cumulative bytes match the target
		// rate. Self-correcting against wall clock, so the rate stays smooth.
		if throttleBps > 0 {
			target := time.Duration(float64(written) / throttleBps * float64(time.Second))
			if el := time.Since(start); target > el {
				time.Sleep(target - el)
			}
		}
	}
	select {
	case err := <-errCh:
		return "", stats, err
	default:
	}
	secs := time.Since(start).Seconds()
	stats.Bytes, stats.Seconds = written, round2(secs)
	stats.WriteMBps = round1(float64(written) / 1e6 / secs)
	if readSecs > 0 {
		stats.ReadMBps = round1(float64(atomic.LoadInt64(&readBytes)) / 1e6 / readSecs)
	}
	return hex.EncodeToString(h.Sum(nil)), stats, nil
}

// writeFlushFaultHook is a test-only fault-injection seam (nil in production): when
// set, finalizeWrite consults it in place of the real Sync and, if it returns an
// error, fails the write exactly as a failed final flush would. It lets tests prove a
// destination that cannot be flushed is never reported as a successful write, without
// having to stage a genuinely full disk. See finalizeWrite.
var writeFlushFaultHook func(dst string) error

// finalizeWrite forces a freshly written file all the way to stable storage and
// reports any error from that final flush or close, so a caller may only treat a write
// as done once the medium has actually accepted every byte. Callers keep their
// deferred Close as the safety net for error paths — closing an already-closed file is
// harmless, and the deferred error is the one we can afford to drop.
func finalizeWrite(out *os.File, dst string) error {
	if writeFlushFaultHook != nil {
		if err := writeFlushFaultHook(dst); err != nil {
			out.Close()
			return fmt.Errorf("flushing %s: %w", dst, err)
		}
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return fmt.Errorf("flushing %s: %w", dst, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", dst, err)
	}
	return nil
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }
func round2(f float64) float64 { return float64(int(f*100+0.5)) / 100 }

// ringPerfLive builds the ringCopy `live` callback that feeds the Performance strip: a
// source (read) row, a destination (write) row labelled with the volume, and the live
// buffer fill/stall gauge on the destination. The volume label is resolved ONCE up
// front (never per block), and byte deltas are diffed from the cumulative counts. The
// meter's methods are nil-safe, so this is harmless when no strip is watching.
func (a *App) ringPerfLive(srcPath, destDir string, volumeID int, throttleMbps float64) func(read, written int64, fillPct, stalls int) {
	destLabel := ""
	if v := a.Store.Volume(volumeID); v != nil {
		destLabel = v.Label
	}
	srcID, dstID := "src:"+srcPath, "dst:"+destDir
	throttleBps := throttleMbps * 1e6
	var lastR, lastW int64
	return func(read, written int64, fillPct, stalls int) {
		now := time.Now()
		if d := read - lastR; d > 0 {
			a.Perf.Observe(srcID, "source", "", srcPath, 0, d, now)
			lastR = read
		}
		if d := written - lastW; d > 0 {
			a.Perf.Observe(dstID, "dest", destLabel, destDir, throttleBps, d, now)
			lastW = written
		}
		a.Perf.SetBuffer(dstID, "dest", destLabel, destDir, fillPct, stalls, now)
	}
}

// ---- chunk-level operations -------------------------------------------

// stagedPayloadPresent reports whether the package's staged payload still exists
// on disk — the local artifact a fresh copy can be re-written from.
func (a *App) stagedPayloadPresent(c *Chunk) bool {
	return c.StagedDir != "" && payloadPathIn(c.StagedDir, c) != ""
}

// refreshChunkStatus recomputes a package's lifecycle status from the best
// available evidence, per the multi-copy model: one bad copy never drags the
// whole package to FAILED while the staged artifact or another verified copy
// survives. FAILED stays reserved for build/staging failures (set directly by
// those paths); this never sets FAILED. PLANNED/BUILDING are pre-staging states
// owned by the build and left untouched (a write/verify can't run on them). The
// mid-write WRITING state IS resolved here — the write calls this at the end to
// transition to its evidence-based status.
func (a *App) refreshChunkStatus(c *Chunk) {
	switch c.Status {
	case "PLANNED", "BUILDING":
		return
	}
	switch {
	case c.VerifiedCopyCount() > 0:
		ok := true
		c.Status, c.Error, c.VerifyOK = "VERIFIED", "", &ok
	case c.CurrentCopyCount() > 0:
		// A copy exists but none verifies — written yet under-protected; the
		// per-copy state carries the failure, the package is not FAILED.
		bad := false
		c.Status, c.Error, c.VerifyOK = "WRITTEN", "", &bad
	case a.stagedPayloadPresent(c):
		c.Status, c.Error, c.VerifyOK = "STAGED", "", nil
	}
}

func (a *App) WriteChunk(id int, destDir string, bufferGB float64, blockMB int, throttleMbps float64, volumeID int, progress func(float64, string), opts ...PackageWriteOptions) (map[string]any, error) {
	return a.writeChunk(nil, id, destDir, bufferGB, blockMB, throttleMbps, volumeID, progress, false, packageWriteOptions(opts))
}

// chunkWritable is the check that a package can be written from staging now.
func chunkWritable(c *Chunk) error {
	if c.Spanned {
		return fmt.Errorf("package %s is spanned; use span-write (one tape at a time)", c.Name)
	}
	return chunkStagedForWrite(c)
}

// chunkStagedForWrite is the check, shared with span writes, that a package's
// last build succeeded and left its payload and sidecars in staging. A FAILED
// package (its build failed, or its staged payload was found damaged) is rebuilt
// first.
func chunkStagedForWrite(c *Chunk) error {
	if c.StagedDir == "" || (c.Status != "STAGED" && c.Status != "WRITTEN" && c.Status != "VERIFIED") {
		if c.Adopted {
			return fmt.Errorf("package %s is %s; %s", c.Name, c.Status, restageStep(c))
		}
		return fmt.Errorf("package %s is %s; build it first", c.Name, c.Status)
	}
	if payloadPathIn(c.StagedDir, c) == "" {
		return fmt.Errorf("staged payload missing under %s", c.StagedDir)
	}
	return checkStagedSidecars(c)
}

// writeChunk is WriteChunk into out when the caller already holds the output
// folder for destDir (a re-write), or into destDir opened here when out is nil.
// With rewrite, the copy at that folder becomes history only once the new one is
// fully on the medium, or at once if its payload was replaced by different bytes.
func (a *App) writeChunk(out *outFolder, id int, destDir string, bufferGB float64, blockMB int, throttleMbps float64, volumeID int, progress func(float64, string), rewrite bool, opts PackageWriteOptions) (map[string]any, error) {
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
	defer releaseBuffer()  // also on an early return; released as soon as the copy ends
	if throttleMbps <= 0 { // 0 = use configured default (which is itself 0 = unthrottled)
		throttleMbps = cfg.ThrottleMbps
	}
	c := a.Store.Chunk(id)
	if c == nil {
		return nil, fmt.Errorf("package %d not found", id)
	}
	repairSet, err := a.remakeUnrecordedRepairFiles(id, progress)
	if err != nil {
		return nil, err
	}
	// Other writes of this package may run too, but a rebuild would clear its folder.
	releasePackage, err := a.Store.shareWork(packageWorkKey(id), fmt.Sprintf("package %s is already being built or burned; wait for that job to finish", c.Name))
	if err != nil {
		return nil, err
	}
	defer releasePackage()
	if c = a.Store.Chunk(id); c == nil { // read again: a build may have just finished
		return nil, fmt.Errorf("package %d not found", id)
	}
	if err := a.stagedEmptyRefusal(c); err != nil {
		return nil, err
	}
	if err := chunkWritable(c); err != nil {
		return nil, err
	}
	// An encrypted package never goes to a drive that holds its key.
	keyNotice, err := a.checkKeyPlacement(c, destDir, cfg.KeystorePaths, opts.AllowKeyDrive)
	if err != nil {
		return nil, err
	}
	// The folder must be on the volume chosen (drive_match.go), checked before anything is written.
	driveUnconfirmed, driveRead, err := a.checkDriveMatch(volumeID, driveFolder(filepath.Join(destDir, c.Name)), append(a.sourceFolders(c.CollectionID), c.SrcRoot))
	if err != nil {
		return nil, err
	}
	enc := payloadPathIn(c.StagedDir, c)
	sources := append(a.sourceFolders(c.CollectionID), c.SrcRoot)
	// The destination is decided by where it really is, and every file is written
	// beneath the folder that was decided about (see outfolder.go).
	if out == nil {
		var err error
		if out, err = a.openOutFolder(destDir); err != nil {
			return nil, err
		}
		defer out.Close()
	}
	// Preserve whatever name the payload was staged under (current <name>.tar /
	// <name>.tar.gpg, or the legacy .tar.gpg for a plaintext package built before
	// the rename) so the on-medium payload stays consistent with its sidecars.
	payloadBase := filepath.Base(enc)
	// A plain write never replaces what is already in the package's folder: it
	// says what is there (this build, intact; a partial earlier write; something
	// else) and stops. Replacing it is the delete gate's "write-over".
	if !out.replace {
		if wo := inspectWriteTarget(c, out.Join(c.Name)); wo != nil {
			return nil, wo
		}
	}
	if err := out.MkdirAll(c.Name); err != nil {
		return nil, err
	}
	dest := out.Join(c.Name)
	if err := a.recheckDrive(volumeID, dest, sources, driveRead); err != nil {
		return nil, err
	}
	prior := priorBuildAt(c, dest) // which build this folder holds, before anything is written
	prior.Gone = a.goneCopyFolders(c)
	if driveRead.known() { // read once, before anything was written
		prior.Serial, prior.Partition = driveRead.Serial, driveRead.Part
	} else {
		prior.Serial, prior.Partition = driveSerialAt(dest), partitionIDAt(dest)
	}
	prior.DriveUnconfirmed = driveUnconfirmed
	var need int64
	entries, _ := os.ReadDir(c.StagedDir)
	for _, e := range entries {
		n := e.Name()
		// Skip staging-only files: dirs, the filelist, and the intermediate tar
		// that sits beside the ciphertext for encrypted packages. For a plaintext
		// package the tar IS the payload (n == payloadBase), so it is counted.
		if e.IsDir() || stagedOnlyFile(c, n) || n == copyIDFile {
			continue
		}
		if st, err := e.Info(); err == nil {
			need += st.Size()
		}
	}
	if free, err := destFree(destDir); err == nil && free < need {
		return nil, fmt.Errorf("destination too small: need %.1f GB, free %.1f GB", float64(need)/1e9, float64(free)/1e9)
	}

	c.Status = "WRITING"
	a.Store.UpdateChunk(c)
	// mediumFail: a write/medium error. The staged artifact is fine, so the
	// package falls back to its evidence-based status (STAGED, or still VERIFIED
	// via another copy) — never FAILED for a bad medium.
	mediumFail := func(err error) (map[string]any, error) {
		a.refreshChunkStatus(c)
		a.Store.UpdateChunk(c)
		if errors.Is(err, errPublishedNotDurable) {
			err = fmt.Errorf("%w. No copy was recorded. Check the drive and its cable, then write the package again: choose Overwrite for this folder, or use another folder", err)
		}
		return nil, err
	}
	// stagedFail: the staged artifact itself is corrupt (its bytes no longer hash
	// to enc_hash). That IS a package-level FAILED.
	stagedFail := func(err error) (map[string]any, error) {
		c.Status, c.Error = "FAILED", storedErrorText(err.Error())
		a.Store.UpdateChunk(c)
		return nil, err
	}

	progress(0.02, "writing payload")
	payloadRel := c.Name + "/" + payloadBase
	destPayload := out.Join(payloadRel)
	tmp, f, err := out.Create(payloadRel)
	if err != nil {
		return mediumFail(err)
	}
	streamHash, stats, err := ringCopyTo(enc, f, 0, 0, blockMB, bufferGB, throttleMbps,
		func(done, total int64) {
			frac := 0.0
			if total > 0 {
				frac = float64(done) / float64(total)
			}
			progress(0.02+frac*0.66, progBytes(done, total, "writing payload"))
		},
		a.ringPerfLive(enc, dest, volumeID, throttleMbps))
	releaseBuffer()      // the ring is done: do not hold the memory through the read-back
	c.RingStats = &stats // telemetry: proof the buffer decoupled read from a throttled write
	// A ringCopy read error (including a short/truncated source) must be reported as
	// the I/O error it is — checked BEFORE the hash comparison, so a read failure is
	// never masked as a stream-hash mismatch.
	if err != nil {
		out.Discard(tmp)
		return mediumFail(err)
	}
	if streamHash != c.EncHash {
		out.Discard(tmp)
		return stagedFail(fmt.Errorf("stream hash mismatch while writing (staged payload corrupted — %s)", restageStep(c)))
	}

	// Read-back verify: the payload gets its name only once it reads back off the
	// medium as the staged bytes. A copy that reads back differently is not
	// published and is recorded as failed.
	progress(0.70, "read-back verify")
	ok := true
	rb := streamHash
	if out.replace && prior.Present && volumeID <= 0 {
		volumeID = a.Store.EnsureUnregistered().ID
	}
	credit := &replacedCredit{s: a.Store, c: c, clear: func() bool { return a.Store.uncreditReplacedCopyLocked(c, volumeID, dest, prior) }}
	if out.replace && prior.Present {
		out.onReplace(credit.take) // a kill after it may leave the earlier copy's payload gone
	}
	if err := out.Commit(tmp, payloadRel, 0o644, streamHash); err != nil {
		if !errors.Is(err, errStageMismatch) {
			if errors.Is(err, errPublishedNotDurable) && volumeID > 0 {
				// The payload that was here has been replaced, by one the drive did
				// not confirm: a copy recorded here no longer has what earned its credit.
				credit.settle(func() bool {
					retired := a.Store.retireOverwrittenCopyLocked(c, volumeID, dest, prior)
					return a.Store.uncreditReplacedCopyLocked(c, volumeID, dest, prior) || retired
				})
			} else {
				credit.settle(nil) // nothing there was replaced
			}
			return mediumFail(err)
		}
		credit.settle(nil)
		ok, rb = false, "(differs from the staged payload)"
	}
	if ok {
		if volumeID <= 0 {
			volumeID = a.Store.EnsureUnregistered().ID
		}
		// The payload is on the medium. A copy at this folder holding other bytes is
		// gone, whatever happens next; one holding these same bytes is still good.
		credit.settle(func() bool { return a.Store.retireOverwrittenCopyLocked(c, volumeID, dest, prior) })
		if writeAfterPayloadHook != nil {
			if err := writeAfterPayloadHook(); err != nil {
				return mediumFail(err)
			}
		}
	}

	// replacedFile settles a file that took its name beside the payload and is not to be
	// relied on: a copy of the same bytes recorded here has no credit until it is checked.
	replacedFile := func() {
		credit.settle(func() bool { return a.Store.uncreditReplacedCopyLocked(c, volumeID, dest, prior) })
	}
	progress(0.78, "writing sidecars")
	unwritten := cloneSidecars(c.Sidecars)
	for _, e := range entries {
		if !ok {
			break
		}
		n := e.Name()
		// Skip the payload (streamed above) and the staging-only intermediate tar
		// and filelist; copy every real sidecar (par2 set, manifest, RESTORE.txt).
		if e.IsDir() || n == payloadBase || stagedOnlyFile(c, n) || n == copyIDFile {
			continue // on private media the ENCRYPTED manifest.json.gpg ships instead
		}
		sum, err := out.CopyIn(filepath.Join(c.StagedDir, n), c.Name+"/"+n, 0o644)
		if err != nil {
			if errors.Is(err, errPublishedNotDurable) {
				replacedFile()
			}
			return mediumFail(err)
		}
		if want, ok := c.Sidecars[n]; ok && sum != want {
			replacedFile()
			if isRepairFile(n) {
				return mediumFail(fmt.Errorf("repair file %s in staging changed during the write, so no copy was recorded. Use Make repair files again on the Packages tab, then write the package again", n))
			}
			return mediumFail(fmt.Errorf("staged sidecar %s changed during the write; %s", n, restageStep(c)))
		}
		delete(unwritten, n)
	}
	for n := range unwritten {
		if stagedOnlyFile(c, n) {
			delete(unwritten, n) // it never goes on the medium
		}
	}
	if ok && len(unwritten) > 0 { // gone from staging since it was checked
		return mediumFail(fmt.Errorf("staged files went missing during the write: %s. No copy was recorded; write the package again", joinCap(sidecarNames(unwritten), 3)))
	}

	// Last, this write's own ID: until it is in place, a copy of the same bytes that
	// was here keeps its ID and stays current.
	copyID := ""
	if ok {
		id, err := newCopyID()
		if err != nil {
			return mediumFail(err)
		}
		if err := writeCopyIDFile(out, c.Name, id); err != nil {
			return mediumFail(err)
		}
		copyID = id
	}

	now := time.Now().UTC()
	c.WrittenDest, c.WrittenAt = dest, &now
	if ok {
		c.VerifiedAt = &now
	}
	if volumeID <= 0 {
		volumeID = a.Store.EnsureUnregistered().ID
	}
	// Record the result on THIS copy; derive package status from all copies. A
	// bad read-back marks only this copy failed — the package stays healthy if
	// the staged payload or another verified copy is intact.
	if err := a.recheckDrive(volumeID, dest, sources, driveRead); err != nil {
		replacedFile() // what was there is gone, and what took its place earns nothing
		return mediumFail(err)
	}
	a.Store.RecordWrittenCopy(c, volumeID, dest, ok, copyID, prior)
	// Awareness: if this landed on a tape whose drive is actively encrypting (stenc),
	// record it on the volume so kits/inventories shout about the drive-key risk.
	a.noteTapeDriveEncryption(volumeID, cfg)
	readWords := ""
	if k := out.readKind(); k != "" {
		readWords = k.Words()
	}
	note := "write read-back"
	if readWords != "" {
		note += " (" + readWords + ")"
	}
	if n := out.unconfirmedNames(); n != "" {
		note += "; " + n
	}
	if !ok {
		note = "write read-back: hash mismatch medium=" + rb
	}
	a.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: ok, Path: destPayload, Note: note})
	a.refreshChunkStatus(c)
	a.Store.UpdateChunk(c)
	a.Store.Log("write", fmt.Sprintf("%s -> %s verify_ok=%v", c.Name, dest, ok))
	if ok {
		progress(1.0, "verified")
	} else {
		progress(1.0, "read-back MISMATCH — copy marked failed")
	}
	res := map[string]any{"chunk": c.Name, "dest": dest, "verify_ok": ok,
		"status": c.Status, "verified_copies": c.verifiedPlaces(a.volumesByID()), "ring_buffer": stats, "volume_id": volumeID}
	if readWords != "" {
		res["read_back"] = readWords
	}
	if copyID != "" {
		res["copy_id"] = copyID // which copy this write made: a later check of it is told from one of another
	}
	if keyNotice != "" {
		res["key_drive_notice"] = keyNotice
	}
	if bufferNote != "" {
		res["buffer_note"] = bufferNote
	}
	if n := out.unconfirmedNames(); n != "" {
		res["destination_notes"] = []string{n}
		a.Store.Log("write", dest+": "+n)
	}
	if repairSet != "" {
		res["repair_set"] = repairSet
	}
	return res, nil
}

// RewriteCopy re-writes the package's copy on volumeID from staging to the same
// destination folder. Once the write succeeds the old record is retained in history
// (superseded=true) beside a fresh Copy; a write that fails leaves a good copy
// current. This is the "Re-write this copy" affordance for a failed medium.
func (a *App) RewriteCopy(id, volumeID int, bufferGB float64, blockMB int, throttleMbps float64, progress func(float64, string), opts ...PackageWriteOptions) (map[string]any, error) {
	c := a.Store.Chunk(id)
	if c == nil {
		return nil, fmt.Errorf("package %d not found", id)
	}
	if c.Spanned {
		return nil, fmt.Errorf("package %s is spanned; re-write its segments via span-write", c.Name)
	}
	var dest string
	for i := range c.Copies {
		if c.Copies[i].VolumeID == volumeID && !c.Copies[i].Superseded {
			dest = c.Copies[i].Path
			break
		}
	}
	if dest == "" {
		return nil, fmt.Errorf("no current copy of %s on volume %d to re-write", c.Name, volumeID)
	}
	// Check the package and open the folder (deciding it and taking its lease)
	// first, so a re-write that cannot run changes nothing. WriteChunk rebuilds dest
	// as destDir/<name>, so the copy folder's parent is opened.
	if err := a.stagedEmptyRefusal(c); err != nil {
		return nil, err
	}
	if err := chunkWritable(c); err != nil {
		return nil, err
	}
	out, err := a.openOutFolderOver(filepath.Dir(dest))
	if err != nil {
		return nil, err
	}
	defer out.Close()
	return a.writeChunk(out, id, filepath.Dir(dest), bufferGB, blockMB, throttleMbps, volumeID, progress, true, packageWriteOptions(opts))
}

// packageBeingBuilt is why a check of this package has to wait.
func packageBeingBuilt(c *Chunk) string {
	return fmt.Sprintf("package %s is being built or burned; verify it when that job finishes", c.Name)
}

func (a *App) VerifyChunk(id int, destDir string) (map[string]any, error) {
	c := a.Store.Chunk(id)
	if c == nil {
		return nil, fmt.Errorf("package %d not found", id)
	}
	if c.Mirror {
		return nil, fmt.Errorf("%s is a mirror: its files are plain files on its drive, and its own check (Verify a medium, or the volume's mirror check) reads them", c.Name)
	}
	// A running build may change the hash this compares against, then take it back.
	release, err := a.Store.shareWork(packageWorkKey(id), packageBeingBuilt(c))
	if err != nil {
		return nil, err
	}
	defer release()
	base := destDir
	if base == "" {
		base = c.WrittenDest
	}
	enc := findPayload(base, c)
	if enc == "" {
		return nil, fmt.Errorf("payload for %s not found under %s (looked for %s, flat or in a %s/ folder)",
			c.Name, base, strings.Join(payloadNameCandidates(c), " or "), c.Name)
	}
	started := a.checkSeq.Add(1)
	var sums payloadSums
	read := decideCheck(checkMeet{File: enc, Root: base, // whether the hash matches is decided below, with what the copy was written with
		Read: func() (bool, error) {
			if e := faultFor(enc); e != nil {
				return false, e
			}
			var e error
			sums, e = sumForCheck(c, enc)
			return true, e
		}})
	at := CopyAt{Path: filepath.Dir(enc), Serial: driveSerialAt(base), Partition: partitionIDAt(base), Hash: sums.SHA256, Note: restoreNoteHash(filepath.Dir(enc))}
	a.identifyRead(c, &at)
	if at.IDErr != nil { // the copy ID file is there and cannot be read: the copy is not marked, not credited
		return nil, fmt.Errorf("the copy ID file of %s %s: %s", c.Name, couldNotRead, at.IDErr)
	}
	switch {
	case read.NotChecked():
		// Locked, refused, the drive pulled: it was not read, so nothing is recorded.
		return nil, fmt.Errorf("the payload of %s %s: %s", c.Name, couldNotRead, read.SysErr)
	case read.Failed(): // the drive reported an error reading the data
		credited, why, who, saveErr := a.driveReadFailure(c, at, enc, "media verify", read, started)
		res := map[string]any{"chunk": c.Name, "path": enc, "verify_ok": false, "repairable": false, "credited": credited, "not_credited": why,
			"reason": read.Text, "read_error": read.SysErr, "status": c.Status, "verified_copies": c.verifiedPlaces(a.volumesByID())}
		addCopyRef(res, who)
		noteNotSaved(res, saveErr)
		return res, nil
	}
	rb := sums.SHA256
	// The copy read is checked against what it was written with. A read that matches
	// no recorded copy (the staging folder, say) is compared with the current build.
	vals, found := a.Store.copyValuesAt(c, at)
	if !found {
		vals = unidentifiedValues(c)
	}
	payloadOK := rb == vals.PayloadHash
	adoptedAs := a.checkAdoptedCopy(c, enc, sums, vals.PayloadHash, nil)
	var rv repairVerdict // par2 is asked once; its answer is the verdict and `repairable`
	if !payloadOK && adoptedAs.State == "" {
		rv = a.par2Verdict(enc)
	}
	repairable := rv.State == repairYes
	payloadOK, repairable = adoptedAs.apply(&at, payloadOK, repairable)
	emptyCopy := payloadOK && a.isEmptyAdoptedCopy(c, enc, vals.KeyRef)
	if emptyCopy {
		payloadOK, repairable = false, false
	}
	var repair repairCheck
	if payloadOK && adoptedAs.settled() {
		repair = checkRepairFiles(c, vals.Sidecars, enc)
	}
	ok := payloadOK
	// A copy is the payload and its sidecars: they are read back too.
	sideErr, sideNot := checkCopySidecarsAt(c, vals.Sidecars, filepath.Dir(enc), base)
	if sideNot != nil {
		return nil, sideNot // a sidecar that cannot be read says nothing of the copy
	}
	if sideErr != nil || repair.lost() {
		ok = false
	}
	if !ok && !rootAnswers(base) { // the drive went away while it was read: a failure is not recorded
		return nil, fmt.Errorf("%s %s: the drive stopped answering during the check", c.Name, couldNotRead)
	}
	at.RepairLost = sideErr == nil && repair.lost()
	now := time.Now().UTC()
	// Record the result on the copy recorded at the folder that was read, and only
	// that one; the package status derives from ALL copies, so a single bad medium
	// never marks the package FAILED while another copy or the staged payload is
	// intact. A read that matches no recorded copy (the staging folder, say)
	// credits nothing.
	var credited int
	var why string
	unread := sideErr == nil && repair.unreadOnly()
	run := &driveRun{}
	who := a.creditedBy(c, func() { credited, why = a.creditCheck(c, at, ok, repairable, unread, started, run) })
	if ok && credited > 0 {
		c.VerifiedAt = &now
	}
	note := "media verify"
	switch {
	case sideErr != nil:
		note = "media verify: " + sideErr.Error()
	case emptyCopy:
		note = "media verify: the package on this copy holds no files (an earlier version replaced its data)"
	case !payloadOK:
		note = "media verify: hash mismatch medium=" + rb
	}
	if n := repair.note(); n != "" {
		note += " · " + n
	}
	if repairable {
		note += " · repairable with the par2 set on the medium"
	}
	note += adoptedAs.note(rb)
	if credited == 0 {
		note += " · no copy was credited: " + why
	}
	saveErr := a.recordCheck(c, VerifyEvent{At: now, OK: ok, Path: enc, Note: note, Advisory: credited == 0})
	res := map[string]any{"chunk": c.Name, "path": enc, "verify_ok": ok, "expected": vals.PayloadHash, "actual": rb,
		"repairable": repairable, "credited": credited, "not_credited": why, "reason": adoptedAs.lostCredit(payloadOK, credited, why), "status": c.Status, "verified_copies": c.verifiedPlaces(a.volumesByID())}
	if emptyCopy {
		res["reason"] = "The package on this copy holds no files: an earlier version replaced its data. The copy was not credited."
	}
	a.addRepairResult(res, repair, c, payloadOK, credited, sideErr)
	addCopyRef(res, who)
	run.addTo(res)
	a.addDamageResult(res, c, enc, !payloadOK && !emptyCopy, rv, adoptedAs)
	noteNotSaved(res, saveErr)
	return res, nil
}

// restoreFinding is the damage a restore found on the copy it read, to record once the
// repaired data is accepted.
type restoreFinding struct {
	at   CopyAt
	file string
}

// creditPackageCheck is the store's CreditPackageCheck, except that a spanned set
// rejoined in a folder without its whole par2 set changes no copy: the folder lacks
// those files, which says nothing of the tape they are on.
func (a *App) creditPackageCheck(c *Chunk, at CopyAt, ok, repairable bool, run *driveRun) (int, string) {
	return a.creditCheck(c, at, ok, repairable, false, a.checkSeq.Add(1), run)
}

// creditCheck is creditPackageCheck for a check that may not have read all it needed.
// started numbers the check from when it began reading.
func (a *App) creditCheck(c *Chunk, at CopyAt, ok, repairable, readErr bool, started int64, run *driveRun) (int, string) {
	if c.Spanned && at.RepairLost {
		return 0, "the repair files of this spanned set are not whole in this folder"
	}
	if a.stagingRefusal(c, at, ok) {
		return 0, "this folder is where Obelisk stages this package, not a copy of it"
	}
	at.overlapped = func(cp *Copy, ok bool) bool { return a.burnWaits.overlaps(c.ID, cp, ok, started) }
	a.checkFacts(c, &at, run)
	n, why := a.Store.CreditPackageCheck(c, at, ok, repairable)
	a.noteLearned(at, run)
	checked := ""
	if n > 0 {
		checked = at.CopyID
	}
	a.Store.resolveUnreadDiscs(c, checked, readErr) // a burned disc waiting may be the one read
	return n, why
}

// VerifyCampaign scans dest_dir for chunk folders/payloads whose names match
// cataloged chunks and re-verifies each against its enc_hash — "insert the
// tape/disc, verify everything on it in one click". Strictly read-only with
// respect to media; only the catalog's verify history/status is updated.
func (a *App) VerifyCampaign(destDir, level string, progress func(float64, string)) (map[string]any, error) {
	if strings.TrimSpace(destDir) == "" {
		return nil, fmt.Errorf("dest_dir required")
	}
	level = normLevel(level)
	byName := map[string]*Chunk{}
	for _, c := range a.Store.Chunks(0) {
		byName[c.Name] = c
	}
	entries, err := os.ReadDir(destDir)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", destDir, err)
	}
	type cand struct {
		c    *Chunk
		path string
	}
	var cands []cand
	var noData []cand // a folder named after a package with no data file in it: not checked
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() { // dest/NAME/<payload> (current or legacy name)
			if c, ok := byName[name]; ok {
				if p := payloadPathIn(filepath.Join(destDir, name), c); p != "" {
					cands = append(cands, cand{c, p})
				} else if !c.Spanned && !c.Mirror { // a spanned set has no one data file; a restore checks it
					noData = append(noData, cand{c, filepath.Join(destDir, name)})
				}
			}
			continue
		}
		// flat payload: dest/NAME.tar or dest/NAME.tar.gpg
		var base string
		if strings.HasSuffix(name, ".tar.gpg") {
			base = strings.TrimSuffix(name, ".tar.gpg")
		} else if strings.HasSuffix(name, ".tar") {
			base = strings.TrimSuffix(name, ".tar")
		} else {
			continue
		}
		if c, ok := byName[base]; ok {
			cands = append(cands, cand{c, filepath.Join(destDir, name)})
		}
	}
	// Native mirror packages whose files live under this medium (level applies).
	var mirrorTargets []*Chunk
	for _, c := range a.Store.Chunks(0) {
		if !c.Mirror {
			continue
		}
		for _, cp := range c.Copies {
			// A mirror's copy is recorded at the mount it was written to.
			if !cp.Superseded && normPath(cp.Path) == normPath(destDir) {
				mirrorTargets = append(mirrorTargets, c)
				break
			}
		}
	}
	serial, part := driveSerialAt(destDir), partitionIDAt(destDir) // which drive and partition are being read, when they can be found
	run := &driveRun{}
	if len(cands) == 0 && len(mirrorTargets) == 0 && len(noData) == 0 {
		return nil, fmt.Errorf("no cataloged packages or mirrors found on %s (looked for NAME/<payload>, NAME.tar[.gpg], or a mirror rooted here)", destDir)
	}
	var okCount, passed, skipped int      // credited to a copy; read correctly (credited or not); not read
	var damagedCount, repairableCount int // found damaged; of those, par2 says repairable
	results := make([]map[string]any, 0, len(cands)+len(noData))
	for _, nd := range noData {
		// Neither a pass nor a failure: the drive may hold the data elsewhere, or it may have
		// been taken off. Nothing is recorded; it counts as not checked.
		skipped++
		results = append(results, map[string]any{"chunk": nd.c.Name, "ok": false, "no_data_file": true,
			"skipped": "Its data file is not on this drive, so it was not checked", "path": nd.path, "level": VerifyB,
			"status": nd.c.Status, "verified_copies": nd.c.verifiedPlaces(a.volumesByID())})
	}
	for i, cd := range cands {
		progress(float64(i)/float64(len(cands)+len(mirrorTargets)), "verify "+cd.c.Name)
		release, busy := a.Store.shareWork(packageWorkKey(cd.c.ID), packageBeingBuilt(cd.c))
		if busy != nil { // neither a pass nor a failure: it was not read
			skipped++
			results = append(results, map[string]any{"chunk": cd.c.Name, "ok": false, "skipped": busy.Error(), "path": cd.path, "level": VerifyB,
				"status": cd.c.Status, "verified_copies": cd.c.verifiedPlaces(a.volumesByID())})
			continue
		}
		// Package payloads are ALWAYS level B — full content hash, no option.
		started := a.checkSeq.Add(1)
		var sums payloadSums
		read := decideCheck(checkMeet{File: cd.path, Root: destDir, // whether the hash matches is decided below
			Read: func() (bool, error) {
				if e := faultFor(cd.path); e != nil {
					return false, e
				}
				var e error
				sums, e = sumForCheck(cd.c, cd.path)
				return true, e
			}})
		if read.NotChecked() {
			// Locked by another program, refused, the drive pulled: it was not read, so it
			// is neither a pass nor a failure and nothing is recorded.
			release()
			skipped++
			results = append(results, map[string]any{"chunk": cd.c.Name, "ok": false, "unreadable": true, "skipped": couldNotRead,
				"error": read.SysErr, "path": cd.path, "level": VerifyB, "status": cd.c.Status, "verified_copies": cd.c.verifiedPlaces(a.volumesByID())})
			continue
		}
		var herr error // the drive reported an error reading the data
		if read.Failed() {
			herr = errors.New(read.SysErr)
		}
		h := sums.SHA256
		at := CopyAt{Path: filepath.Dir(cd.path), Serial: serial, Partition: part, Hash: h, Note: restoreNoteHash(filepath.Dir(cd.path))}
		a.identifyRead(cd.c, &at)
		if at.IDErr != nil { // the copy ID file is there and cannot be read: not checked
			release()
			skipped++
			results = append(results, map[string]any{"chunk": cd.c.Name, "ok": false, "unreadable": true, "skipped": couldNotRead,
				"error": at.IDErr.Error(), "path": cd.path, "level": VerifyB, "status": cd.c.Status, "verified_copies": cd.c.verifiedPlaces(a.volumesByID())})
			continue
		}
		vals, found := a.Store.copyValuesAt(cd.c, at)
		if !found {
			vals = unidentifiedValues(cd.c)
		}
		payloadOK := herr == nil && h == vals.PayloadHash
		var adoptedAs adoptProof
		if herr == nil {
			adoptedAs = a.checkAdoptedCopy(cd.c, cd.path, sums, vals.PayloadHash, func(_ float64, msg string) {
				progress((float64(i)+0.9)/float64(len(cands)+len(mirrorTargets)), cd.c.Name+": "+msg)
			})
		}
		var rv repairVerdict // par2 is asked once; its answer is the verdict and `repairable`
		if herr == nil && !payloadOK && adoptedAs.State == "" {
			rv = a.par2Verdict(cd.path)
		}
		repairable := rv.State == repairYes
		payloadOK, repairable = adoptedAs.apply(&at, payloadOK, repairable)
		emptyCopy := payloadOK && a.isEmptyAdoptedCopy(cd.c, cd.path, vals.KeyRef)
		if emptyCopy {
			payloadOK, repairable = false, false
		}
		var repair repairCheck
		if payloadOK && adoptedAs.settled() {
			repair = checkRepairFiles(cd.c, vals.Sidecars, cd.path)
		}
		ok := payloadOK
		note := "campaign"
		var sideErr, sideNot error
		if emptyCopy {
			note = "campaign: the package on this copy holds no files (an earlier version replaced its data)"
		} else if herr != nil {
			note = "campaign: the drive reported an error reading this copy: " + read.SysErr
			rv = repairVerdict{}
		} else if !ok {
			note = "campaign: hash mismatch"
			if repairable {
				note += " · repairable with the par2 set on the medium"
			}
		} else if sideErr, sideNot = checkCopySidecarsAt(cd.c, vals.Sidecars, filepath.Dir(cd.path), destDir); sideNot != nil {
			// a sidecar that cannot be read says nothing of the copy: handled below
		} else if sideErr != nil {
			ok, note = false, "campaign: "+sideErr.Error()
		} else if repair.lost() {
			ok, at.RepairLost = false, true
		}
		if sideNot != nil || (!ok && !rootAnswers(destDir)) {
			// A sidecar that cannot be read, or a drive that went away while it was read:
			// nothing is recorded and no credit is taken.
			release()
			skipped++
			why := ""
			if sideNot != nil {
				why = sideNot.Error()
			}
			results = append(results, map[string]any{"chunk": cd.c.Name, "ok": false, "unreadable": true, "skipped": couldNotRead,
				"error": why, "path": cd.path, "level": VerifyB, "status": cd.c.Status, "verified_copies": cd.c.verifiedPlaces(a.volumesByID())})
			continue
		}
		if n := repair.note(); n != "" {
			note += " · " + n
		}
		note += adoptedAs.note(h)
		now := time.Now().UTC()
		// Copy-level result, on the copy recorded where this payload was read and
		// only there; package status derives from all copies (a bad medium on this
		// campaign does not fail a package with other verified copies).
		var credited int
		var why string
		unread := herr != nil || sideErr == nil && repair.unreadOnly()
		who := a.creditedBy(cd.c, func() { credited, why = a.creditCheck(cd.c, at, ok, repairable, unread, started, run) })
		if ok {
			passed++
		}
		if ok && credited > 0 {
			cd.c.VerifiedAt = &now
			okCount++
		}
		if credited == 0 {
			note += " · no copy was credited: " + why
		}
		saveErr := a.recordCheck(cd.c, VerifyEvent{At: now, OK: ok, Path: cd.path, Note: note, Level: VerifyB, Advisory: credited == 0})
		release()
		row := map[string]any{"chunk": cd.c.Name, "ok": ok, "repairable": repairable, "path": cd.path, "level": VerifyB,
			"credited": credited, "reason": adoptedAs.lostCredit(payloadOK, credited, why),
			"status": cd.c.Status, "verified_copies": cd.c.verifiedPlaces(a.volumesByID())}
		if ok && credited == 0 && row["reason"] == "" {
			row["reason"] = why // good data and no credit: say why, and what to do
		}
		a.addRepairResult(row, repair, cd.c, payloadOK, credited, sideErr)
		if herr != nil {
			row["reason"], row["read_error"] = read.Text, read.SysErr
		}
		addCopyRef(row, who)
		noteNotSaved(row, saveErr)
		a.addDamageResult(row, cd.c, cd.path, herr == nil && !payloadOK && !emptyCopy, rv, adoptedAs)
		if _, damaged := row["repair_state"]; damaged {
			damagedCount++
			if row["repair_state"] == repairYes {
				repairableCount++
			}
		}
		results = append(results, row)
	}
	// Mirrors: verified at the chosen level (A/C advisory, B satisfies COMPLETE).
	mirrorResults := make([]map[string]any, 0, len(mirrorTargets))
	mirrorFailed := false
	for j, c := range mirrorTargets {
		progress(float64(len(cands)+j)/float64(len(cands)+len(mirrorTargets)), "verify mirror "+c.Name)
		listed, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return nil, err
		}
		m := checkMirror(listed, destDir, level)
		// Read outside what the job keeps: the drive may have been swapped since.
		if _, same := readAgain(destDir, DriveRead{Serial: strings.TrimSpace(serial), Part: strings.TrimSpace(part)}); !same {
			skipped++
			mirrorResults = append(mirrorResults, map[string]any{"chunk": c.Name, "ok": false, "unreadable": true, "skipped": driveChangedSkip,
				"level": level, "path": destDir})
			continue
		}
		if m.NotChecked() {
			// The folder or a file could not be read: not a failed check. Nothing is
			// recorded and the package's status does not change.
			skipped++
			mirrorResults = append(mirrorResults, map[string]any{"chunk": c.Name, "ok": false, "unreadable": true, "skipped": couldNotRead,
				"error": m.SysErr, "level": level, "path": destDir})
			continue
		}
		ok, checked, bad, firstBad := m.OK(), m.Checked, m.Bad, m.FirstBad
		now := time.Now().UTC()
		note := fmt.Sprintf("campaign mirror (%s): %d/%d ok", levelTag(level), checked-bad, checked)
		if !ok {
			note += " · first bad: " + firstBad
		}
		if m.ReadErrors > 0 {
			note += fmt.Sprintf(" · the drive reported an error reading %d file(s): %s", m.ReadErrors, m.SysErr)
		}
		var credited int
		who := a.creditedBy(c, func() {
			credited = a.creditCopyCheck(c, CopyAt{Path: destDir, Serial: serial, Partition: part}, ok, level, run)
		})
		if credited == 0 {
			note += " · the drive could not be told apart from another with a copy here, so no copy was credited"
		}
		// A copy found damaged loses its credit at once, and a check that changed a copy
		// is always followed by its event, the package's status and a save.
		if !ok {
			mirrorFailed = true
		}
		if ok && credited > 0 && level == VerifyB {
			c.VerifiedAt = &now
		}
		mSaveErr := a.recordCheck(c, VerifyEvent{At: now, OK: ok, Path: destDir, Note: note, Level: level, Advisory: !levelSatisfiesComplete(level) || credited == 0})
		if ok {
			passed++
		}
		if ok && credited > 0 && levelSatisfiesComplete(level) {
			okCount++ // an advisory (A/C) check verifies nothing
		}
		mrow := map[string]any{"chunk": c.Name, "ok": ok, "level": level,
			"checked": checked, "bad": bad, "advisory": !levelSatisfiesComplete(level), "path": destDir}
		if m.ReadErrors > 0 {
			mrow["read_error"], mrow["reason"] = m.SysErr, driveReadErrorText
		}
		addCopyRef(mrow, who)
		noteNotSaved(mrow, mSaveErr)
		mirrorResults = append(mirrorResults, mrow)
	}
	if (level == VerifyB && len(mirrorTargets) > 0) || mirrorFailed {
		if _, err := a.Store.RecomputeProtection(nil); err != nil {
			log.Printf("refreshing the protection summary: %v", err) // a cached tally; the next refresh retries
		}
	}
	total := len(cands) + len(mirrorTargets) + len(noData)
	progress(1.0, fmt.Sprintf("verified %d/%d ok", okCount, total))
	a.Store.Log("verify-campaign", fmt.Sprintf("%s: %d/%d ok (mirror level %s)", destDir, okCount, total, level))
	unreadable := 0
	for _, rows := range [][]map[string]any{results, mirrorResults} {
		for _, r := range rows {
			if r["unreadable"] == true {
				unreadable++
			}
		}
	}
	out := map[string]any{"dest_dir": destDir, "checked": total, "ok": okCount, "passed": passed, "skipped": skipped, "unreadable": unreadable, "level": level,
		"damaged": damagedCount, "repairable": repairableCount,
		"results": results, "mirror_results": mirrorResults}
	run.addTo(out)
	return out, nil
}

// countingReader counts the bytes read through it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (a *App) RestoreChunk(id int, sourceDir, outputDir string, members []string, progress func(float64, string)) (map[string]any, error) {
	// Stages of unrelated length: tag the messages (see progStep) so no time is
	// guessed from the bar, and give par2's own percentage as that stage's progress.
	emit, stage := progress, "restore"
	progress = func(p float64, msg string) { emit(p, progStep(stage, -1, msg)) }
	par2Step := func(name string, from, span float64) func(float64) {
		return par2Rising(func(f float64) { emit(from+span*f, progStep(name, f, fmt.Sprintf("%s %.0f%%", name, f*100))) })
	}
	c := a.Store.Chunk(id)
	if c == nil {
		return nil, fmt.Errorf("package %d not found", id)
	}
	if sourceDir == "" {
		sourceDir = c.WrittenDest
	}
	var restoreWarnings []string // non-fatal issues the operator must still see (e.g. a missing par2 set)
	// Restore writes only into an output folder authorized by the destination
	// guard: never a source, inside one or holding one, by real location. The
	// package is unpacked into a private work folder there, and each file then
	// gets its real name without ever replacing one (see restore_guard.go).
	// Where the guard is not available (macOS, the BSDs) a restore goes only into
	// a new folder that this restore creates (see newRestoreFolder).
	tgt, err := a.openRestoreTarget(outputDir)
	if err != nil {
		return nil, err
	}
	succeeded := false
	defer func() { a.closeRestoreTarget(tgt, succeeded) }()
	work := tgt.work
	restoreWarnings = append(restoreWarnings, tgt.notes...)
	enc := findPayload(sourceDir, c)
	if enc == "" {
		// Spanned restore drill: if the joined payload isn't present but the
		// segment files are (all copied into one scratch dir), rejoin them —
		// the same `cat seg* > payload` step RESTORE.txt documents by hand.
		if c.Spanned {
			joined, warns, jerr := rejoinSegments(sourceDir, work.abs, spanViewFor(c, sourceDir), progress)
			if jerr != nil {
				return nil, jerr
			}
			for _, wmsg := range warns {
				a.Store.Log("restore", c.Name+": "+wmsg)
			}
			restoreWarnings = append(restoreWarnings, warns...)
			enc = joined
		} else {
			return nil, fmt.Errorf("payload for %s not found under %s (point source at the package folder on the medium)", c.Name, sourceDir)
		}
	}
	par2Bin, err := a.tool("par2")
	if err != nil {
		return nil, err
	}
	var gpgBin string
	if c.Encrypted {
		if gpgBin, err = a.tool("gpg"); err != nil {
			return nil, err
		}
	}

	repaired := false
	var found *restoreFinding // damage a restore found on the copy it read
	payload, par2f := enc, enc+".par2"
	progress(0.05, "par2 verify")
	stage = "par2 verify"
	_, par2Err := os.Stat(par2f)
	was := "" // an adopted payload's own hash, when par2 did not accept it
	if par2Err == nil {
		verr := runPar2(par2Bin, par2LabelVerify, par2Step("par2 verify", 0.05, 0.05), "verify", par2f)
		stage = "restore"
		if verr != nil && c.Adopted {
			// Nothing else says the par2 set is the payload's own. What the catalog
			// recorded decides or, for an unchecked adoption, the records beside it.
			_, h, herr := valuesForPayload(c, enc)
			if herr != nil && !errors.Is(herr, errNoCopyMatches) {
				return nil, fmt.Errorf("reading the data to check it against its recorded hash: %w", herr)
			}
			was = h
			right := herr == nil
			if adoptedUnchecked(c) {
				right, _ = a.recordsGive(c, payload, h, h)
			}
			if right {
				verr = nil
			}
		}
		if verr != nil {
			// Repair works on a copy in the restore's work folder. The medium (and
			// whatever folder the package is read from, a source included) is only
			// ever read: par2 rewrites the file it repairs and leaves the damaged
			// original beside it.
			// Only when par2 says a repair is possible (exit 1): any other answer is
			// its own error, below, and more room would not help.
			// Which copy this is, taken now: what the restore finds is recorded on it,
			// whatever is mounted at the folder by the time it is done.
			readCopy := a.restoreReadOf(c, sourceDir, enc)
			var ex *exec.ExitError
			if errors.As(verr, &ex) && ex.ExitCode() == 1 {
				if err := a.checkRepairSpace(c, enc, sourceDir, outputDir, work, members, tgt.dest != nil); err != nil {
					// par2 said the data is damaged; the restore could not go on for room. The
					// hash decides whether it is this package's data that is damaged.
					if payloadOffRecord(c, enc) {
						a.recordRestoreDamage(c, readCopy, enc, true)
					}
					return nil, err
				}
			}
			progress(0.10, "par2 repair (on a copy)")
			stage = "par2 repair"
			copied, cerr := copyForRepair(enc, filepath.Join(work.abs, "repair"))
			if cerr != nil {
				return nil, fmt.Errorf("copying the package for repair: %w", cerr)
			}
			beforeRepair, _ := os.Stat(copied)
			rerr := runPar2(par2Bin, par2LabelRepair, par2Step("par2 repair", 0.10, 0.10), "repair", copied+".par2")
			stage = "restore"
			if rerr != nil {
				if errors.As(verr, &ex) && ex.ExitCode() == 2 && payloadOffRecord(c, enc) {
					a.recordRestoreDamage(c, readCopy, enc, false) // par2 says it cannot repair it, and the data is no build on record
				}
				return nil, fmt.Errorf("par2 repair failed: %v", rerr)
			}
			damaged := enc
			enc = copied
			// par2 also ends well when the copy needs no repair (the first read was bad,
			// the second good). Then it leaves no NAME.1 and the file is as it was.
			if par2Repaired(copied, beforeRepair) {
				repaired = true
				// Recorded below, once the repaired data is accepted by its recorded hash: a
				// par2 set that is another build's may "repair" a payload that was right.
				found = &restoreFinding{at: readCopy, file: damaged}
			} else {
				restoreWarnings = append(restoreWarnings, notRepairedWarning(c, sourceDir))
			}
		}
	}
	// par2 says only that the data fits the set beside it, which may be another
	// package's. The recorded hash always decides, after a repair too. Which copy this
	// is also decides the key.
	progress(0.20, "checking the data against its recorded hash")
	vals, h, verr := valuesForPayload(c, enc)
	// The one exception. Adoption once recorded the hash of what was on the medium,
	// damaged or not, so the right data may differ from it. It is warned about below
	// unless this package's own records have its hash.
	offRecord := errors.Is(verr, errNoCopyMatches) && adoptedUnchecked(c) && par2Err == nil
	if offRecord {
		vals, verr = recordedValues(c)[0], nil
	}
	switch {
	case errors.Is(verr, errNoCopyMatches):
		if par2Err != nil { // no par2 set, and the data is no build on record: it is damaged
			a.recordRestoreDamage(c, a.restoreReadOf(c, sourceDir, enc), enc, false)
		}
		return nil, hashRefusal(c, sourceDir, par2Err != nil)
	case verr != nil:
		return nil, fmt.Errorf("reading the data to check it against its recorded hash: %w", verr)
	}
	if found != nil { // the repaired data is accepted: the copy that was read was damaged
		a.recordRestoreDamage(c, found.at, found.file, true)
	}
	confirmed := !offRecord // by the recorded hash, or by the package's own records
	if c.Adopted && !adoptionProven(c, h) {
		if _, clean := a.recordsGive(c, payload, nonEmpty(was, h), h); clean {
			confirmed = true
		} else {
			warning := unprovenRestore
			if !repaired && foundDamaged(c) {
				warning = damagedRestore
			}
			restoreWarnings = append(restoreWarnings, warning)
		}
	}

	// A new restore folder (no destination guard) is unpacked into by path: it
	// must still be the folder that was created and checked.
	if tgt.dest == nil {
		if err := tgt.stillTheFolder(); err != nil {
			return nil, err
		}
	}
	if !c.Encrypted {
		// Unencrypted: the payload is a plain tar; extract it directly, no gpg.
		// Obelisk reads the tar itself (tarpkg.go): member names are matched
		// exactly as stored, whatever their characters, and never read as options.
		progress(0.25, "extract")
		pf, err := os.Open(enc)
		if err != nil {
			return nil, err
		}
		xerr := extractTarGuarded(bufio.NewReaderSize(pf, 1<<20), tgt.into, members, tgt.madeSet(), tgt.probeDir())
		pf.Close()
		if isNameClash(xerr) {
			return nil, xerr
		}
		if xerr != nil {
			return nil, fmt.Errorf("tar extract failed: %v", xerr)
		}
		res, err := a.finishRestore(c, tgt, sourceDir, outputDir, members, repaired, restoreWarnings, progress)
		succeeded = err == nil
		return res, err
	}

	progress(0.25, "decrypt + extract")
	pass, err := a.Passphrase(vals.KeyRef)
	if err != nil {
		return nil, err
	}
	gs, err := newGpgSession(gpgBin)
	if err != nil {
		return nil, err
	}
	defer gs.close()
	gpg := helperCommand(gpgBin, gs.decryptArgs(enc)...)
	gpg.Stdin = strings.NewReader(pass)
	pipe, err := gpg.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var gpgErr strings.Builder
	gpg.Stderr = &gpgErr
	if err := gpg.Start(); err != nil {
		return nil, err
	}
	counted := &countingReader{r: pipe}
	terr := extractTarGuarded(bufio.NewReaderSize(counted, 1<<20), tgt.into, members, tgt.madeSet(), tgt.probeDir())
	killed := false
	if terr != nil && counted.n > 0 && !isNameClash(terr) {
		// The tar failed partway: stop decrypting what will not be unpacked.
		killed = gpg.Process.Kill() == nil
	}
	_, _ = io.Copy(io.Discard, pipe)
	gerr := gpg.Wait()
	// gpg's own failure comes first: a wrong passphrase gives an empty stream,
	// which the tar reader would otherwise report as a missing member.
	if gerr != nil && !killed && !confirmed {
		return nil, fmt.Errorf("%w (%s)", hashRefusal(c, sourceDir, false), nonEmpty(tail(strings.TrimSpace(gpgErr.String()), 200), "gpg: "+gerr.Error()))
	}
	if gerr != nil && !killed {
		return nil, fmt.Errorf("gpg decrypt failed: %s", tail(gpgErr.String(), 400))
	}
	if isNameClash(terr) && gerr == nil {
		return nil, terr
	}
	if terr != nil {
		// gpg may have failed on its own before it was stopped (a damaged
		// payload fails its integrity check partway): keep what it said. It
		// runs quiet, so stderr holds only warnings and errors.
		if g := strings.TrimSpace(gpgErr.String()); killed && g != "" {
			return nil, fmt.Errorf("tar extract failed: %v (%s)", terr, tail(g, 400))
		}
		return nil, fmt.Errorf("tar extract failed: %v", terr)
	}
	res, err := a.finishRestore(c, tgt, sourceDir, outputDir, members, repaired, restoreWarnings, progress)
	succeeded = err == nil
	return res, err
}

// hashRefusal is a restore stopped because the data matches no copy on record. It may
// still be good, so the message says how to restore it without Obelisk.
func hashRefusal(c *Chunk, sourceDir string, noPar2 bool) error {
	why, byHand := "It may be another package's, or an earlier build the catalog has no record of", "par2 and tar"
	if c.Encrypted {
		byHand = "par2, gpg and tar"
	}
	if noPar2 {
		why = "With no par2 present beside it, it is most likely damaged and cannot be repaired from here, so use another copy if you have one"
		byHand = strings.TrimPrefix(strings.TrimPrefix(byHand, "par2 and "), "par2, ")
	}
	if adoptedUnchecked(c) {
		why += ". This package was adopted, so its recorded hash may also be of data that was damaged that day"
	}
	return fmt.Errorf("the data under %s does not match the recorded hash of any copy of %s, so nothing was restored. %s. If you know it is the right data, restore it by hand with %s, as the RESTORE.txt beside it says, and check the files", sourceDir, c.Name, why, byHand)
}

// finishRestore publishes what was extracted into the work folder to its real
// names in the output folder (refusing any name already taken) and reports.
func (a *App) finishRestore(c *Chunk, tgt *restoreTarget, sourceDir, outputDir string, members []string, repaired bool, warnings []string, progress func(float64, string)) (map[string]any, error) {
	progress(0.9, "placing restored files")
	_, hadList := os.Lstat(filepath.Join(tgt.into, bagPayloadManifestName))
	n, warns, err := tgt.publish()
	if err != nil {
		if stop := a.stopOnDestinationChange("restore", err, n); stop != nil {
			return nil, stop
		}
		return nil, err
	}
	warnings = append(warnings, warns...)
	progress(1.0, "restored")
	a.Store.Log("restore", fmt.Sprintf("%s -> %s: %d file(s) (repaired=%v)", c.Name, outputDir, n, repaired))
	res := restoreResult(c, outputDir, repaired, warnings)
	if repaired {
		res["repair_note"] = repairedNote(c, sourceDir)
		a.Store.Log("restore", res["repair_note"].(string))
	}
	res["files"] = restoredCount(n, hadList == nil, members)
	return res, nil
}

// restoreResult builds the restore job's result map, attaching any non-fatal
// warnings (e.g. a par2 set that couldn't be placed beside a rejoined payload) so
// the operator sees them on the job — never a silently incomplete restore.
func restoreResult(c *Chunk, outputDir string, repaired bool, warnings []string) map[string]any {
	res := map[string]any{"chunk": c.Name, "repaired": repaired, "output": outputDir}
	if len(warnings) > 0 {
		res["warnings"] = warnings
	}
	return res
}

// tail keeps the last n bytes of helper output, cut on a character boundary and
// cleaned for storage (see cleanToolText).
func tail(s string, n int) string {
	if len(s) > n {
		s = s[len(s)-n:]
		for len(s) > 0 && !utf8.RuneStart(s[0]) {
			s = s[1:]
		}
	}
	return cleanToolText(s, n)
}

// copyFile copies src to dst through a new staging file beside dst, created
// exclusively and given the name dst once flushed, only if nothing is at dst: a
// file already there is never replaced or written through (the error wraps
// fs.ErrExist).
func copyFile(src, dst string) error { return copyFileAs(src, dst, false) }

// copyFileOver is copyFile that replaces a file Obelisk made at dst, as a name
// (never written through). Only for a file of a staged package Obelisk built.
func copyFileOver(src, dst string) error { return copyFileAs(src, dst, true) }

func copyFileAs(src, dst string, replace bool) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := createStage(dst, 0o644)
	if err != nil {
		return err
	}
	tmp := out.Name()
	_, err = io.Copy(out, in)
	if err == nil {
		// Same rule as the payload stream: a sidecar (par2 block, manifest,
		// RESTORE.txt) whose final flush fails is a sidecar that is not on the
		// medium, and the caller must hear about it rather than read a nil error.
		err = finalizeWrite(out, dst)
	}
	if err == nil {
		if replace {
			err = renameReplacing(tmp, dst)
		} else {
			err = publishNoReplace(tmp, dst)
		}
	}
	if err != nil {
		out.Close()
		_ = removeStage(tmp)
	}
	return err
}

// driveSerialAt is the serial of the drive holding path, or "" when it cannot
// be found. A variable so tests need not probe disks.
var driveSerialAt = func(path string) string {
	if id, err := resolveDeviceIdentity(path); err == nil {
		return id.Serial
	}
	return ""
}

// partitionIDAt is the partition ID of the volume holding path (see
// Volume.PartitionID), or "" when it cannot be found. A variable so tests need
// not probe disks.
var partitionIDAt = func(path string) string {
	if id, err := resolvePartitionID(path); err == nil {
		return id
	}
	return ""
}

// destFree is the free space at a write's destination. A variable so a test can
// make a medium full.
var destFree = diskFree

// WriteChunkOver writes the package to destDir over what is already in its
// folder there. Only the delete gate's "write-over" runs it, after the typed word
// (removal_rule_test.go, gateOnly).
func (a *App) WriteChunkOver(id int, destDir string, bufferGB float64, blockMB int, throttleMbps float64, volumeID int, progress func(float64, string), opts ...PackageWriteOptions) (map[string]any, error) {
	out, err := a.openOutFolderOver(destDir)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	return a.writeChunk(out, id, destDir, bufferGB, blockMB, throttleMbps, volumeID, progress, true, packageWriteOptions(opts))
}
