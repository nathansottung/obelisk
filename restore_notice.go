package main

// restore_notice.go — tells the user when Obelisk stopped in the middle of
// restoring an app backup.
//
// The catalog itself is replaced by one rename (swapCatalogDB, or catalog.json's
// own), so a start always opens a whole catalog: the old one or the backup's. The
// rest of the backup (settings, keys, file lists) goes in one file at a time after
// it. A restore therefore keeps a note in the data folder while it runs and removes
// it when it is done or was refused. A note found at a start means the restore did
// not get that far: it says which catalog is open now, or that this cannot be told,
// and the page shows that until the user dismisses it or a restore finishes.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"
)

const (
	restoreNoteName = "restore-unfinished.json"
	restoreNoteMax  = 64 << 10 // a note is well under this
)

// restoreNote is a restore under way. Stage and StageID, or CatalogSHA256, are set just
// before the catalog is replaced: the replacing rename makes the staged database
// catalog.db, or gives catalog.json that SHA-256, so the note never has to be written
// at the same moment.
type restoreNote struct {
	Backup        string    `json:"backup"`
	BackupMade    string    `json:"backup_made"`
	Started       time.Time `json:"started"`
	OldSaved      time.Time `json:"old_saved"` // when the catalog being replaced was last saved
	PreRestoreDir string    `json:"pre_restore_dir,omitempty"`
	Stage         string    `json:"stage,omitempty"`
	StageID       string    `json:"stage_id,omitempty"`
	CatalogSHA256 string    `json:"catalog_sha256,omitempty"`
	Installed     bool      `json:"installed,omitempty"` // every record is in place
	// Left is how the restore left things, worked out once, before the catalog is
	// opened and changes: "old" (the catalog was not replaced), "partial" (the
	// backup's catalog, perhaps without the rest of the backup), "done" (everything is
	// in place), "unsure" (the files changed since, so either) or "unknown" (the note
	// cannot be read). Empty while the restore runs.
	Left string `json:"left,omitempty"`
	// Earlier is the notice still standing when this restore began.
	Earlier *restoreNote `json:"earlier,omitempty"`
}

func (a *App) saveRestoreNote(n *restoreNote) error {
	b, err := json.MarshalIndent(n, "", "  ")
	if err == nil {
		err = writeSecretFile(filepath.Join(a.DataDir, restoreNoteName), b)
	}
	if err != nil {
		return fmt.Errorf("writing the note about the restore: %w", err)
	}
	return syncDir(a.DataDir)
}

// markRestoreNote records what tells a start that the catalog was replaced, just
// before it is: the staged database, or the catalog.json the backup holds.
func (a *App) markRestoreNote(n *restoreNote, preDir, dbStage string, catJSON []byte) error {
	n.PreRestoreDir, n.Earlier = preDir, a.interrupted.Load()
	if dbStage != "" {
		n.Stage, n.StageID = filepath.Base(dbStage), fileIDText(dbStage)
	} else if catJSON != nil {
		n.CatalogSHA256 = sha256Hex(catJSON)
		// Finishing an interrupted restore of a catalog that is already in place
		// replaces nothing: the earlier notice goes on saying what is open.
		if sum, err := hashFileHex(filepath.Join(a.DataDir, "catalog.json")); n.Earlier != nil && err == nil && sum == n.CatalogSHA256 {
			n.CatalogSHA256 = ""
		}
	}
	return a.saveRestoreNote(n)
}

// dropRestoreNote ends the note of a restore that changed nothing. An earlier
// notice the user has not dealt with stands again.
func (a *App) dropRestoreNote() error {
	if prev := a.interrupted.Load(); prev != nil {
		return a.saveRestoreNote(prev)
	}
	return a.dismissRestoreNotice()
}

// dismissRestoreNotice ends the notice: the user dismissed it, or a restore finished.
func (a *App) dismissRestoreNotice() error {
	err := retryTransientRename(func() error {
		return removeOwned(nil, []string{a.DataDir}, a.DataDir, restoreNoteName, kindRestoreNote)
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	a.interrupted.Store(nil)
	return nil
}

// fileIDText names the file at path whatever it is called, or "" when it cannot.
func fileIDText(path string) string {
	id, err := pathIdentity(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x-%x", id.vol, id.idx)
}

// valid reports whether n, read from disk, says something this version understands.
func (n *restoreNote) valid() bool {
	switch n.Left {
	case "unknown":
		return true
	case "", "old", "partial", "done", "unsure":
		return n.Backup != "" && !n.Started.IsZero() && (n.Earlier == nil || n.Earlier.valid())
	}
	return false
}

// settleRestoreNote works out how n's restore left the data folder and keeps the
// answer. It runs before the catalog is opened again.
func (a *App) settleRestoreNote(n *restoreNote) {
	_, stageErr := os.Lstat(filepath.Join(a.DataDir, n.Stage))
	sum, _ := hashFileHex(filepath.Join(a.DataDir, "catalog.json"))
	oldSum, _ := hashFileHex(filepath.Join(n.PreRestoreDir, "catalog.json"))
	switch {
	case n.Left != "": // known since an earlier start
	case n.Installed:
		n.Left = "done"
	case n.StageID != "" && fileIDText(filepath.Join(a.DataDir, "catalog.db")) == n.StageID,
		n.CatalogSHA256 != "" && sum == n.CatalogSHA256:
		n.Left = "partial"
	case n.Stage != "" && errors.Is(stageErr, fs.ErrNotExist), n.CatalogSHA256 != "" && sum != oldSum:
		n.Left = "unsure"
	default:
		n.Left = "old"
	}
	if n.Left == "old" && n.Earlier != nil && n.Earlier.Left != "old" {
		n = n.Earlier // everything is as that restore left it
	}
	if err := a.saveRestoreNote(n); err != nil {
		log.Printf("the notice about an interrupted restore could not be kept: %v", err)
	}
	a.interrupted.Store(n)
}

// noticeInterruptedRestore looks, at a start and before the catalog is opened, for
// a restore that was interrupted. It logs the notice and returns it.
func (a *App) noticeInterruptedRestore() string {
	path, n := filepath.Join(a.DataDir, restoreNoteName), &restoreNote{}
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	var b []byte
	if err == nil && fi.Size() <= restoreNoteMax {
		b, err = readFileRetrying(path)
	}
	if err == nil {
		err = json.Unmarshal(b, n) // a note over the limit fails here, as an empty one does
	}
	if err == nil && !n.valid() {
		err = errors.New("it does not say what this version expects")
	}
	if err != nil {
		log.Printf("%s cannot be read: %v", restoreNoteName, err)
		n = &restoreNote{Left: "unknown", OldSaved: catalogSaved(a.DataDir)}
	}
	a.settleRestoreNote(n)
	text := a.interrupted.Load().text()
	log.Printf("Warning: %s", text)
	return text
}

// restoreNotice is what the page shows, or "". After a restore that stopped partway
// on catalog.json the old catalog is still the one in use until the next start.
func (a *App) restoreNotice() string {
	n := a.interrupted.Load()
	if n == nil || a.Store.isHeld.Load() {
		return ""
	}
	return n.text()
}

// catalogSaved is when the catalog in dataDir was last saved.
func catalogSaved(dataDir string) (at time.Time) {
	for _, name := range []string{"catalog.json", "catalog.db", "catalog.db-wal"} {
		if fi, err := os.Stat(filepath.Join(dataDir, name)); err == nil && fi.Size() > 0 && fi.ModTime().After(at) {
			at = fi.ModTime()
		}
	}
	return at
}

// text is the notice: what happened, which catalog is open, and the next step.
func (n *restoreNote) text() string {
	when := func(t time.Time) string { return t.Local().Format("2 Jan 2006 15:04") }
	if n.Left == "unknown" {
		return fmt.Sprintf("Obelisk stopped while it was restoring an app backup, and its note about that restore cannot be read. "+
			"The catalog open now was last saved %s. Next: check that your archives are listed. If any are missing, restore the backup again.", when(n.OldSaved))
	}
	made := n.BackupMade
	if t, err := time.Parse(time.RFC3339, made); err == nil {
		made = when(t)
	}
	stopped := fmt.Sprintf("The restore of the app backup %s, started %s, did not finish. ", n.Backup, when(n.Started))
	open := fmt.Sprintf("The catalog open now is the one from the backup, made %s. ", made)
	kept := fmt.Sprintf("The catalog you had before, last saved %s, is kept in %s. ", when(n.OldSaved), n.PreRestoreDir)
	for e := n.Earlier; e != nil; e = e.Earlier {
		if e.PreRestoreDir != "" {
			kept += fmt.Sprintf("An earlier one, last saved %s, is kept in %s. ", when(e.OldSaved), e.PreRestoreDir)
		}
	}
	switch n.Left {
	case "partial":
		return stopped + open + kept + "The backup's settings, keys, job history and file lists may not all be back. Next: restore the same backup again to finish."
	case "done":
		return fmt.Sprintf("Obelisk stopped just after it put back the app backup %s, before it could say so. ", n.Backup) + open + kept +
			"Next: check that your archives are listed, then dismiss this message."
	case "unsure":
		return stopped + fmt.Sprintf("Files in the data folder may have changed since, so Obelisk cannot tell which catalog is open now: the one from the backup, made %s, or the one you had before. ", made) +
			kept + "Next: if you still want the backup, restore it again."
	}
	return stopped + fmt.Sprintf("Your catalog was not replaced: the catalog open now is the one you had before, last saved %s. "+
		"Next: if you still want the backup, start the restore again.", when(n.OldSaved))
}
