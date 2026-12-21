package main

import "strings"

// home_truth.go — what the Home page may say about protection. Home must not say
// "all clear" while any package or file is short of its goal or has not been checked,
// including on a computer whose archive holds adopted packages and no scanned files.

// HomePackageHealth counts packages by what is true about their copies. Each package
// falls in exactly one of the first four groups, or in none when it meets the goal.
type HomePackageHealth struct {
	Goal      int `json:"goal"`      // verified copies wanted per package
	NoCopy    int `json:"no_copy"`   // built, but on no drive, tape or disc yet
	Failed    int `json:"failed"`    // a copy failed its last check
	Unchecked int `json:"unchecked"` // written, but no copy has passed a full check
	Short     int `json:"short"`     // some verified copies, fewer than the goal
}

// Any reports whether some package needs attention.
func (p HomePackageHealth) Any() bool { return p.NoCopy+p.Failed+p.Unchecked+p.Short > 0 }

// homePackageHealth classifies the packages of the archives that are not retired.
func homePackageHealth(chunks []*Chunk, retired map[int]bool, goal int) (HomePackageHealth, map[int]int) {
	if goal < 1 {
		goal = 1
	}
	out := HomePackageHealth{Goal: goal}
	perArchive := map[int]int{} // archive -> packages needing attention
	for _, c := range chunks {
		if retired[c.CollectionID] {
			continue
		}
		cur, failed := 0, false
		for _, cp := range c.Copies {
			if cp.Superseded {
				continue
			}
			cur++
			if cp.VerifyOK != nil && !*cp.VerifyOK {
				failed = true
			}
		}
		vc := c.VerifiedCopyCount()
		switch {
		case vc >= goal:
			continue
		case cur == 0:
			out.NoCopy++
		case failed && vc == 0:
			out.Failed++
		case vc == 0:
			out.Unchecked++
		default:
			out.Short++
		}
		perArchive[c.CollectionID]++
	}
	return out, perArchive
}

// distinctLocations counts the places named on Locations plus the free-text places
// typed on volumes, once each (ignoring case), so a place typed on a volume shows.
func distinctLocations(locs []*Location, vols []*Volume) int {
	seen := map[string]bool{}
	for _, l := range locs {
		if n := strings.ToLower(strings.TrimSpace(l.Name)); n != "" {
			seen[n] = true
		}
	}
	for _, v := range vols {
		if n := strings.ToLower(strings.TrimSpace(v.Location)); n != "" {
			seen[n] = true
		}
	}
	return len(seen)
}
