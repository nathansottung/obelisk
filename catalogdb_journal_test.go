//go:build !guionly

package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"modernc.org/libc"
	sqlite3 "modernc.org/sqlite/lib"
)

// journalHooks keeps the functions given to SQLite reachable: it holds them only as
// addresses.
var journalHooks []any

// stopAtJournalStep makes SQLite itself stop dead in this process at the nth step
// ("sync" or "delete") it takes on a live catalog.db-journal, and say so. That is the
// exact moment a crash leaves the journal behind, so a kill there never misses.
func stopAtJournalStep(t *testing.T, step string, n int) {
	t.Helper()
	tls := libc.NewTLS()
	found := sqlite3.Xsqlite3_vfs_find(tls, 0)
	vfs := *(**sqlite3.Tsqlite3_vfs)(unsafe.Pointer(&found))
	live := func(name uintptr) bool { // not the copy a restore makes in its pre-restore folder
		p := libc.GoString(name)
		return filepath.Base(p) == catalogDBName+"-journal" && !strings.HasPrefix(filepath.Base(filepath.Dir(p)), "pre-restore-")
	}
	seen := 0
	reached := func(got string) {
		if got != step {
			return
		}
		if seen++; seen == n {
			fmt.Println("REACHED")
			time.Sleep(time.Minute)
		}
	}

	type deleteFn = func(*libc.TLS, uintptr, uintptr, int32) int32
	del := *(*deleteFn)(unsafe.Pointer(&struct{ uintptr }{vfs.FxDelete}))
	myDel := new(deleteFn)
	*myDel = func(tls *libc.TLS, v, name uintptr, dirSync int32) int32 {
		if live(name) && fileExists(libc.GoString(name)) {
			reached("delete")
		}
		return del(tls, v, name, dirSync)
	}

	type syncFn = func(*libc.TLS, uintptr, int32) int32
	var sync syncFn
	journals := map[uintptr]bool{}
	mySync := new(syncFn)
	*mySync = func(tls *libc.TLS, file uintptr, flags int32) int32 {
		if journals[file] {
			reached("sync")
		}
		return sync(tls, file, flags)
	}
	type openFn = func(*libc.TLS, uintptr, uintptr, uintptr, int32, uintptr) int32
	open := *(*openFn)(unsafe.Pointer(&struct{ uintptr }{vfs.FxOpen}))
	myOpen := new(openFn)
	*myOpen = func(tls *libc.TLS, v, name, file uintptr, flags int32, out uintptr) int32 {
		rc := open(tls, v, name, file, flags, out)
		delete(journals, file)
		if rc == 0 && name != 0 && live(name) {
			journals[file] = true
			if sync == nil {
				m := *(**sqlite3.Tsqlite3_io_methods)(unsafe.Pointer(&(*(**sqlite3.Tsqlite3_file)(unsafe.Pointer(&file))).FpMethods))
				sync = *(*syncFn)(unsafe.Pointer(&struct{ uintptr }{m.FxSync}))
				m.FxSync = *(*uintptr)(unsafe.Pointer(mySync))
			}
		}
		return rc
	}
	journalHooks = append(journalHooks, myDel, mySync, myOpen)
	vfs.FxDelete = *(*uintptr)(unsafe.Pointer(myDel))
	vfs.FxOpen = *(*uintptr)(unsafe.Pointer(myOpen))
}

// TestJournalKillHelper is the process the tests below stop. It opens a data folder
// and, when given a backup, restores it.
func TestJournalKillHelper(t *testing.T) {
	dir, tarPath := os.Getenv("OBELISK_TEST_JOURNAL_DIR"), os.Getenv("OBELISK_TEST_JOURNAL_TAR")
	if dir == "" {
		t.Skip("only runs as the process a kill test starts")
	}
	var step string
	var n int
	if _, err := fmt.Sscanf(os.Getenv("OBELISK_TEST_JOURNAL_STEP"), "%s %d", &step, &n); err != nil {
		t.Fatal(err)
	}
	openEngineStore(t, "sqlite", t.TempDir()).Close() // SQLite is set up before it is hooked
	stopAtJournalStep(t, step, n)
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if tarPath != "" {
		_, err = (&App{DataDir: dir, Store: s}).RestoreAppBackup(tarPath)
	}
	fmt.Println("ENDED", err)
}

// killAtJournalStep runs the helper on dir and kills it at the step.
func killAtJournalStep(t *testing.T, dir, tarPath, step string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestJournalKillHelper$", "-test.v")
	cmd.Env = append(os.Environ(), "OBELISK_TEST_JOURNAL_DIR="+dir, "OBELISK_TEST_JOURNAL_TAR="+tarPath, "OBELISK_TEST_JOURNAL_STEP="+step)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var seen []string
	reached := false
	for sc := bufio.NewScanner(out); sc.Scan(); {
		if seen = append(seen, sc.Text()); strings.HasSuffix(sc.Text(), "REACHED") {
			reached = true
			_ = cmd.Process.Kill()
			break
		}
	}
	_ = cmd.Wait()
	if !reached {
		t.Fatalf("SQLite never reached %q:\n%s", step, strings.Join(seen, "\n"))
	}
	// Until its first sync the journal's header is blank, so it is not live yet.
	j := fileBytes(t, filepath.Join(dir, catalogDBName+"-journal"))
	if live := bytes.HasPrefix(j, sqliteJournalMagic); live == (step == "sync 1" || step == "sync 3") {
		t.Fatalf("after the kill at %q a live journal is there: %v (%d bytes)", step, live, len(j))
	}
}

// Killed at any moment SQLite holds a live journal while a restore changes the
// catalog's journal mode, or while a catalog copied in by hand is opened the first
// time, the next start opens the whole catalog.
func TestCatalogJournal_AStartAfterAKillOpensTheWholeCatalog(t *testing.T) {
	if testing.Short() {
		t.Skip("starts and kills processes")
	}
	t.Setenv(catalogEngineEnv, "sqlite")
	src := dbTestApp(t)
	abPopulate(t, src)
	exp, err := src.ExportAppBackup(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	members, err := readTarMembers(exp.TarPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []struct {
		name, step, want string
		restore          bool
	}{
		// Each mode change syncs its journal twice (its pages, then its header), writes
		// the first page of the catalog, and removes the journal.
		{"taking the old catalog out of WAL/journal written", "sync 1", "Old one", true},
		{"taking the old catalog out of WAL/journal complete", "sync 2", "Old one", true},
		{"taking the old catalog out of WAL/catalog written", "delete 1", "Old one", true},
		{"putting the restored catalog in WAL/journal written", "sync 3", "Backup Me", true},
		{"putting the restored catalog in WAL/journal complete", "sync 4", "Backup Me", true},
		{"putting the restored catalog in WAL/catalog written", "delete 2", "Backup Me", true},
		{"first open of a copied-in catalog/journal written", "sync 1", "Backup Me", false},
		{"first open of a copied-in catalog/journal complete", "sync 2", "Backup Me", false},
		{"first open of a copied-in catalog/catalog written", "delete 1", "Backup Me", false},
	} {
		t.Run(k.name, func(t *testing.T) {
			dir, tarPath := t.TempDir(), ""
			if k.restore {
				dst := abTestApp(t)
				dst.Store.AddCollection("Old one")
				if err := dst.Store.Close(); err != nil {
					t.Fatal(err)
				}
				dir, tarPath = dst.DataDir, exp.TarPath
			} else if err := os.WriteFile(filepath.Join(dir, catalogDBName), members[catalogDBName], 0o600); err != nil {
				t.Fatal(err)
			}
			killAtJournalStep(t, dir, tarPath, k.step)
			s, err := openTestStore(t, dir)
			if err != nil {
				t.Fatalf("the next start: %v", err)
			}
			if got := strings.Join(collectionNames(s), ","); got != k.want {
				t.Fatalf("the catalog holds [%s], want [%s]", got, k.want)
			}
			s.AddCollection("After")
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := checkDBCopy(filepath.Join(dir, catalogDBName), "integrity_check"); err != nil {
				t.Fatalf("the catalog after the next start: %v", err)
			}
		})
	}
}

// hotCatalog is a data folder with a whole catalog (after edit) and a live journal
// beside it, as a change of journal mode leaves them.
func hotCatalog(t *testing.T, edit func(path string)) (dir string) {
	t.Helper()
	dir = t.TempDir()
	s := openEngineStore(t, "sqlite", dir)
	s.AddCollection("Kept")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, catalogDBName)
	if edit != nil {
		edit(path)
	}
	if err := os.WriteFile(path+"-journal", modeChangeJournalFor(fileBytes(t, path)), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// modeChangeJournalFor is the journal SQLite writes before it changes the journal mode
// of the database db (compared with a real one in the test below).
func modeChangeJournalFor(db []byte) []byte {
	const page, sector, nonce = 4096, 512, 7
	j := make([]byte, sector+4+page+4)
	copy(j, sqliteJournalMagic)
	for i, v := range []uint32{1, nonce, uint32(len(db) / page), sector, page} {
		binary.BigEndian.PutUint32(j[8+4*i:], v)
	}
	rec := j[sector:]
	binary.BigEndian.PutUint32(rec, 1)
	copy(rec[4:], db[:page])
	sum := uint32(nonce)
	for i := page - 200; i > 0; i -= 200 {
		sum += uint32(rec[4+i])
	}
	binary.BigEndian.PutUint32(rec[4+page:], sum)
	return j
}

func openRefused(t *testing.T, dir string) error {
	t.Helper()
	before := dirSnapshot(t, dir)
	s, err := OpenStore(dir)
	if err == nil {
		s.Close()
		t.Fatal("the catalog opened")
	}
	if after := dirSnapshot(t, dir); after != before {
		t.Errorf("a refused start changed the folder:\nbefore %s\nafter  %s", before, after)
	}
	return err
}

// The journals the other tests make are like SQLite's own, and roll back.
func TestCatalogJournal_MadeJournalIsLikeARealOne(t *testing.T) {
	dir := hotCatalog(t, nil)
	path := filepath.Join(dir, catalogDBName)
	if d, err := openCatalogDB(path, false); err == nil {
		d.Close()
		t.Fatal("the made journal is not live: the catalog opens without a rollback")
	} else if !strings.Contains(err.Error(), "(776)") { // SQLITE_READONLY_ROLLBACK
		t.Fatalf("the made journal is refused for another reason: %v", err)
	}
	if got := collectionNames(openEngineStore(t, "sqlite", dir)); strings.Join(got, ",") != "Kept" {
		t.Fatalf("the catalog holds %v", got)
	}
}

// A data folder given by a relative path is the same folder.
func TestCatalogJournal_RelativeDataFolder(t *testing.T) {
	t.Setenv(catalogEngineEnv, "sqlite")
	dir := hotCatalog(t, nil)
	t.Chdir(filepath.Dir(dir))
	s, err := OpenStore(filepath.Base(dir))
	if err != nil {
		t.Fatalf("the start: %v", err)
	}
	defer s.Close()
	if got := collectionNames(s); strings.Join(got, ",") != "Kept" {
		t.Fatalf("the catalog holds %v", got)
	}
}

// So do the copies made and checked in it: a backup, an export and a restore.
func TestCatalogDB_CopiesInARelativeDataFolder(t *testing.T) {
	t.Setenv(catalogEngineEnv, "sqlite")
	first := dbTestApp(t) // a folder with its settings in place
	if err := first.Store.Close(); err != nil {
		t.Fatal(err)
	}
	dir := first.DataDir
	t.Chdir(filepath.Dir(dir))
	s, err := OpenStore(filepath.Base(dir))
	if err != nil {
		t.Fatal(err)
	}
	app := &App{DataDir: filepath.Base(dir), Store: s}
	t.Cleanup(func() { app.Store.Close() })
	s.AddCollection("Kept")
	if err := s.writePortableCatalog(&bytes.Buffer{}); err != nil {
		t.Errorf("the export: %v", err)
	}
	exp, err := app.ExportAppBackup(t.TempDir(), false)
	if err != nil {
		t.Fatalf("the app backup: %v", err)
	}
	s.AddCollection("Added since")
	if _, err := app.RestoreAppBackup(exp.TarPath); err != nil {
		t.Fatalf("the restore: %v", err)
	}
	if got := collectionNames(app.Store); strings.Join(got, ",") != "Kept" {
		t.Fatalf("the restored catalog holds %v", got)
	}
}

// Only a start, on the data folder's own catalog, rolls a journal back: opening a
// database anywhere else refuses it and leaves it as it was.
func TestCatalogJournal_OtherOpensRollNothingBack(t *testing.T) {
	dir := hotCatalog(t, nil)
	path := filepath.Join(dir, catalogDBName)
	before := dirSnapshot(t, dir)
	if d, err := openCatalogDB(path, false); err == nil {
		d.Close()
		t.Error("openCatalogDB rolled the journal back")
	}
	if _, err := checkDBCopy(path, "quick_check"); err == nil {
		t.Error("checking a copy rolled its journal back")
	}
	if after := dirSnapshot(t, dir); after != before {
		t.Errorf("the folder changed:\nbefore %s\nafter  %s", before, after)
	}
}

// A journal that is not from a change of this catalog's journal mode, or a catalog
// this version would refuse anyway, is refused with nothing changed.
func TestCatalogJournal_RefusedWithNothingChanged(t *testing.T) {
	t.Setenv(catalogEngineEnv, "sqlite")
	journalOf := func(dir string) string { return filepath.Join(dir, catalogDBName+"-journal") }
	rewrite := func(t *testing.T, path string, fn func(b []byte) []byte) {
		if err := os.WriteFile(path, fn(fileBytes(t, path)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, make := range map[string]func(t *testing.T) string{
		"another catalog's journal, same size": func(t *testing.T) string {
			dir := hotCatalog(t, nil)
			rewrite(t, journalOf(dir), func(j []byte) []byte { j[512+4+200] ^= 1; return j })
			return dir
		},
		"a journal with a mode SQLite does not have": func(t *testing.T) string {
			dir := hotCatalog(t, nil)
			rewrite(t, journalOf(dir), func(j []byte) []byte { j[512+4+18], j[512+4+19] = 3, 3; return j })
			return dir
		},
		"a journal with two different modes": func(t *testing.T) string {
			dir := hotCatalog(t, nil)
			rewrite(t, journalOf(dir), func(j []byte) []byte { j[512+4+18], j[512+4+19] = 1, 2; return j })
			return dir
		},
		"a catalog with two different modes": func(t *testing.T) string {
			dir := hotCatalog(t, nil)
			rewrite(t, filepath.Join(dir, catalogDBName), func(b []byte) []byte { b[18], b[19] = 2, 1; return b })
			return dir
		},
		"a journal from a catalog of another size": func(t *testing.T) string {
			dir := hotCatalog(t, nil)
			rewrite(t, journalOf(dir), func(j []byte) []byte { j[19]--; return j })
			return dir
		},
		"a journal with more pages": func(t *testing.T) string {
			dir := hotCatalog(t, nil)
			rewrite(t, journalOf(dir), func(j []byte) []byte { j[11] = 2; return append(j, j[512:]...) })
			return dir
		},
		"a journal of another page": func(t *testing.T) string {
			dir := hotCatalog(t, nil)
			rewrite(t, journalOf(dir), func(j []byte) []byte { j[515] = 2; return j })
			return dir
		},
		"a journal that names a super-journal": func(t *testing.T) string {
			dir := hotCatalog(t, nil)
			rewrite(t, journalOf(dir), func(j []byte) []byte {
				name, sum := []byte("gone-mj00000000"), uint32(0)
				for _, c := range name {
					sum += uint32(c)
				}
				j = binary.BigEndian.AppendUint32(j, 0x40000000/4096+1)
				j = append(j, name...)
				j = binary.BigEndian.AppendUint32(j, uint32(len(name)))
				j = binary.BigEndian.AppendUint32(j, sum)
				return append(j, sqliteJournalMagic...)
			})
			return dir
		},
		"a write-ahead log beside it": func(t *testing.T) string {
			dir := hotCatalog(t, nil)
			if err := os.WriteFile(filepath.Join(dir, catalogDBName+"-wal"), []byte("not folded in"), 0o600); err != nil {
				t.Fatal(err)
			}
			return dir
		},
		"a newer version's catalog": func(t *testing.T) string {
			return hotCatalog(t, func(p string) { setMetaRaw(t, p, "schema_version", fmt.Sprint(catalogDBSchemaVersion+1)) })
		},
		"another program's database": func(t *testing.T) string {
			return hotCatalog(t, func(p string) { setMetaRaw(t, p, "format", "something-else") })
		},
		"a damaged catalog": func(t *testing.T) string {
			return hotCatalog(t, func(p string) {
				rewrite(t, p, func(b []byte) []byte {
					for i := 4096; i < len(b); i++ {
						b[i] = 0xA5
					}
					return b
				})
			})
		},
		"a truncated catalog": func(t *testing.T) string {
			dir := hotCatalog(t, nil)
			rewrite(t, filepath.Join(dir, catalogDBName), func(b []byte) []byte { return b[:len(b)-4096] })
			return dir
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := openRefused(t, make(t))
			if !strings.Contains(err.Error(), "(776)") {
				t.Errorf("the refusal is not the one it was: %v", err)
			}
			if !strings.Contains(err.Error(), catalogDBName+"-journal") || !strings.Contains(err.Error(), "Do not delete or move") {
				t.Errorf("the refusal does not say to leave the journal: %v", err)
			}
		})
	}
}

// A catalog file that cannot be written is refused and left alone, and opens once it
// can be.
func TestCatalogJournal_ReadOnlyCatalogIsRefused(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes read-only files")
	}
	dir := hotCatalog(t, nil)
	path := filepath.Join(dir, catalogDBName)
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o600) })
	openRefused(t, dir)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := collectionNames(openEngineStore(t, "sqlite", dir)); strings.Join(got, ",") != "Kept" {
		t.Fatalf("the catalog holds %v", got)
	}
}

// An empty journal, or one SQLite marked finished, is not live: the catalog opens as
// it always did.
func TestCatalogJournal_FinishedJournalsStopNothing(t *testing.T) {
	for name, fn := range map[string]func(j []byte) []byte{
		"empty":    func([]byte) []byte { return nil },
		"finished": func(j []byte) []byte { copy(j, make([]byte, 28)); return j },
	} {
		t.Run(name, func(t *testing.T) {
			dir := hotCatalog(t, nil)
			j := filepath.Join(dir, catalogDBName+"-journal")
			if err := os.WriteFile(j, fn(fileBytes(t, j)), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := collectionNames(openEngineStore(t, "sqlite", dir)); strings.Join(got, ",") != "Kept" {
				t.Fatalf("the catalog holds %v", got)
			}
		})
	}
}
