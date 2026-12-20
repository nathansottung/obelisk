package main

// catalog_damage.go — what a start says about a damaged catalog: which file it is, and
// a next step that works on it.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// emptyRecordError is a catalog with a null where a record belongs. The database cannot
// hold one, and the catalog.json engine refuses it at the start or fails on it later.
type emptyRecordError struct{ what string }

func (e *emptyRecordError) Error() string { return "the catalog is damaged: " + e.what + " is empty" }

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
	_, err := os.Lstat(path)
	missing := errors.Is(err, os.ErrNotExist)
	if newest := newestDailyBackup(path); newest != "" {
		// The damaged file stays until the copy replaces it, so a step left out ends in
		// this refusal again and not in a new, empty catalog.
		keep := ""
		if !missing {
			keep = fmt.Sprintf("Copy %s to another folder to keep it. ", path)
		}
		if name != "catalog.json" {
			keep += fmt.Sprintf("Move %s-wal, %s-shm and %s-journal to another folder, if they are there. ", name, name, name)
		}
		return fmt.Sprintf("Stop Obelisk. %sThen copy %s to another folder, rename that copy to %s, and copy it into %s, replacing any file of that name. "+
			"Check that the copy has exactly this name before you start: without it, Obelisk can start a new, empty catalog. "+
			"If that copy is refused too, use the one before it. %s", keep, newest, name, filepath.Clean(dir), runbook)
	}
	older := ""
	if kept := newestKeptCatalogJSON(dir); kept != "" {
		older = fmt.Sprintf("If not, %s is an older copy, from before the catalog moved to catalog.db: copy it into a new, empty folder "+
			"under the name catalog.json and start Obelisk with -data <that folder> -init-config. ", kept)
	}
	held := path
	if missing {
		held = "everything in " + filepath.Clean(dir)
	}
	last := fmt.Sprintf("start Obelisk with -data <a new folder> -init-config for a new catalog, and keep %s. "+
		"Your packages are not affected: the RESTORE.txt with each one says how to restore it", held)
	var empty *emptyRecordError
	if name == "catalog.json" && errors.As(why, &empty) {
		last = fmt.Sprintf("stop Obelisk, keep a copy of %s, open it in a text editor, and delete the word null where that record should be, with one comma beside it if there is one", path)
	}
	return fmt.Sprintf("There is no daily backup in %s. If you have an app backup or an export of the portable catalog, "+
		"use it in a new data folder. %sIf not, %s. %s", filepath.Clean(dir), older, last, runbook)
}

// newestDailyBackup is the newest daily backup beside the catalog at path, or "".
func newestDailyBackup(path string) string {
	dir, name := filepath.Split(path)
	return newestNamed(dir, func(n string) string {
		if !validDailyBackupName(n, name) {
			return ""
		}
		return n
	})
}

// newestKeptCatalogJSON is the newest catalog.json a move to the database kept in
// dir, or "".
func newestKeptCatalogJSON(dir string) string {
	return newestNamed(dir, func(n string) string {
		rest, ok := strings.CutPrefix(n, "catalog.json.pre-sqlite-v")
		if _, made, dated := strings.Cut(rest, "-"); ok && dated { // after the schema number
			return made
		}
		return ""
	})
}

// newestNamed is the file in dir with the greatest date, as date reads it from the
// name, or "". date returns "" for other files.
func newestNamed(dir string, date func(name string) string) (newest string) {
	entries, _ := os.ReadDir(dir) // not Glob: the folder's name may hold a [
	last := ""
	for _, e := range entries {
		if d := date(e.Name()); d > last && e.Type().IsRegular() {
			last, newest = d, filepath.Join(dir, e.Name())
		}
	}
	return newest
}
