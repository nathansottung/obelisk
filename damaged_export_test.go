//go:build !guionly

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A structure export marks a location whose last check failed (in the JSON, the CSV and
// the Markdown), gives it no verified date, and importing it credits no volume with a
// copy there.
func TestDamaged_ExportMarksFailedLocationAndImportSkipsIt(t *testing.T) {
	src, err := openTestStore(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := initializedTestApp(t, &App{DataDir: t.TempDir(), Store: src})
	coll := app.Store.AddCollectionKind("Photos", ArchiveSourceless)
	good := app.Store.AddVolume(Volume{Label: "GOOD", Serial: "SG", Kind: "HDD"})
	bad := app.Store.AddVolume(Volume{Label: "BAD", Serial: "SB", Kind: "HDD"})
	ids, _, _ := app.Store.UpsertUnionFiles(coll.ID, []unionFile{{RelPath: "a.jpg", Hash: testHash("hA"), Size: 10, Role: RoleOriginals}})
	refs := []ChunkFileRef{{FileID: ids[0], RelPath: "a.jpg", SizeBytes: 10, Hash: testHash("hA")}}
	if _, err := app.upsertMirrorChunk(coll.ID, good, "G:/", refs, "mirror"); err != nil {
		t.Fatal(err)
	}
	c, err := app.upsertMirrorChunk(coll.ID, bad, "B:/", refs, "mirror")
	if err != nil {
		t.Fatal(err)
	}
	pass, fail := true, false
	today := time.Now().UTC().Format("2006-01-02")

	app.Store.CreditCopyCheck(c, CopyAt{Path: "B:/", VolumeID: bad.ID}, false, VerifyB)
	_ = fail
	for _, ch := range app.Store.Chunks(0) {
		if copyOn(ch, good.ID) != nil {
			app.Store.CreditCopyCheck(ch, CopyAt{Path: "G:/", VolumeID: good.ID}, pass, VerifyB)
		}
	}
	exp, err := app.StructureExport(coll.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sawBad, sawGood bool
	for _, l := range exp.Files[0].Locations {
		switch l.VolumeLabel {
		case "BAD":
			sawBad = true
			if !l.CheckFailed || l.CheckFailedAt == nil || l.LastVerified != nil {
				t.Errorf("failed location: %+v", l)
			}
		case "GOOD":
			sawGood = true
			if l.CheckFailed || l.LastVerified == nil {
				t.Errorf("good location: %+v", l)
			}
		}
	}
	if !sawBad || !sawGood {
		t.Fatalf("locations: %+v", exp.Files[0].Locations)
	}
	if !strings.Contains(string(StructureCSV(exp)), "last check failed on "+today+"") {
		t.Errorf("the CSV does not mark the failed location: %s", StructureCSV(exp))
	}
	if !strings.Contains(StructureMarkdown(exp), "last check failed on "+today+"") {
		t.Errorf("the Markdown does not mark the failed location")
	}

	// import: only the good volume gets a copy
	var rt StructureExport
	b, _ := json.Marshal(exp)
	if err := json.Unmarshal(b, &rt); err != nil {
		t.Fatal(err)
	}
	dst, _ := openTestStore(t, t.TempDir())
	app2 := initializedTestApp(t, &App{DataDir: t.TempDir(), Store: dst})
	if _, err := app2.ImportStructure(rt); err != nil {
		t.Fatal(err)
	}
	for _, ch := range app2.Store.Chunks(0) {
		for _, cp := range ch.Copies {
			if v := app2.Store.Volume(cp.VolumeID); v != nil && v.Label == "BAD" {
				t.Errorf("the import credited the volume whose last check failed with a copy: %+v", cp)
			}
		}
	}
}
