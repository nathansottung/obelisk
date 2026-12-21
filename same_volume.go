package main

import (
	"os"
	"path/filepath"
	"time"
)

// volumeIdentityOf names the volume that holds path: the device number on Linux
// and macOS, the volume mount point on Windows. known is false when it cannot be
// told, and for a network share, which is never probed. A variable so tests can
// stand in.
var volumeIdentityOf = readVolumeIdentity

// existingAncestor is path, or the nearest folder above it that exists.
func existingAncestor(path string) string {
	p := filepath.Clean(path)
	for {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		up := filepath.Dir(p)
		if up == p {
			return ""
		}
		p = up
	}
}

// withinTime runs f and gives up after d, so a share that does not answer cannot
// hold the Write window.
func withinTime(d time.Duration, f func() (string, bool)) (string, bool) {
	type res struct {
		id string
		ok bool
	}
	c := make(chan res, 1)
	go func() { id, ok := f(); c <- res{id, ok} }()
	select {
	case r := <-c:
		return r.id, r.ok
	case <-time.After(d):
		return "", false
	}
}

// sameVolume reports whether a and b sit on one volume. same is claimed only when
// both identities are known and equal; otherwise nothing is claimed. It misses
// two partitions of one disk, a subst drive and a folder bound from elsewhere.
func sameVolume(a, b string) (same, known bool) {
	ia, oka := volumeIdentityOf(a)
	ib, okb := volumeIdentityOf(b)
	if !oka || !okb {
		return false, false
	}
	return ia == ib, true
}
