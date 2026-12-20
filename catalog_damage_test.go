//go:build !guionly

package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A catalog with an empty record stops a normal start with a reason, on either
// engine, instead of crashing it, and is left as it was.
func TestOpenStore_EmptyRecordIsAnErrorNotACrash(t *testing.T) {
	for _, engine := range []string{"json", "sqlite"} {
		for _, part := range []string{`"burn_queues":[{"id":1,"discs":[null]}]`, `"burn_queues":[null]`, `"chunks":[null]`, `"profiles":[null]`, `"volumes":[null]`} {
			t.Run(engine+" "+part, func(t *testing.T) {
				t.Setenv(catalogEngineEnv, engine)
				dir := t.TempDir()
				path := filepath.Join(dir, "catalog.json")
				raw := []byte(`{"schema_version":9,` + part + `}`)
				if err := os.WriteFile(path, raw, 0o600); err != nil {
					t.Fatal(err)
				}
				defer func() {
					if p := recover(); p != nil {
						t.Fatalf("the start crashed: %v", p)
					}
				}()
				s, err := OpenStore(dir)
				if err == nil {
					s.Close()
					t.Fatal("opened")
				}
				if !strings.Contains(err.Error(), "empty") {
					t.Errorf("reason = %v", err)
				}
				if engine == "json" {
					if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, raw) {
						t.Errorf("catalog.json changed: %s %v", b, err)
					}
				}
				if release, err := acquireDataDir(dir); err != nil {
					t.Errorf("the folder is still held: %v", err)
				} else {
					release()
				}
			})
		}
	}
}

// A write that panics is rolled back, and the next one works, as after an error.
func TestCatalogDBWrite_PanicRollsBack(t *testing.T) {
	d, err := openCatalogDB(filepath.Join(t.TempDir(), "catalog.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	put := func(key string, after func() error) (err error) {
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("panic: %v", p)
			}
		}()
		return d.Write(func(tx *sql.Tx) error {
			if _, err := tx.Exec(`INSERT INTO meta(key, value) VALUES(?, 'x')`, key); err != nil {
				return err
			}
			return after()
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := put("t-panic", func() error { panic("bad record") }); err == nil {
		t.Fatal("the panic was lost")
	}
	if conn, err := d.w.Conn(ctx); err != nil { // the one writer connection is free again
		t.Fatalf("the writer is still busy: %v", err)
	} else {
		conn.Close()
	}
	boom := errors.New("refused")
	if err := put("t-error", func() error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if err := put("t-good", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := d.Read(func(tx *sql.Tx) error {
		return tx.QueryRow(`SELECT group_concat(key) FROM meta WHERE key LIKE 't-%'`).Scan(&got)
	}); err != nil || got != "t-good" {
		t.Fatalf("committed = %q, %v", got, err)
	}
}

// An import that panics closes its staging database and removes it. catalog.json is
// unchanged, and the move works the next time.
func TestCatalogMove_PanicLeavesNoStage(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{"schema_version":9,"collections":[{"id":1,"name":"A"}]}`)
	if err := os.WriteFile(filepath.Join(dir, "catalog.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic was lost")
			}
		}()
		_, _ = migrateCatalogToDB(dir, catalogMigrateOptions{afterImport: func(*sql.DB) error { panic("bad record") }})
	}()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "catalog.json" && e.Name() != dataOwnerFile {
			t.Errorf("left behind: %s", e.Name())
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "catalog.json")); err != nil || !bytes.Equal(b, raw) {
		t.Errorf("catalog.json changed: %s %v", b, err)
	}
	if res, err := migrateCatalogToDB(dir, catalogMigrateOptions{}); err != nil || !res.Moved {
		t.Errorf("the next move: %+v %v", res, err)
	}
}

const (
	damagedDisc  = `{"schema_version":9,"collections":[{"id":1,"name":"A"}],"burn_queues":[{"id":1,"name":"q","discs":[null]}]}`
	repairedDisc = `{"schema_version":9,"collections":[{"id":1,"name":"A"}],"burn_queues":[{"id":1,"name":"q","discs":[]}]}`
)

// startReason starts Obelisk's catalog in dir on engine, as the app does, and returns
// the reason it gives when it refuses, or "".
func startReason(t *testing.T, engine, dir string) string {
	t.Helper()
	t.Setenv(catalogEngineEnv, engine)
	if needed, err := catalogUpgradeNeeded(dir); err != nil {
		t.Fatal(err)
	} else if needed {
		app := &App{DataDir: dir}
		<-app.beginCatalogUpgrade()
		defer app.Shutdown()
		if app.Store == nil {
			return app.swap.upgrade.refusal().Error()
		}
		return ""
	}
	s, err := OpenStore(dir)
	if err != nil {
		return err.Error()
	}
	s.Close()
	return ""
}

// The reason for a damaged catalog names the file and a step that works: each message
// is followed here, on both engines, with and without a daily backup. None sends the
// user to the catalog.json engine, which refuses the same file.
func TestDamagedCatalog_TheAdviceWorks(t *testing.T) {
	for _, engine := range []string{"json", "sqlite"} {
		for _, backup := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s backup %v", engine, backup), func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "catalog.json")
				put := func(name, data string) {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				put("catalog.json", damagedDisc)
				if backup { // the newest holds the same damage: the one before it is good
					put("catalog.json.bak-20260101", repairedDisc)
					put("catalog.json.bak-20260102", damagedDisc)
				}
				mustAdvise := func(want ...string) {
					t.Helper()
					why := startReason(t, engine, dir)
					for _, w := range append(want, path, "disc 1 is empty", "RESTORE_RUNBOOK.md") {
						if !strings.Contains(why, w) {
							t.Errorf("the reason does not say %q: %s", w, why)
						}
					}
					if strings.Contains(why, catalogEngineEnv) {
						t.Errorf("sent to an engine that refuses the file: %s", why)
					}
				}
				if backup {
					mustAdvise("catalog.json.bak-20260102", "the one before it", "exactly this name", "new, empty catalog")
					put("catalog.json", damagedDisc) // as told: the newest, then the one before it
					mustAdvise("catalog.json.bak-20260102", "the one before it")
				} else {
					mustAdvise("no daily backup", "text editor", "null", "comma")
				}
				put("catalog.json", repairedDisc)
				if why := startReason(t, engine, dir); why != "" {
					t.Fatalf("the advice did not work: %s", why)
				}
			})
		}
	}
}

// The same for a catalog database, whose backups are databases.
func TestDamagedCatalog_TheAdviceWorksForADatabase(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "catalog.json"), []byte(repairedDisc), 0o600); err != nil {
		t.Fatal(err)
	}
	if why := startReason(t, "sqlite", dir); why != "" {
		t.Fatal(why)
	}
	path := filepath.Join(dir, catalogDBName)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(path + ".bak-*")
	for _, b := range backups {
		if err := os.Remove(b); err != nil {
			t.Fatal(err)
		}
	}
	d, err := openCatalogDB(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Write(func(tx *sql.Tx) error {
		r, err := tx.Exec(`UPDATE burn_queue SET doc = '{"id":1,"name":"q","discs":[null]}'`)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return fmt.Errorf("changed %d queues", n)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d.Close()

	why := startReason(t, "sqlite", dir)
	for _, w := range []string{path, "disc 1 is empty", "no daily backup", "-init-config", "RESTORE_RUNBOOK.md"} {
		if !strings.Contains(why, w) {
			t.Errorf("the reason does not say %q: %s", w, why)
		}
	}
	if strings.Contains(why, "text editor") || strings.Contains(why, catalogEngineEnv) {
		t.Errorf("a step that cannot work on a database: %s", why)
	}

	if err := os.WriteFile(path+".bak-20260102", good, 0o600); err != nil {
		t.Fatal(err)
	}
	why = startReason(t, "sqlite", dir)
	for _, w := range []string{path + ".bak-20260102", "catalog.db-wal", "catalog.db-shm", "catalog.db-journal", "exactly this name"} {
		if !strings.Contains(why, w) {
			t.Errorf("the reason does not say %q: %s", w, why)
		}
	}
	aside := t.TempDir()
	for _, n := range []string{"catalog.db", "catalog.db-wal", "catalog.db-shm", "catalog.db-journal"} {
		if err := os.Rename(filepath.Join(dir, n), filepath.Join(aside, n)); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	// Started with the copy not in place, catalog.json is only the pointer to it: no
	// engine has a catalog to open, and the same backup is the way back.
	why = startReason(t, "sqlite", dir)
	if !strings.Contains(why, path+".bak-20260102") || strings.Contains(why, catalogEngineEnv) || strings.Contains(why, "still the catalog") {
		t.Errorf("the advice for a missing database: %s", why)
	}
	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if why := startReason(t, "sqlite", dir); why != "" {
		t.Fatalf("the advice did not work: %s", why)
	}
}

// With no daily backup, the catalog.json kept by the move to the database is named,
// and it starts in a new folder as told.
func TestDamagedCatalog_NamesTheKeptCatalogJSON(t *testing.T) {
	dir := t.TempDir()
	kept := filepath.Join(dir, catalogPreSQLite+"9-20260301-000000.000000000")
	for name, data := range map[string]string{
		kept: repairedDisc,
		filepath.Join(dir, catalogPreSQLite+"8-20260201-000000.000000000"): "{}",
		filepath.Join(dir, catalogDBName):                                  "not a database",
	} {
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	why := damagedCatalogHelp(filepath.Join(dir, catalogDBName), errors.New("damaged"))
	if !strings.Contains(why, kept) || !strings.Contains(why, "older") {
		t.Errorf("the kept copy is not named: %s", why)
	}
	fresh := t.TempDir()
	if err := os.WriteFile(filepath.Join(fresh, "catalog.json"), []byte(repairedDisc), 0o600); err != nil {
		t.Fatal(err)
	}
	if why := startReason(t, "sqlite", fresh); why != "" {
		t.Fatalf("the advice did not work: %s", why)
	}
}

func TestDamagedCatalog_FindsBackupsInAnyFolderName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "[Archive] data")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "catalog.json")
	if err := os.WriteFile(path+".bak-20260102", []byte(repairedDisc), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := newestDailyBackup(path); got != path+".bak-20260102" {
		t.Errorf("newest backup = %q", got)
	}
}

// A refused upgrade names the catalog.json engine only when that engine opens the
// file, and it does then.
func TestCatalogUpgrade_JSONEngineAdviceOnlyWhenItWorks(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		opens     bool
	}{
		{"a part this version does not know", `{"schema_version":9,"new_part":1}`, true},
		{"two archives with one ID", `{"schema_version":9,"collections":[{"id":1,"name":"A"},{"id":1,"name":"B"}]}`, true},
		{"cut short", `{"schema_version":9,"collections":[`, false},
		{"no bytes", ``, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "catalog.json"), []byte(tc.raw), 0o600); err != nil {
				t.Fatal(err)
			}
			why := startReason(t, "sqlite", dir)
			if why == "" {
				t.Fatal("upgraded")
			}
			if !tc.opens && (!strings.Contains(why, filepath.Join(dir, "catalog.json")) || !strings.Contains(why, "-init-config")) {
				t.Errorf("no file or next step: %s", why)
			}
			if got := strings.Contains(why, catalogEngineEnv+"=json"); got != tc.opens {
				t.Errorf("names the json engine: %v, want %v: %s", got, tc.opens, why)
			}
			if opened := startReason(t, "json", dir) == ""; opened != tc.opens {
				t.Errorf("the json engine opens it: %v, want %v", opened, tc.opens)
			}
		})
	}
}
