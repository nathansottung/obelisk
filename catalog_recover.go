//go:build !guionly

package main

// catalog_recover.go — obelisk recover-catalog: a portable catalog export becomes the
// catalog of a new data folder (-data), or is only checked (-check).
//
// Both prove the same things, so an export that passes the check is one that opens:
//
//  1. its SHA-256 is the one recorded when it was exported;
//  2. it is a catalog this version knows every part of;
//  3. a test copy of it, in a scratch folder, goes through the whole of a first start
//     on each catalog engine: the import (migrateCatalogToDB) and the open. The
//     scratch folder is removed again, whatever happened.
//
// A recovery also refuses a data folder that overlaps a source folder in the catalog,
// and makes the folder itself, so nothing that was there is ever touched. If a later
// step fails, the files it made are removed, each matched by its identity, and the
// same command can be run again. The catalog gets its name last: a folder without
// catalog.json is one whose recovery did not finish.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const recoverCatalogUsage = "usage: obelisk recover-catalog -from <catalog.json> -sha256 <digest> (-check | -data <new folder>)"

// recoverUsageError is a command line recover-catalog cannot use.
type recoverUsageError struct{ msg string }

func (e *recoverUsageError) Error() string { return e.msg + "\n" + recoverCatalogUsage }

// recoverCatalogMain runs the command and returns its exit code: 0 when the catalog
// was recovered or passed the check, 1 when it was refused or something failed, 2 when
// the command line is wrong. docs/RESTORE_RUNBOOK.md lists them.
func recoverCatalogMain(args []string, stdout, stderr io.Writer) int {
	// An interrupt stops at the next step and cleans up; a second one ends at once.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(interrupts)
	go func() {
		select {
		case <-interrupts:
			signal.Stop(interrupts)
			fmt.Fprintln(stderr, "Stopping after this step, then cleaning up. Interrupt again to end at once; that can leave files behind.")
			cancel()
		case <-ctx.Done():
		}
	}()
	err := runCatalogRecovery(ctx, args, stdout, stderr)
	var usage *recoverUsageError
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &usage):
		fmt.Fprintln(stderr, err)
		return 2
	default:
		fmt.Fprintln(stderr, "recover-catalog:", err)
		return 1
	}
}

func runCatalogRecovery(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("recover-catalog", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // a wrong option is reported once, by the caller
	from := flags.String("from", "", "portable catalog JSON file")
	expected := flags.String("sha256", "", "SHA-256 recorded when the catalog was exported")
	dest := flags.String("data", "", "new data folder to create")
	check := flags.Bool("check", false, "check the portable catalog without creating a data folder")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stdout, recoverCatalogUsage)
		flags.SetOutput(stdout)
		flags.PrintDefaults()
		return err
	} else if err != nil {
		return &recoverUsageError{err.Error()}
	}
	want, err := hex.DecodeString(strings.TrimSpace(*expected))
	switch {
	case flags.NArg() != 0:
		return &recoverUsageError{fmt.Sprintf("unexpected argument %q", flags.Arg(0))}
	case *from == "":
		return &recoverUsageError{"give the portable catalog file with -from"}
	case *check == (*dest != ""):
		return &recoverUsageError{"give one of -check and -data <new folder>"}
	case err != nil || len(want) != sha256.Size:
		return &recoverUsageError{"give the 64-character SHA-256 the export job recorded with -sha256"}
	}

	dir := ""
	if !*check {
		if dir, err = newRecoveryPath(*dest); err != nil {
			return err
		}
	}
	raw, folders, err := readPortableCatalog(ctx, *from, hex.EncodeToString(want))
	if err != nil {
		return err
	}

	if *check {
		holds, err := trialCatalogOpen(ctx, "", "obelisk-check-*", raw, stderr)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Portable catalog passed checksum and schema checks, and a test copy of it opened.\n"+
			"It holds %s. Nothing was installed.\n", holds)
		return nil
	}

	notes, err := checkRecoveryOutsideSources(ctx, dir, folders)
	if errors.Is(err, errRecoveryStopped) {
		return err
	} else if err != nil {
		return fmt.Errorf("%w. Nothing was created", err)
	}
	for _, n := range notes {
		fmt.Fprintln(stderr, "Note:", n)
	}
	holds, err := installRecoveredCatalog(ctx, dir, raw, stderr)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, `Recovered catalog at %s
It holds %s.

The catalog does not hold your settings, your encryption keys or the job history.
Next:
  1. Start Obelisk with -data "%s" -init-config
     It starts with default settings. On every later start, leave out -init-config
     but keep -data, or Obelisk looks in its usual folder instead of this one.
  2. Open Settings and set the staging folder and the keystore locations again.
     Put your own copies of the keystore files there before you restore encrypted
     packages. This export cannot bring back a lost key.
  3. Connect a drive the catalog lists and restore one package as a test.
`, filepath.Join(dir, "catalog.json"), holds, dir)
	return nil
}

// newRecoveryPath is the full path of the data folder to make: nothing may be there
// yet, and the folder it goes in must be.
func newRecoveryPath(dest string) (string, error) {
	dir, err := filepath.Abs(dest)
	if err != nil {
		return "", fmt.Errorf("recovery requires a new data folder: %w", err)
	}
	if _, err := os.Lstat(dir); err == nil {
		return "", recoveryFolderExists(dir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("recovery requires a new data folder: %w", err)
	}
	parent := filepath.Dir(dir)
	if st, err := os.Stat(parent); errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("recovery makes %s, but the folder it goes in, %s, does not exist. Nothing was created. Make that folder first, or choose another place", dir, parent)
	} else if err != nil {
		return "", fmt.Errorf("recovery requires a new data folder: %w", err)
	} else if !st.IsDir() {
		return "", fmt.Errorf("recovery requires a new data folder: %s is not a folder", parent)
	}
	return dir, nil
}

// recoveryFolderExists is the refusal for a data folder that is already there.
func recoveryFolderExists(dir string) error {
	why := "It may be in use, or an earlier recovery may have made it"
	if isCatalogFolder(dir) && !fileExists(filepath.Join(dir, "catalog.json")) && !fileExists(filepath.Join(dir, catalogDBName)) {
		why = "It has no catalog in it, so a recovery into it may have been cut short. Don't start Obelisk on it: it would begin an empty catalog"
	}
	return fmt.Errorf("recovery requires a new data folder: %s already exists. Nothing in it was changed. %s. Choose a name that is not there yet", dir, why)
}

// readPortableCatalog reads the export at path, proves it is the one with digest
// want and a catalog this version can open, and returns its bytes and source folders.
func readPortableCatalog(ctx context.Context, path, want string) (_ []byte, _ []*Folder, err error) {
	defer func() {
		if p := recover(); p != nil { // an empty record, say, which no check expects
			err = fmt.Errorf("read portable catalog: a record in it is damaged (%v). Nothing was created", p)
		}
	}()
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open portable catalog: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file; give the portable catalog file itself", path)
	}
	// Hashed before it is read into memory, so a wrong file of any size is refused
	// without loading it.
	got, err := hashFileStream(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read portable catalog: %w", err)
	}
	mismatch := func(got string) error {
		return fmt.Errorf("the portable catalog's SHA-256 does not match the one given, so the file is incomplete, was changed, or is another export. Nothing was created.\n  recorded:  %s\n  this file: %s\nCopy the file again from where it was exported, or use another export with its own SHA-256", want, got)
	}
	if got != want {
		return nil, nil, mismatch(got)
	}
	if ctx.Err() != nil {
		return nil, nil, errRecoveryStopped
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read portable catalog: %w", err)
	}
	if got := sha256Hex(raw); got != want { // it changed since it was hashed
		return nil, nil, mismatch(got)
	}
	// The version is read by itself first: a newer catalog has parts this version
	// does not know, and the reason to give is its version.
	var head struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, nil, fmt.Errorf("read portable catalog: it is not a complete catalog: %w", err)
	}
	switch {
	case isCatalogStub(raw):
		return nil, nil, fmt.Errorf("%s is the pointer Obelisk leaves in a data folder whose catalog is in %s, not an export. Use Export the portable catalog, or look for a catalog.json.pre-sqlite file beside it", path, catalogDBName)
	case head.SchemaVersion > currentSchemaVersion:
		return nil, nil, fmt.Errorf("unsupported portable catalog schema: a newer version of Obelisk wrote this export (schema v%d; this one understands up to v%d). Nothing was created. Use the newer version", head.SchemaVersion, currentSchemaVersion)
	case head.SchemaVersion < 1:
		return nil, nil, fmt.Errorf("unsupported portable catalog schema %d: %s is not a portable catalog export", head.SchemaVersion, path)
	}
	c, _, err := readCatalogForMove(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("read portable catalog: %w. Nothing was created. Try another export; docs/RESTORE_RUNBOOK.md says what to do if this is the only one", err)
	}
	return raw, c.Folders, nil
}

// errRecoveryStopped is the answer to an interrupt.
var errRecoveryStopped = errors.New("stopped before it finished. No catalog was recovered. Run the same command again")

// hashFileStream is the SHA-256 of the file at path, read in small pieces.
func hashFileStream(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// trialCatalogOpen proves raw opens: it runs a first start on it on each catalog
// engine, each in a scratch folder of its own made in parent (the system temp folder
// when empty). It returns what the catalog holds.
func trialCatalogOpen(ctx context.Context, parent, pattern string, raw []byte, stderr io.Writer) (holds string, err error) {
	fmt.Fprintln(stderr, "Testing that this catalog opens. A very large one can take several minutes.")
	for _, engine := range []string{"json", "sqlite"} {
		counts, err := trialCatalogOpenOn(ctx, engine, parent, pattern, raw, stderr)
		if err != nil {
			return "", err
		}
		holds = fmt.Sprintf("%s, %s and %s (schema %d)", countOf(counts["collection"], "archive"),
			countOf(counts["file"], "file record"), countOf(counts["volume"], "volume"), currentSchemaVersion)
	}
	return holds, nil
}

// trialCatalogOpenOn is trialCatalogOpen on one engine, returning the rows the
// database engine imported. The scratch folder is removed again; one that cannot be
// is named to the user.
func trialCatalogOpenOn(ctx context.Context, engine, parent, pattern string, raw []byte, stderr io.Writer) (counts map[string]int, err error) {
	if ctx.Err() != nil {
		return nil, errRecoveryStopped
	}
	scratch, err := os.MkdirTemp(parent, pattern)
	if err != nil {
		return nil, fmt.Errorf("making a folder to test the catalog in: %w", err)
	}
	made, err := madeDir(scratch)
	if err != nil {
		return nil, fmt.Errorf("making a folder to test the catalog in: %w. The empty folder %s was left", err, scratch)
	}
	defer func() {
		if rerr := retryTransientRename(made.Remove); rerr != nil {
			fmt.Fprintf(stderr, "Note: the folder the catalog was tested in could not be removed (%v). It holds a copy of the catalog. Delete it yourself: %s\n", rerr, made.Path())
		}
	}()
	fail := func(err error) error {
		var refused *catalogMoveRefused
		if errors.As(err, &refused) {
			err = refused.err // without "catalog.json is still the catalog": there is none
		}
		var empty *emptyRecordError
		if errors.As(err, &empty) {
			err = empty // without the steps for a data folder: this is a scratch one
		}
		return fmt.Errorf("this catalog will not open: a test start on a copy of it failed: %w. Nothing was recovered. Try another export; docs/RESTORE_RUNBOOK.md says what to do if this is the only one", err)
	}
	defer func() {
		if p := recover(); p != nil { // a record the start cannot even read
			counts, err = nil, fail(fmt.Errorf("a record in it is damaged (%v)", p))
		}
	}()

	if err := writeNewFile(filepath.Join(scratch, "catalog.json"), raw, 0o600); err != nil {
		return nil, fmt.Errorf("writing the test copy of the catalog: %w", err)
	}
	if engine == "sqlite" { // the app runs the import itself, then opens the result
		res, err := migrateCatalogToDB(scratch, catalogMigrateOptions{afterImport: func(*sql.DB) error { return ctx.Err() }})
		if ctx.Err() != nil {
			return nil, errRecoveryStopped
		}
		if err != nil {
			return nil, fail(err)
		}
		counts = res.Counts
	}
	s, err := openStoreOn(engine, scratch, readFileRetrying, nil)
	if err != nil {
		return nil, fail(err)
	}
	readOnly, why := s.ReadOnly()
	if err := s.Close(); err != nil {
		return nil, fail(err)
	}
	if readOnly {
		return nil, fail(errors.New(why))
	}
	if ctx.Err() != nil {
		return nil, errRecoveryStopped
	}
	return counts, nil
}

func countOf(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// checkRecoveryOutsideSources refuses a data folder that is, is inside or holds a
// source folder in the recovered catalog, by the destination guard's own decision on
// where each really is: Obelisk writes to its data folder all the time.
//
// On a clean machine the sources are usually away. The guard already handles that: an
// away source blocks only a folder at its place, or on its own drive attached
// somewhere else. What differs from a running job is a source that is here but cannot
// be read (another account's folder, an offline share). A job always refuses then; a
// recovery goes on when it can still tell that the data folder is not in that source
// (locateUnreadSource), and the notes it returns tell the user.
func checkRecoveryOutsideSources(ctx context.Context, dir string, folders []*Folder) (notes []string, err error) {
	where, err := locateForGate(dir)
	if err != nil {
		return nil, fmt.Errorf("could not establish the real location of %s: %w", dir, err)
	}
	destVolume := pathVolumeID(filepath.Dir(dir))
	s := &Store{}
	var lookups []*sourceLookup
	var sources []Folder
	for _, f := range folders {
		if strings.TrimSpace(f.Path) == "" {
			continue
		}
		path, ok := sourcePathHere(f.Path, dir)
		if !ok {
			notes = append(notes, fmt.Sprintf("the catalog's source folder %q is not a full path on this kind of computer, so the new data folder was not compared with it.", f.Path))
			continue
		}
		here := *f
		here.Path = path
		sources = append(sources, here)
		lookups = append(lookups, s.startSourceLookup(here))
	}
	snap := &sourceSnapshot{at: time.Now().UTC()}

	// The lookups run side by side, and so do the second looks below, so however many
	// sources have stopped answering, each of the two waits is one limit long.
	var unread []unreadSource
	late := time.After(sourceLookupLimit)
	expired := false
	for i, l := range lookups {
		u := unreadSource{folder: sources[i], cause: errors.New("it is not answering")}
		if !expired {
			select {
			case <-l.done:
			case <-late:
				expired = true
			case <-ctx.Done():
				return nil, errRecoveryStopped
			}
		}
		select {
		case <-l.done:
			if u.cause = l.err; l.err == nil && !awayOnThisComputer(u.folder.Path, l.refs) {
				snap.srcs = append(snap.srcs, l.refs...)
				continue
			}
			if l.err == nil {
				u.cause = errors.New("this computer does not share it now")
			}
		default:
		}
		// The answer comes over a channel with room for it, so a look that ends after
		// the wait is over touches nothing used here.
		u.answer = make(chan locatedSource, 1)
		unread = append(unread, u)
	}
	canonical := sourceCanonicalOfMissing
	for _, u := range unread {
		go func() { u.answer <- locateUnreadSource(u.folder, u.cause, dir, canonical) }()
	}
	late, expired = time.After(sourceLookupLimit), false
	for _, u := range unread {
		f := u.folder
		at := locatedSource{ref: unavailableSourceRef(f, f.Path, func(string) string { return "" })}
		if !expired {
			select {
			case at = <-u.answer:
			case <-late:
				expired = true
			case <-ctx.Done():
				return nil, errRecoveryStopped
			}
		}
		if expired { // another source used up the wait; this one may have answered
			select {
			case at = <-u.answer:
			default:
			}
		}
		note := "Going by its parent folder, the new data folder is not in it."
		switch {
		case at.share:
			note = "It is on a network share that cannot be reached, so Obelisk could not confirm where it is. The new data folder is on this computer's own drive."
		case at.known:
		case f.VolumeID != "" && destVolume != "" && f.VolumeID != destVolume:
			note = fmt.Sprintf("Obelisk could not confirm where it really is. It went on because the catalog recorded that folder on another drive. If %s is inside it after all, don't start Obelisk there: recover into another folder.", dir)
		default:
			// A folder on another drive is accepted only when the source's was recorded.
			next := "Have an administrator give your account access to that folder, or connect or disconnect the drive or share it is on, and try again"
			if shareOnThisComputer(f.Path) {
				next = "Share that folder again under the same name, so that its path opens (if the folder is gone, an empty one in its place will do), and try again"
			}
			if f.VolumeID != "" {
				next = "Choose a data folder on another drive, or have an administrator give your account access to that folder"
			}
			return nil, fmt.Errorf("refusing: source folder %s could not be read on this computer (%w), and where it really is could not be established, so Obelisk cannot tell whether %s is inside it. %s", f.Path, u.cause, dir, next)
		}
		at.ref.why = "it could not be read on this computer"
		snap.srcs = append(snap.srcs, at.ref)
		notes = append(notes, fmt.Sprintf("source folder %s could not be read on this computer. %s", f.Path, note))
	}
	if err := snap.decideFolder(where, dir, dir, destVolume); err != nil {
		return nil, fmt.Errorf("%w. Choose a data folder outside the source folders in this catalog", err)
	}
	return notes, nil
}

// unreadSource is a source that could not be read, and why.
type unreadSource struct {
	folder Folder
	cause  error
	answer chan locatedSource
}

// locatedSource is where an unread source is. known means its place is settled; share
// means it is on a network share, which is not a folder on this computer.
type locatedSource struct {
	ref          sourceRef
	known, share bool
}

// awayOnThisComputer reports a source on this computer's own share that was not there
// to open. Its folder may still be here, no longer shared under that name.
func awayOnThisComputer(path string, refs []sourceRef) bool {
	for _, r := range refs {
		if r.fromHandle {
			return false
		}
	}
	return shareOnThisComputer(path)
}

// shareOnThisComputer reports whether path is on a network share of this computer,
// by its name or address. Another name given to it on the network is not recognized.
func shareOnThisComputer(path string) bool {
	p := strings.ReplaceAll(path, `\`, "/")
	if rest, ok := strings.CutPrefix(strings.ToUpper(p), "//?/UNC/"); ok {
		p = "//" + rest
	}
	rest, ok := strings.CutPrefix(p, "//")
	if !ok {
		return false
	}
	host, _, _ := strings.Cut(rest, "/")
	if ip := net.ParseIP(host); ip != nil {
		addrs, _ := net.InterfaceAddrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
				return true
			}
		}
		return ip.IsLoopback()
	}
	first := func(name string) string {
		name, _, _ = strings.Cut(name, ".")
		return name
	}
	name, err := os.Hostname()
	return strings.EqualFold(host, "localhost") || err == nil && strings.EqualFold(first(host), first(name))
}

// sourcePathHere is a source path from the catalog as a full path on this computer. A
// path with no drive letter is taken on the new data folder's drive: on any other it
// could not hold that folder. ok is false for a path from another kind of system.
func sourcePathHere(path, dir string) (full string, ok bool) {
	if !filepath.IsAbs(path) {
		if !os.IsPathSeparator(path[0]) {
			return "", false
		}
		path = filepath.VolumeName(dir) + path
	}
	return filepath.Clean(path), true
}

// locateUnreadSource is where a source that could not be read is, by where its parent
// folder really is. It does disk work.
func locateUnreadSource(f Folder, cause error, dir string, canonical func(string) string) locatedSource {
	at := locatedSource{ref: unavailableSourceRef(f, f.Path, canonical)}
	if shareOnThisComputer(f.Path) {
		return at // a folder of this computer's, with nothing to say which
	}
	if sourceNetworkError(cause) && !pathOnNetwork(filepath.Dir(dir)) {
		at.share = true
		return at
	}
	if at.ref.viaParent == "" {
		return at
	}
	// The name itself may be a link, and then its parent says nothing.
	if st, err := os.Lstat(f.Path); err != nil || isLinkMode(st.Mode()) {
		return at
	}
	at.ref.realAbs = at.ref.viaParent
	if f.VolumeID != "" {
		switch pathVolumeID(filepath.Dir(f.Path)) {
		case "":
			return at
		case f.VolumeID:
			// On its own drive, at its own place: only its place is in the way, not
			// the whole drive, as for a source attached somewhere else.
			at.ref.volumeID = ""
		}
	}
	at.known = true
	return at
}

// recoveryFolder is a data folder this run made, and what it made in it.
type recoveryFolder struct {
	dir     string
	id      fileIdent
	owner   *madeEntry
	catalog *madeEntry // the catalog, recorded under its staging name
	release func()     // gives up the data folder's owner lock
}

// undo removes what this run made, each matched by its identity, and then the folder
// if nothing else is in it. It returns the folder's path if the folder is still there.
func (r *recoveryFolder) undo() (left string) {
	if r.catalog != nil { // under its staging name, its final name, or both
		_ = retryTransientRename(r.catalog.Remove)
		r.catalog.Moved(filepath.Join(r.dir, "catalog.json"))
		_ = retryTransientRename(r.catalog.Remove)
	}
	// The lock file goes while it is still held where the system allows that, so no
	// other Obelisk can be holding it. Windows refuses to remove an open file, also
	// one another Obelisk has opened since.
	if r.owner.Remove() != nil {
		if r.release != nil {
			r.release()
		}
		_ = r.owner.Remove()
	} else if r.release != nil {
		r.release()
	}
	if err := retryTransientRename(func() error { return removeEmptyFolder(r.dir, r.id) }); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return r.dir
	}
	return ""
}

// recoveryStepHook, when set (tests only), runs before each of the last steps:
// "publish", once the catalog is staged, and "read back", once it has its name.
var recoveryStepHook func(step string)

func recoveryStep(step string) {
	if recoveryStepHook != nil {
		recoveryStepHook(step)
	}
}

// installRecoveredCatalog makes dir, tests the catalog in it, and gives the catalog
// its name there as the last step. If it fails, everything it made is removed.
func installRecoveredCatalog(ctx context.Context, dir string, raw []byte, stderr io.Writer) (holds string, err error) {
	if err := os.Mkdir(dir, 0o700); errors.Is(err, fs.ErrExist) {
		return "", recoveryFolderExists(dir)
	} else if err != nil {
		return "", fmt.Errorf("recovery requires a new data folder: %w", err)
	}
	r := &recoveryFolder{dir: dir}
	if r.id, err = ownFolderIdentity(dir); err != nil {
		return "", fmt.Errorf("reading the new data folder: %w. The empty folder %s was left; remove it, or choose another name", err, dir)
	}
	defer func() {
		if err == nil {
			r.release()
			return
		}
		if left := r.undo(); left != "" {
			has := "It has no recovered catalog in it."
			if _, serr := os.Lstat(filepath.Join(left, "catalog.json")); serr == nil {
				has = "It has a catalog.json in it that did not come from a finished recovery. Don't start Obelisk on it."
			}
			err = fmt.Errorf("%w.\n%s could not be removed, or something else was put in it, so it was left. %s Choose another name for the next try", err, left, has)
		}
	}()

	// Made here and not by the lock below, so undo knows the file is this run's own.
	f, err := os.OpenFile(filepath.Join(dir, dataOwnerFile), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("claiming the new data folder: %w", err)
	}
	r.owner, err = madeFile(f)
	f.Close()
	if err != nil {
		return "", fmt.Errorf("claiming the new data folder: %w", err)
	}
	if r.release, err = acquireDataDir(dir); err != nil {
		return "", fmt.Errorf("claiming the new data folder: %w", err)
	}

	if holds, err = trialCatalogOpen(ctx, dir, "restore-stage-*", raw, stderr); err != nil {
		return "", err
	}

	path := filepath.Join(dir, "catalog.json")
	stage, err := writeStage(path, raw, 0o600)
	if err != nil {
		return "", fmt.Errorf("writing the recovered catalog: %w", err)
	}
	if id, ok := stageIdentity(stage); ok {
		r.catalog = &madeEntry{dir: dir, name: filepath.Base(stage), id: id}
	}
	recoveryStep("publish")
	if ctx.Err() != nil { // the last moment to stop: next, the catalog is there
		return "", errRecoveryStopped
	}
	if err := publishNoReplace(stage, path); err != nil {
		return "", fmt.Errorf("naming the recovered catalog: %w", err)
	}
	recoveryStep("read back")
	got, err := hashFileStream(path)
	if err != nil {
		return "", fmt.Errorf("reading the recovered catalog back: %w", err)
	}
	if got != sha256Hex(raw) {
		return "", errors.New("the recovered catalog did not read back as it was written; the drive may be failing")
	}
	return holds, nil
}
