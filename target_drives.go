package main

import (
	"fmt"
	"strings"
)

// TargetDrive is a plugged-in drive offered as a planning target. Listing one reads
// volume information only (label, file system, capacity, free space); nothing is
// opened on it and nothing is written.
type TargetDrive struct {
	Path      string `json:"path"`
	Label     string `json:"label,omitempty"`
	FS        string `json:"fs,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
	// FreeBytes is -1 when the free space could not be read.
	FreeBytes int64 `json:"free_bytes"`
	// System marks the drive the operating system runs from.
	System bool `json:"system,omitempty"`
	// TargetBytes is the package size planning would use for this drive: what
	// fits in its free space after the margin, and under the file-size limit of
	// its file system. 0 when none fits (Reason says why).
	TargetBytes int64  `json:"target_bytes"`
	Reason      string `json:"reason,omitempty"`
}

// planFATMaxFile is the largest file FAT32 can hold (4 GiB minus one byte). A
// package's payload is one file, so on FAT32 it must stay under this.
const planFATMaxFile = 1<<32 - 1

// planFATHeadroom keeps a FAT32 payload clear of the limit: encryption adds a
// little to the tar.
const planFATHeadroom = 64 << 20

// planReserveMin is the smallest margin kept free on a drive for the repair
// files' index and the small files written beside a package.
const planReserveMin = 64 << 20

func fsIsFAT32(fs string) bool {
	switch strings.ToLower(fs) {
	case "fat32", "fat", "vfat", "msdos", "fat16":
		return true
	}
	return false
}

// driveTargetBytes is the package size (payload plus its par2 set) to plan for a
// drive with free bytes of room. It keeps a margin of 2 percent, at least 64 MiB,
// for the files beside the package, and on FAT32 keeps the payload file under
// 4 GiB. It never guesses: unreadable free space is an error.
func driveTargetBytes(free int64, fs string, par2 int) (int64, error) {
	if free < 0 {
		return 0, fmt.Errorf("the free space of this drive could not be read")
	}
	reserve := free / 50
	if reserve < planReserveMin {
		reserve = planReserveMin
	}
	target := free - reserve
	if target < 16<<20 {
		return 0, fmt.Errorf("this drive has too little free space left for a package")
	}
	if fsIsFAT32(fs) {
		// Plan sizes the payload as target / (1+par2%) * 0.985.
		maxPayload := float64(planFATMaxFile - planFATHeadroom)
		if cap := int64(maxPayload * (1 + float64(par2)/100) / 0.985); cap < target {
			target = cap
		}
	}
	return target, nil
}

// targetDriveList lists the drives to offer. A variable so tests can stand in
// for the machine's drives.
var targetDriveList = listTargetDrives

func listTargetDrives() []TargetDrive {
	mounts := enumerateMounts()
	out := make([]TargetDrive, 0, len(mounts))
	for _, m := range mounts {
		d := TargetDrive{Path: m.Path, Label: m.Label, SizeBytes: m.SizeBytes, FreeBytes: -1,
			FS: volumeFSName(m.Path), System: isSystemVolume(m.Path)}
		if free, err := diskFree(m.Path); err == nil {
			d.FreeBytes = free
		}
		out = append(out, d)
	}
	return out
}

// PlugInDrives returns the plugged-in drives with the package size each would get
// for the given par2 percentage.
func PlugInDrives(par2 int) []TargetDrive {
	ds := targetDriveList()
	for i := range ds {
		t, err := driveTargetBytes(ds[i].FreeBytes, ds[i].FS, par2)
		if err != nil {
			ds[i].Reason = err.Error()
			continue
		}
		ds[i].TargetBytes = t
	}
	return ds
}

// targetDriveByPath finds a listed drive by the path the list gave out.
func targetDriveByPath(path string, par2 int) (TargetDrive, bool) {
	for _, d := range PlugInDrives(par2) {
		if d.Path == path {
			return d, true
		}
	}
	return TargetDrive{}, false
}
