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

// With nothing put in its place, a keepAwake asks Windows, and holds a request.
func TestKeepAwake_AsksWindowsByDefault(t *testing.T) {
	k := &keepAwake{}
	release := k.hold()
	k.mu.Lock()
	held, failed := k.release != nil, k.logged
	k.mu.Unlock()
	if !held || failed {
		t.Errorf("a request is held: %v; a failure was logged: %v", held, failed)
	}
	release()
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.release != nil || k.logged {
		t.Errorf("after the release: still held %v; a failure was logged %v", k.release != nil, k.logged)
	}
}

// The system, not the display (0) and not away mode or execution (2, 3).
func TestKeepAwake_AsksForTheSystem(t *testing.T) {
	if powerRequestSystemRequired != 1 {
		t.Errorf("request type %d, want PowerRequestSystemRequired (1)", powerRequestSystemRequired)
	}
}
