package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// volumeIdentityOf names the volume that holds path: the device number on Linux
// and macOS, the volume mount point on Windows. known is false when it cannot be
// told. With exact the path itself must exist (a source folder); without it the
// nearest folder above that exists stands for it (a destination not made yet).
// A variable so tests can stand in.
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

type volumeFlight struct {
	done chan struct{}
	id   string
	ok   bool
}

var (
	volumeMu      sync.Mutex
	volumeFlights = map[string]*volumeFlight{}
)

// readVolumeIdentity runs the system lookup for one path at a time, as probeWithin
// does for a drive, and gives up after 3 s, so a path that does not answer cannot
// hold the Write window or pile up lookups. Everything that touches the path,
// including the search for the nearest existing folder, runs inside that limit,
// and a network path is recognised before any call touches it where the system
// allows (see platformVolumeIdentity).
func readVolumeIdentity(path string, exact bool) (string, bool) {
	key := path
	if exact {
		key = "=" + path
	}
	volumeMu.Lock()
	f := volumeFlights[key]
	if f == nil {
		f = &volumeFlight{done: make(chan struct{})}
		volumeFlights[key] = f
		go func() {
			f.id, f.ok = platformVolumeIdentity(path, exact)
			volumeMu.Lock()
			delete(volumeFlights, key)
			volumeMu.Unlock()
			close(f.done)
		}()
	}
	volumeMu.Unlock()
	select {
	case <-f.done:
		return f.id, f.ok
	case <-time.After(3 * time.Second):
		return "", false
	}
}

// sameVolume reports whether dest and src sit on one volume. same is claimed only
// when both identities are known and equal; otherwise nothing is claimed. The
// source must exist; the destination is placed by its nearest existing parent. It
// misses two partitions of one disk, a subst drive and a folder bound from
// elsewhere.
func sameVolume(dest, src string) (same, known bool) {
	id, ok := volumeIdentityOf(dest, false)
	is, oks := volumeIdentityOf(src, true)
	if !ok || !oks {
		return false, false
	}
	return id == is, true
}

func pathExists(p string) bool { _, err := os.Stat(p); return err == nil }

// pathOnNetworkMount says whether the longest mount in a mount table (the
// /proc/self/mounts format) that contains path is a network or user-space share.
func pathOnNetworkMount(table, path string) bool {
	p := filepath.ToSlash(filepath.Clean(path))
	best, fs := "", ""
	for _, e := range parseMounts(table) {
		mp := strings.TrimSuffix(e.Path, "/")
		if (p == mp || strings.HasPrefix(p, mp+"/") || mp == "") && len(mp) >= len(best) {
			best, fs = mp, e.FS
		}
	}
	switch fs {
	case "nfs", "nfs4", "cifs", "smb3", "smbfs", "9p", "afs", "ceph", "glusterfs", "lustre", "ncpfs", "davfs", "sshfs":
		return true
	}
	return strings.HasPrefix(fs, "fuse.") && fs != "fuse.fuseblk" // a user-space share, not a disk
}
