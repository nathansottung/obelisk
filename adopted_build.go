package main

import (
	"archive/tar"
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// An adopted package came from a medium: the catalog has no source files to make it
// from, so a build of it could only make a package with nothing in it, and write that
// over the real data. Its way out of damaged or missing staging is a refill from a
// verified copy.

// oldVersionReplay is for tests only: it makes the checks below behave as the versions
// before them did, so a test can make the empty package those versions made.
var oldVersionReplay bool

// emptiedAdoption marks an adopted package an earlier version built anyway. Adoption
// never records a build's own attestation (BuildVerified) and every build does. The mark
// only says the package may be empty: what its payload holds decides (payloadContent).
func emptiedAdoption(c *Chunk) bool {
	return !oldVersionReplay && c.Adopted && !c.Mirror && c.BuildVerified != nil
}

// restageStep is what to do when the staged data of c cannot be written: the step that
// goes at the end of a message.
func restageStep(c *Chunk) string {
	switch {
	case !c.Adopted:
		return "rebuild the package"
	case c.Mirror:
		return "its files are on its medium; Obelisk does not build or refill a mirror"
	case c.VerifiedCopyCount() > 0:
		return "use Refill staging from a copy that is verified, then write it again"
	}
	for _, cp := range c.Copies {
		if !cp.Superseded && cp.VerifyOK != nil && !*cp.VerifyOK {
			return "no copy of it is on record as verified. If its medium is damaged, use Restore to a folder, then back those files up as a new package. Do not write over that medium"
		}
	}
	return "no copy of it is on record as verified, so there is nothing to refill staging from. Verify the medium it was adopted from first, and do not write over that medium"
}

// adoptedBuildRefusal is the reason a build of c is refused, or nil when c is not adopted.
func adoptedBuildRefusal(c *Chunk) error {
	switch {
	case !c.Adopted:
		return nil
	case c.Mirror:
		return fmt.Errorf("package %s is a mirror of a folder, kept on its medium. Obelisk does not build it. Nothing was changed", c.Name)
	case emptiedAdoption(c):
		return fmt.Errorf("package %s was adopted from a medium, and an earlier version built it again, which may have left staging with no files in it. Nothing was changed. %s", c.Name, emptiedStep(c))
	}
	return fmt.Errorf("package %s was adopted from a medium, so there are no source files to build it from. Nothing was changed. To get it back into staging: %s", c.Name, restageStep(c))
}

// emptiedStep is what to do about a package that may be empty.
func emptiedStep(c *Chunk) string {
	if c.VerifiedCopyCount() > 0 {
		return "Use Refill staging from a copy that is verified; it checks that the copy holds files first."
	}
	return "No copy of it is on record as verified. Do not write over its medium."
}

// ---- what a payload holds --------------------------------------------------------------

type payloadState int

const (
	payloadHasFiles payloadState = iota
	payloadEmpty
	payloadUnknown
)

// tarHasFiles reads a tar only until its first member that is not Obelisk's own file
// list (the BagIt manifest every build starts with) or a folder.
func tarHasFiles(r io.Reader) (payloadState, string) {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return payloadEmpty, ""
		}
		if err != nil {
			return payloadUnknown, err.Error()
		}
		if h.Name != bagPayloadManifestName && h.Typeflag != tar.TypeDir {
			return payloadHasFiles, ""
		}
	}
}

// payloadContent says whether a payload holds any file: yes, no, or cannot tell. An
// encrypted one goes through gpg as a restore does, and is read only as far as needed.
func (a *App) payloadContent(payload, keyRef string, encrypted bool) (payloadState, string) {
	if !encrypted {
		f, err := os.Open(payload)
		if err != nil {
			return payloadUnknown, err.Error()
		}
		defer f.Close()
		return tarHasFiles(bufio.NewReaderSize(f, 1<<20))
	}
	if keyRef == "" {
		return payloadUnknown, "no key is on record for it"
	}
	gpgBin, err := a.tool("gpg")
	if err != nil {
		return payloadUnknown, err.Error()
	}
	pass, err := a.Passphrase(keyRef)
	if err != nil {
		return payloadUnknown, "its key is not available: " + err.Error()
	}
	gs, err := newGpgSession(gpgBin)
	if err != nil {
		return payloadUnknown, err.Error()
	}
	defer gs.close()
	gpg := helperCommand(gpgBin, gs.decryptArgs(payload)...)
	gpg.Stdin = strings.NewReader(pass)
	var gpgErr strings.Builder
	gpg.Stderr = &gpgErr
	pipe, err := gpg.StdoutPipe()
	if err != nil {
		return payloadUnknown, err.Error()
	}
	if err := gpg.Start(); err != nil {
		return payloadUnknown, err.Error()
	}
	st, why := tarHasFiles(bufio.NewReaderSize(pipe, 1<<20))
	if st == payloadHasFiles {
		_ = gpg.Process.Kill()
	}
	_, _ = io.Copy(io.Discard, pipe)
	gerr := gpg.Wait()
	if st == payloadHasFiles {
		return st, ""
	}
	// A wrong key gives an empty stream, which reads as an empty tar.
	if gerr != nil {
		return payloadUnknown, "gpg could not decrypt it: " + tail(strings.TrimSpace(gpgErr.String()), 200)
	}
	return st, why
}

// settleEmptied is the write gate for a package marked as possibly emptied: its staged
// payload decides. With files it was refilled properly, so the mark goes; empty or
// unreadable, it is refused.
func (a *App) settleEmptied(c *Chunk) error {
	if !emptiedAdoption(c) {
		return nil
	}
	if !a.stagedPayloadPresent(c) {
		return adoptedBuildRefusal(c)
	}
	st, why := a.payloadContent(payloadPathIn(c.StagedDir, c), c.KeyRef, c.Encrypted)
	switch st {
	case payloadHasFiles:
		c.BuildVerified, c.BuildTimings = nil, nil
		return a.Store.UpdateChunkErr(c)
	case payloadEmpty:
		return fmt.Errorf("package %s was adopted from a medium and its staged payload holds no files; an earlier version replaced them. Nothing was written. %s", c.Name, a.emptiedNext(c))
	}
	return fmt.Errorf("package %s may have been emptied by an earlier version, and Obelisk cannot tell what its staged payload holds (%s). Nothing was written. %s", c.Name, why, a.emptiedNext(c))
}

// emptiedNext is what to do about a package whose staging is empty, honest about
// whether any copy is left to refill from.
func (a *App) emptiedNext(c *Chunk) string {
	if c.VerifiedCopyCount() > 0 {
		return "Use Refill staging from a copy that is verified; it checks that the copy holds files first."
	}
	return a.noRealCopy(c)
}

// noRealCopy says that no copy of c holds its files, and names an earlier copy if one
// was kept.
func (a *App) noRealCopy(c *Chunk) string {
	vols := map[int]string{}
	for _, v := range a.Store.Volumes() {
		vols[v.ID] = v.Label
	}
	var now, before []string
	for _, cp := range c.Copies {
		name := nonEmpty(vols[cp.VolumeID], fmt.Sprintf("volume %d", cp.VolumeID))
		if cp.Superseded {
			before = append(before, name)
		} else {
			now = append(now, name)
		}
	}
	s := "The data of this package on " + nonEmpty(strings.Join(now, ", "), "its medium") + " may have been replaced by an empty package, and no copy that holds its files is on record. Do not refill from it or write over it."
	if len(before) > 0 {
		s += " An earlier copy on " + strings.Join(before, ", ") + " was kept: check it first."
	}
	return s
}

// emptyCopyError is a refill refused because the copy it would read holds no files.
type emptyCopyError struct {
	volume int
	label  string
}

func (e *emptyCopyError) Error() string {
	return fmt.Sprintf("the copy on %s holds an empty package: an earlier version replaced its data", e.label)
}

// noteEmptyCopy stops a copy seen to be empty from counting as a verified copy.
func (a *App) noteEmptyCopy(id, volumeID int) {
	c := a.Store.Chunk(id)
	if c == nil {
		return
	}
	a.Store.MarkCopyEmpty(c, volumeID)
	a.refreshChunkStatus(c)
	a.Store.UpdateChunk(c)
}

// restageStepOr is the advice after a package's staged data was found damaged and no
// repair files were made.
func restageStepOr(c *Chunk) string {
	if c.Adopted {
		s := restageStep(c)
		return strings.ToUpper(s[:1]) + s[1:] + "."
	}
	return "Build the package again, or use Refill staging on a verified copy"
}

// restageInstead is the advice when the copy a refill would read cannot be used.
func restageInstead(c *Chunk) string {
	if c.Adopted {
		return "refill staging from a copy that carries the private file list instead"
	}
	return "rebuild the package instead"
}
