package main

// pipeline.go — configuration, keystores, scanning, planning, building.
// Restore doctrine: par2 -> gpg -> tar, always runnable by hand.

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const MinKeystores = 2

var MediaPresets = map[string]int64{
	"LTO8": 11_000_000_000_000, "LTO9": 16_500_000_000_000,
	"BD-R25": 23_000_000_000, "BD-R50": 46_000_000_000, "BD-R100": 92_000_000_000,
	"DVD-R": 4_300_000_000, "DVD-DL": 8_100_000_000,
	"HDD": 0, "CUSTOM": 0,
}

// ---- config ------------------------------------------------------------

type Config struct {
	StagingDir            string   `json:"staging_dir"`
	KeystorePaths         []string `json:"keystore_paths"`
	PrivateMedia          bool     `json:"private_media"` // encrypt the manifest written to media (hide filenames)
	DeleteTarAfterEncrypt bool     `json:"delete_tar_after_encrypt"`
	Par2Redundancy        int      `json:"par2_redundancy"`
	Par2ExtraArgs         string   `json:"par2_extra_args"`
	BufferGB              float64  `json:"buffer_gb"`
	BlockMB               int      `json:"block_mb"`
	ThrottleMbps          float64  `json:"throttle_mbps"` // 0 = unthrottled; caps writer-side MB/s (thermal control)
	BurnCommand           string   `json:"burn_command"`
	BurnVerifyMount       string   `json:"burn_verify_mount"`
	OpticalEcc            bool     `json:"optical_ecc"`     // note dvdisaster ECC as an intended extra layer on optical packages (docs + RESTORE.txt); par2 works regardless
	BurnEcc               string   `json:"burn_ecc"`        // dvdisaster disc-level ECC generated AFTER a burn verifies: "off" (default) | "rs02" | "rs03". Complement to par2; restore never requires it.
	BurnEccDevice         string   `json:"burn_ecc_device"` // optical device dvdisaster reads to compute the .ecc (e.g. /dev/sr0, H:); blank = derived from the burn command, else the layer is skipped
	BurnEccCarry          bool     `json:"burn_ecc_carry"`  // true = copy each disc's .ecc into the NEXT pending disc's staged folder (it rides on the next disc); false = keep it in staging
	VerifyDueMonths       int      `json:"verify_due_months"`
	RequiredCopies        int      `json:"required_copies"`                 // redundancy goal; fewer verified copies = under-protected
	FinalizeVerifyDays    int      `json:"finalize_verify_days"`            // finalize: every copy on the volume must have verified within this many days
	BufferPct             float64  `json:"buffer_pct"`                      // finalize: min % of the drive left free to seal — full drives die young
	SmartBlockFinalize    bool     `json:"smart_block_finalize"`            // finalize: block when SMART data exists and is failing/advisory
	BuildVerify           string   `json:"build_verify"`                    // integrity tier: "full" (contents + round-trip), "contents", or "none" (unproven, amber)
	RoutineVerifyLevel    string   `json:"routine_verify_level"`            // default routine re-verify level: "B" (full) or "C" (sample)
	BarcodeScheme         string   `json:"barcode_scheme"`                  // prefix for auto-assigned volume barcodes, e.g. "NSP" -> NSP-0001
	TapeTool              string   `json:"tape_tool"`                       // path to a tape-diagnostics CLI (itdt/tapeinfo/sg_logs/hp_ltt); blank = auto-probe PATH
	TapeDevice            string   `json:"tape_device"`                     // tape drive device path, e.g. \\.\Tape0, /dev/nst0, /dev/sg1; blank = per-OS default
	AuthToken             string   `json:"auth_token"`                      // bearer token required on every /api call when the server binds a non-localhost address (containers); env MNEMO_AUTH_TOKEN overrides
	DriftInformational    []string `json:"drift_informational_extensions"`  // muted in reconcile, excluded from alarm totals
	ScanHistoryRetained   int      `json:"scan_history_retained,omitempty"` // drive scans kept per drive (records and file lists); 0 = the default, 10
	VersionsRetained      int      `json:"versions_retained"`               // per-file retained content-version cap; 0 = unlimited (default). Capping forgets only the catalog pointer to old bytes, never the media.
	EscrowOnMedia         string   `json:"escrow_on_media"`                 // escrow bundle written onto each finalized volume: "full" | "binaries-only" | "off" (default binaries-only, for space)
	EscrowIncludeReaders  bool     `json:"escrow_include_readers"`          // include source tarballs of the format readers the census references (e.g. LibRaw)
	EscrowCacheDir        string   `json:"escrow_cache_dir"`                // where fetched release binaries + toolchain source are cached; blank = <data>/escrow-cache
	// UIMode is a PURELY PRESENTATIONAL preference — "how much do you want to see?":
	// "guided" (default; core journey only, advanced tools behind a reveal, a one-line
	// purpose on every screen), "standard" (full nav, advanced settings behind an
	// "Advanced" disclosure), or "complete" (everything visible, dense). It changes
	// visibility and verbosity ONLY — never data, never behavior; the server does not
	// branch on it.
	UIMode string            `json:"ui_mode"`
	Tools  map[string]string `json:"tools"`
	// ---- first-run setup interview (see setup.go) ----
	// SetupComplete is set once the interview is finished OR skipped; until then the
	// empty-catalog Home shows the interview instead of the cold-start checklist. The
	// three answers below are stored so the UI can scope itself to the user's world —
	// they never gate behavior, only presentation and defaults, and re-running setup
	// (Settings → "Run setup again") overwrites them.
	SetupComplete   bool     `json:"setup_complete"`
	DataKind        string   `json:"data_kind,omitempty"`        // photos|music|video|documents|mixed → starter template + vocabulary
	PrimaryLocation string   `json:"primary_location,omitempty"` // nas|scattered|both → default archive kind + which nav groups open
	BackupTargets   []string `json:"backup_targets,omitempty"`   // drives|nas|tape|optical|cloud → which target UI shows; the rest collapse
	// ---- performance / presentation preferences ----
	// HashAccel gates the catalog-internal BLAKE3 fast-compare hash computed
	// alongside SHA-256 in one read pass (scans, drift, dock). Default true; off
	// falls back to SHA-256-only (slower fast-compares, identical durability —
	// SHA-256 remains the ONLY on-media hash either way). See hashing.go.
	HashAccel      bool   `json:"hash_accel"`
	UpdateCheck    bool   `json:"update_check"`              // show a "check the releases page" reminder card; never auto-downloads or phones home
	LabelSize      string `json:"label_size,omitempty"`      // default printable label size, "W H" (e.g. "2.25in 1.25in")
	DefaultProfile string `json:"default_profile,omitempty"` // protection profile assigned to a new archive; blank = the built-in 3-2-1 default
	// ---- app-state backup (see appbackup.go) ----
	// Optional gentle continuity: when AutoExportCadence is "daily" or "weekly" and
	// AutoExportDir is set, the app writes one app-backup bundle per period into that
	// folder (keys never included). Default off. Shown in "Where your data lives".
	AutoExportDir     string `json:"auto_export_dir,omitempty"`
	AutoExportCadence string `json:"auto_export_cadence,omitempty"` // "off" (default) | "daily" | "weekly"
}

// UI mode values (purely presentational).
const (
	UIModeGuided   = "guided"
	UIModeStandard = "standard"
	UIModeComplete = "complete"
)

func defaultConfig() Config {
	// Defaults are the ARCHIVAL preset: full build-verify, 10% par2, routine level
	// B, 12-month verify window (read-back is always on).
	return Config{DeleteTarAfterEncrypt: true, Par2Redundancy: 10, Par2ExtraArgs: "-t0", BufferGB: 8, BlockMB: 64,
		VerifyDueMonths: 12, RequiredCopies: 2, FinalizeVerifyDays: 30, BufferPct: 5, SmartBlockFinalize: true,
		BuildVerify: "full", RoutineVerifyLevel: "B", BarcodeScheme: "NSP", DriftInformational: []string{".xmp"},
		EscrowOnMedia: EscrowBinariesOnly, UIMode: UIModeGuided, HashAccel: true, LabelSize: "2.25in 1.25in",
		Tools: map[string]string{}}
}

// buildVerifyMode normalises the configured build-verification tier to one of
// full / contents / none (archival correctness is the default for blank/legacy).
func (cfg Config) buildVerifyMode() string { return normBuildVerify(cfg.BuildVerify) }

const fastBuildWarning = "FAST build: stage-vs-source and decrypt round-trip verification were SKIPPED — this package's contents and decryptability are UNPROVEN."

type App struct {
	DataDir string
	Store   *Store
	// Perf is the live transfer meter behind the Performance strip. It has its OWN
	// mutex and never touches the catalog lock, so /api/perf can't contend with jobs.
	Perf *PerfMeter

	awake keepAwake // keeps the PC awake while jobs run (keepawake.go)

	// Preflight cache: the tool-version checks shell out to tar/gpg/par2, and a
	// cold tool (notably gpg spawning its agent on Windows) can take many seconds.
	// Both the Settings view and the periodic status lamp call Preflight, so a
	// slow probe used to hang the UI; a short single-flight cache + per-tool
	// timeout keep it snappy. See Preflight / toolVersionLine.
	// autoExportFailed is the last automatic app-backup failure written to the
	// event log (period file and reason), so an hourly retry logs it once.
	autoExportFailed string
	// autoExportDone is the period file this process has written, or checked and had
	// the drive confirm.
	autoExportDone string
	pfMu           sync.Mutex
	pfAt           time.Time
	pfVal          map[string]any
	// Per-instance test seams; nil in production. Configure only before use.
	keystoreReadFile         func(string) ([]byte, error)
	keystoreMutationObserver func(string)
	configMu                 sync.Mutex
	configIO                 configHooks
	// swap holds every catalog edit while a restore or a data folder move swaps
	// the catalog (swapgate.go).
	swap swapGateState
	// The system folder dialog (syspicker.go): listenLoopback is set once at start,
	// before the server serves; the func fields are test seams, nil in production.
	listenLoopback bool
	picker         pickerState
	pickerFactsFn  func() pickerFacts
	pickerRun      func(ctx context.Context, tool string, file bool, start string) (string, error)
	// interrupted is the notice about a restore that did not finish, until the user
	// has dealt with it (restore_notice.go).
	interrupted atomic.Pointer[restoreNote]
	// duringSwap is a test seam: nil in production. It runs once a restore or a
	// move holds the catalog, before anything is copied.
	duringSwap func(what string)
	// upgradeStep is a test seam: nil in production. The first start's catalog
	// upgrade tells it each step as it starts (catalog_upgrade.go).
	upgradeStep func(step string)
	burnWaits   burnWaits    // waits for a burned disc to be readable (burn_disc.go)
	checkSeq    atomic.Int64 // orders checks against burns (burn_hold.go)
}

func (a *App) configPath() string { return filepath.Join(a.DataDir, "config.json") }

// ---- tools ---------------------------------------------------------------

func (a *App) tool(name string) (string, error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return "", cfgErr
	}
	return resolveConfigTool(name, cfg)
}

// Resolve from a previously validated snapshot; optional probes must not swallow a new config read.
func resolveConfigTool(name string, cfg Config) (string, error) {
	if p := cfg.Tools[name]; p != "" {
		// A configured path must name this tool; one naming another program is
		// never run (a missing file still falls back to PATH below).
		if err := checkToolPath(name, p, false); err != nil {
			return "", err
		}
		if _, err := os.Stat(p); err == nil {
			return resolveProgram(p)
		}
	}
	if _, err := exec.LookPath(name); err != nil {
		return "", fmt.Errorf("required tool %q not found — see Preflight for install hints", name)
	}
	return resolveProgram(name)
}

// toolVersionLine runs "<path> --version" but STOPS WAITING after a short
// timeout, returning the first output line (or "" if it is slow/errored). A cold
// tool can take many seconds the first time — notably gpg spawning its agent and
// dirmngr on Windows, whose children inherit the output pipe so even killing the
// parent (CommandContext) does not return promptly. So we don't rely on killing
// it: we read the result in a goroutine and give up waiting on a timer, letting
// the harmless probe finish in the background. The "ok"/"found" status comes from
// LookPath, so a missing version string is cosmetic and fills in once warm.
func toolVersionLine(path string) string {
	ch := make(chan string, 1) // buffered: the goroutine never blocks even if we stop waiting
	go func() {
		v, err := helperCommand(path, "--version").CombinedOutput()
		if err != nil {
			ch <- ""
			return
		}
		ch <- strings.SplitN(strings.TrimSpace(string(v)), "\n", 2)[0]
	}()
	select {
	case line := <-ch:
		return line
	case <-time.After(3 * time.Second):
		return ""
	}
}

// detectLTFSMountsBounded caps LTFS detection so a slow volume probe can never
// hang Preflight; LTFS presence is informational and never affects readiness.
func detectLTFSMountsBounded(d time.Duration) []string {
	ch := make(chan []string, 1)
	go func() { ch <- detectLTFSMounts() }()
	select {
	case m := <-ch:
		return m
	case <-time.After(d):
		return nil
	}
}

// Preflight reports tool/keystore/media readiness, cached briefly and computed
// single-flight so the Settings view and the 20s status lamp never both stall on
// a slow tool probe.
func (a *App) Preflight() map[string]any {
	if _, err := a.LoadConfig(); err != nil {
		return map[string]any{"ok": false, "ready": false, "error": err.Error()}
	}
	a.pfMu.Lock()
	defer a.pfMu.Unlock()
	if a.pfVal != nil && time.Since(a.pfAt) < 8*time.Second {
		return a.pfVal
	}
	a.pfVal, a.pfAt = a.computePreflight(), time.Now()
	return a.pfVal
}

// preflightReady says whether the status lamp reads ready. tar and par2 are always
// needed. gpg and the keystores are needed only when encryption is in use.
func preflightReady(tar, par2, gpg, encryptionInUse, keystoresOK bool) bool {
	if !tar || !par2 {
		return false
	}
	if !encryptionInUse {
		return true
	}
	return gpg && keystoresOK
}

// encryptionInUse is true when keystores are configured, or an encrypted package
// or a key is on record.
func (a *App) encryptionInUse(cfg Config) bool {
	if len(cfg.KeystorePaths) > 0 {
		return true
	}
	if a.Store == nil {
		return false
	}
	if len(a.Store.KeyMetas()) > 0 {
		return true
	}
	for _, c := range a.Store.Chunks(0) {
		if c.Encrypted {
			return true
		}
	}
	return false
}

func (a *App) computePreflight() map[string]any {
	cfg, err := a.LoadConfig()
	if err != nil {
		return map[string]any{"ok": false, "ready": false, "error": err.Error()}
	}
	out := map[string]any{}
	hints := []string{}
	allOK := true
	for name, hint := range map[string]string{
		"tar":  "Windows 10+ ships tar.exe (bsdtar) natively; Linux/macOS preinstalled.",
		"gpg":  "Windows: install Gpg4win (gpg4win.org). Linux: apt install gnupg. macOS: brew install gnupg.",
		"par2": "Windows: choco install par2cmdline. Linux: apt install par2. macOS: brew install par2.",
	} {
		p, err := resolveConfigTool(name, cfg)
		item := map[string]any{"ok": err == nil, "path": p}
		if err == nil {
			if line := toolVersionLine(p); line != "" {
				item["version"] = line
			}
		} else {
			hints = append(hints, name+": "+hint)
			allOK = false
		}
		out[name] = item
	}
	ks := a.KeystoreStatus()
	out["keystores"] = ks
	inUse := a.encryptionInUse(cfg)
	out["encryption_in_use"] = inUse
	// LTFS tape detection is purely informational — it NEVER affects "ok". Absence
	// just means "no tape mounted"; HDD and optical need no LTFS. Bounded by a
	// timeout so a slow volume probe can never hang Preflight.
	ltfs := detectLTFSMountsBounded(3 * time.Second)
	out["ltfs"] = map[string]any{"mounted": len(ltfs) > 0, "mounts": ltfs}
	// smartctl (drive-mortality signals) is OPTIONAL — informational only, never
	// affects "ok". Present = the Media health card lights up on volumes; absent =
	// the feature hides behind an install hint. It complements hash verification.
	sp, serr := resolveConfigTool("smartctl", cfg)
	smart := map[string]any{"ok": serr == nil, "path": sp}
	if serr != nil {
		smart["hint"] = smartInstallHint
	}
	out["smartctl"] = smart
	// ffprobe (FFmpeg) — OPTIONAL and informational; never affects "ok". Present =
	// audio/video files get a created date + duration read during ingest (so a
	// musician's or filmmaker's library clusters into sessions by date the way a
	// photographer's does via EXIF); absent = those fields stay empty, ingest still
	// succeeds. It complements, never replaces, hash verification.
	fp, ferr := resolveConfigTool("ffprobe", cfg)
	ffprobe := map[string]any{"ok": ferr == nil, "path": fp}
	if ferr != nil {
		ffprobe["hint"] = ffprobeInstallHint
	}
	out["ffprobe"] = ffprobe
	// dvdisaster (disc-level ECC) — OPTIONAL and informational; never affects "ok".
	// Present = the Burn tab can auto-generate a per-disc .ecc after verify; absent =
	// the feature hides behind an install hint. It complements par2, never replaces it.
	dp, derr := resolveConfigTool("dvdisaster", cfg)
	dvd := map[string]any{"ok": derr == nil, "path": dp}
	if derr != nil {
		dvd["hint"] = dvdisasterInstallHint
	}
	out["dvdisaster"] = dvd
	// stenc (drive-level tape AES) — OPTIONAL, Linux only, informational; never
	// affects "ok". Present = the Tape Drive panel can read/manage the drive key;
	// absent (or non-Linux) = hidden behind an OS-aware hint. It is OUTSIDE the gpg
	// restore story — awareness, not dependence.
	out["stenc"] = a.stencStatus(cfg)
	// Tape diagnostics tool (ITDT / tapeinfo / sg_logs / HPE L&TT) — OPTIONAL and
	// informational; never affects "ok". Reads drive health only.
	out["tape_tool"] = a.tapeToolStatus(cfg)
	out["ok"] = allOK && ks["ok"].(bool)
	// "ready" is what the status lamp shows: keystores and gpg only count when
	// encryption is in use. "ok" keeps its meaning (all tools and keystores).
	toolOK := func(name string) bool { m, _ := out[name].(map[string]any); b, _ := m["ok"].(bool); return b }
	ksOK, _ := ks["ok"].(bool)
	out["ready"] = preflightReady(toolOK("tar"), toolOK("par2"), toolOK("gpg"), inUse, ksOK)
	out["hints"] = hints
	return out
}

// ---- keystores -----------------------------------------------------------

type keystoreFile struct {
	// Marker is written on every save under the Obelisk tag. LegacyMarker is the
	// pre-rename Mnemosyne marker, ACCEPTED on read forever (see readStore and the
	// "Name compatibility" section in ARCHITECTURE.md). A file is a valid keystore
	// if EITHER is 1.
	Marker       int `json:"obelisk_keystore,omitempty"`
	LegacyMarker int `json:"mnemosyne_keystore,omitempty"`
	// SchemaVersion is stamped on every write (absent/0 on legacy keystores, which
	// are structurally identical). Keys is append-only; entries tolerate being absent.
	SchemaVersion int              `json:"schema_version"`
	Keys          []map[string]any `json:"keys"`
}

func readStore(path string) (*keystoreFile, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &keystoreFile{Marker: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	var ks keystoreFile
	if err := json.Unmarshal(b, &ks); err != nil || (ks.Marker != 1 && ks.LegacyMarker != 1) {
		return nil, fmt.Errorf("not an Obelisk keystore: %s", path)
	}
	if ks.SchemaVersion > currentSchemaVersion {
		return nil, fmt.Errorf("keystore %s was written by a newer Obelisk (schema v%d > v%d) — upgrade the app before writing keys", path, ks.SchemaVersion, currentSchemaVersion)
	}
	return &ks, nil
}

func writeStore(path string, ks *keystoreFile) error {
	return writeStoreObserved(path, ks, nil)
}

// Observe the actual mutation boundary, before even creating a parent directory.
func writeStoreObserved(path string, ks *keystoreFile, observe func(string)) error {
	if observe != nil {
		observe(path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	ks.Marker, ks.SchemaVersion = 1, currentSchemaVersion
	b, _ := json.MarshalIndent(ks, "", "  ")
	tmp, err := writeStage(path, b, 0o600)
	if err != nil {
		return err
	}
	if err := renameReplacing(tmp, path); err != nil {
		// The staged copy holds key material; do not leave it beside the keystore.
		_ = removeStage(tmp)
		return err
	}
	return nil
}

func (a *App) KeystoreStatus() map[string]any {
	cfg, err := a.LoadConfig()
	if err != nil {
		return map[string]any{"ok": false, "reason": err.Error(), "min_required": MinKeystores, "stores": []map[string]any{}}
	}
	st := a.keystoreStatus(cfg.KeystorePaths, false)
	if a.Store != nil {
		if missing := a.keysCopiesNeedMissing(); len(missing) > 0 {
			st["copy_keys_missing"] = missing
		}
	}
	return st
}

// GenerateKey makes a new key and saves it to every keystore as one locked key
// change (keystore_lock.go). The key is returned, and so acknowledged, only once
// every keystore has been written and read back holding it; a key that reached
// only some of them is reported as not issued, and nothing is encrypted with it.
// Generation keeps the first-use workflow: a keystore file that does not exist
// yet is created. Ordinary sync never treats absence as enrollment.
func (a *App) GenerateKey(note string) (ref, passphrase, fpr string, err error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return "", "", "", cfgErr
	}
	paths := append([]string(nil), cfg.KeystorePaths...)
	// Checked first without the lock, so a set that will be refused is refused
	// before anything (a folder, a lock file) is made; checked again under it.
	if st := a.settledKeystoreStatus(paths, true); !st["ok"].(bool) {
		return "", "", "", fmt.Errorf("keystore requirement not met: %s", st["reason"])
	}
	// A keystore's folder may have become a source since it was configured.
	releaseKeystores, relErr := a.Store.reserveOutputFiles(paths)
	if relErr != nil {
		return "", "", "", relErr
	}
	defer releaseKeystores()
	unlock, lockErr := lockKeystores(paths, true)
	if lockErr != nil {
		return "", "", "", lockErr
	}
	defer unlock()
	for _, p := range paths {
		if _, e := a.recoverKeystore(p); e != nil {
			return "", "", "", e
		}
	}
	// Checked with the lock held, so nothing changes the keystores between this
	// check and the writes below.
	st := a.keystoreStatus(paths, true)
	if !st["ok"].(bool) {
		return "", "", "", fmt.Errorf("keystore requirement not met: %s", st["reason"])
	}
	stores := make([]*keystoreFile, 0, len(paths))
	for _, p := range paths {
		ks, e := a.readExistingKeystore(p, true)
		if e != nil {
			return "", "", "", e
		}
		stores = append(stores, ks)
	}
	raw := make([]byte, 36)
	if _, err = rand.Read(raw); err != nil {
		return "", "", "", err
	}
	pass := base64.RawURLEncoding.EncodeToString(raw) // 288-bit
	rb := make([]byte, 4)
	if _, err = rand.Read(rb); err != nil {
		return "", "", "", err
	}
	newRef := "K-" + strings.ToUpper(hex.EncodeToString(rb))
	for _, ks := range stores {
		if keyRefs(ks)[newRef] {
			return "", "", "", fmt.Errorf("a generated key reference is already in use; try again")
		}
	}
	sum := sha256.Sum256([]byte(pass))
	newFpr := hex.EncodeToString(sum[:])
	rec := map[string]any{"key_ref": newRef, "algorithm": "GPG-AES256", "passphrase": pass,
		"created_at": time.Now().UTC().Format(time.RFC3339), "note": note}
	for i, p := range paths {
		ks := stores[i]
		ks.Keys = append(ks.Keys, rec)
		if e := a.publishKeystore(p, ks); e != nil {
			return "", "", "", fmt.Errorf("the new key was not saved to every keystore, so it was not issued: %w", e)
		}
	}
	// Acknowledged only when every keystore, read again, holds it.
	if e := a.keystoresHoldRef(paths, newRef); e != nil {
		return "", "", "", fmt.Errorf("the new key was not saved to every keystore, so it was not issued: %w", e)
	}
	a.Store.AddKeyMeta(KeyMeta{Ref: newRef, Fingerprint: newFpr, Note: note, CreatedAt: time.Now().UTC()})
	return newRef, pass, newFpr, nil
}

// keystoresHoldRef checks that every keystore in paths can be read and holds
// ref, under one secret across them.
func (a *App) keystoresHoldRef(paths []string, ref string) error {
	var pass string
	for _, p := range paths {
		ks, err := a.readExistingKeystore(p, false)
		if err != nil {
			return err
		}
		found := false
		for _, k := range ks.Keys {
			if k["key_ref"] != ref {
				continue
			}
			secret := k["passphrase"].(string) // validated by readExistingKeystore
			if pass != "" && secret != pass {
				return fmt.Errorf("keystores hold conflicting secret material for the key; reconcile them first")
			}
			pass, found = secret, true
		}
		if !found {
			return fmt.Errorf("keystore %s does not hold the key; reconnect it and run key sync", p)
		}
	}
	return nil
}

// Passphrase tolerates unavailable replicas for offline recovery, but checks
// every readable, valid participant for ambiguity in the requested reference.
// The earlier copy a crash may have left beside a keystore (keys.json.prev) is
// read too, so a key is found while any one file holding it can be read.
// Success proves availability, not complete replica consistency.
func (a *App) Passphrase(ref string) (string, error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return "", cfgErr
	}
	var pass string
	found := false
	for _, p := range cfg.KeystorePaths {
		for _, file := range []string{p, p + keystorePrevSuffix} {
			if file != p {
				if _, err := os.Lstat(file); err != nil {
					continue
				}
			}
			ks, err := a.readExistingKeystore(file, false)
			if err != nil {
				continue
			}
			for _, k := range ks.Keys {
				if k["key_ref"] != ref {
					continue
				}
				secret := k["passphrase"].(string) // validated by readExistingKeystore
				if found && pass != secret {
					return "", fmt.Errorf("conflicting secret material for the requested key; reconcile the keystores before recovery")
				}
				pass, found = secret, true
			}
		}
	}
	if !found {
		return "", fmt.Errorf("requested key not found in any readable valid keystore")
	}
	return pass, nil
}

// mergeReadableKeystores reads every keystore in paths with the strict reader
// and checks they merge, returning what was read. withPrev also reads the
// earlier copy an interrupted write left beside a keystore (which recovery
// merges in), standing in for a keystore that cannot be read without it.
func (a *App) mergeReadableKeystores(paths []string, withPrev bool) ([]*keystoreFile, error) {
	stores := make([]*keystoreFile, 0, len(paths))
	for _, p := range paths {
		ks, err := a.readExistingKeystore(p, false)
		if withPrev {
			if _, serr := os.Lstat(p + keystorePrevSuffix); serr == nil {
				prev, perr := a.readExistingKeystore(p+keystorePrevSuffix, false)
				if perr != nil {
					return nil, fmt.Errorf("keystore %s has an earlier copy from an interrupted write that cannot be read; keep both files and restore by hand: %w", p, perr)
				}
				if err != nil {
					ks, err = prev, nil
				} else {
					stores = append(stores, prev)
				}
			}
		}
		if err != nil {
			return nil, err
		}
		stores = append(stores, ks)
	}
	if _, err := mergeKeystores(stores); err != nil {
		return nil, err
	}
	return stores, nil
}

// KeySyncReport is what a key sync did: the keys it added to each keystore
// (by reference, never by secret) and any interrupted write it finished.
type KeySyncReport struct {
	KeyCount  int           `json:"key_count"`
	Added     []KeySyncDiff `json:"added"`
	Recovered []string      `json:"recovered"`
}

// KeySyncDiff names the keys one keystore lacked before the sync.
type KeySyncDiff struct {
	Keystore string   `json:"keystore"`
	Keys     []string `json:"keys"`
}

// SyncKeystores is syncKeystores, reporting the number of keys.
func (a *App) SyncKeystores() (int, error) {
	r, err := a.syncKeystores()
	return r.KeyCount, err
}

// syncKeystores brings every keystore to the union of their keys, as one locked
// key change (keystore_lock.go): read, check, merge, write each one and read it
// back, with no other key change able to run in between. A merge never drops a
// key; keystores that disagree keep the union and the report names what each
// lacked. Two different secrets under one reference cannot both be kept, so that
// refuses and nothing is written. Publication is sequential: a failure partway
// leaves the earlier keystores updated, never short of a key they held.
func (a *App) syncKeystores() (KeySyncReport, error) {
	var rep KeySyncReport
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return rep, cfgErr
	}
	paths := append([]string(nil), cfg.KeystorePaths...)
	if len(paths) == 0 {
		return rep, fmt.Errorf("no keystores configured for synchronization")
	}
	// A read-only check first, so a set that will be refused (a keystore missing,
	// invalid or in conflict) is refused before anything is made. The same checks
	// are made again with the lock held, which is what the writes rely on.
	if err := settledKeystoreCheck(paths, func() error {
		_, err := a.mergeReadableKeystores(paths, true)
		return err
	}); err != nil {
		return rep, err
	}
	// A keystore's folder may have become a source since it was configured.
	releaseKeystores, err := a.Store.reserveOutputFiles(paths)
	if err != nil {
		return rep, err
	}
	defer releaseKeystores()
	unlock, err := lockKeystores(paths, false)
	if err != nil {
		return rep, err
	}
	defer unlock()
	for _, p := range paths {
		done, err := a.recoverKeystore(p)
		if err != nil {
			return rep, err
		}
		if done {
			rep.Recovered = append(rep.Recovered, p)
		}
	}
	stores, err := a.mergeReadableKeystores(paths, false)
	if err != nil {
		return rep, err
	}
	out, _ := mergeKeystores(stores)
	all := keyRefs(out)
	for i, p := range paths {
		have := keyRefs(stores[i])
		var missing []string
		for ref := range all {
			if !have[ref] {
				missing = append(missing, ref)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			rep.Added = append(rep.Added, KeySyncDiff{Keystore: p, Keys: missing})
		}
	}
	for i, p := range paths {
		if sameKeyRecords(stores[i].Keys, out.Keys) {
			continue // already the union, in order: nothing to write
		}
		if err := a.publishKeystore(p, &keystoreFile{Marker: 1, Keys: out.Keys}); err != nil {
			return rep, fmt.Errorf("keystore synchronization publication failed; earlier participants may already have been updated: %w", err)
		}
	}
	rep.KeyCount = len(out.Keys)
	if len(rep.Added) > 0 {
		var parts []string
		for _, d := range rep.Added {
			parts = append(parts, fmt.Sprintf("%s lacked %s", d.Keystore, strings.Join(d.Keys, ", ")))
		}
		a.Store.Log("keys", "key sync: keystores disagreed; kept the union ("+strings.Join(parts, "; ")+")")
	}
	return rep, nil
}

// ---- scanning --------------------------------------------------------------

// ScanProblem is one file the scan could not catalog, kept instead of silently
// dropped so the scan/job result can tell the operator exactly what was skipped and
// why. Kind ∈ walk|stat|hash|unsupported: a WalkDir traversal error, a failed
// os.Stat, a failed content hash (e.g. unreadable/locked), or a non-regular file.
type ScanProblem struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Err  string `json:"err"`
}

func (a *App) ScanFolder(collectionID int, root string, progress func(float64, string)) (count int, problems []ScanProblem, err error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return 0, nil, cfgErr
	}
	// SOURCE READ-ONLY: scanning only WalkDir-traverses and hashes (os.Open
	// O_RDONLY via hashFileHex). It registers `root` as a source root and writes
	// nothing back into it — the catalog is the only thing mutated.
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return 0, nil, fmt.Errorf("not a readable folder: %s", root)
	}
	// Batch catalog writes for the duration of the scan (idempotent re-run).
	a.Store.BeginBatch()
	defer endBatchInto(a.Store, &err)
	a.Store.SetVersionsRetained(cfg.VersionsRetained) // cap file-version history per config
	folder, err := a.Store.RegisterSource(collectionID, root)
	if err != nil {
		return 0, nil, err
	}

	// Problems are appended from both the WalkDir callback (single goroutine) and the
	// parallelHash workers (many), so guard the slice.
	var pmu sync.Mutex
	// problems is the named result (see the signature); it starts nil exactly as the
	// local declaration did, and every return statement below is unchanged.
	addProblem := func(path, kind, msg string) {
		kind = settledKind(root, path, kind)
		pmu.Lock()
		problems = append(problems, ScanProblem{Path: path, Kind: kind, Err: msg})
		pmu.Unlock()
	}

	var paths []string
	err = filepath.WalkDir(walkFrom(root), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			addProblem(p, "walk", err.Error()) // record the unreadable entry, keep scanning
			return nil
		}
		if !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return 0, problems, err
	}
	total := len(paths)
	var scanned int64         // files actually recorded (not merely enqueued)
	reg := a.formatRegistry() // extension → role, for media metadata on still images
	var recordMu sync.Mutex
	var recordErr error // the first file the catalog could not record
	parallelHashBelow(func(string) string { return root }, paths, func(d int) {
		progress(float64(d)/float64(total), progStats(0, 0, int64(d), int64(total), "hashing source files"))
	}, func(p, sha, b3 string, size int64, mtime time.Time) {
		if rel, e := filepath.Rel(root, p); e == nil {
			f, metaRead := sourceFile(reg, cfg, p, rel, File{CollectionID: collectionID, FolderID: folder.ID,
				SizeBytes: size, Hash: sha, Blake3: b3, ModTime: mtime}, true)
			if _, err := a.Store.UpsertScannedFile(f, metaRead); err != nil {
				recordMu.Lock()
				if recordErr == nil {
					recordErr = err
				}
				recordMu.Unlock()
				return
			}
			atomic.AddInt64(&scanned, 1)
		}
	}, addProblem)
	if recordErr != nil {
		return int(scanned), problems, fmt.Errorf("the catalog could not record a scanned file: %w", recordErr)
	}
	listAsUnsupported(problems)
	a.Store.Flush() // its error is the batch's: the caller's EndBatch reports the final write
	a.Store.Log("scan", fmt.Sprintf("archive %d: %s (%d files, %d problems)", collectionID, root, scanned, len(problems)))
	return int(scanned), problems, nil
}

// sourceFile completes the record of a source file that was just hashed: f holds
// its archive, folder, size, hashes and modification time. A scan and a rescan
// both make their records here, so the two give a file the same fields; a new
// field that comes from the file is set here. The role comes from the extension.
// With readMeta, the capture date and camera serial are read from the file: EXIF
// for images (one read of up to 1 MiB from the start), ffprobe for audio and
// video when available. Both are best-effort and empty on failure; the bool is
// true when they were read, so that what was found (or not) is what the file has.
func sourceFile(reg map[string]FormatEntry, cfg Config, path, rel string, f File, readMeta bool) (File, bool) {
	f.RelPath, f.HashAlg = filepath.ToSlash(rel), "SHA256"
	f.Role, _ = classifyRole(reg, rel)
	read := false
	if readMeta {
		f.ShotAt, f.CameraSerial, read = readMediaMeta(path, cfg)
	}
	return f, read
}

// scanFaultHook is a test-only fault-injection seam (nil in production): when set,
// parallelHash consults it per path and, if it returns a non-empty kind ("stat" or
// "hash"), reports that failure at the real classification branch instead of
// stat/hashing the file. It lets tests prove scan problems are surfaced without
// staging OS-specific unreadable files. See ScanProblem.
var scanFaultHook func(path string) string

// parallelHash hashes paths across a worker pool sized min(8, NumCPU). fn is
// called concurrently for each readable file with BOTH hashes computed in one
// read pass: sha256 (durable, on-media) and blake3 (fast, catalog-only) — callers
// must make fn safe (Store methods already lock). progress(done) fires every 25
// files and at the end. This is the shared pool used by scan, reconcile, and dock.
//
// An optional onProblem reporter (variadic so existing callers are unchanged)
// receives every file that could not be hashed — a failed os.Stat (kind "stat"), a
// non-regular file (kind "unsupported"), or a failed content read (kind "hash") —
// which the scan surfaces as ScanProblems instead of dropping. onProblem may be
// called concurrently; callers must make it safe.
func parallelHash(paths []string, progress func(done int), fn func(path, sha, b3 string, size int64, mtime time.Time), onProblem ...func(path, kind, msg string)) {
	parallelHashBelow(nil, paths, progress, fn, onProblem...)
}

// parallelHashBelow is parallelHash for files of source folders: rootOf names a
// file's folder, and a file now behind a link below it is not read.
func parallelHashBelow(rootOf func(path string) string, paths []string, progress func(done int), fn func(path, sha, b3 string, size int64, mtime time.Time), onProblem ...func(path, kind, msg string)) {
	report := func(path, kind, msg string) {
		if len(onProblem) > 0 && onProblem[0] != nil {
			onProblem[0](path, kind, msg)
		}
	}
	workers := runtime.NumCPU()
	if workers > 8 {
		workers = 8
	}
	if workers < 1 {
		workers = 1
	}
	total := len(paths)
	jobs := make(chan string)
	var done int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				fault := ""
				if scanFaultHook != nil {
					fault = scanFaultHook(p)
				}
				st, e := os.Stat(p)
				mode, link, le := lstatSource(p) // links are named, never followed
				switch {
				case fault == "stat":
					report(p, "stat", "injected stat failure")
				case link:
					report(p, "link", linkReason(p))
				case le != nil: // not identified: unread, and not followed
					report(p, "stat", le.Error())
				case rootOf != nil && belowLink(rootOf(p), p):
					report(p, "link", belowLinkReason)
				case e != nil:
					report(p, "stat", e.Error())
				case !mode.IsRegular():
					report(p, "unsupported", "not a regular file ("+st.Mode().String()+")")
				case fault == "hash":
					report(p, "hash", "injected hash failure")
				default:
					if sha, b3, e := hashSourceFile(p); e != nil {
						kind, why := readFailure(p, e)
						report(p, kind, why)
					} else {
						fn(p, sha, b3, st.Size(), st.ModTime().UTC())
					}
				}
				if n := atomic.AddInt64(&done, 1); progress != nil && (n%25 == 0 || int(n) == total) {
					progress(int(n))
				}
			}
		}()
	}
	for _, p := range paths {
		jobs <- p
	}
	close(jobs)
	wg.Wait()
}

func hashFileHex(path string) (string, error) {
	// SOURCE READ-ONLY: os.Open is O_RDONLY. This is the ONLY way source files are
	// touched by scanning, drift rescan, and verification — read, hash, close.
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return hashReader(f)
}

// hashReader is the same SHA-256 as hashFileHex over an already-open reader — the
// one hash implementation, so a read-back through an authorized destination handle
// (DestRoot.HashRel) and a read-back by pathname cannot drift apart.
func hashReader(r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.CopyBuffer(h, r, make([]byte, 8<<20)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ---- planning ---------------------------------------------------------------

type PlanResult struct {
	Chunks    []*Chunk         `json:"chunks_created"`
	Oversized []map[string]any `json:"oversized_files_skipped"`
	Spanned   []map[string]any `json:"spanned_chunks"` // each: chunk, rel_path, size_bytes, media_required
	Payload   int64            `json:"payload_budget_bytes"`
	Staging   map[string]any   `json:"staging"`
	// Drive is set when the plan was made for a plugged-in drive: how the packages
	// together compare with that drive's free space.
	Drive *PlanDriveFit `json:"drive,omitempty"`
	// Warnings names what the plan left out; LeftOut counts those files.
	Warnings []string `json:"warnings,omitempty"`
	LeftOut  int      `json:"files_left_out,omitempty"`
}

// PlanDriveFit compares a drive plan's packages with the drive's free space. Each
// package is sized for the whole drive, so several packages usually do not fit
// together on it.
type PlanDriveFit struct {
	Path       string `json:"path"`
	Label      string `json:"label,omitempty"`
	FreeBytes  int64  `json:"free_bytes"`
	TotalBytes int64  `json:"total_bytes"`
	Packages   int    `json:"packages"`
	Fits       bool   `json:"fits"`
}

func (a *App) Plan(collectionID int, mediaKind string, targetGB float64, par2 int, encrypted bool, scopePrefix string) (*PlanResult, error) {
	return a.planSized(collectionID, mediaKind, targetGB, par2, encrypted, scopePrefix, false)
}

// planSized is Plan; with tarOverhead each file counts with its tar header and
// padding, used when a drive is the target and the packages must really fit it.
func (a *App) planSized(collectionID int, mediaKind string, targetGB float64, par2 int, encrypted bool, scopePrefix string, tarOverhead bool) (*PlanResult, error) {
	cost := func(f *File) int64 { return f.SizeBytes }
	if tarOverhead {
		cost = func(f *File) int64 { return tarCost(f.SizeBytes, f.RelPath) }
	}
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	if par2 <= 0 {
		par2 = a.effectiveIntegrity(collectionID, cfg).Par2Redundancy // archive override, else global preset
	}
	target := MediaPresets[mediaKind]
	if targetGB > 0 {
		target = int64(targetGB * 1e9)
	}
	if target <= 0 {
		return nil, fmt.Errorf("media_kind %s needs an explicit target_gb", mediaKind)
	}
	payload := int64(float64(target) / (1 + float64(par2)/100) * 0.985)

	coll := a.Store.Collection(collectionID)
	if coll == nil {
		return nil, fmt.Errorf("archive %d not found", collectionID)
	}
	files, err := collectFiles(a.Store.FilesOf(collectionID))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("archive has no cataloged files — scan a folder first")
	}
	// A file is "already backed up" only if it's chunked AND its current hash
	// still matches the chunked hash. A changed-hash file counts as unchunked so
	// this Plan re-backs-up the new version naturally (older chunk stays historical).
	backedHash, err := a.Store.ChunkedFileHashes(collectionID)
	if err != nil {
		return nil, err
	}
	folders := map[int]string{}
	for _, f := range a.Store.FoldersOf(collectionID) {
		folders[f.ID] = f.Path
	}

	byRoot := map[int][]*File{}
	var bigFiles []*File // exceed one medium -> each becomes a spanned chunk
	var linked []*File   // now links: left out, and named in the result
	seen := linkList{}
	for _, f := range files {
		if scopePrefix != "" {
			full := filepath.ToSlash(filepath.Join(folders[f.FolderID], filepath.FromSlash(f.RelPath)))
			if !underScopePrefix(full, scopePrefix) {
				continue // outside the selected folder-tree scope
			}
		}
		if bh, ok := backedHash[f.ID]; ok && (bh == "" || bh == f.Hash) {
			continue // genuinely backed up (or a legacy chunk with no recorded hash)
		}
		if root := folders[f.FolderID]; root != "" && seen.linked(root, f.RelPath) {
			linked = append(linked, f)
			continue
		}
		if cost(f) > payload {
			bigFiles = append(bigFiles, f)
			continue
		}
		byRoot[f.FolderID] = append(byRoot[f.FolderID], f)
	}

	warnings := linkAdvice(files, linked, folders)
	if len(linked) > 0 && len(byRoot) == 0 && len(bigFiles) == 0 {
		return nil, nothingButLinks(warnings)
	}

	namer := a.newPackageNamer(coll, planStem(coll.Name), "C")

	res := &PlanResult{Payload: payload, Warnings: warnings, LeftOut: len(linked)}
	fids := make([]int, 0, len(byRoot))
	for fid := range byRoot {
		fids = append(fids, fid)
	}
	sort.Ints(fids)
	for _, fid := range fids {
		group := byRoot[fid]
		sort.Slice(group, func(i, j int) bool { return group[i].RelPath < group[j].RelPath })
		var batch []ChunkFileRef
		var size, used int64 // size: file bytes; used: what they take in the package
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			c, err := a.Store.AddChunkErr(Chunk{CollectionID: collectionID, Name: namer.next(),
				Status: "PLANNED", MediaKind: mediaKind, TargetBytes: target, DataBytes: size,
				FileCount: len(batch), SrcRoot: folders[fid], HashAlg: "SHA256", Par2: par2,
				Encrypted: encrypted, Files: append([]ChunkFileRef{}, batch...)})
			if err != nil {
				return err
			}
			res.Chunks = append(res.Chunks, c)
			batch, size, used = nil, 0, 0
			return nil
		}
		for _, f := range group {
			if len(batch) > 0 && used+cost(f) > payload {
				if err := flush(); err != nil {
					return nil, err
				}
			}
			batch = append(batch, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
			size += f.SizeBytes
			used += cost(f)
		}
		if err := flush(); err != nil {
			return nil, err
		}
	}

	// Spanned chunks: one oversized file each, byte-split across several media
	// at write time. Segment plan here is an estimate (based on target_bytes);
	// BuildChunk finalizes it against the real payload size.
	sort.Slice(bigFiles, func(i, j int) bool { return bigFiles[i].RelPath < bigFiles[j].RelPath })
	for _, f := range bigFiles {
		est := f.SizeBytes + 4096 // ~tar overhead for a single file
		segs := planSegments(est, target)
		c, err := a.Store.AddChunkErr(Chunk{CollectionID: collectionID, Name: namer.next(),
			Status: "PLANNED", MediaKind: mediaKind, TargetBytes: target, DataBytes: f.SizeBytes,
			FileCount: 1, SrcRoot: folders[f.FolderID], HashAlg: "SHA256", Par2: par2,
			Encrypted: encrypted, Spanned: true, Segments: segs,
			Files: []ChunkFileRef{{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash}}})
		if err != nil {
			return nil, err
		}
		res.Chunks = append(res.Chunks, c)
		res.Spanned = append(res.Spanned, map[string]any{"chunk": c.Name, "rel_path": f.RelPath,
			"size_bytes": f.SizeBytes, "media_required": len(segs)})
	}

	// Staging peak is per-package (built one at a time, scratch reused), so the
	// binding constraint is the single largest package — computed via the shared
	// packageStagingPeak used by BuildChunk and /api/space-advice.
	staging := map[string]any{"staging_dir": cfg.StagingDir}
	if cfg.StagingDir != "" {
		if free, err := diskFree(cfg.StagingDir); err == nil {
			var peak int64
			for _, c := range res.Chunks {
				if p := packageStagingPeak(c.DataBytes, c.Par2, c.Encrypted, cfg.DeleteTarAfterEncrypt); p > peak {
					peak = p
				}
			}
			staging["free_bytes"] = free
			staging["peak_per_chunk_bytes"] = peak
			if peak > 0 {
				staging["chunks_stageable_concurrently"] = free / peak
			}
			if free < peak {
				staging["warning"] = "Staging free space cannot hold even one package build."
			}
		}
	}
	res.Staging = staging
	a.Store.Log("plan", fmt.Sprintf("archive %d -> %d package(s) on %s", collectionID, len(res.Chunks), mediaKind))
	return res, nil
}

// ---- building ------------------------------------------------------------

// Build-time fault-injection hooks. nil in production; only integration tests
// set them, to prove the verification stages actually catch a corrupted tar or
// a broken encryption step. buildAfterTarHook fires on the freshly written tar
// BEFORE stage verification; buildDecryptPassphraseHook rewrites the passphrase
// the crypt-verify decrypt uses (return a wrong one to simulate a corrupted
// encryption step). Guarded so a stray non-nil value can never affect a real
// build path — they are wired only from *_test.go in this package.
var (
	buildAfterTarHook          func(tarPath string)
	buildDecryptPassphraseHook func(pass string) string
	// buildSwapCrash stops a build at a step of putting it in place, as a crash
	// would: returning true there returns at once, with no cleanup.
	buildSwapCrash func(step string) bool
)

// buildUsesWindowsExternalTarHook lets a test exercise the OBX-006 containment on
// any platform by stating whether this build would construct the archive with the
// external tar helper on Windows. nil in production, where the answer is simply
// runtime.GOOS — same guarding rule as the fault-injection hooks above: it is wired
// only from *_test.go in this package, and a nil value (the only value a shipped
// binary ever has) means the real platform decides.
var buildUsesWindowsExternalTarHook func() bool

func buildUsesWindowsExternalTar() bool {
	if buildUsesWindowsExternalTarHook != nil {
		return buildUsesWindowsExternalTarHook()
	}
	// Packages are written by Obelisk's own tar writer (tarpkg.go), on every
	// platform, so no build runs the external tar this containment was for.
	return false
}

// windowsTarUnverifiedBuildRefusal is the operator-facing reason a Windows build at
// the "none" tier is refused. It says what to change, why the restriction exists, and
// — explicitly — that turning verification on does not make Unicode filenames work.
const windowsTarUnverifiedBuildRefusal = "refusing to build without content verification on Windows: " +
	"build verify is %q for this archive, and Windows builds temporarily require %q or %q. " +
	"The external tar this path uses can misread the member list in the host ANSI code page and " +
	"archive a DIFFERENT, similarly-named file while reporting success — café.txt requested, " +
	"cafÃ©.txt archived — and content verification is what catches that. " +
	"Set build verify to Contents or Full for this archive (or globally) and build again. " +
	"This is a temporary restriction on the Windows external-tar path (OBX-006); it does NOT fix " +
	"Unicode filename support, which still fails on this path with verification enabled."

// assertWindowsTarBuildVerifiable is the OBX-006 containment: on the Windows
// external-tar construction path, refuse a build whose EFFECTIVE tier switches off
// package-content verification.
//
// Why refusing is the conservative choice. verifyTarContents is the only thing that
// compares the archive's members against the catalog, and OBX-006 demonstrated this
// path can exit 0 having archived the wrong file. At the "none" tier nothing compares
// them, so a wrongly named package could be staged, written and read back — every one
// of those checks passing — and still not contain what the catalog says it does.
// Helper success, content verification, encryption round-trip and media read-back are
// four different guarantees; none substitutes for another, and only the second catches
// this.
//
// iv must be the normalised EFFECTIVE integrity for the archive being built, not a
// preset label and not a raw config string. Nothing here reads or rewrites saved
// settings: a refused build leaves the operator's global and per-archive configuration
// exactly as they set it.
//
// Deliberately narrow: it restricts the current Windows external-tar path, and asserts
// nothing about other platforms or about which tar binaries share the defect. It is not
// keyed off the helper's version string, and there is no bypass.
func assertWindowsTarBuildVerifiable(iv Integrity) error {
	if !buildUsesWindowsExternalTar() {
		return nil
	}
	if normBuildVerify(iv.BuildVerify) != BuildVerifyNone {
		return nil
	}
	return fmt.Errorf(windowsTarUnverifiedBuildRefusal,
		BuildVerifyNone, BuildVerifyContents, BuildVerifyFull)
}

// verifyTarContents streams the staged tar with Go's stdlib archive/tar reader
// (no extraction to disk, no external tool), hashes every regular-file member,
// and compares each against the catalog's source-file hash for that rel_path.
// It proves the package CONTAINS the source, byte-exact: any hash mismatch,
// missing source file, or unexpected extra member fails with the file named.
// A ChunkFileRef with an empty Hash (e.g. a hand-built chunk in a unit test)
// only has its presence checked — there is no source hash to compare against.
func verifyTarContents(tarPath string, files []ChunkFileRef) error {
	f, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer f.Close()
	want := make(map[string]string, len(files))
	for _, cf := range files {
		want[path.Clean(cf.RelPath)] = cf.Hash
	}
	seen := make(map[string]bool, len(files))
	tr := tar.NewReader(f)
	buf := make([]byte, 1<<20)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("stage verification: cannot read the staged tar (%v) — package is not a faithful archive", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue // directories, symlinks, etc. carry no cataloged source hash
		}
		name := path.Clean(strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./"))
		if name == bagPayloadManifestName {
			continue // the BagIt payload manifest is the first tar member, not a source file
		}
		exp, ok := want[name]
		if !ok {
			return fmt.Errorf("stage verification: package contains %q, which is not a cataloged member of this package (unexpected extra member)", name)
		}
		if seen[name] {
			return fmt.Errorf("stage verification: package contains %q more than once", name)
		}
		h := sha256.New()
		if _, err := io.CopyBuffer(h, tr, buf); err != nil {
			return fmt.Errorf("stage verification: reading %q from the tar: %w", name, err)
		}
		if exp != "" && hex.EncodeToString(h.Sum(nil)) != exp {
			return fmt.Errorf("stage verification: %s in the package does not match its source hash — the tar does not faithfully contain the source", name)
		}
		seen[name] = true
	}
	for rel := range want {
		if !seen[rel] {
			return fmt.Errorf("stage verification: source file %s is missing from the package", rel)
		}
	}
	return nil
}

// decryptRoundtripHash runs `gpg -d` on the ciphertext with stdout piped
// directly into a SHA-256 hasher — no plaintext ever lands on disk — and
// returns the hash of the decrypted stream. Used to prove the ciphertext
// actually decrypts back to the verified tar (compare against tar_hash).
func decryptRoundtripHash(gpgBin, ciphertext, pass string) (string, error) {
	s, err := newGpgSession(gpgBin)
	if err != nil {
		return "", err
	}
	defer s.close()
	cmd := helperCommand(gpgBin, s.decryptArgs(ciphertext)...)
	cmd.Stdin = strings.NewReader(pass)
	var errb strings.Builder
	cmd.Stderr = &errb
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	h := sha256.New()
	_, copyErr := io.CopyBuffer(h, pipe, make([]byte, 8<<20))
	waitErr := cmd.Wait()
	if waitErr != nil {
		return "", fmt.Errorf("gpg -d failed: %s", tail(errb.String(), 300))
	}
	if copyErr != nil {
		return "", copyErr
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// cloneChunkForBuild is a copy of c a build may change freely: its slices and
// maps are its own.
func cloneChunkForBuild(c *Chunk) *Chunk {
	nb := *c // its segments are replaced, never changed in place (SetChunkSegments)
	nb.BuildWarnings = append([]string(nil), c.BuildWarnings...)
	nb.Sidecars = map[string]string{}
	for k, v := range c.Sidecars {
		nb.Sidecars[k] = v
	}
	return &nb
}

// packageWorkKey names a package for claimWork.
func packageWorkKey(id int) string { return fmt.Sprintf("package:%d", id) }

// chunkCanBuild is whether a build may start: a package not yet staged, one whose
// build failed, or one whose copies all failed and whose staging is gone, which has
// no other way forward.
func chunkCanBuild(c *Chunk, staged bool) bool {
	if c.Adopted {
		return false // nothing to build it from: see adopted_build.go
	}
	return c.Status == "PLANNED" || c.Status == "FAILED" || chunkNeedsRestaging(c) && !staged
}

func chunkNeedsRestaging(c *Chunk) bool {
	return c.Status == "WRITTEN" && !c.Adopted && c.VerifiedCopyCount() == 0
}

// BuildChunk builds a package. A rebuild gives the package a new key and hash; each
// copy already on media keeps the ones it was written with.
func (a *App) BuildChunk(id int, progress func(float64, string), opts ...PackageWriteOptions) error {
	// A build works in stages of unrelated length, so its messages are tagged with
	// the stage (see progStep): no time is guessed from the bar, and par2's own
	// percentage is the one stage that gives a time left, for that stage.
	emit, stage := progress, "build"
	progress = func(p float64, msg string) { emit(p, progStep(stage, -1, msg)) }
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return cfgErr
	}
	c := a.Store.Chunk(id)
	if c == nil {
		return fmt.Errorf("package %d not found", id)
	}
	// One worker per package: a second build would clear the first one's folder.
	releasePackage, err := a.Store.claimWork(packageWorkKey(id), fmt.Sprintf("package %s is already being built, written or burned; wait for that job to finish", c.Name))
	if err != nil {
		return err
	}
	defer releasePackage()
	if err := adoptedBuildRefusal(c); err != nil {
		return err
	}
	staged := a.stagedPayloadPresent(c)
	if !chunkCanBuild(c, staged) {
		if chunkNeedsRestaging(c) {
			return fmt.Errorf("package %s is still staged; write it to a volume again instead of rebuilding", c.Name)
		}
		return fmt.Errorf("package %s is %s; only PLANNED/FAILED can build", c.Name, c.Status)
	}
	a.Store.pinCopyValues(c)
	// If this build fails, the package goes back to describing what it did before.
	overCopies := len(c.Copies) > 0
	for _, sg := range c.Segments {
		overCopies = overCopies || sg.VolumeID != 0 || sg.Dest != "" || sg.Status == "WRITTEN" || sg.Status == "VERIFIED"
	}
	oldVerifyOK, oldDest := c.VerifyOK, c.WrittenDest
	oldKey, oldEncHash, oldTarHash, oldEncBytes := c.KeyRef, c.EncHash, c.TarHash, c.EncBytes
	oldSegments := append([]Segment(nil), c.Segments...)
	oldSidecars := c.Sidecars
	notedFrom, noted := len(c.Copies), 0
	oldPrivate, oldBuildVerified := c.PrivateManifest, c.BuildVerified
	keepOld, buildCrashed := overCopies, false
	restoreOld := func() {
		if !keepOld {
			return
		}
		c.KeyRef, c.EncHash, c.TarHash, c.EncBytes = oldKey, oldEncHash, oldTarHash, oldEncBytes
		c.Sidecars = oldSidecars
		c.VerifyOK, c.WrittenDest = oldVerifyOK, oldDest
		a.Store.dropNotedTapes(c, notedFrom, noted)
		noted = 0
		c.PrivateManifest, c.BuildVerified = oldPrivate, oldBuildVerified
		_ = a.Store.SetChunkSegments(c, oldSegments)
	}
	if c.Encrypted {
		// An encrypted build does not start unless every keystore is present,
		// readable and in agreement: its key is issued only once it is in all of
		// them (GenerateKey), and a build must not begin on a set that cannot take
		// it. A first key is made with key generation (Keys), not by a build.
		if st := a.settledKeystoreStatus(cfg.KeystorePaths, false); !st["ok"].(bool) {
			return fmt.Errorf("refusing to encrypt: %s", st["reason"])
		}
	}
	// The EFFECTIVE integrity for this archive (its own override, else the global
	// preset), already normalised by effectiveIntegrity. Read here — before any tool
	// is resolved, any staging directory is made, any key is generated and any tar is
	// invoked — so the OBX-006 containment below decides on exactly the same value the
	// rest of the build then uses, rather than on a preset label or a raw config string.
	iv := a.effectiveIntegrity(c.CollectionID, cfg)
	if err := assertWindowsTarBuildVerifiable(iv); err != nil {
		return err
	}
	var gpgBin string
	if c.Encrypted {
		if gpgBin, err = a.tool("gpg"); err != nil {
			return err
		}
	}
	par2Bin, err := a.tool("par2")
	if err != nil {
		return err
	}
	if cfg.StagingDir == "" {
		return fmt.Errorf("staging_dir is not configured (Settings)")
	}
	if err := checkStagingExists(cfg.StagingDir); err != nil {
		return err
	}
	// Re-check at build time (config could have been hand-edited): the staging dir
	// is written into, by path and by the build tools, so it is held to the
	// destination guard's source check, by where it really is.
	if err := a.Store.CheckOutsideSources(cfg.StagingDir); err != nil {
		return err
	}
	// The encrypted payload is made in staging: never on a drive holding its key.
	keyNotice, err := a.checkKeyPlacement(c, cfg.StagingDir, cfg.KeystorePaths, packageWriteOptions(opts).AllowKeyDrive)
	if err != nil {
		return err
	}
	if keyNotice != "" {
		progress(0.01, keyNotice)
	}
	// A package with no files would build into a package with nothing in it. Checked
	// after the tools, keystores and key placement, so those refusals say what they are,
	// and before anything is made.
	if files, err := a.Store.ChunkFiles(c.ID); err != nil {
		return err
	} else if len(files) == 0 {
		return fmt.Errorf("package %s lists no files, so there is nothing to build. Nothing was changed", c.Name)
	} else if err := refuseLinkedPackage(c.SrcRoot, files); err != nil {
		if c.Status == "PLANNED" || c.Status == "FAILED" { // FAILED: its files can be planned again
			c.Status, c.Error = "FAILED", storedErrorText(err.Error())
			return errors.Join(err, a.Store.UpdateChunkErr(c))
		}
		return err
	}
	releaseStaging, err := a.Store.reserveOutputPath(cfg.StagingDir)
	if err != nil {
		return err
	}
	defer releaseStaging()
	if afterPathReserved != nil {
		afterPathReserved(cfg.StagingDir)
	}
	// Before the earlier build is cleared: a folder that cannot take the new one
	// must not lose the old one.
	if err := proveWriteAccess(cfg.StagingDir, "the staging folder"); err != nil {
		return err
	}
	work := filepath.Join(cfg.StagingDir, c.Name)
	if rel, err := filepath.Rel(cfg.StagingDir, work); err != nil || rel != filepath.Base(work) || rel == "." || rel == ".." {
		return fmt.Errorf("package name %q does not make a folder inside staging", c.Name)
	}
	// A crash while an earlier build was being put in place is undone first: the
	// build the catalog records goes back under its name. Nothing is removed.
	if err := recoverStagedSwap(work, oldSidecars, payloadName(c), oldEncHash); err != nil {
		return fmt.Errorf("putting the earlier build of %s back in staging: %w", c.Name, err)
	}
	// The build goes into a new folder of its own, so nothing from an earlier
	// build (its payload, par2 volumes, manifest, RESTORE.txt) can be shipped
	// beside this one's. The earlier build stays where it is, untouched and still
	// recorded, until this one has succeeded and verified; a build that fails
	// leaves it as it was.
	buildDir, err := os.MkdirTemp(cfg.StagingDir, "."+c.Name+".build-*")
	if err != nil {
		return err
	}
	buildMade, err := madeDir(buildDir)
	if err != nil {
		return err
	}
	placed := false
	defer func() {
		if !placed && !buildCrashed {
			_ = buildMade.Remove() // this build's own folder, by identity
		}
	}()
	oldStaged := c.StagedDir
	// The earlier build is kept, and the record put back, when the catalog
	// records it in place.
	keepOld = overCopies || (oldStaged == work && a.stagedPayloadPresent(c) && len(withoutRepairFiles(oldSidecars)) > 0)
	// Pre-flight against this ONE package's build peak (shared with /api/space-advice
	// so the pre-build advice and this refusal never disagree).
	if free, err := diskFree(cfg.StagingDir); err == nil {
		if need := packageStagingPeak(c.DataBytes, c.Par2, c.Encrypted, cfg.DeleteTarAfterEncrypt); free < need {
			restoreOld()
			return fmt.Errorf("not enough staging space: this package's build peaks at ~%.1f GB but %s has only %.1f GB free — staging is just a folder, point it at any drive with room (Settings)",
				float64(need)/1e9, cfg.StagingDir, float64(free)/1e9)
		}
	}

	setStatus := func(st, msg string) error {
		c.Status, c.Error = st, storedErrorText(msg)
		return a.Store.UpdateChunkErr(c)
	}
	// Interim status writes (BUILDING/FAILED) are best-effort: they're progress
	// signals, not durability guarantees, and losing one doesn't misrepresent the
	// medium. Only the terminal STAGED write is gated below.
	if overCopies {
		noted = a.Store.noteOldTapes(c, oldSegments)
	}
	_ = setStatus("BUILDING", "")
	fail := func(err error) error {
		c.StagedDir, c.Sidecars = "", nil // nothing of a failed build is recorded
		if keepOld {
			c.StagedDir = oldStaged // the earlier build, untouched
		}
		restoreOld()
		_ = setStatus("FAILED", err.Error())
		return err
	}

	// The build is worked out on a copy of the record. The catalog writes the
	// live record whole on any save, so nothing of this build reaches it until
	// the build is in place: a crash part-way leaves the record describing the
	// earlier build, whose files are untouched.
	nb := cloneChunkForBuild(c)

	tarPath := filepath.Join(buildDir, nb.Name+".tar")
	payloadPath := filepath.Join(buildDir, payloadName(nb)) // <name>.tar.gpg (ciphertext) when encrypted, <name>.tar (the tar itself) when not
	// Records name the files where they will be once this build is in place.
	placedPath := func(p string) string { return filepath.Join(work, filepath.Base(p)) }

	// Per-stage timing so the operator can see WHERE the build time goes.
	// Pipeline order and the parity-over-payload rule are unchanged.
	timings := map[string]float64{}
	var summary []string
	finish := func(name string, since time.Time, frac float64) {
		secs := time.Since(since).Seconds()
		timings[name] = round2(secs)
		summary = append(summary, fmt.Sprintf("%s %.1fs", name, secs))
		progress(frac, strings.Join(summary, " · "))
	}

	// build_verify doctrine: "full" (default) PROVES the two custody links that
	// were previously only fingerprinted — the tar contains the source byte-exact
	// (stage_verify) and the ciphertext decrypts back to the tar (crypt_verify).
	// "fast" skips both and records the honest amber warning. See buildVerifyMode.
	// The build-verify tier comes from this archive's EFFECTIVE integrity (its own
	// override, else the global preset), and the resulting attestation records the
	// full effective settings so the medium self-documents its assurance level.
	// iv was read at the top of this function, before anything was resolved or
	// created, so the OBX-006 containment there and the attestation here cannot
	// disagree about which tier this build ran at.
	mode := iv.BuildVerify
	bv := &BuildVerified{Mode: mode, Preset: iv.Preset, Par2Percent: nb.Par2,
		RoutineVerifyLevel: iv.RoutineVerifyLevel, VerifyDueMonths: iv.VerifyDueMonths, ReadbackAfterWrite: true}
	if mode == BuildVerifyNone {
		bv.Warning = fastBuildWarning
	}
	doContents := mode == BuildVerifyFull || mode == BuildVerifyContents
	doRoundtrip := mode == BuildVerifyFull

	// BagIt payload manifest, written to staging and made the FIRST member of the tar
	// (and, by writeBagItTags below, an identical sidecar on media). It lists the
	// source files as "sha256  relpath" over the ORIGINAL tree — so a reader can
	// stream-verify each member as it extracts, and the tree that comes out is
	// unchanged: this is one added description file at the tar root, never a restructure.
	manifestPath := filepath.Join(buildDir, bagPayloadManifestName)
	listed, err := a.Store.ChunkFiles(c.ID)
	if err != nil {
		return fail(err)
	}
	if err := writeNewFile(manifestPath, []byte(bagPayloadManifest(listed)), 0o644); err != nil {
		return fail(err)
	}

	progress(0.05, "tar…")
	t := time.Now()
	// SOURCE READ-ONLY: the source files are only read; the tar is written only to
	// tarPath in the (validated) staging dir. The manifest leads the archive, then
	// each catalogued file under its catalogued name (see tarpkg.go).
	if err := writePackageTar(tarPath, manifestPath, nb.SrcRoot, listed); err != nil {
		return fail(fmt.Errorf("writing the package tar: %w", err))
	}
	finish("tar", t, 0.28)
	if buildAfterTarHook != nil { // test-only fault injection between tar and hash
		buildAfterTarHook(tarPath)
	}

	t = time.Now()
	if nb.TarHash, err = hashFileHex(tarPath); err != nil {
		return fail(err)
	}
	finish("hash", t, 0.34)

	// (1) STAGE-VS-SOURCE — prove the package CONTAINS the source, byte-exact,
	// by stream-reading the tar and hashing every member against the catalog.
	// This runs before encryption (and before the tar may be deleted). "none"
	// skips it; contents stay unproven.
	if doContents {
		t = time.Now()
		if err := verifyTarContents(tarPath, listed); err != nil {
			return fail(err)
		}
		finish("stage_verify", t, 0.40)
		bv.Contents = true
		now := time.Now().UTC()
		a.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: true, Path: placedPath(tarPath),
			Note: fmt.Sprintf("stage_verify: %d member(s) byte-exact vs catalog source hashes", len(listed))})
	}

	var fpr string
	var chunkPass string // held to also encrypt the medium manifest when private
	if nb.Encrypted {
		progress(0.40, strings.Join(summary, " · ")+" · encrypt…")
		t = time.Now()
		ref, pass, keyFpr, gerr := a.GenerateKey("package " + nb.Name)
		if gerr != nil {
			return fail(gerr)
		}
		nb.KeyRef, fpr, chunkPass = ref, keyFpr, pass
		if err := gpgEncrypt(gpgBin, pass, payloadPath, tarPath); err != nil {
			return fail(err)
		}
		if nb.EncHash, err = hashFileHex(payloadPath); err != nil {
			return fail(err)
		}
		if st, err := os.Stat(payloadPath); err == nil {
			nb.EncBytes = st.Size()
		}
		finish("encrypt", t, 0.66)

		// (2) DECRYPT ROUND-TRIP — prove the ciphertext actually decrypts back to
		// the verified tar. gpg -d is piped straight into a SHA-256 hasher, so no
		// plaintext ever lands on disk; the result must equal tar_hash. Only the
		// full tier runs it; otherwise decryptability stays unproven.
		if doRoundtrip {
			t = time.Now()
			pass := chunkPass
			if buildDecryptPassphraseHook != nil { // test-only: simulate a corrupt encryption step
				pass = buildDecryptPassphraseHook(pass)
			}
			dh, derr := decryptRoundtripHash(gpgBin, payloadPath, pass)
			if derr != nil || dh != nb.TarHash {
				return fail(fmt.Errorf("ciphertext does not decrypt to the verified tar — encryption step corrupted"))
			}
			finish("crypt_verify", t, 0.72)
			bv.DecryptRoundtrip = true
			now := time.Now().UTC()
			a.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: true, Path: placedPath(payloadPath),
				Note: "crypt_verify: ciphertext decrypts to the verified tar (tar_hash matched)"})
		}
		// Delete the intermediate tar only after both proofs are done with it.
		if cfg.DeleteTarAfterEncrypt {
			_ = removeOwnedByID(nil, []fileIdent{buildMade.id}, buildDir, filepath.Base(tarPath), kindIntermediateTar)
		}
	} else {
		// No encryption requested: the tar IS the payload, and payloadName(nb) is
		// <name>.tar, so it already sits at payloadPath (== tarPath) — no rename,
		// no misleading .gpg suffix on the medium. enc_hash/enc_bytes describe
		// that tar as written to media.
		t = time.Now()
		nb.EncHash = nb.TarHash
		if st, err := os.Stat(payloadPath); err == nil {
			nb.EncBytes = st.Size()
		}
		finish("stage", t, 0.72)
		// A plaintext package has no encryption step to corrupt: its payload IS the
		// stage-verified tar, so the decrypt round-trip holds true by identity when
		// contents were proven. Left false when contents were not proven.
		if doRoundtrip {
			bv.DecryptRoundtrip = true
		}
	}

	progress(0.75, strings.Join(summary, " · ")+" · par2…")
	t = time.Now()
	stage = "par2"
	par2Say := func(f float64) {
		emit(0.75+0.15*f, progStep("par2", f, strings.Join(summary, " · ")+fmt.Sprintf(" · par2 %.0f%%", f*100)))
	}
	if err := runPar2CreateProgress(par2Bin, cfg.Par2ExtraArgs, nb.Par2,
		payloadPath+".par2", payloadPath, par2Say); err != nil {
		return fail(err)
	}
	stage = "build"
	finish("par2", t, 0.90)
	nb.BuildTimings = timings
	nb.BuildVerified = bv // build-time attestation, carried into the manifest below
	if nb.Spanned {
		// Finalize the segment plan against the real payload + par2 size now
		// that both exist, so the manifest/RESTORE.txt written below match.
		if err := a.finalizeSegments(nb, buildDir); err != nil {
			return fail(err)
		}
	}

	progress(0.92, "manifest")
	// Private media: the medium carries an ENCRYPTED manifest so filenames don't
	// leak off a lost tape. The staged plaintext manifest stays for local use;
	// medium-write paths skip it and ship the .gpg instead.
	// Once private, always private: some medium may hold a private copy that no record
	// still shows (a rebuild resets span segments), and seal and dock inventories
	// decide from this flag.
	nb.PrivateManifest = nb.Encrypted && (cfg.PrivateMedia || nb.PrivateManifest)
	if err := writeManifest(buildDir, nb, listed, fpr); err != nil {
		return fail(err)
	}
	if nb.PrivateManifest {
		manPlain := filepath.Join(buildDir, nb.Name+".manifest.json")
		if err := gpgEncrypt(gpgBin, chunkPass, manPlain+".gpg", manPlain); err != nil {
			return fail(fmt.Errorf("encrypting private manifest: %w", err))
		}
	}
	if err := writeRestoreTxt(buildDir, nb, cfg.eccIntended()); err != nil {
		return fail(fmt.Errorf("writing RESTORE.txt: %w", err))
	}
	// Record the sidecars the medium must carry, so a write can require them in
	// staging unchanged and a verify can read them back.
	sidecars := map[string]string{}
	for _, name := range requiredSidecars(nb) {
		h, err := hashFileHex(filepath.Join(buildDir, name))
		if err != nil {
			return fail(fmt.Errorf("sidecar %s: %w", name, err))
		}
		sidecars[name] = h
	}
	repairFiles, err := hashRepairFiles(nb, buildDir)
	if err != nil {
		return fail(fmt.Errorf("recording the repair files: %w", err))
	}
	nb.Sidecars = withRepairRecord(sidecars, repairFiles)
	// BagIt tag files beside the package (institutional legibility). These are a
	// description layer, not needed to restore — so a write failure does NOT fail the
	// build, but it must not be swallowed: log it and record it on the package so the
	// build's job result surfaces an "incomplete BagIt tags" warning to the operator.
	if err := writeBagItTags(buildDir, nb, listed); err != nil {
		a.Store.Log("build", nb.Name+": "+err.Error())
		nb.BuildWarnings = append(nb.BuildWarnings, "BagIt tag files incomplete: "+err.Error())
	}

	// The build succeeded and verified: put it in place of the earlier one, which
	// is moved aside, not removed, until the catalog records this one.
	prev, err := swapInBuild(buildMade, work)
	if errors.Is(err, errBuildCrashed) {
		buildCrashed = true
		return err
	}
	if err != nil {
		return fail(fmt.Errorf("putting the new build in place: %w", err))
	}
	placed = true
	// The record's values before it takes the new build's, put back if the
	// catalog then refuses the build.
	pre := *c
	putBackRecord := func() {
		c.TarHash, c.EncHash, c.EncBytes, c.KeyRef = pre.TarHash, pre.EncHash, pre.EncBytes, pre.KeyRef
		c.BuildTimings, c.BuildVerified, c.PrivateManifest = pre.BuildTimings, pre.BuildVerified, pre.PrivateManifest
		c.Sidecars, c.BuildWarnings = pre.Sidecars, pre.BuildWarnings
	}
	// The build is in place: the record now describes it.
	c.TarHash, c.EncHash, c.EncBytes, c.KeyRef = nb.TarHash, nb.EncHash, nb.EncBytes, nb.KeyRef
	c.BuildTimings, c.BuildVerified, c.PrivateManifest = nb.BuildTimings, nb.BuildVerified, nb.PrivateManifest
	c.Sidecars, c.BuildWarnings = nb.Sidecars, nb.BuildWarnings
	if nb.Spanned {
		if err := a.Store.SetChunkSegments(c, nb.Segments); err != nil {
			if uerr := unswapBuild(buildMade, prev, work); uerr == nil {
				_ = buildMade.Remove()
			}
			putBackRecord()
			return fail(fmt.Errorf("recording the new build's tapes: %w", err))
		}
	}
	c.StagedDir = work
	// Copies already on media still count: the status comes from them.
	c.Status = "STAGED"
	a.refreshChunkStatus(c)
	if c.CurrentCopyCount() == 0 {
		c.VerifyOK, c.WrittenDest = nil, ""
	}
	// Durability gate: the package is built on disk, but if the catalog can't record
	// it as STAGED the next step (write) would never see it — worse, a reopen could
	// leave it looking un-built. Surface the failure rather than reporting success.
	if err := setStatus(c.Status, ""); err != nil {
		// The catalog did not take the new build: the earlier one goes back under
		// its name, and the new one is removed as this build's own.
		if uerr := unswapBuild(buildMade, prev, work); uerr == nil {
			_ = buildMade.Remove()
		}
		putBackRecord()
		_ = fail(err)
		if keepOld { // the rebuild did not happen: the package keeps its key, hash and earlier build
			return fmt.Errorf("package built but catalog could not record it as staged (%w); its existing copies and earlier build are unchanged. Run Build again once the catalog can save", err)
		}
		return fmt.Errorf("package built but catalog could not record it as staged (%w) — re-run Build once the catalog can save", err)
	}
	// The earlier build is now replaced. It is removed only when it was the build
	// the catalog recorded; anything else found under the package's name stays
	// beside it as a leftover for the user to review.
	if prev != nil && oldStaged == work {
		if err := prev.Remove(); err != nil {
			a.Store.Log("build", fmt.Sprintf("%s: the replaced build at %s could not be removed: %v", c.Name, prev.Path(), err))
		}
	}
	a.Store.Log("build", c.Name+" staged")
	progress(1.0, "staged")
	return nil
}

// runPar2Create runs `par2 create` with optional extra args (e.g. "-t0" =
// use all threads, on par2 builds that support it). If par2 rejects an extra
// option, it retries once WITHOUT the extras so stock par2cmdline still works.
func runPar2Create(par2Bin, extraArgs string, redundancy int, par2File, payload string) error {
	return runPar2CreateProgress(par2Bin, extraArgs, redundancy, par2File, payload, nil)
}

// runPar2CreateProgress is runPar2Create that also passes on par2's own percentage
// (0 to 1) as it works. It only rises, also across the retry without the extras.
func runPar2CreateProgress(par2Bin, extraArgs string, redundancy int, par2File, payload string, report func(float64)) error {
	if err := checkPar2ExtraArgs(extraArgs); err != nil {
		return err
	}
	if report != nil {
		report = par2Rising(report) // also across the retry below
	}
	base := []string{"create", fmt.Sprintf("-r%d", redundancy), "-n1"}
	extra := strings.Fields(extraArgs)
	args := append(append(append([]string{}, base...), extra...), par2File, payload)
	err := runPar2(par2Bin, par2LabelCreate, report, args...)
	if err != nil && len(extra) > 0 && isUnknownOptionErr(err) {
		fallback := append(append([]string{}, base...), par2File, payload)
		return runPar2(par2Bin, par2LabelCreate, report, fallback...)
	}
	return err
}

func isUnknownOptionErr(err error) bool {
	s := strings.ToLower(err.Error())
	// e.g. stock par2cmdline: "Invalid option specified: -t0" or
	// "Invalid thread option: -t0". Match "option" alongside a reject word so
	// the intervening word ("thread", "specified") doesn't defeat detection.
	if strings.Contains(s, "option") &&
		(strings.Contains(s, "invalid") || strings.Contains(s, "unknown") ||
			strings.Contains(s, "unrecogni") || strings.Contains(s, "unsupported")) {
		return true
	}
	for _, k := range []string{"invalid command line", "usage:"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

func run(bin, stdin string, args ...string) error {
	cmd := helperCommand(bin, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s failed: %v: %s", filepath.Base(bin), err, toolOutputTail(out))
	}
	return nil
}

// payloadName is the on-medium filename of a package's payload: <name>.tar for
// a plaintext package (the payload IS the POSIX tar) and <name>.tar.gpg when the
// tar is encrypted. This is the SINGLE source of truth for the payload filename —
// every place that builds or searches for a payload name (build, write, verify,
// burn, span, restore, manifest, RESTORE.txt) goes through here so a plaintext
// package is never mislabelled ".tar.gpg" on a 30-year medium. The par2 set names
// follow the payload name (<payload>.par2, <payload>.volNNN+MM.par2).
func payloadName(c *Chunk) string {
	if c.Encrypted {
		return c.Name + ".tar.gpg"
	}
	return c.Name + ".tar"
}

// legacyPayloadName is the pre-rename uniform name: plaintext packages built
// before payloadName always wrote <name>.tar.gpg for code-path uniformity. READ
// paths fall back to this so media staged/written under the old scheme keep
// verifying and restoring. For encrypted packages it equals payloadName.
func legacyPayloadName(c *Chunk) string { return c.Name + ".tar.gpg" }

// payloadNameCandidates lists the payload filenames a READ path should try, most
// current first: the real name, then the legacy .tar.gpg name when it differs
// (i.e. for plaintext packages). Deduped so encrypted packages get one entry.
func payloadNameCandidates(c *Chunk) []string {
	n := payloadName(c)
	if leg := legacyPayloadName(c); leg != n {
		return []string{n, leg}
	}
	return []string{n}
}

// payloadPathIn returns the payload's path directly inside dir (current name
// first, then the legacy name), or "" if neither exists.
func payloadPathIn(dir string, c *Chunk) string {
	for _, n := range payloadNameCandidates(c) {
		p := filepath.Join(dir, n)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// findPayload locates a package's payload under dir, honoring both the current
// name and the legacy .tar.gpg name, and both flat (dir/<payload>) and boxed
// (dir/<name>/<payload>) layouts. Returns "" if none is found.
func findPayload(dir string, c *Chunk) string {
	if p := payloadPathIn(dir, c); p != "" {
		return p
	}
	return payloadPathIn(filepath.Join(dir, c.Name), c)
}

func writeManifest(dir string, c *Chunk, files []ChunkFileRef, keyFpr string) error {
	m := map[string]any{
		"obelisk_package": 1, "schema_version": currentSchemaVersion, "obelisk_version": appVersion,
		"name": c.Name, "created_utc": time.Now().UTC().Format(time.RFC3339),
		"collection_id": c.CollectionID, "source_root": c.SrcRoot,
		"encrypted": c.Encrypted,
		// payload_file is the exact on-medium filename of the payload: <name>.tar.gpg
		// when encrypted, <name>.tar when not. The par2 set is <payload_file>*.par2.
		"payload_file": payloadName(c),
		"hash_alg":     c.HashAlg, "tar_hash": c.TarHash,
		// ciphertext_hash/_bytes name the payload file as written to media. When
		// encrypted:false the payload is the plain tar (payload_file = <name>.tar),
		// so `sha256sum <payload_file>` still matches this value.
		"ciphertext_hash": c.EncHash, "ciphertext_bytes": c.EncBytes,
		"par2_redundancy_percent": c.Par2, "files": files,
	}
	// build_verified attests, on the medium itself, that this package was proven
	// to contain the source (contents) and to decrypt back to the verified tar
	// (decrypt_roundtrip) at build time. A "fast" build carries mode:"fast" with
	// both false and a warning, so a reader of the tape knows what was NOT proven.
	if c.BuildVerified != nil {
		m["build_verified"] = c.BuildVerified
	}
	if c.Encrypted {
		m["cipher"] = "GnuPG symmetric AES-256, compression none"
		m["key_ref"] = c.KeyRef
		m["key_fingerprint_sha256"] = keyFpr
	} else {
		m["cipher"] = "none — payload is a plain POSIX tar"
	}
	if c.Spanned {
		m["spanned"] = true
		segs := make([]map[string]any, 0, len(c.Segments))
		for _, sg := range c.Segments {
			e := map[string]any{"index": sg.Index, "bytes": sg.Bytes}
			if sg.Par2 {
				e["par2_tape"] = true
			}
			segs = append(segs, e)
		}
		m["segments"] = segs
		m["rejoin_windows"] = "copy /b " + segJoinList(c) + " " + payloadName(c)
		m["rejoin_unix"] = "cat " + c.Name + ".seg* > " + payloadName(c)
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return writeNewFile(filepath.Join(dir, c.Name+".manifest.json"), b, 0o644)
}

// segJoinList builds "NAME.seg001+NAME.seg002+..." for the Windows copy /b rejoin.
func segJoinList(c *Chunk) string {
	n := dataSegmentCount(c.Segments)
	parts := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		parts = append(parts, fmt.Sprintf("%s.seg%03d", c.Name, i))
	}
	return strings.Join(parts, "+")
}

// requiredSidecars are the sidecars every medium copy carries: the manifest it
// ships (the encrypted one on private media) and RESTORE.txt.
func requiredSidecars(c *Chunk) []string {
	return []string{mediumManifestName(c), "RESTORE.txt"}
}

// mediumManifestName is the manifest file this package's media carry.
func mediumManifestName(c *Chunk) string {
	if c.PrivateManifest {
		return c.Name + ".manifest.json.gpg"
	}
	return c.Name + ".manifest.json"
}

// fileListNote is RESTORE.txt's pointer to the manifest on this medium.
func fileListNote(c *Chunk) string {
	if c.PrivateManifest {
		return mediumManifestName(c) + " (encrypted; see PRIVACY below)"
	}
	return mediumManifestName(c)
}

// checkStagedSidecars requires each of c's sidecars and repair files in its staged
// folder, and unchanged since the build when its hash was recorded.
func checkStagedSidecars(c *Chunk) error {
	if err := checkStagedNotes(c); err != nil {
		return err
	}
	return checkStagedRepairFiles(c, !spanStarted(c))
}

// checkStagedNotes is checkStagedSidecars for the manifest and RESTORE.txt alone.
func checkStagedNotes(c *Chunk) error {
	for _, name := range requiredSidecars(c) {
		h, err := hashFileHex(filepath.Join(c.StagedDir, name))
		if err != nil {
			return fmt.Errorf("staged sidecar %s of %s is missing (%v); %s", name, c.Name, err, restageStep(c))
		}
		if want, ok := c.Sidecars[name]; ok && h != want {
			return fmt.Errorf("staged sidecar %s of %s changed since the build; %s", name, c.Name, restageStep(c))
		}
	}
	return nil
}

// checkSidecarsAt reads back c's recorded sidecars beside a payload read from
// dir on a medium. It checks only packages whose sidecar hashes were recorded,
// and only in a folder of the package's own name, where RESTORE.txt is its own.
func checkSidecarsAt(c *Chunk, dir string) error {
	if len(c.Sidecars) == 0 || filepath.Base(dir) != c.Name {
		return nil
	}
	for _, name := range requiredSidecars(c) {
		want, ok := c.Sidecars[name]
		if !ok {
			continue
		}
		h, err := hashFileHex(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("sidecar %s is missing on the medium", name)
		}
		if h != want {
			return fmt.Errorf("sidecar %s on the medium does not match the build", name)
		}
	}
	return nil
}

func writeRestoreTxt(dir string, c *Chunk, opticalEcc bool) error {
	var t string
	if c.Spanned {
		t = spannedRestoreTxt(c) + "\n" + copyIDNote
		t = appendWindowsTarNote(t, c)
		t = appendPrivacyNote(t, c)
		t = appendOpticalNote(t, c, opticalEcc)
		return writeNewFile(filepath.Join(dir, "RESTORE.txt"), []byte(t), 0o644)
	}
	if c.Encrypted {
		pl := payloadName(c) // <name>.tar.gpg
		t = fmt.Sprintf(`HOW TO RESTORE %[1]s
==========================================================
You need exactly three ubiquitous open-source programs:
  par2  (github.com/Parchive/par2cmdline)  - repair
  gpg   (gnupg.org)                        - decrypt
  tar   (POSIX standard, preinstalled)     - extract
And the passphrase for key %[2]s (Obelisk keystore, or the
printed key card labelled %[2]s).

1) VERIFY / REPAIR (no passphrase needed):
     par2 verify %[6]s.par2
     par2 repair %[6]s.par2      (only if verify fails)
2) DECRYPT (prompts for passphrase):
     gpg -d -o %[1]s.tar %[6]s
3) EXTRACT all, or one file:
     tar -xf %[1]s.tar
     tar -xf %[1]s.tar path/to/one/file

Integrity (%[3]s):  ciphertext %[4]s   tar %[5]s
Full file list: %[7]s
No compression anywhere — extracted bytes are the originals.
==========================================================
`, c.Name, c.KeyRef, c.HashAlg, c.EncHash, c.TarHash, pl, fileListNote(c))
	} else {
		pl := payloadName(c) // <name>.tar
		t = fmt.Sprintf(`HOW TO RESTORE %[1]s
==========================================================
This package is stored UNENCRYPTED — no passphrase or key needed.
The payload file %[4]s is a plain POSIX tar.

You need exactly two ubiquitous open-source programs:
  par2  (github.com/Parchive/par2cmdline)  - repair
  tar   (POSIX standard, preinstalled)     - extract

1) VERIFY / REPAIR:
     par2 verify %[4]s.par2
     par2 repair %[4]s.par2      (only if verify fails)
2) EXTRACT all, or one file (tar reads it directly, no gpg step):
     tar -xf %[4]s
     tar -xf %[4]s path/to/one/file

Integrity (%[2]s):  payload %[3]s
Full file list: %[1]s.manifest.json
No compression anywhere — extracted bytes are the originals.
==========================================================
`, c.Name, c.HashAlg, c.EncHash, pl)
	}
	t += "\n" + copyIDNote
	t = appendWindowsTarNote(t, c)
	t = appendPrivacyNote(t, c)
	t = appendOpticalNote(t, c, opticalEcc)
	return writeNewFile(filepath.Join(dir, "RESTORE.txt"), []byte(t), 0o644)
}

// appendWindowsTarNote says what the tar built into Windows does with a name
// its code page cannot hold: it refuses that file, says so, and restores the
// rest. The tar holds every name as UTF-8, so another tar restores it.
func appendWindowsTarNote(t string, c *Chunk) string {
	return t + fmt.Sprintf(`
WINDOWS — the tar built into Windows writes each file name in the system's
code page. A name that code page cannot hold (Japanese on a Western system,
for example) is refused with "unreadable filename", and the other files are
restored. The package keeps every name as UTF-8: to restore those files too,
extract %[1]s.tar with a tar that keeps Unicode names, such as 7-Zip
(7z x %[1]s.tar).
`, c.Name)
}

// appendOpticalNote adds the optional dvdisaster-ECC paragraph for optical
// packages — stating plainly that par2 repair works regardless.
func appendOpticalNote(t string, c *Chunk, eccEnabled bool) string {
	if !isOpticalKind(c.MediaKind) {
		return t
	}
	return t + opticalEccParagraph(c.Name, eccEnabled)
}

// appendPrivacyNote adds the one paragraph RESTORE.txt needs when this medium's
// file listing is encrypted. RESTORE.txt itself contains no filenames.
func appendPrivacyNote(t string, c *Chunk) string {
	if !c.PrivateManifest {
		return t
	}
	return t + fmt.Sprintf(`
PRIVACY — this medium's file listing is ENCRYPTED (%[1]s.manifest.json.gpg),
so a lost tape reveals no filenames. To read it:
     gpg -d %[1]s.manifest.json.gpg      (passphrase for key %[2]s)
`, c.Name, c.KeyRef)
}

// spannedRestoreTxt documents the rejoin step (universal one-liner) BEFORE the
// usual par2 -> gpg -> tar, and is copied verbatim onto every tape in the set.
func spannedRestoreTxt(c *Chunk) string {
	n := dataSegmentCount(c.Segments)
	par2Home := "on the LAST tape, alongside the last segment"
	if len(c.Segments) > 0 && c.Segments[len(c.Segments)-1].Par2 {
		par2Home = "on its OWN final tape (labelled ...-tape-" + fmt.Sprint(len(c.Segments)) + "-of-" + fmt.Sprint(len(c.Segments)) + ")"
	}
	pl := payloadName(c) // <name>.tar (plaintext) or <name>.tar.gpg (encrypted)
	decrypt := "2) EXTRACT directly (plaintext — no key needed):\n     tar -xf " + pl
	if c.Encrypted {
		decrypt = "2) DECRYPT (prompts for the passphrase of key " + c.KeyRef + "):\n     gpg -d -o " + c.Name + ".tar " + pl + "\n" +
			"3) EXTRACT:\n     tar -xf " + c.Name + ".tar"
	}
	return fmt.Sprintf(`HOW TO RESTORE %[1]s   (SPANNED across %[2]d media)
==========================================================
This package's payload was byte-split across %[2]d tapes/drives as
%[1]s.seg001 … %[1]s.seg%03[3]d. Every tape also carries this file
and %[12]s. The par2 set is %[4]s.

STEP 0 — GATHER and REJOIN.
Copy into ONE folder every tape's %[1]s.segNNN, and the par2 set
%[11]s.par2 and %[11]s.vol*.par2 (%[4]s): par2
verify and repair in step 1 read them there. Then run ONE of:
     Windows:  copy /b %[5]s %[10]s
     Unix/mac: cat %[1]s.seg* > %[10]s
(The zero-padded names sort into the correct order automatically.)

Now the normal restore, exactly as for a single-medium package:
1) VERIFY / REPAIR (no key needed):
     par2 verify %[10]s.par2
     par2 repair %[10]s.par2      (only if verify fails)
%[6]s

Integrity (%[7]s): payload %[8]s   tar %[9]s
Custody chain: source file SHA-256s -> tar hash -> payload hash ->
per-segment hashes (manifest / catalog) link every tape to the originals.
Full file list: %[13]s
No compression anywhere — extracted bytes are the originals.
==========================================================
`, c.Name, n, n, par2Home, segJoinList(c), decrypt, c.HashAlg, c.EncHash, c.TarHash, pl, pl, mediumManifestName(c), fileListNote(c))
}

// dropPreflightCache makes the next Preflight read the current settings.
func (a *App) dropPreflightCache() {
	a.pfMu.Lock()
	a.pfVal = nil
	a.pfMu.Unlock()
}

// checkStagingExists says plainly that the staging folder is missing and where to set it,
// instead of passing on the system's own text.
func checkStagingExists(dir string) error {
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the staging folder %s does not exist. In Settings (Storage & staging), use the Create this folder button, or choose another folder. Nothing was changed", dir)
		}
	}
	return nil
}
