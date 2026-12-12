package main

// durable_publish.go — a name is on the drive before a copy is credited to it.
//
// A publish renames a staged file to its final name. On Unix the new name is on
// stable storage only once the folder holding it is fsynced; on Windows the file
// and its folder are flushed (see flushPublishedName in deststage_*.go). A copy is
// recorded only after that step succeeds. The same holds when a file already
// holding the right bytes is credited without being written again: its folder is
// flushed first, since an earlier run may have published it without a flush.

import (
	"errors"
	"os"
	"path"
	"path/filepath"
)

// errPublishedNotDurable marks a publish whose rename succeeded but whose flush
// did not. The file now has its final name and must not be deleted; it is not
// recorded as a copy. A caller that kept an earlier version before the publish
// still records where that version went.
var errPublishedNotDurable = errors.New("the file was given its name but could not be flushed to the drive")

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
