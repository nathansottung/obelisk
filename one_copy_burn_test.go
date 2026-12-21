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
