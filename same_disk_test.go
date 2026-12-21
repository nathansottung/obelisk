package main

import (
	"strings"
	"testing"
)

// stubVolumes makes volumeIdentityOf answer from a table of path prefixes (longest
// wins); a path under none is unknown, as a network share is.
func stubVolumes(t *testing.T, ids map[string]string) {
	old := volumeIdentityOf
	volumeIdentityOf = func(p string) (string, bool) {
		best, id := "", ""
		for pre, v := range ids {
			if strings.HasPrefix(p, pre) && len(pre) > len(best) {
				best, id = pre, v
			}
		}
		return id, best != ""
	}
	t.Cleanup(func() { volumeIdentityOf = old })
}

func TestPackages_SameDiskAsSource(t *testing.T) {
	// "/mnt/usb" is a mount inside the system volume; nothing is known of "/mnt/nas".
	stubVolumes(t, map[string]string{"/": "sys", "/mnt/usb": "usb", "/mnt/other": "other"})
	cases := []struct {
		name, dest  string
		sources     []string
		same, known bool
	}{
		{"same volume", "/home/b", []string{"/home/data"}, true, true},
		{"another volume", "/mnt/usb/b", []string{"/home/data"}, false, true},
		{"a mount inside the folder", "/mnt/usb/b", []string{"/mnt/usb/data", "/home/x"}, true, true},
		{"one of two sources", "/mnt/other/b", []string{"/home/x", "/mnt/other/y"}, true, true},
		{"unplaced destination", "/net/b", []string{"/home/data"}, false, false},
		{"unplaced source", "/home/b", []string{"/net/data"}, false, false},
		{"no sources", "/home/b", nil, false, false},
	}
	for _, tc := range cases {
		if tc.name == "unplaced destination" || tc.name == "unplaced source" {
			stubVolumes(t, map[string]string{"/home": "sys", "/mnt": "m"})
		}
		same, known := sameDiskAsSource(tc.dest, tc.sources)
		if same != tc.same || known != tc.known {
			t.Errorf("%s: same=%v known=%v, want %v %v", tc.name, same, known, tc.same, tc.known)
		}
	}
}

// Two network shares are never "the same disk", whatever their paths look like, and
// a folder with a drive mounted in it is the drive's, not the folder's.
func TestPackages_SameDiskSaysNothingForSharesAndMounts(t *testing.T) {
	stubVolumes(t, map[string]string{`C:\`: `c:\`, `C:\mnt\usb`: `c:\mnt\usb\`})
	if s, k := sameDiskAsSource(`\\srv\a\b`, []string{`\\srv\b\p`}); s || k {
		t.Errorf("two shares: same=%v known=%v", s, k)
	}
	if s, k := sameDiskAsSource(`C:\mnt\usb\b`, []string{`C:\photos`}); s || !k {
		t.Errorf("a drive mounted in a folder: same=%v known=%v", s, k)
	}
}

// The real lookup, on this machine's temp folder: two folders on one volume are
// the same, and a path that does not exist yet is placed by its parent.
func TestPackages_SameVolumeReal(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if s, k := sameVolume(a, b); !s || !k {
		t.Errorf("two temp folders: same=%v known=%v", s, k)
	}
	if s, k := sameVolume(a+"/not/yet/made", b); !s || !k {
		t.Errorf("a folder not made yet: same=%v known=%v", s, k)
	}
}

func TestPackages_SpaceAdviceFlagsSameDisk(t *testing.T) {
	app := newSetupApp(t)
	coll := app.Store.AddCollectionKind("Work", ArchiveSourced)
	src := t.TempDir()
	writeFile(t, src, "a.txt", "alpha")
	scanInto(t, app, coll.ID, src)
	c := app.Store.AddChunk(Chunk{CollectionID: coll.ID, Name: "P", Status: "PLANNED", DataBytes: 5})
	dest := t.TempDir()
	flag := func() any {
		out, err := app.SpaceAdvice(0, c.ID, dest)
		if err != nil {
			t.Fatal(err)
		}
		return out["dest"].(map[string]any)["same_disk_as_source"]
	}
	if flag() != true {
		t.Error("a destination on the volume of the source must be flagged")
	}
	stubVolumes(t, map[string]string{src: "a"}) // the destination cannot be placed
	if flag() != nil {
		t.Error("when the volumes cannot be told apart nothing is claimed")
	}
}
