package main

// durable_publish.go — a name is on the drive before a copy is credited to it.
//
// A publish renames a staged file to its final name. On Unix the new name is on
// stable storage only once the folder holding it is fsynced, and a folder made for
// it only once the folder above that is; on Windows the file and its folder are
// flushed (see flushPublishedName in deststage_*.go). A copy is recorded only after
// that step succeeds. The same holds when a file already holding the right bytes is
// credited without being written again: its name is flushed first, since an earlier
// run may have published it and stopped, or failed, before its flush.
//
// A file system that does not offer a folder flush cannot be asked, and neither can a
// folder Obelisk may not open for it. The file's own flush still has to succeed, the
// write goes on, and the destination's notes say that its names are not confirmed
// (folderNamesNote).

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sync"
)

// errPublishedNotDurable marks a publish whose rename succeeded but whose flush
// did not. The file now has its final name and must not be deleted; it is not
// recorded as a copy. A caller that kept or replaced an earlier version still
// records what became of it.
var errPublishedNotDurable = errors.New("the file has its final name, but the drive did not confirm that it is stored, so it is not counted as done")

// errFolderFlushUnsupported is a folder flush the file system does not offer. It is
// not a failure of the drive: an I/O error is never reported this way.
var errFolderFlushUnsupported = errors.New("this file system does not offer a flush of a folder")

// errFileFlushRefused is a file already there that may not be opened for a flush
// (read-only, on Windows).
var errFileFlushRefused = errors.New("the file may not be opened to flush it")

// folderNamesNote is the destination note when a folder could not be asked.
const folderNamesNote = "not confirmed on this drive: that the names of new files are stored. Its file system does not offer that check, or a folder there did not allow it"

// readOnlyFilesNote is the destination note when a file already there could not be
// asked.
const readOnlyFilesNote = "not confirmed on this drive: that some files already there are stored. They are read-only, so the drive could not be asked again. They were read back and match"

// flushNameIn flushes the folder inside root that holds rel, so that the name rel
// is durable before a copy at rel is credited. A variable so tests can make it
// fail.
var flushNameIn = func(root *os.Root, rel string) error {
	d, err := root.Open(filepath.FromSlash(path.Dir(rel)))
	if err != nil {
		return err
	}
	defer d.Close()
	return flushFolder(d)
}

// flushFolderOf is flushNameIn, where a folder that may not be opened for a flush
// (its permissions) is one that cannot be asked. That is not a failure of the drive.
func flushFolderOf(root *os.Root, rel string) error {
	err := flushNameIn(root, rel)
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("%w (%w)", errFolderFlushUnsupported, err)
	}
	return err
}

// flushFileIn flushes the file rel inside root, already there, through a handle
// that writes nothing. A variable so tests can make it fail.
var flushFileIn = func(root *os.Root, rel string) error {
	f, err := root.OpenFile(filepath.FromSlash(rel), flushOpenFlag, 0)
	if errors.Is(err, fs.ErrPermission) {
		return errFileFlushRefused
	}
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// nameFlush is what one open output folder has flushed, and whether its file system
// left any name or file unconfirmed.
type nameFlush struct {
	mu          sync.Mutex
	above       map[string]bool // folders whose own names are flushed
	unconfirmed bool            // a folder could not be asked
	readOnly    bool            // a file already there could not be asked
}

// settle takes a flush's result: one that could not be asked for is noted, not failed.
func (n *nameFlush) settle(err error) error {
	folder, file := errors.Is(err, errFolderFlushUnsupported), errors.Is(err, errFileFlushRefused)
	if !folder && !file {
		return err
	}
	n.mu.Lock()
	n.unconfirmed, n.readOnly = n.unconfirmed || folder, n.readOnly || file
	n.mu.Unlock()
	return nil
}

// folders flushes the names of dir and the folders above it, up to root: a file's
// name is only as durable as the folders that lead to it, and this run or one that
// stopped may have made them. Once per folder.
func (n *nameFlush) folders(root *os.Root, dir string) error {
	if !flushFoldersAbove {
		return nil
	}
	var todo []string
	n.mu.Lock()
	for p := dir; p != "." && p != "/" && p != "" && !n.above[p]; p = path.Dir(p) {
		todo = append(todo, p)
	}
	n.mu.Unlock()
	for i := len(todo) - 1; i >= 0; i-- {
		if err := n.settle(flushFolderOf(root, todo[i])); err != nil {
			return err
		}
		n.mu.Lock()
		if n.above == nil {
			n.above = map[string]bool{}
		}
		n.above[todo[i]] = true
		n.mu.Unlock()
	}
	return nil
}

// present flushes the name of rel, a file already there that is about to be
// credited. fileToo also flushes the file, for a file system where that, and not
// the folder's flush, is what writes the name.
func (n *nameFlush) present(root *os.Root, rel string, fileToo bool) error {
	if err := n.folders(root, path.Dir(rel)); err != nil {
		return err
	}
	err := flushFolderOf(root, rel)
	fileToo = fileToo || errors.Is(err, errFolderFlushUnsupported)
	if err := n.settle(err); err != nil {
		return err
	}
	if fileToo {
		return n.settle(flushFileIn(root, rel))
	}
	return nil
}

func (n *nameFlush) notes() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []string
	if n.unconfirmed {
		out = append(out, folderNamesNote)
	}
	if n.readOnly {
		out = append(out, readOnlyFilesNote)
	}
	return out
}

// flushPresent makes the name of rel, a file already there with the right bytes,
// durable before it is credited. done, when not nil, is the folders already flushed
// this run for files that were there when it began. recorded says the catalog
// already records these bytes here, so their own flush was done.
func (d *DestRoot) flushPresent(rel string, done map[string]bool, recorded bool) error {
	fileToo := fileFlushCarriesName(d.fs.name) && !recorded
	dir := path.Dir(rel)
	if done[dir] {
		if !fileToo {
			return nil
		}
		return d.names.settle(flushFileIn(d.root, rel))
	}
	if err := d.names.present(d.root, rel, fileToo); err != nil {
		return err
	}
	if done != nil {
		done[dir] = true
	}
	return nil
}

// flushMadeFolders flushes the names of folders just made, given by path, before
// anything is recorded inside them.
func flushMadeFolders(made []string) error {
	for _, p := range made {
		err := syncDir(filepath.Dir(p))
		if err != nil && !folderFlushUnsupported(err) && !errors.Is(err, fs.ErrPermission) {
			return err
		}
	}
	return nil
}
