package main

// repair_make.go — making a package's repair files (par2 set) again from its staged
// payload, when they were lost or damaged and the payload was not, or when the package
// was staged before repair files were recorded.
//
// Only staging is written, and only from a payload that hashes to the package's record.
// The set is made in a folder of its own with the settings a build uses. Files it takes
// the place of are moved beside the package's folder and named to the user, never removed.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MakeRepairFiles makes the staged repair files of a package again and records them.
func (a *App) MakeRepairFiles(id int, progress func(float64, string)) (map[string]any, error) {
	c := a.Store.Chunk(id)
	if c == nil {
		return nil, fmt.Errorf("package %d not found", id)
	}
	release, err := a.Store.claimWork(packageWorkKey(id), fmt.Sprintf("package %s is being built, written or burned; wait for that job to finish", c.Name))
	if err != nil {
		return nil, err
	}
	defer release()
	if c = a.Store.Chunk(id); c == nil { // read again: a build may have just finished
		return nil, fmt.Errorf("package %d not found", id)
	}
	return a.makeRepairFiles(c, progress)
}

// repairSetUnsafe is whether the recorded hash may be of damaged bytes, and the repair
// files there may be what would still repair them: an unchecked adoption that this
// version has made no set for. Such files are left exactly as they are.
func repairSetUnsafe(c *Chunk) bool {
	return adoptedUnchecked(c) && len(repairRecord(c.Sidecars)) == 0
}

// needsRepairSet is whether a package that could be written now was staged before repair
// files were recorded.
func needsRepairSet(c *Chunk) bool {
	return !repairSetUnsafe(c) && c.Par2 > 0 && len(repairRecord(c.Sidecars)) == 0 && (!c.Spanned || spanTapeLeft(c)) && chunkStagedForWrite(c) == nil
}

// remakeUnrecordedRepairFiles gives such a package a new set before its first write, from
// its hash-checked payload. The old files are not judged. It returns what the job's
// result says of it (repairSetMade).
func (a *App) remakeUnrecordedRepairFiles(id int, progress func(float64, string)) (string, error) {
	if c := a.Store.Chunk(id); c == nil || !needsRepairSet(c) {
		return "", nil
	}
	res, err := a.MakeRepairFiles(id, progress)
	return repairSetMade(res), err
}

// repairSetMade is what a write or burn says of the set made before it, or "".
func repairSetMade(res map[string]any) string {
	if res["made"] != true {
		return ""
	}
	msg := fmt.Sprintf("New repair files (par2) were made for %v in staging first.", res["chunk"])
	if dir, ok := res["moved_aside"].(string); ok {
		msg += " The earlier ones that did not match were kept in " + dir + "."
	}
	return msg
}

// makeRepairFiles is MakeRepairFiles for a caller that has claimed the package.
func (a *App) makeRepairFiles(c *Chunk, progress func(float64, string)) (map[string]any, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return nil, err
	}
	if c.Par2 <= 0 {
		return nil, fmt.Errorf("package %s is not recorded as built with repair files (par2); nothing was changed", c.Name)
	}
	if err := a.stagedEmptyRefusal(c); err != nil {
		return nil, err
	}
	if repairSetUnsafe(c) {
		return nil, fmt.Errorf("package %s was adopted by a version of Obelisk that did not check it, so its data may be damaged. New repair files could make that permanent, so none were made and nothing was changed. Use Verify medium on a copy first. If that shows the data is right, use Make repair files again. If not, restore the package: the repair files it came with may still repair it", c.Name)
	}
	if !a.stagedPayloadPresent(c) || c.EncHash == "" {
		return nil, fmt.Errorf("package %s has no data in staging to make repair files from; nothing was changed", c.Name)
	}
	payload, parent := payloadPathIn(c.StagedDir, c), filepath.Dir(c.StagedDir)
	// The folder written to is the package's own in staging, and not one a link leads to.
	for _, p := range []string{c.StagedDir, payload} {
		if fi, err := os.Lstat(p); err != nil {
			return nil, err
		} else if isLinkMode(fi.Mode()) {
			return nil, fmt.Errorf("%s is a link to another place, so nothing was changed. Put the package's real folder there, or build the package again", p)
		}
	}
	staged, err := holdStagedFolder(c.StagedDir)
	if err != nil {
		return nil, err
	}
	defer staged.close()
	for _, dir := range []string{c.StagedDir, parent} {
		if err := a.Store.CheckOutsideSources(dir); err != nil {
			return nil, err
		}
	}
	releaseStaging, err := a.Store.reserveOutputPaths(c.StagedDir, parent)
	if err != nil {
		return nil, err
	}
	defer releaseStaging()

	progress(0.01, "checking the staged data before making its repair files")
	h, err := hashFileHex(payload)
	if err != nil {
		return nil, fmt.Errorf("the staged data of %s could not be read: %w. Nothing was changed; try again", c.Name, err)
	}
	if err := staged.check(); err != nil { // else this is not the package's data
		return nil, err
	}
	if !strings.EqualFold(h, c.EncHash) { // the same verdict a write gives, and it may be built again
		err := fmt.Errorf("the staged data of %s does not match its record, so it is damaged and no repair files were made from it. %s", c.Name, restageStepOr(c))
		c.Status, c.Error = "FAILED", storedErrorText(err.Error())
		a.Store.UpdateChunk(c)
		return nil, err
	}
	res := map[string]any{"chunk": c.Name, "staged_dir": c.StagedDir, "made": false}
	message := fmt.Sprintf("The repair files (par2) of %s are whole, so none were made.", c.Name)
	if len(repairRecord(c.Sidecars)) == 0 || checkStagedRepairFiles(c, true) != nil {
		progress(0.01, "making the repair files of "+c.Name+" with par2")
		aside := ""
		record, err := a.makeRepairSet(c, staged, payload, cfg.Par2ExtraArgs, func() (string, error) {
			if aside == "" {
				name, err := staged.mkdirBeside(c.Name + ".old-repair-files-")
				if err != nil {
					return "", err
				}
				aside = filepath.Join(parent, name)
			}
			return filepath.Base(aside), nil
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
		res["made"] = true
		message = fmt.Sprintf("The repair files (par2) of %s were made again in staging.", c.Name)
		if aside != "" {
			res["moved_aside"] = aside
			message += " The ones that did not match were kept in " + aside + "."
		}
	}
	notes := checkStagedNotes(c)
	ready := notes == nil && (!c.Spanned || spanTapeLeft(c))
	switch {
	case ready:
		message += " The package can be written."
		if c.Status == "FAILED" { // its staging holds the recorded build again
			c.Status = "STAGED"
			a.refreshChunkStatus(c)
		}
	case c.Status == "FAILED" && c.Adopted:
		message += " The package still cannot be written: " + restageStep(c) + "."
	case c.Status == "FAILED":
		message += " The package still cannot be written. Build it again."
	case notes != nil && chunkCanBuild(c, true):
		message += " The package still cannot be written: " + notes.Error() + "."
	case notes != nil:
		message += " The package still cannot be written: " + strings.TrimSuffix(notes.Error(), "; "+restageStep(c)) +
			", and Obelisk does not build a package that is " + c.Status + " again. Put the original file back in " + c.StagedDir + " to write it."
	default:
		message += " Every tape of its set is already written."
	}
	if err := a.Store.UpdateChunkErr(c); err != nil {
		return nil, err
	}
	a.Store.Log("repair-files", message)
	progress(1.0, "done")
	res["status"], res["message"] = c.Status, message
	return res, nil
}

// stagedFolder is a package's folder in staging, held through the folder it is in for as
// long as a job moves files into and out of it. par2 can run for hours, and another folder
// or a link may be put in its place meanwhile.
type stagedFolder struct {
	root         *os.Root // the folder it is in
	self         *os.File // held so that its identity is not used again
	path, name   string
	parentID, id fileIdent
}

func holdStagedFolder(path string) (*stagedFolder, error) {
	path = filepath.Clean(path)
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	s := &stagedFolder{root: root, path: path, name: filepath.Base(path)}
	if s.self, err = root.Open(s.name); err == nil {
		if s.parentID, err = rootIdentity(root); err == nil {
			s.id, err = handleIdentity(s.self)
		}
	}
	if err != nil {
		s.close()
		return nil, fmt.Errorf("the staged folder %s cannot be used, so nothing was changed: %w", path, err)
	}
	return s, nil
}

func (s *stagedFolder) close() {
	if s.self != nil {
		s.self.Close()
	}
	s.root.Close()
}

// check is that the folder's name still leads to the folder that was held.
func (s *stagedFolder) check() error {
	fi, err := s.root.Lstat(s.name)
	if err == nil && fi.IsDir() && !isLinkMode(fi.Mode()) {
		id, idErr := ownFolderIdentity(s.path)
		parent, parentErr := ownFolderIdentity(filepath.Dir(s.path))
		if idErr == nil && parentErr == nil && id == s.id && parent == s.parentID {
			return nil
		}
	}
	return fmt.Errorf("the staged folder %s was moved or replaced during this job, so it stopped. Nothing was put into or taken out of what is there now. Put the package's own folder back, then try again", s.path)
}

// move renames an entry beside or in the folder. Both names are relative to the folder it
// is in, and one that leads out of there is refused.
func (s *stagedFolder) move(from, to string) error {
	if err := s.check(); err != nil {
		return err
	}
	return renameNewInRoot(s.root, from, to)
}

// mkdirBeside makes a new folder beside it and returns its name.
func (s *stagedFolder) mkdirBeside(prefix string) (string, error) {
	if err := s.check(); err != nil {
		return "", err
	}
	name := prefix + randomHex(8)
	return name, s.root.Mkdir(name, 0o700)
}

// makeRepairSet makes a par2 set for a payload and puts it beside the payload, which is
// in staging and known to be right. A file already there under one of the set's names, or
// another file of an earlier set, stays if it is the same and is otherwise moved to the
// folder aside names. It returns the name and hash of each file of the set.
func (a *App) makeRepairSet(c *Chunk, staged *stagedFolder, payload, extraArgs string, aside func() (string, error)) (map[string]string, error) {
	bin, err := a.tool("par2")
	if err != nil {
		return nil, err
	}
	dir, base := filepath.Dir(payload), filepath.Base(payload)
	workName, err := staged.mkdirBeside("." + c.Name + ".refill-")
	if err != nil {
		return nil, err
	}
	work := filepath.Join(filepath.Dir(dir), workName)
	made, err := madeDir(work)
	if err != nil {
		return nil, err
	}
	defer func() { _ = made.Remove() }() // this work folder, by identity
	// par2 protects only files beside the set it makes. A second name for the payload
	// costs no space; where the disk has none to give, a copy does.
	twin := filepath.Join(work, base)
	if err = os.Link(payload, twin); err != nil {
		err = copyFile(payload, twin)
	}
	sameWork := func() error {
		if id, err := ownFolderIdentity(work); err != nil || id != made.id {
			return fmt.Errorf("the work folder %s was moved or replaced during this job, so it stopped and used nothing from it. The package is unchanged; try again", work)
		}
		return nil
	}
	if err := sameWork(); err != nil {
		return nil, err
	}
	if err == nil {
		err = runPar2Create(bin, extraArgs, c.Par2, twin+".par2", twin)
	}
	if err := sameWork(); err != nil {
		return nil, err
	}
	var record map[string]string
	if err == nil {
		record, err = hashRepairSet(base, work)
	}
	if err != nil {
		return nil, fmt.Errorf("the repair files (par2) of %s could not be made: %w. Nothing was written and the package is unchanged. Free space in staging or check the par2 setting, then try again", c.Name, err)
	}
	if err := staged.check(); err != nil {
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
		if err := staged.move(filepath.Join(staged.name, n), filepath.Join(to, n)); err != nil {
			return nil, fmt.Errorf("moving the earlier repair file %s aside: %w", n, err)
		}
	}
	for _, n := range sidecarNames(record) {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			continue // the same file, left as it was
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err := staged.move(filepath.Join(workName, n), filepath.Join(staged.name, n)); err != nil {
			return nil, fmt.Errorf("putting the repair file %s in place: %w", n, err)
		}
	}
	return record, nil
}
