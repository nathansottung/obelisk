//go:build !guionly

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoverPortableCatalogAcrossEngines(t *testing.T) {
	for _, engine := range []string{"sqlite", "json"} {
		t.Run(engine, func(t *testing.T) {
			t.Setenv(catalogEngineEnv, engine)
			app := abTestApp(t)
			abPopulate(t, app)
			holdBatch(app.Store)
			app.Store.AddCollection("Pending")
			var portable bytes.Buffer
			if err := app.Store.writePortableCatalog(&portable); err != nil {
				t.Fatal(err)
			}
			work := t.TempDir()
			from := filepath.Join(work, "snapshot.json")
			if err := os.WriteFile(from, portable.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, target := range []string{"sqlite", "json"} {
				t.Run(target, func(t *testing.T) {
					dir := filepath.Join(work, target)
					args := []string{"-from", from, "-sha256", sha256Hex(portable.Bytes()), "-data", dir}
					if err := runCatalogRecovery(context.Background(), args, io.Discard, io.Discard); err != nil {
						t.Fatal(err)
					}
					if err := runCatalogRecovery(context.Background(), args, io.Discard, io.Discard); err == nil {
						t.Fatal("recovery accepted an existing data folder")
					}
					s := openEngineStore(t, target, dir)
					if got := strings.Join(collectionNames(s), ","); got != "Backup Me,Pending" {
						t.Fatalf("recovered archives = %q", got)
					}
					if n := len(testFiles(t, s.AllFiles())); n != 2 {
						t.Fatalf("recovered files = %d, want 2", n)
					}
					if v := s.Volumes(); len(v) != 1 || v[0].Serial != "SERIAL-XYZ-123" {
						t.Fatalf("recovered volume identity = %+v", v)
					}
				})
			}
		})
	}
}

func TestRecoverPortableCatalogRejectsBeforeCreatingFolder(t *testing.T) {
	work := t.TempDir()
	from := filepath.Join(work, "snapshot.json")
	for _, tc := range []struct {
		name, contents, digest, message string
	}{
		{"mismatch", `{"schema_version":9}`, strings.Repeat("0", 64), "does not match"},
		{"newer", `{"schema_version":1000}`, "", "unsupported portable catalog schema"},
		{"malformed", `{"schema_version":`, "", "read portable catalog"},
		{"duplicate", `{"schema_version":9,"schema_version":9}`, "", "twice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(from, []byte(tc.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			digest := tc.digest
			if digest == "" {
				digest = sha256Hex([]byte(tc.contents))
			}
			dest := filepath.Join(work, tc.name)
			err := runCatalogRecovery(context.Background(), []string{"-from", from, "-sha256", digest, "-data", dest}, io.Discard, io.Discard)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("recovery error = %v, want %q", err, tc.message)
			}
			if _, err := os.Stat(dest); !os.IsNotExist(err) {
				t.Fatalf("recovery touched the destination: %v", err)
			}
		})
	}
}

func TestCheckPortableCatalog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "portable.json")
	raw := []byte(`{"schema_version":9,"collections":[]}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-check", "-from", path, "-sha256", sha256Hex(raw)}
	var out bytes.Buffer
	if err := runCatalogRecovery(context.Background(), args, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "passed checksum and schema checks") {
		t.Fatalf("check output: %s", out.String())
	}
	if err := runCatalogRecovery(context.Background(), append(args, "-data", filepath.Join(dir, "target")), io.Discard, io.Discard); err == nil {
		t.Fatal("check accepted a recovery destination")
	}
	if err := os.WriteFile(path, append(raw, ' '), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runCatalogRecovery(context.Background(), args, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("modified export check returned %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "portable.json" {
		t.Fatalf("check wrote recovery state: %v, %v", entries, err)
	}
}
