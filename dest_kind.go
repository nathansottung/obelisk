package main

import (
	"path/filepath"
	"strings"
)

// destFacts is what the system says about the volume a destination folder is on.
// Only volume type information is read: nothing is opened or written there.
type destFacts struct {
	LTFS      bool  // an LTFS tape mount
	Optical   bool  // a CD, DVD or Blu-ray drive
	Removable bool  // the system calls the drive removable
	Fixed     bool  // the system calls the drive fixed
	Network   bool  // a share on another machine
	Rotating  *bool // true for spinning disks, false for flash; nil when not known
}

// kindFromFacts names the volume kind a destination looks like, and why, or
// "" when it cannot be told apart (the person then chooses). The kinds are the
// stored values: HDD, SSD, FLASH, TAPE, OPTICAL.
func kindFromFacts(f destFacts) (kind, why string) {
	switch {
	case f.LTFS:
		return "TAPE", "it is an LTFS tape"
	case f.Optical:
		return "OPTICAL", "it is a disc drive"
	case f.Network:
		return "", ""
	case f.Rotating != nil && *f.Rotating:
		return "HDD", "it is a spinning disk"
	case f.Removable:
		if f.Rotating != nil {
			return "FLASH", "it is a removable drive with no moving parts"
		}
		return "FLASH", "it is a removable drive"
	case f.Rotating != nil && !*f.Rotating && f.Fixed:
		return "SSD", "it is a fixed drive with no moving parts"
	}
	return "", ""
}

// destFactsOf reads the facts for a path. A variable so tests can stand in.
var destFactsOf = readDestFacts

// DestinationKind says which volume kind a destination folder looks like.
func DestinationKind(path string) (kind, why string) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return "", ""
	}
	return kindFromFacts(destFactsOf(path))
}
