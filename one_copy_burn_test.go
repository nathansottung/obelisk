//go:build !guionly

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rewritable is one disc folder that every burn blanks and fills again, as a
// rewritable disc does, with a fake burn program standing in for the real one.
type rewritable struct {
	app  *App
	c    *Chunk
	disc string
	n    int
	// program is what the burn does after blanking; nil copies the package.
	program func() error
	blank   bool // the program blanks the disc first
}

func newRewritable(t *testing.T, withMount bool) *rewritable {
	t.Helper()
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "RW-PKG", false)
	r := &rewritable{app: app, c: c, disc: t.TempDir(), blank: true}
	cfg := mustConfig(t, app)
	cfg.BurnCommand = `xorriso -outdev /dev/sr0 -volid "{LABEL}" -blank as_needed -map "{SRC}" / -commit`
	if withMount {
		cfg.BurnVerifyMount = r.disc
	}
	if err := writeConfigForTest(app, cfg); err != nil {
		t.Fatal(err)
	}
	prev := runBurnProgram
	t.Cleanup(func() { runBurnProgram = prev })
	runBurnProgram = func([]string) error {
		if r.blank {
			es, _ := os.ReadDir(r.disc)
			for _, e := range es {
				os.RemoveAll(filepath.Join(r.disc, e.Name()))
			}
		}
		if r.program != nil {
			return r.program()
		}
		copyFolderFiles(t, app.Store.Chunk(c.ID).StagedDir, r.disc, all)
		return nil
	}
	return r
}

func (r *rewritable) burn(t *testing.T, bv BurnVolume) (map[string]any, error) {
	t.Helper()
	r.n++
	q := r.app.Store.AddBurnQueue(BurnQueue{Name: fmt.Sprint("Q", r.n), MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: r.c.ID, Status: "PENDING"}}})
	return r.app.BurnNextOn(q.ID, bv, noProg)
}

func (r *rewritable) count() int { return r.app.Store.Chunk(r.c.ID).VerifiedCopyCount() }

func named(l string) BurnVolume { return BurnVolume{New: &Volume{Label: l, Kind: "OPTICAL"}} }

// One rewritable disc burned twice is one disc: the second burn replaces the copy whose
// ID the disc held, whatever volume each was given.
func TestPackages_OneRewritableDiscBurnedTwiceCountsOnce(t *testing.T) {
	for _, tc := range []struct {
		name string
		a, b BurnVolume
	}{{"none then none", BurnVolume{}, BurnVolume{}}, {"none then named", BurnVolume{}, named("DISC-A")}, {"named then none", named("DISC-A"), BurnVolume{}}} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRewritable(t, true)
			for _, bv := range []BurnVolume{tc.a, tc.b} {
				if _, err := r.burn(t, bv); err != nil {
					t.Fatal(err)
				}
			}
			if n := r.count(); n != 1 {
				t.Errorf("one disc burned twice counts %d: %+v", n, r.app.Store.Chunk(r.c.ID).Copies)
			}
		})
	}
}

// The same new label twice is refused the second time, before anything is burned.
func TestPackages_NewDiscVolumeNameTakenIsRefused(t *testing.T) {
	r := newRewritable(t, true)
	if _, err := r.burn(t, named("DISC-A")); err != nil {
		t.Fatal(err)
	}
	ran := false
	prev := runBurnProgram
	runBurnProgram = func(a []string) error { ran = true; return prev(a) }
	for _, l := range []string{"DISC-A", " disc-a ", "(unregistered)"} {
		if _, err := r.burn(t, named(l)); err == nil || !strings.Contains(err.Error(), "choose it from the list") {
			t.Errorf("%q: %v", l, err)
		}
	}
	if ran {
		t.Error("a refused burn must not run the burn program")
	}
	n := 0
	for _, v := range r.app.Store.Volumes() {
		if v.Label == "DISC-A" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d volumes named DISC-A", n)
	}
}

// A name taken while the disc burned does not lose the record of a good burn: it is
// recorded on "(unregistered)" and says so.
func TestPackages_NameTakenDuringBurnIsStillRecorded(t *testing.T) {
	r := newRewritable(t, true)
	r.program = func() error {
		r.app.Store.AddVolume(Volume{Label: "DISC-B", Kind: "OPTICAL"}) // someone else made it meanwhile
		copyFolderFiles(t, r.app.Store.Chunk(r.c.ID).StagedDir, r.disc, all)
		return nil
	}
	res, err := r.burn(t, named("DISC-B"))
	if err != nil {
		t.Fatal(err)
	}
	if note, _ := res["volume_note"].(string); !strings.Contains(note, "(unregistered)") || !strings.Contains(note, "already exists") {
		t.Errorf("the result must say where the disc was recorded: %v", res)
	}
	got := r.app.Store.Chunk(r.c.ID)
	if len(got.Copies) != 1 || got.Copies[0].VerifyOK == nil || !*got.Copies[0].VerifyOK {
		t.Fatalf("the good burn was not recorded: %+v", got.Copies)
	}
	if v := r.app.Store.Volume(got.Copies[0].VolumeID); v == nil || v.Label != "(unregistered)" {
		t.Errorf("recorded on %+v", v)
	}
}

// A burn onto a sealed volume is refused before the burn program runs.
func TestPackages_BurnOntoSealedVolumeIsRefused(t *testing.T) {
	r := newRewritable(t, true)
	v := r.app.Store.AddVolume(Volume{Label: "SEALED", Kind: "OPTICAL"})
	r.app.Store.Volume(v.ID).Sealed = true
	ran := false
	r.program = func() error { ran = true; return nil }
	if _, err := r.burn(t, BurnVolume{ID: v.ID}); err == nil || !strings.Contains(err.Error(), "SEALED") {
		t.Errorf("a sealed volume: %v", err)
	}
	if ran || r.count() != 0 {
		t.Errorf("ran=%v count=%d", ran, r.count())
	}
}

// A re-burn that fails after the disc was blanked leaves the earlier copy without
// credit (it is not known to be good), not failed; one that never touched the disc
// leaves it as it was.
func TestPackages_FailedReburnHoldsBackTheEarlierCopy(t *testing.T) {
	cases := []struct {
		name      string
		blank     bool
		program   func() error
		wantCount int
		wantNote  bool
	}{
		{"ran, failed after blanking", true, func() error { return errors.New("exit 1") }, 0, true},
		{"never started", false, func() error { return &burnNotStarted{errors.New("burn_command: not found")} }, 1, false},
		{"ran, failed, disc untouched", false, func() error { return errors.New("exit 1") }, 1, false},
		{"ran, nothing readable back", true, func() error { return nil }, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRewritable(t, true)
			if _, err := r.burn(t, BurnVolume{}); err != nil {
				t.Fatal(err)
			}
			if r.count() != 1 {
				t.Fatal("the first burn did not count")
			}
			r.blank, r.program = tc.blank, tc.program
			_, err := r.burn(t, BurnVolume{})
			if err == nil {
				t.Fatal("the second burn should have failed")
			}
			got := r.app.Store.Chunk(r.c.ID)
			if n := got.VerifiedCopyCount(); n != tc.wantCount {
				t.Errorf("count %d, want %d: %+v", n, tc.wantCount, got.Copies)
			}
			if got.CurrentCopyCount() < 1 {
				t.Error("the earlier copy must stay on record")
			}
			for _, cp := range got.Copies {
				if cp.VerifyOK != nil && !*cp.VerifyOK && tc.wantCount == 0 && cp.CopyID != "" && !cp.Superseded && len(got.Copies) == 1 {
					t.Errorf("the earlier copy was called failed, not unknown: %+v", cp)
				}
			}
			q := r.app.Store.BurnQueues()
			detail := q[len(q)-1].Discs[0].Detail
			if has := strings.Contains(detail, "not known to be good"); has != tc.wantNote {
				t.Errorf("detail %q: not-known note present=%v, want %v", detail, has, tc.wantNote)
			}
			if strings.Contains(detail, "is not known to be good") && strings.Contains(strings.ToLower(detail), "earlier burn failed") {
				t.Errorf("must not say failed: %q", detail)
			}
		})
	}
}

// With no verify folder a burn is not read back, so it earns no credit, however
// often it is made; a later check that reads the disc counts it once.
func TestPackages_BurnWithoutVerifyFolderEarnsNoCredit(t *testing.T) {
	r := newRewritable(t, false)
	for _, bv := range []BurnVolume{{}, named("DISC-A")} {
		if _, err := r.burn(t, bv); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.count(); n != 0 {
		t.Errorf("unread burns earn credit: %d: %+v", n, r.app.Store.Chunk(r.c.ID).Copies)
	}
	if _, err := r.app.VerifyChunk(r.c.ID, r.disc); err != nil {
		t.Fatal(err)
	}
	t.Logf("after a later check: %d verified, %d current copies", r.count(), r.app.Store.Chunk(r.c.ID).CurrentCopyCount())
	if n := r.count(); n > 1 {
		t.Errorf("one disc checked later counts %d: %+v", n, r.app.Store.Chunk(r.c.ID).Copies)
	}
}

func (r *rewritable) wipe() {
	es, _ := os.ReadDir(r.disc)
	for _, e := range es {
		os.RemoveAll(filepath.Join(r.disc, e.Name()))
	}
}

func (r *rewritable) lastDetail() string {
	q := r.app.Store.BurnQueues()
	return q[len(q)-1].Discs[0].Detail
}

// The person picks the volume that holds the copy, but the disc is not in the verify
// folder when the burn starts: the copies on that volume are held back all the same.
func TestPackages_PickedVolumeHoldsItsCopyWhenNothingCanBeRead(t *testing.T) {
	cases := []struct {
		name      string
		program   func() error
		wantCount int
		wantNote  bool
	}{
		{"ran and failed", func() error { return errors.New("exit 1") }, 0, true},
		{"never started", func() error { return &burnNotStarted{errors.New("burn_command: not found")} }, 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRewritable(t, true)
			v := r.app.Store.AddVolume(Volume{Label: "RW", Kind: "OPTICAL"})
			if _, err := r.burn(t, BurnVolume{ID: v.ID}); err != nil {
				t.Fatal(err)
			}
			r.wipe() // the disc is not mounted yet
			r.blank, r.program = false, tc.program
			if _, err := r.burn(t, BurnVolume{ID: v.ID}); err == nil {
				t.Fatal("the burn should have failed")
			}
			if n := r.count(); n != tc.wantCount {
				t.Errorf("count %d, want %d", n, tc.wantCount)
			}
			if has := strings.Contains(r.lastDetail(), "not known to be good"); has != tc.wantNote {
				t.Errorf("detail %q", r.lastDetail())
			}
		})
	}
}

// A burn onto a picked volume that works but is not read back (no verify folder) does not
// leave the copy it replaced verified, and a failed one with no verify folder does not either.
func TestPackages_NoVerifyFolderDoesNotLeaveTheReplacedCopyVerified(t *testing.T) {
	for _, fails := range []bool{false, true} {
		r := newRewritable(t, true)
		v := r.app.Store.AddVolume(Volume{Label: "RW", Kind: "OPTICAL"})
		if _, err := r.burn(t, BurnVolume{ID: v.ID}); err != nil {
			t.Fatal(err)
		}
		cfg := mustConfig(t, r.app)
		cfg.BurnVerifyMount = ""
		if err := writeConfigForTest(r.app, cfg); err != nil {
			t.Fatal(err)
		}
		if fails {
			r.program = func() error { return errors.New("exit 1") }
		}
		_, err := r.burn(t, BurnVolume{ID: v.ID})
		if (err != nil) != fails {
			t.Fatalf("fails=%v: %v", fails, err)
		}
		if n := r.count(); n != 0 {
			t.Errorf("fails=%v: the replaced copy is still verified: %d", fails, n)
		}
	}
}

// Another package burned over a disc takes the first package's copy with it: held back
// while the burn runs, history once it is read back, returned if it never touched the disc.
func TestPackages_AnotherPackageOnTheDiscLosesItsCredit(t *testing.T) {
	cases := []struct {
		name      string
		program   func(r *rewritable, d *Chunk) error
		wantCount int
		note      bool
	}{
		{"burned over", nil, 0, false},
		{"ran and blanked, failed", func(r *rewritable, d *Chunk) error { return errors.New("exit 1") }, 0, true},
		{"never started", func(r *rewritable, d *Chunk) error { return &burnNotStarted{errors.New("burn_command: not found")} }, 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRewritable(t, true)
			first := r.c
			if _, err := r.burn(t, named("RW")); err != nil {
				t.Fatal(err)
			}
			d, _ := privateChunk(t, r.app, "OTHER-PKG", false)
			r.c = d
			blank := true
			runBurnProgram = func([]string) error {
				if tc.program != nil {
					if tc.name != "never started" {
						r.wipe()
					}
					return tc.program(r, d)
				}
				if blank {
					r.wipe()
				}
				copyFolderFiles(t, r.app.Store.Chunk(d.ID).StagedDir, r.disc, all)
				return nil
			}
			vid := 0
			for _, v := range r.app.Store.Volumes() {
				if v.Label == "RW" {
					vid = v.ID
				}
			}
			_, err := r.burn(t, BurnVolume{ID: vid})
			if (err != nil) != (tc.program != nil) {
				t.Fatalf("err=%v", err)
			}
			if n := r.app.Store.Chunk(first.ID).VerifiedCopyCount(); n != tc.wantCount {
				t.Errorf("first package: %d verified, want %d", n, tc.wantCount)
			}
			if has := strings.Contains(r.lastDetail(), "OTHER-PKG") || strings.Contains(r.lastDetail(), first.Name); tc.note && !has {
				t.Errorf("the note must name the package held: %q", r.lastDetail())
			}
		})
	}
}

// The credit of an untouched disc comes back only if its repair files are still there.
func TestPackages_IntactDiscNeedsItsRepairFiles(t *testing.T) {
	for _, lose := range []bool{false, true} {
		r := newRewritable(t, true)
		if _, err := r.burn(t, BurnVolume{}); err != nil {
			t.Fatal(err)
		}
		if lose {
			m, _ := filepath.Glob(filepath.Join(r.disc, "*.par2"))
			if len(m) == 0 {
				t.Fatal("no repair files on the disc")
			}
			for _, f := range m {
				os.Remove(f)
			}
		}
		r.blank, r.program = false, func() error { return errors.New("exit 1") }
		if _, err := r.burn(t, BurnVolume{}); err == nil {
			t.Fatal("should fail")
		}
		want := 1
		if lose {
			want = 0
		}
		if n := r.count(); n != want {
			t.Errorf("repair files lost=%v: count %d, want %d", lose, n, want)
		}
	}
}

// A first burn onto an empty picked volume holds nothing back, so it never says an earlier
// burn is not known to be good; a burn that was not read back says that, and how to fix it.
func TestPackages_FirstBurnSaysNothingAboutAnEarlierOne(t *testing.T) {
	for _, tc := range []struct {
		name       string
		withMount  bool
		program    func() error
		wantUnread bool
	}{
		{"fails, never burned before", true, func() error { return errors.New("exit 1") }, false},
		{"good but not read back", false, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRewritable(t, tc.withMount)
			v := r.app.Store.AddVolume(Volume{Label: "NEW-EMPTY", Kind: "OPTICAL"})
			r.program = tc.program
			r.burn(t, BurnVolume{ID: v.ID})
			d := r.lastDetail()
			if strings.Contains(d, "earlier burn") || strings.Contains(d, "not known to be good") || strings.Contains(d, "Verify the disc") {
				t.Errorf("nothing was held, so nothing should be said: %q", d)
			}
			if has := strings.Contains(d, "This burn was not read back, so it is not counted. Set the verify folder in Settings, then check this disc."); has != tc.wantUnread {
				t.Errorf("not-read-back note present=%v: %q", has, d)
			}
		})
	}
}

// A burn with no verify folder that replaced a counted copy says it was not read back,
// not "verify the disc".
func TestPackages_UnreadReburnSaysToSetTheVerifyFolder(t *testing.T) {
	r := newRewritable(t, true)
	v := r.app.Store.AddVolume(Volume{Label: "RW", Kind: "OPTICAL"})
	if _, err := r.burn(t, BurnVolume{ID: v.ID}); err != nil {
		t.Fatal(err)
	}
	cfg := mustConfig(t, r.app)
	cfg.BurnVerifyMount = ""
	if err := writeConfigForTest(r.app, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := r.burn(t, BurnVolume{ID: v.ID}); err != nil {
		t.Fatal(err)
	}
	d := r.lastDetail()
	if !strings.Contains(d, "Set the verify folder in Settings") || strings.Contains(d, "Verify the disc") {
		t.Errorf("detail %q", d)
	}
	if r.count() != 0 {
		t.Errorf("the unread burn counts: %d", r.count())
	}
}

// When another package's copy becomes history the disc line and the log say so; the other
// package's FAILED or WRITING state is not the burn's to change, its own is.
func TestPackages_OtherPackageHistoryIsSaidAndItsStateKept(t *testing.T) {
	for _, status := range []string{"VERIFIED", "FAILED", "WRITING"} {
		t.Run(status, func(t *testing.T) {
			r := newRewritable(t, true)
			if _, err := r.burn(t, named("RW")); err != nil {
				t.Fatal(err)
			}
			first := r.c
			r.app.Store.mu.Lock()
			for _, ch := range r.app.Store.c.Chunks {
				if ch.ID == first.ID {
					ch.Status = status
				}
			}
			r.app.Store.mu.Unlock()
			d, _ := privateChunk(t, r.app, "OTHER-PKG", false)
			r.c = d
			runBurnProgram = func([]string) error {
				r.wipe()
				copyFolderFiles(t, r.app.Store.Chunk(d.ID).StagedDir, r.disc, all)
				return nil
			}
			if _, err := r.burn(t, BurnVolume{}); err != nil {
				t.Fatal(err)
			}
			want := "The disc held a copy of " + first.Name + ", which no longer counts."
			if !strings.Contains(r.lastDetail(), want) {
				t.Errorf("disc line %q", r.lastDetail())
			}
			if a := r.app.Store.LastAudit(); a == nil || !strings.Contains(a.Detail, want) {
				t.Errorf("log %+v", a)
			}
			got := r.app.Store.Chunk(first.ID).Status
			if status == "VERIFIED" && got == "VERIFIED" {
				t.Errorf("a package that lost its only counted copy stays VERIFIED")
			}
			if status != "VERIFIED" && got != status {
				t.Errorf("another package's %s state was changed to %s", status, got)
			}
		})
	}
}
