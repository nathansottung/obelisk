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
	ires, err := app2.ImportStructure(rt)
	if err != nil {
		t.Fatal(err)
	}
	if ires["credited_locations"] != 1 || ires["uncredited_locations"] != 1 || !strings.Contains(ires["credit_note"].(string), "older version cannot tell a failed copy apart") {
		t.Errorf("the import result does not say what was credited: %v", ires)
	}
	listed := false
	for _, ch := range app2.Store.Chunks(0) {
		for _, cp := range ch.Copies {
			v := app2.Store.Volume(cp.VolumeID)
			if v == nil {
				continue
			}
			switch v.Label {
			case "BAD":
				listed = true
				if cp.VerifyOK != nil || cp.LastVerifiedAt != nil || ch.VerifiedCopyCount() != 0 {
					t.Errorf("the import credited the volume whose last check failed with a copy: %+v", cp)
				}
			case "GOOD":
				if cp.VerifyOK == nil || !*cp.VerifyOK {
					t.Errorf("the volume with a verified date lost its credit: %+v", cp)
				}
			}
		}
	}
	if !listed {
		t.Error("the failed location is not listed at all")
	}
	// an old export has no way to say a copy failed: a location with no verified date is not credited
	rt.Files[0].Locations[0].LastVerified, rt.Files[0].Locations[0].CheckFailed = nil, false
	dst2, _ := openTestStore(t, t.TempDir())
	app3 := initializedTestApp(t, &App{DataDir: t.TempDir(), Store: dst2})
	if _, err := app3.ImportStructure(rt); err != nil {
		t.Fatal(err)
	}
	for _, ch := range app3.Store.Chunks(0) {
		if n := ch.VerifiedCopyCount(); n > 1 {
			t.Errorf("more copies credited than locations with a verified date: %d", n)
		}
	}
}

// A file's search answer dates a failed copy as failed, not as verified.
func TestDamaged_SearchRowDatesAFailedCopy(t *testing.T) {
	st, err := openTestStore(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := initializedTestApp(t, &App{DataDir: t.TempDir(), Store: st})
	coll := app.Store.AddCollectionKind("Photos", ArchiveSourceless)
	vol := app.Store.AddVolume(Volume{Label: "V", Serial: "S", Kind: "HDD"})
	ids, _, _ := app.Store.UpsertUnionFiles(coll.ID, []unionFile{{RelPath: "a.jpg", Hash: testHash("hS"), Size: 10, Role: RoleOriginals}})
	c, err := app.upsertMirrorChunk(coll.ID, vol, "V:/", []ChunkFileRef{{FileID: ids[0], RelPath: "a.jpg", SizeBytes: 10, Hash: testHash("hS")}}, "mirror")
	if err != nil {
		t.Fatal(err)
	}
	app.Store.CreditCopyCheck(c, CopyAt{Path: "V:/", VolumeID: vol.ID}, false, VerifyB)
	rows, err := app.Store.Search(SearchQuery{CollectionID: coll.ID, Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("search: %v %v", err, rows)
	}
	copies, _ := rows[0]["copies"].([]map[string]any)
	if len(copies) != 1 {
		t.Fatalf("copies: %v", rows[0])
	}
	if at, _ := copies[0]["last_verified_at"].(*time.Time); at != nil {
		t.Errorf("a failed copy is dated as verified: %v", at)
	}
	if copies[0]["check_failed"] != true || copies[0]["check_failed_at"] == nil {
		t.Errorf("a failed copy is not marked: %v", copies[0])
	}
}
