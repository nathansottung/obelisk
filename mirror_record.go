package main

// mirror_record.go — what a volume's mirror record credits while a mirror (full or
// "back up changes") replaces files there.
//
// Before the first file the record credits gets a new copy, every such file is moved
// in the record from its files to its unknown files, in one save that is on disk before
// anything is replaced. An unknown file is not counted as a copy. So a job killed at
// any point leaves no credit for a file that is gone, and the next run still knows
// which files there are Obelisk's own. When the run ends, also early, the files that
// were not replaced get their credit back (settleRecord).

import (
	"fmt"
	"sort"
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

// holdReplaced holds back, on disk, the credit of every file this run gives a new
// copy, before the first of them is published. Once per run. When it cannot be saved,
// none of those files may be replaced.
func (a *App) holdReplaced(collectionID int, vol *Volume, p *keepPlan) error {
	if p.held != nil {
		return p.heldErr
	}
	p.held = map[int]ChunkFileRef{}
	c := a.mirrorChunkOn(collectionID, vol.ID)
	if c == nil {
		return nil
	}
	files, err := a.Store.ChunkFiles(c.ID)
	if err == nil {
		for _, r := range files {
			if p.replaces[r.FileID] {
				p.held[r.FileID] = r
			}
		}
		if len(p.held) == 0 {
			return nil
		}
		if err = a.changeRecord(c, p.held, nil, p.held); err == nil {
			err = a.Store.SaveNow()
		}
	}
	if err != nil {
		p.heldErr = fmt.Errorf("the catalog could not be saved, so the file there was not replaced: %w", err)
	}
	return p.heldErr
}

// settleRecord ends what holdReplaced began: a held file that was not replaced is
// credited as it was. unstored are files whose name there now holds one the drive did
// not confirm: the record credits nothing at that name. confirmed are the run's own
// new refs, recorded next by the caller. It does its work once.
func (a *App) settleRecord(collectionID int, vol *Volume, p *keepPlan, unstored map[int]bool, confirmed []ChunkFileRef) error {
	if p.settled {
		return nil
	}
	c := a.mirrorChunkOn(collectionID, vol.ID)
	if c == nil {
		p.settled = true
		return nil
	}
	gone, back := map[int]ChunkFileRef{}, map[int]ChunkFileRef{}
	for id := range p.held {
		gone[id], back[id] = ChunkFileRef{}, p.held[id]
	}
	for id, u := range unstored {
		if u {
			gone[id] = ChunkFileRef{}
			delete(back, id)
		}
	}
	for _, k := range p.kept { // its name was given to a new copy
		delete(back, k.FileID)
	}
	for _, r := range confirmed {
		delete(back, r.FileID)
	}
	if len(gone) > 0 {
		if err := a.changeRecord(c, gone, back, nil); err != nil {
			return err
		}
	}
	p.settled = true
	return nil
}

// changeRecord takes the files in out from both of the record's lists, and adds
// credited to its files and unknown to its unknown files, in one save.
func (a *App) changeRecord(c *Chunk, out, credited, unknown map[int]ChunkFileRef) error {
	var lists [2][]ChunkFileRef
	changed := false
	for i, read := range []func(int) ([]ChunkFileRef, error){a.Store.ChunkFiles, a.Store.ChunkUnknownFiles} {
		refs, err := read(c.ID)
		if err != nil {
			return err
		}
		add := []map[int]ChunkFileRef{credited, unknown}[i]
		for _, r := range refs {
			if _, ok := out[r.FileID]; ok {
				changed = true
			} else {
				lists[i] = append(lists[i], r)
			}
		}
		for _, r := range add {
			lists[i], changed = append(lists[i], r), true
		}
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
