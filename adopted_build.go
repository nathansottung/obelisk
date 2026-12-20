package main

import "fmt"

// An adopted package came from a medium: the catalog has no source files to make it
// from, so a build of it could only make a package with nothing in it, and write that
// over the real data. Its way out of damaged or missing staging is a refill from a
// verified copy.

// emptiedAdoption is an adopted package an earlier version built anyway. Adoption never
// records a build's own attestation (BuildVerified), and every build does, so an adopted
// package that has one was rebuilt: its staging holds that empty build, not its data.
func emptiedAdoption(c *Chunk) bool {
	return c.Adopted && !c.Mirror && c.BuildVerified != nil
}

// restageStep is what to do when the staged data of c cannot be written: the step that
// goes at the end of a message.
func restageStep(c *Chunk) string {
	if !c.Adopted {
		return "rebuild the package"
	}
	if c.VerifiedCopyCount() == 0 {
		return "no copy of it is on record as verified, so there is nothing to refill staging from; Verify the medium it was adopted from first, and do not write over that medium"
	}
	return "use Refill staging from a copy that is verified, then write it again"
}

// adoptedBuildRefusal is the reason a build of c is refused, or nil when c is not adopted.
func adoptedBuildRefusal(c *Chunk) error {
	if !c.Adopted {
		return nil
	}
	if emptiedAdoption(c) {
		return fmt.Errorf("package %s was adopted from a medium and an earlier version built it again, which left staging with no files in it. Nothing was changed. %s", c.Name, emptiedStep(c))
	}
	return fmt.Errorf("package %s was adopted from a medium, so there are no source files to build it from. Nothing was changed. To get it back into staging, %s", c.Name, restageStep(c))
}

func emptiedStep(c *Chunk) string {
	if c.VerifiedCopyCount() == 0 {
		return "No copy of it is on record as verified, so there is nothing to refill staging from. Verify the medium it was adopted from first, and do not write over that medium."
	}
	return "Use Refill staging from a copy that is verified, then write it."
}

// restageStepOr is the advice after a package's staged data was found damaged and no
// repair files were made.
func restageStepOr(c *Chunk) string {
	if c.Adopted {
		s := restageStep(c)
		return string(s[0]-'a'+'A') + s[1:] + "."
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
