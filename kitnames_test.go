package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two archives whose names agree in the first 24 characters each get their own
// structure files in the recovery kit; neither overwrites or fails the other.
func TestRecoveryKit_ArchivesSharingShortNameGetOwnFiles(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	names := []string{"Family photos 2019 summer trip A", "Family photos 2019 summer trip B"}
	for i, n := range names {
		coll := app.Store.AddCollection(n)
		fold := app.Store.AddFolder(coll.ID, filepath.Join(t.TempDir(), "src"))
		app.Store.UpsertFile(File{CollectionID: coll.ID, FolderID: fold.ID, RelPath: "only-" + string(rune('a'+i)) + ".txt",
			SizeBytes: 5, HashAlg: "SHA256", Hash: strings.Repeat(string(rune('a'+i)), 64)})
	}
	out := t.TempDir()
	res, err := app.BuildRecoveryKit(out, noProg)
	if err != nil {
		t.Fatal(err)
	}
	kit := res["output_dir"].(string)
	docs := res["structure_docs"].([]string)
	if len(docs) != 2 || docs[0] == docs[1] {
		t.Fatalf("expected two distinct structure files, got %v", docs)
	}
	for i, d := range docs {
		b, err := os.ReadFile(filepath.Join(kit, d))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "only-"+string(rune('a'+i))+".txt") || strings.Contains(string(b), "only-"+string(rune('a'+1-i))+".txt") {
			t.Errorf("%s does not hold exactly its own archive's content", d)
		}
	}
	// the first archive keeps the readable name an older kit used
	if docs[0] != "STRUCTURE-"+safeName(names[0])+".md" {
		t.Errorf("first archive's name changed: %s", docs[0])
	}
}

// Package names of two such archives differ too, so they never share a folder.
func TestArchiveStem_DistinctForSharedPrefix(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	a := app.Store.AddCollection("Family photos 2019 summer trip A")
	b := app.Store.AddCollection("family photos 2019 summer trip B")
	c := app.Store.AddCollection("Wedding")
	sa, sb, sc := app.archiveStem(a), app.archiveStem(b), app.archiveStem(c)
	if sa == sb || strings.EqualFold(sa, sb) {
		t.Errorf("stems clash: %q %q", sa, sb)
	}
	if sa != safeName(a.Name) || sc != safeName(c.Name) {
		t.Errorf("unclashing names must stay as they were: %q %q", sa, sc)
	}
	if again := app.archiveStem(b); again != sb {
		t.Errorf("not stable: %q vs %q", again, sb)
	}
}
