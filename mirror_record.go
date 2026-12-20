package main

// mirror_record.go — what a volume's mirror record credits while a mirror (full or
// "back up changes") replaces files there.
//
// Before the first file a record credits is replaced, every such file is moved in its
// record from the files to the unknown files, in one save that is on disk before
// anything is replaced. An unknown file is not counted as a copy. So a job killed at
// any point leaves no credit for a file that is gone, and the next run still knows
// which files there are Obelisk's own. When the run ends, also early, the files that
// were not replaced get their credit back (settleRecord). Credit follows the place on
// the drive: a file recorded there for another source folder, or for another archive
// mirrored to the same folder, is held too (planHolds).

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// mirrorRecord is what a volume's mirror record says of each file, by file ID.
type mirrorRecord struct {
	credited map[int]ChunkFileRef
	earlier  map[int]ChunkFileRef // credited, and held back or unknown
}

func (a *App) mirrorRecordOn(collectionID, volumeID int) (mirrorRecord, error) {
	rec := mirrorRecord{map[int]ChunkFileRef{}, map[int]ChunkFileRef{}}
	c := a.mirrorChunkOn(collectionID, volumeID)
	if c == nil {
		return rec, nil
	}
	files, err := a.Store.ChunkFiles(c.ID)
	if err != nil {
		return rec, err
	}
	unknown, err := a.Store.ChunkUnknownFiles(c.ID)
	if err != nil {
		return rec, err
	}
	for _, r := range unknown {
		rec.earlier[r.FileID] = r
	}
	for _, r := range files {
		rec.credited[r.FileID], rec.earlier[r.FileID] = r, r
	}
	return rec, nil
}

// heldRef is a ref that credits a file this run replaces, and where it does.
type heldRef struct {
	c   *Chunk
	ref ChunkFileRef
	at  []string // the run's paths
}

// refKey tells the refs of one record apart.
type refKey struct {
	id  int
	rel string
}

func keyOf(r ChunkFileRef) refKey { return refKey{r.FileID, r.RelPath} }

// planHolds finds every ref on the volume whose file this run replaces: in the run's
// own record (own), each file the run gives a new copy; and in every mirror record,
// this archive's or another's, any file recorded at a place that is replaced. Several
// folders mirrored together each have a subfolder the record does not name, so a file
// with another path there counts only when its recorded content is what is there.
func (a *App) planHolds(dest *DestRoot, own *Chunk, volumeID int, p *keepPlan, byRel map[string]*File) error {
	p.takes = map[string]bool{}
	mine, byHash, byName := map[int]string{}, map[string][]string{}, map[string]string{}
	for mrel, f := range byRel {
		if p.same[mrel] {
			continue
		}
		mine[f.ID] = mrel
		if hash, there := p.existing[mrel]; there {
			h := strings.ToLower(hash)
			byHash[h] = append(byHash[h], mrel)
			if !p.own[mrel] {
				byName[strictPathRules.key(mrel)] = mrel
			}
		}
	}
	for _, c := range a.Store.Chunks(0) {
		base := dest.Name()
		if c != own {
			if base = mirrorPathOn(c, volumeID); base == "" || len(byHash) == 0 {
				continue
			}
			if _, err := os.Stat(base); err != nil { // asked once, not for every file
				base = ""
			}
		}
		atDest := base != "" && normPath(base) == normPath(dest.Name())
		refs, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return err
		}
		for _, r := range refs {
			h := heldRef{c: c, ref: r}
			if mrel, ok := mine[r.FileID]; ok && c == own {
				h.at = []string{mrel}
			} else {
				for _, mrel := range byHash[strings.ToLower(r.Hash)] {
					if c == own && p.own[mrel] { // the record says whose this file is
						continue
					}
					if recordedAtPlace(base, r.RelPath, dest.Name(), mrel, byRel[mrel].RelPath) {
						h.at = append(h.at, mrel)
					}
				}
				if mrel, ok := byName[strictPathRules.key(r.RelPath)]; ok && atDest && len(h.at) == 0 {
					h.at = []string{mrel}
				}
			}
			if len(h.at) > 0 {
				p.holds = append(p.holds, h)
			}
			for _, mrel := range h.at {
				p.takes[mrel] = true
			}
		}
	}
	return nil
}

// mirrorPathOn is where a mirror package's current copy on the volume was written, or
// "" when it has none there.
func mirrorPathOn(c *Chunk, volumeID int) string {
	if c.Mirror {
		for _, cp := range c.Copies {
			if cp.VolumeID == volumeID && !cp.Superseded {
				return cp.Path
			}
		}
	}
	return ""
}

// recordedAtPlace reports whether a file recorded at rel under base is the one at mrel
// under dest, whose content is the same. The drive decides: it is when both paths open
// one file. When nothing is at the recorded path (base is "" when the folder is not
// reachable), or the folder differs only in its drive letter, the names decide.
func recordedAtPlace(base, rel, dest, mrel, sourceRel string) bool {
	letter := filepath.VolumeName(base) != filepath.VolumeName(dest) &&
		normPath(base[len(filepath.VolumeName(base)):]) == normPath(dest[len(filepath.VolumeName(dest)):])
	if base != "" && !letter {
		if there, err := os.Stat(filepath.Join(base, filepath.FromSlash(rel))); err == nil {
			fi, err := os.Stat(filepath.Join(dest, filepath.FromSlash(mrel)))
			return err != nil || os.SameFile(there, fi)
		}
	}
	k := strictPathRules.key(rel)
	return k == strictPathRules.key(mrel) || k == strictPathRules.key(sourceRel)
}

// holdReplaced holds back, on disk, the credit of every file this run replaces, before
// the first of them is. Once per run. When it cannot be saved, none of those files may
// be replaced.
func (a *App) holdReplaced(p *keepPlan) error {
	if p.held {
		return p.heldErr
	}
	p.held = true
	var err error
	for c, hs := range p.holdsByRecord() {
		out, unknown := map[refKey]bool{}, []ChunkFileRef{}
		for _, h := range hs {
			out[keyOf(h.ref)], unknown = true, append(unknown, h.ref)
		}
		if err = a.changeRecord(c, func(r ChunkFileRef) bool { return out[keyOf(r)] }, nil, unknown); err != nil {
			break
		}
	}
	if err == nil {
		err = a.Store.SaveNow()
	}
	if err != nil {
		p.heldErr = fmt.Errorf("the catalog could not be saved, so the file there was not replaced: %w", err)
	}
	return p.heldErr
}

func (p *keepPlan) holdsByRecord() map[*Chunk][]heldRef {
	out := map[*Chunk][]heldRef{}
	for _, h := range p.holds {
		out[h.c] = append(out[h.c], h)
	}
	return out
}

// settleRecord ends what holdReplaced began: a held file that was not replaced is
// credited as it was, and one that was is credited no more. unstored are files whose
// name there now holds one the drive did not confirm: the run's record credits nothing
// at that name. confirmed are the run's own new refs, recorded next by the caller. It
// does its work once.
func (a *App) settleRecord(collectionID int, vol *Volume, p *keepPlan, unstored map[int]bool, confirmed []ChunkFileRef) error {
	if p.settled {
		return nil
	}
	own := a.mirrorChunkOn(collectionID, vol.ID)
	records := map[*Chunk][]heldRef{}
	if p.held {
		records = p.holdsByRecord()
	}
	if own != nil && len(records[own]) == 0 {
		records[own] = nil // for unstored
	}
	again := map[int]bool{}
	for _, r := range confirmed {
		again[r.FileID] = true
	}
	for c, hs := range records {
		out, back := map[refKey]bool{}, []ChunkFileRef{}
		for _, h := range hs {
			out[keyOf(h.ref)] = true
			replaced := c == own && (unstored[h.ref.FileID] || again[h.ref.FileID])
			for _, mrel := range h.at {
				_, gone := p.keptBy[mrel]
				replaced = replaced || gone
			}
			if !replaced {
				back = append(back, h.ref)
			}
		}
		err := a.changeRecord(c, func(r ChunkFileRef) bool {
			return out[keyOf(r)] || c == own && unstored[r.FileID]
		}, back, nil)
		if err != nil {
			return err
		}
		if n := len(hs) - len(back); n > 0 && c.CollectionID != collectionID {
			a.Store.Log("mirror", fmt.Sprintf("%s: %d file(s) recorded in %s are no longer counted: this run put other files at their paths. Mirror that archive again, to a folder of its own", vol.Label, n, c.Name))
		}
	}
	p.settled = true
	return nil
}

// changeRecord takes the refs out picks from both of the record's lists, and adds
// credited to its files and unknown to its unknown files, in one save.
func (a *App) changeRecord(c *Chunk, out func(ChunkFileRef) bool, credited, unknown []ChunkFileRef) error {
	var lists [2][]ChunkFileRef
	changed := len(credited)+len(unknown) > 0
	for i, read := range []func(int) ([]ChunkFileRef, error){a.Store.ChunkFiles, a.Store.ChunkUnknownFiles} {
		refs, err := read(c.ID)
		if err != nil {
			return err
		}
		for _, r := range refs {
			if out(r) {
				changed = true
			} else {
				lists[i] = append(lists[i], r)
			}
		}
		lists[i] = append(lists[i], [][]ChunkFileRef{credited, unknown}[i]...)
		sort.Slice(lists[i], func(x, y int) bool { return lists[i][x].RelPath < lists[i][y].RelPath })
	}
	if !changed {
		return nil
	}
	var sum int64
	for _, r := range lists[0] {
		sum += r.SizeBytes
	}
	c.FileCount, c.EncBytes, c.DataBytes = len(lists[0]), sum, sum
	return a.Store.SetChunkLists(c, lists[0], &lists[1])
}

// unknownWithout is the record's unknown files without those in refs, which are
// credited again; nil when that changes nothing.
func (a *App) unknownWithout(collectionID int, vol *Volume, refs []ChunkFileRef) (*[]ChunkFileRef, error) {
	c := a.mirrorChunkOn(collectionID, vol.ID)
	if c == nil {
		return nil, nil
	}
	unknown, err := a.Store.ChunkUnknownFiles(c.ID)
	if err != nil || len(unknown) == 0 {
		return nil, err
	}
	known := map[int]bool{}
	for _, r := range refs {
		known[r.FileID] = true
	}
	left := []ChunkFileRef{}
	for _, r := range unknown {
		if !known[r.FileID] {
			left = append(left, r)
		}
	}
	return &left, nil
}
