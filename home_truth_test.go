package main

import (
	"sync"
	"testing"
)

// An adopted package on a second PC: no scanned files, one verified copy of a goal of
// two. Home must count the package, not leave the health strip empty.
func TestHome_AdoptedPackageShortOfGoalIsCounted(t *testing.T) {
	app := newHomeApp(t)
	coll := app.Store.AddCollection("Adopted")
	ch := app.Store.AddChunk(Chunk{Name: "P1", CollectionID: coll.ID, Status: "WRITTEN", MediaKind: "HDD", HashAlg: "SHA256", Adopted: true})
	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1"})
	app.Store.RecordCopy(ch, vol.ID, "/x/P1", true)

	d := testValue(app.HomeOverview(nil))
	p := d.Health.Packages
	if p.Goal != 2 || p.Short != 1 || !p.Any() {
		t.Fatalf("one verified copy of two must count as short: %+v", p)
	}
	if len(d.Archives) != 1 || d.Archives[0].Packages != 1 || d.Archives[0].PackagesDue != 1 {
		t.Fatalf("the archive card must show its package: %+v", d.Archives)
	}
}

func TestHome_PackageGroups(t *testing.T) {
	app := newHomeApp(t)
	coll := app.Store.AddCollection("A")
	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1"})
	vol2 := app.Store.AddVolume(Volume{Label: "W", Kind: "HDD", Serial: "S2"})
	mk := func(name string) *Chunk {
		return app.Store.AddChunk(Chunk{Name: name, CollectionID: coll.ID, Status: "WRITTEN", MediaKind: "HDD", HashAlg: "SHA256"})
	}
	mk("none")
	app.Store.RecordCopy(mk("failed"), vol.ID, "/x/f", false)
	ok := mk("ok")
	app.Store.RecordCopy(ok, vol.ID, "/x/o", true)
	app.Store.RecordCopy(ok, vol2.ID, "/x/o2", true)

	p := testValue(app.HomeOverview(nil)).Health.Packages
	if p.NoCopy != 1 || p.Failed != 1 || p.Short != 0 || p.Unchecked != 0 {
		t.Fatalf("groups wrong: %+v", p)
	}
}

// Files with no backup are counted apart from files with fewer copies than the goal.
func TestHome_NoBackupCountedApartFromShortOfGoal(t *testing.T) {
	app := newHomeApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.jpg": "AAA", "b.jpg": "BBB"})
	coll := app.Store.AddCollection("A")
	if _, _, err := app.ScanFolder(coll.ID, src, func(float64, string) {}); err != nil {
		t.Fatal(err)
	}
	h := testValue(app.HomeOverview(nil)).Health
	if h.UnderProtected == 0 || h.NotBackedUp != h.UnderProtected || h.ShortOfGoal != 0 {
		t.Fatalf("before any backup every under-protected file has no backup: %+v", h)
	}
}

func TestHome_LocationsCountsPlacesTypedOnVolumes(t *testing.T) {
	app := newHomeApp(t)
	app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1", Location: "Office shelf"})
	app.Store.AddVolume(Volume{Label: "W", Kind: "HDD", Serial: "S2", Location: " office SHELF "})
	app.Store.AddLocation("Home", false, "")
	d := testValue(app.HomeOverview(nil))
	if d.Totals.Locations != 2 {
		t.Fatalf("locations = %d, want 2 (a typed place counts once)", d.Totals.Locations)
	}
}

// Home must not wait for the per-drive lookup: with volumes registered and nothing
// cached it reports "not known" without probing; with none registered it is known.
func TestHome_OnlineLookupIsNotAwaited(t *testing.T) {
	app := newHomeApp(t)
	onlineProbe.mu.Lock()
	saved, savedAt := onlineProbe.val, onlineProbe.at
	onlineProbe.val = nil
	onlineProbe.mu.Unlock()
	defer func() {
		onlineProbe.mu.Lock()
		onlineProbe.val, onlineProbe.at = saved, savedAt
		onlineProbe.mu.Unlock()
	}()

	if m, known := app.onlineVolumeIDsIfKnown(); !known || len(m) != 0 {
		t.Fatalf("no volumes registered: want known and empty, got %v %v", m, known)
	}
	if got := app.onlineVolumeIDs(); len(got) != 0 {
		t.Fatalf("no volumes registered: the lookup must find nothing, got %v", got)
	}
	app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1"})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, known := app.onlineVolumeIDsIfKnown(); known {
				t.Error("with a volume and nothing cached, the set must not be reported as known")
			}
		}()
	}
	wg.Wait()
}
