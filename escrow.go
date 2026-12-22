package main

// escrow.go — "the archive preserves its own reader."
//
// An Escrow Bundle is a self-contained folder that travels in the Recovery Kit
// (always) and, optionally, onto each finalized volume (config escrow_on_media).
// It is belt-and-suspenders, NOT a dependency: the three-tool restore
// (par2 → gpg → tar) never needs Obelisk, and the compiled static binaries run
// on a compatible OS without a compiler. The bundle carries, in descending order
// of practical usefulness:
//
//   (a) Obelisk's own static binaries (the practical escrow) + source tarball
//       (the audit trail and recompile path) + SHA-256SUMS.
//   (b) source tarballs of the restore toolchain — par2cmdline + GnuPG — whose
//       GPL licenses permit redistribution WITH source. LICENSES.md states each
//       component's terms. IBM LTFS and anything non-redistributable are never
//       included (they are simply absent from escrow_manifest.json).
//   (c) optionally, source tarballs of the format readers the archive's census
//       actually references (e.g. LibRaw for RAW photos).
//
// Two acquisition paths feed the bundle (nothing here ever reaches the network
// while WRITING a bundle — it only assembles what is already on disk):
//   - Obelisk's source tarball is embedded by the release build (or, in a
//     source checkout, regenerated from the working tree via `git archive`).
//   - Binaries + toolchain/reader source are fetched once into an on-disk cache
//     (FetchEscrowCache / the /api/escrow/fetch endpoint) and reused thereafter.
//
// Budget honestly: a plan reports the byte size BEFORE anything is written, so a
// space-constrained medium (a nearly-full DVD-R) is skipped gracefully with a
// note rather than failing the seal.

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// escrowBundleDir is the single folder the bundle is written into, under the
// Recovery Kit or a volume's seal sidecar.
const escrowBundleDir = "escrow-bundle"

// escrowRepo is the GitHub "owner/repo" the release artifacts are fetched from —
// it MUST match the repository that .github/workflows/release.yml publishes to, or
// the download-and-cache path 404s. This is the release repo, not the Go module
// path (which is an internal import identifier).
const escrowRepo = "nathansottung/obelisk"

// escrowBinTargets are the platforms whose static binaries make up the practical
// escrow. Kept to the three OS families named in the spec (amd64 + Apple-silicon
// arm64) so the bundle stays in the ~15–120 MB budget.
var escrowBinTargets = []struct{ GOOS, GOARCH string }{
	{"windows", "amd64"},
	{"linux", "amd64"},
	{"linux", "arm64"},
	{"darwin", "arm64"},
	{"darwin", "amd64"},
}

//go:embed escrow/obelisk-src.tar.gz
var embeddedObeliskSource []byte

//go:embed escrow_manifest.json
var escrowManifestJSON []byte

// embeddedSourceThreshold separates a real release-embedded source tarball from
// the tiny dev placeholder committed to the repo. A genuine `git archive` of the
// tree is far larger than a few KB.
const embeddedSourceThreshold = 4096

// escrow bundle modes (config escrow_on_media). Recovery Kit always writes the
// full bundle; per-volume writes honour this policy.
const (
	EscrowFull         = "full"          // binaries + all source tarballs (+ readers if enabled)
	EscrowBinariesOnly = "binaries-only" // binaries + SHA-256SUMS only — the practical escrow, smallest
	EscrowOff          = "off"           // no bundle on media
)

// normEscrowMode normalises the configured policy to full / binaries-only / off,
// defaulting to binaries-only (the space-conscious default).
func normEscrowMode(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case EscrowFull, "all", "source":
		return EscrowFull
	case EscrowOff, "none", "no":
		return EscrowOff
	default:
		return EscrowBinariesOnly
	}
}

// escrowCacheDir resolves where fetched binaries + source tarballs live: the
// configured override, else <DataDir>/escrow-cache.
func (a *App) escrowCacheDir(cfg Config) string {
	if d := strings.TrimSpace(cfg.EscrowCacheDir); d != "" {
		return d
	}
	return filepath.Join(a.DataDir, "escrow-cache")
}

// ---- registry ------------------------------------------------------------

// escrowArtifact is one redistributable source package the registry knows how to
// obtain and how to license.
type escrowArtifact struct {
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	File        string   `json:"file"`
	URL         string   `json:"url"`
	SHA256      string   `json:"sha256"`
	License     string   `json:"license"`
	LicenseNote string   `json:"license_note"`
	Exts        []string `json:"exts,omitempty"` // readers only: census extensions that trigger inclusion
}

type escrowManifest struct {
	Toolchain []escrowArtifact `json:"toolchain"`
	Readers   []escrowArtifact `json:"readers"`
}

// escrowPinError is nil when the entry carries a well-formed sha256 (64 hex
// digits). A blank or malformed value is an error that names the entry: such an
// entry is never fetched, cached, read from the cache or bundled.
func escrowPinError(a escrowArtifact) error {
	if !validEscrowPin(strings.TrimSpace(a.SHA256)) {
		return fmt.Errorf("escrow entry %s %s (%s): sha256 is missing or is not 64 hex digits, so the entry is refused", a.Name, a.Version, a.File)
	}
	return nil
}

func validEscrowPin(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func loadEscrowManifest() escrowManifest {
	var m escrowManifest
	_ = json.Unmarshal(escrowManifestJSON, &m)
	return m
}

// ---- components ----------------------------------------------------------

// escrowComponent is a resolved item ready to place in a bundle. Exactly one of
// data / cachePath supplies its bytes; Present is false when the source could not
// be located (it is then reported as missing, never fatal).
type escrowComponent struct {
	Kind        string `json:"kind"`    // obelisk-source | obelisk-binary | obelisk-sums | toolchain-source | reader-source
	Name        string `json:"name"`    // human label
	File        string `json:"file"`    // destination filename
	Subdir      string `json:"subdir"`  // bundle subfolder
	Bytes       int64  `json:"bytes"`   // size when present
	Present     bool   `json:"present"` // available to write
	Source      string `json:"source"`  // provenance description
	License     string `json:"license,omitempty"`
	LicenseNote string `json:"license_note,omitempty"`
	URL         string `json:"url,omitempty"`     // where to fetch it if missing
	Refused     string `json:"refused,omitempty"` // why the entry is not used (no valid sha256 pin)

	sha256    string // the hash the cached file must have (pin, or the release SHA-256SUMS line)
	data      []byte // in-memory bytes (obelisk source); nil when cachePath set
	cachePath string // on-disk source; "" when data set
}

// obeliskSourceComponent resolves the app's own source tarball: a real
// release-embedded tarball if present, else a fresh `git archive` of the working
// tree, else the dev placeholder (still emitted, clearly labelled).
func obeliskSourceComponent(version string) escrowComponent {
	file := "obelisk-src-" + fsSafe(version) + ".tar.gz"
	c := escrowComponent{Kind: "obelisk-source", Name: "Obelisk source", File: file,
		Subdir: "obelisk", License: "MIT", LicenseNote: "Obelisk itself — see LICENSE inside the tarball.", Present: true}
	if len(embeddedObeliskSource) >= embeddedSourceThreshold {
		c.data, c.Bytes, c.Source = embeddedObeliskSource, int64(len(embeddedObeliskSource)), "embedded at release build"
		return c
	}
	if b, err := gitArchiveSource(version); err == nil && len(b) > 0 {
		c.data, c.Bytes, c.Source = b, int64(len(b)), "generated from working tree via `git archive`"
		return c
	}
	// Last resort: the placeholder. Still "present" so full bundles are never
	// silently missing the recompile path — the file itself explains the gap.
	c.data, c.Bytes, c.Source = embeddedObeliskSource, int64(len(embeddedObeliskSource)), "DEV PLACEHOLDER — no release embed and no git tree; recompile from the tagged release"
	return c
}

// gitArchiveSource produces a reproducible-ish .tar.gz of the tracked source at
// HEAD. Best-effort: any failure (no git, not a repo) returns an error and the
// caller falls back.
func gitArchiveSource(version string) ([]byte, error) {
	prefix := "obelisk-" + fsSafe(version) + "/"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := helperCommandContext(ctx, "git", "archive", "--format=tar.gz", "--prefix="+prefix, "HEAD")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git archive: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

// obeliskBinaryComponents finds cached release binaries (as shipped .zip
// artifacts) for each target platform, plus the release SHA-256SUMS if cached.
func obeliskBinaryComponents(cacheDir, version string) []escrowComponent {
	var comps []escrowComponent
	verDir := filepath.Join(cacheDir, fsSafe(version))
	sums, haveSums := readReleaseSums(filepath.Join(verDir, "SHA-256SUMS.txt"))
	for _, t := range escrowBinTargets {
		file := fmt.Sprintf("obelisk-%s-%s.zip", t.GOOS, t.GOARCH)
		name := fmt.Sprintf("Obelisk binary %s/%s", t.GOOS, t.GOARCH)
		c := escrowComponent{Kind: "obelisk-binary", Name: name, File: file, Subdir: "obelisk",
			License: "MIT", URL: fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", escrowRepo, version, file)}
		if p, sz, ok := cachedFile(verDir, file); ok {
			switch want, listed := sums[file]; {
			case !haveSums:
				c.Refused = fmt.Sprintf("%s: left out because SHA-256SUMS.txt is not cached, so the file cannot be checked", file)
			case !listed:
				c.Refused = fmt.Sprintf("%s: left out because it is not listed in the cached SHA-256SUMS.txt", file)
			default:
				got, herr := cachedSHA256(p, sz)
				if herr != nil {
					c.Refused = fmt.Sprintf("%s: the cached file at %s could not be read (%v); it was left out", file, p, herr)
					break
				}
				if got != want {
					c.Refused = fmt.Sprintf("%s: the cached file at %s does not match the release's SHA-256SUMS.txt; it was left out. Move it out of the cache folder, then fetch again.", file, p)
					break
				}
				c.Present, c.cachePath, c.Bytes, c.Source, c.sha256 = true, p, sz, "cached release artifact", want
			}
		}
		comps = append(comps, c)
	}
	// The release's own checksum file over all zips.
	sumsFile := "SHA-256SUMS.txt"
	c := escrowComponent{Kind: "obelisk-sums", Name: "Release SHA-256SUMS", File: sumsFile, Subdir: "obelisk",
		URL: fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", escrowRepo, version, sumsFile)}
	if p, sz, ok := cachedFile(verDir, sumsFile); ok {
		if got, herr := cachedSHA256(p, sz); herr != nil {
			c.Refused = fmt.Sprintf("%s: the cached file at %s could not be read (%v); it was left out", sumsFile, p, herr)
		} else {
			c.Present, c.cachePath, c.Bytes, c.Source, c.sha256 = true, p, sz, "cached release artifact", got
		}
	}
	comps = append(comps, c)
	return comps
}

// toolchainComponents resolves par2cmdline + GnuPG source from the cache.
func toolchainComponents(cacheDir string, m escrowManifest) []escrowComponent {
	var comps []escrowComponent
	for _, a := range m.Toolchain {
		comps = append(comps, artifactComponent(cacheDir, a, "toolchain-source", "restore-toolchain"))
	}
	return comps
}

// readerComponents resolves reader source (LibRaw, …) for only those readers
// whose extensions actually appear in the archive's census — so the bundle
// carries a decoder for the RAW files it holds, not every format on earth.
func readerComponents(cacheDir string, m escrowManifest, census Census) []escrowComponent {
	present := map[string]bool{}
	for _, r := range census.Rows {
		present[normExt(r.Ext)] = true
	}
	var comps []escrowComponent
	for _, a := range m.Readers {
		hit := false
		for _, e := range a.Exts {
			if present[normExt(e)] {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		comps = append(comps, artifactComponent(cacheDir, a, "reader-source", "format-readers"))
	}
	return comps
}

// artifactComponent turns a registry entry into a resolved component (cache hit
// or a "missing, fetch from URL" placeholder).
func artifactComponent(cacheDir string, a escrowArtifact, kind, subdir string) escrowComponent {
	c := escrowComponent{Kind: kind, Name: a.Name + " " + a.Version, File: a.File, Subdir: subdir,
		License: a.License, LicenseNote: a.LicenseNote, URL: a.URL}
	if err := escrowPinError(a); err != nil {
		c.Refused, c.Source = err.Error(), "refused: no sha256 pin"
		return c
	}
	c.sha256 = strings.ToLower(strings.TrimSpace(a.SHA256))
	if p, sz, ok := cachedFile(cacheDir, a.File); ok {
		got, herr := cachedSHA256(p, sz)
		if herr != nil {
			c.Refused = fmt.Sprintf("escrow entry %s %s (%s): the cached file at %s could not be read (%v); it was not used", a.Name, a.Version, a.File, p, herr)
			c.Source = "refused: cached file could not be read"
			return c
		}
		if got != c.sha256 {
			c.Refused = fmt.Sprintf("escrow entry %s %s (%s): the cached file at %s does not match its sha256 pin; it was not used. Move it out of the cache folder, then fetch again.", a.Name, a.Version, a.File, p)
			c.Source = "refused: cached file does not match its pin"
			return c
		}
		c.Present, c.cachePath, c.Bytes, c.Source = true, p, sz, "cached source tarball"
	}
	return c
}

var (
	hashMemoMu sync.Mutex
	hashMemo   = map[string]string{}
)

// cachedSHA256 is the SHA-256 of the file at p (size sz), remembered by path,
// size and modification time so the status page does not re-read it each time.
func cachedSHA256(p string, sz int64) (string, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("%s|%d|%d", p, sz, fi.ModTime().UnixNano())
	hashMemoMu.Lock()
	v, ok := hashMemo[key]
	hashMemoMu.Unlock()
	if ok {
		return v, nil
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	v = hex.EncodeToString(h.Sum(nil))
	hashMemoMu.Lock()
	hashMemo[key] = v
	hashMemoMu.Unlock()
	return v, nil
}

// readReleaseSums reads a release SHA-256SUMS.txt ("hash  name" lines) into
// name -> lowercase hash. ok is false when the file is missing or unreadable.
func readReleaseSums(p string) (map[string]string, bool) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	m := map[string]string{}
	for _, ln := range strings.Split(string(b), "\n") {
		f := strings.Fields(ln)
		if len(f) == 2 && validEscrowPin(f[0]) {
			m[strings.TrimPrefix(f[1], "*")] = strings.ToLower(f[0])
		}
	}
	return m, true
}

// cachedFile returns (path, size, true) when name exists and is non-empty in dir.
func cachedFile(dir, name string) (string, int64, bool) {
	p := filepath.Join(dir, name)
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
		return p, fi.Size(), true
	}
	return "", 0, false
}

// ---- plan ----------------------------------------------------------------

// EscrowPlan is the pre-write budget: exactly which components a given mode would
// write, the total size, and what is missing (with fetch URLs) — reported before
// a single byte lands so a small medium can be skipped honestly.
type EscrowPlan struct {
	Mode           string            `json:"mode"`
	IncludeReaders bool              `json:"include_readers"`
	Version        string            `json:"version"`
	Components     []escrowComponent `json:"components"`
	PresentBytes   int64             `json:"present_bytes"` // what will actually be written (present only)
	MissingCount   int               `json:"missing_count"` // components not yet cached
	MissingNames   []string          `json:"missing_names,omitempty"`
	Skipped        bool              `json:"skipped"` // true when mode == off
}

// planEscrow assembles the component list for a mode without touching the
// network. census drives reader selection; includeReaders gates part (c).
func (a *App) planEscrow(mode string, includeReaders bool, census Census, cfg Config) EscrowPlan {
	mode = normEscrowMode(mode)
	version := appVersion
	plan := EscrowPlan{Mode: mode, IncludeReaders: includeReaders, Version: version}
	if mode == EscrowOff {
		plan.Skipped = true
		return plan
	}
	cache := a.escrowCacheDir(cfg)
	m := loadEscrowManifest()

	// Binaries + release checksums are in every non-off bundle: the practical escrow.
	comps := obeliskBinaryComponents(cache, version)
	// Full adds the recompile/audit trail: source tarballs.
	if mode == EscrowFull {
		comps = append(comps, obeliskSourceComponent(version))
		comps = append(comps, toolchainComponents(cache, m)...)
		if includeReaders {
			comps = append(comps, readerComponents(cache, m, census)...)
		}
	}
	plan.Components = comps
	for _, c := range comps {
		if c.Present {
			plan.PresentBytes += c.Bytes
		} else {
			plan.MissingCount++
			plan.MissingNames = append(plan.MissingNames, c.Name)
		}
	}
	return plan
}

// estimatedBundleBytes adds a small fixed allowance for the generated docs
// (README, LICENSES, MANIFEST, SHA-256SUMS) on top of the payload.
func (p EscrowPlan) estimatedBundleBytes() int64 { return p.PresentBytes + 32*1024 }

// ---- write ---------------------------------------------------------------

// WriteEscrowBundle assembles the bundle under destDir/escrow-bundle from the
// plan's present components and writes the generated ESCROW_README, LICENSES.md,
// MANIFEST.json, and a SHA-256SUMS over every file. It never fails over a missing
// component — those are recorded in the returned summary and the MANIFEST so the
// gap is visible, not silent. Returns nil summary with skipped=true for mode off.
func (a *App) WriteEscrowBundle(destDir string, plan EscrowPlan, progress func(float64, string)) (map[string]any, error) {
	if plan.Skipped || plan.Mode == EscrowOff {
		return map[string]any{"skipped": true, "reason": "escrow_on_media=off"}, nil
	}
	// Decided by real location and written beneath the folder decided about.
	out, err := a.openOutFolder(destDir)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	// A standalone bundle never meets an earlier one: its name sorts by when it
	// was made, and it says what it covers and what it supersedes.
	now := time.Now()
	root := freshExportName(out, exportKinds["escrow"].prefix, "", now)
	supersedes := earlierExports(out, exportKinds["escrow"], root)
	res, err := a.writeEscrowBundleIn(out, root, plan, progress)
	if err != nil {
		return res, err
	}
	info := exportInfo(exportKinds["escrow"], root, now, []string{fmt.Sprintf("the escrow tools for this version of Obelisk (mode %s)", plan.Mode)}, supersedes)
	if err := out.WriteFile(path.Join(root, exportInfoName), info, 0o644); err != nil {
		return res, err
	}
	return res, nil
}

// writeEscrowBundleTo is WriteEscrowBundle into base/escrow-bundle inside out,
// an output folder the caller already holds (the seal sidecar, the recovery kit).
func (a *App) writeEscrowBundleTo(out *outFolder, base string, plan EscrowPlan, progress func(float64, string)) (map[string]any, error) {
	return a.writeEscrowBundleIn(out, path.Join(base, escrowBundleDir), plan, progress)
}

// writeEscrowBundleIn writes the bundle into the folder root inside out.
func (a *App) writeEscrowBundleIn(out *outFolder, root string, plan EscrowPlan, progress func(float64, string)) (map[string]any, error) {
	if plan.Skipped || plan.Mode == EscrowOff {
		return map[string]any{"skipped": true, "reason": "escrow_on_media=off"}, nil
	}
	if err := out.MkdirAll(root); err != nil {
		return nil, err
	}
	if progress == nil {
		progress = func(float64, string) {}
	}

	var written []map[string]any
	sums := &strings.Builder{}
	var writtenBytes int64
	n := len(plan.Components)
	for i, c := range plan.Components {
		if !c.Present {
			continue
		}
		sum, err := a.placeEscrowFile(c, out, path.Join(root, filepath.ToSlash(c.Subdir), c.File))
		if errors.Is(err, errCachedFileChanged) {
			// Changed since the plan: leave this one out and finish the bundle, so
			// what is on the media still has its SUMS, README and MANIFEST.
			plan.MissingCount++
			plan.MissingNames = append(append([]string{}, plan.MissingNames...), fmt.Sprintf("%s (the cached file changed after the plan and no longer matches its hash; it was not written)", c.Name))
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("writing %s: %w", c.File, err)
		}
		rel := filepath.ToSlash(filepath.Join(c.Subdir, c.File))
		fmt.Fprintf(sums, "%s  %s\n", sum, rel)
		writtenBytes += c.Bytes
		written = append(written, map[string]any{"file": rel, "bytes": c.Bytes, "kind": c.Kind, "source": c.Source})
		progress(0.1+0.7*float64(i+1)/float64(n+1), "escrow: "+c.File)
	}

	progress(0.85, "escrow: docs")
	docs := map[string][]byte{
		"ESCROW_README.md": []byte(escrowReadmeMD(plan)),
		"LICENSES.md":      []byte(escrowLicensesMD(plan)),
	}
	manifest, _ := json.MarshalIndent(map[string]any{
		"obelisk_escrow_bundle": 1, "generated_utc": time.Now().UTC().Format(time.RFC3339),
		"version": plan.Version, "mode": plan.Mode, "include_readers": plan.IncludeReaders,
		"written": written, "missing": plan.MissingNames, "present_bytes": writtenBytes,
	}, "", "  ")
	docs["MANIFEST.json"] = manifest
	// Keep doc filenames sorted for a stable SHA-256SUMS.
	names := make([]string, 0, len(docs))
	for name := range docs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := out.WriteFile(path.Join(root, name), docs[name], 0o644); err != nil {
			return nil, err
		}
		h := sha256.Sum256(docs[name])
		fmt.Fprintf(sums, "%s  %s\n", hex.EncodeToString(h[:]), name)
	}
	if err := out.WriteFile(path.Join(root, "SHA-256SUMS"), []byte(sums.String()), 0o644); err != nil {
		return nil, err
	}
	progress(1.0, "escrow: done")

	return map[string]any{
		"dir": out.Join(root), "mode": plan.Mode, "bytes": writtenBytes,
		"components": len(written), "missing": plan.MissingNames, "missing_count": plan.MissingCount,
	}, nil
}

// placeEscrowFile copies a component's bytes (from memory or cache) to rel in
// out and returns its SHA-256 for the checksum file.
func (a *App) placeEscrowFile(c escrowComponent, out *outFolder, rel string) (string, error) {
	if c.data != nil {
		if err := out.WriteFile(rel, c.data, 0o644); err != nil {
			return "", err
		}
		return sha256Hex(c.data), nil
	}
	if c.sha256 != "" {
		sum, err := out.CopyInExpect(c.cachePath, rel, 0o644, c.sha256)
		if err != nil {
			return "", fmt.Errorf("%s: %w", c.Name, err)
		}
		return sum, nil
	}
	return out.CopyIn(c.cachePath, rel, 0o644)
}

// ---- fetch (the download-and-cache path) ---------------------------------

// FetchEscrowCache downloads whatever a full-mode plan is still missing —
// release binaries + checksums for the running version, plus toolchain and (when
// enabled) reader source tarballs — into the escrow cache. Source tarballs are
// verified against the registry's pin and release zips against the release
// SHA-256SUMS.txt; a cached file that fails its check is reported, not replaced
// or deleted. It is the ONLY escrow path that touches the network, and
// is invoked explicitly (never while writing a bundle). Returns per-file results.
func (a *App) FetchEscrowCache(includeReaders bool, census Census, progress func(float64, string)) (map[string]any, error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	if progress == nil {
		progress = func(float64, string) {}
	}
	// The cache is written by this fetch: it is checked against the sources (by
	// real location) before anything is fetched or created.
	cache := a.escrowCacheDir(cfg)
	if err := a.Store.CheckOutsideSources(cache); err != nil {
		return nil, fmt.Errorf("escrow cache: %w", err)
	}
	releaseCache, err := a.Store.reserveOutputPath(cache)
	if err != nil {
		return nil, fmt.Errorf("escrow cache: %w", err)
	}
	defer releaseCache()
	if afterPathReserved != nil {
		afterPathReserved(cache)
	}
	version := appVersion
	if !looksLikeReleaseTag(version) {
		return nil, fmt.Errorf("this build reports version %q, not a release tag (vMAJOR.MINOR.PATCH) — release binaries can only be fetched for a tagged build; the bundle still ships whatever is already cached", version)
	}
	verDir := filepath.Join(cache, fsSafe(version))
	if err := os.MkdirAll(verDir, privateDirMode); err != nil {
		return nil, err
	}
	m := loadEscrowManifest()

	// Assemble the full download list: binaries+sums into verDir, source into cache.
	type dl struct {
		url, dest, sha256 string
		fromSums          bool // a release zip: its hash comes from the fetched SHA-256SUMS.txt
	}
	var list []dl
	type refusal struct{ file, msg string }
	var refused []refusal
	var zips []dl
	for _, c := range obeliskBinaryComponents(cache, version) {
		if c.Refused != "" {
			refused = append(refused, refusal{c.File, c.Refused})
			continue
		}
		if c.Present {
			continue
		}
		switch c.Kind {
		case "obelisk-sums":
			list = append(list, dl{url: c.URL, dest: filepath.Join(verDir, c.File)})
		default:
			zips = append(zips, dl{url: c.URL, dest: filepath.Join(verDir, c.File), fromSums: true})
		}
	}
	list = append(list, zips...) // the checksum file first, so each zip can be checked
	for _, c := range toolchainComponents(cache, m) {
		if c.Refused != "" {
			refused = append(refused, refusal{c.File, c.Refused})
			continue
		}
		if !c.Present {
			list = append(list, dl{url: c.URL, dest: c.dest(cache), sha256: c.sha256})
		}
	}
	if includeReaders {
		for _, c := range readerComponents(cache, m, census) {
			if c.Refused != "" {
				refused = append(refused, refusal{c.File, c.Refused})
				continue
			}
			if c.Present {
				continue
			}
			list = append(list, dl{url: c.URL, dest: c.dest(cache), sha256: c.sha256})
		}
	}

	var results []map[string]any
	fetched, failed := 0, 0
	for _, rf := range refused {
		results = append(results, map[string]any{"file": rf.file, "error": rf.msg})
		failed++
	}
	for i, d := range list {
		progress(float64(i)/float64(len(list)+1), "fetch: "+filepath.Base(d.dest))
		var err error
		if d.fromSums {
			sums, ok := readReleaseSums(filepath.Join(verDir, "SHA-256SUMS.txt"))
			want := sums[filepath.Base(d.dest)]
			if !ok || !validEscrowPin(want) {
				err = fmt.Errorf("%s: not downloaded because SHA-256SUMS.txt is missing or does not list it", filepath.Base(d.dest))
			} else {
				err = fetchEscrowFile(d.url, d.dest, want, true)
			}
		} else if d.sha256 == "" {
			// Only the release's own checksum file has no hash to check against.
			err = fetchEscrowFile(d.url, d.dest, "", false)
		} else {
			err = fetchEscrowArtifact(d.url, d.dest, d.sha256)
		}
		r := map[string]any{"file": filepath.Base(d.dest), "url": d.url}
		if err != nil {
			r["error"], failed = err.Error(), failed+1
		} else {
			fi, _ := os.Stat(d.dest)
			if fi != nil {
				r["bytes"] = fi.Size()
			}
			fetched++
		}
		results = append(results, r)
	}
	progress(1.0, "fetch: done")
	a.Store.Log("escrow", fmt.Sprintf("cache fetch %s — %d fetched, %d failed", version, fetched, failed))
	return map[string]any{"version": version, "fetched": fetched, "failed": failed, "results": results, "cache_dir": cache}, nil
}

// dest resolves a reader component's cache path (readers live at the cache root).
func (c escrowComponent) dest(cacheDir string) string { return filepath.Join(cacheDir, c.File) }

// fetchEscrowArtifact downloads a registry source tarball to dest (atomically
// via a .part file). want must be a well-formed SHA-256; without one nothing is
// requested. A file whose hash differs is deleted and refused.
func fetchEscrowArtifact(url, dest, want string) error {
	return fetchEscrowFile(url, dest, strings.TrimSpace(want), true)
}

// fetchEscrowFile is the download itself. pinned is false only for the running
// version's own release files, which the registry holds no hash for.
func fetchEscrowFile(url, dest, want string, pinned bool) error {
	if pinned && !validEscrowPin(want) {
		return fmt.Errorf("%s: no valid sha256 pin; the download was refused", filepath.Base(dest))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	if err := os.MkdirAll(filepath.Dir(dest), privateDirMode); err != nil {
		return err
	}
	out, err := createStage(dest, privateFileMode)
	if err != nil {
		return err
	}
	tmp := out.Name()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), resp.Body); err != nil {
		out.Close()
		_ = removeStage(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = removeStage(tmp)
		return fmt.Errorf("%s: %w", filepath.Base(dest), err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if pinned && !strings.EqualFold(got, want) {
		_ = removeStage(tmp)
		return fmt.Errorf("%s: checksum mismatch: got %s, want %s; the download was deleted", filepath.Base(dest), got, want)
	}
	return publishEscrowDownload(tmp, dest, got)
}

// publishEscrowDownload gives the downloaded stage tmp (content hash got) the
// name dest. The cache replaces only a file it downloaded itself, checked by
// identity against its record of what it downloaded; anything else at the name
// stays.
func publishEscrowDownload(tmp, dest, got string) error {
	dir, name := filepath.Dir(dest), filepath.Base(dest)
	downloads := readEscrowDownloads(dir)
	if fi, err := os.Lstat(dest); err == nil {
		rec, ok := downloads[name]
		id, ierr := ownFileIdentity(dest)
		if !ok || ierr != nil || !fi.Mode().IsRegular() || rec.ident() != id {
			_ = removeStage(tmp)
			return fmt.Errorf("%s is already in the cache folder and Obelisk did not download it; it was left as it is. Move it out of the folder to fetch it again", dest)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		_ = removeStage(tmp)
		return err
	}
	id, _ := stageIdentity(tmp)
	if err := renameReplacing(tmp, dest); err != nil {
		_ = removeStage(tmp)
		return err
	}
	downloads[name] = escrowDownload{Vol: id.vol, Idx: id.idx, SHA256: got}
	return writeEscrowDownloads(dir, downloads)
}

// escrowDownloadsFile records, in the cache folder, the files the cache
// downloaded, by identity, so it replaces only those.
const escrowDownloadsFile = ".obelisk-downloads.json"

type escrowDownload struct {
	Vol    uint64 `json:"vol"`
	Idx    uint64 `json:"idx"`
	SHA256 string `json:"sha256"`
}

func (d escrowDownload) ident() fileIdent { return fileIdent{vol: d.Vol, idx: d.Idx} }

func readEscrowDownloads(dir string) map[string]escrowDownload {
	m := map[string]escrowDownload{}
	if b, err := os.ReadFile(filepath.Join(dir, escrowDownloadsFile)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func writeEscrowDownloads(dir string, m map[string]escrowDownload) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, escrowDownloadsFile)
	tmp, err := writeStage(path, b, privateFileMode)
	if err != nil {
		return err
	}
	if err := renameReplacing(tmp, path); err != nil {
		_ = removeStage(tmp)
		return err
	}
	return nil
}

// looksLikeReleaseTag reports whether v is a vMAJOR… tag we can build release URLs
// from (dev builds default to "0.9.0-dev" with no leading v).
func looksLikeReleaseTag(v string) bool {
	v = strings.TrimSpace(v)
	return strings.HasPrefix(v, "v") && len(v) > 1
}

// fsSafe makes a version string safe as a path segment.
func fsSafe(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "dev"
	}
	r := strings.NewReplacer("/", "-", "\\", "-", ":", "-", " ", "-")
	return r.Replace(s)
}

// gunzipPeek is a tiny helper used by tests to confirm a tarball is a real gzip
// (kept here so the placeholder-vs-real distinction has a single definition).
func gunzipPeek(b []byte) bool {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return false
	}
	defer zr.Close()
	_, err = io.CopyN(io.Discard, zr, 1)
	return err == nil || err == io.EOF
}

// zipEntryCount is a small helper for tests/inspection of cached binary zips.
func zipEntryCount(path string) (int, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	return len(r.File), nil
}
