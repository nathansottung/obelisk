//go:build !guionly

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// runCatalogRecovery installs a portable export into a new data folder. The
// normal startup path opens it or imports it to SQLite, depending on the engine.
func runCatalogRecovery(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("recover-catalog", flag.ContinueOnError)
	flags.SetOutput(stderr)
	from := flags.String("from", "", "portable catalog JSON file")
	expected := flags.String("sha256", "", "SHA-256 recorded when the catalog was exported")
	dest := flags.String("data", "", "new data folder to create")
	check := flags.Bool("check", false, "validate the portable catalog without creating a data folder")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *from == "" || *expected == "" || *check == (*dest != "") || flags.NArg() != 0 {
		return fmt.Errorf("usage: obelisk recover-catalog -from <catalog.json> -sha256 <digest> (-check | -data <new folder>)")
	}

	want, err := hex.DecodeString(*expected)
	if err != nil || len(want) != sha256.Size {
		return fmt.Errorf("provide the export's 64-character SHA-256 digest")
	}
	info, err := os.Stat(*from)
	if err != nil {
		return fmt.Errorf("open portable catalog: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("the portable catalog must be a regular file")
	}
	raw, err := os.ReadFile(*from)
	if err != nil {
		return fmt.Errorf("read portable catalog: %w", err)
	}
	if sha256Hex(raw) != hex.EncodeToString(want) {
		return fmt.Errorf("portable catalog SHA-256 does not match the export digest")
	}
	var c catalog
	if err := decodeCatalogJSON(raw, &c); err != nil {
		return fmt.Errorf("read portable catalog: %w", err)
	}
	if c.SchemaVersion < 1 || c.SchemaVersion > currentSchemaVersion {
		return fmt.Errorf("unsupported portable catalog schema %d", c.SchemaVersion)
	}
	if err := checkCatalogJSONKeys(raw); err != nil {
		return err
	}

	if *check {
		fmt.Fprintf(stdout, "Portable catalog passed checksum and schema checks (schema %d).\n", c.SchemaVersion)
		return nil
	}

	dir := filepath.Clean(*dest)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fmt.Errorf("recovery requires a new data folder: %w", err)
	}
	release, err := acquireDataDir(dir)
	if err != nil {
		return fmt.Errorf("own recovery data folder: %w", err)
	}
	defer release()

	path := filepath.Join(dir, "catalog.json")
	stage, err := writeStage(path, raw, 0o600)
	if err != nil {
		return fmt.Errorf("stage recovered catalog: %w", err)
	}
	defer func() { _ = removeStage(stage) }()
	if err := publishAbsent(stage, path); err != nil {
		return fmt.Errorf("publish recovered catalog: %w", err)
	}
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("catalog was published at %s but the directory sync failed: %w", path, err)
	}
	fmt.Fprintf(stdout, "Recovered catalog at %s\nStart Obelisk with -data %q -init-config to open it.\n", path, dir)
	return nil
}
