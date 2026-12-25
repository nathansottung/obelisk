//go:build !guionly

package main

import (
	"fmt"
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

// burnFixture burns one package to "discs", each its own folder, through BurnNextOn.
func burnFixture(t *testing.T) (*App, *Chunk, func(bv BurnVolume) error) {
	t.Helper()
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "TWO-DISCS", false)
	cfg := mustConfig(t, app)
	cfg.BurnCommand = `xorriso -outdev /dev/sr0 -volid "{LABEL}" -map "{SRC}" / -commit`
	var disc string
	prev := runBurnProgram
	runBurnProgram = func([]string) error {
		if disc != "" {
			copyFolderFiles(t, c.StagedDir, disc, all)
		}
		return nil
	}
	t.Cleanup(func() { runBurnProgram = prev })
	n := 0
	return app, c, func(bv BurnVolume) error {
		n++
		disc = t.TempDir() // one folder per disc
		cfg.BurnVerifyMount = disc
		if err := writeConfigForTest(app, cfg); err != nil {
			t.Fatal(err)
		}
		q := app.Store.AddBurnQueue(BurnQueue{Name: fmt.Sprint("Q", n), MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: c.ID, Status: "PENDING"}}})
		_, err := app.BurnNextOn(q.ID, bv, noProg)
		return err
	}
}

// Discs burned without a volume of their own are recorded on "(unregistered)" and count
// as one copy, because they cannot be told apart. No volume is made for them.
func TestPackages_UnlabelledDiscsCountAsOne(t *testing.T) {
	app, c, burn := burnFixture(t)
	before := len(app.Store.Volumes())
	for i := 0; i < 2; i++ {
		if err := burn(BurnVolume{}); err != nil {
			t.Fatal(err)
		}
	}
	got := app.Store.Chunk(c.ID)
	if n := got.VerifiedCopyCount(); n != 1 {
		t.Errorf("two unlabelled discs count as %d: %+v", n, got.Copies)
	}
	if len(got.Copies) != 2 {
		t.Errorf("both burns are on record: %d", len(got.Copies))
	}
	if after := len(app.Store.Volumes()); after > before+1 { // only "(unregistered)" may appear
		t.Errorf("volumes grew from %d to %d", before, after)
	}
}

// A disc given a new volume of its own is its own place; the volume is made once the
// burn is done. Two burns onto one volume count once, a rewritable disc burned twice
// included.
func TestPackages_DiscsWithTheirOwnVolume(t *testing.T) {
	app, c, burn := burnFixture(t)
	for _, l := range []string{"DISC-A", "DISC-B"} {
		if err := burn(BurnVolume{New: &Volume{Label: l, Kind: "OPTICAL"}}); err != nil {
			t.Fatal(err)
		}
	}
	if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 2 {
		t.Errorf("two discs with a volume each count as %d", n)
	}
	one := app.Store.AddVolume(Volume{Label: "RW-DISC", Kind: "OPTICAL"})
	for i := 0; i < 2; i++ {
		if err := burn(BurnVolume{ID: one.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if n := app.Store.Chunk(c.ID).VerifiedCopyCount(); n != 3 {
		t.Errorf("a disc burned twice onto one volume counts once more, not twice: %d", n)
	}
}

// A volume the person named is not left behind by a burn that failed, and a volume
// that does not exist is refused before anything is burned.
func TestPackages_FailedBurnLeavesNoVolume(t *testing.T) {
	app, c, burn := burnFixture(t)
	named := BurnVolume{New: &Volume{Label: "NEVER", Kind: "OPTICAL"}}
	made := func() (ids []int) {
		for _, v := range app.Store.Volumes() {
			if v.Label == "NEVER" {
				ids = append(ids, v.ID)
			}
		}
		return ids
	}
	before := len(app.Store.Volumes())
	for what, err := range map[string]error{
		"a burn that failed":        fmt.Errorf("the burner is empty"),
		"a burn that never started": &burnNotStarted{fmt.Errorf("the burner is not there")},
	} {
		runBurnProgram = func([]string) error { return err }
		if err := burn(named); err == nil {
			t.Fatalf("%s should have failed", what)
		}
		if ids := made(); len(ids) != 0 {
			t.Fatalf("%s left volumes %v", what, ids)
		}
	}
	// Burned and not read back: kept on the volume named, unverified and not counted.
	runBurnProgram = func([]string) error { return nil } // burns, but nothing is on the disc to read back
	if err := burn(named); err == nil {
		t.Fatal("an unreadable disc should have failed")
	}
	ids := made()
	if len(ids) != 1 {
		t.Fatalf("want the one named volume, got %v", ids)
	}
	ch := app.Store.Chunk(c.ID)
	on := 0
	for _, cp := range ch.Copies {
		if cp.VolumeID == ids[0] {
			on++
			if cp.VerifyOK != nil {
				t.Errorf("the disc was not read, but its copy says %v", *cp.VerifyOK)
			}
		}
	}
	if on != 1 || ch.VerifiedCopyCount() != 0 {
		t.Errorf("%d copies on the volume, %d counted", on, ch.VerifiedCopyCount())
	}
	if after := len(app.Store.Volumes()); after > before+2 {
		t.Errorf("volumes grew from %d to %d", before, after)
	}
	if err := burn(BurnVolume{ID: 9999}); err == nil {
		t.Error("a volume that does not exist must be refused")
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

// A file kept by two packages: a mirror on volume 1 and a spanned set on volumes 1 and
// 2. They share volume 1, so the file has one place, whatever the order, and does not
// read COMPLETE for 2 copies.
func TestPackages_FileCopiesShareNoVolumeAcrossPackages(t *testing.T) {
	now := time.Now()
	vols := map[int]*Volume{1: vk(1, "HDD"), 2: vk(2, "HDD"), 3: vk(3, "SSD")}
	mirror := &Chunk{Copies: []Copy{{VolumeID: 1, VerifyOK: okp(), LastVerifiedAt: &now}}}
	set := &Chunk{Spanned: true, VerifiedAt: &now, Copies: []Copy{{VolumeID: 1, VerifyOK: okp(),
		Segments: []Segment{{VolumeID: 1, Status: "VERIFIED"}, {VolumeID: 2, Status: "VERIFIED"}}}}}
	other := &Chunk{Copies: []Copy{{VolumeID: 3, VerifyOK: okp(), LastVerifiedAt: &now}}}
	merge := func(cs ...*Chunk) map[string]physCopy {
		m := map[string]physCopy{}
		for _, c := range cs {
			for k, pc := range chunkPhysCopies(c, vols, nil) {
				m[k] = pc
			}
		}
		return m
	}
	prof := &Profile{RequiredCopies: 2, RequiredDistinctMediaKinds: 1, VerifyDueMonths: 12}
	for _, order := range [][]*Chunk{{mirror, set}, {set, mirror}} {
		d := dimsFromCopies(merge(order...), prof)
		if d.copies != 1 || statusFor(prof, d) == StatusComplete {
			t.Errorf("a mirror and a set that share a volume: %d copies, %s", d.copies, statusFor(prof, d))
		}
	}
	if d := dimsFromCopies(merge(mirror, set, other), prof); d.copies != 2 {
		t.Errorf("a third package on its own volume is a second place: %d", d.copies)
	}
}

// A kind that cannot be saved is not left set, and what is returned is a copy.
func TestPackages_SetVolumeKindUndoneWhenNotSaved(t *testing.T) {
	app := newSetupApp(t)
	v := app.Store.AddVolume(Volume{Label: "FOUND", Kind: "OTHER"})
	got, err := app.Store.SetVolumeKind(v.ID, "HDD")
	if err != nil || got.Kind != "HDD" {
		t.Fatal(got, err)
	}
	got.Kind = "TAPE" // the caller's copy is its own
	if app.Store.Volume(v.ID).Kind != "HDD" {
		t.Error("the returned volume is the stored one")
	}
	app.Store.mu.Lock()
	app.Store.held = "a restore"
	app.Store.mu.Unlock()
	if _, err := app.Store.SetVolumeKind(v.ID, "SSD"); err == nil {
		t.Error("a held catalog cannot save the change")
	}
	if k := app.Store.Volume(v.ID).Kind; k != "HDD" {
		t.Errorf("an unsaved change was kept: %s", k)
	}
	app.Store.mu.Lock()
	app.Store.held = ""
	app.Store.mu.Unlock()
}
