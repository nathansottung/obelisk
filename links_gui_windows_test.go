//go:build windows && guionly

package main

// The folder link the tests make, for the build that leaves out the files it
// otherwise comes from.

import (
	"os/exec"
	"strings"
	"testing"
)

func mustJunction(t *testing.T, link, target string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Skipf("SKIP (NOT TESTED): directory junctions unavailable on this host (mklink /J): %v — %s", err, strings.TrimSpace(string(out)))
	}
}

func linkFolder(t *testing.T, link, target string) { mustJunction(t, link, target) }
