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
	Goal      int    `json:"goal"`                       // checked copies wanted; 0 when archives use different goals
	GoalFrom  string `json:"goal_from,omitempty"`        // "settings", "profile" or "mixed": where Goal comes from
	NoCopy    int    `json:"no_copy"`                    // built, but on no drive, tape or disc yet
	Failed    int    `json:"failed"`                     // a current copy failed its last check and the good copies do not meet the goal
	FailedOld int    `json:"failed_old"`                 // good copies meet the goal, and one old copy failed its check
	Unchecked int    `json:"unchecked"`                  // written, but no copy has passed a full check
	NotMet    int    `json:"not_met"`                    // enough checked copies, but the protection profile asks for more (media kinds, offsite, check age)
	NotMetWhy string `json:"not_met_why,omitempty"`      // the distinct reasons, in words, across such packages
	NotMetAdd bool   `json:"not_met_add_copy,omitempty"` // filling a gap takes another copy
	Short     int    `json:"short"`                      // some checked copies, fewer than the goal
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
	// FilesMet: the archive has files, every one of them meets its profile, and the counts
	// could be read. Then the files decide: a failed copy is calm if it shares no drive
	// with a good one.
	FilesMet bool
	// Whether filling the gap takes another copy, and whether an overdue check is the only
	// reason a package falls short (the verify-due chip already says that).
	// Covered: packages (with a failed copy) whose contents are all current files of the
	// archive, with the same hashes.
	Covered           map[int]bool
	PkgAdds           map[int]bool
	PkgOverdueOnly    map[int]bool
	MirrorAdds        bool
	MirrorOverdueOnly bool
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
func homePackageHealth(chunks []*Chunk, retired map[int]bool, settings int, arch map[int]homeArch, vols ...map[int]*Volume) (HomePackageHealth, map[int]homeArchPackages) {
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
	volumes := map[int]*Volume{} // copies on two volumes of one drive count once
	for _, m := range vols {
		volumes = m
	}
	var notMetReasons []string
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
		vc := c.verifiedPlaces(volumes)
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
		// In an archive with files the files decide whether a failed copy matters; in one
		// without, the packages' own copies and profile do.
		// Calm when the package's own good copies are enough, or (archive with files) when
		// the files are all met and this package holds nothing the files do not cover.
		ownEnough := vc >= need && !pkgUnmet && !c.Mirror
		calm := failed && !sharesDrive && (ownEnough || (a.Files > 0 && a.FilesMet && a.Covered[c.ID]))
		switch {
		case calm:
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
			case unmet(a.MirrorStatus) && !a.MirrorOverdueOnly:
				out.NotMet++
				notMetReasons = addReasons(notMetReasons, a.MirrorMissing)
				out.NotMetAdd = out.NotMetAdd || a.MirrorAdds
			default:
				per[c.CollectionID] = ap
				continue
			}
		case vc < goal:
			out.Short++
			shortGoals[from+"/"+strconv.Itoa(goal)] = goal
		case a.Files == 0 && pkgUnmet && !a.PkgOverdueOnly[c.ID]:
			out.NotMet++
			notMetReasons = addReasons(notMetReasons, a.PkgMissing[c.ID])
			out.NotMetAdd = out.NotMetAdd || a.PkgAdds[c.ID]
		default:
			per[c.CollectionID] = ap
			continue
		}
		ap.Due++
		per[c.CollectionID] = ap
	}
	out.NotMetWhy = strings.Join(notMetReasons, ", ")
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

// addReasons adds the reasons in a comma-separated list that are not already there.
func addReasons(have []string, list string) []string {
	for _, r := range strings.Split(list, ", ") {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		dup := false
		for _, h := range have {
			if h == r {
				dup = true
			}
		}
		if !dup {
			have = append(have, r)
		}
	}
	return have
}

// homeFilesMet says every file of an archive meets its profile: there are files, the
// protection count covers all of them, none is under-protected and none lacks a profile.
// When the numbers disagree they could not be read right, so the answer is no.
func homeFilesMet(files int, prot ProtectionResult, underProtected int) bool {
	return files > 0 && prot.TotalFiles == files && underProtected == 0 && prot.Summary[StatusUnassigned] == 0
}
