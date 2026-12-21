package main

import "testing"

func okp() *bool { b := true; return &b }

// Two copies of a package on one volume are one copy for protection: one failed
// drive loses both.
func TestPackages_VerifiedCopiesCountDistinctVolumes(t *testing.T) {
	c := &Chunk{Copies: []Copy{
		{VolumeID: 1, Path: "a", VerifyOK: okp()},
		{VolumeID: 1, Path: "b", VerifyOK: okp()},
	}}
	if got := c.VerifiedCopyCount(); got != 1 {
		t.Errorf("two copies on one volume: %d verified, want 1", got)
	}
	c.Copies = append(c.Copies, Copy{VolumeID: 2, Path: "c", VerifyOK: okp()})
	if got := c.VerifiedCopyCount(); got != 2 {
		t.Errorf("two volumes: %d verified, want 2", got)
	}
	c.Copies = append(c.Copies, Copy{VolumeID: 3, Path: "d", VerifyOK: okp(), Superseded: true},
		Copy{VolumeID: 4, Path: "e"})
	if got := c.VerifiedCopyCount(); got != 2 {
		t.Errorf("superseded and unverified copies must not count: %d", got)
	}
	if got := c.CurrentCopyCount(); got != 4 {
		t.Errorf("the listed count still counts every current copy: %d, want 4", got)
	}
}

// Spanned sets: each set is one copy, whatever volumes its tapes are; two sets
// on the very same tapes are one copy, and sets on other tapes are other copies.
func TestPackages_VerifiedCopiesSpannedSets(t *testing.T) {
	set := func(vols ...int) []Segment {
		var s []Segment
		for _, v := range vols {
			s = append(s, Segment{VolumeID: v, Status: "VERIFIED"})
		}
		return s
	}
	c := &Chunk{Spanned: true, Copies: []Copy{
		{VolumeID: 1, VerifyOK: okp(), Segments: set(1, 2, 3)},
		{VolumeID: 4, VerifyOK: okp(), Segments: set(4, 5, 6)},
	}}
	if got := c.VerifiedCopyCount(); got != 2 {
		t.Errorf("two sets on different tapes: %d, want 2", got)
	}
	c.Copies[1].Segments = set(3, 2, 1)
	if got := c.VerifiedCopyCount(); got != 1 {
		t.Errorf("two sets on the same tapes: %d, want 1", got)
	}
}

// verifiedRows counts the current copies that verified, however many share a
// volume. The copy-ID tests keep several copies on one stand-in volume and check
// each copy's own credit; VerifiedCopyCount counts places, not rows.
func verifiedRows(c *Chunk) int {
	n := 0
	for _, cp := range c.Copies {
		if !cp.Superseded && cp.VerifyOK != nil && *cp.VerifyOK && cp.Unidentified == "" {
			n++
		}
	}
	return n
}
