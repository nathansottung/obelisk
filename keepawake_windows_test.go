//go:build windows && !guionly

package main

import "testing"

// The real request, which needs no administrator rights. Listing it (powercfg
// /requests) does, so this only checks that Windows takes and drops it.
func TestKeepAwake_WindowsTakesAndDropsTheRequest(t *testing.T) {
	release, err := platformKeepAwake("Obelisk test")
	if err != nil {
		t.Fatal(err)
	}
	if release == nil {
		t.Fatal("no request was made")
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}
