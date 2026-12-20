package main

// catalog_damage.go — what a start says about a damaged catalog: which file it is, and
// a next step that works on it.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// emptyRecordError is a catalog with a null where a record belongs. No engine opens it.
type emptyRecordError struct{ what string }

func (e *emptyRecordError) Error() string { return "the catalog is damaged: " + e.what + " is empty" }

// checkStartRecords refuses a catalog with an empty (null) record among those the
// start reads: the rest of the open would crash on it.
func checkStartRecords(c *catalog) error {
	empty := func(what string, n int) error {
		return &emptyRecordError{fmt.Sprintf("%s %d", what, n+1)}
	}
	for i, q := range c.BurnQueues {
		if q == nil {
			return empty("burn queue", i)
		}
		for j, d := range q.Discs {
			if d == nil {
				return empty(fmt.Sprintf("in burn queue %d (%s), disc", q.ID, q.Name), j)
			}
		}
	}
	for i, ch := range c.Chunks {
		if ch == nil {
			return empty("package", i)
		}
	}
	for i, v := range c.Volumes {
		if v == nil {
			return empty("volume", i)
		}
	}
	for i, p := range c.Profiles {
		if p == nil {
			return empty("protection profile", i)
		}
	}
	return nil
}

// damagedCatalogError is err about the catalog file at path, with the next step.
func damagedCatalogError(path string, err error) error {
	return fmt.Errorf("%s: %w. Nothing was changed. %s", path, err, damagedCatalogHelp(path, err))
}

// damagedCatalogHelp is how to get the damaged catalog at path back: from its daily
// backups when there are any, and otherwise without them. It never names the other
// catalog engine, which reads the same file. docs/RESTORE_RUNBOOK.md has the same steps.
func damagedCatalogHelp(path string, why error) string {
	const runbook = `docs/RESTORE_RUNBOOK.md, "If Obelisk says the catalog is damaged", has every step`
	dir, name := filepath.Split(path)
	move := path
	if name != "catalog.json" {
		move += fmt.Sprintf(" (and %s-wal and %s-shm, if they are there)", name, name)
	}
	if newest := newestDailyBackup(path); newest != "" {
		return fmt.Sprintf("Stop Obelisk, move %s to another folder, copy %s to the name %s, and start again. "+
			"If that copy is refused too, use the one before it. %s", move, newest, path, runbook)
	}
	last := fmt.Sprintf("start Obelisk with -data <a new folder> -init-config for a new catalog, and keep %s. "+
		"Your packages are not affected: the RESTORE.txt with each one says how to restore it", path)
	var empty *emptyRecordError
	if name == "catalog.json" && errors.As(why, &empty) {
		last = fmt.Sprintf("stop Obelisk, keep a copy of %s, open it in a text editor, and delete the word null where that record should be, with one comma beside it if there is one", path)
	}
	return fmt.Sprintf("There is no daily backup in %s. If you have an app backup or an export of the portable catalog, "+
		"use it in a new data folder. If not, %s. %s", filepath.Clean(dir), last, runbook)
}

// newestDailyBackup is the newest daily backup beside the catalog at path, or "".
func newestDailyBackup(path string) string {
	all, _ := filepath.Glob(path + ".bak-*")
	sort.Strings(all) // the date in the name sorts by time
	for i := len(all) - 1; i >= 0; i-- {
		if fi, err := os.Lstat(all[i]); err == nil && fi.Mode().IsRegular() && validDailyBackupName(filepath.Base(all[i]), filepath.Base(path)) {
			return all[i]
		}
	}
	return ""
}

// catalogJSONOpens is why the catalog.json engine would refuse the file at path, or
// nil when it would open it. unread is an error reading the file, which says nothing
// about what is in it.
func catalogJSONOpens(path string) (refusal, unread error) {
	raw, err := readFileRetrying(path)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return errors.New("it is empty"), nil
	}
	c := &catalog{}
	if err := decodeCatalogJSON(raw, c); err != nil {
		return err, nil
	}
	return checkStartRecords(c), nil
}
