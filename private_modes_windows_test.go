//go:build windows && !guionly

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// On Windows nothing is changed: the helpers report no change and leave modes alone.
func TestPrivateModes_WindowsUnchanged(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "catalog.json")
	if err := os.WriteFile(f, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(f)
	if n := tightenOwnedTree(dir) + tightenTopFiles(dir); n != 0 {
		t.Errorf("changed %d entries on Windows, want 0", n)
	}
	after, _ := os.Stat(f)
	if before.Mode() != after.Mode() {
		t.Errorf("mode changed from %v to %v", before.Mode(), after.Mode())
	}
}
