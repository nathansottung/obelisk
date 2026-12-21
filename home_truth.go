package main

import (
	"strconv"
	"strings"
)

// home_truth.go — what the Home page may say about protection. Home must not say
// "all clear" while any package or file is short of its goal or has not been checked,
// including on a computer whose archive holds adopted packages and no scanned files.

// HomePackageHealth counts packages by what is true about their copies. Each package
// falls in at most one group, checked in this order: a failed copy first, however many
// good copies there are, then no copy, then none checked, then too few checked copies.
type HomePackageHealth struct {
	Goal      int    `json:"goal"`                  // checked copies wanted; 0 when archives use different goals
	GoalFrom  string `json:"goal_from,omitempty"`   // "settings", "profile" or "mixed": where Goal comes from
	NoCopy    int    `json:"no_copy"`               // built, but on no drive, tape or disc yet
	Failed    int    `json:"failed"`                // a current copy failed its last check and the good copies do not meet the goal
	FailedOld int    `json:"failed_old"`            // good copies meet the goal, and one old copy failed its check
	Unchecked int    `json:"unchecked"`             // written, but no copy has passed a full check
	NotMet    int    `json:"not_met"`               // enough checked copies, but the protection profile asks for more (media kinds, offsite, check age)
	NotMetWhy string `json:"not_met_why,omitempty"` // what is missing, in words, for the first such package
	Short     int    `json:"short"`                 // some checked copies, fewer than the goal
}

// Any reports whether some package needs attention.
func (p HomePackageHealth) Any() bool { return p.NoCopy+p.Failed+p.Unchecked+p.NotMet+p.Short > 0 }

// homeArch is what package health needs to know about one archive.
type homeArch struct {
	Files         int // scanned files; a mirror is judged by its files when there are some
	ProfileCopies int // copies the archive's protection profile asks for; 0 when it has none
	// For an archive with no files, how the whole profile (copies, media kinds, offsite)
	// judges each package, and the archive's mirrors taken together. Empty when not judged.
	PkgStatus     map[int]string
	MirrorStatus  string
	PkgMissing    map[int]string // what the profile still wants, in words, per package
	MirrorMissing string
}

// homeArchPackages is one archive's packages, for its card.
type homeArchPackages struct {
	Packages  int
	Due       int
	OldFailed int
	Goal      int
	GoalFrom  string
}

// homePackageGoal is the checked-copy goal for an archive: the larger of the Settings
// goal and its profile's, and which of the two it is.
func homePackageGoal(settings, profile int) (int, string) {
	if settings < 1 {
		settings = 1
	}
	if profile > settings {
		return profile, "profile"
	}
	return settings, "settings"
}

// homePackageHealth classifies the packages of the archives that are not retired.
// A mirror is one record on one drive and can never hold two copies, so it is never
// "short" when its archive has files: the file counts already judge it. A mirror in an
// archive with no files (an adopted drive) is judged by how many distinct drives hold
// that archive's checked mirrors.
func homePackageHealth(chunks []*Chunk, retired map[int]bool, settings int, arch map[int]homeArch) (HomePackageHealth, map[int]homeArchPackages) {
	out := HomePackageHealth{}
	per := map[int]homeArchPackages{}
	mirrorDrives := map[int]map[int]bool{} // archive -> drives holding a checked mirror
	for _, c := range chunks {
		if retired[c.CollectionID] || !c.Mirror {
			continue
		}
		for _, cp := range c.Copies {
			if !cp.Superseded && cp.VerifyOK != nil && *cp.VerifyOK && cp.Unidentified == "" {
				if mirrorDrives[c.CollectionID] == nil {
					mirrorDrives[c.CollectionID] = map[int]bool{}
				}
				mirrorDrives[c.CollectionID][cp.VolumeID] = true
			}
		}
	}
	shortGoals := map[string]int{} // "from/goal" of archives with a short package
	for _, c := range chunks {
		if retired[c.CollectionID] {
			continue
		}
		a := arch[c.CollectionID]
		goal, from := homePackageGoal(settings, a.ProfileCopies)
		ap := per[c.CollectionID]
		ap.Packages++
		ap.Goal, ap.GoalFrom = goal, from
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
		// An archive with no files is judged by the whole profile, not only the count.
		unmet := func(st string) bool { return st == StatusPartial || st == StatusOutOfPolicy || st == StatusNotBackedUp }
		need := goal
		if c.Mirror {
			need = 1
		}
		// A failed copy is only "old" when the good copies meet the goal and the whole
		// profile, and no failed copy shares a drive with a good one.
		goodVols := map[int]bool{}
		for _, cp := range c.Copies {
			if !cp.Superseded && cp.VerifyOK != nil && *cp.VerifyOK && cp.Unidentified == "" {
				goodVols[cp.VolumeID] = true
			}
		}
		sharesDrive := false
		for _, cp := range c.Copies {
			if !cp.Superseded && cp.VerifyOK != nil && !*cp.VerifyOK && goodVols[cp.VolumeID] {
				sharesDrive = true
			}
		}
		pkgUnmet := unmet(a.PkgStatus[c.ID])
		switch {
		case failed && vc >= need && !sharesDrive && !pkgUnmet && !(c.Mirror && a.Files == 0):
			out.FailedOld++
			ap.OldFailed++
			per[c.CollectionID] = ap
			continue
		case failed:
			out.Failed++
		case cur == 0:
			out.NoCopy++
		case vc == 0:
			out.Unchecked++
		case c.Mirror && a.Files > 0:
			per[c.CollectionID] = ap
			continue
		case c.Mirror:
			switch {
			case len(mirrorDrives[c.CollectionID]) < goal:
				out.Short++
				shortGoals[from+"/"+strconv.Itoa(goal)] = goal
			case unmet(a.MirrorStatus):
				out.NotMet++
				if out.NotMetWhy == "" {
					out.NotMetWhy = a.MirrorMissing
				}
			default:
				per[c.CollectionID] = ap
				continue
			}
		case vc < goal:
			out.Short++
			shortGoals[from+"/"+strconv.Itoa(goal)] = goal
		case a.Files == 0 && pkgUnmet:
			out.NotMet++
			if out.NotMetWhy == "" {
				out.NotMetWhy = a.PkgMissing[c.ID]
			}
		default:
			per[c.CollectionID] = ap
			continue
		}
		ap.Due++
		per[c.CollectionID] = ap
	}
	// Say which goal was used: one goal when every short archive shares it, else mixed.
	switch len(shortGoals) {
	case 0:
		out.Goal, out.GoalFrom = homePackageGoal(settings, 0)
	case 1:
		for k, g := range shortGoals {
			out.Goal, out.GoalFrom = g, strings.SplitN(k, "/", 2)[0]
		}
	default:
		out.GoalFrom = "mixed"
	}
	return out, per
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
