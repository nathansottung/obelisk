package main

import (
	"fmt"
	"os"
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

func nonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}

// tarCost is what a file takes inside a tar: its header block, its data padded to
// 512 bytes, and an extended header when the name is too long for the plain one.
func tarCost(size int64, name string) int64 {
	c := int64(512) + (size+511)/512*512
	if len(name) > 100 || nonASCII(name) {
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

// probeFlight is a probe of one drive that is still running. Later callers for the
// same drive wait on it instead of starting another, so a disk that is slow to
// answer is asked once.
type probeFlight struct {
	started time.Time
	done    chan struct{}
	d       TargetDrive
	ok      bool
}

// probeStale is how long a probe may run before one new probe is allowed for its drive.
var probeStale = 5 * time.Minute

var (
	probeMu      sync.Mutex
	probeFlights = map[string]*probeFlight{}
)

func probeWithin(root string) (TargetDrive, bool) {
	probeMu.Lock()
	f := probeFlights[root]
	if f == nil || time.Since(f.started) > probeStale {
		f = &probeFlight{started: time.Now(), done: make(chan struct{})}
		probeFlights[root] = f
		probe := targetDriveProbe // read here: the probe may outlive whoever started it
		go func(f *probeFlight) {
			f.d, f.ok = probe(root)
			probeMu.Lock()
			if probeFlights[root] == f {
				delete(probeFlights, root)
			}
			probeMu.Unlock()
			close(f.done)
		}(f)
	}
	probeMu.Unlock()
	select {
	case <-f.done:
		return f.d, f.ok
	case <-time.After(targetDriveTimeout):
		return TargetDrive{Path: root, Label: root, FreeBytes: -1, Reason: "this drive did not answer in time"}, true
	}
}

// finishDrive adds what planning decides about a probed drive.
func finishDrive(d TargetDrive, par2 int, sources, roots []string) TargetDrive {
	for _, s := range sources {
		if underPath(s, d.Path) && !longerRootHolds(s, d.Path, roots) {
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

// longerRootHolds reports whether another drive root, longer than root, also
// contains p: a source belongs to the longest mount that contains it.
func longerRootHolds(p, root string, roots []string) bool {
	for _, r := range roots {
		if len(normPath(r)) > len(normPath(root)) && underPath(p, r) {
			return true
		}
	}
	return false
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
				d = finishDrive(d, par2, sources, roots)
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
			return finishDrive(d, par2, sources, targetDriveRoots()), true
		}
	}
	return TargetDrive{}, false
}

// mountEntry is one line of the mount table.
type mountEntry struct{ Source, Path, FS, Opts string }

func parseMounts(text string) []mountEntry {
	var out []mountEntry
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		e := mountEntry{Source: f[0], Path: filepath.ToSlash(strings.ReplaceAll(f[1], `\040`, " ")), FS: f[2]}
		if len(f) > 3 {
			e.Opts = f[3]
		}
		out = append(out, e)
	}
	return out
}

// mountOnSystemDevice reports whether the mount at path is on the same device as /:
// every mount on that device (a btrfs subvolume, say) belongs to the system.
func mountOnSystemDevice(text, path string) bool {
	var root, dev string
	for _, e := range parseMounts(text) {
		if e.Path == "/" {
			root = e.Source
		}
		if e.Path == path {
			dev = e.Source
		}
	}
	return root != "" && root == dev
}

// parseMountRoots reads the mount table (/proc/self/mounts format) and returns the
// mount points that are real drives: a block device mounted read-write somewhere a
// person would plug a drive in, each device once (a btrfs device with several
// subvolumes is one drive). Plain folders, network and memory file systems, read-only
// mounts, and snap, boot and container-runtime mounts are left out. ZFS datasets have
// no device path and are not listed.
func parseMountRoots(text string, isDir func(string) bool) []string {
	var out []string
	devs := map[string]bool{}
	for _, e := range parseMounts(text) {
		if !strings.HasPrefix(e.Source, "/dev/") || devs[e.Source] {
			continue
		}
		switch e.FS {
		case "squashfs", "overlay", "tmpfs", "devtmpfs":
			continue
		}
		ro := false
		for _, o := range strings.Split(e.Opts, ",") {
			ro = ro || o == "ro"
		}
		mp := e.Path
		if ro || mp == "/boot" || strings.HasPrefix(mp, "/boot/") || strings.HasPrefix(mp, "/snap/") ||
			strings.HasPrefix(mp, "/var/lib/") || strings.HasPrefix(mp, "/efi") {
			continue
		}
		if !isDir(mp) { // a file mounted over (resolv.conf) does not use the device up
			continue
		}
		devs[e.Source] = true
		out = append(out, mp)
	}
	return out
}

// drivesHidden reports whether Obelisk runs in a container, where the host's drives
// are not visible. A variable so tests can stand in.
var drivesHidden = detectContainer

// containerFacts is what the system says about where Obelisk runs.
type containerFacts struct {
	DockerEnvFile, ContainerEnvFile bool
	Cgroup                          string // /proc/1/cgroup
	EnvContainer, K8sHost           string // $container, $KUBERNETES_SERVICE_HOST
	Mounts                          string // the mount table
}

func detectContainer() bool {
	_, d := os.Stat("/.dockerenv")
	_, p := os.Stat("/run/.containerenv")
	cg, _ := os.ReadFile("/proc/1/cgroup")
	mt, _ := os.ReadFile("/proc/self/mounts")
	return containerFromFacts(containerFacts{DockerEnvFile: d == nil, ContainerEnvFile: p == nil, Cgroup: string(cg),
		EnvContainer: os.Getenv("container"), K8sHost: os.Getenv("KUBERNETES_SERVICE_HOST"), Mounts: string(mt)})
}

func containerFromFacts(f containerFacts) bool {
	if f.DockerEnvFile || f.ContainerEnvFile || f.EnvContainer != "" || f.K8sHost != "" {
		return true
	}
	for _, k := range []string{"/docker/", "/kubepods", "/containerd", "/libpod-"} {
		if strings.Contains(f.Cgroup, k) {
			return true
		}
	}
	for _, e := range parseMounts(f.Mounts) { // an overlay file system at / is a container's
		if e.Path == "/" && e.FS == "overlay" {
			return true
		}
	}
	return false
}

const containerDriveNote = "Obelisk runs in a container and cannot see plugged-in drives. Use Custom size."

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
