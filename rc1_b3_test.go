//go:build !guionly

package main

// rc1_b3_test.go: a good burn must not be marked failed because the disc came back
// late, and the burn page must not say all discs are burned when none is.
//
// The tests whose names start TestRC1_B3_ and do not end in _Control are expected to
// FAIL until the fix lands: today BurnNextOn looks for the disc the moment the burner
// exits, marks the burn FAILED if nothing is there yet, and records it on
// "(unregistered)". The _Control tests pass today: a disc that reads back at once and
// matches is credited, and one that reads back with wrong bytes is a bad disc.
//
// The burner is replaced, as burncmd_test.go does. It "burns" by saving what the burn
// command was given (as the real burner does while it runs), and it makes the disc
// folder appear after a delay, as a drive does when the tray has to close.

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// rc1Disc is one burn whose disc shows up after delay (none: at once).
type rc1Disc struct {
	app   *App
	c     *Chunk
	mount string
	image string
	delay time.Duration
	// damage changes the disc's bytes after they are copied; nil leaves them right.
	damage func(t *testing.T, mount string)
	done   chan struct{}
	n      int
}

func newRC1Disc(t *testing.T, delay time.Duration) *rc1Disc {
	t.Helper()
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "LATE-DISC", false)
	d := &rc1Disc{app: app, c: c, mount: t.TempDir(), image: t.TempDir(), delay: delay, done: make(chan struct{})}
	cfg := mustConfig(t, app)
	cfg.BurnCommand = `xorriso -outdev /dev/sr0 -volid "{LABEL}" -map "{SRC}" / -commit`
	cfg.BurnVerifyMount = d.mount
	if err := writeConfigForTest(app, cfg); err != nil {
		t.Fatal(err)
	}
	prev := runBurnProgram
	t.Cleanup(func() { runBurnProgram = prev })
	runBurnProgram = func([]string) error {
		// What is on the disc is what the staged folder held while the burner ran:
		// by the time the disc shows up, the burn is over and the folder has changed.
		copyFolderFiles(t, c.StagedDir, d.image, all)
		land := func() {
			defer close(d.done)
			if d.delay > 0 {
				time.Sleep(d.delay)
			}
			entries, err := os.ReadDir(d.image)
			if err != nil {
				t.Errorf("the saved disc image is unreadable: %v", err)
				return
			}
			for _, e := range entries {
				b, err := os.ReadFile(filepath.Join(d.image, e.Name()))
				if err != nil {
					t.Errorf("the saved disc image is unreadable: %v", err)
					return
				}
				if err := os.WriteFile(filepath.Join(d.mount, e.Name()), b, 0o644); err != nil {
					t.Errorf("writing the disc: %v", err)
					return
				}
			}
			if d.damage != nil {
				d.damage(t, d.mount)
			}
		}
		if d.delay <= 0 {
			land()
		} else {
			go land()
		}
		return nil
	}
	t.Cleanup(func() { <-d.done }) // the disc is written before its folder is removed
	return d
}

// burn burns the package onto a disc recorded on the volume named label, and returns
// the queue and what the burn returned.
func (d *rc1Disc) burn(t *testing.T, label string) (*BurnQueue, error) {
	t.Helper()
	d.n++
	q := d.app.Store.AddBurnQueue(BurnQueue{Name: fmt.Sprint("Q", d.n), MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: d.c.ID, Status: "PENDING"}}})
	_, err := d.app.BurnNextOn(q.ID, BurnVolume{New: &Volume{Label: label, Kind: "OPTICAL"}}, noProg)
	return d.app.Store.BurnQueue(q.ID), err
}

func rc1DiscVolume(app *App, label string) *Volume {
	for _, v := range app.Store.Volumes() {
		if v.Label == label {
			return v
		}
	}
	return nil
}

// B3 test 1: the burn exits 0 and the disc shows up a moment later. The disc is not
// recorded as a bad disc, it is not FAILED, and it stays on the volume the person
// named. (Waiting for the disc, or recording it as burned and not read back yet, both
// satisfy this.)
func TestRC1_B3_LateDiscIsNotABadDisc(t *testing.T) {
	d := newRC1Disc(t, 400*time.Millisecond)
	q, err := d.burn(t, "DISC-LATE")
	if q.Discs[0].Status == "FAILED" {
		t.Errorf("a burn that exited 0 is FAILED because the disc was not there yet: %q (err %v)", q.Discs[0].Detail, err)
	}
	got := d.app.Store.Chunk(d.c.ID)
	for _, cp := range got.Copies {
		if cp.VerifyOK != nil && !*cp.VerifyOK {
			t.Errorf("the late disc was recorded as a failed copy: %+v", cp)
		}
	}
	v := rc1DiscVolume(d.app, "DISC-LATE")
	if v == nil || rc1CopiesOn(got, v.ID) != 1 {
		unreg := ""
		for _, cp := range got.Copies {
			if x := d.app.Store.Volume(cp.VolumeID); x != nil {
				unreg += x.Label + " "
			}
		}
		t.Errorf("the disc must stay on the volume the person named, DISC-LATE; copies are on: %s", unreg)
	}
}

// B3 test 2: once the disc is there, Verify a medium on it passes, and the copy then
// earns credit. Today the copy was marked failed and the verify gives it nothing.
func TestRC1_B3_VerifyAfterLateDiscEarnsCredit(t *testing.T) {
	d := newRC1Disc(t, 400*time.Millisecond)
	d.burn(t, "DISC-LATE")
	<-d.done // the tray closes; the disc can be read
	res, err := d.app.VerifyCampaign(d.mount, VerifyB, noProg)
	if err != nil {
		t.Fatalf("verify a medium on the disc: %v", err)
	}
	if n := d.app.Store.Chunk(d.c.ID).VerifiedCopyCount(); n != 1 {
		t.Errorf("a verified disc counts %d copies, want 1 (verify said %v; copies %+v)", n, res["ok"], d.app.Store.Chunk(d.c.ID).Copies)
	}
}

// Control: a disc that is readable at once, with the right bytes, is credited.
func TestRC1_B3_ReadableDisc_Control(t *testing.T) {
	d := newRC1Disc(t, 0)
	q, err := d.burn(t, "DISC-NOW")
	if err != nil || q.Discs[0].Status != "DONE" {
		t.Fatalf("a disc readable at once: status %q, err %v", q.Discs[0].Status, err)
	}
	got := d.app.Store.Chunk(d.c.ID)
	if v := rc1DiscVolume(d.app, "DISC-NOW"); v == nil || rc1CopiesOn(got, v.ID) != 1 || got.VerifiedCopyCount() != 1 {
		t.Errorf("a disc readable at once must be credited on its volume: %+v", got.Copies)
	}
}

// Control: a disc that reads back with WRONG bytes is a bad disc: FAILED, and its
// copy is marked failed.
func TestRC1_B3_WrongBytesDisc_Control(t *testing.T) {
	d := newRC1Disc(t, 0)
	d.damage = func(t *testing.T, mount string) {
		p := findPayload(mount, d.c)
		if p == "" {
			t.Errorf("no payload on the disc to damage")
			return
		}
		b, err := os.ReadFile(p)
		if err != nil || len(b) == 0 {
			t.Errorf("reading the payload: %v", err)
			return
		}
		b[len(b)/2] ^= 0xFF
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Errorf("damaging the payload: %v", err)
		}
	}
	q, err := d.burn(t, "DISC-BAD")
	if err == nil || q.Discs[0].Status != "FAILED" {
		t.Fatalf("a disc read back with wrong bytes must fail: status %q, err %v", q.Discs[0].Status, err)
	}
	got := d.app.Store.Chunk(d.c.ID)
	if got.VerifiedCopyCount() != 0 {
		t.Errorf("a bad disc counts %d copies", got.VerifiedCopyCount())
	}
	failed := false
	for _, cp := range got.Copies {
		if cp.VerifyOK != nil && !*cp.VerifyOK {
			failed = true
		}
	}
	if !failed {
		t.Errorf("a disc with wrong bytes must be recorded as a failed copy: %+v", got.Copies)
	}
}

// B3 test 3: the burn page's summary. With one disc and none done it must not say "All
// discs burned"; with the one disc done it does (the control, in the same run). The
// real vBurn from ui/index.html is run, with the queue as the page's API returns it.
const rc1BurnPageAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
let __routes={};
globalThis.__fetch=async(u,o)=>{
  const body=__routes[((o&&o.method)||'GET')+' '+u];
  const out=body===undefined?[]:body;
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)};
};
(async()=>{
  const queue=status=>({'GET /api/burnqueues':[{id:1,name:'Q1',media_kind:'BD-R25',discs:[{chunk_id:7,status,detail:status==='FAILED'?'burned disc unreadable':''}]}],
    'GET /api/chunks':[{id:7,name:'PKG-7',enc_bytes:1e9}]});
  // control: one disc, DONE
  __routes=queue('DONE');
  await vBurn();
  let h=__el('#view').innerHTML;
  ck(h.includes('All discs burned'),'control: with the only disc DONE the page says all discs are burned; got: '+h);
  ck(h.includes('1/1 burned'),'control: the count reads 1/1; got: '+h);
  // one disc, FAILED: 0 of 1
  __routes=queue('FAILED');
  await vBurn();
  h=__el('#view').innerHTML;
  ck(h.includes('0/1 burned'),'the count reads 0/1 (fixture check); got: '+h);
  ck(!h.includes('All discs burned'),'the page says "All discs burned" while 0 of 1 discs are burned');
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestRC1_B3_BurnPageDoesNotSayAllBurnedAtZero(t *testing.T) {
	runUIHarness(t, "rc1_burn_page_harness.js", rc1BurnPageAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the burn page's summary in ui/index.html was NOT executed here.")
}
