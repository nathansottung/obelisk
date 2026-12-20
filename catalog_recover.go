//go:build !guionly

package main

// catalog_recover.go — obelisk recover-catalog: a portable catalog export becomes the
// catalog of a new data folder (-data), or is only checked (-check).
//
// Both prove the same things, so an export that passes the check is one that opens:
//
//  1. its SHA-256 is the one recorded when it was exported;
//  2. it is a catalog this version knows every part of;
//  3. a test copy of it, in a scratch folder, goes through the import the first start
//     runs (migrateCatalogToDB) and then opens as a catalog database. The scratch
//     folder is removed again, whatever happened.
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

	fmt.Fprintln(stderr, "Testing that this catalog opens. A very large one can take several minutes.")
	if *check {
		holds, err := trialCatalogOpen(ctx, "", "obelisk-check-*", raw, stderr)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Portable catalog passed checksum and schema checks, and a test copy of it opened.\n"+
			"It holds %s. Nothing was installed.\n", holds)
		return nil
	}

	unread, err := checkRecoveryOutsideSources(ctx, dir, folders)
	if err != nil {
		return fmt.Errorf("%w. Nothing was created. Choose a data folder outside the source folders in this catalog", err)
	}
	for _, p := range unread {
		fmt.Fprintf(stderr, "Note: source folder %s could not be read on this computer, so it was compared with the new data folder by name only.\n", p)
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
     It starts with default settings. Leave out -init-config after the first start.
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
		return nil, nil, fmt.Errorf("read portable catalog: %w. Nothing was created", err)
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

// trialCatalogOpen proves raw opens: in a scratch folder made in parent (the system
// temp folder when empty) it runs the import of a first start and opens the result.
// It returns what the catalog holds. The scratch folder is removed again; one that
// cannot be is named to the user.
func trialCatalogOpen(ctx context.Context, parent, pattern string, raw []byte, stderr io.Writer) (holds string, err error) {
	scratch, err := os.MkdirTemp(parent, pattern)
	if err != nil {
		return "", fmt.Errorf("making a folder to test the catalog in: %w", err)
	}
	made, err := madeDir(scratch)
	if err != nil {
		return "", fmt.Errorf("making a folder to test the catalog in: %w. The empty folder %s was left", err, scratch)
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
		return fmt.Errorf("this catalog will not open: a test import of it failed: %w. Nothing was recovered. Try another export; docs/RESTORE_RUNBOOK.md says what to do if this is the only one", err)
	}
	defer func() {
		if p := recover(); p != nil { // a record the import cannot even read
			holds, err = "", fail(fmt.Errorf("a record in it is damaged (%v)", p))
		}
	}()

	if err := writeNewFile(filepath.Join(scratch, "catalog.json"), raw, 0o600); err != nil {
		return "", fmt.Errorf("writing the test copy of the catalog: %w", err)
	}
	res, err := migrateCatalogToDB(scratch, catalogMigrateOptions{afterImport: func(*sql.DB) error { return ctx.Err() }})
	if ctx.Err() != nil {
		return "", errRecoveryStopped
	}
	if err != nil {
		return "", fail(err)
	}
	be, _, readOnly, err := openDBBackend(scratch)
	if err != nil {
		return "", fail(err)
	}
	be.abandon()
	if readOnly != "" {
		return "", fail(errors.New(readOnly))
	}
	if ctx.Err() != nil {
		return "", errRecoveryStopped
	}
	return fmt.Sprintf("%s, %s and %s (schema %d)", countOf(res.Counts["collection"], "archive"),
		countOf(res.Counts["file"], "file record"), countOf(res.Counts["volume"], "volume"), currentSchemaVersion), nil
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
// somewhere else. What differs from a running job is a source that cannot be read at
// all (an offline share, another account's folder). A job refuses then, because it
// could wait for the source; here that would stop a recovery for good. Such a source
// is compared by its path, and returned so the user is told.
func checkRecoveryOutsideSources(ctx context.Context, dir string, folders []*Folder) (unread []string, err error) {
	where, err := locateForGate(dir)
	if err != nil {
		return nil, fmt.Errorf("could not establish the real location of %s: %w", dir, err)
	}
	s := &Store{}
	var lookups []*sourceLookup
	var read []Folder
	for _, f := range folders {
		// A path that is not a full path here is from another kind of system.
		if f != nil && filepath.IsAbs(f.Path) {
			read = append(read, *f)
			lookups = append(lookups, s.startSourceLookup(*f))
		}
	}
	snap := &sourceSnapshot{at: time.Now().UTC()}
	for i, l := range lookups {
		timer := time.NewTimer(time.Until(l.started.Add(sourceLookupLimit)))
		answered := false
		select {
		case <-l.done:
			answered = l.err == nil
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil, errRecoveryStopped
		}
		timer.Stop()
		if answered {
			snap.srcs = append(snap.srcs, l.refs...)
			continue
		}
		p := read[i].Path
		snap.srcs = append(snap.srcs, sourceRef{registered: p, abs: filepath.Clean(p), offline: true, unavailable: true, volumeID: read[i].VolumeID})
		unread = append(unread, p)
	}
	return unread, snap.decideFolder(where, dir, dir, pathVolumeID(filepath.Dir(dir)))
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
			err = fmt.Errorf("%w.\n%s could not be removed, or something else was put in it, so it was left. It has no recovered catalog in it: choose another name for the next try", err, left)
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
	if err := publishNoReplace(stage, path); err != nil {
		return "", fmt.Errorf("naming the recovered catalog: %w", err)
	}
	got, err := hashFileStream(path)
	if err != nil {
		return "", fmt.Errorf("reading the recovered catalog back: %w", err)
	}
	if got != sha256Hex(raw) {
		return "", errors.New("the recovered catalog did not read back as it was written; the drive may be failing")
	}
	return holds, nil
}
