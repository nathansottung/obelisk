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
		if tag, err = reparseTag(path); err != nil {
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

// storedFileIDs is the files of an archive that some package holds bytes of, or
// may: every package but one that is only planned, or failed, and has no copy.
func (a *App) storedFileIDs(collectionID int) (map[int]bool, error) {
	ids := map[int]bool{}
	for _, c := range a.Store.Chunks(collectionID) {
		if len(c.Copies) == 0 && (c.Status == "PLANNED" || c.Status == "FAILED") {
			continue
		}
		listed, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return nil, err
		}
		unknown, err := a.Store.ChunkUnknownFiles(c.ID)
		if err != nil {
			return nil, err
		}
		for _, r := range append(listed, unknown...) {
			ids[r.FileID] = true
		}
	}
	return ids, nil
}

// linkNames lists up to ten paths for a refusal or a message.
func linkNames(paths []string) string {
	if len(paths) > 10 {
		return fmt.Sprintf("%s and %d more", strings.Join(paths[:10], ", "), len(paths)-10)
	}
	return strings.Join(paths, ", ")
}

// splitLinked divides files about to be packed or copied: the ones that are
// plain, and the paths of those that are now links although a backup holds them.
// A file that is now a link and that no backup holds refuses the whole run,
// before anything is written: a rescan drops its record.
func (a *App) splitLinked(collectionID int, files []*File, folders map[int]string) (plain []*File, backedUp []string, err error) {
	seen := linkFinder{}
	var stored map[int]bool
	var never []string
	for _, f := range files {
		root := folders[f.FolderID]
		if root == "" || !seen.linked(root, f.RelPath) {
			plain = append(plain, f)
			continue
		}
		if stored == nil {
			if stored, err = a.storedFileIDs(collectionID); err != nil {
				return nil, nil, err
			}
		}
		if p := filepath.Join(root, filepath.FromSlash(f.RelPath)); stored[f.ID] {
			backedUp = append(backedUp, p)
		} else {
			never = append(never, p)
		}
	}
	if len(never) > 0 {
		return nil, nil, fmt.Errorf("%d file(s) are now links, or are inside a folder that is now a link. Obelisk does not follow links, so nothing was packed or copied. Rescan the folder (Rescan & compare), then try again: %s", len(never), linkNames(never))
	}
	return plain, backedUp, nil
}

// linkedBackedUpRefusal refuses a plan or a mirror that would have to read files
// that became links after they were backed up.
func linkedBackedUpRefusal(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	return fmt.Errorf("%d file(s) became links after they were backed up, so nothing was packed or copied. Put the real file back at that path, then rescan: %s", len(paths), linkNames(paths))
}

// refuseLinked refuses when any of files is now a link.
func (a *App) refuseLinked(collectionID int, files []*File, folders map[int]string) error {
	_, backedUp, err := a.splitLinked(collectionID, files, folders)
	if err != nil {
		return err
	}
	return linkedBackedUpRefusal(backedUp)
}

// leaveOutLinked is splitLinked for back up changes, which has a message to say
// so in: a file a backup already holds is left out of the run and named.
func (a *App) leaveOutLinked(collectionID int, files []*File) ([]*File, string, error) {
	folders := map[int]string{}
	for _, f := range a.Store.FoldersOf(collectionID) {
		folders[f.ID] = f.Path
	}
	plain, backedUp, err := a.splitLinked(collectionID, files, folders)
	if err != nil || len(backedUp) == 0 {
		return plain, "", err
	}
	return plain, fmt.Sprintf(" Warning: %d file(s) are now links and were not copied: %s. Put the real file back, then rescan.", len(backedUp), linkNames(backedUp)), nil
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
	return fmt.Errorf("%d file(s) of this package are now links, or are inside a folder that is now a link. Obelisk does not follow links, so nothing was built. Rescan the folder, then plan again (or put the real file back): %s", len(bad), linkNames(bad))
}

// forgetLinkRecords drops the catalog records of files a scan found to be links,
// or below one, that no backup holds: a catalog made before links were skipped,
// or a file replaced by a link. Nothing on any drive or in any folder is touched.
//
// It then lists each link under the kind the problem list already has for an
// entry a scan cannot record, "unsupported"; its words say it is a link.
func (a *App) forgetLinkRecords(collectionID, folderID int, root string, problems []ScanProblem) error {
	rules := HostPathRules()
	var links []string
	for i, p := range problems {
		if p.Kind != "link" {
			continue
		}
		problems[i].Kind = "unsupported"
		if rel, err := filepath.Rel(root, p.Path); err == nil && rel != "." && filepath.IsLocal(rel) {
			links = append(links, rules.key(filepath.ToSlash(rel)))
		}
	}
	if len(links) == 0 {
		return nil
	}
	stored, err := a.storedFileIDs(collectionID)
	if err != nil {
		return err
	}
	var ids []int
	var names []string
	for f, err := range a.Store.FilesOf(collectionID) {
		if err != nil {
			return err
		}
		if f.FolderID != folderID || stored[f.ID] {
			continue
		}
		k := rules.key(f.RelPath)
		for _, l := range links {
			if k == l || strings.HasPrefix(k, l+"/") {
				ids, names = append(ids, f.ID), append(names, f.RelPath)
				break
			}
		}
	}
	return a.Store.forgetFiles(ids, fmt.Sprintf("archive %d: %d record(s) dropped, now links and never backed up: %s", collectionID, len(ids), linkNames(names)))
}

// forgetFiles removes the records ids and says why in the activity log.
func (s *Store) forgetFiles(ids []int, why string) error {
	if len(ids) == 0 { // a query with no IDs would match every file
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.deleteFilesLocked(fileQuery{IDs: ids}); err != nil {
		return err
	}
	s.auditLocked("scan", why)
	return s.save()
}
