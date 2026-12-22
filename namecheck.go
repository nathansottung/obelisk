package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
)

// nameRules say which package names the folder being restored into cannot hold
// as they are. foldCase: it treats names that differ only by letter case as one.
// normalize: it treats names that differ only by Unicode form (NFC or NFD) as
// one (macOS). windowsNames: it refuses the names Windows reserves and the
// characters Windows does not allow.
type nameRules struct {
	foldCase     bool
	normalize    bool
	windowsNames bool
}

// probeNameRules finds out what the folder behind root does with letter case, by
// asking it: it makes a file and looks for it under the same name in other case,
// then removes it. It is called on a folder the restore made (probeDir): the work
// folder beside the folder that gets published under the destination guard, or
// else the new restore folder, before anything is unpacked into it. On
// Windows the answer is fixed (folding). If the probe cannot be made, the answer
// is the cautious one (folding). The reserved-name and bad-character rules apply
// on Windows, and on Linux when the folder folds case (an exFAT or NTFS drive);
// a Mac restores such names as they are.
func probeNameRules(root *os.Root) nameRules {
	fold := runtime.GOOS == "windows"
	if !fold {
		var b [6]byte
		_, _ = rand.Read(b[:])
		probe := ".obelisk-case-probe-" + hex.EncodeToString(b[:])
		f, err := root.OpenFile(probe+"a", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			fold = true
		} else {
			id, idErr := handleIdentity(f)
			f.Close()
			if _, err := root.Lstat(probe + "A"); err == nil {
				fold = true
			}
			if idErr == nil {
				_ = removeMadeInRoot(root, probe+"a", id)
			}
		}
	}
	return nameRules{foldCase: fold, normalize: runtime.GOOS == "darwin",
		windowsNames: runtime.GOOS == "windows" || (runtime.GOOS == "linux" && fold)}
}

var windowsReserved = func() map[string]bool {
	m := map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true}
	for i := '1'; i <= '9'; i++ {
		m["COM"+string(i)] = true
		m["LPT"+string(i)] = true
	}
	for _, sup := range []string{"\u00b9", "\u00b2", "\u00b3"} {
		m["COM"+sup] = true
		m["LPT"+sup] = true
	}
	return m
}()

// windowsNameProblem says why Windows cannot hold a name component, or "".
func windowsNameProblem(part string) string {
	if strings.ContainsAny(part, `<>:"|?*\`) {
		return `has a character Windows does not allow (one of < > : " | ? * \)`
	}
	for _, r := range part {
		if r < 0x20 {
			return "has a control character in it"
		}
	}
	if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
		return "ends in a dot or a space"
	}
	base := part
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	if windowsReserved[strings.ToUpper(strings.TrimRight(base, " "))] {
		return "is a name Windows reserves"
	}
	return ""
}

type seenName struct {
	raw string
	dir bool
}

// nameGuard collects the names of a package that the folder cannot hold.
type nameGuard struct {
	rules    nameRules
	rule     PathRules
	seen     map[string]seenName
	problems []string
}

func newNameGuard(r nameRules) *nameGuard {
	return &nameGuard{rules: r, rule: PathRules{FoldCase: r.foldCase, Normalize: r.normalize}, seen: map[string]seenName{}}
}

// ok reports whether the member can be written as it is; if not, it is noted.
func (g *nameGuard) ok(name string, isDir bool) bool {
	good := true
	if g.rules.windowsNames {
		for _, part := range strings.Split(name, "/") {
			if why := windowsNameProblem(part); why != "" {
				g.problems = append(g.problems, fmt.Sprintf("%q %s", name, why))
				good = false
				break
			}
		}
	}
	if !g.rules.foldCase && !g.rules.normalize {
		return good
	}
	parts := strings.Split(name, "/")
	for i := 1; i < len(parts); i++ { // folders the member sits in
		p := strings.Join(parts[:i], "/")
		k := g.rule.key(p)
		if prev, ok := g.seen[k]; ok {
			if !prev.dir && prev.raw != p {
				g.problems = append(g.problems, fmt.Sprintf("%q and %q", prev.raw, p))
				good = false
			}
		} else {
			g.seen[k] = seenName{p, true}
		}
	}
	k := g.rule.key(name)
	if prev, ok := g.seen[k]; ok {
		if prev.raw != name && !(prev.dir && isDir) {
			g.problems = append(g.problems, fmt.Sprintf("%q and %q", prev.raw, name))
			good = false
		}
	} else {
		g.seen[k] = seenName{name, isDir}
	}
	return good
}

// nameClashError is a restore refused because of names the folder cannot hold.
type nameClashError struct{ problems []string }

func (e *nameClashError) Error() string {
	shown := e.problems
	more := ""
	if len(shown) > 20 {
		more = fmt.Sprintf(" and %d more", len(shown)-20)
		shown = shown[:20]
	}
	return "Nothing was restored. Some files in this package have names that this folder cannot hold as they are: " +
		strings.Join(shown, "; ") + more + ". Two names that the drive treats as the same would overwrite each other, " +
		"and names Windows reserves or does not allow cannot be created. Restore to a drive that tells upper and lower case apart " +
		"and allows these names, or restore by hand with tar and rename those files."
}

func (g *nameGuard) err() error {
	if len(g.problems) == 0 {
		return nil
	}
	return &nameClashError{g.problems}
}

func isNameClash(err error) bool {
	var e *nameClashError
	return errors.As(err, &e)
}
