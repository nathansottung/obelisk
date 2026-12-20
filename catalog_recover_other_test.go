//go:build !windows && !guionly

package main

import (
	"os"
	"testing"
)

// linkFolder makes link another name for target.
func linkFolder(t *testing.T, link, target string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}
