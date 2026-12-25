package main

// store_chunks.go — package (chunk) file listings, reached only through these
// methods.
//
// A package's header, copies, segments and verify events are records the store
// keeps in memory on both engines. Its file listings (Files, and UnknownFiles for
// a mirror whose drive a partial scan could not fully read) can be a million
// entries: on the JSON engine they stay on the record, and on the database engine
// they live only in the chunk_file table and are read when asked for
// (catalogdb_chunks.go). Outside the store nothing reads a listing as a field,
// and nothing changes a package's copies, segments or verify events except
// through a method; TestPackages_OnlyTheStoreTouchesCatalogRecords checks both.

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
)

// The two listings of a package.
const (
	listFiles   = 0 // the files the package holds
	listUnknown = 1 // files an earlier scan found on a mirror that a later one could not read
)

// chunkListLocked returns a package's listing. On the JSON engine it is the
// record's own slice: read it, do not change it.
func (s *Store) chunkListLocked(ch *Chunk, list int) ([]ChunkFileRef, error) {
	if s.be != nil {
		return s.be.chunkFiles(ch.ID, list)
	}
	if list == listUnknown {
		return ch.UnknownFiles, nil
	}
	return ch.Files, nil
}

// setChunkListLocked replaces a package's listing.
func (s *Store) setChunkListLocked(ch *Chunk, list int, refs []ChunkFileRef) error {
	return s.setChunkListsLocked(ch, map[int][]ChunkFileRef{list: refs})
}

// setChunkListsLocked replaces the given listings of a package together: on the
// database engine either all of them are written or none.
func (s *Store) setChunkListsLocked(ch *Chunk, lists map[int][]ChunkFileRef) error {
	if err := s.heldLocked(); err != nil {
		return err
	}
	copied := map[int][]ChunkFileRef{}
	for list, refs := range lists {
		if refs != nil {
			refs = append(make([]ChunkFileRef, 0, len(refs)), refs...) // an empty list stays empty, not nil
		}
		copied[list] = refs
	}
	s.changedLocked()
	if s.be != nil {
		return s.be.chunkFilesPut(ch, s.chunkOrdLocked(ch), copied)
	}
	for list, refs := range copied {
		if list == listUnknown {
			ch.UnknownFiles = refs
		} else {
			ch.Files = refs
		}
	}
	return nil
}

// chunksLocked is the catalog's packages, for Store methods kept outside the
// store's own files. Read the records; change them only through Store methods.
func (s *Store) chunksLocked() []*Chunk { return s.c.Chunks }

// chunkOrdLocked is a package's place in the catalog's list of packages.
func (s *Store) chunkOrdLocked(ch *Chunk) int {
	for i, c := range s.c.Chunks {
		if c == ch {
			return i
		}
	}
	return len(s.c.Chunks)
}

// listing is one entry of a package's file list, with its package.
type listing struct {
	ch  *Chunk
	ref ChunkFileRef
}

// eachListingLocked calls fn for every file listed by the packages keep selects
// (their Files, not UnknownFiles). With idsOnly, only ref.FileID is filled (the
// database engine then reads nothing else). fn must not call Store methods.
func (s *Store) eachListingLocked(keep func(*Chunk) bool, idsOnly bool, fn func(ch *Chunk, ref ChunkFileRef) error) error {
	if s.be == nil {
		for _, ch := range s.c.Chunks {
			if !keep(ch) {
				continue
			}
			for _, ref := range ch.Files {
				if err := fn(ch, ref); err != nil {
					return err
				}
			}
		}
		return nil
	}
	byID := map[int]*Chunk{}
	var ids []int
	for _, ch := range s.c.Chunks {
		if keep(ch) {
			byID[ch.ID] = ch
			ids = append(ids, ch.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return s.be.listingScan(ids, nil, idsOnly, func(chunkID int, ref ChunkFileRef) error {
		return fn(byID[chunkID], ref)
	})
}

// eachListingHashLocked is eachListingLocked reading each listing's file ID, hash
// and size alone: the hash the listing records for that file, which is the file's own
// when the listing records none of its own (the database engine pins a listing to
// the file's hash before the file changes). One pass; on the database engine it
// joins the file only by its key.
func (s *Store) eachListingHashLocked(keep func(*Chunk) bool, fn func(ch *Chunk, fileID int, hash string, size int64) error) error {
	if s.be == nil {
		return s.eachListingLocked(keep, false, func(ch *Chunk, ref ChunkFileRef) error { return fn(ch, ref.FileID, ref.Hash, ref.SizeBytes) })
	}
	byID := map[int]*Chunk{}
	var ids []int
	for _, ch := range s.c.Chunks {
		if keep(ch) {
			byID[ch.ID] = ch
			ids = append(ids, ch.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return s.be.listingHashScan(ids, func(chunkID, fileID int, hash string, size int64) error {
		return fn(byID[chunkID], fileID, hash, size)
	})
}

// listingsOfFilesLocked calls fn for every package listing (Files) that names one
// of fileIDs, in any package.
func (s *Store) listingsOfFilesLocked(fileIDs []int, fn func(ch *Chunk, ref ChunkFileRef) error) error {
	if len(fileIDs) == 0 {
		return nil
	}
	if s.be == nil {
		want := idSet(fileIDs)
		for _, ch := range s.c.Chunks {
			for _, ref := range ch.Files {
				if want[ref.FileID] {
					if err := fn(ch, ref); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	byID := map[int]*Chunk{}
	for _, ch := range s.c.Chunks {
		byID[ch.ID] = ch
	}
	return s.be.listingScan(nil, fileIDs, false, func(chunkID int, ref ChunkFileRef) error {
		if ch := byID[chunkID]; ch != nil {
			return fn(ch, ref)
		}
		return nil
	})
}

// listingsOfContentLocked calls fn for every Files listing, of any file or none, in a
// package of archive collectionID that holds the bytes hash with the size size. A
// listing that records no hash never matches.
func (s *Store) listingsOfContentLocked(collectionID int, hash string, size int64, fn func(ch *Chunk, ref ChunkFileRef) error) error {
	if hash == "" {
		return nil
	}
	if s.be == nil {
		for _, ch := range s.c.Chunks {
			if ch.CollectionID != collectionID {
				continue
			}
			for _, ref := range ch.Files {
				if ref.Hash == hash && ref.SizeBytes == size {
					if err := fn(ch, ref); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	byID := map[int]*Chunk{}
	for _, ch := range s.c.Chunks {
		byID[ch.ID] = ch
	}
	return s.be.listingsOfHash(hash, func(chunkID int, ref ChunkFileRef) error {
		if ch := byID[chunkID]; ch != nil && ch.CollectionID == collectionID && ref.Hash == hash && ref.SizeBytes == size {
			return fn(ch, ref)
		}
		return nil
	})
}

// unlinkedListingsLocked calls fn for every Files listing that names no file
// (FileID 0, as a package adopted from a medium's manifest lists them) and holds
// one of hashes.
func (s *Store) unlinkedListingsLocked(hashes []string, fn func(ch *Chunk, ref ChunkFileRef) error) error {
	if len(hashes) == 0 {
		return nil
	}
	want := map[string]bool{}
	for _, h := range hashes {
		want[h] = true
	}
	if s.be == nil {
		for _, ch := range s.c.Chunks {
			for _, ref := range ch.Files {
				if ref.FileID == 0 && want[ref.Hash] {
					if err := fn(ch, ref); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	byID := map[int]*Chunk{}
	for _, ch := range s.c.Chunks {
		byID[ch.ID] = ch
	}
	return s.be.unlinkedListings(hashes, func(chunkID int, ref ChunkFileRef) error {
		if ch := byID[chunkID]; ch != nil && want[ref.Hash] {
			return fn(ch, ref)
		}
		return nil
	})
}

// ChunkFiles returns a copy of a package's file listing.
func (s *Store) ChunkFiles(chunkID int) ([]ChunkFileRef, error) {
	return s.chunkList(chunkID, listFiles)
}

// ChunkUnknownFiles returns a copy of the files an earlier scan found on a
// mirror's drive that a later, partial scan could not read.
func (s *Store) ChunkUnknownFiles(chunkID int) ([]ChunkFileRef, error) {
	return s.chunkList(chunkID, listUnknown)
}

func (s *Store) chunkList(chunkID, list int) ([]ChunkFileRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.chunkLocked(chunkID)
	if ch == nil {
		return nil, fmt.Errorf("package %d is not in the catalog", chunkID)
	}
	refs, err := s.chunkListLocked(ch, list)
	return append([]ChunkFileRef(nil), refs...), err
}

func (s *Store) chunkLocked(id int) *Chunk {
	for _, c := range s.c.Chunks {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// SetChunkFiles replaces a package's file listing and saves.
func (s *Store) SetChunkFiles(c *Chunk, files []ChunkFileRef) error {
	return s.setChunkList(c, listFiles, files)
}

// SetChunkUnknownFiles replaces the files a mirror's partial scan could not read.
func (s *Store) SetChunkUnknownFiles(c *Chunk, unknown []ChunkFileRef) error {
	return s.setChunkList(c, listUnknown, unknown)
}

// SetChunkLists replaces a package's file listing and, unless unknown is nil,
// its unknown files, together, with the header as it now is, in one save. Change
// the header's tallies before calling it, so they are saved with the listings.
func (s *Store) SetChunkLists(c *Chunk, files []ChunkFileRef, unknown *[]ChunkFileRef) error {
	lists := map[int][]ChunkFileRef{listFiles: files}
	if unknown != nil {
		lists[listUnknown] = *unknown
	}
	return s.setChunkLists(c, lists)
}

func (s *Store) setChunkList(c *Chunk, list int, refs []ChunkFileRef) error {
	return s.setChunkLists(c, map[int][]ChunkFileRef{list: refs})
}

func (s *Store) setChunkLists(c *Chunk, lists map[int][]ChunkFileRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chunkLocked(c.ID) != c {
		return fmt.Errorf("package %d is not in the catalog", c.ID)
	}
	if err := s.setChunkListsLocked(c, lists); err != nil {
		return err
	}
	return s.save()
}

// SetChunkSegments replaces a spanned package's segments and saves.
func (s *Store) SetChunkSegments(c *Chunk, segs []Segment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.Segments = append([]Segment(nil), segs...)
	return s.save()
}

// UpdateSegment changes one segment of a spanned package and saves.
func (s *Store) UpdateSegment(c *Chunk, idx int, change func(*Segment)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if idx < 0 || idx >= len(c.Segments) {
		return fmt.Errorf("package %s has no segment %d", c.Name, idx+1)
	}
	change(&c.Segments[idx])
	return s.save()
}

// CopyValues is what one copy on a medium was written with.
type CopyValues struct {
	KeyRef      string
	PayloadHash string
	TarHash     string
	Sidecars    map[string]string
}

// valuesOf is the values of cp: its own, or the package's for a copy that has none
// recorded.
func (c *Chunk) valuesOf(cp *Copy) CopyValues {
	if cp.PayloadHash == "" && cp.KeyRef == "" {
		return CopyValues{KeyRef: c.KeyRef, PayloadHash: c.EncHash, TarHash: c.TarHash, Sidecars: c.Sidecars}
	}
	return CopyValues{KeyRef: cp.KeyRef, PayloadHash: cp.PayloadHash, TarHash: cp.TarHash, Sidecars: cp.Sidecars}
}

// stampCopy records the package's current values on cp.
func (c *Chunk) stampCopy(cp *Copy) {
	cp.KeyRef, cp.PayloadHash, cp.TarHash = c.KeyRef, c.EncHash, c.TarHash
	cp.Sidecars = cloneSidecars(c.Sidecars)
}

// stampIfBare records the package's values on a copy that has none yet.
func (c *Chunk) stampIfBare(cp *Copy) {
	if cp.PayloadHash == "" && cp.KeyRef == "" {
		c.stampCopy(cp)
	}
}

func cloneSidecars(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// keyRefs is every key a copy of this package or its current build needs, the
// current build's first.
func (c *Chunk) keyRefs() []string {
	var out []string
	seen := map[string]bool{}
	add := func(ref string) {
		if ref != "" && !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	add(c.KeyRef)
	for i := range c.Copies {
		add(c.valuesOf(&c.Copies[i]).KeyRef)
	}
	return out
}

// spanSets is each tape set this package has on record as a whole verified copy,
// plus its current segments when no copy records them.
func (c *Chunk) spanSets() [][]Segment {
	var sets [][]Segment
	for i := range c.Copies {
		if cp := &c.Copies[i]; !cp.Superseded && len(cp.Segments) > 0 {
			sets = append(sets, cp.Segments)
		}
	}
	if len(sets) == 0 && len(c.Segments) > 0 {
		sets = append(sets, c.Segments)
	}
	return sets
}

// withSegments is a private view of the package with the given tape layout. The
// catalog's record is not changed.
func (c *Chunk) withSegments(segs []Segment) *Chunk {
	view := *c
	view.Segments = segs
	return &view
}

// recordedValues is every distinct set of values on record for this package: its
// current build first, then its copies.
func recordedValues(c *Chunk) []CopyValues {
	out := []CopyValues{{KeyRef: c.KeyRef, PayloadHash: c.EncHash, TarHash: c.TarHash, Sidecars: c.Sidecars}}
	seen := map[string]bool{c.EncHash: true}
	for i := range c.Copies {
		v := c.valuesOf(&c.Copies[i])
		if !seen[v.PayloadHash] {
			seen[v.PayloadHash] = true
			out = append(out, v)
		}
	}
	return out
}

// tapeSets is the package's current segments and each distinct set a current copy
// holds, so an older set's tapes stay findable after a rebuild.
func (c *Chunk) tapeSets() [][]Segment {
	var sets [][]Segment
	add := func(set []Segment) {
		if len(set) == 0 {
			return
		}
		for _, have := range sets {
			if reflect.DeepEqual(have, set) {
				return
			}
		}
		sets = append(sets, set)
	}
	add(c.Segments)
	for i := range c.Copies {
		if !c.Copies[i].Superseded {
			add(c.Copies[i].Segments)
		}
	}
	return sets
}

// allTapes is every segment of tapeSets, one entry for each tape's segment.
func (c *Chunk) allTapes() []Segment {
	var out []Segment
	seen := map[string]bool{}
	for _, set := range c.tapeSets() {
		for _, sg := range set {
			key := fmt.Sprintf("%d|%s|%d|%s", sg.VolumeID, normPath(sg.Dest), sg.Index, sg.Hash)
			if !seen[key] {
				seen[key] = true
				out = append(out, sg)
			}
		}
	}
	return out
}

// CopyKeyRefs is every key any copy on record needs, sorted.
func (s *Store) CopyKeyRefs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for _, c := range s.c.Chunks {
		for i := range c.Copies {
			if ref := c.valuesOf(&c.Copies[i]).KeyRef; ref != "" {
				seen[ref] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for ref := range seen {
		out = append(out, ref)
	}
	sort.Strings(out)
	return out
}

// pinCopyValues writes the package's current values onto any copy without its own,
// before a build changes them.
func (s *Store) pinCopyValues(c *Chunk) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i := range c.Copies {
		if cp := &c.Copies[i]; cp.PayloadHash == "" && cp.KeyRef == "" && (c.EncHash != "" || c.KeyRef != "") {
			c.stampCopy(cp)
			changed = true
		}
	}
	if changed {
		_ = s.save()
	}
}

// copyValuesAt is the values of the copy a check at at reads, if one fits.
func (s *Store) copyValuesAt(c *Chunk, at CopyAt) (CopyValues, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at.IDState == "ok" {
		for i := range c.Copies {
			if c.Copies[i].CopyID == at.CopyID {
				return c.valuesOf(&c.Copies[i]), true
			}
		}
	}
	fit, _, _ := s.copiesReadLocked(c, at)
	if len(fit) == 0 {
		return CopyValues{}, false
	}
	return c.valuesOf(&c.Copies[fit[0]]), true
}

// restoreNoteHash is the hash of the RESTORE.txt in a package folder on a medium, or
// "". Each build's note is its own, but every copy of a build has the same one, so
// it names a build and never, alone, a medium.
func restoreNoteHash(dir string) string {
	h, err := hashFileHex(filepath.Join(dir, "RESTORE.txt"))
	if err != nil {
		return ""
	}
	return h
}

// isUnregisteredLocked is whether the volume is the catch-all for media with no
// volume of their own, which can stand for any number of physical drives.
func (s *Store) isUnregisteredLocked(volumeID int) bool {
	for _, v := range s.c.Volumes {
		if v.ID == volumeID {
			return v.Label == "(unregistered)"
		}
	}
	return false
}

// verifiedCopyOn is a snapshot of the verified current copy on the volume.
func (s *Store) verifiedCopyOn(c *Chunk, volumeID int) (Copy, bool) {
	return s.verifiedCopyAt(c, volumeID, "")
}

// verifiedCopyAt is verifiedCopyOn for the copy at path, or the first one when path is "".
func (s *Store) verifiedCopyAt(c *Chunk, volumeID int, path string) (Copy, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range c.Copies {
		cp := c.Copies[i]
		if cp.VolumeID == volumeID && !cp.Superseded && cp.VerifyOK != nil && *cp.VerifyOK && (path == "" || normPath(cp.Path) == normPath(path)) {
			cp.KeyRef, cp.PayloadHash, cp.TarHash = c.valuesOf(&cp).KeyRef, c.valuesOf(&cp).PayloadHash, c.valuesOf(&cp).TarHash
			cp.Sidecars = cloneSidecars(c.valuesOf(&c.Copies[i]).Sidecars)
			cp.Segments = append([]Segment(nil), cp.Segments...)
			return cp, true
		}
	}
	return Copy{}, false
}

// SetStagedRepairFiles records the repair files of the staged build. Copies that still
// share the package's record keep the one they were written with.
func (s *Store) SetStagedRepairFiles(c *Chunk, record map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range c.Copies {
		c.stampIfBare(&c.Copies[i])
	}
	c.Sidecars = withRepairRecord(c.Sidecars, record)
	return s.save()
}

// RefilledFrom makes the package describe staging refilled from a copy with values
// vals. A spanned package gets that set's layout, with every tape still to write.
func (s *Store) RefilledFrom(c *Chunk, vals CopyValues, encBytes int64, stagedDir string, segs []Segment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.KeyRef, c.EncHash, c.TarHash, c.EncBytes = vals.KeyRef, vals.PayloadHash, vals.TarHash, encBytes
	c.Sidecars = cloneSidecars(vals.Sidecars)
	c.StagedDir = stagedDir
	for name := range vals.Sidecars {
		if strings.HasSuffix(name, ".manifest.json.gpg") {
			c.PrivateManifest = true
		}
	}
	if len(segs) > 0 {
		next := make([]Segment, len(segs))
		for i, sg := range segs {
			next[i] = Segment{Index: sg.Index, Bytes: sg.Bytes, Status: "PENDING", Par2: sg.Par2}
		}
		c.Segments = next
	}
	return s.save()
}

// dropNotedTapes removes the records noteOldTapes added, once the segments that
// hold the same locations are back.
func (s *Store) dropNotedTapes(c *Chunk, from, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n > 0 && from+n <= len(c.Copies) {
		c.Copies = append(c.Copies[:from:from], c.Copies[from+n:]...)
	}
}

// noteOldTapes records where each tape of a spanned set is before a build replaces
// the segments that say so. It runs first so a crash during the build loses none.
func (s *Store) noteOldTapes(c *Chunk, oldSegments []Segment) (added int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := map[string]bool{}
	for _, cp := range c.Copies {
		known[fmt.Sprintf("%d|%s", cp.VolumeID, normPath(cp.Path))] = true
		for _, sg := range cp.Segments { // a whole set is already on record as a copy
			known[fmt.Sprintf("%d|%s", sg.VolumeID, normPath(sg.Dest))] = true
		}
	}
	for _, sg := range oldSegments {
		key := fmt.Sprintf("%d|%s", sg.VolumeID, normPath(sg.Dest))
		if (sg.VolumeID == 0 && sg.Dest == "") || known[key] {
			continue
		}
		known[key] = true
		noted := Copy{VolumeID: sg.VolumeID, Path: sg.Dest, Superseded: true}
		c.stampCopy(&noted)
		c.Copies = append(c.Copies, noted)
		added++
	}
	return added
}

// contentKey names bytes within one archive: a hash and a size.
type contentKey struct {
	collectionID int
	hash         string
	size         int64
}

// creditFileKey names one file, at a hash ("" for a listing that records none).
type creditFileKey struct {
	fileID int
	hash   string
}

// fileCredits holds the verified physical copies (chunkPhysCopies) credited to
// files. Read it with of.
//
// A copy counts for a file when one of its package's listings holds the file's
// current content: the same hash and size, in the same archive, whatever the
// listing's file ID. So a renamed file keeps the credit of the package that holds
// its bytes under the old name, an edited file loses it, and files with equal bytes
// each count (the bytes can be restored for each). Two exceptions name the file by
// ID, and only as that file: a listing with a hash and no size (then the hash and ID
// decide), and a listing with no hash at all (a legacy or hand-made one), which
// counts for its own file whatever that file holds, as before. A listing with no
// hash is never matched by content. Both engines read an empty hash alike: the JSON
// engine keeps "" and the database keeps a zero-length value (or none, which reads
// as the file's own hash), and both come out as "" here.
type fileCredits struct {
	byContent map[contentKey]map[string]physCopy
	byFile    map[creditFileKey]map[string]physCopy
}

func newFileCredits() *fileCredits {
	return &fileCredits{map[contentKey]map[string]physCopy{}, map[creditFileKey]map[string]physCopy{}}
}

func addCopies[K comparable](m map[K]map[string]physCopy, k K, pcs map[string]physCopy) {
	dst := m[k]
	if dst == nil {
		dst = map[string]physCopy{}
		m[k] = dst
	}
	for sig, pc := range pcs {
		putCopy(dst, sig, pc)
	}
}

// add credits one listing: of a file with ID fileID (0 for none), holding the bytes
// hash and size, in a package of archive collectionID that has the copies pcs.
func (fc *fileCredits) add(collectionID, fileID int, hash string, size int64, pcs map[string]physCopy) {
	switch {
	case hash == "":
		if fileID != 0 {
			addCopies(fc.byFile, creditFileKey{fileID, ""}, pcs)
		}
	default:
		addCopies(fc.byContent, contentKey{collectionID, hash, size}, pcs)
		if size == 0 && fileID != 0 {
			addCopies(fc.byFile, creditFileKey{fileID, hash}, pcs)
		}
	}
}

// of is the copies that count for f (which needs ID, CollectionID, Hash, SizeBytes).
// The result may be shared: read it only.
func (fc *fileCredits) of(f *File) map[string]physCopy {
	var parts [3]map[string]physCopy
	if f.Hash != "" {
		parts[0] = fc.byContent[contentKey{f.CollectionID, f.Hash, f.SizeBytes}]
		parts[1] = fc.byFile[creditFileKey{f.ID, f.Hash}]
	}
	parts[2] = fc.byFile[creditFileKey{f.ID, ""}]
	var one map[string]physCopy
	n := 0
	for _, p := range parts {
		if len(p) > 0 {
			one, n = p, n+1
		}
	}
	if n <= 1 {
		return one
	}
	m := map[string]physCopy{}
	for _, p := range parts {
		for sig, pc := range p {
			putCopy(m, sig, pc)
		}
	}
	return m
}

// creditEntry is the credit index of one archive, as of a state of the catalog.
type creditEntry struct {
	gen     uint64 // Store.saveGen when it was built
	chunks  int    // packages in the catalog then
	credits *fileCredits
	// failed holds the files, by hash, of listings in packages with a copy whose last
	// verify failed (the folder tree's "validation" colouring).
	failed map[creditFileKey]bool
}

// creditsLocked is the credit index of an archive (0 for every archive): the
// verified physical copies (chunkPhysCopies) of its packages, not FAILED, credited to
// files by the content their listings hold (see fileCredits), and the files whose
// listings sit in a package with a failed copy. One pass over the listings, built
// again only when the catalog has changed since (every change to a file, package,
// listing, copy or volume is saved, which counts in saveGen), so opening one level
// of the folder tree after another does not read the listings each time. The result
// is shared: read it only. Caller holds s.mu.
func (s *Store) creditsLocked(collectionID int) (*fileCredits, map[creditFileKey]bool, error) {
	if e := s.credits[collectionID]; e != nil && e.gen == s.saveGen && e.chunks == len(s.c.Chunks) {
		return e.credits, e.failed, nil
	}
	s.creditBuilds++
	vols := map[int]*Volume{}
	for _, v := range s.c.Volumes {
		vols[v.ID] = v
	}
	locs := s.locationsMapLocked()
	pcsOf := map[int]map[string]physCopy{}
	failedChunk := map[int]bool{}
	for _, ch := range s.c.Chunks {
		if ch.Status == "FAILED" || collectionID != 0 && ch.CollectionID != collectionID {
			continue
		}
		for _, cp := range ch.Copies {
			if cp.VerifyOK != nil && !*cp.VerifyOK {
				failedChunk[ch.ID] = true
				break
			}
		}
		if pcs := chunkPhysCopies(ch, vols, locs); len(pcs) > 0 {
			pcsOf[ch.ID] = pcs
		}
	}
	credits, failed := newFileCredits(), map[creditFileKey]bool{}
	err := s.eachListingHashLocked(func(ch *Chunk) bool { return failedChunk[ch.ID] || pcsOf[ch.ID] != nil }, func(ch *Chunk, fileID int, hash string, size int64) error {
		if failedChunk[ch.ID] {
			failed[creditFileKey{fileID, hash}] = true
		}
		if pcs := pcsOf[ch.ID]; pcs != nil {
			credits.add(ch.CollectionID, fileID, hash, size, pcs)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if s.credits == nil {
		s.credits = map[int]*creditEntry{}
	}
	s.credits[collectionID] = &creditEntry{s.saveGen, len(s.c.Chunks), credits, failed}
	return credits, failed, nil
}

// PackageRecord returns a copy of a package with both of its listings filled in,
// as the package's own page shows it (nil when there is no such package).
func (s *Store) PackageRecord(id int) (*Chunk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.chunkLocked(id)
	if ch == nil {
		return nil, nil
	}
	out := *ch
	files, err := s.chunkListLocked(ch, listFiles)
	if err != nil {
		return nil, err
	}
	unknown, err := s.chunkListLocked(ch, listUnknown)
	if err != nil {
		return nil, err
	}
	out.Files = append([]ChunkFileRef{}, files...)
	out.UnknownFiles = append([]ChunkFileRef(nil), unknown...)
	return &out, nil
}

// PackageHeaders returns copies of an archive's packages (every package for 0)
// without their listings, which can hold a million entries; PackageRecord and
// ChunkFiles read one package's.
func (s *Store) PackageHeaders(collectionID int) []*Chunk {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Chunk
	for _, ch := range s.c.Chunks {
		if collectionID != 0 && ch.CollectionID != collectionID {
			continue
		}
		c := *ch
		c.Files, c.UnknownFiles = nil, nil
		out = append(out, &c)
	}
	return out
}

// packageJudgement is how an archive's protection profile judges its packages.
type packageJudgement struct {
	Status        map[int]string // package -> status against the whole profile
	Missing       map[int]string // package -> what the profile still wants, in words
	Adds          map[int]bool   // package -> filling the gap takes another copy
	OverdueOnly   map[int]bool   // package -> an overdue check is the only reason
	MirrorStatus  string         // the archive's mirrors taken together; empty when it has none
	MirrorMissing string
	MirrorAdds    bool
	MirrorOverdue bool
}

// packageProtection says how the archive's protection profile judges each of its
// packages (copies, media kinds, offsite, allowed media, check age), and its mirrors
// taken together. Home uses it to judge packages the per-file counts cannot.
func (s *Store) packageProtection(collectionID int) packageJudgement {
	s.mu.Lock()
	defer s.mu.Unlock()
	vols := map[int]*Volume{}
	for _, v := range s.c.Volumes {
		vols[v.ID] = v
	}
	locs := s.locationsMapLocked()
	prof := s.resolveProfileLocked(collectionID, "")
	out := packageJudgement{Status: map[int]string{}, Missing: map[int]string{}, Adds: map[int]bool{}, OverdueOnly: map[int]bool{}}
	union := map[string]physCopy{}
	mirrors := false
	for _, ch := range s.c.Chunks {
		if ch.CollectionID != collectionID || ch.Status == "FAILED" {
			continue
		}
		pcs := chunkPhysCopies(ch, vols, locs)
		if ch.Mirror {
			mirrors = true
			for k, v := range pcs {
				putCopy(union, k, v)
			}
			continue
		}
		d := dimsFromCopies(pcs, prof)
		out.Status[ch.ID] = statusFor(prof, d)
		out.Missing[ch.ID], out.Adds[ch.ID], out.OverdueOnly[ch.ID] = profileMissing(prof, d)
	}
	if mirrors {
		d := dimsFromCopies(union, prof)
		out.MirrorStatus = statusFor(prof, d)
		out.MirrorMissing, out.MirrorAdds, out.MirrorOverdue = profileMissing(prof, d)
	}
	return out
}

// profileMissing names, in words, what a profile still wants beyond what the copies give.
// addsCopy says whether filling the gap takes another copy; overdueOnly says an overdue
// check is the only reason (the verify-due warning already covers that).
func profileMissing(prof *Profile, d fileDims) (why string, addsCopy, overdueOnly bool) {
	if prof == nil {
		return "", false, false
	}
	var m []string
	hiddenKinds, hiddenOffsite := d.driveHides(prof)
	// gap names a shortfall. It takes another copy unless confirming a drive fills it.
	gap := false
	short := func(what string, hidden bool, confirmed, required int) {
		if hidden {
			what += " (drive not confirmed)"
		}
		m = append(m, what)
		gap = true
		if !hidden || confirmed < required {
			addsCopy = true
		}
	}
	if d.copies < prof.RequiredCopies {
		short("more checked copies", false, 0, 0)
	}
	if d.kinds < prof.RequiredDistinctMediaKinds {
		what := "another kind of media"
		if d.kinds+1 == 2 {
			what = "a second kind of media"
		}
		short(what, hiddenKinds, d.kindsConfirmed, prof.RequiredDistinctMediaKinds)
	}
	if d.offsite < prof.RequiredOffsiteCopies {
		short("an offsite copy", hiddenOffsite, d.offsiteConfirmed, prof.RequiredOffsiteCopies)
	}
	if d.disallowed {
		m = append(m, "one copy is on media the profile does not allow")
	}
	if d.stale {
		m = append(m, "a re-check, because a check is overdue")
	}
	overdueOnly = d.stale && !d.disallowed && !gap
	return strings.Join(m, ", "), addsCopy, overdueOnly
}

// packagesCovered says, for each package given, whether everything it holds is covered by
// the archive's current files: its listing is known and not empty, nothing is set aside as
// unknown, and every entry has a hash and is a current file of the same archive with that
// same hash. One lock, one read of each listing. A listing that cannot be read is not
// covered.
func (s *Store) packagesCovered(ids []int) map[int]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[int]bool, len(ids))
	for _, id := range ids {
		ch := s.chunkLocked(id)
		if ch == nil || ch.ListingUnknown {
			continue
		}
		refs, err := s.chunkListLocked(ch, listFiles)
		if err != nil || len(refs) == 0 {
			continue
		}
		if unknown, err := s.chunkListLocked(ch, listUnknown); err != nil || len(unknown) > 0 {
			continue
		}
		covered := true
		for _, ref := range refs {
			if ref.Hash == "" {
				covered = false
				break
			}
			f, err := s.fileLocked(ref.FileID)
			if err != nil || f == nil || f.CollectionID != ch.CollectionID || f.Hash != ref.Hash {
				covered = false
				break
			}
		}
		out[id] = covered
	}
	return out
}

// ---- the copy of a burned disc (burn_disc.go) --------------------------

// recordUnreadBurn records a disc that was burned and not yet read: a current copy
// with its ID and no verify result, and the burn's time on the queued disc. Both are
// written now, so they outlast a closed app.
func (s *Store) recordUnreadBurn(c *Chunk, d *BurnDisc, volumeID int, path, copyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	cp := Copy{VolumeID: volumeID, Path: path, WrittenAt: &now, CopyID: copyID}
	c.stampCopy(&cp)
	c.Copies = append(c.Copies, cp)
	burned := now
	d.BurnedAt = &burned
	return s.saveNowLocked()
}

// dropBurnCopy takes back the record of a burn whose disc turned out not to be in the
// folder it was read in. The disc is a new blank's job, so it loses its burn time.
func (s *Store) dropBurnCopy(c *Chunk, d *BurnDisc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := burnCopyIndexLocked(c, d.BurnedAt); i >= 0 {
		c.Copies = slices.Delete(c.Copies, i, i+1)
	}
	d.BurnedAt = nil
	_ = s.save()
}

// removeUnusedVolume takes away a volume that holds no copy and no file list, and says
// whether it did.
// It is for one a burn made and then had no use for.
func (s *Store) removeUnusedVolume(id int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.c.Chunks {
		for i := range c.Copies {
			if copyOnAny(c.Copies[i].VolumeID, c.Copies[i].Segments, map[int]bool{id: true}) {
				return false
			}
		}
	}
	if slices.ContainsFunc(s.c.Snapshots, func(n *VolumeSnapshot) bool { return n.VolumeID == id }) {
		return false
	}
	s.c.Volumes = slices.DeleteFunc(s.c.Volumes, func(v *Volume) bool { return v.ID == id })
	_ = s.saveNowLocked()
	return true
}

// settleBurnCopy records on a burn's copy what reading its disc found. A good disc
// is verified, on volumeID when one is given, and replaces the copy whose ID the
// drive showed before the burn. A good one is not recorded, and false returned, when
// overlapped says a burner may have written over it while it was read. A bad one is kept once for a place, on
// unregistered, as each try would otherwise leave another.
func (s *Store) settleBurnCopy(c *Chunk, burnedAt *time.Time, found, volumeID, unregistered int, path string, prior priorBuild, overlapped func(*Copy) bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := burnCopyIndexLocked(c, burnedAt)
	if i < 0 {
		return true
	}
	if found == discGood && overlapped != nil && overlapped(&c.Copies[i]) {
		return false
	}
	now := time.Now().UTC()
	cp := &c.Copies[i]
	ok := found == discGood
	cp.LastVerifiedAt, cp.VerifyOK, cp.Unidentified, cp.Repairable = &now, &ok, "", false
	switch found {
	case discGood:
		cp.Path = path // where it was read, if the verify folder has been set since
		cp.DriveUnconfirmed = prior.DriveUnconfirmed
		if volumeID > 0 {
			cp.VolumeID = volumeID
		}
	case discReadError: // may read another time: the copy keeps its ID and volume
	case discRepairLost:
		matched := true
		cp.VolumeID = unregistered
		cp.LastCheckAt, cp.LastCheckLevel, cp.LastCheckOK = &now, VerifyB, &matched // repairFilesLost
	default:
		cp.VolumeID, cp.CopyID = unregistered, ""
	}
	if !ok && found != discReadError {
		for j := range c.Copies {
			o := &c.Copies[j]
			if j != i && !o.Superseded && o.VolumeID == unregistered && normPath(o.Path) == normPath(cp.Path) &&
				o.VerifyOK != nil && !*o.VerifyOK && (found == discWrong || o.repairFilesLost()) {
				c.Copies = slices.Delete(c.Copies, i, i+1)
				_ = s.save()
				return true
			}
		}
	}
	if found == discGood || found == discRepairLost {
		sure, unsure := s.replacedByWriteLocked(c, cp.VolumeID, cp.Path, prior)
		for _, j := range sure {
			if j != i {
				c.stampIfBare(&c.Copies[j])
				c.Copies[j].Superseded = true
			}
		}
		clearCopyCredit(c, unsure)
	}
	_ = s.save()
	return true
}

// burnCheckRefusal is why the disc at at may not count for a burn's copy: what was
// settled about two media with one ID holds here as it does for Verify.
func (s *Store) burnCheckRefusal(c *Chunk, burnedAt *time.Time, at CopyAt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := burnCopyIndexLocked(c, burnedAt)
	if i < 0 {
		return nil
	}
	cp := &c.Copies[i]
	setAside := errors.New("this medium was set aside as a duplicate of the copy; write a new copy to it to give it its own ID")
	if kept, decided := keptByDrive(cp, at); decided {
		if kept {
			return nil
		}
		return setAside
	}
	for _, l := range cp.SetAside {
		if sameLocation(l, at) {
			return setAside
		}
	}
	if cp.Conflict != nil {
		return errors.New("two media hold this copy's ID; choose which one is the copy")
	}
	return nil
}

// setUnreadToBurnAgain puts a disc not read back, or not read whole, in line for a
// new blank. Its burn time stays until that burn starts, to say what was given up.
func (s *Store) setUnreadToBurnAgain(d *BurnDisc) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d.Status != discUnread && !readFailed(d) && !checkableFailure(d) {
		return fmt.Errorf("only a disc that has not been read back can be set to burn again")
	}
	d.Status, d.Detail = "PENDING", burnAgainDetail
	return s.save()
}

// retireGivenUp makes history of the copies on discs the person gave up, now that
// another disc has read good. One that was read good after all still counts.
func (s *Store) retireGivenUp(c *Chunk, burns []time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, at := range burns {
		if i := burnCopyIndexLocked(c, &at); i >= 0 {
			if cp := &c.Copies[i]; cp.VerifyOK == nil || !*cp.VerifyOK {
				c.stampIfBare(cp)
				cp.Superseded = true
			}
		}
	}
	_ = s.save()
}

// uncreditCheckedSince takes back the credit a check since t gave a copy a burn may
// have written over: one with one of these IDs, or on the volume. It reports whether
// anything changed.
func (s *Store) uncreditCheckedSince(c *Chunk, ids []string, volumeID int, t time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	since := func(at *time.Time) bool { return at != nil && !at.Before(t) }
	var idx []int
	for i := range c.Copies {
		cp := c.Copies[i]
		if cp.Superseded || len(cp.Segments) > 0 || !since(cp.LastVerifiedAt) && !since(cp.LastCheckAt) {
			continue
		}
		if cp.CopyID != "" && slices.Contains(ids, cp.CopyID) || volumeID > 0 && cp.VolumeID == volumeID {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return false
	}
	clearCopyCredit(c, idx)
	_ = s.save()
	return true
}

// checkedSince is whether the copy with this ID was checked after t.
func (s *Store) checkedSince(c *Chunk, copyID string, t time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	after := func(at *time.Time) bool { return at != nil && at.After(t) }
	return slices.ContainsFunc(c.Copies, func(cp Copy) bool {
		return cp.CopyID == copyID && (after(cp.LastVerifiedAt) || after(cp.LastCheckAt))
	})
}

// retireFailedBurnCopy makes history of the failed copy an earlier version recorded
// for a disc at path: under "(unregistered)", with no copy ID.
func (s *Store) retireFailedBurnCopy(c *Chunk, unregistered int, path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range c.Copies {
		cp := &c.Copies[i]
		if !cp.Superseded && len(cp.Segments) == 0 && cp.VolumeID == unregistered && cp.CopyID == "" &&
			normPath(cp.Path) == normPath(path) && cp.VerifyOK != nil && !*cp.VerifyOK && !cp.repairFilesLost() {
			c.stampIfBare(cp)
			cp.Superseded = true
		}
	}
	_ = s.save()
}

// moveBurnCopy records a burn's copy on the volume made for it.
func (s *Store) moveBurnCopy(c *Chunk, burnedAt *time.Time, volumeID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := burnCopyIndexLocked(c, burnedAt); i >= 0 {
		c.Copies[i].VolumeID = volumeID
		_ = s.save()
	}
}
