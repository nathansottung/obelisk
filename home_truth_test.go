//go:build !guionly

package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func homeTruthBool(v bool) *bool { return &v }

// homeCopy is a current copy on a drive; ok nil means not checked yet.
func homeCopy(vol int, ok *bool) Copy { return Copy{VolumeID: vol, VerifyOK: ok} }

// The package groups, in the order they are decided: a failed copy first.
func TestHome_PackageGroupsTable(t *testing.T) {
	sup := homeCopy(9, homeTruthBool(true))
	sup.Superseded = true
	cases := []struct {
		name     string
		chunk    Chunk
		arch     homeArch
		settings int
		retired  bool
		want     HomePackageHealth // only the counts and the goal fields that matter
	}{
		{"meets goal", Chunk{Copies: []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true))}}, homeArch{}, 2, false, HomePackageHealth{}},
		{"no copy", Chunk{}, homeArch{}, 2, false, HomePackageHealth{NoCopy: 1}},
		{"retired archive is ignored", Chunk{}, homeArch{}, 2, true, HomePackageHealth{}},
		{"only a superseded copy is no copy", Chunk{Copies: []Copy{sup}}, homeArch{}, 2, false, HomePackageHealth{NoCopy: 1}},
		{"unchecked", Chunk{Copies: []Copy{homeCopy(1, nil)}}, homeArch{}, 2, false, HomePackageHealth{Unchecked: 1}},
		{"one checked of two", Chunk{Copies: []Copy{homeCopy(1, homeTruthBool(true))}}, homeArch{}, 2, false, HomePackageHealth{Short: 1}},
		{"failed alone", Chunk{Copies: []Copy{homeCopy(1, homeTruthBool(false))}}, homeArch{}, 2, false, HomePackageHealth{Failed: 1}},
		{"failed plus one good of two is failed", Chunk{Copies: []Copy{homeCopy(1, homeTruthBool(false)), homeCopy(2, homeTruthBool(true))}}, homeArch{}, 2, false, HomePackageHealth{Failed: 1}},
		{"failed plus two good is an old failure, not a red one", Chunk{Copies: []Copy{homeCopy(1, homeTruthBool(false)), homeCopy(2, homeTruthBool(true)), homeCopy(3, homeTruthBool(true))}}, homeArch{}, 2, false, HomePackageHealth{FailedOld: 1}},
		{"a failed superseded copy does not count", Chunk{Copies: []Copy{func() Copy { c := homeCopy(1, homeTruthBool(false)); c.Superseded = true; return c }(), homeCopy(2, homeTruthBool(true)), homeCopy(3, homeTruthBool(true))}}, homeArch{}, 2, false, HomePackageHealth{}},
		{"mirror, archive has files, checked: not short", Chunk{Mirror: true, Copies: []Copy{homeCopy(1, homeTruthBool(true))}}, homeArch{Files: 5}, 2, false, HomePackageHealth{}},
		{"mirror, archive has files, unchecked", Chunk{Mirror: true, Copies: []Copy{homeCopy(1, nil)}}, homeArch{Files: 5}, 2, false, HomePackageHealth{Unchecked: 1}},
		{"mirror, archive has files, failed", Chunk{Mirror: true, Copies: []Copy{homeCopy(1, homeTruthBool(false))}}, homeArch{Files: 5}, 2, false, HomePackageHealth{Failed: 1}},
		{"mirror, no files, one drive of two", Chunk{Mirror: true, Copies: []Copy{homeCopy(1, homeTruthBool(true))}}, homeArch{}, 2, false, HomePackageHealth{Short: 1}},
		{"no files: copies met but the profile wants another kind", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true))}}, homeArch{PkgStatus: map[int]string{5: StatusPartial}, PkgMissing: map[int]string{5: "a second media kind"}}, 2, false, HomePackageHealth{NotMet: 1}},
		{"no files: profile fully met", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true))}}, homeArch{PkgStatus: map[int]string{5: StatusComplete}}, 2, false, HomePackageHealth{}},
		{"no files: out of policy", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true))}}, homeArch{PkgStatus: map[int]string{5: StatusOutOfPolicy}}, 2, false, HomePackageHealth{NotMet: 1}},
		{"no files: mirrors on two drives but the profile wants offsite", Chunk{ID: 5, Mirror: true, Copies: []Copy{homeCopy(1, homeTruthBool(true))}}, homeArch{MirrorStatus: StatusPartial}, 1, false, HomePackageHealth{NotMet: 1}},
		{"fourth copy failed and the profile is not met: red, not calm", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(false)), homeCopy(2, homeTruthBool(true)), homeCopy(3, homeTruthBool(true)), homeCopy(4, homeTruthBool(true))}}, homeArch{PkgStatus: map[int]string{5: StatusPartial}}, 2, false, HomePackageHealth{Failed: 1}},
		{"failed copy and the good copies are overdue: red, not calm", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(false)), homeCopy(2, homeTruthBool(true)), homeCopy(3, homeTruthBool(true))}}, homeArch{Files: 3, PkgStatus: map[int]string{5: StatusOutOfPolicy}}, 2, false, HomePackageHealth{Failed: 1}},
		{"failed copy on the same drive as a good copy: red, not calm", Chunk{Copies: []Copy{homeCopy(1, homeTruthBool(false)), homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true))}}, homeArch{}, 2, false, HomePackageHealth{Failed: 1}},
		{"failed copy on another drive, profile met: calm", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(false)), homeCopy(2, homeTruthBool(true)), homeCopy(3, homeTruthBool(true))}}, homeArch{Files: 3, FilesMet: true, PkgStatus: map[int]string{5: StatusComplete}}, 2, false, HomePackageHealth{FailedOld: 1}},
		// Archives with files: the files decide.
		{"files not met but the package's own good copies meet the profile: calm", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true)), homeCopy(3, homeTruthBool(false))}}, homeArch{Files: 3, FilesMet: false, PkgStatus: map[int]string{5: StatusComplete}}, 2, false, HomePackageHealth{FailedOld: 1}},
		{"files met: a package's failed copy on another drive is calm", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true)), homeCopy(3, homeTruthBool(false))}}, homeArch{Files: 3, FilesMet: true, Covered: map[int]bool{5: true}, PkgStatus: map[int]string{5: StatusPartial}}, 2, false, HomePackageHealth{FailedOld: 1}},
		{"files not met: the same failed copy stays red", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true)), homeCopy(3, homeTruthBool(false))}}, homeArch{Files: 3, FilesMet: false, PkgStatus: map[int]string{5: StatusPartial}}, 2, false, HomePackageHealth{Failed: 1}},
		{"files met: a dead mirror is calm", Chunk{Mirror: true, Copies: []Copy{homeCopy(4, homeTruthBool(false))}}, homeArch{Files: 3, FilesMet: true, Covered: map[int]bool{0: true}}, 2, false, HomePackageHealth{FailedOld: 1}},
		{"files met but the package holds more than the files cover: red", Chunk{ID: 5, Mirror: true, Copies: []Copy{homeCopy(4, homeTruthBool(false))}}, homeArch{Files: 3, FilesMet: true}, 2, false, HomePackageHealth{Failed: 1}},
		{"files not met: a dead mirror stays red", Chunk{Mirror: true, Copies: []Copy{homeCopy(4, homeTruthBool(false))}}, homeArch{Files: 3}, 2, false, HomePackageHealth{Failed: 1}},
		{"files met but the failed copy shares a drive with a good one: red", Chunk{Copies: []Copy{homeCopy(1, homeTruthBool(false)), homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true))}}, homeArch{Files: 3, FilesMet: true}, 2, false, HomePackageHealth{Failed: 1}},
		{"no files: an unmet profile keeps a failed copy red even if FilesMet were set", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(false)), homeCopy(2, homeTruthBool(true)), homeCopy(3, homeTruthBool(true))}}, homeArch{FilesMet: true, PkgStatus: map[int]string{5: StatusPartial}}, 2, false, HomePackageHealth{Failed: 1}},
		{"overdue check as the only reason is left to verify-due", Chunk{ID: 5, Copies: []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true))}}, homeArch{PkgStatus: map[int]string{5: StatusOutOfPolicy}, PkgMissing: map[int]string{5: "a new check"}, PkgOverdueOnly: map[int]bool{5: true}}, 2, false, HomePackageHealth{}},
		{"custom goal from the profile", Chunk{Copies: []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true))}}, homeArch{ProfileCopies: 3}, 2, false, HomePackageHealth{Short: 1, Goal: 3, GoalFrom: "profile"}},
		{"settings goal when the profile asks for less", Chunk{Copies: []Copy{homeCopy(1, homeTruthBool(true))}}, homeArch{ProfileCopies: 1}, 2, false, HomePackageHealth{Short: 1, Goal: 2, GoalFrom: "settings"}},
	}
	for _, c := range cases {
		c.chunk.CollectionID = 1
		got, per := homePackageHealth([]*Chunk{&c.chunk}, map[int]bool{1: c.retired}, c.settings, map[int]homeArch{1: c.arch})
		if got.NoCopy != c.want.NoCopy || got.Failed != c.want.Failed || got.FailedOld != c.want.FailedOld || got.NotMet != c.want.NotMet || got.Unchecked != c.want.Unchecked || got.Short != c.want.Short {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
		if c.want.Goal != 0 && (got.Goal != c.want.Goal || got.GoalFrom != c.want.GoalFrom) {
			t.Errorf("%s: goal %d from %q, want %d from %q", c.name, got.Goal, got.GoalFrom, c.want.Goal, c.want.GoalFrom)
		}
		if due := per[1].Due; !c.retired && due != got.NoCopy+got.Failed+got.Unchecked+got.NotMet+got.Short {
			t.Errorf("%s: card says %d to look at, health says %+v", c.name, due, got)
		}
	}
}

// A mirror in an archive with no files is judged by distinct drives, not by one record.
func TestHome_MirrorsWithoutFilesAreJudgedByDrives(t *testing.T) {
	m := func(vol int) *Chunk {
		return &Chunk{CollectionID: 1, Mirror: true, Copies: []Copy{homeCopy(vol, homeTruthBool(true))}}
	}
	arch := map[int]homeArch{1: {}}
	if h, _ := homePackageHealth([]*Chunk{m(1), m(2)}, nil, 2, arch); h.Any() {
		t.Fatalf("two drives hold checked mirrors, goal 2: %+v", h)
	}
	if h, _ := homePackageHealth([]*Chunk{m(1), m(1)}, nil, 2, arch); h.Short != 2 {
		t.Fatalf("two mirrors on one drive are one drive: %+v", h)
	}
}

func TestHome_AdoptedPackageShortOfGoalIsCounted(t *testing.T) {
	app := newHomeApp(t)
	coll := app.Store.AddCollection("Adopted")
	ch := app.Store.AddChunk(Chunk{Name: "P1", CollectionID: coll.ID, Status: "WRITTEN", MediaKind: "HDD", HashAlg: "SHA256", Adopted: true})
	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1"})
	app.Store.RecordCopy(ch, vol.ID, "/x/P1", true)

	d := testValue(app.HomeOverview(nil))
	p := d.Health.Packages
	// The default profile asks for three copies, more than the Settings goal of two.
	if p.Short != 1 || p.Goal != 3 || p.GoalFrom != "profile" || !p.Any() {
		t.Fatalf("one checked copy must count as short, against the profile goal: %+v", p)
	}
	if len(d.Archives) != 1 || d.Archives[0].Packages != 1 || d.Archives[0].PackagesDue != 1 || d.Archives[0].PackageGoal != 3 {
		t.Fatalf("the archive card must show its package and goal: %+v", d.Archives)
	}
}

// File counts: no backup, backup that does not meet the profile, out of policy, and a
// file with no profile and no copy (which has no backup).
func TestHome_FileCounts(t *testing.T) {
	app := newHomeApp(t)
	st := app.Store
	coll := st.AddCollection("A")
	fo := st.AddFolder(coll.ID, "/srv/a")
	vol := st.AddVolume(Volume{Label: "HD", Kind: "HDD"})
	prof := st.AddProfile(Profile{Name: "Tape only", RequiredCopies: 1, RequiredDistinctMediaKinds: 1, MediaKindsAllowed: []string{"TAPE"}, VerifyDueMonths: 12})
	if err := st.SetAssignment(coll.ID, "/srv/a/tapeonly", prof.ID); err != nil {
		t.Fatal(err)
	}
	partial := st.UpsertFile(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: "p.nef", SizeBytes: 1})
	st.UpsertFile(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: "none1.nef", SizeBytes: 1})
	st.UpsertFile(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: "none2.nef", SizeBytes: 1})
	oop := st.UpsertFile(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: "tapeonly/o.nef", SizeBytes: 1})
	ch := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "C1", Status: "WRITTEN", Files: []ChunkFileRef{{FileID: partial.ID}, {FileID: oop.ID}}})
	st.RecordCopy(ch, vol.ID, "/x/C1", true)

	// A second archive with no profile at all.
	c2 := st.AddCollection("B")
	f2 := st.AddFolder(c2.ID, "/srv/b")
	if err := st.SetAssignment(c2.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	st.UpsertFile(File{CollectionID: c2.ID, FolderID: f2.ID, RelPath: "u-none.nef", SizeBytes: 1})
	un := st.UpsertFile(File{CollectionID: c2.ID, FolderID: f2.ID, RelPath: "u-copy.nef", SizeBytes: 1})
	ch2 := st.AddChunk(Chunk{CollectionID: c2.ID, Name: "C2", Status: "WRITTEN", Files: []ChunkFileRef{{FileID: un.ID}}})
	st.RecordCopy(ch2, vol.ID, "/x/C2", true)

	h := testValue(app.HomeOverview(nil)).Health
	if h.NotBackedUp != 3 {
		t.Errorf("no backup: got %d, want 3 (two with a profile, one without)", h.NotBackedUp)
	}
	if h.GoalNotMet != 1 {
		t.Errorf("backup that does not meet the profile: got %d, want 1", h.GoalNotMet)
	}
	if h.OutOfPolicy != 1 {
		t.Errorf("out of policy: got %d, want 1", h.OutOfPolicy)
	}
	if h.Unassigned != 1 {
		t.Errorf("no profile but a copy: got %d, want 1", h.Unassigned)
	}
	if h.UnderProtected != 5 {
		t.Errorf("under-protected total: got %d, want 5", h.UnderProtected)
	}
}

func TestHome_NoBackupCountedApartFromGoalNotMet(t *testing.T) {
	app := newHomeApp(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.jpg": "AAA", "b.jpg": "BBB"})
	coll := app.Store.AddCollection("A")
	if _, _, err := app.ScanFolder(coll.ID, src, func(float64, string) {}); err != nil {
		t.Fatal(err)
	}
	h := testValue(app.HomeOverview(nil)).Health
	if h.NotBackedUp != 2 || h.GoalNotMet != 0 || h.OutOfPolicy != 0 || h.UnderProtected != 2 {
		t.Fatalf("before any backup every file has no backup: %+v", h)
	}
}

func TestHome_LocationsCountsPlacesTypedOnVolumes(t *testing.T) {
	app := newHomeApp(t)
	app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1", Location: "Office shelf"})
	app.Store.AddVolume(Volume{Label: "W", Kind: "HDD", Serial: "S2", Location: " office SHELF "})
	app.Store.AddLocation("Home", false, "")
	if d := testValue(app.HomeOverview(nil)); d.Totals.Locations != 2 {
		t.Fatalf("locations = %d, want 2 (a typed place counts once)", d.Totals.Locations)
	}
}

// resetProbe clears the cached lookup and puts the real hooks back when the test ends.
// The hooks sit behind an atomic pointer, so a lookup still running cannot race this.
func resetProbe(t *testing.T) {
	t.Helper()
	orig, to := hooks.Load(), onlineProbeTimeout.Load() // orig may be nil: the real hooks
	clear := func() {
		onlineProbe.mu.Lock()
		onlineProbe.val, onlineProbe.inflight = nil, nil
		onlineProbe.mu.Unlock()
	}
	clear()
	t.Cleanup(func() { hooks.Store(orig); onlineProbeTimeout.Store(to); clear() })
}

// setHooks replaces some of the lookup's system calls for the rest of the test.
func setHooks(change func(h *homeHooks)) {
	h := *homeHooksNow()
	change(&h)
	hooks.Store(&h)
}

func getJSON(t *testing.T, url string, into any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		t.Fatal(err)
	}
}

// /api/home answers while the drive lookup is blocked, says it is pending, and the
// lookup runs one at a time however many ask for it.
func TestHome_HTTPDoesNotWaitForTheDriveLookup(t *testing.T) {
	resetProbe(t)
	app := newHomeApp(t)
	app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1"})
	release := make(chan struct{})
	var calls, running, maxRunning atomic.Int32
	setHooks(func(h *homeHooks) {
		h.probe = func(*App) onlineResult {
			calls.Add(1)
			n := running.Add(1)
			for {
				m := maxRunning.Load()
				if n <= m || maxRunning.CompareAndSwap(m, n) {
					break
				}
			}
			<-release
			running.Add(-1)
			return onlineResult{IDs: map[int]bool{}}
		}
	})
	mux := http.NewServeMux()
	api(mux, app)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	answered := make(chan HomeData, 1)
	go func() {
		var d HomeData
		getJSON(t, ts.URL+"/api/home", &d)
		answered <- d
	}()
	select {
	case d := <-answered:
		if !d.Totals.OnlinePending || d.Totals.VolumesOnline != 0 || d.Totals.VolumesSnapshot != 0 {
			t.Fatalf("Home must say the lookup is pending and claim nothing: %+v", d.Totals)
		}
		if d.Totals.VolumesKnown != 1 {
			t.Fatalf("known volumes: %+v", d.Totals)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("/api/home waited for the blocked drive lookup")
	}
	if calls.Load() != 0 {
		t.Fatalf("/api/home ran the lookup itself: %d", calls.Load())
	}

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var o homeOnline
			getJSON(t, ts.URL+"/api/home/online", &o)
		}()
	}
	time.Sleep(300 * time.Millisecond)
	if running.Load() != 1 {
		t.Fatalf("exactly one lookup must be running while it is blocked, got %d", running.Load())
	}
	close(release)
	wg.Wait()
	if maxRunning.Load() != 1 || calls.Load() != 1 {
		t.Fatalf("lookups ran %d at once, %d in all; want one lookup shared", maxRunning.Load(), calls.Load())
	}
}

// A lookup that hangs is cut off and reported as unsure. No second lookup starts beside
// it, and once it is older than the limit nobody waits for it again. When it finally
// answers, the answer is kept, but it counts as unsure because it took too long.
func TestHome_HungLookupIsCutOffNoSecondBesideIt(t *testing.T) {
	resetProbe(t)
	app := newHomeApp(t)
	app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1"})
	onlineProbeTimeout.Store(int64(time.Second))
	hang := make(chan struct{})
	var calls atomic.Int32
	setHooks(func(h *homeHooks) {
		h.probe = func(*App) onlineResult { calls.Add(1); <-hang; return onlineResult{IDs: map[int]bool{7: true}} }
	})
	start := time.Now()
	o := app.homeOnlineCounts()
	if time.Since(start) > 3*time.Second || !o.Unsure || o.VolumesOnline != 0 {
		t.Fatalf("a hung lookup must be cut off and reported as unsure: %+v after %v", o, time.Since(start))
	}
	// The lookup is now older than the limit: a new caller is answered at once.
	start = time.Now()
	if o = app.homeOnlineCounts(); !o.Unsure || calls.Load() != 1 || time.Since(start) > 500*time.Millisecond {
		t.Fatalf("a caller must not wait for a lookup that is already over the limit: %+v, %d lookups, %v", o, calls.Load(), time.Since(start))
	}
	close(hang) // the late answer arrives
	deadline := time.Now().Add(3 * time.Second)
	for {
		if r, ok := onlineFresh(); ok {
			if !r.IDs[7] || !r.Unsure() {
				t.Fatalf("the late answer must be kept and count as unsure: %+v", r)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the late answer was dropped")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if o = app.homeOnlineCounts(); o.VolumesOnline != 1 || !o.Unsure || calls.Load() != 1 {
		t.Fatalf("the next caller should read the kept, unsure answer: %+v, %d lookups", o, calls.Load())
	}
}

func TestHome_UnidentifiedDrivesMakeTheAnswerUnsure(t *testing.T) {
	resetProbe(t)
	app := newHomeApp(t)
	app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1"})
	setHooks(func(h *homeHooks) {
		h.probe = func(*App) onlineResult { return onlineResult{IDs: map[int]bool{}, Unidentified: 2} }
	})
	if o := app.homeOnlineCounts(); !o.Unsure {
		t.Fatalf("drives that could not be identified must make the answer unsure: %+v", o)
	}
	// Once known, /api/home carries the same doubt.
	mux := http.NewServeMux()
	api(mux, app)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	var d HomeData
	getJSON(t, ts.URL+"/api/home", &d)
	if d.Totals.OnlinePending || !d.Totals.OnlineUnsure {
		t.Fatalf("known but unsure: %+v", d.Totals)
	}
}

// With no volume registered the lookup is skipped and the answer is known at once.
func TestHome_NoVolumesNoLookup(t *testing.T) {
	resetProbe(t)
	app := newHomeApp(t)
	setHooks(func(h *homeHooks) {
		h.probe = func(*App) onlineResult { t.Error("lookup ran with no volume registered"); return onlineResult{} }
		h.mounts = func() []MountInfo { t.Error("drives were looked up with no volume registered"); return nil }
	})
	if r, known := app.onlineResultIfKnown(); !known || len(r.IDs) != 0 {
		t.Fatalf("no volumes: want known and empty: %+v %v", r, known)
	}
	if r := app.lookupOnlineVolumes(); len(r.IDs) != 0 || r.Unsure() {
		t.Fatalf("no volumes: %+v", r)
	}
	app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1"})
	if _, known := app.onlineResultIfKnown(); known {
		t.Fatal("with a volume and nothing cached, the set must not be reported as known")
	}
}

// The lookup matches drives to volumes by identity and counts the ones it cannot read.
func TestHome_LookupCountsUnidentifiedDrives(t *testing.T) {
	resetProbe(t)
	app := newHomeApp(t)
	v := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1", PartitionID: "P1"})
	setHooks(func(h *homeHooks) {
		h.mounts = func() []MountInfo { return []MountInfo{{Path: "X"}, {Path: "Y"}, {Path: "Z"}} }
		h.identity = func(p string) (DeviceIdentity, error) {
			switch p {
			case "X":
				return DeviceIdentity{Serial: "S1", Partition: "P1"}, nil
			case "Y":
				return DeviceIdentity{}, errors.New("cannot read")
			}
			return DeviceIdentity{}, nil // no serial, no partition
		}
	})
	r := app.lookupOnlineVolumes()
	if !r.IDs[v.ID] || len(r.IDs) != 1 || r.Unidentified != 2 || !r.Unsure() {
		t.Fatalf("lookup: %+v", r)
	}
}

// A Settings goal of 4 is what Home judges packages by when the profile asks for less.
func TestHome_SettingsGoalOfFourIsUsed(t *testing.T) {
	app := newHomeApp(t)
	if _, err := app.SaveConfig(map[string]any{"required_copies": 4}); err != nil {
		t.Fatal(err)
	}
	coll := app.Store.AddCollection("A")
	ch := app.Store.AddChunk(Chunk{Name: "P1", CollectionID: coll.ID, Status: "WRITTEN", MediaKind: "HDD", HashAlg: "SHA256"})
	for i, kind := range []string{"HDD", "TAPE", "HDD"} {
		v := app.Store.AddVolume(Volume{Label: "V" + string(rune('A'+i)), Kind: kind, Serial: "S" + string(rune('A'+i))})
		app.Store.RecordCopy(ch, v.ID, "/x/P1", true)
	}
	d := testValue(app.HomeOverview(nil))
	p := d.Health.Packages
	if p.Short != 1 || p.Goal != 4 || p.GoalFrom != "settings" {
		t.Fatalf("three checked copies of a Settings goal of four: %+v", p)
	}
	if len(d.Archives) != 1 || d.Archives[0].PackageGoal != 4 || d.Archives[0].GoalFrom != "settings" {
		t.Fatalf("the card must carry the goal: %+v", d.Archives)
	}
}

// An archive with packages and no files: copies can meet the count while the profile
// still wants another media kind or offsite. Home must not call that meeting the goal.
func TestHome_FilelessArchiveIsJudgedByTheWholeProfile(t *testing.T) {
	app := newHomeApp(t)
	coll := app.Store.AddCollection("Adopted")
	ch := app.Store.AddChunk(Chunk{Name: "P1", CollectionID: coll.ID, Status: "WRITTEN", MediaKind: "HDD", HashAlg: "SHA256", Adopted: true})
	// Three checked copies on three HDDs, all onsite: the default profile wants two kinds and one offsite.
	for _, l := range []string{"A", "B", "C"} {
		v := app.Store.AddVolume(Volume{Label: l, Kind: "HDD", Serial: "S" + l})
		app.Store.RecordCopy(ch, v.ID, "/x/P1", true)
	}
	d := testValue(app.HomeOverview(nil))
	if p := d.Health.Packages; p.NotMet != 1 {
		t.Fatalf("three onsite HDD copies do not meet 3-2-1: %+v", p)
	}
	// Add a tape copy offsite: now the profile is met.
	tape := app.Store.AddVolume(Volume{Label: "T", Kind: "TAPE", Serial: "ST", Offsite: true})
	app.Store.RecordCopy(ch, tape.ID, "/x/P1", true)
	if p := testValue(app.HomeOverview(nil)).Health.Packages; p.Any() {
		t.Fatalf("a package that meets 3-2-1 must not be flagged: %+v", p)
	}
}

func TestHome_NotMetSaysWhatIsMissing(t *testing.T) {
	c := &Chunk{ID: 5, CollectionID: 1, Copies: []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true)), homeCopy(3, homeTruthBool(true))}}
	arch := map[int]homeArch{1: {PkgStatus: map[int]string{5: StatusPartial}, PkgMissing: map[int]string{5: "a second media kind, an offsite copy"}}}
	h, _ := homePackageHealth([]*Chunk{c}, nil, 2, arch)
	if h.NotMet != 1 || h.Short != 0 || h.NotMetWhy != "a second media kind, an offsite copy" {
		t.Fatalf("three of three checked copies with a profile that wants more: %+v", h)
	}
}

// Three checked copies on one kind and onsite, against the default profile: Home names
// what is missing instead of calling it "fewer copies".
func TestHome_FilelessNotMetNamesTheMissingPieces(t *testing.T) {
	app := newHomeApp(t)
	coll := app.Store.AddCollection("Adopted")
	ch := app.Store.AddChunk(Chunk{Name: "P1", CollectionID: coll.ID, Status: "WRITTEN", MediaKind: "HDD", HashAlg: "SHA256", Adopted: true})
	for _, l := range []string{"A", "B", "C"} {
		v := app.Store.AddVolume(Volume{Label: l, Kind: "HDD", Serial: "S" + l})
		app.Store.RecordCopy(ch, v.ID, "/x/P1", true)
	}
	p := testValue(app.HomeOverview(nil)).Health.Packages
	if p.NotMet != 1 || p.Short != 0 {
		t.Fatalf("not met, not short: %+v", p)
	}
	if !p.NotMetAdd {
		t.Fatalf("a missing kind of media and offsite need another copy: %+v", p)
	}
	for _, want := range []string{"kind of media", "offsite"} {
		if !strings.Contains(p.NotMetWhy, want) {
			t.Fatalf("what is missing should mention %q: %q", want, p.NotMetWhy)
		}
	}
}

func TestHome_NotMetJoinsDistinctReasonsAndSaysWhetherACopyHelps(t *testing.T) {
	two := []Copy{homeCopy(1, homeTruthBool(true)), homeCopy(2, homeTruthBool(true))}
	mk := func(id int) *Chunk { return &Chunk{ID: id, CollectionID: 1, Copies: two} }
	arch := map[int]homeArch{1: {
		PkgStatus:  map[int]string{5: StatusPartial, 6: StatusPartial, 7: StatusOutOfPolicy},
		PkgMissing: map[int]string{5: "another kind of media, an offsite copy", 6: "an offsite copy", 7: "one copy is on media the profile does not allow"},
		PkgAdds:    map[int]bool{5: true, 6: true},
	}}
	h, _ := homePackageHealth([]*Chunk{mk(5), mk(6), mk(7)}, nil, 2, arch)
	if h.NotMet != 3 || h.NotMetWhy != "another kind of media, an offsite copy, one copy is on media the profile does not allow" || !h.NotMetAdd {
		t.Fatalf("reasons: %+v", h)
	}
	// Only a disallowed medium: no advice to write another copy.
	arch = map[int]homeArch{1: {PkgStatus: map[int]string{7: StatusOutOfPolicy}, PkgMissing: map[int]string{7: "one copy is on media the profile does not allow"}}}
	if h, _ = homePackageHealth([]*Chunk{mk(7)}, nil, 2, arch); h.NotMet != 1 || h.NotMetAdd {
		t.Fatalf("a disallowed medium is not fixed by another copy: %+v", h)
	}
}

func TestHome_ProfileMissingWords(t *testing.T) {
	cases := []struct {
		p       Profile
		d       fileDims
		want    string
		addCopy bool
		overdue bool
	}{
		{Profile{RequiredCopies: 3, RequiredDistinctMediaKinds: 2, RequiredOffsiteCopies: 1}, fileDims{copies: 3, kinds: 1}, "a second kind of media, an offsite copy", true, false},
		{Profile{RequiredCopies: 1, RequiredDistinctMediaKinds: 3}, fileDims{copies: 3, kinds: 2, offsite: 9}, "another kind of media", true, false},
		{Profile{RequiredCopies: 1}, fileDims{copies: 3, stale: true}, "a re-check, because a check is overdue", false, true},
		{Profile{RequiredCopies: 1}, fileDims{copies: 3, disallowed: true}, "one copy is on media the profile does not allow", false, false},
		{Profile{RequiredCopies: 1}, fileDims{copies: 3, disallowed: true, stale: true}, "one copy is on media the profile does not allow, a re-check, because a check is overdue", false, false},
	}
	for _, c := range cases {
		got, add, only := profileMissing(&c.p, c.d)
		if got != c.want || add != c.addCopy || only != c.overdue {
			t.Errorf("%+v: got %q add=%v overdueOnly=%v, want %q add=%v overdueOnly=%v", c.d, got, add, only, c.want, c.addCopy, c.overdue)
		}
	}
}

// Archives with files: the files decide whether a failed copy is calm. Built the way the
// owner's cases are: a package, mirrors and drives of different kinds.
func TestHome_FailedCopyInAnArchiveWithFiles(t *testing.T) {
	build := func(withOffsiteMirror bool) HomePackageHealth {
		app := newHomeApp(t)
		st := app.Store
		co := st.AddCollection("X")
		fo := st.AddFolder(co.ID, "/srv/a")
		f := st.UpsertFile(File{CollectionID: co.ID, FolderID: fo.ID, RelPath: "a.nef", SizeBytes: 1, Hash: strings.Repeat("cd", 32)})
		ref := ChunkFileRef{FileID: f.ID, RelPath: "a.nef", SizeBytes: 1, Hash: f.Hash}
		vol := func(l, kind string, off bool) *Volume {
			return st.AddVolume(Volume{Label: l, Kind: kind, Serial: "S" + l, Offsite: off})
		}
		d0, d1, d3 := vol("0", "HDD", false), vol("1", "HDD", false), vol("3", "HDD", false)
		pkg := st.AddChunk(Chunk{CollectionID: co.ID, Name: "P", Status: "WRITTEN", MediaKind: "HDD", Files: []ChunkFileRef{ref}})
		st.RecordCopy(pkg, d0.ID, "/0", true)
		st.RecordCopy(pkg, d1.ID, "/1", true)
		st.RecordCopy(pkg, d3.ID, "/3", false)
		if withOffsiteMirror {
			tape := vol("2", "TAPE", true)
			m := st.AddChunk(Chunk{CollectionID: co.ID, Name: "M", Status: "WRITTEN", Mirror: true, MediaKind: "TAPE", Files: []ChunkFileRef{{FileID: f.ID}}})
			st.RecordCopy(m, tape.ID, "/m", true)
		}
		return testValue(app.HomeOverview(nil)).Health.Packages
	}
	if p := build(true); p.FailedOld != 1 || p.Failed != 0 {
		t.Fatalf("files meet 3-2-1 (two disks and an offsite tape mirror), so the failed third disk is calm: %+v", p)
	}
	if p := build(false); p.Failed != 1 || p.FailedOld != 0 {
		t.Fatalf("files do not meet 3-2-1, so the failed copy stays red: %+v", p)
	}
}

func TestHome_FilesMetNeedsReadableAgreeingCounts(t *testing.T) {
	ok := ProtectionResult{TotalFiles: 3, Summary: map[string]int{StatusComplete: 3}}
	cases := []struct {
		name  string
		files int
		prot  ProtectionResult
		under int
		want  bool
	}{
		{"all met", 3, ok, 0, true},
		{"no files", 0, ProtectionResult{}, 0, false},
		{"counts disagree", 3, ProtectionResult{TotalFiles: 2, Summary: map[string]int{StatusComplete: 2}}, 0, false},
		{"some under-protected", 3, ok, 1, false},
		{"a file has no profile", 3, ProtectionResult{TotalFiles: 3, Summary: map[string]int{StatusComplete: 2, StatusUnassigned: 1}}, 0, false},
	}
	for _, c := range cases {
		if got := homeFilesMet(c.files, c.prot, c.under); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Files with no profile are not "met", so a failed copy beside them stays red.
func TestHome_FailedCopyStaysRedWhenFilesHaveNoProfile(t *testing.T) {
	app := newHomeApp(t)
	st := app.Store
	co := st.AddCollection("X")
	fo := st.AddFolder(co.ID, "/srv/a")
	if err := st.SetAssignment(co.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	f := st.UpsertFile(File{CollectionID: co.ID, FolderID: fo.ID, RelPath: "a.nef", SizeBytes: 1})
	pkg := st.AddChunk(Chunk{CollectionID: co.ID, Name: "P", Status: "WRITTEN", MediaKind: "HDD", Files: []ChunkFileRef{{FileID: f.ID}}})
	for i, ok := range []bool{true, false} {
		v := st.AddVolume(Volume{Label: string(rune('A' + i)), Kind: "HDD", Serial: "S" + string(rune('A'+i))})
		st.RecordCopy(pkg, v.ID, "/x", ok)
	}
	if p := testValue(app.HomeOverview(nil)).Health.Packages; p.Failed != 1 || p.FailedOld != 0 {
		t.Fatalf("files with no profile do not make a failed copy calm: %+v", p)
	}
}

// refsOf lists a package's files the way a build does: id, path, size and hash.
func refsOf(t *testing.T, app *App, coll int, names ...string) []ChunkFileRef {
	t.Helper()
	var out []ChunkFileRef
	for _, n := range names {
		for f, err := range app.Store.FilesOf(coll) {
			if err != nil {
				t.Fatal(err)
			}
			if f.RelPath == n {
				out = append(out, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
			}
		}
	}
	return out
}

// A package whose only copy failed, in an archive whose scanned files are all protected
// by another package. Home may call that failure calm only when the failed package holds
// nothing the files do not cover.
func TestHome_FailedOnlyCopyIsCalmOnlyWhenItsContentsAreCovered(t *testing.T) {
	type scenario struct {
		name     string
		failed   func(t *testing.T, app *App, coll int, src string) Chunk // the failed package
		wantCalm bool
	}
	scenarios := []scenario{
		{"adopted, listing unknown", func(t *testing.T, app *App, coll int, src string) Chunk {
			return Chunk{ListingUnknown: true, Adopted: true}
		}, false},
		{"listing marked unknown even though entries are present", func(t *testing.T, app *App, coll int, src string) Chunk {
			return Chunk{ListingUnknown: true, Files: refsOf(t, app, coll, "a.txt", "b.txt")}
		}, false},
		{"adopted, empty listing", func(t *testing.T, app *App, coll int, src string) Chunk {
			return Chunk{Adopted: true}
		}, false},
		{"adopted, entries match no scanned file", func(t *testing.T, app *App, coll int, src string) Chunk {
			refs := refsOf(t, app, coll, "a.txt")
			refs = append(refs, ChunkFileRef{FileID: 987654, RelPath: "elsewhere.txt", Hash: strings.Repeat("ab", 32)})
			return Chunk{Adopted: true, Files: refs}
		}, false},
		{"entry with no hash", func(t *testing.T, app *App, coll int, src string) Chunk {
			refs := refsOf(t, app, coll, "a.txt", "b.txt")
			refs[0].Hash = ""
			return Chunk{Files: refs}
		}, false},
		{"file edited and rescanned: the package holds the old version", func(t *testing.T, app *App, coll int, src string) Chunk {
			old := refsOf(t, app, coll, "a.txt", "b.txt") // taken before the edit
			if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("a edited"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, _, err := app.ScanFolder(coll, src, func(float64, string) {}); err != nil {
				t.Fatal(err)
			}
			return Chunk{Files: old}
		}, false},
		{"file removed from the source and rescanned: its record stays, unprotected", func(t *testing.T, app *App, coll int, src string) Chunk {
			if err := os.Remove(filepath.Join(src, "b.txt")); err != nil {
				t.Fatal(err)
			}
			if _, _, err := app.ScanFolder(coll, src, func(float64, string) {}); err != nil {
				t.Fatal(err)
			}
			return Chunk{Files: refsOf(t, app, coll, "a.txt", "b.txt")}
		}, false},
		{"an entry is a file of another archive", func(t *testing.T, app *App, coll int, src string) Chunk {
			other := app.Store.AddCollection("Other")
			ofo := app.Store.AddFolder(other.ID, "/srv/other")
			of := app.Store.UpsertFile(File{CollectionID: other.ID, FolderID: ofo.ID, RelPath: "o.txt", SizeBytes: 1, Hash: strings.Repeat("ef", 32)})
			refs := refsOf(t, app, coll, "a.txt", "b.txt")
			return Chunk{Files: append(refs, ChunkFileRef{FileID: of.ID, RelPath: "o.txt", SizeBytes: 1, Hash: of.Hash})}
		}, false},
		{"a file and its entry both have no hash", func(t *testing.T, app *App, coll int, src string) Chunk {
			var folder int
			for f, err := range app.Store.FilesOf(coll) {
				if err != nil {
					t.Fatal(err)
				}
				folder = f.FolderID
			}
			n := app.Store.UpsertFile(File{CollectionID: coll, FolderID: folder, RelPath: "n.txt", SizeBytes: 1})
			refs := refsOf(t, app, coll, "a.txt", "b.txt")
			return Chunk{Files: append(refs, ChunkFileRef{FileID: n.ID, RelPath: "n.txt", SizeBytes: 1})}
		}, false},
		{"contents are current files with the same hashes", func(t *testing.T, app *App, coll int, src string) Chunk {
			return Chunk{Files: refsOf(t, app, coll, "a.txt", "b.txt")}
		}, true},
	}
	for _, sc := range scenarios {
		app := newHomeApp(t)
		st := app.Store
		src := t.TempDir()
		writeTree(t, src, map[string]string{"a.txt": "alpha", "b.txt": "bravo"})
		coll := st.AddCollection("X")
		if err := st.SetAssignment(coll.ID, "", "single-copy"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := app.ScanFolder(coll.ID, src, func(float64, string) {}); err != nil {
			t.Fatal(err)
		}
		fc := sc.failed(t, app, coll.ID, src)
		fc.CollectionID, fc.Name, fc.Status, fc.MediaKind = coll.ID, "F", "WRITTEN", "HDD"
		failed := st.AddChunk(fc)
		bad := st.AddVolume(Volume{Label: "BAD", Kind: "HDD", Serial: "SB"})
		st.RecordCopy(failed, bad.ID, "/bad", false)
		// Another package holds the current version of every file that still has a record, and has a good copy.
		good := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "G", Status: "WRITTEN", MediaKind: "HDD", HashAlg: "SHA256",
			Files: refsOf(t, app, coll.ID, "a.txt", "b.txt", "n.txt")})
		gv := st.AddVolume(Volume{Label: "GOOD", Kind: "HDD", Serial: "SG"})
		st.RecordCopy(good, gv.ID, "/good", true)
		if sc.name == "file removed from the source and rescanned: its record stays, unprotected" {
			// the removed file's content is held by nothing that works: only the failed package has it
			if err := st.SetChunkFiles(good, refsOf(t, app, coll.ID, "a.txt")); err != nil {
				t.Fatal(err)
			}
		}
		p := testValue(app.HomeOverview(nil)).Health.Packages
		calm := p.FailedOld == 1 && p.Failed == 0
		red := p.Failed == 1 && p.FailedOld == 0
		if sc.wantCalm && !calm || !sc.wantCalm && !red {
			t.Errorf("%s: want calm=%v, got %+v", sc.name, sc.wantCalm, p)
		}
	}
}

// The package's own good copies can be enough: then a failed third copy is calm even when
// its listing cannot be read.
func TestHome_FailedCopyIsCalmWhenThePackageHasEnoughGoodCopies(t *testing.T) {
	app := newHomeApp(t)
	st := app.Store
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha"})
	coll := st.AddCollection("X")
	if err := st.SetAssignment(coll.ID, "", "single-copy"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := app.ScanFolder(coll.ID, src, func(float64, string) {}); err != nil {
		t.Fatal(err)
	}
	ch := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "P", Status: "WRITTEN", MediaKind: "HDD", ListingUnknown: true, Adopted: true})
	for i, ok := range []bool{true, true, false} {
		v := st.AddVolume(Volume{Label: string(rune('A' + i)), Kind: "HDD", Serial: "S" + string(rune('A'+i))})
		st.RecordCopy(ch, v.ID, "/x", ok)
	}
	if p := testValue(app.HomeOverview(nil)).Health.Packages; p.FailedOld != 1 || p.Failed != 0 {
		t.Fatalf("two good copies meet the goal, so the failed third is calm: %+v", p)
	}
}
