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

// unreadPathKey is the key a rescan keeps for a path it could not read.
func unreadPathKey(path string) string {
	return HostPathRules().key(filepath.ToSlash(path))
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

// linkFinder answers whether a catalogued file is now a link or sits below one.
// It remembers each folder it has looked at.
type linkFinder map[string]bool

func (seen linkFinder) linked(root, rel string) bool {
	parts := strings.Split(rel, "/")
	p := root
	for i, part := range parts {
		p = filepath.Join(p, part)
		folder := i < len(parts)-1
		link, ok := seen[p]
		if !ok || !folder {
			// What cannot be looked at is left to the read, which reports it.
			if fi, err := os.Lstat(p); err == nil {
				_, link, _ = sourceEntry(p, fi)
			}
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
	seen := linkFinder{}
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
// when the folder being mirrored to still holds the very bytes on record. Only
// the drive is read.
func keptLinkedRefs(dest *DestRoot, rec mirrorRecord, linked []*File, label map[int]string, multi bool, flushed map[string]bool) (kept []ChunkFileRef) {
	for _, f := range linked {
		prior, ok := rec.credited[f.ID]
		if !ok {
			continue
		}
		mrel := f.RelPath
		if multi {
			mrel = label[f.FolderID] + "/" + f.RelPath
		}
		if h, err := dest.HashRel(mrel); err == nil && h == prior.Hash && dest.flushPresent(mrel, flushed, true) == nil {
			kept = append(kept, prior)
		}
	}
	return kept
}

// addWarnings puts a mirror's warnings in its job result, and in the text the
// job closes with.
func (r *MirrorResult) addWarnings(res map[string]any) {
	if len(r.Warnings) > 0 {
		res["warnings"] = r.Warnings
		res["closing"] = "Warning: " + strings.Join(r.Warnings, " ")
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
