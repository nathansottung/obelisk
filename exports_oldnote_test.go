package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// An export written before the note was reworded carries the old sentence. Nothing
// reads the note on import, so it still comes in; the new export says the file
// names are listed.
func TestExportImport_OldNoteStillImports(t *testing.T) {
	srcDir := t.TempDir()
	s1, err := openTestStore(t, srcDir)
	if err != nil {
		t.Fatal(err)
	}
	src := initializedTestApp(t, &App{DataDir: srcDir, Store: s1})
	coll := src.Store.AddCollectionKind("Photos", ArchiveSourceless)
	src.Store.UpsertUnionFiles(coll.ID, []unionFile{{RelPath: "a.jpg", Hash: testHash("hashA"), Size: 100, Role: RoleOriginals}})
	exp, err := src.StructureExport(coll.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exp.Note, "file names") {
		t.Errorf("a new export must say it lists file names: %q", exp.Note)
	}
	exp.Note = "This document lists file paths, hashes, and locations — it contains NO file content (no images, no bytes). Safe to email or print; it cannot reconstruct your data, only the knowledge of what should exist and where."
	var old StructureExport
	if err := json.Unmarshal(exportJSON(exp), &old); err != nil {
		t.Fatal(err)
	}
	dstDir := t.TempDir()
	s2, err := openTestStore(t, dstDir)
	if err != nil {
		t.Fatal(err)
	}
	dst := initializedTestApp(t, &App{DataDir: dstDir, Store: s2})
	res, err := dst.ImportStructure(old)
	if err != nil {
		t.Fatalf("an export with the old note must still import: %v", err)
	}
	if res["files"] == nil {
		t.Errorf("import result missing files: %v", res)
	}
}
