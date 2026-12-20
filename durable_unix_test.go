//go:build !windows && !guionly

package main

import (
	"errors"
	"os"
	"reflect"
	"sort"
	"syscall"
	"testing"
)

// An fsync of a folder does not cover the folder's own name, so the folders above a
// new file are fsynced too, once each, and a failure there credits nothing.
func TestDurable_FoldersAboveANewFileAreFlushed(t *testing.T) {
	app, collID, _, vol := mirrorSetup(t, "Above", map[string]string{"x/y/a.txt": "alpha\n", "x/y/b.txt": "bravo\n"})
	dest := t.TempDir()
	orig, calls, fail := flushNameIn, map[string]int{}, true
	flushNameIn = func(r *os.Root, rel string) error {
		calls[rel]++
		if fail && rel == "x" {
			return errPublishFlushFault
		}
		return orig(r, rel)
	}
	t.Cleanup(func() { flushNameIn = orig })
	res, err := app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror)
	if err != nil || res.Mirrored != 0 || res.Failed != 2 {
		t.Fatalf("with the name of x not flushed: %+v, %v; want both files failed", res, err)
	}
	if mirroredRel(t, app, collID, vol.ID, "x/y/a.txt") {
		t.Error("a file was credited although the name of a folder above it was not flushed")
	}
	fail, calls = false, map[string]int{}
	if res, err = app.MirrorToVolume(collID, nil, dest, vol.ID, 0, "", noProgMirror); err != nil || res.Mirrored != 2 {
		t.Fatalf("the retry: %+v, %v", res, err)
	}
	var above []string
	for rel, n := range calls {
		if rel == "x" || rel == "x/y" {
			above = append(above, rel)
			if n != 1 {
				t.Errorf("the name of %s was flushed %d times, want once", rel, n)
			}
		}
	}
	if sort.Strings(above); !reflect.DeepEqual(above, []string{"x", "x/y"}) {
		t.Errorf("folders whose names were flushed: %v, want x and x/y", above)
	}
}

// Only "this file system has no folder fsync" is not a failure.
func TestFolderFlush_WhichAnswersCount(t *testing.T) {
	for err, want := range map[error]bool{syscall.EINVAL: true, syscall.ENOTSUP: true,
		syscall.EIO: false, syscall.ENOSPC: false, syscall.EROFS: false, syscall.ENODEV: false, syscall.EACCES: false, errors.New("other"): false} {
		if got := folderFlushUnsupported(err); got != want {
			t.Errorf("%v: unsupported %v, want %v", err, got, want)
		}
	}
}
