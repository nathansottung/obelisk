package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// planStem is the short name planSized puts at the front of package names: the
// name with other characters as dashes, cut to 24, trimmed of dashes.
func planStem(name string) string {
	safe := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '-'
	}, name)
	if len(safe) > 24 {
		safe = safe[:24]
	}
	safe = strings.Trim(safe, "-")
	if safe == "" {
		safe = "COLL"
	}
	return safe
}

// stemWithID adds "_<id>" to a stem. safeName and planStem only ever produce
// letters, digits and dashes, so this form never equals another archive's plain
// stem. The stem is cut so the whole stays within 24 characters, which keeps
// package names (the disc label) within 32 characters.
func stemWithID(stem string, id int) string {
	return stemWithSuffix(stem, "_"+strconv.Itoa(id))
}

// takenPackageNames is every package name in the catalog (lower case), whatever
// archive it belongs to and whether or not that archive still exists.
func (a *App) takenPackageNames() map[string]bool {
	m := map[string]bool{}
	for _, c := range a.Store.Chunks(0) {
		m[strings.ToLower(c.Name)] = true
	}
	return m
}

// packageNamer picks new package names for one archive. The stem is chosen
// once: the stem of the archive's existing packages of this kind, so an old
// archive keeps its series, else the stem its kit and export names use. A name
// never equals (ignoring case) the name of a package already in the catalog:
// on a clash only the number moves on.
type packageNamer struct {
	taken map[string]bool
	stem  string
	tag   string
	seq   int
}

func (a *App) newPackageNamer(coll *Collection, stem, tag string) *packageNamer {
	kit := stemWithSuffix(stem, a.archiveStemSuffix(coll))
	chosen := seriesStem(a.Store.Chunks(coll.ID), kit, []string{stemWithID(stem, coll.ID), stem},
		func(name, cand string) bool { return inSeries(name, cand+"-"+tag) })
	return &packageNamer{taken: a.takenPackageNames(), stem: chosen, tag: tag, seq: len(a.Store.Chunks(coll.ID))}
}

// seriesStem is the stem of an archive's existing packages: the kit stem if any
// package uses it, else the stem of its latest package, else the kit stem.
func seriesStem(chunks []*Chunk, kit string, cands []string, match func(name, cand string) bool) string {
	last := ""
	for _, c := range chunks {
		for _, cand := range cands {
			if match(c.Name, cand) {
				if cand == kit {
					return kit
				}
				last = cand
			}
		}
	}
	if last != "" {
		return last
	}
	return kit
}

// inSeries reports whether name is prefix followed only by digits (ignoring case).
func inSeries(name, prefix string) bool {
	n, p := strings.ToLower(name), strings.ToLower(prefix)
	if !strings.HasPrefix(n, p) || len(n) == len(p) {
		return false
	}
	for _, r := range n[len(p):] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (n *packageNamer) next() string {
	for {
		n.seq++
		name := fmt.Sprintf("%s-%s%04d", n.stem, n.tag, n.seq)
		if !n.taken[strings.ToLower(name)] {
			n.taken[strings.ToLower(name)] = true
			return name
		}
	}
}

// mirrorPackageName names a new mirror package with the same rule: the stem of
// the archive's existing mirror packages, else its kit/export stem, and on a
// clash with any package in the catalog only a number is added.
func (a *App) mirrorPackageName(coll *Collection, archiveID, volID int, root string) string {
	stem := "ARCHIVE"
	if coll != nil {
		stem = safeName(coll.Name)
	}
	kit := stem
	if coll != nil {
		kit = stemWithSuffix(stem, a.archiveStemSuffix(coll))
	}
	chosen := seriesStem(a.Store.Chunks(archiveID), kit, []string{stemWithID(stem, archiveID), stem},
		func(name, cand string) bool {
			return strings.HasPrefix(strings.ToLower(name), strings.ToLower("MIRROR-"+cand+"-V"))
		})
	build := func() string {
		name := fmt.Sprintf("MIRROR-%s-V%d", chosen, volID)
		if root != "" {
			name += "-" + safeName(filepath.Base(root)) + "-" + sha256Hex([]byte(normPath(root)))[:6]
		}
		return name
	}
	taken := a.takenPackageNames()
	name := build()
	base := name
	for n := 2; taken[strings.ToLower(name)]; n++ {
		name = base + "-" + strconv.Itoa(n)
	}
	return name
}

// archiveStem is the short name used in an archive's kit and export file names,
// kept unique: the archive with the lowest ID keeps the plain readable stem (so
// names made by earlier versions stay valid), and any other archive gets
// "_<id>" added when its stem matches (ignoring case) another archive's, or a
// package of another archive, or of an archive since removed, already uses it.
func (a *App) archiveStem(c *Collection) string {
	return stemWithSuffix(safeName(c.Name), a.archiveStemSuffix(c))
}

func stemWithSuffix(stem, suffix string) string {
	if suffix == "" {
		return stem
	}
	n := 24 - len(suffix)
	if n < 1 {
		n = 1
	}
	if len(stem) > n {
		stem = stem[:n]
	}
	return strings.TrimRight(stem, "-") + suffix
}

// archiveStemSuffix is "" for an archive whose short name is its own, else
// "_<id>" (see archiveStem). It compares the stem of every name path: the
// kit/export stem and the one planSized uses for package names.
func (a *App) archiveStemSuffix(c *Collection) string {
	stems := []string{strings.ToLower(safeName(c.Name)), strings.ToLower(planStem(c.Name))}
	same := func(name string) bool {
		o := []string{strings.ToLower(safeName(name)), strings.ToLower(planStem(name))}
		for _, x := range stems {
			for _, y := range o {
				if x == y {
					return true
				}
			}
		}
		return false
	}
	for _, o := range a.Store.Collections() {
		if o.ID < c.ID && same(o.Name) {
			return "_" + strconv.Itoa(c.ID)
		}
	}
	all := a.Store.Chunks(0)
	// packages of its own already use the id form: keep it
	for _, k := range all {
		if k.CollectionID == c.ID {
			for _, s := range stems {
				if usesStem(strings.ToLower(k.Name), stemWithID(s, c.ID)) {
					return "_" + strconv.Itoa(c.ID)
				}
			}
		}
	}
	ownPlain := false
	for _, k := range all {
		if k.CollectionID == c.ID {
			for _, s := range stems {
				ownPlain = ownPlain || usesStem(strings.ToLower(k.Name), s)
			}
		}
	}
	for _, k := range all {
		// packages of a lower-ID archive, or of one since removed, count; so do
		// those of a higher-ID live archive when this archive has no plain
		// series of its own (an older version gave them all to that archive)
		if k.CollectionID == c.ID || (k.CollectionID > c.ID && ownPlain && a.Store.Collection(k.CollectionID) != nil) {
			continue
		}
		n := strings.ToLower(k.Name)
		for _, s := range stems {
			if usesStem(n, s) {
				return "_" + strconv.Itoa(c.ID)
			}
		}
	}
	return ""
}

// usesStem reports whether a (lower case) package name was made from stem:
// "<stem>-c0001", "<stem>-inc0001" or "mirror-<stem>-v1...".
func usesStem(name, stem string) bool {
	for _, p := range []string{stem + "-c", stem + "-inc"} {
		if strings.HasPrefix(name, p) && len(name) > len(p) && name[len(p)] >= '0' && name[len(p)] <= '9' {
			return true
		}
	}
	return strings.HasPrefix(name, "mirror-"+stem+"-v")
}
