//go:build !guionly

package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func vk(id int, kind string) *Volume { return &Volume{ID: id, Kind: kind} }

// A drive of unknown kind (OTHER) is not a kind of media of its own: HDD + OTHER is
// one known kind, never "2 kinds". With no known kind they count as one.
func TestPackages_UnknownKindIsNotAKind(t *testing.T) {
	vols := map[int]*Volume{1: vk(1, "HDD"), 2: vk(2, "OTHER"), 3: vk(3, "OTHER"), 4: vk(4, "SSD"), 5: vk(5, "TAPE"), 6: vk(6, "")}
	ok := okp()
	now := time.Now()
	has := func(ids ...int) fileDims {
		c := &Chunk{}
		for _, id := range ids {
			c.Copies = append(c.Copies, Copy{VolumeID: id, VerifyOK: ok, LastVerifiedAt: &now})
		}
		two := &Profile{RequiredCopies: 2, RequiredDistinctMediaKinds: 2, VerifyDueMonths: 12}
		d := dimsFromCopies(chunkPhysCopies(c, vols, nil), two)
		return d
	}
	two := &Profile{RequiredCopies: 2, RequiredDistinctMediaKinds: 2, VerifyDueMonths: 12}
	cases := []struct {
		ids   []int
		kinds int
	}{{[]int{1, 2}, 1}, {[]int{2, 3}, 1}, {[]int{1, 4}, 2}, {[]int{5, 2}, 1}, {[]int{2, 6}, 1}, {[]int{1, 2, 4}, 2}}
	for _, tc := range cases {
		if d := has(tc.ids...); d.kinds != tc.kinds {
			t.Errorf("volumes %v: %d kinds, want %d", tc.ids, d.kinds, tc.kinds)
		}
	}
	if st := statusFor(two, has(1, 2)); st == StatusComplete {
		t.Errorf("a hard drive and a drive of unknown kind read as %s for 2 kinds", st)
	}
	one := &Profile{RequiredCopies: 2, RequiredDistinctMediaKinds: 1, VerifyDueMonths: 12}
	if st := statusFor(one, has(2, 3)); st != StatusComplete {
		t.Errorf("two unknown drives meet a goal of one kind: %s", st)
	}
}

// The kind of a registered volume can be set, only to a real kind, and the count
// of kinds follows it.
func TestPackages_SetVolumeKind(t *testing.T) {
	app := newSetupApp(t)
	v := app.Store.AddVolume(Volume{Label: "FOUND", Kind: "OTHER"})
	if _, err := app.Store.SetVolumeKind(v.ID, "floppy"); err == nil {
		t.Error("a kind that is not one of the list must be refused")
	}
	if got := app.Store.Volume(v.ID).Kind; got != "OTHER" {
		t.Errorf("a refused kind changed the volume: %s", got)
	}
	if _, err := app.Store.SetVolumeKind(999, "HDD"); err == nil {
		t.Error("an unknown volume must be refused")
	}
	if _, err := app.Store.SetVolumeKind(app.Store.EnsureUnregistered().ID, "HDD"); err == nil {
		t.Error("the (unregistered) volume stands for no drive")
	}
	for in, want := range map[string]string{"Flash drive": "FLASH", "hdd": "HDD", "Disc": "OPTICAL"} {
		got, err := app.Store.SetVolumeKind(v.ID, in)
		if err != nil || got.Kind != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
}

// The three places that count a spanned set agree, whatever the order of the copies:
// repeated volumes in a set do not matter, and a set counts only if it shares no
// volume with one already counted.
func TestPackages_SpannedSetsShareNoVolume(t *testing.T) {
	set := func(v ...int) (s []Segment) {
		for _, x := range v {
			s = append(s, Segment{VolumeID: x, Status: "VERIFIED"})
		}
		return
	}
	vols := map[int]*Volume{1: vk(1, "HDD"), 2: vk(2, "HDD"), 3: vk(3, "HDD"), 4: vk(4, "HDD")}
	cases := []struct {
		name string
		sets [][]Segment
		want int
	}{
		{"repeats in a set", [][]Segment{set(1, 1, 2), set(1, 2)}, 1},
		{"sharing one tape", [][]Segment{set(1, 2), set(2, 3)}, 1},
		{"one volume repeated", [][]Segment{set(1, 1), set(1, 1, 1)}, 1},
		{"apart", [][]Segment{set(1, 2), set(3, 4)}, 2},
		{"a chain", [][]Segment{set(1, 2), set(2, 3), set(3, 4)}, 2},
	}
	for _, tc := range cases {
		perms := [][]int{{0}, {0, 1}, {1, 0}}
		if len(tc.sets) == 3 {
			perms = [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
		} else if len(tc.sets) == 2 {
			perms = [][]int{{0, 1}, {1, 0}}
		}
		for _, p := range perms {
			c := &Chunk{Spanned: true}
			for _, i := range p {
				c.Copies = append(c.Copies, Copy{VolumeID: tc.sets[i][0].VolumeID, VerifyOK: okp(), Segments: tc.sets[i]})
			}
			if got := c.VerifiedCopyCount(); got != tc.want {
				t.Errorf("%s order %v: count %d, want %d", tc.name, p, got, tc.want)
			}
			if got := len(chunkPhysCopies(c, vols, nil)); got != tc.want {
				t.Errorf("%s order %v: protection counts %d, want %d", tc.name, p, got, tc.want)
			}
		}
	}
	// a plain copy on a tape's volume shares it
	c := &Chunk{Copies: []Copy{{VolumeID: 1, VerifyOK: okp()}, {VolumeID: 1, VerifyOK: okp(), Segments: set(1, 2)}}}
	if got := c.VerifiedCopyCount(); got != 1 {
		t.Errorf("a plain copy and a set on one volume: %d", got)
	}
}

// Two discs burned and read back right are two places, each on a volume of its own.
func TestPackages_TwoBurnedDiscsAreTwoCopies(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "TWO-DISCS", false)
	disc := t.TempDir()
	cfg := mustConfig(t, app)
	cfg.BurnCommand = `xorriso -outdev /dev/sr0 -volid "{LABEL}" -map "{SRC}" / -commit`
	cfg.BurnVerifyMount = disc
	if err := writeConfigForTest(app, cfg); err != nil {
		t.Fatal(err)
	}
	prev := runBurnProgram
	runBurnProgram = func([]string) error { copyFolderFiles(t, c.StagedDir, disc, all); return nil }
	t.Cleanup(func() { runBurnProgram = prev })
	for i := 0; i < 2; i++ {
		q := app.Store.AddBurnQueue(BurnQueue{Name: fmt.Sprint("Q", i), MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: c.ID, Status: "PENDING"}}})
		if _, err := app.BurnNext(q.ID, noProg); err != nil {
			t.Fatalf("burn %d: %v", i, err)
		}
	}
	got := app.Store.Chunk(c.ID)
	if n := got.VerifiedCopyCount(); n != 2 {
		t.Errorf("two good discs count as %d: %+v", n, got.Copies)
	}
	for _, cp := range got.Copies {
		if v := app.Store.Volume(cp.VolumeID); v == nil || v.Kind != "OPTICAL" || strings.Contains(v.Label, "unregistered") {
			t.Errorf("a burned disc sits on %+v", v)
		}
	}
}

// A docked volume and an imported one are recorded with the kind the system gave, or
// as unknown; never as a hard drive by default.
func TestPackages_DockedAndImportedVolumeKind(t *testing.T) {
	old := destFactsOf
	t.Cleanup(func() { destFactsOf = old })
	destFactsOf = func(string) destFacts { return destFacts{} }
	app := dockApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	coll := app.Store.AddCollection("Photos")
	if _, _, err := app.ScanFolder(coll.ID, src, noProg); err != nil {
		t.Fatal(err)
	}
	ds, err := app.StartDockSession([]int{coll.ID})
	if err != nil {
		t.Fatal(err)
	}
	d := t.TempDir()
	writeTree(t, d, map[string]string{"a.txt": "alpha\n"})
	if _, err := app.IngestDrive(ds.ID, d, "SER-K", "SER-K", "", "", false, noProg); err != nil {
		t.Fatal(err)
	}
	if v := app.Store.VolumeBySerial("SER-K"); v == nil || v.Kind != "OTHER" {
		t.Errorf("a docked drive of unknown kind: %+v", v)
	}
	destFactsOf = func(string) destFacts { return destFacts{Removable: true} }
	d2 := t.TempDir()
	writeTree(t, d2, map[string]string{"a.txt": "alpha\n"})
	if _, err := app.IngestDrive(ds.ID, d2, "SER-F", "SER-F", "", "", false, noProg); err != nil {
		t.Fatal(err)
	}
	if v := app.Store.VolumeBySerial("SER-F"); v == nil || v.Kind != "FLASH" {
		t.Errorf("a docked removable drive: %+v", v)
	}
}

// A volume imported from a structure export with no kind, or from a plan export, is
// unknown (OTHER), not a hard drive; a kind the export names is kept.
func TestPackages_ImportedVolumeKind(t *testing.T) {
	app := newSetupApp(t)
	exp := StructureExport{Format: structureFormat, Version: 1, Archive: "Imp", Kind: ArchiveSourceless,
		Volumes: []ExportVolumeRef{{Label: "NOKIND", Serial: "S1"}, {Label: "TAPEY", Serial: "S2", Kind: "TAPE"}}}
	if _, err := app.ImportStructure(exp); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, v := range app.Store.Volumes() {
		kinds[v.Label] = v.Kind
	}
	if kinds["NOKIND"] != "OTHER" || kinds["TAPEY"] != "TAPE" {
		t.Errorf("imported kinds: %v", kinds)
	}
}
