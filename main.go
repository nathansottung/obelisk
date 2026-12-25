//go:build !guionly

package main

// main.go — HTTP server + REST API + embedded UI. One binary, no installs.
//
//   go build -o obelisk .          (current OS)
//   CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o obelisk.exe .

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

//go:embed ui
var uiFS embed.FS

// appVersion is the SINGLE SOURCE OF TRUTH for the version, surfaced everywhere
// (startup banner, /api/health, About/escrow status, BagIt Bag-Software-Agent,
// package manifests, Recovery Kit). It is injected at release time from the git tag
// via the linker flag -ldflags "-X main.appVersion=v0.9.0" (see
// .github/workflows/release.yml and the Dockerfile). It MUST stay a var (not a
// const) for the -X override to take effect. The in-repo default marks any
// non-release build as a development build of the upcoming release.
var appVersion = "0.9.0-dev"

// requestedByHeader/Value are the same-origin handshake enforced on every /api/
// route (see apiGuard). The UI's fetch wrapper sets this header on every request; a
// cross-origin page cannot set a custom header without a CORS preflight we never
// grant, so its presence proves a same-origin caller.
const (
	requestedByHeader = "X-Requested-By"
	requestedByValue  = "obelisk-ui"
	// requestedByLegacy is the pre-rename handshake value. Accept it forever so a
	// stale Mnemosyne-era UI cached in a browser tab can't lock itself out after the
	// rename (see ARCHITECTURE.md "Name compatibility").
	requestedByLegacy = "mnemosyne-ui"
)

func main() {
	// The hidden dialog helper (syspicker_run.go) comes before anything else: it must
	// not touch a data folder, lock, config, listener or log.
	if len(os.Args) > 1 && os.Args[1] == pickerChildArg {
		os.Exit(pickerChildMain(os.Args[1:], os.Stdin, os.Stdout, nativeDialog))
	}
	if len(os.Args) > 1 && os.Args[1] == "recover-catalog" {
		os.Exit(recoverCatalogMain(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "--gui-disposable-inventory" {
		if err := runGUIInventory(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	// Dedicated preview command exits before defaults, configuration or production startup.
	if len(os.Args) > 1 && os.Args[1] == "--gui-catalog-readonly" {
		if err := runGUICatalog(os.Args[2:], os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	listen := flag.String("listen", "127.0.0.1:7821", "listen address host:port. Default is localhost-only; use 0.0.0.0:7821 in a container (which then REQUIRES an auth token).")
	port := flag.Int("port", 0, "DEPRECATED: listen port on 127.0.0.1 (use -listen). When set, overrides the port of -listen.")
	dataDir := flag.String("data", defaultDataDir(), "data directory (catalog.db, config.json)")
	initConfig := flag.Bool("init-config", false, "explicitly initialize configuration for first use; never overwrite damaged existing settings")
	signIn := flag.Bool("signin", false, "get a new one-time sign-in link for the Obelisk this OS account is running, and open it. Use -listen if it is not on the default port.")
	printLink := flag.Bool("print-link", false, "with -signin: print the link instead of opening a browser")
	flag.Parse()

	addr := *listen
	if *port != 0 { // backward-compat: -port overrides just the port of -listen
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			host = "127.0.0.1"
		}
		addr = net.JoinHostPort(host, strconv.Itoa(*port))
	}
	// Signing in to a running Obelisk touches no data folder.
	if *signIn {
		os.Exit(runSignIn(addr, *printLink, os.Stdout, os.Stderr))
	}

	// This process owns the data folder before it reads or writes anything in it,
	// and until it exits: a second Obelisk on the same folder is refused here, at
	// once, having changed nothing (dataowner.go). The hold is never given up; the
	// operating system ends it with the process.
	// A folder that does not exist yet is created only by -init-config: without it
	// the configuration load below refuses a fresh folder, having created nothing,
	// and there is nothing in it to own.
	if _, statErr := os.Stat(*dataDir); statErr == nil || *initConfig {
		if _, err := acquireDataDir(*dataDir); err != nil {
			fmt.Fprintln(os.Stderr, "obelisk: "+err.Error())
			var inUse *DataDirInUseError
			if errors.As(err, &inUse) {
				fmt.Fprintln(os.Stderr, "If that Obelisk is yours and you closed its tab, run: obelisk -signin (add -listen if it uses another port).")
			}
			os.Exit(3)
		}
	}

	startupConfig, err := loadStartupConfig(*dataDir, *initConfig)
	if err != nil {
		log.Fatalf("configuration: %v", err)
	}
	// What Obelisk keeps in its own data folder, if made with wider modes by an
	// earlier version, is made owner-only (private_modes.go).
	if n := tightenDataFolder(*dataDir, startupConfig.EscrowCacheDir, startupConfig.StagingDir, startupConfig.AutoExportDir); n > 0 {
		log.Printf("made %d item(s) in %s owner-only", n, *dataDir)
	}
	app := &App{DataDir: *dataDir, Perf: NewPerfMeter()}
	interrupted := app.noticeInterruptedRestore() // before the catalog opens and changes
	// The first start on the catalog database moves catalog.json into it as a job
	// the UI shows, with the server already up (catalog_upgrade.go). Otherwise the
	// catalog opens here, before the server starts.
	upgrade, err := catalogUpgradeNeeded(*dataDir)
	if err != nil {
		log.Fatalf("open catalog: %v", err)
	}
	if upgrade {
		app.beginCatalogUpgrade()
	} else {
		store, err := OpenStore(*dataDir)
		if err != nil {
			log.Fatalf("open catalog: %v", err)
		}
		app.Store = store
		if ro, why := store.ReadOnly(); ro {
			log.Printf("READ-ONLY: %s", why)
		}
		if interrupted != "" {
			store.Log("restore", interrupted)
		}
	}
	setHashAccel(startupConfig.HashAccel) // apply the persisted hash-acceleration preference at startup

	// Optional gentle continuity: if an auto-export cadence is configured, write one
	// app-backup bundle per period. A single hourly ticker suffices — maybeAutoExport
	// is a cheap no-op when off or when this period's file already exists. Best-effort;
	// a failed auto-export never affects the running app. See appbackup.go.
	go func() {
		if err := app.maybeAutoExport(time.Now()); err != nil {
			log.Printf("automatic app backup: %v", err)
		}
		for range time.Tick(time.Hour) {
			if err := app.maybeAutoExport(time.Now()); err != nil {
				log.Printf("automatic app backup: %v", err)
			}
		}
	}()

	// The bearer token: env OBELISK_AUTH_TOKEN wins (container-friendly), with the
	// pre-rename MNEMO_AUTH_TOKEN still accepted so existing deployments keep working;
	// else the config's auth_token. A non-localhost bind without a token is REFUSED —
	// the tool must never be reachable off-box unauthenticated.
	token := strings.TrimSpace(os.Getenv("OBELISK_AUTH_TOKEN"))
	if token == "" {
		token = strings.TrimSpace(os.Getenv("MNEMO_AUTH_TOKEN"))
	}
	if token == "" {
		token = strings.TrimSpace(startupConfig.AuthToken)
	}
	if w := shortTokenWarning(token); w != "" {
		log.Printf("WARNING: %s", w)
	}
	if !isLocalhostAddr(addr) && token == "" {
		log.Fatalf("refusing to bind non-localhost address %q without an auth token.\n"+
			"Set a strong secret in one of:\n"+
			"  • env  MNEMO_AUTH_TOKEN=<token>   (recommended for containers)\n"+
			"  • config.json  \"auth_token\": \"<token>\"  in the data dir (%s)\n"+
			"…or bind localhost only (-listen 127.0.0.1:7821).", addr, *dataDir)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	// The system folder dialog is offered only when nothing outside this computer can
	// reach Obelisk (syspicker.go). Set before the server starts serving.
	app.listenLoopback = isLocalhostAddr(listener.Addr().String())
	auth, err := newSessionAuth(token, listener.Addr().(*net.TCPAddr).Port)
	if err != nil {
		log.Fatal(err)
	}
	auth.addr = listener.Addr().String()
	handler := serverHandler(app, auth)

	authNote := "sign-in required; obelisk -signin opens a new session"
	if token != "" {
		authNote = "ON — access token required"
	}
	log.Printf("Obelisk %s — http://%s  (data: %s · auth: %s)", appVersion, listener.Addr(), *dataDir, authNote)
	removeSignin := func() {}
	if token == "" {
		removeSignin = auth.startOwnerSignIn("http://"+listener.Addr().String(), log.Printf)
	}
	// On an interrupt or termination signal, save what is pending and close the
	// catalog before exiting.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		sig := <-stop
		log.Printf("%v: saving the catalog and stopping", sig)
		removeSignin()
		if err := app.Shutdown(); err != nil {
			log.Printf("saving the catalog on shutdown: %v", err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	log.Fatal(http.Serve(listener, handler))
}

// isLocalhostAddr reports whether addr binds only the loopback interface, so it
// is unreachable from other machines and safe without a token.
func isLocalhostAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" { // empty host means "all interfaces" — NOT localhost
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// apiGuard is the cross-origin / CSRF gate in front of every /api/ route. It is
// independent of token auth (which protects non-localhost binds). It checks, in
// order:
//
//   - Host: when the connection arrived on a loopback address, the Host header
//     must name loopback (127.0.0.1, localhost or [::1]) on the port the
//     connection arrived on. A page served under any other name is refused, even
//     if that name resolves to 127.0.0.1.
//   - Origin/Referer, for state-changing methods: if either header is present,
//     its host:port must equal the request's Host.
//   - The X-Requested-By handshake header. A cross-origin page cannot set a custom
//     header on a fetch/XHR without a CORS preflight, and we never emit an
//     Access-Control-Allow-* header, so that preflight is never granted.
//
// One carve-out: a same-origin top-level navigation (a GET opened in a new tab to
// download a label, report, or structure export) cannot carry a custom header. It
// is allowed only when the browser marks it as a navigation (Sec-Fetch-Mode:
// navigate), Sec-Fetch-Site (when sent) is same-origin or none, and no Origin or
// Referer names another host.
//
// We deliberately never write CORS headers anywhere, so a browser that tries to
// preflight simply fails. This gate runs regardless of whether token auth is on.
func apiGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		if !loopbackHostAllowed(r) {
			forbidCSRF(w, "host not allowed — /api answers only to the loopback address it is bound to")
			return
		}
		// State-changing methods: a present Origin/Referer must name the request's host.
		if !isSafeMethod(r.Method) && crossOriginRequest(r) {
			forbidCSRF(w, "cross-origin request refused")
			return
		}
		// The custom-header handshake proves a same-origin caller (our fetch wrapper).
		// Both the current and the legacy (pre-rename) values are accepted.
		if v := r.Header.Get(requestedByHeader); v == requestedByValue || v == requestedByLegacy {
			next.ServeHTTP(w, r)
			return
		}
		// A genuine same-origin top-level navigation (new-tab download) can't set the
		// header — allow that, and nothing else.
		if isSafeMethod(r.Method) && r.Header.Get("Sec-Fetch-Mode") == "navigate" && navigationSiteAllowed(r) && !crossOriginRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		forbidCSRF(w, "missing or invalid "+requestedByHeader+" header — /api is for the Obelisk UI only")
	})
}

func isSafeMethod(m string) bool { return m == http.MethodGet || m == http.MethodHead }

// crossOriginRequest reports whether the request's Origin (or, absent that,
// Referer) names a host different from the request's Host. A missing Origin
// AND Referer is treated as NOT cross-origin (a same-origin navigation or a
// non-browser client) — the header rule still gates those.
func crossOriginRequest(r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" {
		if o == "null" { // opaque origin (sandboxed iframe, file://) — treat as foreign
			return true
		}
		return !sameHost(o, r.Host)
	}
	if ref := r.Header.Get("Referer"); ref != "" {
		return !sameHost(ref, r.Host)
	}
	return false
}

// sameHost reports whether rawURL's host:port equals host (case-insensitive).
func sameHost(rawURL, host string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, host)
}

// forbidCSRF writes a 403 with a plain one-line body. It sets no CORS headers.
func forbidCSRF(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_, _ = io.WriteString(w, msg+"\n")
}

// defaultDataDir returns the data directory to use when -data is not given. It
// prefers ~/.obelisk, and silently falls back to a pre-rename ~/.mnemo ONLY when
// ~/.obelisk has no catalog yet but ~/.mnemo does — so a Mnemosyne user who upgrades
// keeps reading their records with no flags and no data movement, while a fresh
// install starts in ~/.obelisk. A one-time "migrate my records" (migrate.go) can
// COPY ~/.mnemo into ~/.obelisk when the user chooses; nothing is ever moved or
// deleted automatically. See ARCHITECTURE.md "Name compatibility".
func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".obelisk"
	}
	return resolveDataDir(home)
}

// resolveDataDir picks the default data dir under home: ~/.obelisk, or the pre-rename
// ~/.mnemo when only it holds a catalog. Split out from defaultDataDir so the
// fallback logic is testable with an explicit home.
func resolveDataDir(home string) string {
	obelisk := filepath.Join(home, ".obelisk")
	legacy := filepath.Join(home, ".mnemo")
	if !fileExists(filepath.Join(obelisk, "catalog.json")) && fileExists(filepath.Join(legacy, "catalog.json")) {
		return legacy
	}
	return obelisk
}

// ---- helpers ------------------------------------------------------------

// download writes bytes as a named file attachment (export downloads).
func download(w http.ResponseWriter, contentType, filename string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	_, _ = w.Write(body)
}

// noStore marks a response that carries a secret as not to be kept by any cache.
func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}

func jsonOut(w http.ResponseWriter, v any) {
	// A nil slice marshals to `null`, which makes the browser blow up on
	// `.length`/`.map` for an empty list (e.g. an empty catalog). Emit `[]` so
	// every list endpoint is always a safe array.
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Slice && rv.IsNil() {
		v = []any{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(refusalBody(err))
}

// configResponse is the /api/config body. The auth token is never returned; the
// UI learns only whether one is set.
func configResponse(cfg Config, keystoreStatus map[string]any) map[string]any {
	return map[string]any{
		"config":          redactConfig(cfg),
		"auth_token_set":  cfg.AuthToken != "",
		"keystore_status": keystoreStatus,
		"burn_suggestion": suggestedBurnCommand(),
		"burn_note":       burnCommandNote(cfg.BurnCommand),
		// The disc burner to install depends on this computer, not the page's.
		"optical_requirement": requirementFor(TargetOptical),
	}
}

// destinationGate answers a write request whose destination is refused (400), or
// still needs the user to create it or to choose (409, with the check and its
// notice), and reports whether the request may go on. The job itself enforces the same rule.
func destinationGate(w http.ResponseWriter, app *App, dest string) bool {
	c := app.Store.CheckDestination(dest)
	switch c.Status {
	case destStatusRefuse:
		jsonErr(w, 400, fmt.Errorf("%s", c.Reason))
		return false
	case destStatusChoose, destStatusCreate:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(409)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":             fmt.Sprintf("choose what to do about %s first: %s", c.Folder, c.Notice.Title),
			"destination_check": c,
		})
		return false
	}
	return true
}

// outFolderGate is destinationGate for a writer's output folder (see
// openOutFolder). Where the destination guard is not available the job checks the
// folder by real location itself, so there is nothing to ask here.
// keyDriveGate refuses, before a job starts, an encrypted package write the key
// placement rule refuses (key_placement.go), with 409 and key_drive: true so the
// page can put the notice to the user and resend with allow_key_drive. With the
// override chosen the job itself checks again and reports the notice.
func keyDriveGate(w http.ResponseWriter, app *App, c *Chunk, dest string, opt PackageWriteOptions) bool {
	if opt.AllowKeyDrive {
		return true
	}
	cfg, err := app.LoadConfig()
	if err != nil {
		jsonErr(w, 400, err)
		return false
	}
	if _, err := app.checkKeyPlacement(c, dest, cfg.KeystorePaths, false); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(409)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": storedErrorText(err.Error()), "key_drive": true})
		return false
	}
	return true
}

func outFolderGate(w http.ResponseWriter, app *App, dest string) bool {
	if !destGuardAvailable {
		return true
	}
	return destinationGate(w, app, dest)
}

// restoreGate is destinationGate for a restore's output folder. Where the
// destination guard is not available, a restore may only go into a new folder,
// so that is checked instead (the job checks it again and creates the folder).
func restoreGate(w http.ResponseWriter, app *App, out string) bool {
	if destGuardAvailable {
		return destinationGate(w, app, out)
	}
	abs, err := filepath.Abs(out)
	if err == nil {
		err = app.Store.checkNewRestoreFolder(abs, out)
	}
	if err != nil {
		jsonErr(w, 400, err)
		return false
	}
	return true
}

func body(r *http.Request) map[string]any {
	var m map[string]any
	_ = json.NewDecoder(r.Body).Decode(&m)
	if m == nil {
		m = map[string]any{}
	}
	return m
}

// parseAsOf accepts a date (2006-01-02) or a full RFC3339 timestamp for the
// "restore the version current as of <when>" selector. A bare date is taken as
// the END of that day (23:59:59 UTC) so "as of 2024-03-12" includes anything
// written that day.
func parseAsOf(sv string) (time.Time, error) {
	sv = strings.TrimSpace(sv)
	if t, err := time.Parse(time.RFC3339, sv); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02", sv); err == nil {
		return t.Add(24*time.Hour - time.Second).UTC(), nil
	}
	return time.Time{}, fmt.Errorf("as_of %q: use YYYY-MM-DD or an RFC3339 timestamp", sv)
}

// strList reads a JSON array of strings from body[key] into []string, trimming
// blanks. Used for a profile's allowed-media-kinds list.
func strList(m map[string]any, k string) []string {
	arr, _ := m[k].([]any)
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if sv, ok := v.(string); ok && strings.TrimSpace(sv) != "" {
			out = append(out, strings.TrimSpace(sv))
		}
	}
	return out
}

// intList reads a JSON array of numbers from body[key] into []int (JSON numbers
// decode as float64), dropping anything non-numeric.
func intList(m map[string]any, k string) []int {
	arr, _ := m[k].([]any)
	out := make([]int, 0, len(arr))
	for _, v := range arr {
		if fv, ok := v.(float64); ok {
			out = append(out, int(fv))
		}
	}
	return out
}

func pathID(r *http.Request) int {
	id, _ := strconv.Atoi(r.PathValue("id"))
	return id
}

// parseSearchDate parses a capture-date filter: a plain date (2019-10-01) or a full
// RFC3339. endOfDay pushes a bare date to 23:59:59 so a "to" bound covers the whole
// day. Returns the zero time on empty/unparseable input (the filter is then off).
func parseSearchDate(v string, endOfDay bool) time.Time {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t
	}
	if t, err := time.Parse("2006-01-02", v); err == nil {
		if endOfDay {
			return t.Add(24*time.Hour - time.Second)
		}
		return t
	}
	return time.Time{}
}

// sealGuard refuses a write targeting a SEALED (finalized, ready to store away) volume.
// A newly-registered inline volume (id 0 here, created by resolveVolume) is never
// sealed, so only an explicit existing volume_id can trip this.
func sealGuard(app *App, volumeID int) error {
	if volumeID <= 0 {
		return nil
	}
	if v := app.Store.Volume(volumeID); v != nil && v.Sealed {
		return fmt.Errorf("volume %q is SEALED (ready to store away) — unseal it first to write; unseal is audit-logged", v.Label)
	}
	return nil
}

// adoptFolderAsked is the archive and folder checks of adopt-folder; it answers the
// request when one fails.
func adoptFolderAsked(w http.ResponseWriter, app *App, id int, path string) (*Collection, bool) {
	c := app.Store.Collection(id)
	switch {
	case c == nil:
		jsonErr(w, 404, fmt.Errorf("archive not found"))
	case path == "":
		jsonErr(w, 400, fmt.Errorf("path (the drive/folder) required"))
	case !c.IsSourceless():
		jsonErr(w, 400, fmt.Errorf("archive %q is a sourced archive — adopt a loose folder only into a SOURCELESS archive (for sourced archives use scan / mirror / dock)", c.Name))
	default:
		if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
			jsonErr(w, 400, fmt.Errorf("cannot read folder %s", path))
			break
		}
		return c, true
	}
	return nil, false
}

// resolveVolume returns the volume id for a write/burn/span request: an
// existing volume_id, or a freshly registered volume from an inline new_volume
// object, or 0 (which the write path maps to "(unregistered)").
func resolveVolume(app *App, b map[string]any, dr DriveRead, sources ...string) int {
	if id := int(f(b, "volume_id")); id > 0 {
		return id
	}
	if nv, ok := b["new_volume"].(map[string]any); ok && s(nv, "label") != "" {
		nv2 := Volume{Label: s(nv, "label"), Barcode: s(nv, "barcode"),
			Kind: normalizeKind(s(nv, "kind")), Location: s(nv, "location"), Offsite: bl(nv, "offsite"), Notes: s(nv, "notes")}
		// A volume made while writing is the drive the folder is on: its identity is
		// recorded now, as POST /api/volumes does for a mount_path. A drive that does not
		// report one is left without, and the write asks first (drive_match.go).
		// Never the identity of a volume already registered, the system disk or a
		// source disk.
		if app.recordableDrive(&nv2, dr, sources) {
			nv2.Serial, nv2.PartitionID = dr.Serial, dr.Part
		}
		v := app.Store.AddVolume(nv2)
		return v.ID
	}
	return 0
}

// runJob executes fn in a goroutine bound to a Job row the UI can poll. fn's
// returned map is captured as the job's Result so the UI can show the artifact.
// started writes the response for a job-start request. It exists so the 20 handlers
// that used `jsonOut(w, runJob(...))` can keep passing runJob's results straight
// through now that it returns (response, error): Go forbids mixing a multi-value
// call with other arguments, but a method on the writer takes the pair exactly.
type started struct{ w http.ResponseWriter }

func startedOn(w http.ResponseWriter) started { return started{w} }

// write emits the RUNNING acknowledgement, or a truthful 503 when the job board
// could not record the job — in which case runJob started no work at all, so the
// client is not left holding an ID for something that may or may not be happening.
func (s started) write(m map[string]any, err error) {
	if err != nil {
		jsonErr(s.w, 503, err)
		return
	}
	jsonOut(s.w, m)
}

// runJob records a job, then runs fn in the background and publishes its outcome.
//
// OB-002 changed two things about truthfulness here:
//
//   - It returns an error. If the initial job record cannot be persisted, NO work is
//     launched and the caller reports the failure, rather than handing back an ID the
//     system falsely describes as recorded.
//   - The terminal state is published with the job's artifacts and result in ONE
//     checked write (FinishJob). If that write fails the job is marked unrecorded in
//     the same lock hold, so it is never presented as durable COMPLETED history —
//     not even for the instant between the write failing and this goroutine noticing.
//
// On catalog.json the catalog and jobs.json are two files and this does not make
// them one transaction: the job record is written after the catalog. When the
// catalog write succeeds and the job record does not, the data stays and only the
// bookkeeping is reported as missing. On the catalog database the job board is in
// the database, and the job's end is committed in the same transaction as every
// catalog change not yet committed (CompleteJob), so the two are saved together or
// not at all. Either way, a batch's EndBatch inside fn commits on its own first,
// like the commits a batch makes every few seconds: a crash between the two leaves
// the changes saved and the job INTERRUPTED, never a COMPLETED job without them.
func runJob(app *App, kind, label string, fn func(progress func(float64, string)) (map[string]any, error)) (map[string]any, error) {
	j, jerr := app.Store.NewJob(kind, label)
	if jerr != nil {
		return nil, jerr
	}
	go func() {
		defer app.awake.hold()()
		est := newJobEstimate(time.Now())
		prog := func(p float64, msg string) {
			r := est.observe(p, msg, time.Now()) // bar, MB/s and time left; see jobestimate.go
			l := label
			if r.human != "" {
				l = label + " — " + r.human
			}
			_ = app.Store.SetJob(j.ID, r.p, l, "") // progress only: in-memory, never persisted
			app.Store.SetJobTelemetry(j.ID, r.rate, r.eta, r.scope, r.keepFor, r.done, r.size, r.files, r.filesSize)
		}
		gen := app.Store.SaveGen()
		res, err := fn(prog)
		app.Store.SetJobTelemetry(j.ID, 0, 0, "", 0, 0, 0, 0, 0)
		if err != nil {
			// fn's error already carries any final catalog-flush failure, folded in by
			// endBatchInto, so a job whose work succeeded but whose catalog write did
			// not lands here as FAILED rather than as COMPLETED.
			if serr := app.Store.FinishJob(j.ID, -1, label+" — ERROR: "+storedErrorText(err.Error()), "FAILED", nil, nil); serr != nil {
				app.noteUnrecordedJob(j.ID, "FAILED", serr)
			}
			return
		}
		// Work that succeeded is recorded only once its catalog changes are saved: a
		// save that failed inside the work (some Store methods do not return the
		// error) or one put off by another job's batch is written with the job's
		// completion, and when it cannot be the job is FAILED (CompleteJob). Only the
		// job's own changes count: an earlier failure it did not add to does not fail
		// it. On a read-only catalog (an older app reading a newer one) nothing can be
		// recorded, and the job says so.
		//
		// A job may report its structured artifacts under the "artifacts" key of its
		// result (the show-the-artifact rule, made structural). They are published
		// WITH the terminal status, not after it, so the board never holds a completed
		// job whose outputs are missing.
		arts, _ := res["artifacts"].([]Artifact)
		saveErr, serr := app.Store.CompleteJob(j.ID, gen, label, arts, res)
		if serr != nil {
			status := "COMPLETED"
			if saveErr != nil {
				status = "FAILED"
			}
			app.noteUnrecordedJob(j.ID, status, serr)
		}
	}()
	return map[string]any{"job_id": j.ID, "status": "RUNNING", "label": label}, nil
}

// ---- routes ---------------------------------------------------------------

// register binds a route and, for the OAIS-renamed resources, a deprecated-but-
// working alias: /api/archives -> collections handler, /api/packages -> chunks
// handler. Existing catalogs and scripts using the old paths keep functioning.
func register(mux routeRegistrar, pattern string, h http.HandlerFunc) {
	mux.HandleFunc(pattern, h)
	if strings.Contains(pattern, "/api/collections") {
		mux.HandleFunc(strings.Replace(pattern, "/api/collections", "/api/archives", 1), h)
	} else if strings.Contains(pattern, "/api/chunks") {
		mux.HandleFunc(strings.Replace(pattern, "/api/chunks", "/api/packages", 1), h)
	}
}

func api(mux routeRegistrar, app *App) {
	destructiveRoutes(mux, app)
	leftoverRoutes(mux, app)
	mirrorPreviousRoutes(mux, app)
	exportRoutes(mux, app)
	pickerRoutes(mux, app)
	stagingRoutes(mux, app)
	mux.HandleFunc("POST /api/restore-notice/dismiss", func(w http.ResponseWriter, r *http.Request) {
		jsonResult(w, map[string]any{"dismissed": true}, app.dismissRestoreNotice())
	})
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{"ok": true, "version": appVersion, "schema_version": currentSchemaVersion}
		if ro, why := app.Store.ReadOnly(); ro {
			out["read_only"], out["read_only_reason"] = true, why
		}
		if text := app.restoreNotice(); text != "" {
			out["restore_notice"] = text
		}
		jsonOut(w, out)
	})
	// The few facts the getting-started checklist needs; far lighter than /api/home.
	mux.HandleFunc("GET /api/setup/facts", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.setupFacts())
	})
	mux.HandleFunc("GET /api/preflight", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.Preflight())
	})
	// The Home overview: "what does this tool know about ALL my data?" in one payload.
	// The only live probe (which volumes are connected now) is injected here so the
	// computation itself stays pure/testable.
	mux.HandleFunc("GET /api/home", func(w http.ResponseWriter, r *http.Request) {
		online, known := app.onlineResultIfKnown()
		view, viewErr := app.HomeOverview(online.IDs)
		if viewErr == nil && !known {
			// The drive lookup is slow: the page shows now and asks /api/home/online.
			view.Totals.OnlinePending = true
			view.Totals.VolumesOnline, view.Totals.VolumesSnapshot = 0, 0
		} else if viewErr == nil {
			view.Totals.OnlineUnsure = online.Unsure()
		}
		jsonResult(w, view, viewErr)
	})
	mux.HandleFunc("GET /api/home/online", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.homeOnlineCounts())
	})
	mux.HandleFunc("GET /api/media", func(w http.ResponseWriter, r *http.Request) { jsonOut(w, MediaPresets) })
	mux.HandleFunc("GET /api/pathinfo", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		if p == "" {
			jsonErr(w, 400, fmt.Errorf("path query param required"))
			return
		}
		free, err := pathFree(p)
		// free_bytes is read from the nearest folder that exists; "exists" is about p itself,
		// and only a folder counts.
		st, statErr := os.Stat(p)
		out := map[string]any{"path": p, "free_bytes": free, "exists": statErr == nil && st.IsDir()}
		if statErr == nil && !st.IsDir() {
			out["is_file"] = true
		}
		if err != nil {
			out["error"] = err.Error()
		}
		jsonOut(w, out)
	})

	// Which volume kind a destination looks like (tape, disc, flash drive, SSD, hard
	// drive), from the system's volume information. Empty when it cannot be told.
	mux.HandleFunc("GET /api/destination-kind", func(w http.ResponseWriter, r *http.Request) {
		kind, why := DestinationKind(r.URL.Query().Get("path"))
		jsonOut(w, map[string]any{"kind": kind, "why": why})
	})

	// Read-only folder browser for the path picker. ?files=1 also returns the
	// folder's files so the External-Tools "point me at a binary" picker can select one.
	mux.HandleFunc("GET /api/browse", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		browse := app.Browse
		if q.Get("files") == "1" {
			browse = app.BrowseWithFiles
		}
		res, err := browse(q.Get("path"))
		if err != nil {
			jsonErr(w, 400, fmt.Errorf("cannot read folder: %w", err))
			return
		}
		jsonOut(w, res)
	})
	// System info for the Performance panel: real total/available RAM (CGO-free) and
	// CPU count, so the RAM-buffer field can show "your machine: X total, Y free".
	mux.HandleFunc("GET /api/sysinfo", func(w http.ResponseWriter, r *http.Request) {
		m := SystemMemory()
		blockMB := 64
		if cfg, err := app.LoadConfig(); err == nil && cfg.BlockMB > 0 {
			blockMB = cfg.BlockMB
		}
		capGB, capKnown := bufferRoomGB(blockMB) // what a write starting now could use
		jsonOut(w, map[string]any{
			"memory": m, "buffer_cap_gb": capGB, "buffer_cap_known": capKnown, "cpus": runtime.NumCPU(), "goos": runtime.GOOS, "goarch": runtime.GOARCH,
			"data_dir": app.DataDir,
		})
	})
	// Live Performance strip: the app's OWN transfer rates (per source/destination),
	// buffer state, process CPU%, and machine RAM. Served entirely from the perf meter
	// + meminfo/proccpu — it NEVER takes the catalog mutex, so it can't contend with a
	// running job for the store. The UI polls this every 2s only while the strip is open
	// or a job runs. These are app rates, not whole-system disk activity.
	mux.HandleFunc("GET /api/perf", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.Perf.Sample(time.Now()))
	})
	// External-tools catalog: every optional helper with its detected status, config
	// path, and official download link. Manually-browsed binary paths save via config.
	mux.HandleFunc("GET /api/tools", func(w http.ResponseWriter, r *http.Request) {
		view, viewErr := app.ToolsView()
		jsonResult(w, view, viewErr)
	})
	// "Where your data lives": the plain, honest map of everything the tool writes and
	// what it promises never to touch. Pure surfacing — computed from live config.
	mux.HandleFunc("GET /api/data-map", func(w http.ResponseWriter, r *http.Request) {
		view, viewErr := app.DataMap()
		jsonResult(w, view, viewErr)
	})

	// Mounted removable media (the card/drive picker for the card check).
	mux.HandleFunc("GET /api/mounts", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, enumerateMounts())
	})
	// Card check: read a mounted card/drive and report, by content, how many verified
	// backup copies each file has, where, and when each was last checked. Read-only.
	mux.HandleFunc("POST /api/card-check", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		p := strings.TrimSpace(s(b, "path"))
		if p == "" {
			jsonErr(w, 400, fmt.Errorf("path required (the mounted card or drive)"))
			return
		}
		resp, jerr := runJob(app, "cardcheck", "Check card "+p, func(prog func(float64, string)) (map[string]any, error) {
			res, err := app.CardCheck(p, prog)
			if res == nil {
				return nil, err
			}
			bb, _ := json.Marshal(res)
			var m map[string]any
			_ = json.Unmarshal(bb, &m)
			return m, err
		})
		if jerr != nil {
			jsonErr(w, 503, jerr)
			return
		}
		jsonOut(w, resp)
	})

	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		jsonOut(w, configResponse(cfg, app.KeystoreStatus()))
	})
	mux.HandleFunc("PUT /api/config", func(w http.ResponseWriter, r *http.Request) {
		update, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if readErr != nil {
			jsonErr(w, 400, fmt.Errorf("cannot read configuration update"))
			return
		}
		if _, _, err := decodeConfig(update); err != nil {
			jsonErr(w, 400, err)
			return
		}
		var patch map[string]any
		if err := json.Unmarshal(update, &patch); err != nil {
			jsonErr(w, 400, fmt.Errorf("invalid configuration update"))
			return
		}
		cfg, err := app.SaveConfig(patch)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		app.dropPreflightCache() // the lamp and the checklist read the new settings at once
		jsonOut(w, configResponse(cfg, app.KeystoreStatus()))
	})
	// Remove the stored access token (takes effect at the next start).
	mux.HandleFunc("POST /api/config/remove-token", func(w http.ResponseWriter, r *http.Request) {
		env, err := app.RemoveAuthToken()
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		note := "The stored token was removed. Obelisk keeps using its current token until it is next started; after that, a server on this computer only needs no token, and one reachable from other machines refuses to start until a token is set."
		if env {
			note += " A token is also set in the OBELISK_AUTH_TOKEN or MNEMO_AUTH_TOKEN environment variable; that one still applies."
		}
		jsonOut(w, map[string]any{"removed": true, "env_token": env, "note": note})
	})
	// Program settings held from an app-backup restore (see heldsettings.go):
	// shown, applied with the typed word "Confirm", or discarded.
	mux.HandleFunc("GET /api/config/held-settings", func(w http.ResponseWriter, r *http.Request) {
		h, err := app.HeldSettings()
		jsonResult(w, map[string]any{"held": h}, err)
	})
	mux.HandleFunc("POST /api/config/held-settings/apply", func(w http.ResponseWriter, r *http.Request) {
		cfg, err := app.ApplyHeldSettings(s(body(r), "confirm"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, configResponse(cfg, app.KeystoreStatus()))
	})
	mux.HandleFunc("POST /api/config/held-settings/discard", func(w http.ResponseWriter, r *http.Request) {
		jsonResult(w, map[string]any{"discarded": true}, app.DiscardHeldSettings())
	})
	// First-run setup interview (see setup.go). GET returns the derived state for the
	// current config (summary + scoped checklist facts); POST applies answers coherently.
	mux.HandleFunc("GET /api/setup", func(w http.ResponseWriter, r *http.Request) {
		view, viewErr := app.SetupState()
		jsonResult(w, view, viewErr)
	})
	mux.HandleFunc("POST /api/setup", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		res, err := app.ApplySetup(SetupAnswers{
			Skipped:         bl(b, "skipped"),
			DataKind:        s(b, "data_kind"),
			PrimaryLocation: s(b, "primary_location"),
			BackupTargets:   strList(b, "backup_targets"),
			UIMode:          s(b, "ui_mode"),
			IntegrityPreset: s(b, "integrity_preset"),
		})
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, res)
	})
	// App-state backup (see appbackup.go): one plain-tar file + a .sha256 sidecar that
	// carries the whole brain (catalog, config, job history, format overrides) to a new
	// machine. Keystores are excluded unless include_keys is set.
	// The portable catalog: the whole catalog as a catalog.json document
	// (catalog_export.go), on either engine.
	mux.HandleFunc("POST /api/catalog/export", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		dest := s(b, "dest_dir")
		if strings.TrimSpace(dest) == "" {
			jsonErr(w, 400, fmt.Errorf("dest_dir (a destination folder) required"))
			return
		}
		if !outFolderGate(w, app, dest) {
			return
		}
		startedOn(w).write(runJob(app, "catalog-export", "Export the portable catalog → "+dest, func(p func(float64, string)) (map[string]any, error) {
			p(0.1, "writing the catalog")
			res, err := app.ExportPortableCatalog(dest)
			if err != nil {
				return nil, err
			}
			arts := []Artifact{{Kind: "export", Label: filepath.Base(res.Path), Path: res.Path, Size: res.Bytes}}
			return map[string]any{"path": res.Path, "sha256": res.SHA256, "bytes": res.Bytes, "artifacts": arts}, nil
		}))
	})
	mux.HandleFunc("POST /api/appbackup/export", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		dest := s(b, "dest_dir")
		if strings.TrimSpace(dest) == "" {
			jsonErr(w, 400, fmt.Errorf("dest_dir (a destination folder) required"))
			return
		}
		if !outFolderGate(w, app, dest) {
			return
		}
		includeKeys := bl(b, "include_keys")
		startedOn(w).write(runJob(app, "appbackup", "Back up app records → "+dest, func(p func(float64, string)) (map[string]any, error) {
			p(0.1, "gathering records")
			res, err := app.ExportAppBackup(dest, includeKeys)
			if err != nil {
				return nil, err
			}
			arts := []Artifact{
				{Kind: "export", Label: filepath.Base(res.TarPath), Path: res.TarPath, Size: res.Bytes},
				{Kind: "file", Label: filepath.Base(res.SidecarPath), Path: res.SidecarPath},
			}
			return map[string]any{
				"tar_path": res.TarPath, "sidecar_path": res.SidecarPath, "bytes": res.Bytes,
				"member_count": res.MemberCount, "includes_keys": res.IncludesKeys, "artifacts": arts,
				"scan_files_left_out": res.ScanFilesLeftOut,
			}, nil
		}))
	})
	// Read-only validation for a pre-restore preview: hashes + schema check, no writes.
	mux.HandleFunc("POST /api/appbackup/inspect", func(w http.ResponseWriter, r *http.Request) {
		tarPath := s(body(r), "tar_path")
		if strings.TrimSpace(tarPath) == "" {
			jsonErr(w, 400, fmt.Errorf("tar_path required"))
			return
		}
		man, err := app.InspectAppBackup(tarPath)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, man)
	})
	// Restore REPLACES current records (after backing them up first). Verifies the
	// bundle end-to-end before touching anything; reopens + swaps the store on success.
	// Gated: prepare op "appbackup-restore" {tar_path}, then execute with "Overwrite".
	mux.HandleFunc("POST /api/appbackup/restore", func(w http.ResponseWriter, r *http.Request) {
		needsConfirmation(w, "appbackup-restore")
	})
	// Data-dir migration (see migrate.go): a Mnemosyne user whose records live in the
	// pre-rename ~/.mnemo is running out of it via the silent fallback. Offer a
	// one-time COPY (never move) into ~/.obelisk, verified by hash before switching.
	mux.HandleFunc("GET /api/data-migration", func(w http.ResponseWriter, r *http.Request) {
		legacy, target := legacyAndTargetDataDirs()
		jsonOut(w, map[string]any{"available": app.LegacyDataDirMigrationAvailable(), "from": legacy, "to": target})
	})
	mux.HandleFunc("POST /api/data-migration", func(w http.ResponseWriter, r *http.Request) {
		res, err := app.MigrateLegacyDataDir()
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, res)
	})
	// Integrity presets — unify the assurance knobs into ARCHIVAL/BALANCED/FAST,
	// globally or per archive. Individual knobs stay editable (→ "Custom").
	mux.HandleFunc("GET /api/integrity", func(w http.ResponseWriter, r *http.Request) {
		cid, _ := strconv.Atoi(r.URL.Query().Get("collection_id"))
		view, viewErr := app.integrityView(cid)
		jsonResult(w, view, viewErr)
	})
	mux.HandleFunc("PUT /api/integrity", func(w http.ResponseWriter, r *http.Request) {
		iv, err := app.applyGlobalIntegrity(body(r))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		app.Store.Log("integrity", fmt.Sprintf("global → %s (build_verify=%s, par2=%d%%, routine=%s, due=%dmo)",
			iv.Preset, iv.BuildVerify, iv.Par2Redundancy, iv.RoutineVerifyLevel, iv.VerifyDueMonths))
		view, viewErr := app.integrityView(0)
		jsonResult(w, view, viewErr)
	})
	register(mux, "GET /api/collections/{id}/integrity", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		view, viewErr := app.integrityView(id)
		jsonResult(w, view, viewErr)
	})
	register(mux, "PUT /api/collections/{id}/integrity", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		c := app.Store.Collection(id)
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		iv, err := app.applyArchiveIntegrity(id, body(r))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		app.Store.Log("integrity", fmt.Sprintf("%s → %s (build_verify=%s, par2=%d%%)", c.Name, iv.Preset, iv.BuildVerify, iv.Par2Redundancy))
		view, viewErr := app.integrityView(id)
		jsonResult(w, view, viewErr)
	})

	// Space advice — the single source of truth for "do I have room?" so the UI
	// never re-implements the staging math. See space.go.
	mux.HandleFunc("GET /api/space-advice", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		cid, _ := strconv.Atoi(q.Get("collection_id"))
		chid, _ := strconv.Atoi(q.Get("chunk_id"))
		view, viewErr := app.SpaceAdvice(cid, chid, q.Get("dest"))
		jsonResult(w, view, viewErr)
	})

	// collections + scan
	register(mux, "GET /api/collections", func(w http.ResponseWriter, r *http.Request) {
		type row struct {
			*Collection
			Files  int            `json:"files"`
			Bytes  int64          `json:"bytes"`
			Chunks int            `json:"chunks"`
			Drift  map[string]any `json:"drift,omitempty"`
			// LastScanAt is when the newest finished scan of this archive ended, read from
			// the job list (no walk of the files). The page uses it to tell a drift report
			// that is older than the catalog.
			LastScanAt *time.Time `json:"last_scan_at,omitempty"`
		}
		lastScan := app.Store.LastScanTimes()
		var out []row
		for _, c := range app.Store.Collections() {
			n, b, err := app.Store.FileStats(c.ID)
			if err != nil {
				jsonErr(w, 500, err)
				return
			}
			rw := row{Collection: c, Files: n, Bytes: b, Chunks: len(app.Store.Chunks(c.ID))}
			if t, ok := lastScan[c.ID]; ok {
				rw.LastScanAt = &t
			}
			if d := app.Store.DriftReport(c.ID); d != nil {
				info := d.InfoCounts["new"] + d.InfoCounts["modified"] + d.InfoCounts["missing"] + d.InfoCounts["moved"]
				rw.Drift = map[string]any{"at": d.At, "changes": d.Changes(), "unknown": d.Unknown(), "informational": info}
			}
			out = append(out, rw)
		}
		jsonOut(w, out)
	})
	register(mux, "POST /api/collections", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		name := s(b, "name")
		if name == "" {
			jsonErr(w, 400, fmt.Errorf("name required"))
			return
		}
		// The one plain question at create time: sourceless (scattered drives) or
		// sourced (one main place / NAS). Accept either kind or a sourceless bool.
		kind := ArchiveSourced
		if strings.EqualFold(s(b, "kind"), ArchiveSourceless) || bl(b, "sourceless") {
			kind = ArchiveSourceless
		}
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		coll := app.Store.AddCollectionKind(name, kind)
		// Honor the configured default protection profile (blank = the built-in 3-2-1
		// default AddCollectionKind already assigned). Best-effort: a bad id is ignored.
		if dp := strings.TrimSpace(cfg.DefaultProfile); dp != "" && dp != DefaultProfileID {
			_ = app.Store.SetAssignment(coll.ID, "", dp)
		}
		jsonOut(w, coll)
	})
	// ---- archive removal: Retire (reversible, two tiers) + Remove (permanent, guarded).
	// All record-only: files on disk are never touched. ----
	register(mux, "POST /api/collections/{id}/retire", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		hidden := bl(body(r), "hidden")
		if err := app.Store.SetCollectionRetired(id, true, hidden); err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"retired": true, "retire_hidden": hidden})
	})
	register(mux, "POST /api/collections/{id}/unretire", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		if err := app.Store.SetCollectionRetired(id, false, false); err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"retired": false})
	})
	// The Remove guard's "save a fresh Structure Export to a folder you choose" button.
	register(mux, "POST /api/collections/{id}/structure-export-save", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		dir := s(body(r), "dir")
		if strings.TrimSpace(dir) != "" && !outFolderGate(w, app, dir) {
			return
		}
		hold, ok := holdPacking(w, app, "An export", id)
		if !ok {
			return
		}
		defer hold.done()
		paths, err := app.writeStructureExportTo(id, dir)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"saved": paths})
	})
	// Counts the Remove dialog states plainly ("forgets where N files are stored; your
	// V tapes are untouched"), and which guard branch applies.
	register(mux, "GET /api/collections/{id}/removal-info", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		c := app.Store.Collection(id)
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		chunks := app.Store.Chunks(id)
		vols := map[int]bool{}
		copies := 0
		for _, ch := range chunks {
			for _, cp := range ch.Copies {
				if !cp.Superseded {
					copies++
					vols[cp.VolumeID] = true
				}
			}
			for _, sg := range ch.allTapes() {
				if sg.VolumeID != 0 {
					vols[sg.VolumeID] = true
				}
			}
		}
		nFiles, _, err := app.Store.FileStats(id)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, map[string]any{"name": c.Name, "files": nFiles,
			"folders": len(app.Store.FoldersOf(id)), "packages": len(chunks), "copies": copies,
			"volumes": len(vols), "guarded": len(chunks) > 0})
	})
	register(mux, "DELETE /api/collections/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		// Gated: prepare op "archive-remove" {id, confirm_name, export_dir}, then
		// execute with "Delete".
		needsConfirmation(w, "archive-remove")
	})
	register(mux, "POST /api/collections/{id}/scan", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		root := s(body(r), "path")
		c := app.Store.Collection(id)
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		if c.IsSourceless() {
			jsonErr(w, 400, refusalSourcelessScan(c.Name))
			return
		}
		if root == "" {
			jsonErr(w, 400, fmt.Errorf("path required"))
			return
		}
		hold, ok := holdScan(w, app, id)
		if !ok {
			return
		}
		defer hold.done()
		startedOn(w).write(hold.runScan("scan", "Scan "+root, root, func(p func(float64, string)) (map[string]any, error) {
			n, problems, err := app.ScanFolder(id, root, p)
			if err != nil {
				return nil, err
			}
			// Scope + artifact: a scan cataloged n files under this archive; "View
			// results" opens the Explorer scoped to the scanned folder. Any files the
			// scan could not catalog ride along under "problems" so the job result can
			// surface them instead of dropping them silently.
			return map[string]any{
				"files": n, "collection_id": id, "path": root, "problems": problems,
				"artifacts": []Artifact{{
					Kind: "catalog", Label: fmt.Sprintf("%d files cataloged", n), Count: n,
					ShowView: "explore", ShowID: id, ShowPath: root,
				}},
			}, nil
		}))
	})
	// Adopt a folder-"drive" of loose files into a SOURCELESS archive (union by hash).
	register(mux, "POST /api/collections/{id}/adopt-folder", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		b := body(r)
		path := s(b, "path")
		// The drive is asked about before a volume is made, so a refusal leaves none.
		c, ok := adoptFolderAsked(w, app, id, path)
		if !ok {
			return
		}
		vid, nl, nk := volumeAsked(b)
		dr, unsure, label, err := app.driveDecide(vid, nl, nk, driveFolder(path), app.allSources())
		if err == nil && unsure && !bl(b, "confirm_drive") {
			err = unconfirmedRefusal(label)
		}
		if err != nil {
			driveErr(w, err, nil)
			return
		}
		vol := resolveVolume(app, b, dr)
		startedOn(w).write(runJob(app, "adopt-folder", "Adopt drive → "+c.Name, func(p func(float64, string)) (map[string]any, error) {
			return app.AdoptFolder(path, id, vol, p, unsure)
		}))
	})
	// The drive question of adopt-folder for a volume about to be made, asked before it
	// is made, so that a no leaves nothing behind. It makes and records nothing.
	register(mux, "POST /api/collections/{id}/adopt-folder/check", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		path := s(b, "path")
		if _, ok := adoptFolderAsked(w, app, pathID(r), path); !ok {
			return
		}
		vid, nl, nk := volumeAsked(b)
		if _, ok := driveGate(w, app, vid, nl, nk, driveFolder(path), app.allSources(), bl(b, "confirm_drive")); !ok {
			return
		}
		jsonOut(w, map[string]any{"ok": true})
	})
	register(mux, "POST /api/collections/{id}/reconcile", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		c := app.Store.Collection(id)
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		if c.IsSourceless() {
			jsonErr(w, 400, refusalSourcelessReconcile(c.Name))
			return
		}
		scope := s(body(r), "scope_prefix")
		label := "Rescan & compare " + c.Name
		if disp := app.Store.scopeDisplay(id, scope); disp != "" {
			label += " — " + disp
		}
		hold, ok := holdScan(w, app, id)
		if !ok {
			return
		}
		defer hold.done()
		startedOn(w).write(hold.runRescan(label, scope, func(p func(float64, string)) (map[string]any, error) {
			d, unread, err := app.reconcileNoting(id, scope, p)
			var res map[string]any
			if d != nil {
				res = map[string]any{"collection_id": id, "changes": d.Changes(), "unknown": d.Unknown(), "scoped": scope != ""}
				noteRescanRead(res, scope, unread)
				if scope == "" {
					// Whole-archive run persists the badge-linked report — deep-link to it.
					res["artifacts"] = []Artifact{{
						Kind: "drift", Label: driftLabel(d),
						Count: d.Changes(), ShowView: "drift", ShowID: id,
					}}
				} else {
					// Scoped run is transient (badge untouched); surface its report inline.
					res["drift"] = d
				}
			}
			return res, err
		}))
	})
	register(mux, "GET /api/collections/{id}/drift", func(w http.ResponseWriter, r *http.Request) {
		d, err := app.Store.DriftReportWithItems(pathID(r))
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		if d == nil {
			jsonErr(w, 404, fmt.Errorf("no reconcile report yet — run Rescan & compare"))
			return
		}
		jsonOut(w, d)
	})
	// The source folders scanned into an archive — the mirror dialog's folder picker.
	register(mux, "GET /api/collections/{id}/folders", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		count := map[int]int{}
		var bytes = map[int]int64{}
		for f, err := range app.Store.FilesOf(id) {
			if err != nil {
				jsonErr(w, 500, err)
				return
			}
			count[f.FolderID]++
			bytes[f.FolderID] += f.SizeBytes
		}
		out := []map[string]any{}
		for _, fo := range app.Store.FoldersOf(id) {
			out = append(out, map[string]any{"id": fo.ID, "path": fo.Path, "files": count[fo.ID], "bytes": bytes[fo.ID]})
		}
		jsonOut(w, out)
	})
	// Native MIRROR backup: copy an archive's files to one or more volumes as PLAIN
	// FILES (copy-then-verify each), one background job PER VOLUME so several
	// spinning drives fill concurrently. The complement to sealed packages.
	mux.HandleFunc("POST /api/mirror", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		cid := int(f(b, "collection_id"))
		coll := app.Store.Collection(cid)
		if coll == nil {
			jsonErr(w, 400, fmt.Errorf("collection_id required (the archive to mirror)"))
			return
		}
		hold, ok := holdPacking(w, app, "A mirror", cid)
		if !ok {
			return
		}
		defer hold.done()
		folderIDs := intList(b, "folder_ids")
		scope := s(b, "scope_prefix")
		scopeDisp := app.Store.scopeDisplay(cid, scope)
		throttle := f(b, "throttle_mbps")
		targets, _ := b["targets"].([]any)
		if len(targets) == 0 {
			jsonErr(w, 400, fmt.Errorf("at least one target {dest_dir, volume_id} required"))
			return
		}
		// Every destination must be acceptable, or chosen by the user, before any job
		// starts: one refused or undecided target stops the whole request.
		targetReads := map[string]DriveRead{}
		// Each target is asked about by name, and confirmed on its own: one yes never
		// covers a drive the question didn't name. A request with one target may
		// confirm it at the top.
		var asked, askedDests []string
		for _, t := range targets {
			tm, _ := t.(map[string]any)
			if dest := s(tm, "dest_dir"); strings.TrimSpace(dest) != "" && !destinationGate(w, app, dest) {
				return
			}
			if dest := s(tm, "dest_dir"); strings.TrimSpace(dest) != "" {
				vid, nl, nk := volumeAsked(tm)
				r, unconfirmed, label, err := app.driveDecide(vid, nl, nk, driveFolder(dest), app.sourceFolders(cid))
				if err != nil {
					driveErr(w, err, nil)
					return
				}
				if unconfirmed && !bl(tm, "confirm_drive") && !(len(targets) == 1 && bl(b, "confirm_drive")) {
					asked = append(asked, fmt.Sprintf("%s is on %s", dest, label))
					askedDests = append(askedDests, dest)
				}
				targetReads[dest] = r
			}
		}
		if len(asked) > 0 {
			driveErr(w, unconfirmedTargets(asked), map[string]any{"targets": askedDests})
			return
		}
		jobs := []map[string]any{}
		for _, t := range targets {
			tm, _ := t.(map[string]any)
			dest := s(tm, "dest_dir")
			if strings.TrimSpace(dest) == "" {
				jsonErr(w, 400, fmt.Errorf("each target needs a dest_dir"))
				return
			}
			vol := resolveVolume(app, tm, targetReads[dest], app.sourceFolders(cid)...) // volume_id or inline new_volume
			if vol <= 0 {
				jsonErr(w, 400, fmt.Errorf("each target needs a volume_id or new_volume"))
				return
			}
			if err := sealGuard(app, vol); err != nil {
				jsonErr(w, 409, err)
				return
			}
			label := fmt.Sprintf("Mirror %s → %s", coll.Name, dest)
			if scopeDisp != "" {
				label = fmt.Sprintf("Mirror %s — %s → %s", coll.Name, scopeDisp, dest)
			}
			// One job per volume — they run concurrently (v1's multi-volume copy).
			resp, jerr := hold.runCopy("mirror", label, vol, func(p func(float64, string)) (map[string]any, error) {
				mr, err := app.MirrorToVolume(cid, folderIDs, dest, vol, throttle, scope, p)
				var res map[string]any
				if mr != nil {
					res = map[string]any{"mirrored": mr.Mirrored, "bytes": mr.Bytes, "sidecar": mr.Sidecar, "failed": mr.Failed, "dest": mr.Dest, "destination_notes": mr.DestinationNotes}
					mr.KeptSummary.addTo(res)
					mr.addWarnings(res)
				}
				return res, err
			})
			if jerr != nil {
				// This volume's job was never recorded and never started. Report it in
				// place of a job id so the caller cannot mistake it for one running.
				jobs = append(jobs, map[string]any{"volume_id": vol, "dest_dir": dest,
					"status": "NOT_STARTED", "error": jerr.Error()})
				continue
			}
			resp["volume_id"] = vol
			resp["dest_dir"] = dest
			jobs = append(jobs, resp)
		}
		jsonOut(w, map[string]any{"jobs": jobs})
	})

	// ---- destination checks and choices (see destchoice.go) ----
	// Read-only, and creates nothing: may Obelisk write to this folder, and what must
	// the user decide? A folder that does not exist yet comes back as "create".
	mux.HandleFunc("POST /api/destinations/check", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.Store.CheckDestination(s(body(r), "path")))
	})
	// "Create <folder>": the user confirmed creating the folder the check showed.
	// It is created empty, then checked; the answer may still need a choice.
	mux.HandleFunc("POST /api/destinations/create", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		confirmed, _ := b["confirm"].(bool)
		c, err := app.Store.CreateDestination(s(b, "path"), s(b, "folder"), confirmed)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, c)
	})
	// "Use it anyway": the user typed the confirmation word for the fingerprint shown.
	mux.HandleFunc("POST /api/destinations/use-anyway", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		c, err := app.Store.ChooseUseAnyway(s(b, "path"), s(b, "fingerprint"), s(b, "typed"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, c)
	})
	// "Make this folder private": first the exact change, then (confirmed) apply it.
	mux.HandleFunc("POST /api/destinations/make-private/preview", func(w http.ResponseWriter, r *http.Request) {
		plan, err := app.Store.PreviewMakePrivate(s(body(r), "path"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, plan)
	})
	mux.HandleFunc("POST /api/destinations/make-private/apply", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		confirmed, _ := b["confirm"].(bool)
		c, err := app.Store.ApplyMakePrivate(s(b, "path"), s(b, "token"), confirmed)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, c)
	})

	// ---- incremental "back up changes" (see incremental.go) ----
	// Preview the delta: file count, bytes, per-role breakdown, and a fit check.
	register(mux, "POST /api/collections/{id}/backup-delta", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		hold, ok := holdPacking(w, app, "A backup", id)
		if !ok {
			return
		}
		defer hold.done()
		b := body(r)
		// volume_id may be 0 here (previewing before registering a volume inline) — a
		// fresh volume holds nothing, so the delta is the whole in-scope set.
		volID := int(f(b, "volume_id"))
		d, err := app.BackupDeltaPreview(id, intList(b, "folder_ids"), volID, s(b, "base"), s(b, "mode"), s(b, "dest_dir"), s(b, "scope_prefix"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, app.deltaAnswer(d, id, intList(b, "folder_ids"), s(b, "scope_prefix")))
	})
	// Run the incremental backup of the delta onto a volume (mirror or package).
	register(mux, "POST /api/collections/{id}/backup-changes", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		coll := app.Store.Collection(id)
		if coll == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		hold, ok := holdPacking(w, app, "A backup", id)
		if !ok {
			return
		}
		defer hold.done()
		b := body(r)
		// A chosen media type is checked before a volume is made for it.
		if mk := s(b, "media_kind"); mk != "" {
			vk := ""
			if vid := int(f(b, "volume_id")); vid > 0 {
				if v := app.Store.Volume(vid); v != nil {
					vk = v.Kind
				}
			} else if nv, ok := b["new_volume"].(map[string]any); ok {
				vk = normalizeKind(s(nv, "kind"))
			}
			if err := checkMediaKind(mk, vk, normMode(s(b, "mode"), &Volume{Kind: vk})); err != nil {
				jsonErr(w, 400, err)
				return
			}
		}
		// Only mirror mode writes into dest_dir (package mode plans packages): that is the
		// drive the volume is checked against.
		vid, nl, nk := volumeAsked(b)
		modeVol := app.Store.Volume(vid)
		if modeVol == nil {
			modeVol = &Volume{Kind: nk}
		}
		driveDest := ""
		if normMode(s(b, "mode"), modeVol) == ModeMirror {
			driveDest = strings.TrimSpace(s(b, "dest_dir"))
		}
		var dr DriveRead
		if driveDest != "" {
			var ok bool
			if dr, ok = driveGate(w, app, vid, nl, nk, driveFolder(driveDest), app.sourceFolders(id), bl(b, "confirm_drive")); !ok {
				return
			}
		}
		vol := resolveVolume(app, b, dr, app.sourceFolders(id)...)
		if vol <= 0 {
			jsonErr(w, 400, fmt.Errorf("volume_id or new_volume required"))
			return
		}
		if err := sealGuard(app, vol); err != nil {
			jsonErr(w, 409, err)
			return
		}
		folderIDs := intList(b, "folder_ids")
		base, mode, dest, throttle := s(b, "base"), s(b, "mode"), s(b, "dest_dir"), f(b, "throttle_mbps")
		scope := s(b, "scope_prefix")
		// Only mirror mode writes into dest_dir; package mode plans packages.
		if strings.TrimSpace(dest) != "" && normMode(mode, app.Store.Volume(vol)) == ModeMirror && !destinationGate(w, app, dest) {
			return
		}
		volLabel := nonEmpty(app.Store.Volume(vol).Label, "volume")
		label := fmt.Sprintf("Back up changes: %s → %s", coll.Name, volLabel)
		if disp := app.Store.scopeDisplay(id, scope); disp != "" {
			label = fmt.Sprintf("Back up changes — %s → %s", disp, volLabel)
		}
		run := hold.runJob
		if normMode(mode, app.Store.Volume(vol)) == ModeMirror { // package mode copies nothing
			run = func(kind, label string, fn func(func(float64, string)) (map[string]any, error)) (map[string]any, error) {
				return hold.runCopy(kind, label, vol, fn)
			}
		}
		resp, jerr := run("incremental", label, func(p func(float64, string)) (map[string]any, error) {
			res, err := app.BackupChangesSized(s(b, "media_kind"), id, folderIDs, vol, base, mode, dest, throttle, scope, p)
			if res == nil {
				return nil, err
			}
			out := map[string]any{"files": res.Files, "bytes": res.Bytes, "mode": res.Mode, "base": res.Base,
				"name": res.Name, "session_id": res.SessionID, "sidecar": res.Sidecar, "planned": res.Planned,
				"message": res.Message, "dest": res.Dest, "changed": res.Changed, "failed": res.Failed, "destination_notes": res.DestinationNotes, "warnings": res.Warnings}
			res.KeptSummary.addTo(out)
			app.noteRunCounts(out, id, folderIDs, scope, res.Files)
			return out, err
		})
		if jerr != nil {
			jsonErr(w, 503, jerr)
			return
		}
		resp["volume_id"] = vol
		jsonOut(w, resp)
	})
	// The Backup History list on an archive (newest first).
	register(mux, "GET /api/collections/{id}/backup-history", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.Store.BackupSessions(pathID(r)))
	})

	mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		cid, _ := strconv.Atoi(q.Get("collection_id"))
		eid, _ := strconv.Atoi(q.Get("event_id")) // >0 = that event; -1 = only unassigned
		sq := SearchQuery{
			Text: q.Get("q"), Hash: q.Get("hash"), Ext: q.Get("ext"),
			Status: q.Get("status"), CollectionID: cid, Limit: 200,
			Role: q.Get("role"), EventID: eid,
		}
		// Date filters accept a plain date (2019-10-01) or full RFC3339. "To" without
		// a time covers the whole day.
		sq.From = parseSearchDate(q.Get("from"), false)
		sq.To = parseSearchDate(q.Get("to"), true)
		found, err := app.Store.Search(sq)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, found)
	})

	// ---- Events -----------------------------------------------------------
	// List events (optionally scoped to an archive) with their protection rollup.
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		cid, _ := strconv.Atoi(r.URL.Query().Get("collection_id"))
		rollups, err := app.Store.EventRollups(cid)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, map[string]any{"events": app.Store.Events(cid), "rollups": rollups})
	})
	// Create one event (manual, or a confirmed harvested/clustered proposal).
	mux.HandleFunc("POST /api/events", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		name := strings.TrimSpace(s(b, "name"))
		if name == "" {
			jsonErr(w, 400, fmt.Errorf("event name required"))
			return
		}
		ev := app.Store.AddEvent(&Event{
			Name: name, EventType: s(b, "event_type"), Year: int(f(b, "year")),
			CaptureStart: parseSearchDate(s(b, "capture_start"), false),
			CaptureEnd:   parseSearchDate(s(b, "capture_end"), true),
			Notes:        s(b, "notes"), CollectionID: int(f(b, "collection_id")),
			FolderHint: s(b, "folder_hint"), Source: nonEmpty(s(b, "source"), "MANUAL"),
		})
		if ids := intList(b, "file_ids"); len(ids) > 0 { // clustered proposal carries its members
			if _, err := app.Store.AssignFilesToEvent(ids, ev.ID); err != nil {
				jsonErr(w, 500, err)
				return
			}
		}
		jsonOut(w, ev)
	})
	// Save a batch of proposed events (from clustering or inference harvest).
	mux.HandleFunc("POST /api/events/batch", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			CollectionID int             `json:"collection_id"`
			Source       string          `json:"source"`
			Events       []ProposedEvent `json:"events"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			jsonErr(w, 400, err)
			return
		}
		created := []*Event{}
		for _, pe := range in.Events {
			if strings.TrimSpace(pe.Name) == "" {
				continue
			}
			ev := app.Store.AddEvent(&Event{
				Name: pe.Name, EventType: pe.EventType, Year: pe.Year,
				CaptureStart: pe.CaptureStart, CaptureEnd: pe.CaptureEnd,
				CollectionID: in.CollectionID, FolderHint: pe.FolderHint,
				Source: nonEmpty(in.Source, "CLUSTERED"),
			})
			if len(pe.FileIDs) > 0 {
				if _, err := app.Store.AssignFilesToEvent(pe.FileIDs, ev.ID); err != nil {
					jsonErr(w, 500, err)
					return
				}
			}
			created = append(created, ev)
		}
		jsonOut(w, map[string]any{"created": created})
	})
	// Cluster a (chaotic) archive's dated files into proposed events by EXIF density.
	mux.HandleFunc("POST /api/events/cluster", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		cid := int(f(b, "collection_id"))
		if cid == 0 {
			jsonErr(w, 400, fmt.Errorf("collection_id required"))
			return
		}
		props, err := app.ClusterEvents(cid, int(f(b, "min_files")), int(f(b, "span_days")))
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, map[string]any{"proposed": props, "count": len(props)})
	})
	// Event detail: the record, its rollup, and its member files (with locations).
	mux.HandleFunc("GET /api/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		ev := app.Store.Event(pathID(r))
		if ev == nil {
			jsonErr(w, 404, fmt.Errorf("event not found"))
			return
		}
		files, err := app.Store.Search(SearchQuery{EventID: ev.ID, Limit: 100000})
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		var roll *EventRollup
		rollups, err := app.Store.EventRollups(ev.CollectionID)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		for _, rr := range rollups {
			if rr.EventID == ev.ID {
				r2 := rr
				roll = &r2
				break
			}
		}
		jsonOut(w, map[string]any{"event": ev, "rollup": roll, "files": files})
	})
	// Update an event's editable fields.
	mux.HandleFunc("POST /api/events/{id}/update", func(w http.ResponseWriter, r *http.Request) {
		ev := app.Store.Event(pathID(r))
		if ev == nil {
			jsonErr(w, 404, fmt.Errorf("event not found"))
			return
		}
		b := body(r)
		if v := strings.TrimSpace(s(b, "name")); v != "" {
			ev.Name = v
		}
		if _, ok := b["event_type"]; ok {
			ev.EventType = s(b, "event_type")
		}
		if _, ok := b["year"]; ok {
			ev.Year = int(f(b, "year"))
		}
		if _, ok := b["notes"]; ok {
			ev.Notes = s(b, "notes")
		}
		if v := s(b, "capture_start"); v != "" {
			ev.CaptureStart = parseSearchDate(v, false)
		}
		if v := s(b, "capture_end"); v != "" {
			ev.CaptureEnd = parseSearchDate(v, true)
		}
		app.Store.UpdateEvent(ev)
		jsonOut(w, ev)
	})
	// Gated: prepare op "record-delete" {kind:"event", id}, then execute with "Delete".
	mux.HandleFunc("POST /api/events/{id}/delete", func(w http.ResponseWriter, r *http.Request) {
		needsConfirmation(w, "record-delete")
	})
	// Magnet suggestions: unassigned files whose capture dates fall in this event's
	// range, grouped for accept/reject.
	mux.HandleFunc("GET /api/events/{id}/suggestions", func(w http.ResponseWriter, r *http.Request) {
		if app.Store.Event(pathID(r)) == nil {
			jsonErr(w, 404, fmt.Errorf("event not found"))
			return
		}
		groups, err := app.SuggestForEvent(pathID(r))
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, map[string]any{"groups": groups})
	})
	// Accept/assign files to an event (file_ids), or unassign (event_id omitted → 0).
	mux.HandleFunc("POST /api/events/{id}/assign", func(w http.ResponseWriter, r *http.Request) {
		ev := app.Store.Event(pathID(r))
		if ev == nil {
			jsonErr(w, 404, fmt.Errorf("event not found"))
			return
		}
		b := body(r)
		n, err := app.Store.AssignFilesToEvent(intList(b, "file_ids"), ev.ID)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, map[string]any{"assigned": n})
	})
	mux.HandleFunc("POST /api/events/{id}/unassign", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		n, err := app.Store.AssignFilesToEvent(intList(b, "file_ids"), 0)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, map[string]any{"unassigned": n})
	})

	// ---- Templates --------------------------------------------------------
	mux.HandleFunc("GET /api/templates", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"templates": app.Store.Templates(), "tokens": routeTokens,
			"roles": []string{RoleOriginals, RoleDeliverables, RoleSidecars, RoleProject, RoleOther}})
	})
	mux.HandleFunc("POST /api/templates", func(w http.ResponseWriter, r *http.Request) {
		var t Template
		if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
			jsonErr(w, 400, err)
			return
		}
		if strings.TrimSpace(t.Name) == "" {
			jsonErr(w, 400, fmt.Errorf("template name required"))
			return
		}
		t.BuiltIn = false
		if len(t.EventTypes) == 0 {
			t.EventTypes = append([]string(nil), defaultEventVocabulary...)
		}
		jsonOut(w, app.Store.AddTemplate(&t))
	})
	mux.HandleFunc("POST /api/templates/{id}/update", func(w http.ResponseWriter, r *http.Request) {
		t := app.Store.Template(pathID(r))
		if t == nil {
			jsonErr(w, 404, fmt.Errorf("template not found"))
			return
		}
		var in Template
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			jsonErr(w, 400, err)
			return
		}
		if strings.TrimSpace(in.Name) != "" {
			t.Name = in.Name
		}
		if in.EventTypes != nil {
			t.EventTypes = in.EventTypes
		}
		if in.Routes != nil {
			t.Routes = in.Routes
		}
		t.GroupNoun = strings.TrimSpace(in.GroupNoun)
		app.Store.UpdateTemplate(t)
		jsonOut(w, t)
	})
	// Gated: prepare op "record-delete" {kind:"template", id}, then execute with "Delete".
	mux.HandleFunc("POST /api/templates/{id}/delete", func(w http.ResponseWriter, r *http.Request) {
		needsConfirmation(w, "record-delete")
	})
	// Live consequence preview for an UNSAVED (being-edited) template against the real
	// catalog: how many files it places, match no route, and collide.
	mux.HandleFunc("POST /api/templates/preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Template     Template `json:"template"`
			CollectionID int      `json:"collection_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			jsonErr(w, 400, err)
			return
		}
		pv, err := app.RoutePreview(&in.Template, in.CollectionID)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, pv)
	})

	// ---- Structure inference ----------------------------------------------
	// Point at an organized tree → detect its {year}/{event_type}/{event} pattern,
	// propose a template, and harvest an Event per leaf folder (read-only walk).
	mux.HandleFunc("POST /api/infer-structure", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		root := strings.TrimSpace(s(b, "root"))
		if root == "" {
			jsonErr(w, 400, fmt.Errorf("root (the organized folder to learn from) required"))
			return
		}
		inf, err := app.InferStructure(root)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"structure": inf,
			"template_proposal": app.ProposeTemplateFromInference(inf, s(b, "template_name"))})
	})

	// ---- Conflicts (same logical file, different bytes) -------------------
	// The review queue: true content conflicts with both versions side by side.
	// open=1 (default) filters to unresolved; collection_id scopes to an archive.
	mux.HandleFunc("GET /api/conflicts", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		cid, _ := strconv.Atoi(q.Get("collection_id"))
		openOnly := q.Get("open") != "0"
		views, err := app.Store.ConflictViews(cid, openOnly)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, map[string]any{"conflicts": views,
			"open_total": app.Store.OpenConflictCount(cid)})
	})
	// Re-run detection for an archive (usually automatic at ingest; this is a manual
	// refresh, e.g. after editing metadata).
	mux.HandleFunc("POST /api/conflicts/detect", func(w http.ResponseWriter, r *http.Request) {
		cid := int(f(body(r), "collection_id"))
		if cid == 0 {
			jsonErr(w, 400, fmt.Errorf("collection_id required"))
			return
		}
		scan, err := app.DetectConflicts(cid)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, scan)
	})
	// Record a human decision: {"resolution":"CANONICAL","canonical_file_id":N} keeps
	// one version and folds the rest into its retained history; {"resolution":
	// "KEEP-BOTH"} keeps both as independent files (renamed on plan).
	mux.HandleFunc("POST /api/conflicts/{id}/resolve", func(w http.ResponseWriter, r *http.Request) {
		c := app.Store.Conflict(pathID(r))
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("conflict not found"))
			return
		}
		b := body(r)
		if err := app.Store.ResolveConflict(c.ID, strings.ToUpper(strings.TrimSpace(s(b, "resolution"))), int(f(b, "canonical_file_id"))); err != nil {
			jsonErr(w, 400, err)
			return
		}
		app.Store.Log("conflict", fmt.Sprintf("conflict %d resolved: %s", c.ID, s(b, "resolution")))
		jsonOut(w, map[string]any{"ok": true, "conflict": app.Store.Conflict(c.ID),
			"open_total": app.Store.OpenConflictCount(c.CollectionID)})
	})

	// ---- Quarantine (never delete, made usable) ---------------------------
	// The staging view: everything moved into <destination_root>/_deleted, its age and
	// bytes, plus the standing promise that the tool never empties it. Reconciles a
	// hand-emptied _deleted before returning.
	mux.HandleFunc("GET /api/quarantine", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.QuarantineViewData())
	})
	// Preview the protection consequence of quarantining a path — shown BEFORE the
	// user confirms ("this drops Smith Wedding originals to 1 copy"). Also the
	// eligibility gate: a non-managed/source path returns an error, so the UI knows
	// the action does not apply there.
	mux.HandleFunc("GET /api/quarantine/consequence", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimSpace(r.URL.Query().Get("path"))
		cons, err := app.QuarantineConsequence(path)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, cons)
	})
	// Stage a path into quarantine: {"path":"...","reason":"..."}. Moves the bytes into
	// _deleted (never deletes), pulls the copy from protection accounting, audit-logs.
	// Gated: prepare op "quarantine" {path, reason}, then execute with "Delete".
	mux.HandleFunc("POST /api/quarantine", func(w http.ResponseWriter, r *http.Request) {
		needsConfirmation(w, "quarantine")
	})
	// Un-quarantine: reverse the move and re-credit the copy. Refuses to clobber.
	mux.HandleFunc("POST /api/quarantine/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		e, err := app.UnQuarantine(pathID(r))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"ok": true, "entry": e})
	})
	// Manual reconcile of a hand-emptied _deleted (also runs on every GET).
	mux.HandleFunc("POST /api/quarantine/reconcile", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"ok": true, "reconciled": app.ReconcileQuarantine()})
	})

	// ---- Plans (cold-drive reorganization) --------------------------------
	mux.HandleFunc("GET /api/plans", func(w http.ResponseWriter, r *http.Request) {
		plans := app.Store.Plans()
		rows := make([]map[string]any, 0, len(plans))
		for _, p := range plans {
			row := map[string]any{"plan": p}
			cov, err := app.PlanCoverage(p)
			if err != nil {
				jsonErr(w, 500, err)
				return
			}
			if cov.Total > 0 {
				row["coverage"] = cov
			}
			rows = append(rows, row)
		}
		jsonOut(w, rows)
	})
	mux.HandleFunc("POST /api/plans", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		name := strings.TrimSpace(s(b, "name"))
		if name == "" {
			jsonErr(w, 400, fmt.Errorf("plan name required"))
			return
		}
		tid := int(f(b, "template_id"))
		if app.Store.Template(tid) == nil {
			jsonErr(w, 400, fmt.Errorf("choose a template for the plan"))
			return
		}
		p, err := app.Store.AddPlanErr(&Plan{Name: name, ArchiveIDs: intList(b, "archive_ids"),
			ScopePrefix: filepath.ToSlash(s(b, "scope_prefix")),
			TemplateID:  tid, DestinationRoot: filepath.ToSlash(s(b, "destination_root"))})
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, p)
	})
	mux.HandleFunc("GET /api/plans/{id}", func(w http.ResponseWriter, r *http.Request) {
		p := app.Store.Plan(pathID(r))
		if p == nil {
			jsonErr(w, 404, fmt.Errorf("plan not found"))
			return
		}
		rep, _ := app.PlanPreview(p.ID)
		pfiles, err := app.planFiles(p)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		out := app.notePlan(p.ID, map[string]any{"plan": p, "report": rep, "unrouted": app.planUnrouted(pfiles)}, pfiles)
		cov, err := app.PlanCoverage(p)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		if cov.Total > 0 {
			out["coverage"] = cov
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("POST /api/plans/{id}/update", func(w http.ResponseWriter, r *http.Request) {
		p := app.Store.Plan(pathID(r))
		if p == nil {
			jsonErr(w, 404, fmt.Errorf("plan not found"))
			return
		}
		b := body(r)
		var ch PlanChange
		if v := strings.TrimSpace(s(b, "name")); v != "" {
			p.Name = v
		}
		if _, ok := b["destination_root"]; ok {
			p.DestinationRoot = filepath.ToSlash(s(b, "destination_root"))
		}
		if _, ok := b["template_id"]; ok {
			p.TemplateID = int(f(b, "template_id"))
			p.Status, ch.ClearMapping = PlanDraft, true // template change → recompile
		}
		if _, ok := b["archive_ids"]; ok {
			p.ArchiveIDs = intList(b, "archive_ids")
			p.Status, ch.ClearMapping = PlanDraft, true
		}
		if _, ok := b["scope_prefix"]; ok {
			p.ScopePrefix = filepath.ToSlash(s(b, "scope_prefix"))
			p.Status, ch.ClearMapping = PlanDraft, true // scope change → recompile
		}
		if err := app.Store.ChangePlan(p, ch); err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, p)
	})
	// Gated: prepare op "record-delete" {kind:"plan", id}, then execute with "Delete".
	mux.HandleFunc("POST /api/plans/{id}/delete", func(w http.ResponseWriter, r *http.Request) {
		needsConfirmation(w, "record-delete")
	})
	// One browsable level of the virtual destination tree (from the mapping only).
	mux.HandleFunc("GET /api/plans/{id}/tree", func(w http.ResponseWriter, r *http.Request) {
		p := app.Store.Plan(pathID(r))
		if p == nil {
			jsonErr(w, 404, fmt.Errorf("plan not found"))
			return
		}
		tree, err := app.planTree(p, r.URL.Query().Get("path"))
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, tree)
	})
	// Dry-run compile gate: freezes the mapping only if unrouted=0 and no conflicts.
	mux.HandleFunc("POST /api/plans/{id}/compile", func(w http.ResponseWriter, r *http.Request) {
		hold, ok := holdSavedPlan(w, app, pathID(r))
		if !ok {
			return
		}
		defer hold.done()
		rep, err := app.CompilePlan(pathID(r))
		if err != nil {
			jsonErr(w, 404, err)
			return
		}
		jsonOut(w, app.notePlan(pathID(r), map[string]any{"report": rep, "plan": app.Store.Plan(pathID(r))}, nil))
	})
	// Manual placement override (drag): {hash, dest}. Empty dest clears it.
	mux.HandleFunc("POST /api/plans/{id}/override", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		if err := app.SetOverride(pathID(r), s(b, "hash"), s(b, "dest")); err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"ok": true})
	})
	// Folder drag: re-home everything under src to dst as persisted overrides.
	mux.HandleFunc("POST /api/plans/{id}/move-folder", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		n, err := app.MoveFolder(pathID(r), s(b, "src"), s(b, "dst"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"moved": n})
	})
	mux.HandleFunc("POST /api/plans/{id}/park", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		if err := app.SetParked(pathID(r), s(b, "hash"), bl(b, "parked")); err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"ok": true})
	})
	// Offer at execution setup: adopt an already-partially-populated destination.
	mux.HandleFunc("POST /api/plans/{id}/adopt-destination", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		startedOn(w).write(runJob(app, "plan", "Adopt destination", func(p func(float64, string)) (map[string]any, error) {
			return app.AdoptDestination(id, p)
		}))
	})
	// Execute the compiled plan's pending work this docked drive can supply.
	mux.HandleFunc("POST /api/plans/{id}/execute", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		b := body(r)
		mount, serial := s(b, "mount_path"), s(b, "serial")
		if strings.TrimSpace(mount) == "" {
			jsonErr(w, 400, fmt.Errorf("mount_path (the docked source drive) required"))
			return
		}
		if p := app.Store.Plan(id); p != nil && strings.TrimSpace(p.DestinationRoot) != "" && !destinationGate(w, app, p.DestinationRoot) {
			return
		}
		// The destination's drive is asked about before the job, as for a write.
		if p := app.Store.Plan(id); p != nil && strings.TrimSpace(p.DestinationRoot) != "" {
			_, unconfirmed, _, err := app.planDrive(p, mount)
			if err == nil && unconfirmed && !bl(b, "confirm_drive") {
				err = unconfirmedRefusal(app.planDestVolume(p).Label)
			}
			if err != nil {
				driveErr(w, err, nil)
				return
			}
		}
		startedOn(w).write(runJob(app, "plan", "Execute plan from "+mount, func(p func(float64, string)) (map[string]any, error) {
			res, err := app.ExecutePlanFromDrive(id, mount, serial, p)
			if err != nil {
				return nil, err
			}
			return map[string]any{"result": res, "message": res.Message, "coverage": res.Coverage, "destination_notes": res.Notes}, nil
		}))
	})
	mux.HandleFunc("POST /api/plans/{id}/close", func(w http.ResponseWriter, r *http.Request) {
		p, err := app.ClosePlan(pathID(r))
		if err != nil {
			jsonErr(w, 404, err)
			return
		}
		jsonOut(w, p)
	})

	// ---- Portable exports / imports (hash-keyed, zero file content) -------
	// Structure Export for an archive as json (default), csv, or md.
	mux.HandleFunc("GET /api/collections/{id}/structure-export", func(w http.ResponseWriter, r *http.Request) {
		hold, ok := holdPacking(w, app, "An export", pathID(r))
		if !ok {
			return
		}
		defer hold.done()
		exp, err := app.StructureExport(pathID(r))
		hold.done() // built: sending it needs no hold
		if err != nil {
			jsonErr(w, 404, err)
			return
		}
		base := "structure-" + safeName(exp.Archive)
		switch strings.ToLower(r.URL.Query().Get("format")) {
		case "csv":
			download(w, "text/csv; charset=utf-8", base+".csv", StructureCSV(exp))
		case "md", "markdown":
			download(w, "text/markdown; charset=utf-8", base+".md", []byte(StructureMarkdown(exp)))
		default:
			download(w, "application/json; charset=utf-8", base+".json", exportJSON(exp))
		}
	})
	// Import a Structure Export (JSON body) into a NEW archive in this catalog.
	mux.HandleFunc("POST /api/import/structure", func(w http.ResponseWriter, r *http.Request) {
		var exp StructureExport
		if err := json.NewDecoder(r.Body).Decode(&exp); err != nil {
			jsonErr(w, 400, fmt.Errorf("not a valid structure export: %w", err))
			return
		}
		res, err := app.ImportStructure(exp)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, res)
	})
	// Plan Export (JSON) — the compiled, serial-bound plan for another machine.
	mux.HandleFunc("GET /api/plans/{id}/export", func(w http.ResponseWriter, r *http.Request) {
		exp, err := app.PlanExport(pathID(r))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		download(w, "application/json; charset=utf-8", "plan-"+safeName(exp.Name)+".json", exportJSON(exp))
	})
	// Import a Plan Export (JSON body) so this machine can execute the move.
	mux.HandleFunc("POST /api/import/plan", func(w http.ResponseWriter, r *http.Request) {
		var exp PlanExport
		if err := json.NewDecoder(r.Body).Decode(&exp); err != nil {
			jsonErr(w, 400, fmt.Errorf("not a valid plan export: %w", err))
			return
		}
		res, err := app.ImportPlan(exp)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, res)
	})

	// format sustainability — the registry and the per-archive census (0 = all).
	mux.HandleFunc("GET /api/formats", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.formatRegistry())
	})
	mux.HandleFunc("GET /api/census", func(w http.ResponseWriter, r *http.Request) {
		cid, _ := strconv.Atoi(r.URL.Query().Get("collection_id"))
		census, err := app.FormatCensus(cid)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, census)
	})
	register(mux, "GET /api/collections/{id}/census", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		census, err := app.FormatCensus(id)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, census)
	})

	// treemap — "where is my risk": one zoom level of the size×status treemap,
	// computed from catalog sizes (never the disk). ?path= zooms in, ?color=drift
	// re-tints by reconcile state where a report exists.
	register(mux, "GET /api/collections/{id}/treemap", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		tm, err := app.Store.Treemap(id, r.URL.Query().Get("path"), r.URL.Query().Get("color"))
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, tm)
	})

	// folder tree — one expanded level of the Archives folder tree: the immediate child
	// FOLDERS of ?path= (name-sorted, protection-status rollups), paginated by
	// ?offset=/?limit= for virtualization. Same one-level-at-a-time, catalog-only
	// contract as treemap; backs the inline tree + folder-scoped action bar.
	register(mux, "GET /api/collections/{id}/tree", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		tree, err := app.Store.FolderTree(id, q.Get("path"), offset, limit)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, tree)
	})

	// Explorer info panel — totals + largest folders, role breakdown, and per-extension
	// counts scoped to ?path=. Pure catalog read, same as treemap.
	register(mux, "GET /api/collections/{id}/explore-stats", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		stats, err := app.Store.ExploreStats(id, r.URL.Query().Get("path"))
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, stats)
	})

	// BagIt conformant-bag export — institutional handoff. Writes a valid bag
	// (data/ payload + manifests + COMPARISON.md) for the archive.
	register(mux, "POST /api/collections/{id}/bagit-export", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		out := s(body(r), "output_dir")
		if out == "" {
			jsonErr(w, 400, fmt.Errorf("output_dir required"))
			return
		}
		if !outFolderGate(w, app, out) {
			return
		}
		startedOn(w).write(runJob(app, "bagit-export", "BagIt export → "+out, func(p func(float64, string)) (map[string]any, error) {
			return app.ExportBag(id, out, p)
		}))
	})
	// Per-package "Export as BagIt" — a conformant bag for a single package.
	register(mux, "POST /api/chunks/{id}/bagit-export", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Chunk(id) == nil {
			jsonErr(w, 404, fmt.Errorf("package not found"))
			return
		}
		out := s(body(r), "output_dir")
		if out == "" {
			jsonErr(w, 400, fmt.Errorf("output_dir required"))
			return
		}
		if !outFolderGate(w, app, out) {
			return
		}
		startedOn(w).write(runJob(app, "bagit-export", "BagIt export → "+out, func(p func(float64, string)) (map[string]any, error) {
			return app.ExportPackageBag(id, out, p)
		}))
	})

	// planning + chunks
	mux.HandleFunc("POST /api/plan", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		encrypted := true // default ON; missing/omitted stays encrypted
		if v, ok := b["encrypted"].(bool); ok {
			encrypted = v
		}
		cid, par2, kind, targetGB := int(f(b, "collection_id")), int(f(b, "par2_redundancy")), s(b, "media_kind"), f(b, "target_gb")
		var drive *TargetDrive
		if dp := s(b, "drive_path"); dp != "" {
			// Plan for a plugged-in drive: packages sized to its real free space.
			// Nothing is written; only that one drive's volume information is read.
			if par2 <= 0 {
				if cfg, cerr := app.LoadConfig(); cerr == nil {
					par2 = app.effectiveIntegrity(cid, cfg).Par2Redundancy
				}
			}
			d, ok := targetDriveByPath(dp, par2, app.sourceFolders(cid))
			switch {
			case !ok:
				jsonErr(w, 400, refusalDriveGone())
				return
			case d.TargetBytes <= 0:
				jsonErr(w, 400, refusalCannotPlan(dp, d.Reason))
				return
			}
			drive = &d
			kind, targetGB = "HDD", float64(d.TargetBytes/1_000_000)/1000
		}
		hold, ok := holdPacking(w, app, "A plan", cid)
		if !ok {
			return
		}
		defer hold.done()
		res, err := app.planSized(cid, kind, targetGB, par2, encrypted, s(b, "scope_prefix"), drive != nil)
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		if drive != nil {
			fit := &PlanDriveFit{Path: drive.Path, Label: drive.Label, FreeBytes: drive.FreeBytes, Packages: len(res.Chunks)}
			for _, c := range res.Chunks {
				fit.TotalBytes += mediaFootprintBytes(c)
			}
			fit.Fits = fit.TotalBytes <= fit.FreeBytes
			res.Drive = fit
		}
		jsonOut(w, app.planAnswer(res, cid, s(b, "scope_prefix")))
	})
	// Plugged-in drives to plan for, with real free space and the package size each
	// would get. Volume information only; nothing is opened or written.
	mux.HandleFunc("GET /api/plan/drives", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		cid, _ := strconv.Atoi(q.Get("collection_id"))
		par2, _ := strconv.Atoi(q.Get("par2"))
		// This route is outside the swap gate so a slow disk cannot hold a swap; the
		// catalog is read inside it, briefly, before any drive is touched.
		var sources []string
		leave, err := app.enterCatalog()
		if err != nil {
			jsonErr(w, http.StatusConflict, err)
			return
		}
		if par2 <= 0 {
			if cfg, err := app.LoadConfig(); err == nil {
				par2 = app.effectiveIntegrity(cid, cfg).Par2Redundancy
			}
		}
		sources = app.sourceFolders(cid)
		leave()
		if drivesHidden() {
			jsonOut(w, map[string]any{"drives": []TargetDrive{}, "note": containerDriveNote})
			return
		}
		jsonOut(w, map[string]any{"drives": PlugInDrives(par2, sources)})
	})
	register(mux, "GET /api/chunks", func(w http.ResponseWriter, r *http.Request) {
		cid, _ := strconv.Atoi(r.URL.Query().Get("collection_id"))
		out, vols := viewsOfChunks(app.Store.PackageHeaders(cid)), app.volumesByID()
		for _, v := range out {
			v.place(vols)
		}
		jsonOut(w, out)
	})
	register(mux, "GET /api/chunks/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, err := app.Store.PackageRecord(pathID(r))
		if err != nil {
			jsonErr(w, 503, err)
			return
		}
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("package not found"))
			return
		}
		jsonOut(w, placedChunk(c, app.volumesByID()))
	})
	// Refill damaged or missing staging from a verified copy, checked against that
	// copy's own hash before it is used.
	register(mux, "POST /api/chunks/{id}/refill", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		c := app.Store.Chunk(id)
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("package not found"))
			return
		}
		b := body(r)
		volumeID := int(f(b, "volume_id"))
		sourceDir := strings.TrimSpace(s(b, "source_dir"))
		keyOpt := PackageWriteOptions{AllowKeyDrive: bl(b, "allow_key_drive")}
		if cfg, err := app.LoadConfig(); err == nil && !keyDriveGate(w, app, c, cfg.StagingDir, keyOpt) {
			return
		}
		startedOn(w).write(runJob(app, "refill", "Refill staging "+c.Name, func(p func(float64, string)) (map[string]any, error) {
			return app.RefillStaging(id, volumeID, sourceDir, p, keyOpt)
		}))
	})
	// Make a package's repair files again in staging, from staged data that matches its
	// record. Only staging is written.
	register(mux, "POST /api/chunks/{id}/repair-files", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		c := app.Store.Chunk(id)
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("package not found"))
			return
		}
		startedOn(w).write(runJob(app, "repair-files", "Make repair files again — "+c.Name, func(p func(float64, string)) (map[string]any, error) {
			return app.MakeRepairFiles(id, p)
		}))
	})
	// Settle a copy whose ID two media hold: the medium at its recorded place is the
	// copy ("recorded"), or the one found elsewhere is ("found").
	register(mux, "POST /api/chunks/{id}/copies/settle", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Chunk(id) == nil {
			jsonErr(w, 404, fmt.Errorf("package not found"))
			return
		}
		b := body(r)
		if err := app.SettleCopyConflict(id, strings.TrimSpace(s(b, "copy_id")), strings.TrimSpace(s(b, "keep"))); err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, app.Store.Chunk(id))
	})
	register(mux, "POST /api/chunks/{id}/build", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		c := app.Store.Chunk(id)
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("package not found"))
			return
		}
		keyOpt := PackageWriteOptions{AllowKeyDrive: bl(body(r), "allow_key_drive")}
		if cfg, err := app.LoadConfig(); err == nil && !keyDriveGate(w, app, c, cfg.StagingDir, keyOpt) {
			return
		}
		hold, ok := holdPacking(w, app, "A package", c.CollectionID)
		if !ok {
			return
		}
		defer hold.done()
		startedOn(w).write(hold.runJob("build", "Build "+c.Name, func(p func(float64, string)) (map[string]any, error) {
			if err := app.BuildChunk(id, p, keyOpt); err != nil {
				return nil, err
			}
			// Re-read the freshly built chunk for its staged path and payload size, and
			// record the staged package as the job's artifact (Show → its Packages detail).
			bc := app.Store.Chunk(id)
			arts := []Artifact{}
			res := map[string]any{"chunk_id": id}
			if bc != nil {
				size := bc.EncBytes
				if size == 0 {
					size = bc.DataBytes
				}
				res["staged_dir"], res["files"] = bc.StagedDir, bc.FileCount
				if len(bc.BuildWarnings) > 0 {
					res["warnings"] = bc.BuildWarnings
				}
				arts = append(arts, Artifact{
					Kind: "package", Label: bc.Name + " (staged)", Path: bc.StagedDir, Size: size,
					Count: bc.FileCount, ShowView: "packages", ShowID: id,
				})
			}
			res["artifacts"] = arts
			return res, nil
		}))
	})
	register(mux, "POST /api/chunks/{id}/write", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		b := body(r)
		c := app.Store.Chunk(id)
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("package not found"))
			return
		}
		dest := s(b, "dest_dir")
		if dest == "" {
			jsonErr(w, 400, fmt.Errorf("dest_dir required (LTFS mount, archive drive, burn folder)"))
			return
		}
		if !outFolderGate(w, app, dest) {
			return
		}
		// The key drive is asked about before what is at the target, so a user who
		// confirms an overwrite there has already chosen the override.
		keyOpt := PackageWriteOptions{AllowKeyDrive: bl(b, "allow_key_drive")}
		if !keyDriveGate(w, app, c, dest, keyOpt) {
			return
		}
		// Which drive the folder is on is decided first, so that a write over what is
		// there (the offer below) has asked about the drive too.
		vid, nl, nk := volumeAsked(b)
		sources := append(app.sourceFolders(c.CollectionID), c.SrcRoot)
		dr, ok := driveGate(w, app, vid, nl, nk, driveFolder(filepath.Join(dest, c.Name)), sources, bl(b, "confirm_drive"))
		if !ok {
			return
		}
		// What is already at the target is said next, once the folder is decided,
		// before any job starts. A volume asked for is made only after.
		defer app.awake.hold()() // a copy already there is read and hashed here
		if wo := inspectWriteTarget(c, filepath.Join(dest, c.Name)); wo != nil {
			writeOverResponse(w, wo)
			return
		}
		vol := resolveVolume(app, b, dr, sources...)
		if err := sealGuard(app, vol); err != nil {
			jsonErr(w, 409, err)
			return
		}
		startedOn(w).write(runJob(app, "write", "Write "+c.Name+" → "+dest, func(p func(float64, string)) (map[string]any, error) {
			return app.WriteChunk(id, dest, f(b, "buffer_gb"), int(f(b, "block_mb")), f(b, "throttle_mbps"), vol, p, keyOpt)
		}))
	})
	// Gated: prepare op "rewrite-copy" {id, volume_id, ...}, then execute with
	// "Overwrite".
	register(mux, "POST /api/chunks/{id}/rewrite-copy", func(w http.ResponseWriter, r *http.Request) {
		needsConfirmation(w, "rewrite-copy")
	})
	register(mux, "POST /api/chunks/{id}/span-write", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		b := body(r)
		c := app.Store.Chunk(id)
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("package not found"))
			return
		}
		dest := s(b, "dest_dir")
		if dest == "" {
			jsonErr(w, 400, fmt.Errorf("dest_dir required (the mounted tape/drive for this segment)"))
			return
		}
		if !outFolderGate(w, app, dest) {
			return
		}
		keyOpt := PackageWriteOptions{AllowKeyDrive: bl(b, "allow_key_drive")}
		if !keyDriveGate(w, app, c, dest, keyOpt) {
			return
		}
		defer app.awake.hold()() // what is already there is read and hashed here
		if wo := app.spanTargetConflict(c, filepath.Join(dest, c.Name)); wo != nil {
			writeOverResponse(w, wo)
			return
		}
		// A spanned set can't ask, so the drive is checked before a volume is made.
		sources := append(app.sourceFolders(c.CollectionID), c.SrcRoot)
		vid, nl, nk := volumeAsked(b)
		dr, unconfirmed, label, err := app.driveDecide(vid, nl, nk, driveFolder(filepath.Join(dest, c.Name)), sources)
		if err == nil && unconfirmed {
			err = spanCannotTell(label)
		}
		if err != nil {
			driveErr(w, err, nil)
			return
		}
		vol := resolveVolume(app, b, dr, sources...)
		if err := sealGuard(app, vol); err != nil {
			jsonErr(w, 409, err)
			return
		}
		startedOn(w).write(runJob(app, "write", "Span-write next segment of "+c.Name+" → "+dest, func(p func(float64, string)) (map[string]any, error) {
			return app.SpanWriteNext(id, dest, f(b, "buffer_gb"), int(f(b, "block_mb")), f(b, "throttle_mbps"), vol, p, keyOpt)
		}))
	})
	register(mux, "POST /api/chunks/{id}/verify", func(w http.ResponseWriter, r *http.Request) {
		defer app.awake.hold()() // the whole package is read inside the request
		res, err := app.VerifyChunk(pathID(r), s(body(r), "dest_dir"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, res)
	})
	register(mux, "POST /api/chunks/{id}/read-medium-manifest", func(w http.ResponseWriter, r *http.Request) {
		m, err := app.ReadMediumManifest(pathID(r), s(body(r), "mount"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, m)
	})
	mux.HandleFunc("GET /api/verify-levels", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, verifyLevelsMeta())
	})
	mux.HandleFunc("POST /api/verify-campaign", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		dest := s(b, "dest_dir")
		if dest == "" {
			jsonErr(w, 400, fmt.Errorf("dest_dir required (mounted tape/disc or archive folder)"))
			return
		}
		level := s(b, "level")
		startedOn(w).write(runJob(app, "verify", "Verify campaign — "+dest, func(p func(float64, string)) (map[string]any, error) {
			return app.VerifyCampaign(dest, level, p)
		}))
	})
	mux.HandleFunc("POST /api/adopt", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		mount := s(b, "mount_path")
		if mount == "" {
			jsonErr(w, 400, fmt.Errorf("mount_path required (the mounted legacy medium)"))
			return
		}
		cid := int(f(b, "collection_id"))
		if app.Store.Collection(cid) == nil {
			jsonErr(w, 400, fmt.Errorf("collection_id required (the archive to adopt into)"))
			return
		}
		// The drive is asked about before a volume is made, so a refusal leaves none.
		if _, err := os.Stat(mount); err != nil {
			jsonErr(w, 400, fmt.Errorf("cannot read %s: %w", mount, err))
			return
		}
		sources := app.sourceFolders(cid)
		vid, nl, nk := volumeAsked(b)
		dr, unsure, label, err := app.driveDecide(vid, nl, nk, driveFolder(mount), app.allSources())
		if err == nil && unsure && !bl(b, "confirm_drive") {
			err = unconfirmedRefusal(label)
		}
		if err != nil {
			driveErr(w, err, nil)
			return
		}
		vol := resolveVolume(app, b, dr, sources...)
		if err := sealGuard(app, vol); err != nil {
			jsonErr(w, 409, err)
			return
		}
		deep, _ := b["deep"].(bool)
		// Adoption result (adopted / skipped-duplicate / unreadable) is surfaced via
		// the job's final label and the refreshed Packages/Volumes views.
		startedOn(w).write(runJob(app, "adopt", "Adopt media — "+mount, func(p func(float64, string)) (map[string]any, error) {
			return app.AdoptMedia(mount, cid, vol, deep, p, unsure)
		}))
	})
	register(mux, "POST /api/chunks/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		b := body(r)
		c := app.Store.Chunk(id)
		if c == nil {
			jsonErr(w, 404, fmt.Errorf("package not found"))
			return
		}
		out := s(b, "output_dir")
		if out == "" {
			jsonErr(w, 400, fmt.Errorf("output_dir required"))
			return
		}
		var members []string
		if arr, ok := b["members"].([]any); ok {
			for _, m := range arr {
				if ms, ok := m.(string); ok {
					members = append(members, ms)
				}
			}
		}
		if !restoreGate(w, app, out) {
			return
		}
		startedOn(w).write(runJob(app, "restore", "Restore "+c.Name, func(p func(float64, string)) (map[string]any, error) {
			return app.RestoreChunk(id, s(b, "source_dir"), out, members, p)
		}))
	})

	// file detail — the full retained-version history of one file, each version
	// located to the package(s)/volume(s) that still hold its bytes.
	mux.HandleFunc("GET /api/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		f, err := app.Store.FileByID(id)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		if f == nil {
			jsonErr(w, 404, fmt.Errorf("file %d not found", id))
			return
		}
		versions, err := app.Store.FileVersions(id)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		lines := make([]string, 0, len(versions))
		for _, v := range versions {
			lines = append(lines, v.LocatorLine())
		}
		jsonOut(w, map[string]any{"file": f, "versions": versions, "locators": lines})
	})

	// version-selectable file restore — default newest; {version:N} or
	// {as_of:"2024-03-12"} picks a specific retained version and hash-verifies it.
	mux.HandleFunc("POST /api/files/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		b := body(r)
		if f, err := app.Store.FileByID(id); err != nil {
			jsonErr(w, 500, err)
			return
		} else if f == nil {
			jsonErr(w, 404, fmt.Errorf("file %d not found", id))
			return
		}
		out := s(b, "output_dir")
		if out == "" {
			jsonErr(w, 400, fmt.Errorf("output_dir required"))
			return
		}
		sel := VersionSelector{Hash: s(b, "hash")}
		if v := f(b, "version"); v > 0 {
			sel.Index = int(v)
		}
		if as := strings.TrimSpace(s(b, "as_of")); as != "" {
			t, err := parseAsOf(as)
			if err != nil {
				jsonErr(w, 400, err)
				return
			}
			sel.AsOf = &t
		}
		if !restoreGate(w, app, out) {
			return
		}
		startedOn(w).write(runJob(app, "restore", fmt.Sprintf("Restore file %d", id), func(p func(float64, string)) (map[string]any, error) {
			return app.RestoreFileVersion(id, sel, s(b, "source_dir"), out, p)
		}))
	})

	// keys
	mux.HandleFunc("GET /api/keys", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"status": app.KeystoreStatus(), "keys": app.Store.KeyMetas()})
	})
	mux.HandleFunc("POST /api/keys", func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		ref, pass, fpr, err := app.GenerateKey(s(body(r), "note"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"key_ref": ref, "passphrase": pass, "fingerprint": fpr})
	})
	mux.HandleFunc("POST /api/keys/sync", func(w http.ResponseWriter, r *http.Request) {
		rep, err := app.syncKeystores()
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, rep)
	})
	mux.HandleFunc("GET /api/keys/{ref}/qr.png", func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		ref := r.PathValue("ref")
		pass, err := app.Passphrase(ref)
		if err != nil {
			jsonErr(w, 404, err)
			return
		}
		png, err := qrcode.Encode("MNEMO1|"+ref+"|"+pass, qrcode.Medium, 320)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	})

	// burn queues — persistent, reboot-resumable optical burning
	mux.HandleFunc("GET /api/burnqueues", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.BurnQueueViews())
	})
	burnRoutes(mux, app)
	mux.HandleFunc("POST /api/burnqueues", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		q, err := app.CreateBurnQueue(int(f(b, "collection_id")), s(b, "media_kind"), s(b, "name"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, struct {
			*BurnQueue
			LeftOut int `json:"left_out,omitempty"` // packages split into parts
		}{q, app.spannedLeftOut(int(f(b, "collection_id")), s(b, "media_kind"))})
	})
	mux.HandleFunc("POST /api/burnqueues/{id}/next", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		q := app.Store.BurnQueue(id)
		if q == nil {
			jsonErr(w, 404, fmt.Errorf("burn queue not found"))
			return
		}
		// The volume the person gave the disc: an existing one, or a new one made only
		// after the burn is done. With none, the disc counts with the other unlabelled ones.
		b := body(r)
		bv := BurnVolume{ID: int(f(b, "volume_id"))}
		if nv, ok := b["new_volume"].(map[string]any); ok && s(nv, "label") != "" {
			bv.New = &Volume{Label: s(nv, "label"), Barcode: s(nv, "barcode"), Kind: normalizeKind(s(nv, "kind")), Location: s(nv, "location"), Offsite: bl(nv, "offsite")}
			if app.Store.VolumeLabelTaken(bv.New.Label) {
				jsonErr(w, 409, refusalVolumeExists(bv.New.Label))
				return
			}
		}
		if err := sealGuard(app, bv.ID); err != nil {
			jsonErr(w, 409, err)
			return
		}
		if bv.ID > 0 {
			if v := app.Store.Volume(bv.ID); v == nil {
				jsonErr(w, 404, fmt.Errorf("volume not found"))
				return
			}
		}
		startedOn(w).write(app.burnJobStarted(id)(runJob(app, "burn", "Burn next disc in "+q.Name, func(p func(float64, string)) (map[string]any, error) {
			return app.BurnNextOn(id, bv, p)
		})))
	})
	mux.HandleFunc("POST /api/burnqueues/{id}/reset", func(w http.ResponseWriter, r *http.Request) {
		n, err := app.ResetBurnQueue(pathID(r))
		if err != nil {
			jsonErr(w, 404, err)
			return
		}
		jsonOut(w, map[string]any{"reset": n})
	})

	// recovery kit — a self-contained "restore decades from now" export
	mux.HandleFunc("POST /api/recoverykit", func(w http.ResponseWriter, r *http.Request) {
		out := s(body(r), "output_dir")
		if out == "" {
			jsonErr(w, 400, fmt.Errorf("output_dir required"))
			return
		}
		if !outFolderGate(w, app, out) {
			return
		}
		resp, jerr := runJob(app, "recoverykit", "Recovery Kit → "+out, func(p func(float64, string)) (map[string]any, error) {
			return app.BuildRecoveryKit(out, p)
		})
		if jerr != nil {
			jsonErr(w, 503, jerr)
			return
		}
		resp["warning"] = recoveryKitWarning
		jsonOut(w, resp)
	})

	// key sheet verify — "prove they typed it right". Reconstructs the passphrase
	// from a retyped key sheet, checks each line's CRC-16 code, and (when a key_ref
	// is given) confirms the reconstructed SHA-256 fingerprint matches that key. The
	// secret itself is NEVER returned.
	mux.HandleFunc("POST /api/keysheet/verify", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		sheet := s(b, "sheet")
		if strings.TrimSpace(sheet) == "" {
			jsonErr(w, 400, fmt.Errorf("sheet text required (paste the L01/L02/… PAYLOAD lines)"))
			return
		}
		_, res := parseKeySheet(sheet)
		out := map[string]any{"ok": res.OK, "lines": res.Lines, "bad_lines": res.BadLines,
			"fingerprint": res.Fingerprint, "length": res.Length, "notes": res.Notes}
		// A sheet passes only when it shows it is whole: by its own header, or by
		// matching the fingerprint of a key Obelisk holds.
		complete := res.Complete
		if ref := strings.TrimSpace(s(b, "key_ref")); ref != "" {
			known := false
			for _, k := range app.Store.KeyMetas() {
				if k.Ref == ref {
					known = true
					match := strings.EqualFold(k.Fingerprint, res.Fingerprint)
					out["key_ref"], out["fingerprint_matches"] = ref, match
					out["ok"] = res.OK && match
					complete = complete || match
				}
			}
			if !known {
				out["ok"] = false
				out["notes"] = append(res.Notes, "no key with that reference is known here")
			}
		} else if res.OK && !complete {
			out["ok"] = false
			out["needs_reference"] = true
			out["notes"] = append(res.Notes, "the sheet's payload lines pass their checks, but whether a line is missing cannot be checked without the key's reference")
		}
		jsonOut(w, out)
	})

	// escrow bundle — "the archive preserves its own reader": budget/status + the
	// explicit (network-touching) cache fetch. Writing bundles never hits the
	// network; this endpoint is how the cache gets populated.
	mux.HandleFunc("GET /api/escrow", func(w http.ResponseWriter, r *http.Request) {
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		census, err := app.FormatCensus(0)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		full := app.planEscrow(EscrowFull, cfg.EscrowIncludeReaders, census, cfg)
		bin := app.planEscrow(EscrowBinariesOnly, cfg.EscrowIncludeReaders, census, cfg)
		jsonOut(w, map[string]any{
			"version": appVersion, "fetchable": looksLikeReleaseTag(appVersion),
			"cache_dir": app.escrowCacheDir(cfg), "policy": normEscrowMode(cfg.EscrowOnMedia),
			"include_readers": cfg.EscrowIncludeReaders,
			"full":            map[string]any{"present_bytes": full.PresentBytes, "estimated_bytes": full.estimatedBundleBytes(), "missing": full.MissingNames, "components": full.Components},
			"binaries_only":   map[string]any{"present_bytes": bin.PresentBytes, "estimated_bytes": bin.estimatedBundleBytes(), "missing": bin.MissingNames},
		})
	})
	mux.HandleFunc("POST /api/escrow/fetch", func(w http.ResponseWriter, r *http.Request) {
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		census, err := app.FormatCensus(0)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		resp, jerr := runJob(app, "escrow-fetch", "Fetch escrow cache", func(p func(float64, string)) (map[string]any, error) {
			return app.FetchEscrowCache(cfg.EscrowIncludeReaders, census, p)
		})
		if jerr != nil {
			jsonErr(w, 503, jerr)
			return
		}
		jsonOut(w, resp)
	})

	// volumes — physical media the operator can hold + locate
	mux.HandleFunc("GET /api/volumes", func(w http.ResponseWriter, r *http.Request) {
		vols := app.Store.Volumes()
		type agg struct {
			chunks map[int]bool
			bytes  int64
			last   *time.Time // newest copy whose last check passed
			failed int        // current copies whose last check failed
			failAt time.Time  // newest such check
		}
		st := map[int]*agg{}
		for _, v := range vols {
			st[v.ID] = &agg{chunks: map[int]bool{}}
		}
		for _, c := range app.Store.Chunks(0) {
			for _, cp := range c.Copies {
				if cp.Superseded {
					continue // history of a rewritten medium, not a live copy
				}
				if a := st[cp.VolumeID]; a != nil {
					if !a.chunks[c.ID] {
						a.chunks[c.ID] = true
						a.bytes += c.EncBytes
					}
					if at := copyPassedAt(&cp); at != nil && (a.last == nil || at.After(*a.last)) {
						a.last = at
					}
					if at, failed := copyFailedAt(&cp); failed {
						a.failed++
						if at.After(a.failAt) {
							a.failAt = at
						}
					}
				}
			}
			for _, sg := range c.allTapes() {
				if a := st[sg.VolumeID]; sg.VolumeID != 0 && a != nil {
					if !a.chunks[c.ID] {
						a.chunks[c.ID] = true
					}
					a.bytes += sg.Bytes
				}
			}
		}
		out := make([]map[string]any, 0, len(vols))
		for _, v := range vols {
			a := st[v.ID]
			row := map[string]any{"volume": v, "chunk_count": len(a.chunks),
				"total_bytes": a.bytes, "last_verified_at": a.last}
			if a.failed > 0 {
				row["failed_copies"], row["last_failed_check_at"] = a.failed, timePtr(a.failAt)
			}
			if snap := app.Store.VolumeSnapshot(v.ID); snap != nil {
				row["has_snapshot"] = true
				row["snapshot_at"] = snap.CapturedAt
			}
			out = append(out, row)
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("POST /api/volumes", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		if s(b, "label") == "" {
			jsonErr(w, 400, fmt.Errorf("label required"))
			return
		}
		nv := Volume{Label: s(b, "label"), Barcode: s(b, "barcode"),
			Kind: normalizeKind(s(b, "kind")), Location: s(b, "location"), Offsite: bl(b, "offsite"), Notes: s(b, "notes")}
		// If the operator pointed us at where the drive is mounted, capture the
		// physical device identity now (best-effort; a masked serial is non-fatal).
		var detected *DeviceIdentity
		if mp := s(b, "mount_path"); strings.TrimSpace(mp) != "" {
			probe := nv
			if id, changed := app.resolveVolumeIdentity(&probe, mp); changed {
				if err := app.identityRefusal(&probe); err != nil {
					driveErr(w, err, nil)
					return
				}
				nv, detected = probe, &id
			}
		}
		v := app.Store.AddVolume(nv)
		jsonOut(w, map[string]any{"volume": v, "detected": detected})
	})
	// Resolve (or refresh) a volume's physical device identity from a mounted path
	// — the "Detect drive identity" action for volumes registered by barcode alone.
	mux.HandleFunc("POST /api/volumes/{id}/identify", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		asked := body(r)
		mp := s(asked, "mount_path")
		if strings.TrimSpace(mp) == "" {
			jsonErr(w, 400, fmt.Errorf("mount_path required (where the drive is mounted, e.g. E:\\ or /mnt/disk)"))
			return
		}
		probe := *v
		// The folder picked stands for its whole drive.
		id, changed := app.resolveVolumeIdentity(&probe, driveTop(mp))
		if !id.resolved() {
			jsonErr(w, 422, refusalNoDevice(mp))
			return
		}
		// A drive that is not shown to be the one on record replaces it only after a
		// question, and the record then holds what was read and nothing of the old one.
		replacing := false
		read := DriveRead{Serial: id.Serial, Part: id.Partition}
		if d, _ := compareIdentity(v.Serial, v.PartitionID, id.Serial, id.Partition); drivesApart(v) && volumeKnown(v) && read.known() && d != driveSame {
			if !bl(asked, "replace_drive") {
				jsonErrCode(w, 409, replaceQuestion(v, id, d), "drive_replace", nil)
				return
			}
			replacing, changed = true, true
			probe.Serial, probe.PartitionID = usableSerial(id.Serial), id.Partition
			probe.Model, probe.DeviceSize, probe.DeviceNote = id.Model, id.SizeBytes, id.Note
			now := time.Now().UTC()
			probe.DeviceAt = &now
		}
		identity := probe.Serial != v.Serial || probe.PartitionID != v.PartitionID
		if identity {
			if err := app.identityRefusal(&probe); err != nil {
				driveErr(w, err, nil)
				return
			}
		}
		if changed {
			var err error
			if replacing {
				err = app.replaceDrive(v, probe)
			} else {
				err = app.Store.SetVolumeIdentity(v, probe)
			}
			if err != nil {
				jsonErr(w, 503, err)
				return
			}
			app.Store.Log("volume", fmt.Sprintf("%s: device identity resolved (serial=%q model=%q)", v.Label, v.Serial, v.Model))
		}
		if replacing {
			if _, err := app.Store.RecomputeProtection(nil); err != nil {
				log.Printf("refreshing the protection summary: %v", err) // a cached tally; the next refresh retries
			}
		}
		recorded := !drivesApart(v) || volumeKnown(v)
		message := fmt.Sprintf("Recorded for %s: %s.", v.Label, driveWords(v.Serial, v.PartitionID))
		if recorded && !identity && !replacing {
			message = fmt.Sprintf("Nothing was changed for %s. It is recorded as %s; this folder reads as %s.", v.Label, driveWords(v.Serial, v.PartitionID), driveWords(id.Serial, id.Partition))
		}
		if !recorded {
			message = fmt.Sprintf("No drive identity was recorded for %s. This drive gives no usable serial number, and its partition ID is recorded only when every copy on %s is found on this drive.", v.Label, v.Label)
		}
		jsonOut(w, map[string]any{"volume": v, "detected": id, "changed": identity, "recorded": recorded, "message": message})
	})
	// Mark (or clear) a volume as drive-encrypted (stenc/LTO hardware AES). This is
	// AWARENESS only — Obelisk never sets drive encryption; it records that the
	// operator did, so inventories and the Recovery Kit can warn loudly.
	mux.HandleFunc("POST /api/volumes/{id}/drive-encryption", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		b := body(r)
		v.DriveEncrypted = bl(b, "drive_encrypted")
		v.DriveEncNote = s(b, "drive_enc_note")
		if !v.DriveEncrypted {
			v.DriveEncNote = ""
		}
		app.Store.UpdateVolume(v)
		what := "cleared drive-encryption flag"
		if v.DriveEncrypted {
			what = "flagged DRIVE-ENCRYPTED (stenc/LTO hardware AES — outside the gpg restore story)"
		}
		app.Store.Log("volume", v.Label+": "+what)
		jsonOut(w, map[string]any{"volume": v, "warning": driveEncWarning})
	})
	// Assign the next barcode from the configured scheme (prefix + counter) to a
	// volume that has none yet — used at label time so every label is scannable.
	mux.HandleFunc("POST /api/volumes/{id}/assign-barcode", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		if strings.TrimSpace(v.Barcode) != "" {
			jsonOut(w, map[string]any{"volume": v, "assigned": false, "barcode": v.Barcode})
			return
		}
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		v.Barcode = app.Store.NextBarcode(cfg.BarcodeScheme)
		app.Store.UpdateVolume(v)
		app.Store.Log("volume", fmt.Sprintf("%s: assigned barcode %s", v.Label, v.Barcode))
		jsonOut(w, map[string]any{"volume": v, "assigned": true, "barcode": v.Barcode})
	})
	// Preview the next barcode the scheme would assign (no mutation).
	mux.HandleFunc("GET /api/volumes/next-barcode", func(w http.ResponseWriter, r *http.Request) {
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		jsonOut(w, map[string]any{"next": app.Store.NextBarcode(cfg.BarcodeScheme)})
	})
	// Printable HTML label (opens in a new tab, print-ready at common sizes).
	mux.HandleFunc("GET /api/volumes/{id}/label", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			http.Error(w, "volume not found", 404)
			return
		}
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		lw, lh := labelSizeParts(cfg.LabelSize)
		htmlPage, err := volumeLabelHTML(v, v.Barcode, lw, lh)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(htmlPage))
	})
	mux.HandleFunc("GET /api/volumes/by-barcode", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.VolumeByBarcode(r.URL.Query().Get("barcode"))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("no volume with barcode %q", r.URL.Query().Get("barcode")))
			return
		}
		jsonOut(w, v)
	})
	mux.HandleFunc("GET /api/volumes/{id}", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		var rows []map[string]any
		for _, c := range app.Store.Chunks(0) {
			on := false
			row := map[string]any{"id": c.ID, "name": c.Name, "status": c.Status, "bytes": c.EncBytes,
				"spanned": c.Spanned, "file_count": c.FileCount, "encrypted": c.Encrypted, "private_manifest": c.PrivateManifest, "mirror": c.Mirror}
			// Resolve the owning archive (nil-safe): a Removed archive leaves a dangling
			// CollectionID → the medium still self-describes, so mark it "from a removed
			// archive"; a Retired archive is named with an Unretire affordance.
			row["archive_id"] = c.CollectionID
			if coll := app.Store.Collection(c.CollectionID); coll != nil {
				row["archive"], row["archive_retired"] = coll.Name, coll.IsRetired()
			} else {
				row["archive_removed"] = true
			}
			for _, cp := range c.Copies {
				if cp.VolumeID == v.ID && !cp.Superseded {
					on = true
					row["path"], row["last_verified_at"], row["verify_ok"] = cp.Path, copyPassedAt(&cp), cp.VerifyOK
					row["repairable"] = cp.Repairable
					if cp.DriveUnconfirmed {
						row["drive_unconfirmed"] = true
					}
					if at, failed := copyFailedAt(&cp); failed {
						row["check_failed"], row["check_failed_at"] = true, timePtr(at)
					}
					row["last_check_level"], row["last_check_ok"], row["last_check_at"] = cp.LastCheckLevel, cp.LastCheckOK, cp.LastCheckAt
					row["repair_files"] = c.repairFilesLabel(&cp)
				}
			}
			for _, sg := range c.allTapes() {
				if sg.VolumeID == v.ID {
					on = true
					row["holds_segment"] = sg.Index
				}
			}
			if !on {
				continue
			}
			listed, err := app.Store.ChunkFiles(c.ID)
			if err != nil {
				jsonErr(w, 503, err)
				return
			}
			files := make([]string, 0, len(listed))
			for _, cf := range listed {
				files = append(files, cf.RelPath)
			}
			row["files"] = files
			rows = append(rows, row)
		}
		// smart_available drives whether the volume view shows the Media health card
		// with a "Check now" action or the install hint. The volume itself carries
		// its SMART snapshot history (Volume.SmartHistory).
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		out := map[string]any{"volume": v, "chunks": rows, "smart_available": app.smartAvailable(cfg)}
		if !app.smartAvailable(cfg) {
			out["smart_hint"] = smartInstallHint
		}
		if snap := app.Store.VolumeSnapshot(v.ID); snap != nil {
			out["has_snapshot"] = true
			out["snapshot_at"] = snap.CapturedAt
			out["snapshot_files"] = snap.TotalFiles
			out["snapshot_bytes"] = snap.TotalBytes
		}
		jsonOut(w, out)
	})
	// Read drive-mortality (SMART) signals for a volume from a mounted path and
	// record a snapshot in its history. Complements — never replaces — hash
	// verification. Never in a write path; timeouts + logged failures inside.
	mux.HandleFunc("POST /api/volumes/{id}/health", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		if !app.smartAvailable(cfg) {
			jsonOut(w, map[string]any{"available": false, "hint": smartInstallHint})
			return
		}
		mp := s(body(r), "mount_path")
		if strings.TrimSpace(mp) == "" {
			jsonErr(w, 400, fmt.Errorf("mount_path required (where the drive is mounted, e.g. E:\\ or /mnt/disk)"))
			return
		}
		snap, err := app.volumeHealth(v, mp, cfg)
		if err != nil {
			// Silent-but-logged in VolumeHealth; surface a soft error to the UI.
			jsonOut(w, map[string]any{"available": true, "error": err.Error(), "history": v.SmartHistory})
			return
		}
		jsonOut(w, map[string]any{"available": true, "snapshot": snap, "history": v.SmartHistory})
	})

	// A volume's SNAPSHOT — the offline inventory captured at dock ingest. Summary +
	// per-drive report (role breakdown, duplicates vs. other drives, mirror verdict).
	// The full file list is NOT inlined here; the treemap endpoint browses it lazily.
	mux.HandleFunc("GET /api/volumes/{id}/snapshot", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		snap := app.Store.VolumeSnapshot(v.ID)
		if snap == nil {
			jsonOut(w, map[string]any{"has_snapshot": false})
			return
		}
		report, err := app.driveReport(snap)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, map[string]any{
			"has_snapshot": true,
			"captured_at":  snap.CapturedAt, "session_id": snap.SessionID,
			"serial": snap.Serial, "model": snap.Model, "device_size": snap.DeviceSize,
			"total_files": snap.TotalFiles, "total_bytes": snap.TotalBytes, "unreadable": snap.Unreadable,
			"scan": snap.Scan, "unreadable_folders": snap.UnreadableFolders, "unreadable_files": snap.UnreadableFiles,
			"skipped_folders": snap.SkippedFolders,
			"role_files":      snap.RoleFiles, "role_bytes": snap.RoleBytes,
			"smart": snap.Smart, "report": report,
		})
	})
	// Comparing scans and the cross-drive lists (compare_routes.go).
	registerCompareRoutes(mux, app)
	// The drive's scan history, newest first: one record per scan (complete or
	// partial); the file lists stay in the scans folder.
	mux.HandleFunc("GET /api/volumes/{id}/scans", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		recs := app.Store.ScanRecords(v.ID)
		if recs == nil {
			recs = []*ScanRecord{}
		}
		jsonOut(w, map[string]any{"scans": recs})
	})
	// One zoom level of a volume's snapshot treemap (offline — no disk access),
	// colored by file role. path="" is the drive root; echo a child's path to zoom.
	mux.HandleFunc("GET /api/volumes/{id}/treemap", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		snap := app.Store.VolumeSnapshot(v.ID)
		if snap == nil {
			jsonErr(w, 404, fmt.Errorf("no snapshot for this volume — dock-ingest the drive first"))
			return
		}
		res, err := retrySnapshotRead(func() (TreemapResult, error) {
			cur := app.Store.VolumeSnapshot(v.ID) // the header of the scan whose files are read
			if cur == nil {
				cur = snap
			}
			return snapshotTreemap(cur, app.Store.SnapshotFiles(v.ID), r.URL.Query().Get("path"))
		})
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		res.Name = v.Label
		jsonOut(w, res)
	})

	// mirror re-verify — re-check the mirror(s) on a volume at a chosen level
	// (A census · B full · C sample). Only B satisfies protection / refreshes
	// verify-due; A and C are advisory.
	mux.HandleFunc("POST /api/volumes/{id}/verify-mirror", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		b := body(r)
		mount, level := s(b, "mount"), s(b, "level")
		startedOn(w).write(runJob(app, "verify", fmt.Sprintf("Mirror re-verify (%s) — %s", levelTag(level), v.Label), func(p func(float64, string)) (map[string]any, error) {
			return app.VerifyMirrorVolume(v.ID, mount, level, p)
		}))
	})

	// finalize — the "close the box and label it" ceremony. Preview reads the
	// preconditions live for the dialog; finalize enforces them (a forced override
	// needs a typed reason and is audit-logged) and seals the volume.
	mux.HandleFunc("GET /api/volumes/{id}/finalize-preview", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		as := app.AssessFinalize(v, r.URL.Query().Get("mount_path"), cfg)
		jsonOut(w, map[string]any{"assessment": as, "sealed": v.Sealed})
	})
	mux.HandleFunc("POST /api/volumes/{id}/finalize", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		b := body(r)
		if mp := s(b, "mount_path"); strings.TrimSpace(mp) != "" && !outFolderGate(w, app, mp) {
			return
		}
		res, err := app.FinalizeVolume(v, s(b, "mount_path"), s(b, "by"), bl(b, "force"), s(b, "force_reason"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, res)
	})
	mux.HandleFunc("POST /api/volumes/{id}/unseal", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		b := body(r)
		if err := app.UnsealVolume(v, s(b, "by"), s(b, "reason")); err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"volume": v})
	})

	// tape diagnostics — OPTIONAL, strictly outside the write path, read-only
	// toward the drive. Availability + the last snapshot for the "check before a
	// big write" nudge; a check that runs the detected tool on demand.
	mux.HandleFunc("GET /api/tape/status", func(w http.ResponseWriter, r *http.Request) {
		st := app.TapeToolStatus()
		st["last"] = app.Store.LastTapeCheck()
		st["stenc"] = app.StencStatus() // drive-level AES awareness (optional, Linux)
		jsonOut(w, st)
	})
	mux.HandleFunc("POST /api/tape/check", func(w http.ResponseWriter, r *http.Request) {
		available, availableErr := app.TapeAvailable()
		if availableErr != nil {
			jsonErr(w, 503, availableErr)
			return
		}
		if !available {
			jsonOut(w, app.TapeToolStatus()) // {available:false, hints:[...]}
			return
		}
		th, err := app.TapeCheck(s(body(r), "device"))
		if err != nil {
			// Read-only + non-critical: surface a soft error, not a 500.
			jsonOut(w, map[string]any{"available": true, "error": err.Error(), "last": app.Store.LastTapeCheck()})
			return
		}
		jsonOut(w, map[string]any{"available": true, "snapshot": th})
	})
	// Drive-level (hardware) tape AES via stenc — AWARENESS, not dependence. This
	// endpoint reads the drive's current encryption status (SPIN, read-only). Absent
	// stenc (or non-Linux) it returns availability + an OS-aware hint, never an error.
	mux.HandleFunc("GET /api/tape/encryption", func(w http.ResponseWriter, r *http.Request) {
		st := app.StencStatus()
		if st["available"] == true {
			if enc, err := app.DriveEncryptionStatus(r.URL.Query().Get("device")); err == nil {
				st["status"] = enc
			} else {
				st["error"] = err.Error()
			}
		}
		jsonOut(w, st)
	})
	// Set or clear the drive key via stenc (SPOUT — a control command, never tape
	// movement). Explicitly gated: the caller must pass confirm:true, having shown
	// the operator the warning. This is OUTSIDE the gpg restore story; never silent.
	mux.HandleFunc("POST /api/tape/drive-key", func(w http.ResponseWriter, r *http.Request) {
		cfg, cfgErr := app.LoadConfig()
		if cfgErr != nil {
			jsonErr(w, 503, cfgErr)
			return
		}
		if !app.stencAvailable(cfg) {
			jsonOut(w, map[string]any{"available": false, "hint": stencInstallHint()})
			return
		}
		b := body(r)
		if !bl(b, "confirm") {
			jsonErr(w, 400, refusalDriveKeyUnconfirmed())
			return
		}
		action := strings.ToLower(strings.TrimSpace(s(b, "action")))
		dev := s(b, "device")
		var err error
		switch action {
		case "set":
			err = app.SetDriveKey(dev, s(b, "key_file"), int(f(b, "algorithm")))
		case "clear", "off":
			err = app.ClearDriveKey(dev)
		default:
			jsonErr(w, 400, fmt.Errorf("action must be 'set' or 'clear'"))
			return
		}
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		out := map[string]any{"ok": true, "action": action, "warning": driveEncWarning}
		if enc, e := app.DriveEncryptionStatus(dev); e == nil {
			out["status"] = enc
		}
		jsonOut(w, out)
	})

	// dock — guided, resumable ingest of a stack of legacy drives, one at a time
	dockView := func(ds *DockSession) (map[string]any, error) {
		if ds == nil {
			return map[string]any{"session": nil}, nil
		}
		archives := []map[string]any{}
		for _, id := range ds.ArchiveIDs {
			if c := app.Store.Collection(id); c != nil {
				archives = append(archives, map[string]any{"id": c.ID, "name": c.Name})
			}
		}
		cov, err := app.archiveCoverage(ds.ArchiveIDs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"session": ds, "archives": archives, "coverage": cov}, nil
	}
	dockOut := func(w http.ResponseWriter, ds *DockSession) {
		view, err := dockView(ds)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		jsonOut(w, view)
	}
	mux.HandleFunc("POST /api/dock/sessions", func(w http.ResponseWriter, r *http.Request) {
		ds, err := app.StartDockSession(intList(body(r), "archive_ids"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		dockOut(w, ds)
	})
	// The active session a reopened app resumes (Prompt: resumable across days).
	mux.HandleFunc("GET /api/dock/session", func(w http.ResponseWriter, r *http.Request) {
		dockOut(w, app.Store.ActiveDockSession())
	})
	mux.HandleFunc("GET /api/dock/session/{id}", func(w http.ResponseWriter, r *http.Request) {
		ds := app.Store.DockSession(pathID(r))
		if ds == nil {
			jsonErr(w, 404, fmt.Errorf("dock session not found"))
			return
		}
		dockOut(w, ds)
	})
	// Watcher poll: drives that have appeared since the session started.
	mux.HandleFunc("GET /api/dock/session/{id}/candidates", func(w http.ResponseWriter, r *http.Request) {
		cands, err := app.DockCandidates(pathID(r))
		if err != nil {
			jsonErr(w, 404, err)
			return
		}
		jsonOut(w, cands)
	})
	mux.HandleFunc("POST /api/dock/session/{id}/ingest", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		b := body(r)
		mount := s(b, "mount_path")
		if strings.TrimSpace(mount) == "" {
			jsonErr(w, 400, fmt.Errorf("mount_path (the docked drive) required"))
			return
		}
		if err := app.dockFolderRefusal(mount); err != nil {
			driveErr(w, err, nil)
			return
		}
		serial, label, mode, level := s(b, "serial"), s(b, "label"), s(b, "mode"), s(b, "level")
		confirm := bl(b, "confirm") // proceed past the SMART failure gate (operator acknowledged)
		startedOn(w).write(runJob(app, "dock", "Ingest "+mount, func(p func(float64, string)) (map[string]any, error) {
			return app.IngestDrive(id, mount, serial, label, mode, level, confirm, p)
		}))
	})
	mux.HandleFunc("POST /api/dock/session/{id}/close", func(w http.ResponseWriter, r *http.Request) {
		ds, err := app.CloseDockSession(pathID(r))
		if err != nil {
			jsonErr(w, 404, err)
			return
		}
		dockOut(w, ds)
	})
	mux.HandleFunc("GET /api/dock/session/{id}/report", func(w http.ResponseWriter, r *http.Request) {
		md, err := app.SessionReportMarkdown(pathID(r))
		if err != nil {
			jsonErr(w, 404, err)
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=dock-session-%d.md", pathID(r)))
		_, _ = w.Write([]byte(md))
	})

	// ---- protection profiles + assignments + the six-status model ----------

	// Toggle a volume's onsite/offsite flag — the "1" in 3-2-1. Triggers a status
	// recompute because it can change the offsite dimension of every file whose
	// copies land on this medium; deltas ride back for the toast.
	mux.HandleFunc("POST /api/volumes/{id}/offsite", func(w http.ResponseWriter, r *http.Request) {
		v := app.Store.Volume(pathID(r))
		if v == nil {
			jsonErr(w, 404, fmt.Errorf("volume not found"))
			return
		}
		v.Offsite = bl(body(r), "offsite")
		app.Store.UpdateVolume(v)
		app.Store.Log("volume", fmt.Sprintf("%s: marked %s", v.Label, offsiteWord(v.Offsite)))
		jsonOut(w, map[string]any{"volume": v, "recompute": app.recomputeJob()})
	})

	// Set what kind of media a volume is. A drive found with its kind unknown can only
	// meet "2 kinds" or an allowed-kinds list once this is settled. Recompute rides back.
	mux.HandleFunc("POST /api/volumes/{id}/kind", func(w http.ResponseWriter, r *http.Request) {
		before := app.Store.Volume(pathID(r))
		was := ""
		if before != nil {
			was = before.Kind
		}
		v, err := app.Store.SetVolumeKind(pathID(r), s(body(r), "kind"))
		if err != nil {
			jsonErr(w, 400, err)
			return
		}
		app.Store.Log("volume", fmt.Sprintf("%s: kind changed from %s to %s", v.Label, nonEmpty(was, "none"), v.Kind))
		jsonOut(w, map[string]any{"volume": v, "recompute": app.recomputeJob()})
	})

	// ---- locations: first-class physical places (the "1" in 3-2-1) --------
	mux.HandleFunc("GET /api/locations", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.Store.LocationStats())
	})
	mux.HandleFunc("POST /api/locations", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		if strings.TrimSpace(s(b, "name")) == "" {
			jsonErr(w, 400, fmt.Errorf("name required (e.g. \"Shoe Box #1\" or \"Grandma's house\")"))
			return
		}
		l := app.Store.AddLocation(s(b, "name"), bl(b, "offsite"), s(b, "notes"))
		app.Store.Log("location", fmt.Sprintf("created location %q (%s)", l.Name, offsiteWord(l.Offsite)))
		jsonOut(w, l)
	})
	// Edit a location (name/offsite/notes). Flipping offsite re-homes every volume in
	// it, so a protection recompute rides back.
	mux.HandleFunc("POST /api/locations/{id}", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		l := app.Store.UpdateLocation(pathID(r), s(b, "name"), bl(b, "offsite"), s(b, "notes"))
		if l == nil {
			jsonErr(w, 404, fmt.Errorf("location not found"))
			return
		}
		app.Store.Log("location", fmt.Sprintf("updated location %q (%s)", l.Name, offsiteWord(l.Offsite)))
		jsonOut(w, map[string]any{"location": l, "recompute": app.recomputeJob()})
	})
	// Reassign a volume to a location (location_id 0 clears it). Recompute rides back.
	mux.HandleFunc("POST /api/volumes/{id}/location", func(w http.ResponseWriter, r *http.Request) {
		if err := app.Store.SetVolumeLocation(pathID(r), int(f(body(r), "location_id"))); err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"volume": app.Store.Volume(pathID(r)), "recompute": app.recomputeJob()})
	})

	mux.HandleFunc("GET /api/profiles", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.Store.Profiles())
	})
	mux.HandleFunc("POST /api/profiles", func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		if strings.TrimSpace(s(b, "name")) == "" {
			jsonErr(w, 400, fmt.Errorf("name required"))
			return
		}
		p := app.Store.AddProfile(profileFromBody(b))
		app.Store.Log("profile", fmt.Sprintf("created custom profile %q (%d copies / %d kinds / %d offsite)", p.Name, p.RequiredCopies, p.RequiredDistinctMediaKinds, p.RequiredOffsiteCopies))
		jsonOut(w, p)
	})
	// Duplicate any profile (including a built-in) as an editable custom starting
	// point — the sanctioned way to base a custom profile on a shipped one.
	mux.HandleFunc("POST /api/profiles/{id}/duplicate", func(w http.ResponseWriter, r *http.Request) {
		src := app.Store.Profile(r.PathValue("id"))
		if src == nil {
			jsonErr(w, 404, fmt.Errorf("profile not found"))
			return
		}
		dup := *src
		dup.ID = ""
		dup.Builtin = false
		dup.Name = strings.TrimSpace(s(body(r), "name"))
		if dup.Name == "" {
			dup.Name = src.Name + " (copy)"
		}
		p := app.Store.AddProfile(dup)
		jsonOut(w, p)
	})
	mux.HandleFunc("PUT /api/profiles/{id}", func(w http.ResponseWriter, r *http.Request) {
		p := profileFromBody(body(r))
		p.ID = r.PathValue("id")
		if err := app.Store.UpdateProfile(p); err != nil {
			jsonErr(w, 400, err)
			return
		}
		app.Store.Log("profile", fmt.Sprintf("edited profile %q", p.Name))
		// An edit can invalidate prior compliance anywhere the profile is assigned.
		jsonOut(w, map[string]any{"profile": app.Store.Profile(p.ID), "recompute": app.recomputeJob()})
	})
	// Gated: prepare op "record-delete" {kind:"profile", id}, then execute with "Delete".
	mux.HandleFunc("DELETE /api/profiles/{id}", func(w http.ResponseWriter, r *http.Request) {
		needsConfirmation(w, "record-delete")
	})

	// Assign a profile to an Archive (path "") or a folder path within it. An
	// empty profile_id clears the assignment (the node falls back to inheriting).
	register(mux, "POST /api/collections/{id}/assign", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		b := body(r)
		if err := app.Store.SetAssignment(id, s(b, "path"), s(b, "profile_id")); err != nil {
			jsonErr(w, 400, err)
			return
		}
		jsonOut(w, map[string]any{"ok": true, "recompute": app.recomputeJob()})
	})
	register(mux, "GET /api/collections/{id}/protection", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		if app.Store.Collection(id) == nil {
			jsonErr(w, 404, fmt.Errorf("archive not found"))
			return
		}
		res, err := app.Store.Protection(id)
		if err != nil {
			jsonErr(w, 500, err)
			return
		}
		out := map[string]any{"protection": res, "assignments": app.Store.AssignmentsOf(id)}
		jsonOut(w, out)
	})

	// Dashboard-facing rollup of the persisted per-collection status summaries.
	mux.HandleFunc("GET /api/protection", func(w http.ResponseWriter, r *http.Request) {
		// Retired archives are hidden from the dashboard (their records are still
		// computed and kept — this only filters the read).
		retired := map[int]bool{}
		for _, c := range app.Store.Collections() {
			if c.IsRetired() {
				retired[c.ID] = true
			}
		}
		var sums []*ProtectionSummary
		totals := map[string]int{}
		for _, sm := range app.Store.ProtectionSummaries() {
			if retired[sm.CollectionID] {
				continue
			}
			sums = append(sums, sm)
			for st, n := range sm.Files {
				totals[st] += n
			}
		}
		jsonOut(w, map[string]any{"totals": totals, "summaries": sums})
	})
	mux.HandleFunc("POST /api/protection/recompute", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, app.recomputeJob())
	})

	// Both job endpoints below serialise the whole Job, so both carry the OB-002
	// recording-state contract, identically and from the same snapshot:
	//
	//   "unrecorded": true    — the terminal snapshot in this very response has NOT
	//                           been written to jobs.json. `status` still says what the
	//                           work did; the bookkeeping is what is missing. Present
	//                           only when true (omitempty).
	//   "persist_error": "…"  — the cause of the most recent recording failure. It is
	//                           HISTORY and outlives recovery, so its presence alone
	//                           does NOT mean the record is missing now: read it with
	//                           "unrecorded", never instead of it.
	//
	// Both fields are additive; a clean job's JSON is byte-for-byte what it was.
	//
	// The compatibility limit, stated plainly because adding a field does not repair
	// an existing client: anything that branches on `status == "COMPLETED"` alone
	// keeps compiling, keeps working, and keeps being WRONG about the unrecorded case
	// — it will read a finished-but-unrecorded job as an ordinary success. Every
	// in-tree consumer (ui/index.html's job list, job detail, waitJob and the
	// card-check poll) has been updated to read the snapshot rather than the status.
	// External clients have not been, and cannot be by us; they must add the check.
	mux.HandleFunc("GET /api/jobs", func(w http.ResponseWriter, r *http.Request) { jsonOut(w, app.jobViews(app.Store.Jobs())) })
	// One job with its full artifact list — the job detail view's source.
	register(mux, "GET /api/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		j := app.Store.Job(pathID(r))
		if j == nil {
			jsonErr(w, 404, fmt.Errorf("job not found"))
			return
		}
		jsonOut(w, app.jobViews([]*Job{j})[0])
	})
}

// profileFromBody reads the editable profile fields from a request body.
func profileFromBody(b map[string]any) Profile {
	return Profile{
		Name:                       strings.TrimSpace(s(b, "name")),
		Description:                s(b, "description"),
		RequiredCopies:             int(f(b, "required_copies")),
		RequiredDistinctMediaKinds: int(f(b, "required_distinct_media_kinds")),
		RequiredOffsiteCopies:      int(f(b, "required_offsite_copies")),
		MediaKindsAllowed:          normalizeKinds(strList(b, "media_kinds_allowed")),
		VerifyDueMonths:            int(f(b, "verify_due_months")),
	}
}

// jsonResult preserves a non-success HTTP result for a fallible read view.
func jsonResult[T any](w http.ResponseWriter, value T, err error) {
	if err != nil {
		jsonErr(w, 503, err)
		return
	}
	jsonOut(w, value)
}
