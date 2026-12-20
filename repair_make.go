package main

// repair_make.go — making a package's repair files (par2 set) again from its staged
// payload, when they were lost or damaged and the payload was not.
//
// Only staging is written, and only a payload that hashes to the package's record is
// used. The set is made in a folder of its own with the settings a build uses, so par2
// usually gives the very files the build recorded. Files it takes the place of are moved
// beside the package's folder and named to the user, never removed.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MakeRepairFiles makes the staged repair files of a package again and records them.
func (a *App) MakeRepairFiles(id int, progress func(float64, string)) (map[string]any, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return nil, err
	}
	c := a.Store.Chunk(id)
	if c == nil {
		return nil, fmt.Errorf("package %d not found", id)
	}
	release, err := a.Store.claimWork(packageWorkKey(id), fmt.Sprintf("package %s is being built, written or burned; wait for that job to finish", c.Name))
	if err != nil {
		return nil, err
	}
	defer release()
	if c.Par2 <= 0 {
		return nil, fmt.Errorf("package %s is not recorded as built with repair files (par2); nothing was changed", c.Name)
	}
	if !a.stagedPayloadPresent(c) {
		return nil, fmt.Errorf("package %s has no data in staging to make repair files from. Refill staging from a copy instead, which makes them too", c.Name)
	}
	payload := payloadPathIn(c.StagedDir, c)
	parent := filepath.Dir(c.StagedDir)
	if err := a.Store.CheckOutsideSources(parent); err != nil {
		return nil, err
	}
	releaseStaging, err := a.Store.reserveOutputPath(parent)
	if err != nil {
		return nil, err
	}
	defer releaseStaging()

	progress(0.05, "checking the staged data")
	h, err := hashFileHex(payload)
	if err != nil {
		return nil, fmt.Errorf("the staged data of %s could not be read: %w. Nothing was changed; try again", c.Name, err)
	}
	if c.EncHash == "" || !strings.EqualFold(h, c.EncHash) {
		return nil, fmt.Errorf("the staged data of %s does not match its record, so repair files made from it would protect damaged data; nothing was changed. Refill staging from a copy, or build the package again", c.Name)
	}
	err = checkStagedRepairFiles(c, true)
	if err == nil {
		err = a.settleStagedRepairFiles(c, progress)
	}
	res := map[string]any{"chunk": c.Name, "staged_dir": c.StagedDir, "made": err != nil}
	message := fmt.Sprintf("The repair files (par2) of %s are whole, so none were made. The package can be written.", c.Name)
	if err != nil {
		progress(0.30, "par2…")
		aside := ""
		record, err := a.makeRepairSet(c, payload, cfg.Par2ExtraArgs, func() (string, error) {
			var err error
			if aside == "" {
				aside, err = os.MkdirTemp(parent, c.Name+".old-repair-files-*")
			}
			return aside, err
		})
		if err != nil {
			if aside != "" {
				err = fmt.Errorf("%w. The earlier ones are in %s", err, aside)
			}
			return nil, err
		}
		if err := a.Store.SetStagedRepairFiles(c, record); err != nil {
			return nil, fmt.Errorf("the repair files are in staging, but the catalog could not record them: %w. Run this again once it can save", err)
		}
		message = fmt.Sprintf("The repair files (par2) of %s were made again in staging. The package can be written.", c.Name)
		if aside != "" {
			res["moved_aside"] = aside
			message += " The ones that did not match were kept in " + aside + "."
		}
	}
	if c.Status == "FAILED" { // its staging holds the recorded build again
		c.Status = "STAGED"
	}
	a.refreshChunkStatus(c)
	if err := a.Store.UpdateChunkErr(c); err != nil {
		return nil, err
	}
	a.Store.Log("repair-files", message)
	progress(1.0, "done")
	res["status"], res["message"] = c.Status, message
	return res, nil
}

// makeRepairSet makes a par2 set for a payload and puts it beside the payload, which is
// in staging and known to be right. A file already there under one of the set's names, or
// another file of an earlier set, stays if it is the same and is otherwise moved to the
// folder aside gives. It returns the name and hash of each file of the set.
func (a *App) makeRepairSet(c *Chunk, payload, extraArgs string, aside func() (string, error)) (map[string]string, error) {
	bin, err := a.tool("par2")
	if err != nil {
		return nil, err
	}
	dir, base := filepath.Dir(payload), filepath.Base(payload)
	work, err := os.MkdirTemp(filepath.Dir(dir), "."+c.Name+".refill-*")
	if err != nil {
		return nil, err
	}
	made, err := madeDir(work)
	if err != nil {
		return nil, err
	}
	defer func() { _ = made.Remove() }() // this work folder, by identity
	// par2 protects only files beside the set it makes. A second name for the payload
	// costs no space; where the disk has none to give, a copy does.
	twin := filepath.Join(work, base)
	if os.Link(payload, twin) != nil {
		if err := copyFile(payload, twin); err != nil {
			return nil, err
		}
	}
	if err := runPar2Create(bin, extraArgs, c.Par2, twin+".par2", twin); err != nil {
		return nil, err
	}
	record, err := hashRepairSet(base, work)
	if err != nil {
		return nil, err
	}
	for _, n := range repairFilesBeside(dir, base) {
		if h, err := hashFileHex(filepath.Join(dir, n)); err == nil && h == record[n] {
			continue
		}
		to, err := aside()
		if err != nil {
			return nil, err
		}
		if err := renameNew(filepath.Join(dir, n), filepath.Join(to, n)); err != nil {
			return nil, fmt.Errorf("moving the earlier repair file %s aside: %w", n, err)
		}
	}
	for _, n := range sidecarNames(record) {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			continue // the same file, left as it was
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err := renameNew(filepath.Join(work, n), filepath.Join(dir, n)); err != nil {
			return nil, fmt.Errorf("putting the repair file %s in place: %w", n, err)
		}
	}
	return record, nil
}
