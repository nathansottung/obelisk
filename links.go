package main

// links.go — links in a source folder. Obelisk skips them and names them: it
// does not follow them (that could copy a file from outside the chosen folder)
// and does not store them (a link cannot always be restored, on exFAT or by
// hand). A link is a symbolic link, a junction or another Windows reparse point
// that stands for a different file or folder. Other reparse points, such as
// cloud "files on demand" and deduplicated files, are the user's own files and
// are read like any other. Hard links are ordinary files.
//
// The chosen folder itself is not checked here: only what is inside it.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// reparseNameSurrogate is the Windows reparse tag bit of a tag that stands for
// another named entity (IsReparseTagNameSurrogate).
const reparseNameSurrogate = 0x20000000

// sourceReparseHook is a test-only seam: when it answers ok, the entry at path is
// taken to be a reparse point with that tag.
var sourceReparseHook func(path string) (tag uint32, ok bool)

// Seams for tests: how a folder is listed, a reparse tag read and a source file
// hashed.
var (
	listSourceDir  = os.ReadDir
	readReparseTag = reparseTag
	hashSourceFile = hashFileBoth
)

// unreadPathKey is the key a rescan keeps for a path it could not read. It never
// ends in a separator, so that "key/" is the start of everything below it, the
// root of a drive included.
func unreadPathKey(path string) string {
	return strings.TrimRight(HostPathRules().key(filepath.ToSlash(filepath.Clean(path))), "/")
}

// sourceEntry says what the entry at path is, from its Lstat result fi: a link,
// or else the mode to treat it by. A reparse point that is not a link loses the
// irregular bit Go gives it, so a cloud file is a regular file.
func sourceEntry(path string, fi fs.FileInfo) (mode fs.FileMode, link bool, err error) {
	mode = fi.Mode()
	var tag uint32
	hooked := false
	if sourceReparseHook != nil {
		if tag, hooked = sourceReparseHook(path); hooked {
			mode |= fs.ModeIrregular
		}
	}
	if mode&fs.ModeSymlink != 0 {
		return mode, true, nil
	}
	if mode&fs.ModeIrregular == 0 {
		return mode, false, nil
	}
	if !hooked {
		if tag, err = readReparseTag(path); err != nil {
			return mode, false, err
		}
	}
	if tag&reparseNameSurrogate != 0 {
		return mode, true, nil
	}
	return mode &^ fs.ModeIrregular, false, nil
}

// readFailure is how a scan records a file it could not hash. A reparse point
// that Windows lets no other program open, such as an app shortcut or a Linux
// special file, would fail at every scan, so it is listed as unsupported. A cloud
// or deduplicated file is the user's own, whatever the error: it stays unread.
// Nothing is judged by its tag before the read has failed.
func readFailure(path string, err error) (kind, why string) {
	if noProgramOpens(err) {
		var tag uint32
		hooked := false
		if sourceReparseHook != nil {
			tag, hooked = sourceReparseHook(path)
		}
		if !hooked {
			tag, _ = readReparseTag(path)
		}
		if tag != 0 && !dataTag(tag) {
			return "unsupported", "skipped: a special Windows entry, such as an app shortcut, that no other program can open"
		}
	}
	return "hash", err.Error()
}

// dataTag reports whether tag is one Windows uses for a file with contents of its
// own: cloud files, deduplication, offline storage and compression.
func dataTag(tag uint32) bool {
	switch {
	case tag&0xFFFF0FFF == 0x9000001A: // cloud files, in their sixteen variants
		return true
	case tag == 0x80000013, tag == 0x80000017: // deduplicated, compressed
		return true
	case tag == 0xC0000004, tag == 0x80000006: // moved to other storage
		return true
	}
	return false
}

// linkReason is the scan's words for a skipped link.
func linkReason(path string) string {
	what := "a link to a file"
	switch fi, err := os.Stat(path); {
	case errors.Is(err, fs.ErrNotExist):
		what = "a link to something that is not there"
	case err != nil:
		what = "a link whose target cannot be reached"
	case fi.IsDir():
		what = "a link to a folder"
	}
	return "skipped: " + what + ". Obelisk does not follow links; scan the real folder if you want it backed up"
}

// linkFinder answers whether a catalogued file is now a link or sits below one,
// looking at each part of its path. It is the check made just before a file is
// read, and remembers each folder it has looked at.
type linkFinder map[string]bool

func (seen linkFinder) linked(root, rel string) bool {
	parts := strings.Split(rel, "/")
	p := root
	for i, part := range parts {
		p = filepath.Join(p, part)
		folder := i < len(parts)-1
		link, ok := seen[p]
		if !ok || !folder {
			link = isLinkAt(p)
			if folder {
				seen[p] = link
			}
		}
		if link {
			return true
		}
	}
	return false
}

// isLinkAt reports whether path is a link. An entry that cannot be identified
// counts as one, so it is never followed. What cannot be looked at at all is left
// to the read, which reports it.
func isLinkAt(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	_, link, err := sourceEntry(path, fi)
	return link || err != nil
}

// linkList answers the same for many files before anything is read: it lists each
// folder once and looks closer only at the names that may be links. A folder that
// cannot be listed leaves everything below it unknown, which counts as no link
// here and is decided by the check made before the read.
type linkList map[string]map[string]bool // folder to such names; nil when unlisted

func (l linkList) linked(root, rel string) bool {
	dir := root
	for _, part := range strings.Split(rel, "/") {
		names, ok := l[dir]
		if !ok {
			names = linkLikeNames(dir)
			l[dir] = names
		}
		if names == nil {
			return false
		}
		p := filepath.Join(dir, part)
		if names[HostPathRules().key(part)] && isLinkAt(p) {
			return true
		}
		dir = p
	}
	return false
}

// linkLikeNames is the names in dir that may be links, or nil if it cannot be
// listed.
func linkLikeNames(dir string) map[string]bool {
	entries, err := listSourceDir(dir)
	if err != nil {
		return nil
	}
	names := map[string]bool{}
	for _, e := range entries {
		like := e.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0
		if !like && sourceReparseHook != nil {
			_, like = sourceReparseHook(filepath.Join(dir, e.Name()))
		}
		if like {
			names[HostPathRules().key(e.Name())] = true
		}
	}
	return names
}

// belowLink reports whether path, under the chosen folder root, is now behind a
// link. It looks again for every file, so a folder swapped while a long run is on
// is not followed.
func belowLink(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && (linkFinder{}).linked(root, filepath.ToSlash(rel))
}

const belowLinkReason = "skipped: a link to a folder now stands above it. Obelisk does not follow links; scan the real folder if you want it backed up"

// walkFrom is the path to walk the chosen folder from. A chosen folder that is
// itself a link is walked through it, since the user picked it: only links
// inside it are skipped.
func walkFrom(root string) string {
	if _, link, _ := lstatSource(root); link {
		return root + string(os.PathSeparator)
	}
	return root
}

// listAsUnsupported lists each skipped link under the kind the problem list
// already has for an entry a scan cannot record; its words say it is a link.
func listAsUnsupported(problems []ScanProblem) {
	for i := range problems {
		if problems[i].Kind == "link" {
			problems[i].Kind = "unsupported"
		}
	}
}

// splitLinked divides files about to be packed or copied into the plain ones and
// the ones that are now links, or are below one. Those are left out: their
// records stay as they are and nothing is credited to them.
func splitLinked(files []*File, folders map[int]string) (plain, linked []*File) {
	seen := linkList{}
	for _, f := range files {
		if root := folders[f.FolderID]; root != "" && seen.linked(root, f.RelPath) {
			linked = append(linked, f)
		} else {
			plain = append(plain, f)
		}
	}
	return plain, linked
}

// linkWarnings says which files were left out as links, and what to do. It is
// nil when there are none.
func linkWarnings(linked []*File, folders map[int]string) []string {
	if len(linked) == 0 {
		return nil
	}
	paths := make([]string, len(linked))
	for i, f := range linked {
		paths[i] = filepath.Join(folders[f.FolderID], filepath.FromSlash(f.RelPath))
	}
	return []string{fmt.Sprintf("%d file(s) were left out, because they are now links or are inside a folder that is now a link, and Obelisk does not follow links. Put the real file back, or add the folder it now lives in: %s", len(linked), linkNames(paths))}
}

// linkAdvice is linkWarnings for a plan or a mirror, which see the rest of the
// archive: a linked file whose bytes are also on record at another path needs
// nothing done, so it is not given advice that was already followed.
func linkAdvice(all, linked []*File, folders map[int]string) []string {
	if len(linked) == 0 {
		return nil
	}
	type content struct {
		hash string
		size int64
	}
	isLinked := map[int]bool{}
	for _, f := range linked {
		isLinked[f.ID] = true
	}
	elsewhere := map[content]bool{}
	for _, f := range all {
		if !isLinked[f.ID] && f.Hash != "" {
			elsewhere[content{f.Hash, f.SizeBytes}] = true
		}
	}
	var rest []*File
	var moved []string
	for _, f := range linked {
		if elsewhere[content{f.Hash, f.SizeBytes}] {
			moved = append(moved, filepath.Join(folders[f.FolderID], filepath.FromSlash(f.RelPath)))
		} else {
			rest = append(rest, f)
		}
	}
	out := linkWarnings(rest, folders)
	if len(moved) > 0 {
		out = append(out, fmt.Sprintf("%d file(s) were left out, because their old entries are now links, or are below one. The same content is recorded at another path in this archive, so there is nothing to add for them: %s", len(moved), linkNames(moved)))
	}
	return out
}

// nothingButLinks refuses a run that leaving the links out leaves nothing to do.
func nothingButLinks(warnings []string) error {
	return fmt.Errorf("nothing is left to pack or copy. %s", strings.Join(warnings, " "))
}

func folderPaths(folders []*Folder) map[int]string {
	paths := map[int]string{}
	for _, f := range folders {
		paths[f.ID] = f.Path
	}
	return paths
}

// linkNames lists up to ten paths.
func linkNames(paths []string) string {
	if len(paths) > 10 {
		return fmt.Sprintf("%s and %d more", strings.Join(paths[:10], ", "), len(paths)-10)
	}
	return strings.Join(paths, ", ")
}

// lstatSource is sourceEntry for a path; a path that cannot be looked at is left
// to the read, which reports it.
func lstatSource(path string) (fs.FileMode, bool, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return 0, false, nil
	}
	return sourceEntry(path, fi)
}

// keptLinkedRefs keeps the mirror record of a file that is left out as a link,
// when the folder being mirrored to still holds the very bytes on record, and
// counts the records it cannot keep. Only the drive is read.
func keptLinkedRefs(dest *DestRoot, rec mirrorRecord, linked []*File, label map[int]string, multi bool, flushed map[string]bool, say func(string)) (kept []ChunkFileRef, dropped int) {
	for i, f := range linked {
		prior, ok := rec.credited[f.ID]
		if !ok {
			continue
		}
		mrel := f.RelPath
		if multi {
			mrel = label[f.FolderID] + "/" + f.RelPath
		}
		say(fmt.Sprintf("checking the kept copy %d/%d — %s", i+1, len(linked), f.RelPath))
		if h, err := dest.HashRel(mrel); err == nil && h == prior.Hash && dest.flushPresent(mrel, flushed, true) == nil {
			kept = append(kept, prior)
		} else {
			dropped++
		}
	}
	return kept, dropped
}

// droppedRecordWarning says how many files a mirror's record no longer lists.
func droppedRecordWarning(n int) string {
	return fmt.Sprintf("%d file(s) are no longer on this volume's mirror record, because the folder mirrored to does not hold the copy on record.", n)
}

// addWarnings puts a mirror's warnings in its job result. The job's closing text
// has them from the mirror's last progress message.
func (r *MirrorResult) addWarnings(res map[string]any) {
	if len(r.Warnings) > 0 {
		res["warnings"] = r.Warnings
	}
}

// refuseLinkedPackage is the check before a build reads anything.
func refuseLinkedPackage(root string, listed []ChunkFileRef) error {
	seen := linkFinder{}
	var bad []string
	for _, r := range listed {
		if seen.linked(root, strings.TrimPrefix(r.RelPath, "./")) {
			bad = append(bad, filepath.Join(root, filepath.FromSlash(r.RelPath)))
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return fmt.Errorf("%d file(s) of this package are now links, or are inside a folder that is now a link. Obelisk does not follow links, so nothing was built; plan again to pack the rest. To include them, put the real file back, or add the folder it now lives in: %s", len(bad), linkNames(bad))
}
