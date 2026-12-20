package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TargetDrive is a plugged-in drive offered as a planning target. Listing one reads
// volume information only (label, file system, capacity, free space); nothing is
// opened and nothing is written on it.
type TargetDrive struct {
	Path      string `json:"path"`
	Label     string `json:"label,omitempty"`
	FS        string `json:"fs,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
	// FreeBytes is -1 when the free space could not be read.
	FreeBytes int64 `json:"free_bytes"`
	// System marks the drive the operating system runs from.
	System bool `json:"system,omitempty"`
	// Removable marks a drive the system calls removable (a stick, a card).
	Removable bool `json:"removable,omitempty"`
	// HoldsSource marks a drive that holds one of the archive's source folders.
	HoldsSource bool `json:"holds_source,omitempty"`
	// TargetBytes is the package size planning would use for this drive: what
	// fits in its free space after the margin, and under the file-size limit of
	// its file system. 0 when none fits (Reason says why).
	TargetBytes int64  `json:"target_bytes"`
	Reason      string `json:"reason,omitempty"`
}

// planFATMaxFile is the largest file FAT32 can hold (4 GiB minus one byte). A
// package's payload is one file, and a spanned segment is one file too.
const planFATMaxFile = 1<<32 - 1

// planFATHeadroom keeps a FAT32 file clear of the limit: encryption adds a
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
// for the files beside the package, and on FAT32 keeps both the payload and a
// spanned segment under the 4 GiB file limit. It never guesses: unreadable free
// space is an error.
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
		maxFile := float64(planFATMaxFile - planFATHeadroom)
		// Plan sizes the payload as target / (1+par2%) * 0.985.
		byPayload := int64(maxFile * (1 + float64(par2)/100) / 0.985)
		// A file over that is cut into segments of segmentBytes(target) (0.98 of it).
		bySegment := int64(maxFile / 0.98)
		if c := min(byPayload, bySegment); c < target {
			target = c
		}
	}
	return target, nil
}

// tarCost is what a file takes inside a tar: its header block, its data padded to
// 512 bytes, and an extended header when the name is too long for the plain one.
func tarCost(size int64, name string) int64 {
	c := int64(512) + (size+511)/512*512
	if len(name) > 100 {
		c += 1024
	}
	return c
}

// targetDriveRoots lists the drive roots worth probing. It is cheap: it never
// touches a drive. A variable so tests can stand in for the machine's drives.
var targetDriveRoots = listTargetRoots

// targetDriveProbe reads one drive's volume information. It can block on a dead
// disk; callers go through probeWithin. ok is false for a drive that is not ready.
var targetDriveProbe = probeTargetDrive

// targetDriveTimeout is how long one drive may take to answer.
var targetDriveTimeout = 4 * time.Second

func probeWithin(root string) (TargetDrive, bool) {
	type answer struct {
		d  TargetDrive
		ok bool
	}
	ch := make(chan answer, 1)
	go func() {
		d, ok := targetDriveProbe(root)
		ch <- answer{d, ok}
	}()
	select {
	case a := <-ch:
		return a.d, a.ok
	case <-time.After(targetDriveTimeout):
		return TargetDrive{Path: root, Label: root, FreeBytes: -1, Reason: "this drive did not answer in time"}, true
	}
}

// finishDrive adds what planning decides about a probed drive.
func finishDrive(d TargetDrive, par2 int, sources []string) TargetDrive {
	for _, s := range sources {
		if underPath(s, d.Path) {
			d.HoldsSource = true
		}
	}
	if d.Reason != "" {
		return d
	}
	t, err := driveTargetBytes(d.FreeBytes, d.FS, par2)
	if err != nil {
		d.Reason = err.Error()
		return d
	}
	d.TargetBytes = t
	return d
}

// underPath reports whether p is root or inside it.
func underPath(p, root string) bool {
	p, root = normPath(p), normPath(root)
	if root == "" {
		return false
	}
	root = strings.TrimSuffix(root, "/")
	return p == root || strings.HasPrefix(p, root+"/")
}

// PlugInDrives lists the plugged-in drives, each probed on its own with a time
// limit, with the package size each would get for par2 percent. sources are the
// archive's source folders.
func PlugInDrives(par2 int, sources []string) []TargetDrive {
	roots := targetDriveRoots()
	got := make([]*TargetDrive, len(roots))
	var wg sync.WaitGroup
	for i, r := range roots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if d, ok := probeWithin(r); ok {
				d = finishDrive(d, par2, sources)
				got[i] = &d
			}
		}()
	}
	wg.Wait()
	out := make([]TargetDrive, 0, len(roots))
	for _, d := range got {
		if d != nil {
			out = append(out, *d)
		}
	}
	return out
}

// targetDriveByPath reads only the drive at path, and only if it is one of the
// listed roots.
func targetDriveByPath(path string, par2 int, sources []string) (TargetDrive, bool) {
	for _, r := range targetDriveRoots() {
		if r == path {
			d, ok := probeWithin(r)
			if !ok {
				return TargetDrive{}, false
			}
			return finishDrive(d, par2, sources), true
		}
	}
	return TargetDrive{}, false
}

// parseMountRoots reads the mount table (/proc/self/mounts format) and returns
// the mount points that are real drives: a block device mounted somewhere a person
// would plug a drive in. Plain folders, network and memory file systems, snap and
// boot mounts are left out.
func parseMountRoots(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || !strings.HasPrefix(f[0], "/dev/") {
			continue
		}
		mp := strings.ReplaceAll(f[1], `\040`, " ")
		switch f[2] {
		case "squashfs", "overlay", "tmpfs", "devtmpfs":
			continue
		}
		if mp == "/boot" || strings.HasPrefix(mp, "/boot/") || strings.HasPrefix(mp, "/snap/") ||
			strings.HasPrefix(mp, "/var/lib/") || strings.HasPrefix(mp, "/efi") {
			continue
		}
		if seen[mp] {
			continue
		}
		seen[mp] = true
		out = append(out, filepath.ToSlash(mp))
	}
	return out
}

// sourceFolders are the folders an archive was scanned from.
func (a *App) sourceFolders(collectionID int) []string {
	var out []string
	if collectionID > 0 {
		for _, f := range a.Store.FoldersOf(collectionID) {
			out = append(out, f.Path)
		}
	}
	return out
}
