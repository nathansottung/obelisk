package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func allEscrowArtifacts() []escrowArtifact {
	m := loadEscrowManifest()
	return append(append([]escrowArtifact{}, m.Toolchain...), m.Readers...)
}

// Every entry in the registry carries a sha256, so no download is taken on trust.
func TestEscrowManifest_EveryEntryIsPinned(t *testing.T) {
	arts := allEscrowArtifacts()
	if len(arts) == 0 {
		t.Fatal("manifest has no entries")
	}
	for _, a := range arts {
		if err := escrowPinError(a); err != nil {
			t.Errorf("%v", err)
		}
	}
	if !strings.Contains(string(escrowManifestJSON), "sha256 is required") {
		t.Error("the manifest comment must say sha256 is required")
	}
}

func TestEscrowPinError_NamesTheEntry(t *testing.T) {
	for _, sha := range []string{"", "  ", "abc123", strings.Repeat("g", 64), strings.Repeat("a", 63), strings.Repeat("a", 65)} {
		err := escrowPinError(escrowArtifact{Name: "Widget", Version: "1.2", File: "w.tar.gz", SHA256: sha})
		if err == nil || !strings.Contains(err.Error(), "Widget") {
			t.Errorf("sha %q: want an error naming the entry, got %v", sha, err)
		}
	}
	if err := escrowPinError(escrowArtifact{Name: "Widget", SHA256: strings.Repeat("aB", 32)}); err != nil {
		t.Errorf("a well-formed pin was refused: %v", err)
	}
}

// An unpinned entry is neither used from the cache nor bundled.
func TestEscrowComponent_UnpinnedIsRefusedEvenWhenCached(t *testing.T) {
	cache := t.TempDir()
	if err := os.WriteFile(filepath.Join(cache, "w.tar.gz"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := artifactComponent(cache, escrowArtifact{Name: "Widget", Version: "1.2", File: "w.tar.gz", URL: "https://example.invalid/w"}, "toolchain-source", "restore-toolchain")
	if c.Present || c.cachePath != "" {
		t.Fatalf("an unpinned entry must not be used: %+v", c)
	}
	if !strings.Contains(c.Refused, "Widget") {
		t.Errorf("refusal should name the entry: %q", c.Refused)
	}
}

// A download is refused when no valid pin is given, and nothing is cached.
func TestFetchEscrowArtifact_RequiresPin(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; _, _ = w.Write([]byte("artifact")) }))
	t.Cleanup(srv.Close)
	for _, want := range []string{"", "nothex"} {
		dest := filepath.Join(t.TempDir(), "w.tar.gz")
		if err := fetchEscrowArtifact(srv.URL, dest, want); err == nil {
			t.Errorf("pin %q: download accepted", want)
		}
		if _, err := os.Stat(dest); err == nil {
			t.Errorf("pin %q: file cached", want)
		}
	}
	if hits != 0 {
		t.Errorf("the server was contacted %d times for an unpinned entry", hits)
	}
}

// A file whose hash differs is deleted and refused, leaving nothing behind.
func TestFetchEscrowArtifact_MismatchLeavesNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("artifact")) }))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	dest := filepath.Join(dir, "w.tar.gz")
	err := fetchEscrowArtifact(srv.URL, dest, strings.Repeat("0", 64))
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("want a checksum mismatch, got %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("files left in the cache folder: %v", ents)
	}
	if err := fetchEscrowArtifact(srv.URL, dest, sha256Hex([]byte("artifact"))); err != nil {
		t.Fatalf("a matching pin should be accepted: %v", err)
	}
}
