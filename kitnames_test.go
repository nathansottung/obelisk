package main

import (
	"os"
	"path/filepath"
	"strconv"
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

// seedArchive makes an archive holding one small file, ready to plan.
func seedArchive(t *testing.T, app *App, name, rel string, hashCh string) *Collection {
	t.Helper()
	coll := app.Store.AddCollection(name)
	fold := app.Store.AddFolder(coll.ID, filepath.Join(t.TempDir(), "src"))
	app.Store.UpsertFile(File{CollectionID: coll.ID, FolderID: fold.ID, RelPath: rel,
		SizeBytes: 5, HashAlg: "SHA256", Hash: strings.Repeat(hashCh, 64)})
	return coll
}

func assertNewNames(t *testing.T, app *App, want int, names ...string) {
	t.Helper()
	seen := map[string]bool{}
	for _, c := range app.Store.Chunks(0) {
		k := strings.ToLower(c.Name)
		if seen[k] {
			t.Errorf("two packages are named %q", c.Name)
		}
		seen[k] = true
	}
	if len(seen) != want {
		t.Errorf("expected %d distinct package names, got %d", want, len(seen))
	}
}

// planSized cuts a name to 24 and then trims dashes; two names that agree after
// that must still plan to different package names.
func TestPlanSized_NamesNeverClash(t *testing.T) {
	for _, pair := range [][2]string{
		{"Holiday photos 2019 Rom", "Holiday photos 2019 Rom Italy"},
		{"!!!", "COLL"},
		{"Family photos 2019 summer trip A", "Family photos 2019 summer trip B"},
	} {
		app, _ := newTestApp(t, nativeTools(t))
		a := seedArchive(t, app, pair[0], "a.txt", "a")
		b := seedArchive(t, app, pair[1], "b.txt", "b")
		for _, c := range []*Collection{a, b} {
			if _, err := app.planSized(c.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
				t.Fatal(err)
			}
		}
		assertNewNames(t, app, 2)
	}
}

// After the lower archive is removed its packages stay, so the next archive's
// new packages must not take their names.
func TestPackageNames_AfterLowerArchiveRemoved(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	a := seedArchive(t, app, "Family photos 2019 summer trip A", "a.txt", "a")
	b := seedArchive(t, app, "Family photos 2019 summer trip B", "b.txt", "b")
	if _, err := app.planSized(a.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Store.RemoveCollection(a.ID); err != nil {
		t.Fatal(err)
	}
	fold := app.Store.FoldersOf(b.ID)[0]
	app.Store.UpsertFile(File{CollectionID: b.ID, FolderID: fold.ID, RelPath: "more.txt",
		SizeBytes: 5, HashAlg: "SHA256", Hash: strings.Repeat("c", 64)})
	if _, err := app.planSized(b.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
		t.Fatal(err)
	}
	vol := app.Store.AddVolume(Volume{Label: "DISC-1", Kind: "OPTICAL"})
	app.Store.UpsertFile(File{CollectionID: b.ID, FolderID: fold.ID, RelPath: "delta.txt",
		SizeBytes: 5, HashAlg: "SHA256", Hash: strings.Repeat("d", 64)})
	files, _ := collectFiles(app.Store.FilesOf(b.ID))
	if _, _, err := app.planDeltaPackages(b, files, vol, "", "", noProg); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range app.Store.Chunks(0) {
		n++
		_ = c
	}
	assertNewNames(t, app, n)
	// a mirror package of the surviving archive does not take a kept name either
	app.Store.AddChunk(Chunk{Name: "MIRROR-" + safeName(b.Name) + "-V" + strconv.Itoa(vol.ID), Status: "PLANNED"})
	mc, err := app.upsertMirrorChunk(b.ID, vol, t.TempDir(), nil, "mirror")
	if err != nil {
		t.Fatal(err)
	}
	assertNewNames(t, app, n+2)
	if strings.EqualFold(mc.Name, "MIRROR-"+safeName(b.Name)+"-V"+strconv.Itoa(vol.ID)) {
		t.Errorf("mirror package took a name already in use: %s", mc.Name)
	}
}

// A long name that ends in a dash after the cut gets no doubled dash.
func TestArchiveStem_NoDoubleDash(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	a := app.Store.AddCollection("Holiday photos 2019 Rom x")
	b := app.Store.AddCollection("Holiday photos 2019 Rom y")
	_ = a
	if s := app.archiveStem(b); strings.Contains(s, "--") {
		t.Errorf("doubled dash: %s", s)
	}
}

func addNewFile(t *testing.T, app *App, c *Collection, rel, ch string) {
	t.Helper()
	fold := app.Store.FoldersOf(c.ID)[0]
	app.Store.UpsertFile(File{CollectionID: c.ID, FolderID: fold.ID, RelPath: rel,
		SizeBytes: 5, HashAlg: "SHA256", Hash: strings.Repeat(ch, 64)})
}

func chunkNames(app *App, c *Collection) []string {
	var out []string
	for _, k := range app.Store.Chunks(c.ID) {
		out = append(out, k.Name)
	}
	return out
}

// Each archive keeps one series: planning A, B, B, A again never mixes stems.
func TestPlanSized_EachArchiveKeepsOneSeries(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	a := seedArchive(t, app, "Family photos 2019 summer trip A", "a.txt", "a")
	b := seedArchive(t, app, "Family photos 2019 summer trip B", "b.txt", "b")
	plan := func(c *Collection) {
		t.Helper()
		if _, err := app.planSized(c.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
			t.Fatal(err)
		}
	}
	plan(a)
	plan(b)
	addNewFile(t, app, b, "b2.txt", "e")
	plan(b)
	addNewFile(t, app, a, "a2.txt", "f")
	plan(a)
	wantA := []string{"Family-photos-2019-summe-C0001", "Family-photos-2019-summe-C0002"}
	wantB := []string{"Family-photos-2019-sum_2-C0001", "Family-photos-2019-sum_2-C0002"}
	if got := chunkNames(app, a); strings.Join(got, ",") != strings.Join(wantA, ",") {
		t.Errorf("A: %v want %v", got, wantA)
	}
	if got := chunkNames(app, b); strings.Join(got, ",") != strings.Join(wantB, ",") {
		t.Errorf("B: %v want %v", got, wantB)
	}
	// the kit file name uses the stem of the packages
	if s := app.archiveStem(b); !strings.HasPrefix(chunkNames(app, b)[0], s+"-C") {
		t.Errorf("kit stem %q is not the package stem of %v", s, chunkNames(app, b))
	}
	if s := app.archiveStem(a); !strings.HasPrefix(chunkNames(app, a)[0], s+"-C") {
		t.Errorf("kit stem %q is not the package stem of %v", s, chunkNames(app, a))
	}
}

// An archive that already has plain-stem packages (made by an earlier version)
// keeps that series even though a lower archive shares the stem.
func TestPlanSized_OldSeriesIsKept(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	seedArchive(t, app, "Family photos 2019 summer trip A", "a.txt", "a")
	b := seedArchive(t, app, "Family photos 2019 summer trip B", "b.txt", "b")
	app.Store.AddChunk(Chunk{CollectionID: b.ID, Name: "Family-photos-2019-summe-C0001", Status: "PLANNED"})
	addNewFile(t, app, b, "b2.txt", "e")
	if _, err := app.planSized(b.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
		t.Fatal(err)
	}
	got := chunkNames(app, b)
	if len(got) != 2 || got[1] != "Family-photos-2019-summe-C0002" {
		t.Errorf("old series not kept: %v", got)
	}
}

// An older version gave only B packages with the plain stem. A (lower ID, no
// packages) must not join that series: its packages and kit file take -<id>.
func TestPlanSized_UpgradeKeepsSeriesApart(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	a := seedArchive(t, app, "Family photos 2019 summer trip A", "a.txt", "a")
	b := seedArchive(t, app, "Family photos 2019 summer trip B", "b.txt", "b")
	app.Store.AddChunk(Chunk{CollectionID: b.ID, Name: "Family-photos-2019-summe-C0001", Status: "PLANNED"})
	app.Store.AddChunk(Chunk{CollectionID: b.ID, Name: "Family-photos-2019-summe-C0002", Status: "PLANNED"})
	if _, err := app.planSized(a.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
		t.Fatal(err)
	}
	if got := chunkNames(app, a); len(got) != 1 || got[0] != "Family-photos-2019-sum_1-C0001" {
		t.Errorf("A: %v", got)
	}
	if s := app.archiveStem(a); s != "Family-photos-2019-sum_1" {
		t.Errorf("A kit stem %q", s)
	}
	// B keeps its plain series
	addNewFile(t, app, b, "b2.txt", "e")
	if _, err := app.planSized(b.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
		t.Fatal(err)
	}
	if got := chunkNames(app, b); got[len(got)-1] != "Family-photos-2019-summe-C0003" {
		t.Errorf("B: %v", got)
	}
	// the mirror path too
	b2 := seedArchive(t, app, "Other mirror archive one", "m.txt", "m")
	_ = b2
	vol := app.Store.AddVolume(Volume{Label: "D1", Kind: "HDD"})
	app.Store.AddChunk(Chunk{CollectionID: b.ID, Name: "MIRROR-Family-photos-2019-summe-V9", Status: "PLANNED"})
	if n := app.mirrorPackageName(a, a.ID, vol.ID, ""); n != "MIRROR-Family-photos-2019-sum_1-V"+strconv.Itoa(vol.ID) {
		t.Errorf("mirror name %s", n)
	}
}

// With mixed stems, an archive that has a package under its kit stem uses it.
func TestPlanSized_KitStemWinsOverLatest(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	seedArchive(t, app, "Family photos 2019 summer trip A", "a.txt", "a")
	b := seedArchive(t, app, "Family photos 2019 summer trip B", "b.txt", "b")
	app.Store.AddChunk(Chunk{CollectionID: b.ID, Name: "Family-photos-2019-sum_2-C0001", Status: "PLANNED"})
	app.Store.AddChunk(Chunk{CollectionID: b.ID, Name: "Family-photos-2019-summe-C0002", Status: "PLANNED"})
	addNewFile(t, app, b, "b2.txt", "e")
	if _, err := app.planSized(b.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
		t.Fatal(err)
	}
	if got := chunkNames(app, b); got[len(got)-1] != "Family-photos-2019-sum_2-C0003" {
		t.Errorf("B: %v", got)
	}
}

// The id form never equals another archive's plain stem: "Photos" (1), "photos"
// (2) and "Photos 2" (3) all build a kit and plan, in any order, in three series.
func TestPackageNames_IDFormNeverMeetsAPlainStem(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	a := seedArchive(t, app, "Photos", "a.txt", "a")
	b := seedArchive(t, app, "photos", "b.txt", "b")
	c := seedArchive(t, app, "Photos 2", "c.txt", "c")
	for _, x := range []*Collection{c, b, a} {
		if _, err := app.planSized(x.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]string{}
	for _, x := range []*Collection{a, b, c} {
		names := chunkNames(app, x)
		if len(names) != 1 {
			t.Fatalf("%s: %v", x.Name, names)
		}
		stem := strings.TrimSuffix(names[0], "-C0001")
		if prev, dup := seen[strings.ToLower(stem)]; dup {
			t.Errorf("%s and %s share the series %s", prev, x.Name, stem)
		}
		seen[strings.ToLower(stem)] = x.Name
		if app.archiveStem(x) != stem {
			t.Errorf("%s: kit stem %q, package stem %q", x.Name, app.archiveStem(x), stem)
		}
	}
	res, err := app.BuildRecoveryKit(t.TempDir(), noProg)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(res["structure_docs"].([]string)); n != 3 {
		t.Errorf("expected 3 structure files, got %d", n)
	}
}

// "Photos 3" (id 1), "Photos" (2) and a later "photos" (id 3): the later one
// takes the id form and does not meet "Photos-3".
func TestPackageNames_LaterArchiveDoesNotMeetNumberedName(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	a := seedArchive(t, app, "Photos 3", "a.txt", "a")
	b := seedArchive(t, app, "Photos", "b.txt", "b")
	c := seedArchive(t, app, "photos", "c.txt", "c")
	for _, x := range []*Collection{c, b, a} {
		if _, err := app.planSized(x.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
			t.Fatal(err)
		}
	}
	assertNewNames(t, app, 3)
	if got := chunkNames(app, a); len(got) != 1 || got[0] != "Photos-3-C0001" {
		t.Errorf("Photos 3 shares a series: %v", got)
	}
	if _, err := app.BuildRecoveryKit(t.TempDir(), noProg); err != nil {
		t.Fatal(err)
	}
}

// Removing a lower archive that had no packages does not change a kit name that
// its packages already use.
func TestArchiveStem_KeptWhenLowerArchiveRemoved(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	a := seedArchive(t, app, "Family photos 2019 summer trip A", "a.txt", "a")
	b := seedArchive(t, app, "Family photos 2019 summer trip B", "b.txt", "b")
	if _, err := app.planSized(b.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
		t.Fatal(err)
	}
	before := app.archiveStem(b)
	if _, err := app.Store.RemoveCollection(a.ID); err != nil {
		t.Fatal(err)
	}
	if after := app.archiveStem(b); after != before {
		t.Errorf("kit stem changed from %q to %q", before, after)
	}
}

// A name with the id added stays within the disc label limit: a package name is
// at most 30 characters (C) or 32 (INC), also for large ids, and two such
// archives never share a name.
func TestPackageNames_IDFormStaysWithinDiscLabel(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	long := "Family photos 2019 summer trip "
	var arch []*Collection
	for len(app.Store.Collections()) < 11 {
		app.Store.AddCollection("filler " + strconv.Itoa(len(app.Store.Collections())))
	}
	arch = append(arch, seedArchive(t, app, long+"A", "a.txt", "a")) // id 12
	arch = append(arch, seedArchive(t, app, long+"B", "b.txt", "b"))
	for len(app.Store.Collections()) < 122 {
		app.Store.AddCollection("filler " + strconv.Itoa(len(app.Store.Collections())))
	}
	arch = append(arch, seedArchive(t, app, long+"C", "c.txt", "c")) // id 123
	seen := map[string]bool{}
	for _, c := range arch {
		if _, err := app.planSized(c.ID, "CUSTOM", 1, 5, false, "", false); err != nil {
			t.Fatal(err)
		}
		vol := app.Store.AddVolume(Volume{Label: "DISC-" + strconv.Itoa(c.ID), Kind: "OPTICAL"})
		addNewFile(t, app, c, "delta.txt", "d")
		files, _ := collectFiles(app.Store.FilesOf(c.ID))
		if _, _, err := app.planDeltaPackages(c, files, vol, "", "", noProg); err != nil {
			t.Fatal(err)
		}
		for _, k := range app.Store.Chunks(c.ID) {
			limit := 30
			if strings.Contains(k.Name, "-INC") {
				limit = 32
			}
			if len(k.Name) > limit {
				t.Errorf("%s is %d characters, limit %d", k.Name, len(k.Name), limit)
			}
			if seen[strings.ToLower(k.Name)] {
				t.Errorf("%s is used twice", k.Name)
			}
			seen[strings.ToLower(k.Name)] = true
			if !strings.HasPrefix(k.Name, app.archiveStem(c)+"-") {
				t.Errorf("kit stem %q is not the stem of %s", app.archiveStem(c), k.Name)
			}
		}
	}
}
