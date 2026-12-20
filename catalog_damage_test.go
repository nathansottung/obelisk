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
