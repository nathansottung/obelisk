package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

// A write's RAM buffer never takes more than this share of the memory that is
// free when the write starts, whatever the setting or the request says.
const bufferFreeShare = 0.5

// gib is the one unit used for buffers: the setting and the field are in GB, the
// ring is sized in 1<<30 bytes, and the cap is worked out in the same unit.
const gib = int64(1) << 30

// bufferUnknownBytes is the buffer used on a machine whose free memory cannot be read.
const bufferUnknownBytes = gib

// memoryNow reads the machine's memory. A variable so tests can stand in for it.
var memoryNow = SystemMemory

// cgroupRead reads a cgroup file; ok is false when there is none. A variable so
// tests can inject files.
var cgroupRead = func(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
}

// cgroupAvailable is what a memory limit on this process (a container, a systemd
// unit) leaves: the limit less current use, from cgroup v2 (memory.max and
// memory.current) or v1 (memory.limit_in_bytes and memory.usage_in_bytes). ok is
// false when there is no limit.
func cgroupAvailable() (int64, bool) {
	self, _ := cgroupRead("/proc/self/cgroup")
	v2dir, v1dir := "", ""
	for _, line := range strings.Split(self, "\n") {
		f := strings.SplitN(line, ":", 3)
		if len(f) != 3 {
			continue
		}
		switch {
		case f[0] == "0" && f[1] == "":
			v2dir = f[2]
		case strings.Contains(","+f[1]+",", ",memory,"):
			v1dir = f[2]
		}
	}
	read := func(dirs []string, file string) (int64, bool) {
		for _, d := range dirs {
			if v, ok := cgroupRead(d + file); ok {
				if v == "max" {
					return 0, false
				}
				if n, err := strconv.ParseInt(v, 10, 64); err == nil {
					return n, true
				}
			}
		}
		return 0, false
	}
	pick := func(base, sub string) []string {
		if sub == "" || sub == "/" {
			return []string{base + "/"}
		}
		return []string{base + sub + "/", base + "/"}
	}
	// Page cache the kernel can drop is counted in "current" but is not really used.
	inactive := func(dirs []string, keys ...string) int64 {
		for _, k := range keys { // in order of preference, wherever each stands in the file
			for _, d := range dirs {
				txt, ok := cgroupRead(d + "memory.stat")
				if !ok {
					continue
				}
				for _, line := range strings.Split(txt, "\n") {
					if f := strings.Fields(line); len(f) == 2 && f[0] == k {
						n, _ := strconv.ParseInt(f[1], 10, 64)
						return n
					}
				}
			}
		}
		return 0
	}
	best, found := int64(0), false
	consider := func(limit, use int64) {
		if limit <= 0 || limit >= 1<<60 { // v1 reports "no limit" as a huge number
			return
		}
		if left := max(limit-use, 0); !found || left < best {
			best, found = left, true
		}
	}
	d2 := pick("/sys/fs/cgroup", v2dir)
	if limit, ok := read(d2, "memory.max"); ok {
		use, _ := read(d2, "memory.current")
		consider(limit, use-inactive(d2, "inactive_file"))
	}
	d1 := pick("/sys/fs/cgroup/memory", v1dir)
	if limit, ok := read(d1, "memory.limit_in_bytes"); ok {
		use, _ := read(d1, "memory.usage_in_bytes")
		consider(limit, use-inactive(d1, "total_inactive_file", "inactive_file"))
	}
	return best, found
}

// availableMemory is the memory a new buffer could use: the smaller of what the
// machine has free and what a cgroup limit leaves. ok is false when the machine's
// free memory cannot be read.
func availableMemory() (int64, bool) {
	avail := memoryNow().AvailableBytes
	if avail <= 0 {
		return 0, false
	}
	if left, ok := cgroupAvailable(); ok && left < avail {
		avail = left
	}
	return avail, true
}

// ringBlocks is how many blocks a ring of bufferGB holds; never fewer than two.
func ringBlocks(bufferGB float64, blockMB int) int {
	block := int64(blockMB) << 20
	if block <= 0 {
		return 2
	}
	return max(int(bufferGB*float64(gib)/float64(block)), 2)
}

// ringBytes is the memory a ring of bufferGB really holds.
func ringBytes(bufferGB float64, blockMB int) int64 {
	return int64(ringBlocks(bufferGB, blockMB)) * (int64(blockMB) << 20)
}

var (
	bufferMu       sync.Mutex
	bufferReserved int64 // bytes held by writes running now
)

func sizeWords(b int64) string {
	if b < gib {
		return fmt.Sprintf("%d MB", (b+(1<<19))>>20)
	}
	return fmt.Sprintf("%.1f GB", float64(b)/float64(gib))
}

// bufferIdle is the memory that was free when no write held a buffer. Writes that
// run together share it: each takes a share of what is left of it, whether or not the
// buffers already taken have been filled (which would only show later as less free
// memory). Read again whenever nothing is reserved.
var bufferIdle int64

// bufferNow is the free memory now and whether it could be read. With only the
// total known (macOS) half of it stands in for free memory; with nothing known, 2 GiB,
// so the share is the small safe value.
func bufferNow() (now int64, known bool) {
	if avail, ok := availableMemory(); ok {
		return avail, true
	}
	if total := memoryNow().TotalBytes; total > 0 {
		return total / 2, false
	}
	return 2 * bufferUnknownBytes, false
}

// bufferRoom is what a write starting now may take, from the idle figure. Callers hold bufferMu.
func bufferRoom() (room int64, known bool) {
	now, known := bufferNow()
	if bufferReserved == 0 {
		bufferIdle = now
	}
	return int64(bufferFreeShare * float64(min(now, bufferIdle-bufferReserved))), known
}

// bufferRoomGB is what a write starting now could use, in GB, for the dialog; never
// less than the two blocks a ring always holds.
func bufferRoomGB(blockMB int) (gb float64, known bool) {
	bufferMu.Lock()
	defer bufferMu.Unlock()
	room, known := bufferRoom()
	return float64(max(room, ringBytes(0, blockMB))) / float64(gib), known
}

// reserveBuffer returns the buffer (GB) a write may use for the one it asked
// for, takes it from a budget shared by the writes running together, and, when it
// had to be made smaller, a few words saying what was really used. The caller
// releases it as soon as the copy into the ring ends. It only sizes the in-memory
// ring: what is written, hashed and verified does not depend on it.
func reserveBuffer(wantGB float64, blockMB int) (gb float64, note string, release func()) {
	want := ringBytes(wantGB, blockMB)
	minimum := ringBytes(0, blockMB)
	bufferMu.Lock()
	room, known := bufferRoom()
	use := want
	if room < use {
		use = max(room, minimum)
	}
	bufferReserved += use
	bufferMu.Unlock()
	var once sync.Once
	release = func() {
		once.Do(func() {
			bufferMu.Lock()
			bufferReserved -= use
			if bufferReserved <= 0 {
				bufferReserved, bufferIdle = 0, 0
			}
			bufferMu.Unlock()
		})
	}
	// Whole blocks, so the ring is exactly what was reserved.
	gb = float64(use)/float64(gib) + 1e-9
	if use >= want {
		return wantGB, "", release
	}
	why := "that is the safe share of the free memory"
	if !known {
		why = "free memory could not be read"
	}
	return gb, fmt.Sprintf("memory buffer %s instead of %.1f GB: %s", sizeWords(use), wantGB, why), release
}
