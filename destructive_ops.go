//go:build !guionly

package main

// destructive_ops.go — the actions behind the delete gate (see destructive.go).

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
)

func init() {
	destructiveOps["rewrite-copy"] = &destructiveOp{
		word: wordOverwrite,
		title: func(a *App, p map[string]any) string {
			name := fmt.Sprintf("package %d", paramInt(p, "id"))
			if c := a.Store.Chunk(paramInt(p, "id")); c != nil {
				name = c.Name
			}
			return fmt.Sprintf("Re-write the copy of %s on volume %d from staging", name, paramInt(p, "volume_id"))
		},
		targets: rewriteCopyTargets,
		run: func(a *App, p map[string]any) (any, error) {
			id, vol := paramInt(p, "id"), paramInt(p, "volume_id")
			if err := sealGuard(a, vol); err != nil {
				return nil, refuseDestructive(409, "%s", err.Error())
			}
			c := a.Store.Chunk(id)
			return runJob(a, "write", "Re-write "+c.Name+" copy", func(pr func(float64, string)) (map[string]any, error) {
				return a.RewriteCopy(id, vol, paramFloat(p, "buffer_gb"), paramInt(p, "block_mb"), paramFloat(p, "throttle_mbps"), pr, paramKeyDrive(p))
			})
		},
	}
	destructiveOps["record-delete"] = &destructiveOp{
		word: wordDelete,
		title: func(a *App, p map[string]any) string {
			return fmt.Sprintf("Delete the %s record %s from the catalog", paramString(p, "kind"), recordIDParam(p))
		},
		targets: recordDeleteTargets,
		run:     runRecordDelete,
	}
	destructiveOps["archive-remove"] = &destructiveOp{
		word: wordDelete,
		title: func(a *App, p map[string]any) string {
			name := fmt.Sprintf("archive %d", paramInt(p, "id"))
			if c := a.Store.Collection(paramInt(p, "id")); c != nil {
				name = c.Name
			}
			return fmt.Sprintf("Remove the archive %q from the catalog (files on disk and packages on media are kept)", name)
		},
		targets: archiveRemoveTargets,
		run: func(a *App, p map[string]any) (any, error) {
			counts, err := a.RemoveArchive(paramInt(p, "id"), paramString(p, "confirm_name"), paramString(p, "export_dir"))
			if err != nil {
				return nil, err
			}
			return map[string]any{"removed": true, "counts": counts}, nil
		},
	}
	destructiveOps["quarantine"] = &destructiveOp{
		word: wordDelete,
		title: func(a *App, p map[string]any) string {
			return fmt.Sprintf("Quarantine %s (moved into %s; reversible)", paramString(p, "path"), QuarantineDir)
		},
		targets: func(a *App, p map[string]any) ([]destructiveTarget, error) {
			path := paramString(p, "path")
			t, err := a.Store.resolveQuarantine(path)
			if err != nil {
				return nil, err
			}
			return treeTargets(t.real, "moved into "+QuarantineDir)
		},
		run: func(a *App, p map[string]any) (any, error) {
			e, err := a.Quarantine(paramString(p, "path"), "user", paramString(p, "reason"))
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "entry": e}, nil
		},
	}
	destructiveOps["appbackup-restore"] = &destructiveOp{
		word: wordOverwrite,
		title: func(a *App, p map[string]any) string {
			return fmt.Sprintf("Restore the app's records from %s", paramString(p, "tar_path"))
		},
		targets: appBackupRestoreTargets,
		swaps:   true,
		run: func(a *App, p map[string]any) (any, error) {
			res, err := a.RestoreAppBackup(paramString(p, "tar_path"))
			if err != nil {
				return nil, err
			}
			a.Store.Log("restore", fmt.Sprintf("app backup restored: %d archives, %d files, %d volumes, %d packages, %d jobs",
				res.Archives, res.Files, res.Volumes, res.Packages, res.Jobs))
			return res, nil
		},
	}
}

// appBackupRestoreTargets is the backup file itself and every file in the data
// folder the restore would replace or create: the records it carries and, for
// each keystore it carries, the keystore of that name in the data folder.
func appBackupRestoreTargets(a *App, p map[string]any) ([]destructiveTarget, error) {
	tarPath := paramString(p, "tar_path")
	if tarPath == "" {
		return nil, refuseDestructive(400, "tar_path required")
	}
	man, _, err := verifyAppBackup(tarPath)
	if err != nil {
		return nil, err
	}
	out := []destructiveTarget{fileTarget(tarPath, "the backup restored from (read only)")}
	for _, m := range man.Members {
		var dest string
		switch {
		case m.Name == "MANIFEST.json":
			continue
		case a.Store.UsesDatabase() && m.Name == "jobs.json":
			continue // its board goes into the catalog database with the catalog
		case a.Store.UsesDatabase() && (m.Name == "catalog.json" || m.Name == appBackupDBMember):
			// The catalog (a catalog.json through the importer) replaces the
			// catalog database.
			dest = filepath.Join(a.DataDir, appBackupDBMember)
		case len(m.Name) > len("keystores/") && m.Name[:len("keystores/")] == "keystores/":
			dest = filepath.Join(a.DataDir, "keystores", filepath.Base(m.Name))
		default:
			dest = filepath.Join(a.DataDir, m.Name)
		}
		if a.Store.UsesDatabase() && dest == filepath.Join(a.DataDir, appBackupDBMember) {
			// The open database is not opened again here: on Unix closing any
			// descriptor of it drops SQLite's locks. Its records are the change
			// count below.
			out = append(out, destructiveTarget{Kind: "database", Path: dest,
				Note: "replaced by the backup's catalog (the current one is copied to pre-restore first)"})
			continue
		}
		t := fileTarget(dest, "replaced by the backup's copy (the current one is copied to pre-restore first)")
		if t.Kind == "missing" {
			t.Note = "created from the backup"
		}
		out = append(out, t)
	}
	if a.Store.UsesDatabase() {
		// A commit lands in catalog.db's write-ahead log and can leave the file
		// itself as it was, so a change to the catalog is recorded by its count.
		out = append(out, recordTarget("the catalog's records", a.Store.SaveGen(),
			"replaced by the backup's (the current ones are copied to pre-restore first)"))
	}
	return out, nil
}

// archiveRemoveTargets is the archive's record and every record removing it
// forgets: its file, folder and event records. The typed archive name and, for
// an archive with packages, the export folder are checked here as well, so a
// confirmation is only issued for a removal that can run.
func archiveRemoveTargets(a *App, p map[string]any) ([]destructiveTarget, error) {
	id := paramInt(p, "id")
	c := a.Store.Collection(id)
	if c == nil {
		return nil, refuseDestructive(404, "archive %d not found", id)
	}
	if paramString(p, "confirm_name") != c.Name {
		return nil, refuseDestructive(400, "type the archive's exact name (%q) to confirm removal", c.Name)
	}
	if a.archiveGuarded(id) && paramString(p, "export_dir") == "" {
		return nil, refuseDestructive(400, "save a fresh Structure Export first — this archive has packages, so its record is worth keeping a copy of")
	}
	if dir := paramString(p, "export_dir"); dir != "" {
		if err := a.outFolderReady(dir); err != nil {
			return nil, refuseDestructive(409, "%s", err.Error())
		}
	}
	files, err := collectFiles(a.Store.FilesOf(id))
	if err != nil {
		return nil, err
	}
	folders, events := a.Store.FoldersOf(id), a.Store.Events(id)
	return []destructiveTarget{
		recordTarget(fmt.Sprintf("archive %d (%s)", id, c.Name), c, "removed from the catalog"),
		recordTarget(fmt.Sprintf("%d file record(s) of archive %d", len(files), id), files, "forgotten (the files themselves are not touched)"),
		recordTarget(fmt.Sprintf("%d folder record(s) of archive %d", len(folders), id), folders, "forgotten"),
		recordTarget(fmt.Sprintf("%d event record(s) of archive %d", len(events), id), events, "forgotten"),
	}, nil
}

// recordIDParam is a record-delete's ID: a number, or a profile's string ID.
func recordIDParam(p map[string]any) string {
	if v, ok := p["id"].(string); ok {
		return v
	}
	return fmt.Sprint(paramInt(p, "id"))
}

// recordDeleteTargets is the record a delete removes, and what else it changes:
// for an event, the files whose membership it clears.
func recordDeleteTargets(a *App, p map[string]any) ([]destructiveTarget, error) {
	kind, id := paramString(p, "kind"), paramInt(p, "id")
	switch kind {
	case "event":
		ev := a.Store.Event(id)
		if ev == nil {
			return nil, refuseDestructive(404, "event %d not found", id)
		}
		// Deleting an event clears membership on every file assigned to it, in
		// any archive (an event need not belong to one), so list exactly those.
		var members []int
		inEvent, err := a.Store.FilesOfEvent(id)
		if err != nil {
			return nil, err
		}
		for _, f := range inEvent {
			members = append(members, f.ID)
		}
		sort.Ints(members)
		return []destructiveTarget{
			recordTarget(fmt.Sprintf("event %d (%s)", id, ev.Name), ev, "deleted"),
			recordTarget(fmt.Sprintf("%d file(s) in event %d", len(members), id), members, "left in the catalog, no longer in the event"),
		}, nil
	case "template":
		tm := a.Store.Template(id)
		if tm == nil {
			return nil, refuseDestructive(404, "template %d not found", id)
		}
		return []destructiveTarget{recordTarget(fmt.Sprintf("template %d (%s)", id, tm.Name), tm, "deleted")}, nil
	case "plan":
		pl := a.Store.Plan(id)
		if pl == nil {
			return nil, refuseDestructive(404, "plan %d not found", id)
		}
		return []destructiveTarget{recordTarget(fmt.Sprintf("plan %d (%s)", id, pl.Name), pl, "deleted; nothing on disk is affected")}, nil
	case "profile":
		pid := recordIDParam(p)
		pr := a.Store.Profile(pid)
		if pr == nil {
			return nil, refuseDestructive(404, "profile %q not found", pid)
		}
		return []destructiveTarget{recordTarget(fmt.Sprintf("profile %s (%s)", pid, pr.Name), pr, "deleted")}, nil
	}
	return nil, refuseDestructive(400, "unknown record kind %q (event, template, plan or profile)", kind)
}

func runRecordDelete(a *App, p map[string]any) (any, error) {
	kind, id := paramString(p, "kind"), paramInt(p, "id")
	switch kind {
	case "event":
		if err := a.Store.DeleteEvent(id); err != nil {
			return nil, err
		}
	case "template":
		a.Store.DeleteTemplate(id)
	case "plan":
		a.Store.DeletePlan(id)
	case "profile":
		if err := a.Store.DeleteProfile(recordIDParam(p)); err != nil {
			return nil, err
		}
	}
	a.Store.Log("delete", fmt.Sprintf("deleted %s %s", kind, recordIDParam(p)))
	return map[string]any{"ok": true, "deleted": true}, nil
}

// rewriteCopyTargets is the copy's record and every file in the copy's folder,
// which the re-write replaces. The package, the copy and the volume's seal are
// checked here too, so a confirmation is only issued for a re-write that can run.
func rewriteCopyTargets(a *App, p map[string]any) ([]destructiveTarget, error) {
	id, vol := paramInt(p, "id"), paramInt(p, "volume_id")
	c := a.Store.Chunk(id)
	if c == nil {
		return nil, refuseDestructive(404, "package %d not found", id)
	}
	if vol <= 0 {
		return nil, refuseDestructive(400, "volume_id required (the volume whose copy to re-write)")
	}
	if c.Spanned {
		return nil, refuseDestructive(400, "package %s is spanned; re-write its segments via span-write", c.Name)
	}
	if err := sealGuard(a, vol); err != nil {
		return nil, refuseDestructive(409, "%s", err.Error())
	}
	var cp *Copy
	for i := range c.Copies {
		if c.Copies[i].VolumeID == vol && !c.Copies[i].Superseded {
			cpv := c.Copies[i] // read only; copies change through the store
			cp = &cpv
			break
		}
	}
	if cp == nil {
		return nil, refuseDestructive(404, "no current copy of %s on volume %d to re-write", c.Name, vol)
	}
	if err := a.outFolderReady(filepath.Dir(cp.Path)); err != nil {
		return nil, refuseDestructive(409, "%s", err.Error())
	}
	if err := keyDrivePrecheck(a, c, filepath.Dir(cp.Path), p); err != nil {
		return nil, err
	}
	if err := drivePrecheckOp(a, c, p, vol, "", "", cp.Path); err != nil {
		return nil, err
	}
	out := []destructiveTarget{recordTarget(fmt.Sprintf("copy of %s on volume %d", c.Name, vol), cp, "marked superseded, and a new copy is written")}
	files, err := treeTargets(cp.Path, "replaced by the re-written copy")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if len(files) == 0 {
		files = []destructiveTarget{fileTarget(cp.Path, "the copy's folder (not there now); written by the re-write")}
	}
	return append(out, files...), nil
}

// paramKeyDrive is the key-drive override (key_placement.go) the user chose for
// an operation: allow_key_drive set to true.
func paramKeyDrive(p map[string]any) PackageWriteOptions {
	v, _ := p["allow_key_drive"].(bool)
	return PackageWriteOptions{AllowKeyDrive: v}
}

// keyDrivePrecheck refuses, before an overwrite is confirmed, a write of
// encrypted package c to dest on a keystore's drive (key_placement.go), unless
// the user already chose the override. The write itself checks again.
func keyDrivePrecheck(a *App, c *Chunk, dest string, p map[string]any) error {
	if paramKeyDrive(p).AllowKeyDrive {
		return nil
	}
	cfg, err := a.LoadConfig()
	if err != nil {
		return err
	}
	_, err = a.checkKeyPlacement(c, dest, cfg.KeystorePaths, false)
	return err
}

func paramFloat(p map[string]any, k string) float64 {
	v, _ := p[k].(float64)
	return v
}

func init() {
	destructiveOps["write-over"] = &destructiveOp{
		word: wordOverwrite,
		title: func(a *App, p map[string]any) string {
			name := fmt.Sprintf("package %d", paramInt(p, "id"))
			if c := a.Store.Chunk(paramInt(p, "id")); c != nil {
				name = c.Name
			}
			return fmt.Sprintf("Write %s over what is already in %s", name, paramString(p, "dest_dir"))
		},
		targets: writeOverTargets,
		run: func(a *App, p map[string]any) (any, error) {
			id, dest := paramInt(p, "id"), paramString(p, "dest_dir")
			vol := resolveVolume(a, p, readDrive(driveFolder(filepath.Join(dest, paramName(a, id)))), paramSources(a, id)...) // the volume chosen, or the new one asked for
			if err := sealGuard(a, vol); err != nil {
				return nil, refuseDestructive(409, "%s", err.Error())
			}
			c := a.Store.Chunk(id)
			return runJob(a, "write", "Write "+c.Name+" over "+dest, func(pr func(float64, string)) (map[string]any, error) {
				return a.WriteChunkOver(id, dest, paramFloat(p, "buffer_gb"), paramInt(p, "block_mb"), paramFloat(p, "throttle_mbps"), vol, pr, paramKeyDrive(p))
			})
		},
	}
}

// writeOverTargets lists exactly what is in the package's folder at dest_dir:
// the files a write over it would replace.
func writeOverTargets(a *App, p map[string]any) ([]destructiveTarget, error) {
	c := a.Store.Chunk(paramInt(p, "id"))
	if c == nil {
		return nil, refuseDestructive(404, "package not found")
	}
	dest := paramString(p, "dest_dir")
	if dest == "" {
		return nil, refuseDestructive(400, "dest_dir required")
	}
	if err := keyDrivePrecheck(a, c, dest, p); err != nil {
		return nil, err
	}
	vid, nl, nk := volumeAsked(p)
	if err := drivePrecheckOp(a, c, p, vid, nl, nk, filepath.Join(dest, c.Name)); err != nil {
		return nil, err
	}
	dir := filepath.Join(dest, c.Name)
	defer a.awake.hold()() // the copy there is read and hashed, at prepare and at execute
	if inspectWriteTarget(c, dir) == nil {
		return nil, refuseDestructive(400, "%s holds nothing to write over; use a plain write", dir)
	}
	ts, err := treeTargets(dir, "")
	if err != nil {
		return nil, err
	}
	// Each file the new copy writes is replaced; anything else in the folder is
	// left exactly as it is, and the list says so.
	writes := packageWriteNames(c)
	if c.Spanned {
		writes = spanTapeWriteNames(c)
	}
	for i := range ts {
		rel, _ := filepath.Rel(dir, ts[i].Path)
		switch {
		case rel == ".":
			ts[i].Note = "the package's folder"
		case writes[filepath.ToSlash(rel)]:
			ts[i].Note = "replaced by the new copy of " + c.Name
		default:
			ts[i].Note = "left in place: not part of the new copy"
		}
	}
	return ts, nil
}

func init() {
	destructiveOps["span-write-over"] = &destructiveOp{
		word: wordOverwrite,
		title: func(a *App, p map[string]any) string {
			name := fmt.Sprintf("package %d", paramInt(p, "id"))
			if c := a.Store.Chunk(paramInt(p, "id")); c != nil {
				name = c.Name
			}
			return fmt.Sprintf("Write the next tape of %s over what is already in %s", name, paramString(p, "dest_dir"))
		},
		targets: writeOverTargets,
		run: func(a *App, p map[string]any) (any, error) {
			id, dest := paramInt(p, "id"), paramString(p, "dest_dir")
			vol := resolveVolume(a, p, readDrive(driveFolder(dest)), paramSources(a, id)...) // the volume chosen, or the new one asked for
			if err := sealGuard(a, vol); err != nil {
				return nil, refuseDestructive(409, "%s", err.Error())
			}
			c := a.Store.Chunk(id)
			return runJob(a, "write", "Span-write next segment of "+c.Name+" over "+dest, func(pr func(float64, string)) (map[string]any, error) {
				return a.SpanWriteNextOver(id, dest, paramFloat(p, "buffer_gb"), paramInt(p, "block_mb"), paramFloat(p, "throttle_mbps"), vol, pr, paramKeyDrive(p))
			})
		},
	}
}

// paramName is the package's name, "" when there is no such package.
func paramName(a *App, id int) string {
	if c := a.Store.Chunk(id); c != nil {
		return c.Name
	}
	return ""
}

// paramSources is the source folders of the package's archive.
func paramSources(a *App, id int) []string {
	if c := a.Store.Chunk(id); c != nil {
		return append(a.sourceFolders(c.CollectionID), c.SrcRoot)
	}
	return nil
}

// drivePrecheckOp refuses, before an overwrite or re-write is confirmed, a folder on a
// drive that is not the volume's, and asks about a drive that cannot be told, unless the
// request already says confirm_drive (drive_match.go).
func drivePrecheckOp(a *App, c *Chunk, p map[string]any, vid int, newLabel, newKind, target string) error {
	confirmed, _ := p["confirm_drive"].(bool)
	sources := append(a.sourceFolders(c.CollectionID), c.SrcRoot)
	if c.Spanned { // a spanned set can't be kept as "drive not confirmed", so it never asks
		_, unconfirmed, label, err := a.driveDecide(vid, newLabel, newKind, driveFolder(target), sources)
		if err == nil && unconfirmed {
			err = spanCannotTell(label)
		}
		return err
	}
	return a.drivePrecheck(vid, newLabel, newKind, driveFolder(target), sources, confirmed)
}
