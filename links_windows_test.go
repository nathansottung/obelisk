package main

import (
	"path/filepath"
	"testing"
)

// A real junction: Go reports no directory, and its tag marks it as a link.
func TestLinks_JunctionTag(t *testing.T) {
	link := filepath.Join(t.TempDir(), "j")
	mustJunction(t, link, t.TempDir())
	tag, err := reparseTag(link)
	if err != nil || tag != tagMountPoint {
		t.Fatalf("tag=%#x err=%v", tag, err)
	}
	if _, isLink, err := lstatSource(link); err != nil || !isLink {
		t.Errorf("link=%v err=%v", isLink, err)
	}
}
