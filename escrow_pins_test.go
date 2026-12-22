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

// ---- cached files are checked before they are used ----

func cacheWith(t *testing.T, name, payload string) (string, escrowArtifact) {
	t.Helper()
	cache := t.TempDir()
	if err := os.WriteFile(filepath.Join(cache, name), []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	return cache, escrowArtifact{Name: "Widget", Version: "1.2", File: name, URL: "https://example.invalid/w", SHA256: sha256Hex([]byte("the right bytes"))}
}

func TestEscrowComponent_WrongCachedFileIsNotPresent(t *testing.T) {
	cache, art := cacheWith(t, "w.tar.gz", "some other bytes")
	c := artifactComponent(cache, art, "toolchain-source", "restore-toolchain")
	if c.Present || c.cachePath != "" || !strings.Contains(c.Refused, "Widget") {
		t.Fatalf("a wrong cached file must be refused by name: %+v", c)
	}
	cache, art = cacheWith(t, "w.tar.gz", "the right bytes")
	if c := artifactComponent(cache, art, "toolchain-source", "restore-toolchain"); !c.Present || c.Refused != "" {
		t.Fatalf("a matching cached file was refused: %+v", c)
	}
}

// A wrong file at a pinned name never reaches the bundle or its SUMS.
func TestEscrowBundle_WrongCachedFileIsLeftOut(t *testing.T) {
	a := escrowApp(t)
	seedEscrowCache(t, a, struct{ binaries, toolchain, readers bool }{binaries: true, toolchain: true})
	cache := a.escrowCacheDir(mustConfig(t, a))
	if err := os.WriteFile(filepath.Join(cache, "par2cmdline-0.8.1.tar.gz"), []byte("swapped"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := a.planEscrow(EscrowFull, false, Census{}, mustConfig(t, a))
	found := false
	for _, n := range plan.MissingNames {
		found = found || strings.Contains(n, "par2cmdline")
	}
	if !found {
		t.Fatalf("the plan should report par2cmdline as missing: %v", plan.MissingNames)
	}
	sum, err := a.WriteEscrowBundle(t.TempDir(), plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := sum["dir"].(string)
	if _, err := os.Stat(filepath.Join(root, "restore-toolchain", "par2cmdline-0.8.1.tar.gz")); err == nil {
		t.Error("the wrong file was written to the bundle")
	}
	if strings.Contains(readFile(t, filepath.Join(root, "SHA-256SUMS")), "par2cmdline") {
		t.Error("the bundle's SUMS names the wrong file")
	}
}

// A file swapped after the plan was made is refused at write time.
func TestEscrowBundle_SwapAfterPlanIsRefused(t *testing.T) {
	a := escrowApp(t)
	seedEscrowCache(t, a, struct{ binaries, toolchain, readers bool }{binaries: true, toolchain: true})
	cache := a.escrowCacheDir(mustConfig(t, a))
	plan := a.planEscrow(EscrowFull, false, Census{}, mustConfig(t, a))
	if err := os.WriteFile(filepath.Join(cache, "par2cmdline-0.8.1.tar.gz"), []byte("swapped after the plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, err := a.WriteEscrowBundle(t.TempDir(), plan, nil)
	if err != nil {
		t.Fatalf("a swapped file must be left out, not abort the bundle: %v", err)
	}
	root, _ := sum["dir"].(string)
	if _, err := os.Stat(filepath.Join(root, "restore-toolchain", "par2cmdline-0.8.1.tar.gz")); err == nil {
		t.Error("the swapped file was written")
	}
	sums := readFile(t, filepath.Join(root, "SHA-256SUMS"))
	if strings.Contains(sums, "par2cmdline") || !strings.Contains(sums, "gnupg-2.4.5") || !strings.Contains(sums, "MANIFEST.json") {
		t.Errorf("the SUMS must cover exactly what is there:\n%s", sums)
	}
	for _, f := range []string{"ESCROW_README.md", "MANIFEST.json"} {
		if !strings.Contains(readFile(t, filepath.Join(root, f)), "par2cmdline") {
			t.Errorf("%s does not name the entry that was left out", f)
		}
	}
	verifySums(t, root)
}

func TestOutFolderCopyInExpect_WrongHashLeavesNothing(t *testing.T) {
	a := escrowApp(t)
	src := filepath.Join(t.TempDir(), "in.bin")
	if err := os.WriteFile(src, []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	destDir := t.TempDir()
	out, err := a.openOutFolder(destDir)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if _, err := out.CopyInExpect(src, "x/in.bin", 0o644, strings.Repeat("0", 64)); err == nil {
		t.Fatal("a wrong hash was accepted")
	}
	var left []string
	_ = filepath.WalkDir(destDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			left = append(left, p)
		}
		return nil
	})
	if len(left) != 0 {
		t.Errorf("files left behind: %v", left)
	}
	if _, err := out.CopyInExpect(src, "x/in.bin", 0o644, sha256Hex([]byte("content"))); err != nil {
		t.Fatalf("the right hash was refused: %v", err)
	}
}

// ---- release zips are checked against the release SHA-256SUMS.txt ----

func TestEscrowZips_CheckedAgainstReleaseSums(t *testing.T) {
	a := escrowApp(t)
	seedEscrowCache(t, a, struct{ binaries, toolchain, readers bool }{binaries: true})
	cache := a.escrowCacheDir(mustConfig(t, a))
	verDir := filepath.Join(cache, fsSafe(appVersion))
	zip := "obelisk-linux-amd64.zip"
	// a wrong zip
	if err := os.WriteFile(filepath.Join(verDir, zip), []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range obeliskBinaryComponents(cache, appVersion) {
		if c.File == zip && (c.Present || c.Refused == "") {
			t.Errorf("a zip that differs from SHA-256SUMS.txt must be refused: %+v", c)
		}
		if c.File == "obelisk-windows-amd64.zip" && !c.Present {
			t.Errorf("a matching zip was refused: %+v", c)
		}
	}
	// no SUMS file: no zips
	if err := os.Remove(filepath.Join(verDir, "SHA-256SUMS.txt")); err != nil {
		t.Fatal(err)
	}
	for _, c := range obeliskBinaryComponents(cache, appVersion) {
		if c.Kind == "obelisk-binary" && c.Present {
			t.Errorf("%s was kept without a SHA-256SUMS.txt", c.File)
		}
	}
}

// ---- FetchEscrowCache reports what it refuses ----

func fetchResultFor(res map[string]any, file string) map[string]any {
	rs, _ := res["results"].([]map[string]any)
	for _, r := range rs {
		if r["file"] == file {
			return r
		}
	}
	return nil
}

func TestFetchEscrowCache_ReportsWrongCachedFile(t *testing.T) {
	prev := appVersion
	appVersion = "v9.9.9"
	t.Cleanup(func() { appVersion = prev })
	a := escrowApp(t)
	seedEscrowCache(t, a, struct{ binaries, toolchain, readers bool }{toolchain: true})
	cache := a.escrowCacheDir(mustConfig(t, a))
	wrong := filepath.Join(cache, "par2cmdline-0.8.1.tar.gz")
	if err := os.WriteFile(wrong, []byte("not the real one"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Point every download at a server that fails, so only the check is exercised.
	res, err := a.fetchEscrowCacheNoNet(t)
	if err != nil {
		t.Fatal(err)
	}
	r := fetchResultFor(res, "par2cmdline-0.8.1.tar.gz")
	if r == nil || !strings.Contains(r["error"].(string), "par2cmdline") {
		t.Fatalf("the wrong cached file should be reported by name: %v", res["results"])
	}
	if b, _ := os.ReadFile(wrong); string(b) != "not the real one" {
		t.Error("the cached file was changed or deleted")
	}
}

// An unpinned registry entry is reported, with its file, by FetchEscrowCache.
func TestFetchEscrowCache_ReportsUnpinnedEntry(t *testing.T) {
	prev := appVersion
	appVersion = "v9.9.9"
	t.Cleanup(func() { appVersion = prev })
	a := escrowApp(t)
	old := escrowManifestJSON
	escrowManifestJSON = []byte(`{"toolchain":[{"name":"Widget","version":"1","file":"w.tar.gz","url":"https://example.invalid/w","sha256":"","license":"MIT"}],"readers":[]}`)
	t.Cleanup(func() { escrowManifestJSON = old })
	res, err := a.fetchEscrowCacheNoNet(t)
	if err != nil {
		t.Fatal(err)
	}
	r := fetchResultFor(res, "w.tar.gz")
	if r == nil || !strings.Contains(r["error"].(string), "Widget") {
		t.Fatalf("the unpinned entry should be reported by name and file: %v", res["results"])
	}
}

// fetchEscrowCacheNoNet runs FetchEscrowCache with the default HTTP client
// pointed at a transport that refuses every request.
func (a *App) fetchEscrowCacheNoNet(t *testing.T) (map[string]any, error) {
	t.Helper()
	prev := http.DefaultClient.Transport
	http.DefaultClient.Transport = failingTransport{}
	defer func() { http.DefaultClient.Transport = prev }()
	return a.FetchEscrowCache(false, Census{}, nil)
}

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, os.ErrPermission
}

func TestEscrowComponent_UnreadableAndMismatchWording(t *testing.T) {
	cache, art := cacheWith(t, "w.tar.gz", "other")
	c := artifactComponent(cache, art, "toolchain-source", "restore-toolchain")
	if !strings.Contains(c.Refused, filepath.Join(cache, "w.tar.gz")) || !strings.Contains(c.Refused, "Move it out of the cache folder, then fetch again.") {
		t.Errorf("a mismatch should name the path and the next step: %q", c.Refused)
	}
	if _, err := cachedSHA256(filepath.Join(cache, "gone"), 1); err == nil {
		t.Error("an unreadable file must give an error, not an empty hash")
	}
}

func TestEscrowSums_CopiedWithItsHash(t *testing.T) {
	a := escrowApp(t)
	seedEscrowCache(t, a, struct{ binaries, toolchain, readers bool }{binaries: true})
	for _, c := range obeliskBinaryComponents(a.escrowCacheDir(mustConfig(t, a)), appVersion) {
		if c.Kind == "obelisk-sums" && (!c.Present || c.sha256 == "") {
			t.Errorf("SHA-256SUMS.txt should carry its hash from the plan: %+v", c)
		}
	}
}
