package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// burn_hold.go — the credit of the copies a burn may replace. A burn writes over the
// disc in the drive. Before it runs, the copies that disc may hold lose their credit
// (as for a write over a medium): the copy of this package whose ID the disc shows,
// the copy of any other package whose folder the disc shows, and, when the person
// picked a disc volume, this package's copies on that volume. The credit comes back
// if the burn never started or the disc reads back unchanged; a burn that worked
// retires those copies; otherwise they stay current without credit, not failed.

type burnHold struct {
	ch     *Chunk
	ids    []string // IDs the disc may show for the copies held
	vol    int      // the picked volume, whose copies are held too
	credit *replacedCredit
}

type burnHolds []*burnHold

// holdDiscCredit finds what the disc at mount shows and holds the credit back. A
// disc that is not in the verify folder yet shows nothing, so only the copies on the
// picked volume can be held then. all is every copy the burn may write over, and
// holds those of them that had credit to hold back.
func (a *App) holdDiscCredit(c *Chunk, volumeID int, mount string) (holds, all burnHolds, onDisc string, err error) {
	add := func(ch *Chunk, id string, vol int) {
		ids := []string{}
		if id != "" {
			ids = append(ids, id)
		}
		if vol > 0 {
			_, onVol := a.Store.currentCopyIDs(ch, vol)
			ids = append(ids, onVol...)
		}
		h := &burnHold{ch: ch, ids: ids, vol: vol}
		h.credit = &replacedCredit{s: a.Store, c: ch, status: func() {
			// Another package's FAILED or WRITING state is not the burn's to change.
			if ch.ID != c.ID && (ch.Status == "FAILED" || ch.Status == "WRITING") {
				return
			}
			a.refreshChunkStatus(ch)
		},
			clear: func() bool {
				changed := false
				if id != "" {
					changed = a.Store.uncreditReplacedCopyLocked(ch, 0, "", priorBuild{NotAPlace: true, CopyID: id})
				}
				if vol > 0 && a.Store.uncreditVolumeCopiesLocked(ch, vol) {
					changed = true
				}
				return changed
			}}
		holds = append(holds, h)
	}
	seenOwn := false
	if mount != "" {
		for _, ch := range a.Store.Chunks(0) {
			if ch.Mirror || ch.Spanned {
				continue
			}
			p := findPayload(mount, ch)
			if p == "" {
				continue
			}
			id, _ := copyIDAt(ch, filepath.Dir(p))
			if ids, _ := a.Store.currentCopyIDs(ch, 0); id == "" || !ids[id] {
				continue
			}
			if ch.ID == c.ID {
				seenOwn, onDisc = true, id
				add(ch, id, volumeID)
			} else {
				add(ch, id, 0)
			}
		}
	}
	if !seenOwn && volumeID > 0 {
		add(c, "", volumeID)
	}
	var held burnHolds
	for _, h := range holds {
		if err := h.credit.take(); err != nil {
			holds.settle(nil)
			return nil, nil, "", err
		}
		if len(h.credit.taken) > 0 { // nothing counted there: nothing was held, nothing to say
			held = append(held, h)
		}
	}
	return held, holds, onDisc, nil
}

// barBurner runs before the burner does: all are the holds, taken at since. It bars
// every check of what may be written over (burn_disc.go), and takes back what a check
// gave between the hold and the bar.
func (a *App) barBurner(all burnHolds, mount string, since time.Time) *burnBar {
	x := a.burnWaits.bar(all, mount)
	for _, h := range all {
		if a.Store.uncreditCheckedSince(h.ch, h.ids, h.vol, since) {
			a.refreshChunkStatus(h.ch)
			a.Store.UpdateChunk(h.ch)
		}
	}
	return x
}

// settle gives the credit back (ok to give back all), or, with only, just those held.
func (h burnHolds) settle(only map[*burnHold]bool) {
	for _, x := range h {
		if only == nil || only[x] {
			x.credit.settle(nil)
		}
	}
}

// intact: the disc still shows this copy, unchanged and with its repair files.
func (a *App) holdIntact(h *burnHold, mount string) bool {
	if mount == "" {
		return false
	}
	p := findPayload(mount, h.ch)
	if p == "" {
		return false
	}
	id, _ := copyIDAt(h.ch, filepath.Dir(p))
	found := false
	for _, x := range h.ids {
		found = found || x == id
	}
	if !found {
		return false
	}
	vals, ok := a.Store.copyValuesByID(h.ch, id)
	if !ok || vals.PayloadHash == "" {
		return false
	}
	hash, err := hashFileHex(p)
	return err == nil && hash == vals.PayloadHash && !checkRepairFiles(h.ch, vals.Sidecars, p).lost()
}

// afterFailure settles a burn that ran and failed: the credit of each copy comes back
// only if its disc is read and found unchanged. It returns what to add to the
// message about the copies that stay held, "" when there are none.
func (a *App) afterFailure(x *burnBar, all burnHolds, c *Chunk, mount string) string {
	var notes []string
	for _, h := range all {
		if a.holdIntact(h, mount) {
			h.credit.settle(nil)
			a.burnWaits.lift(x, h.ch.ID) // not written over: a check still running may count
			continue
		}
		if len(h.credit.taken) > 0 {
			notes = append(notes, h.note(c))
		}
	}
	if len(notes) == 0 {
		return ""
	}
	return " " + strings.Join(notes, " ")
}

func (h *burnHold) note(c *Chunk) string {
	if h.ch.ID == c.ID {
		return "The disc held an earlier burn of this package; it is not known to be good now. Verify the disc, or burn it again."
	}
	return fmt.Sprintf("The disc held a copy of %s; it is not known to be good now. Verify it, or burn it again.", h.ch.Name)
}

// heldNotes says which other packages' copies are still held after a burn that worked
// but was not read back.
func (h burnHolds) heldNotes(c *Chunk) string {
	var notes []string
	for _, x := range h {
		if x.ch.ID != c.ID { // this package's own is said by "not read back"
			notes = append(notes, x.note(c))
		}
	}
	return strings.Join(notes, " ")
}

// retire makes history of the held copies after a burn that was read back, except
// one checked since the burner ended: that medium is not the one written over. A copy
// spoiled names, found bad only by a check that overlapped the burner, goes too. It says
// of each copy of another package that it no longer counts, for the disc line and the log.
func (h burnHolds) retire(c *Chunk, since time.Time, spoiled func(copyID string) bool) string {
	var notes []string
	for _, x := range h {
		if x.credit.retireTaken(since, spoiled) > 0 && x.ch.ID != c.ID {
			notes = append(notes, fmt.Sprintf("The disc held a copy of %s, which no longer counts.", x.ch.Name))
		}
	}
	return strings.Join(notes, " ")
}
