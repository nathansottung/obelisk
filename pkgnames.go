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

// stemWithID adds "-<id>" to a stem without doubling a dash.
func stemWithID(stem string, id int) string {
	return strings.TrimRight(stem, "-") + "-" + strconv.Itoa(id)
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

// packageNamer picks new package names. A name never equals (ignoring case) the
// name of a package already in the catalog: if the plain stem would clash, the
// stem with "-<id>" is used, and if that is taken too the number moves on.
type packageNamer struct {
	taken     map[string]bool
	stem, alt string
	tag       string
	seq       int
}

func (a *App) newPackageNamer(coll *Collection, stem, tag string) *packageNamer {
	return &packageNamer{taken: a.takenPackageNames(), stem: stem, alt: stemWithID(stem, coll.ID),
		tag: tag, seq: len(a.Store.Chunks(coll.ID))}
}

func (n *packageNamer) next() string {
	for {
		n.seq++
		for _, s := range []string{n.stem, n.alt} {
			name := fmt.Sprintf("%s-%s%04d", s, n.tag, n.seq)
			if !n.taken[strings.ToLower(name)] {
				n.taken[strings.ToLower(name)] = true
				return name
			}
		}
	}
}

// mirrorPackageName names a new mirror package, with the same rule: never the
// name of a package already in the catalog.
func (a *App) mirrorPackageName(coll *Collection, archiveID, volID int, root string) string {
	stem := "ARCHIVE"
	if coll != nil {
		stem = safeName(coll.Name)
	}
	build := func(s string) string {
		name := fmt.Sprintf("MIRROR-%s-V%d", s, volID)
		if root != "" {
			name += "-" + safeName(filepath.Base(root)) + "-" + sha256Hex([]byte(normPath(root)))[:6]
		}
		return name
	}
	taken := a.takenPackageNames()
	name := build(stem)
	if taken[strings.ToLower(name)] {
		alt := stemWithID(stem, archiveID)
		name = build(alt)
		for n := 2; taken[strings.ToLower(name)]; n++ {
			name = build(alt) + "-" + strconv.Itoa(n)
		}
	}
	return name
}

// archiveStem is the short name used in an archive's kit and export file names,
// kept unique: the archive with the lowest ID keeps the plain readable stem (so
// names made by earlier versions stay valid), and any other archive gets
// "-<id>" added when its stem matches (ignoring case) another archive's, or a
// package of another archive, or of an archive since removed, already uses it.
func (a *App) archiveStem(c *Collection) string {
	return stemWithSuffix(safeName(c.Name), a.archiveStemSuffix(c))
}

func stemWithSuffix(stem, suffix string) string {
	if suffix == "" {
		return stem
	}
	return strings.TrimRight(stem, "-") + suffix
}

// archiveStemSuffix is "" for an archive whose short name is its own, else
// "-<id>" (see archiveStem). It compares the stem of every name path: the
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
			return "-" + strconv.Itoa(c.ID)
		}
	}
	for _, k := range a.Store.Chunks(0) {
		if k.CollectionID == c.ID {
			continue
		}
		n := strings.ToLower(k.Name)
		for _, s := range stems {
			if usesStem(n, s) {
				return "-" + strconv.Itoa(c.ID)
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
