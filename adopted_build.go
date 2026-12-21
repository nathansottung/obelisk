package main

import (
	"archive/tar"
	"bytes"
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
	}
	return fmt.Errorf("package %s was adopted from a medium, so there are no source files to build it from. Nothing was changed. To get it back into staging: %s", c.Name, restageStep(c))
}

// ---- the empty package an earlier version built ------------------------------------------

// An earlier version could build an adopted package. The build wrote a tar of one member,
// the BagIt file list, with no bytes in it (about 1.5 KB), and replaced the package's
// staging and its recorded hash with that. It could then be written to a medium as a copy.

type emptyVerdict int

const (
	notEmptyBuild emptyVerdict = iota
	isEmptyBuild
	cannotTellBuild
)

// emptyBuildMax is the size from which a payload is not that package, whatever it holds.
const emptyBuildMax = 64 << 10

// isEmptyTar is whether b is exactly the empty build: a tar of one member, the file list,
// of no bytes, with its end blocks.
func isEmptyTar(b []byte) bool {
	if len(b) < 1536 || len(bytes.TrimLeft(b[len(b)-1024:], "\x00")) != 0 {
		return false
	}
	tr := tar.NewReader(bytes.NewReader(b))
	h, err := tr.Next()
	if err != nil || h.Name != bagPayloadManifestName || h.Typeflag != tar.TypeReg || h.Size != 0 {
		return false
	}
	_, err = tr.Next()
	return errors.Is(err, io.EOF)
}

// emptyBuild says whether a payload is the empty build: yes, no, or cannot tell (it cannot
// be read, or decrypted). A payload of 64 KB or more is not, and is not read.
func (a *App) emptyBuild(payload, keyRef string, encrypted bool) (emptyVerdict, string) {
	st, err := os.Stat(payload)
	if err != nil {
		return cannotTellBuild, err.Error()
	}
	if st.Size() >= emptyBuildMax {
		return notEmptyBuild, ""
	}
	b, err := os.ReadFile(payload)
	if err != nil {
		return cannotTellBuild, err.Error()
	}
	if encrypted {
		if keyRef == "" {
			return cannotTellBuild, "no key is on record for it"
		}
		gpgBin, err := a.tool("gpg")
		if err != nil {
			return cannotTellBuild, err.Error()
		}
		pass, err := a.Passphrase(keyRef)
		if err != nil {
			return cannotTellBuild, "no key: " + err.Error()
		}
		if b, err = gpgDecryptToMem(gpgBin, pass, payload); err != nil {
			return cannotTellBuild, err.Error()
		}
	}
	if isEmptyTar(b) {
		return isEmptyBuild, ""
	}
	return notEmptyBuild, ""
}

// stagedEmptyRefusal is the write gate for an adopted package: its staged payload must not
// be the empty build. It changes nothing. A payload that cannot be read does not block here.
func (a *App) stagedEmptyRefusal(c *Chunk) error {
	if !c.Adopted || c.Mirror || !a.stagedPayloadPresent(c) {
		return nil
	}
	if v, _ := a.emptyBuild(payloadPathIn(c.StagedDir, c), c.KeyRef, c.Encrypted); v != isEmptyBuild {
		return nil
	}
	next := "No copy of it is on record as verified. Do not write over its medium."
	if c.VerifiedCopyCount() > 0 {
		next = "Use Refill staging from a copy that is verified; it checks that the copy holds files first."
	}
	return fmt.Errorf("package %s was adopted from a medium and its staged payload holds no files; an earlier version replaced them. Nothing was written. %s", c.Name, next)
}

// emptyCopyError is a refill refused because the copy it would read is the empty build.
type emptyCopyError struct{ label, path string }

func (e *emptyCopyError) Error() string {
	return fmt.Sprintf("the copy on %s holds an empty package: an earlier version replaced its data", e.label)
}

// copyOutcome is what a refill found at one copy.
type copyOutcome struct {
	label, path, why string
	empty            bool
}

// noDataError is the refusal when no copy could be refilled from. Only when every copy on
// record was read and found empty does it say the data is on none of them.
func (a *App) noDataError(c *Chunk, tried []copyOutcome) error {
	var parts []string
	read := map[string]bool{}
	allEmpty := true
	for _, o := range tried {
		parts = append(parts, fmt.Sprintf("%s (%s): %s", o.label, o.path, o.why))
		read[normPath(o.path)] = true
		allEmpty = allEmpty && o.empty
	}
	var other, before []string
	for _, cp := range c.Copies {
		name := a.volumeLabel(cp.VolumeID)
		switch {
		case cp.Superseded && !read[normPath(cp.Path)] && cp.Path != "":
			before = append(before, name+" ("+cp.Path+")")
		case !cp.Superseded && !read[normPath(cp.Path)]:
			other = append(other, name+" ("+cp.Path+")")
		}
	}
	msg := fmt.Sprintf("staging of %s was not changed. Copies tried: %s.", c.Name, strings.Join(parts, "; "))
	switch {
	case allEmpty && len(other) == 0:
		msg += " Every copy on record was read and holds an empty package: the data of this package is not on any of them. Do not write over them."
	case allEmpty:
		msg += " Not read, because they are not on record as verified: " + strings.Join(other, ", ") + ". Verify them first."
	default:
		msg += " The data may still be on a copy that could not be read: connect it and refill again."
	}
	if len(before) > 0 {
		msg += " An earlier copy, replaced in place, was kept at " + strings.Join(before, ", ") + ": check it first."
	}
	return errors.New(msg)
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

// isEmptyAdoptedCopy is whether a copy of an adopted package that checked out against its
// own hash is the empty build: such a copy is never credited.
func (a *App) isEmptyAdoptedCopy(c *Chunk, payload, keyRef string) bool {
	if !c.Adopted || c.Mirror {
		return false
	}
	v, _ := a.emptyBuild(payload, keyRef, c.Encrypted)
	return v == isEmptyBuild
}
