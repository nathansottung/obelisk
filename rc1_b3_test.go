//go:build !guionly

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// What ships, read before init below changes the times for the tests.
var b3shippedWait, b3shippedCheck, b3shippedPause = burnDiscWaitFor, burnCheckWaitFor, burnDiscPause

// Most burn tests stand for a drive that either shows the disc at once or never
// does, so by default they look once. A test about waiting sets its own time.
func init() { burnDiscWaitFor, burnCheckWaitFor = 0, 0 }

// b3rig is one built package, one queued disc, a folder standing for the drive and
// a burner that does nothing unless a test says what it does.
type b3rig struct {
	app   *App
	data  string
	c     *Chunk
	drive string
	vol   int
	qid   int
	burn  func() error
	said  []string
}

func b3new(t *testing.T) *b3rig {
	t.Helper()
	app, _ := newTestApp(t, nativeTools(t))
	c, _ := privateChunk(t, app, "B3-PKG", false)
	r := &b3rig{app: app, data: app.DataDir, c: c, drive: t.TempDir()}
	cfg := mustConfig(t, app)
	cfg.BurnCommand = `xorriso -outdev /dev/sr0 -volid "{LABEL}" -map "{SRC}" / -commit`
	cfg.BurnVerifyMount = r.drive
	if err := writeConfigForTest(app, cfg); err != nil {
		t.Fatal(err)
	}
	r.vol = app.Store.AddVolume(Volume{Label: "B3-DISC", Kind: "OPTICAL"}).ID
	r.qid = app.Store.AddBurnQueue(BurnQueue{Name: "Q", MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: c.ID, Status: "PENDING"}}}).ID
	prev := runBurnProgram
	t.Cleanup(func() { runBurnProgram = prev })
	runBurnProgram = func([]string) error {
		if r.burn == nil {
			return nil
		}
		return r.burn()
	}
	return r
}

// b3wait lets the burn wait for up to an hour, calling look between looks.
func b3wait(t *testing.T, look func(n int)) {
	t.Helper()
	prevFor, prevCheck, prevPause := burnDiscWaitFor, burnCheckWaitFor, burnDiscPause
	t.Cleanup(func() { burnDiscWaitFor, burnCheckWaitFor, burnDiscPause = prevFor, prevCheck, prevPause })
	burnDiscWaitFor, burnCheckWaitFor = time.Hour, time.Hour
	n := 0
	burnDiscPause = func(<-chan struct{}) {
		n++
		if n > 50 {
			panic("b3: the burn is still waiting after 50 looks")
		}
		look(n)
	}
}

// load puts the disc now being burned into the folder dir.
func (r *b3rig) load(t *testing.T, dir string) {
	t.Helper()
	copyFolderFiles(t, r.app.Store.Chunk(r.c.ID).StagedDir, dir, all)
}

// keep sets the burned disc aside, out of the drive, and returns where it is.
func (r *b3rig) keep(t *testing.T) string {
	t.Helper()
	shelf := filepath.Join(t.TempDir(), "shelf")
	r.burn = func() error { r.load(t, shelf); return nil }
	return shelf
}

// insert makes the drive show the disc in from.
func (r *b3rig) insert(t *testing.T, from string) {
	t.Helper()
	b3empty(t, r.drive)
	copyFolderFiles(t, from, r.drive, all)
}

func b3empty(t *testing.T, dir string) {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
}

func (r *b3rig) next() (map[string]any, error) {
	return r.app.BurnNextOn(r.qid, BurnVolume{ID: r.vol}, func(_ float64, m string) { r.said = append(r.said, m) })
}

func (r *b3rig) check(bv BurnVolume) error {
	_, err := r.app.CheckBurnDisc(r.qid, r.c.ID, bv, noProg)
	return err
}

func (r *b3rig) disc() BurnDisc { return *r.app.Store.BurnQueue(r.qid).Discs[0] }

func (r *b3rig) chunk() *Chunk { return r.app.Store.Chunk(r.c.ID) }

// b3want checks the disc's state, the verified copies, and that the one current
// copy (when there is one) is on the volume the person named.
func (r *b3rig) b3want(t *testing.T, status string, verifiedN int) {
	t.Helper()
	if d := r.disc(); d.Status != status {
		t.Errorf("disc is %s (%s), want %s", d.Status, d.Detail, status)
	}
	if n := r.chunk().VerifiedCopyCount(); n != verifiedN {
		t.Errorf("%d verified copies, want %d: %+v", n, verifiedN, r.chunk().Copies)
	}
}

func (r *b3rig) b3onVolume(t *testing.T, vol int) Copy {
	t.Helper()
	var cur []Copy
	for _, cp := range r.chunk().Copies {
		if !cp.Superseded {
			cur = append(cur, cp)
		}
	}
	if len(cur) != 1 || cur[0].VolumeID != vol {
		t.Fatalf("want one copy on volume %d: %+v", vol, cur)
	}
	return cur[0]
}

func (r *b3rig) view(t *testing.T) BurnQueueView {
	t.Helper()
	for _, v := range r.app.BurnQueueViews() {
		if v.ID == r.qid {
			return v
		}
	}
	t.Fatalf("no view of queue %d", r.qid)
	return BurnQueueView{}
}

func (r *b3rig) b3result(t *testing.T, result string, allDone, canCheck bool) {
	t.Helper()
	v := r.view(t)
	if d := v.Discs[0]; d.Result != result || v.AllDone != allDone || d.CanCheck != canCheck {
		t.Errorf("result %q all_done %v can_check %v, want %q %v %v", d.Result, v.AllDone, d.CanCheck, result, allDone, canCheck)
	}
}

func TestB3_DiscBackAtOnceIsVerified(t *testing.T) {
	r := b3new(t)
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
	r.b3onVolume(t, r.vol)
	r.b3result(t, "verified", true, false)
}

func TestB3_DiscBackAfterADelayIsVerified(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	b3wait(t, func(n int) {
		if d := r.disc(); d.Status != "VERIFYING" {
			t.Errorf("while waiting the disc is %s", d.Status)
		}
		if n == 3 {
			r.insert(t, shelf)
		}
	})
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
	if !strings.Contains(strings.Join(r.said, "\n"), "Close the tray to check this disc") {
		t.Errorf("progress said %q", r.said)
	}
}

func TestB3_DiscNeverBackWaitsOnItsVolume(t *testing.T) {
	r := b3new(t)
	_, err := r.next()
	if err == nil || !strings.Contains(err.Error(), "not been read back") {
		t.Fatalf("got %v", err)
	}
	r.b3want(t, "UNREAD", 0)
	if cp := r.b3onVolume(t, r.vol); cp.VerifyOK != nil || cp.CopyID == "" {
		t.Errorf("the copy must be unverified, with its ID: %+v", cp)
	}
	r.b3result(t, "not_read", false, true)
	// Retry does not ask for a new blank for it.
	if n, err := r.app.ResetBurnQueue(r.qid); err != nil || n != 0 {
		t.Errorf("reset %d %v", n, err)
	}
	ran := false
	r.burn = func() error { ran = true; return nil }
	if _, err := r.next(); err == nil || ran {
		t.Errorf("burn next after it: ran=%v err=%v", ran, err)
	}
	if !r.app.Store.ChunksInOpenBurnQueues()[r.c.ID] {
		t.Error("the queue must stay open")
	}
}

func TestB3_OldContentsThenTheNewDisc(t *testing.T) {
	r := b3new(t)
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(t.TempDir(), "old")
	copyFolderFiles(t, r.drive, old, all)
	b3empty(t, r.drive)
	r.qid = r.app.Store.AddBurnQueue(BurnQueue{Name: "Q2", MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: r.c.ID, Status: "PENDING"}}}).ID
	r.vol = r.app.Store.AddVolume(Volume{Label: "B3-DISC-2", Kind: "OPTICAL"}).ID
	// After the burn the drive still shows the earlier disc until it is loaded again.
	shelf := filepath.Join(t.TempDir(), "shelf")
	r.burn = func() error {
		r.load(t, shelf)
		r.insert(t, old)
		return nil
	}
	looks := 0
	b3wait(t, func(n int) {
		looks = n
		if n == 2 {
			r.insert(t, shelf)
		}
	})
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	if looks != 2 {
		t.Errorf("looked %d times", looks)
	}
	r.b3want(t, "DONE", 2)
}

// b3otherDisc fills the drive with a disc of another package.
func b3otherDisc(t *testing.T, r *b3rig) {
	t.Helper()
	b3empty(t, r.drive)
	mustWrite(t, filepath.Join(r.drive, "OTHER.tar"), "another package")
	mustWrite(t, filepath.Join(r.drive, copyIDFile), "obelisk-copy-id 1\n0123456789abcdef0123456789abcdef\n")
}

func TestB3_AnotherPackagesDiscIsNotAFailure(t *testing.T) {
	r := b3new(t)
	r.burn = func() error { b3otherDisc(t, r); return nil }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.b3want(t, "UNREAD", 0)
	if cp := r.b3onVolume(t, r.vol); cp.VerifyOK != nil {
		t.Errorf("%+v", cp)
	}
}

func TestB3_DamagedDiscIsWrong(t *testing.T) {
	r := b3new(t)
	r.burn = func() error {
		r.load(t, r.drive)
		flipByte(t, filepath.Join(r.drive, payloadName(r.c)))
		return nil
	}
	if _, err := r.next(); err == nil || !strings.Contains(err.Error(), "verify mismatch") {
		t.Fatalf("got %v", err)
	}
	r.b3want(t, "FAILED", 0)
	r.b3result(t, "wrong", false, false)
}

func TestB3_ADriveReadErrorIsNotAWrongDisc(t *testing.T) {
	r := b3new(t)
	prev := readFault
	t.Cleanup(func() { readFault = prev })
	readFault = func(p string) error {
		if filepath.Dir(p) == r.drive {
			return errors.New("the device is not ready")
		}
		return nil
	}
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.b3want(t, "UNREAD", 0)
}

func TestB3_BurnerErrorIsABurnFailure(t *testing.T) {
	r := b3new(t)
	b3wait(t, func(int) { t.Error("a failed burn must not wait for the disc") })
	r.burn = func() error { return errors.New("exit status 5") }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.b3want(t, "FAILED", 0)
	r.b3result(t, "burn_failed", false, false)
}

func TestB3_CancelDuringTheWait(t *testing.T) {
	r := b3new(t)
	b3wait(t, func(n int) {
		if !r.app.StopBurnWait(r.qid) {
			t.Error("nothing to stop")
		}
	})
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.b3want(t, "UNREAD", 0)
	r.b3onVolume(t, r.vol)
	if r.app.StopBurnWait(r.qid) {
		t.Error("the wait is over")
	}
}

func TestB3_AppClosedDuringTheWaitAndReopened(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	waiting, release, ended := make(chan struct{}), make(chan struct{}), make(chan struct{})
	b3wait(t, func(n int) {
		if n == 1 {
			close(waiting)
			<-release
		}
	})
	old := r.app
	go func() {
		defer close(ended)
		_, _ = old.BurnNextOn(r.qid, BurnVolume{ID: r.vol}, noProg)
	}()
	select {
	case <-waiting:
	case <-ended:
		t.Fatal("the burn did not wait")
	}
	if err := old.Shutdown(); err != nil {
		t.Fatal(err)
	}
	store, err := openTestStore(t, r.data)
	if err != nil {
		t.Fatal(err)
	}
	r.app = &App{DataDir: r.data, Store: store}
	r.b3want(t, "UNREAD", 0)
	r.b3onVolume(t, r.vol)
	old.StopBurnWait(r.qid)
	close(release)
	<-ended
	r.insert(t, shelf)
	if err := r.check(BurnVolume{}); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
}

func TestB3_LaterCheckEarnsCredit(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.insert(t, shelf)
	if err := r.check(BurnVolume{}); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
	r.b3onVolume(t, r.vol)
	r.b3result(t, "verified", true, false)
}

// A wrong disc earns nothing and is not marked failed; the right one still counts after.
func TestB3_CheckOfAWrongDisc(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	// Nothing in the drive, another package's disc, and an earlier disc of this package.
	older := filepath.Join(t.TempDir(), "older")
	copyFolderFiles(t, shelf, older, all)
	mustWrite(t, filepath.Join(older, copyIDFile), "obelisk-copy-id 1\nfedcba9876543210fedcba9876543210\n")
	for name, put := range map[string]func(){
		"empty":   func() { b3empty(t, r.drive) },
		"another": func() { b3otherDisc(t, r) },
		"older":   func() { r.insert(t, older) },
	} {
		put()
		if err := r.check(BurnVolume{}); err == nil {
			t.Errorf("%s: want an error", name)
		}
		r.b3want(t, "UNREAD", 0)
		if cp := r.b3onVolume(t, r.vol); cp.VerifyOK != nil {
			t.Errorf("%s: %+v", name, cp)
		}
	}
	r.insert(t, shelf)
	if err := r.check(BurnVolume{}); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
}

func TestB3_CheckFindsTheDiscDamaged(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.insert(t, shelf)
	flipByte(t, filepath.Join(r.drive, payloadName(r.c)))
	if err := r.check(BurnVolume{}); err == nil {
		t.Fatal("want an error")
	}
	r.b3want(t, "FAILED", 0)
	r.b3result(t, "wrong", false, false)
}

func TestB3_VerifyAMediumResolvesTheWaitingDisc(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	wantVerifies(t, r.app, r.c.ID, shelf)
	r.b3want(t, "DONE", 1)
}

// "Verify a medium…" reads a whole drive, and settles the waiting disc the same way.
func TestB3_VerifyCampaignResolvesTheWaitingDisc(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.insert(t, shelf)
	if _, err := r.app.VerifyCampaign(r.drive, VerifyB, noProg); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
}

// A failed try's burn time does not make the next try's burner error look like a bad read.
func TestB3_BurnerErrorAfterAWrongDisc(t *testing.T) {
	r := b3new(t)
	r.burn = func() error {
		r.load(t, r.drive)
		flipByte(t, filepath.Join(r.drive, payloadName(r.c)))
		return nil
	}
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	if _, err := r.app.ResetBurnQueue(r.qid); err != nil {
		t.Fatal(err)
	}
	r.burn = func() error { return errors.New("exit status 5") }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.b3result(t, "burn_failed", false, false)
}

// A disc burned and not read back is recorded on the new volume named for it, and the
// page is told which, so Check this disc can offer it.
func TestB3_AnUnreadDiscIsOnTheNewVolumeNamed(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	named := BurnVolume{New: &Volume{Label: "B3-NEW", Kind: "OPTICAL"}}
	if _, err := r.app.BurnNextOn(r.qid, named, noProg); err == nil {
		t.Fatal("want an error")
	}
	if d := r.disc().Detail; !strings.Contains(d, "B3-NEW") || strings.Contains(d, "not been made") || !strings.Contains(d, "Check this disc") {
		t.Errorf("the disc must say where it is recorded and what to do: %q", d)
	}
	r.b3want(t, discUnread, 0)
	vol := 0
	for _, v := range r.app.Store.Volumes() {
		if v.Label == "B3-NEW" {
			vol = v.ID
		}
	}
	if cp := currentCopyAt(t, r.chunk(), r.drive); vol == 0 || cp.VolumeID != vol || cp.VerifyOK != nil {
		t.Fatalf("volume %d, copy %+v", vol, cp)
	}
	if got := r.app.BurnQueueViews()[0].Discs[0].VolumeID; got != vol {
		t.Errorf("the view names volume %d, want %d", got, vol)
	}
	r.insert(t, shelf)
	if err := r.check(BurnVolume{ID: vol}); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
	if cp := currentCopyAt(t, r.chunk(), r.drive); cp.VolumeID != vol {
		t.Errorf("recorded on volume %d", cp.VolumeID)
	}
}

func TestB3_BurnAgainIsAskedFor(t *testing.T) {
	r := b3new(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	if err := r.app.BurnDiscAgain(r.qid, r.c.ID); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "PENDING", 0)
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
}

// A disc an earlier version marked failed because it read it too soon has no copy ID
// on record. A full read that matches still counts it.
func TestB3_DiscAnEarlierVersionMarkedFailed(t *testing.T) {
	r := b3new(t)
	disc := filepath.Join(t.TempDir(), "disc")
	r.load(t, disc)
	mustWrite(t, filepath.Join(disc, copyIDFile), "obelisk-copy-id 1\n00112233445566778899aabbccddeeff\n")
	b3oldFailure(r, "burned disc unreadable: no payload found")
	r.b3result(t, "burn_failed", false, true)

	b3otherDisc(t, r)
	if err := r.check(BurnVolume{ID: r.vol}); err == nil {
		t.Fatal("want an error")
	}
	r.b3want(t, "FAILED", 0)
	if len(r.chunk().Copies) != 1 {
		t.Errorf("a wrong disc recorded %+v", r.chunk().Copies)
	}
	r.insert(t, disc)
	if err := r.check(BurnVolume{ID: r.vol}); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
	// The earlier failure is history now: kept, and no longer a current failed copy.
	r.b3onVolume(t, r.vol)
	if n := len(r.chunk().Copies); n != 2 {
		t.Errorf("%d copies on record, want the retired one and the good one: %+v", n, r.chunk().Copies)
	}
}

// b3oldFailure leaves the queued disc and the catalog as an earlier version did when
// it read the drive before the disc was back.
func b3oldFailure(r *b3rig, detail string) {
	unreg := r.app.Store.EnsureUnregistered().ID
	r.app.Store.recordWrittenCopy(r.chunk(), unreg, r.drive, false, false, "", priorBuild{NotAPlace: true})
	q := r.app.Store.BurnQueue(r.qid)
	q.Discs[0].Status, q.Discs[0].Detail = "FAILED", detail
	r.app.Store.UpdateBurnQueue(q)
}

func TestB3_DefaultCommandDoesNotEject(t *testing.T) {
	if strings.Contains(defaultBurnCommand, "eject") {
		t.Errorf("the default burn command ejects the disc before it is read back: %s", defaultBurnCommand)
	}
}

// A disc with no verify folder is done, and is not called verified.
func TestB3_NoVerifyFolderIsNotCalledVerified(t *testing.T) {
	r := b3new(t)
	cfg := mustConfig(t, r.app)
	cfg.BurnVerifyMount = ""
	if err := writeConfigForTest(r.app, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 0)
	if cp := r.b3onVolume(t, r.vol); cp.VerifyOK != nil {
		t.Errorf("an unread copy is neither good nor bad: %+v", cp)
	}
	r.b3result(t, "burned_unchecked", true, true)
}

// ---- the drive, and what is said while waiting ---------------------------

func TestB3_ProgressSaysWhatToDo(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	b3wait(t, func(n int) {
		switch n {
		case 1:
			b3otherDisc(t, r)
		case 2:
			r.insert(t, shelf)
		}
	})
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	said := strings.Join(r.said, "\n")
	tray := strings.Index(said, "Close the tray to check this disc")
	again := strings.Index(said, "put it back in")
	reading := strings.Index(said, "Reading B3-PKG back")
	if tray < 0 || again < tray || reading < again {
		t.Errorf("progress said %q", r.said)
	}
	if reading >= 0 && strings.Contains(said[reading:], "Close the tray") {
		t.Errorf("the tray is asked for after the read began: %q", r.said)
	}
}

func TestB3_ShippedWaits(t *testing.T) {
	if b3shippedWait != 5*time.Minute || b3shippedCheck != 30*time.Second {
		t.Errorf("a burn waits %v and a check %v, want 5m and 30s", b3shippedWait, b3shippedCheck)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	close(stop)
	go func() { b3shippedPause(stop); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("the pause between two looks does not end when the wait is stopped")
	}
}

func TestB3_StopDuringTheReadSaysItDidNotStop(t *testing.T) {
	r := b3new(t)
	prev := readFault
	t.Cleanup(func() { readFault = prev })
	asked := false
	readFault = func(p string) error {
		if filepath.Dir(p) == r.drive {
			asked = true
			if r.app.StopBurnWait(r.qid) {
				t.Error("said it stopped while the disc was being read")
			}
		}
		return nil
	}
	b3wait(t, func(int) {})
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	if !asked {
		t.Fatal("the disc was not read")
	}
	r.b3want(t, "DONE", 1)
}

// ---- reading errors once the disc is known to be the one -----------------

func TestB3_UnreadableSectorsMakeAWrongDisc(t *testing.T) {
	r := b3new(t)
	prev := readFault
	t.Cleanup(func() { readFault = prev })
	readFault = func(p string) error {
		if filepath.Dir(p) == r.drive {
			return sampleDriveErr
		}
		return nil
	}
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.b3want(t, "FAILED", 0)
	r.b3result(t, "read_error", false, true)
}

func TestB3_UnreadableRepairFilesMakeAWrongDisc(t *testing.T) {
	r := b3new(t)
	prev := readFault
	t.Cleanup(func() { readFault = prev })
	bad := ""
	readFault = func(p string) error {
		if p == bad {
			return sampleDriveErr
		}
		return nil
	}
	r.burn = func() error {
		r.load(t, r.drive)
		sets, _ := filepath.Glob(filepath.Join(r.drive, "*.par2"))
		if len(sets) == 0 {
			t.Fatal("no repair files on the disc")
		}
		bad = sets[0] // listed, and its data cannot be read
		if err := os.Remove(bad); err != nil {
			t.Fatal(err)
		}
		return os.Mkdir(bad, 0o755)
	}
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.b3want(t, "FAILED", 0)
}

func TestB3_AFailedReadIsNotRepeatedThroughTheWait(t *testing.T) {
	r := b3new(t)
	prev := readFault
	t.Cleanup(func() { readFault = prev })
	reads := 0
	readFault = func(p string) error {
		if filepath.Dir(p) == r.drive {
			reads++
			return errors.New("the device is not ready")
		}
		return nil
	}
	b3wait(t, func(int) {})
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	if reads != 1 {
		t.Errorf("the disc was read %d times", reads)
	}
	r.b3want(t, "UNREAD", 0)
}

// ---- staging is not a disc -----------------------------------------------

// b3stuckID burns a disc that is not read back, with something else now at the name
// of the copy ID file in staging, so it cannot be removed afterwards.
func b3stuckID(t *testing.T, r *b3rig) {
	t.Helper()
	shelf := filepath.Join(t.TempDir(), "shelf")
	r.burn = func() error {
		r.load(t, shelf)
		idPath := filepath.Join(r.chunk().StagedDir, copyIDFile)
		b, err := os.ReadFile(idPath)
		if err != nil {
			return err
		}
		mustWrite(t, idPath+".held", string(b))
		return os.Rename(idPath+".held", idPath)
	}
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
}

func TestB3_ACopyIDLeftInStagingIsSaid(t *testing.T) {
	r := b3new(t)
	b3stuckID(t, r)
	if d := r.disc().Detail; !strings.Contains(d, copyIDFile+" could not be removed") {
		t.Errorf("detail %q", d)
	}
}

func TestB3_StagingNeverCountsForTheDisc(t *testing.T) {
	r := b3new(t)
	b3stuckID(t, r)
	staged := r.chunk().StagedDir
	if _, err := os.Stat(filepath.Join(staged, copyIDFile)); err != nil {
		t.Fatal("the setup needs the ID still in staging:", err)
	}
	_, _ = r.app.VerifyChunk(r.c.ID, staged)
	r.b3want(t, "UNREAD", 0)
	_, _ = r.app.VerifyCampaign(filepath.Dir(staged), VerifyB, noProg)
	r.b3want(t, "UNREAD", 0)
	for _, mount := range []string{staged, filepath.Dir(staged)} {
		cfg := mustConfig(t, r.app)
		cfg.BurnVerifyMount = mount
		if err := writeConfigForTest(r.app, cfg); err != nil {
			t.Fatal(err)
		}
		if err := r.check(BurnVolume{}); err == nil {
			t.Errorf("%s was read as a disc", mount)
		}
		r.b3want(t, "UNREAD", 0)
	}
}

// ---- what a later check does to the queue ---------------------------------

func TestB3_VerifyAMediumFindsTheWaitingDiscBad(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	flipByte(t, filepath.Join(shelf, payloadName(r.c)))
	if _, err := r.app.VerifyChunk(r.c.ID, shelf); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "FAILED", 0)
	r.b3result(t, "wrong", false, false)
}

func TestB3_ADoneDiscThatLaterFailsSaysSo(t *testing.T) {
	r := b3new(t)
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	flipByte(t, filepath.Join(r.drive, payloadName(r.c)))
	if _, err := r.app.VerifyChunk(r.c.ID, r.drive); err != nil {
		t.Fatal(err)
	}
	r.b3result(t, "check_failed", true, false)
	if d := r.view(t).Discs[0].Detail; !strings.Contains(d, "no longer counts") {
		t.Errorf("detail %q", d)
	}
}

func TestB3_AnUncheckedDiscCanBeChecked(t *testing.T) {
	r := b3new(t)
	cfg := mustConfig(t, r.app)
	cfg.BurnVerifyMount = ""
	if err := writeConfigForTest(r.app, cfg); err != nil {
		t.Fatal(err)
	}
	shelf := r.keep(t)
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	if d := r.disc().Detail; !strings.Contains(d, "check this disc") {
		t.Errorf("detail %q", d)
	}
	cfg.BurnVerifyMount = r.drive
	if err := writeConfigForTest(r.app, cfg); err != nil {
		t.Fatal(err)
	}
	if err := r.check(BurnVolume{}); err == nil {
		t.Fatal("an empty drive: want an error")
	}
	r.b3want(t, "DONE", 0)
	r.b3result(t, "burned_unchecked", true, true)
	r.insert(t, shelf)
	if err := r.check(BurnVolume{}); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
	r.b3result(t, "verified", true, false)
	if cp := r.b3onVolume(t, r.vol); normPath(cp.Path) != normPath(r.drive) {
		t.Errorf("recorded at %s", cp.Path)
	}
	if d := r.disc().Detail; d != "" {
		t.Errorf("still says %q", d)
	}
}

func TestB3_VerifyAMediumClearsTheUncheckedNote(t *testing.T) {
	r := b3new(t)
	cfg := mustConfig(t, r.app)
	cfg.BurnVerifyMount = ""
	if err := writeConfigForTest(r.app, cfg); err != nil {
		t.Fatal(err)
	}
	shelf := r.keep(t)
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	wantVerifies(t, r.app, r.c.ID, shelf)
	if d := r.disc().Detail; d != "" {
		t.Errorf("still says %q", d)
	}
}

func TestB3_EveryEarlierFailureTextCanBeChecked(t *testing.T) {
	r := b3new(t)
	b3oldFailure(r, "cannot hash burned payload: the device is not ready")
	r.b3result(t, "burn_failed", false, true)
}

// A check keeps to what was settled about two media with one ID, as Verify does.
func TestB3_CheckRespectsAConflictAndASetAsideDisc(t *testing.T) {
	for name, mark := range map[string]func(*Copy, string){
		"conflict": func(cp *Copy, drive string) { cp.Conflict = &CopyLocation{Path: "elsewhere"} },
		"setaside": func(cp *Copy, drive string) { cp.SetAside = []CopyLocation{{Path: drive}} },
	} {
		t.Run(name, func(t *testing.T) {
			r := b3new(t)
			shelf := r.keep(t)
			if _, err := r.next(); err == nil {
				t.Fatal("want an error")
			}
			c := r.chunk()
			r.app.Store.mu.Lock()
			mark(&c.Copies[0], r.drive)
			r.app.Store.mu.Unlock()
			r.insert(t, shelf)
			if err := r.check(BurnVolume{}); err == nil {
				t.Error("want a refusal")
			}
			r.b3want(t, "UNREAD", 0)
		})
	}
}

// ---- catalog and history ---------------------------------------------------

func TestB3_ASaveThatFailsAfterTheBurnIsNotABadDisc(t *testing.T) {
	r := b3new(t)
	r.burn = func() error {
		r.load(t, r.drive)
		r.app.Store.mu.Lock()
		r.app.Store.failSave = func() error { return errors.New("disk full (injected)") }
		r.app.Store.mu.Unlock()
		return nil
	}
	_, err := r.next()
	clearFailSave(r.app.Store)
	if err == nil {
		t.Fatal("want an error")
	}
	if d := r.disc(); d.Status != "UNREAD" {
		t.Errorf("disc is %s (%s), want UNREAD", d.Status, d.Detail)
	}
}

func b3current(c *Chunk) (ids []string) {
	for _, cp := range c.Copies {
		if !cp.Superseded {
			ids = append(ids, cp.CopyID)
		}
	}
	return ids
}

// A disc that is written over and then checked good takes the place of the unread
// copy it held.
func TestB3_ARewrittenDiscRetiresTheUnreadCopyItHeld(t *testing.T) {
	r := b3new(t)
	first := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	old := b3current(r.chunk())
	r.insert(t, first)
	r.qid = r.app.Store.AddBurnQueue(BurnQueue{Name: "Q2", MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: r.c.ID, Status: "PENDING"}}}).ID
	second := filepath.Join(t.TempDir(), "second")
	r.burn = func() error { b3empty(t, r.drive); r.load(t, second); return nil }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.insert(t, second)
	if err := r.check(BurnVolume{}); err != nil {
		t.Fatal(err)
	}
	if ids := b3current(r.chunk()); len(ids) != 1 || slices.Contains(ids, old[0]) {
		t.Errorf("current copies %v, the first disc's was %v", ids, old)
	}
}

// b3jobsEnd waits for every job to end and fails on one that did not succeed.
func b3jobsEnd(t *testing.T, app *App) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		running := false
		for _, j := range app.Store.Jobs() {
			running = running || j.Status == "RUNNING"
			if j.Status == "FAILED" {
				t.Fatalf("job failed: %s", j.Label)
			}
		}
		if !running {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a job did not end")
		}
	}
}

// ---- routes ------------------------------------------------------------------

func TestB3_Routes(t *testing.T) {
	r := b3new(t)
	mux := http.NewServeMux()
	burnRoutes(mux, r.app)
	post := func(path string) (int, map[string]any) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader("{}")))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	at := func(q, chunk int, what string) string {
		return "/api/burnqueues/" + strconv.Itoa(q) + "/discs/" + strconv.Itoa(chunk) + "/" + what
	}
	for _, path := range []string{
		at(999, r.c.ID, "check"), at(r.qid, 999, "check"),
		at(999, r.c.ID, "again"), at(r.qid, 999, "again"),
		"/api/burnqueues/999/stop-waiting",
	} {
		if code, out := post(path); code != 404 {
			t.Errorf("%s: %d %v, want 404", path, code, out)
		}
	}
	if code, out := post(at(r.qid, r.c.ID, "again")); code != 409 {
		t.Errorf("again on a disc not burned: %d %v", code, out)
	}
	if code, out := post("/api/burnqueues/" + strconv.Itoa(r.qid) + "/stop-waiting"); code != 200 || out["stopped"] != false {
		t.Errorf("stop-waiting with no wait: %d %v", code, out)
	}
	shelf := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.insert(t, shelf)
	code, out := post(at(r.qid, r.c.ID, "check"))
	if code != 200 {
		t.Fatalf("check: %d %v", code, out)
	}
	b3jobsEnd(t, r.app)
	r.b3want(t, "DONE", 1)
	if code, out := post(at(r.qid, r.c.ID, "again")); code != 409 {
		t.Errorf("again on a done disc: %d %v", code, out)
	}
}

// ---- which folder is staging ----------------------------------------------

// b3staging is the configured staging folder.
func b3staging(t *testing.T, r *b3rig) string {
	t.Helper()
	return mustConfig(t, r.app).StagingDir
}

// b3link makes link stand for the folder target.
func b3link(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Skipf("SKIP (NOT TESTED): no directory junctions here: %v: %s", err, out)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("SKIP (NOT TESTED): no symbolic links here: %v", err)
	}
}

// b3copyUnder writes a real copy of the package to dest and returns its folder.
func b3copyUnder(t *testing.T, r *b3rig, dest string) string {
	t.Helper()
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := r.app.WriteChunk(r.c.ID, dest, 0, 0, 0, r.vol, noProg); err != nil {
		t.Fatal(err)
	}
	if n := r.chunk().VerifiedCopyCount(); n != 1 {
		t.Fatalf("%d verified copies after the write", n)
	}
	return filepath.Join(dest, r.c.Name)
}

// b3checks are the ways a copy at dir (under dest) is found damaged or unreadable.
func b3checks(t *testing.T) map[string]func(r *b3rig, dest, dir string) {
	damage := func(dir string, r *b3rig) { flipByte(t, filepath.Join(dir, payloadName(r.c))) }
	readError := func(dir string) {
		prev := readFault
		t.Cleanup(func() { readFault = prev })
		readFault = func(p string) error {
			if filepath.Dir(p) == dir {
				return sampleDriveErr
			}
			return nil
		}
	}
	return map[string]func(r *b3rig, dest, dir string){
		"verify package": func(r *b3rig, dest, dir string) {
			damage(dir, r)
			_, _ = r.app.VerifyChunk(r.c.ID, dest)
		},
		"verify a medium": func(r *b3rig, dest, dir string) {
			damage(dir, r)
			_, _ = r.app.VerifyCampaign(dest, VerifyB, noProg)
		},
		"read error": func(r *b3rig, dest, dir string) {
			readError(dir)
			_, _ = r.app.VerifyChunk(r.c.ID, dest)
		},
		"restore": func(r *b3rig, dest, dir string) {
			damage(dir, r)
			enc := findPayload(dest, r.chunk())
			r.app.recordRestoreDamage(r.chunk(), r.app.restoreReadOf(r.chunk(), dest, enc), enc, false)
		},
	}
}

func TestB3_DamageUnderTheStagingFolderIsRecorded(t *testing.T) {
	for name, check := range b3checks(t) {
		t.Run(name, func(t *testing.T) {
			r := b3new(t)
			dest := filepath.Join(b3staging(t, r), "Copies")
			dir := b3copyUnder(t, r, dest)
			check(r, dest, dir)
			if n := r.chunk().VerifiedCopyCount(); n != 0 {
				t.Errorf("%d verified copies after damage was found: %+v", n, r.chunk().Copies)
			}
		})
	}
}

func TestB3_AGoodCopyUnderTheStagingFolderIsCredited(t *testing.T) {
	r := b3new(t)
	dest := filepath.Join(b3staging(t, r), "Copies")
	b3copyUnder(t, r, dest)
	wantVerifies(t, r.app, r.c.ID, dest)
}

func TestB3_AFlatPackageAboveStagingIsAChecked(t *testing.T) {
	r := b3new(t)
	written := b3copyUnder(t, r, t.TempDir())
	flat := t.TempDir()
	copyFolderFiles(t, written, flat, all)
	b3empty(t, written)
	cfg := mustConfig(t, r.app)
	cfg.StagingDir = filepath.Join(flat, "staging")
	if err := os.MkdirAll(cfg.StagingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeConfigForTest(r.app, cfg); err != nil {
		t.Fatal(err)
	}
	wantVerifies(t, r.app, r.c.ID, flat)
	flipByte(t, filepath.Join(flat, payloadName(r.c)))
	if _, err := r.app.VerifyChunk(r.c.ID, flat); err != nil {
		t.Fatal(err)
	}
	if n := r.chunk().VerifiedCopyCount(); n != 0 {
		t.Errorf("%d verified copies after damage was found", n)
	}
}

// Staging reached by another name is still staging.
func TestB3_StagingByAnotherNameNeverCounts(t *testing.T) {
	for name, alias := range map[string]func(t *testing.T, r *b3rig) string{
		"junction to the package": func(t *testing.T, r *b3rig) string {
			link := filepath.Join(t.TempDir(), "j")
			b3link(t, link, r.chunk().StagedDir)
			return link
		},
		"junction to staging": func(t *testing.T, r *b3rig) string {
			link := filepath.Join(t.TempDir(), "j")
			b3link(t, link, b3staging(t, r))
			return link
		},
		"long path form": func(t *testing.T, r *b3rig) string {
			if runtime.GOOS != "windows" {
				t.Skip("a Windows path form")
			}
			return `\\?\` + strings.ToUpper(r.chunk().StagedDir)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := b3new(t)
			b3stuckID(t, r)
			at := alias(t, r)
			_, _ = r.app.VerifyChunk(r.c.ID, at)
			_, _ = r.app.VerifyCampaign(at, VerifyB, noProg)
			r.b3want(t, "UNREAD", 0)
			cfg := mustConfig(t, r.app)
			cfg.BurnVerifyMount = at
			if err := writeConfigForTest(r.app, cfg); err != nil {
				t.Fatal(err)
			}
			if err := r.check(BurnVolume{}); err == nil {
				t.Errorf("%s was read as a disc", at)
			}
			r.b3want(t, "UNREAD", 0)
		})
	}
}

// What is wrong with the staged folder says nothing about the disc whose ID it holds.
func TestB3_DamageInStagingSaysNothingAboutTheDisc(t *testing.T) {
	for name, check := range b3checks(t) {
		t.Run(name, func(t *testing.T) {
			r := b3new(t)
			b3stuckID(t, r)
			staged := r.chunk().StagedDir
			check(r, staged, staged)
			r.b3want(t, "UNREAD", 0)
			if cp := r.b3onVolume(t, r.vol); cp.VerifyOK != nil {
				t.Errorf("the disc's copy was marked: %+v", cp)
			}
		})
	}
}

// ---- a read error is not the last word -------------------------------------

// b3fault reports a drive read error for the payload in dir while *on is true.
func b3fault(t *testing.T, dir string) (on *bool) {
	t.Helper()
	prev := readFault
	t.Cleanup(func() { readFault = prev })
	yes := true
	readFault = func(p string) error {
		if yes && filepath.Dir(p) == dir {
			return sampleDriveErr
		}
		return nil
	}
	return &yes
}

// b3readError burns a disc whose first read meets a read error.
func b3readError(t *testing.T, r *b3rig) (on *bool) {
	t.Helper()
	on = b3fault(t, r.drive)
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	return on
}

func TestB3_AReadErrorKeepsTheDiscCheckable(t *testing.T) {
	r := b3new(t)
	on := b3readError(t, r)
	r.b3want(t, "FAILED", 0)
	r.b3result(t, "read_error", false, true)
	cp := r.b3onVolume(t, r.vol)
	if cp.CopyID == "" || cp.VerifyOK == nil || *cp.VerifyOK {
		t.Errorf("the copy keeps its ID and records the failed check: %+v", cp)
	}
	const say = "The drive could not read all of this disc. Clean it or try another drive, then check again."
	if d := r.disc().Detail; !strings.HasPrefix(d, say) {
		t.Errorf("detail %q", d)
	}
	if n, err := r.app.ResetBurnQueue(r.qid); err != nil || n != 0 {
		t.Errorf("retry set %d disc(s) to burn again (%v)", n, err)
	}
	if err := r.check(BurnVolume{}); err == nil { // still unreadable
		t.Error("want an error")
	}
	r.b3result(t, "read_error", false, true)
	*on = false
	if err := r.check(BurnVolume{}); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
	r.b3onVolume(t, r.vol)
}

func TestB3_AReadErrorThenAMismatchIsFinal(t *testing.T) {
	for name, look := range map[string]func(r *b3rig){
		"check":  func(r *b3rig) { _ = r.check(BurnVolume{}) },
		"verify": func(r *b3rig) { _, _ = r.app.VerifyChunk(r.c.ID, r.drive) },
	} {
		t.Run(name, func(t *testing.T) {
			r := b3new(t)
			on := b3readError(t, r)
			*on = false
			flipByte(t, filepath.Join(r.drive, payloadName(r.c)))
			look(r)
			r.b3want(t, "FAILED", 0)
			r.b3result(t, "wrong", false, false)
		})
	}
}

func TestB3_VerifyAMediumMeetsAReadErrorAndThenReads(t *testing.T) {
	for name, verify := range map[string]func(r *b3rig, dir string){
		"package": func(r *b3rig, dir string) { _, _ = r.app.VerifyChunk(r.c.ID, dir) },
		"medium":  func(r *b3rig, dir string) { _, _ = r.app.VerifyCampaign(dir, VerifyB, noProg) },
	} {
		t.Run(name, func(t *testing.T) {
			r := b3new(t)
			shelf := r.keep(t)
			if _, err := r.next(); err == nil {
				t.Fatal("want an error")
			}
			r.insert(t, shelf)
			on := b3fault(t, r.drive)
			verify(r, r.drive)
			r.b3want(t, "FAILED", 0)
			r.b3result(t, "read_error", false, true)
			*on = false
			verify(r, r.drive)
			r.b3want(t, "DONE", 1)
		})
	}
}

func TestB3_AReadErrorDiscCanBeBurnedAgainWhenAsked(t *testing.T) {
	r := b3new(t)
	b3readError(t, r)
	if err := r.app.BurnDiscAgain(r.qid, r.c.ID); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "PENDING", 0)
}

// ---- which older copy a later check may retire -----------------------------

// b3twoBurns leaves a first disc unread, and a second one unread that was burned with
// the first still in the drive. It returns where each disc is.
func b3twoBurns(t *testing.T, r *b3rig) (first, second string) {
	t.Helper()
	first = r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.insert(t, first)
	r.qid = r.app.Store.AddBurnQueue(BurnQueue{Name: "Q2", MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: r.c.ID, Status: "PENDING"}}}).ID
	second = filepath.Join(t.TempDir(), "second")
	r.burn = func() error { b3empty(t, r.drive); r.load(t, second); return nil }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	return first, second
}

func TestB3_ACheckKeepsAnOlderCopyVerifiedSinceTheBurn(t *testing.T) {
	r := b3new(t)
	first, second := b3twoBurns(t, r)
	wantVerifies(t, r.app, r.c.ID, first)
	r.insert(t, second)
	if err := r.check(BurnVolume{}); err != nil {
		t.Fatal(err)
	}
	// Two discs recorded on one volume count once, so count the copies themselves.
	good := 0
	for _, cp := range r.chunk().Copies {
		if !cp.Superseded && cp.VerifyOK != nil && *cp.VerifyOK {
			good++
		}
	}
	if good != 2 {
		t.Errorf("%d verified copies current, want 2: %+v", good, r.chunk().Copies)
	}
}

// ---- burn again gives up a disc only once there is a better one -------------

// b3givenUp leaves a disc unread and asks for it to be burned again.
func b3givenUp(t *testing.T, r *b3rig) (first string) {
	t.Helper()
	first = r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	if err := r.app.BurnDiscAgain(r.qid, r.c.ID); err != nil {
		t.Fatal(err)
	}
	return first
}

func TestB3_AGivenUpDiscThatReadsGoodStillCounts(t *testing.T) {
	r := b3new(t)
	first := b3givenUp(t, r)
	if n := len(b3current(r.chunk())); n != 1 {
		t.Fatalf("%d current copies before the replacement is burned", n)
	}
	wantVerifies(t, r.app, r.c.ID, first)
	// The replacement is another disc, so another volume.
	r.vol = r.app.Store.AddVolume(Volume{Label: "B3-DISC-2", Kind: "OPTICAL"}).ID
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	if n := r.chunk().VerifiedCopyCount(); n != 2 {
		t.Errorf("%d verified copies, want both discs: %+v", n, r.chunk().Copies)
	}
}

func TestB3_AGoodReplacementRetiresTheGivenUpDisc(t *testing.T) {
	for _, later := range []bool{false, true} {
		t.Run(strconv.FormatBool(later), func(t *testing.T) {
			r := b3new(t)
			b3givenUp(t, r)
			old := b3current(r.chunk())
			second := filepath.Join(t.TempDir(), "second")
			r.burn = func() error {
				if later {
					r.load(t, second)
				} else {
					r.load(t, r.drive)
				}
				return nil
			}
			_, err := r.next()
			if later {
				if err == nil {
					t.Fatal("want an error")
				}
				if n := len(b3current(r.chunk())); n != 2 {
					t.Fatalf("%d current copies before the replacement is read", n)
				}
				r.insert(t, second)
				err = r.check(BurnVolume{})
			}
			if err != nil {
				t.Fatal(err)
			}
			if ids := b3current(r.chunk()); len(ids) != 1 || slices.Contains(ids, old[0]) || len(r.chunk().Copies) != 2 {
				t.Errorf("current %v, the given-up disc was %v, %d on record", ids, old, len(r.chunk().Copies))
			}
		})
	}
}

// ---- repair files that could not be read just now --------------------------

// b3unreadPar2 puts a folder where a repair file of the disc in dir is, so it is
// listed and cannot be read, and returns what puts the file back.
func b3unreadPar2(t *testing.T, dir string) (restore func()) {
	t.Helper()
	sets, _ := filepath.Glob(filepath.Join(dir, "*.par2"))
	if len(sets) == 0 {
		t.Fatal("no repair files on the disc")
	}
	p := sets[0]
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, p, string(b))
	}
}

func TestB3_UnreadRepairFilesAreNotABadDisc(t *testing.T) {
	for name, verify := range map[string]func(r *b3rig, dir string){
		"package": func(r *b3rig, dir string) { _, _ = r.app.VerifyChunk(r.c.ID, dir) },
		"medium":  func(r *b3rig, dir string) { _, _ = r.app.VerifyCampaign(dir, VerifyB, noProg) },
	} {
		t.Run(name, func(t *testing.T) {
			r := b3new(t)
			shelf := r.keep(t)
			if _, err := r.next(); err == nil {
				t.Fatal("want an error")
			}
			r.insert(t, shelf)
			restore := b3unreadPar2(t, r.drive)
			verify(r, r.drive)
			r.b3want(t, "FAILED", 0)
			r.b3result(t, "read_error", false, true)
			if d := r.disc().Detail; !strings.HasPrefix(d, burnReadErrorText) {
				t.Errorf("detail %q", d)
			}
			restore()
			verify(r, r.drive)
			r.b3want(t, "DONE", 1)
		})
	}
}

// A disc found wrong by one check and read whole by a later one is done.
func TestB3_AFailedDiscThatLaterVerifiesIsDone(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	r.insert(t, shelf)
	flipByte(t, filepath.Join(r.drive, payloadName(r.c)))
	if _, err := r.app.VerifyChunk(r.c.ID, r.drive); err != nil {
		t.Fatal(err)
	}
	r.b3result(t, "wrong", false, false)
	r.insert(t, shelf)
	wantVerifies(t, r.app, r.c.ID, r.drive)
	r.b3want(t, "DONE", 1)
}

func TestB3_ADoneDiscThatMeetsAReadErrorCanBeChecked(t *testing.T) {
	r := b3new(t)
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	on := b3fault(t, r.drive)
	if _, err := r.app.VerifyChunk(r.c.ID, r.drive); err != nil {
		t.Fatal(err)
	}
	r.b3result(t, "read_error", false, true)
	if d := r.view(t).Discs[0].Detail; !strings.HasPrefix(d, burnReadErrorText) || strings.Contains(d, "new blank") {
		t.Errorf("detail %q", d)
	}
	*on = false
	if err := r.check(BurnVolume{}); err != nil {
		t.Fatal(err)
	}
	r.b3want(t, "DONE", 1)
}

// The stored detail is what says a disc had a read error: queues already saved are
// read back by these words.
func TestB3_ReadErrorTextIsPinned(t *testing.T) {
	const stored = "The drive could not read all of this disc. Clean it or try another drive, then check again."
	if burnReadErrorText != stored {
		t.Errorf("burnReadErrorText is %q", burnReadErrorText)
	}
	at := time.Now()
	if !readFailed(&BurnDisc{Status: "FAILED", BurnedAt: &at, Detail: stored + " (The drive reported: x)"}) {
		t.Error("a saved read error is not read as one")
	}
}

// ---- a disc checked during the burn is not the one written over ------------

// b3shown writes a copy of another package and puts its disc in the drive.
func b3shown(t *testing.T, r *b3rig) (other *Chunk, medium string) {
	t.Helper()
	other, medium, _ = copiedPackage(t, r.app, "B3-OTHER")
	copyFolderFiles(t, filepath.Join(medium, other.Name), r.drive, all)
	return other, medium
}

func b3burnWithCheck(t *testing.T, r *b3rig, look func()) {
	t.Helper()
	shelf := filepath.Join(t.TempDir(), "shelf")
	r.burn = func() error { b3empty(t, r.drive); r.load(t, shelf); return nil }
	b3wait(t, func(n int) {
		if n == 1 {
			look()
			r.insert(t, shelf)
		}
	})
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
}

func TestB3_AnotherPackagesDiscVerifiedDuringTheWaitStillCounts(t *testing.T) {
	r := b3new(t)
	other, medium := b3shown(t, r)
	b3burnWithCheck(t, r, func() { wantVerifies(t, r.app, other.ID, medium) })
	if n := r.app.Store.Chunk(other.ID).VerifiedCopyCount(); n != 1 {
		t.Errorf("%d verified copies of the other package: %+v", n, r.app.Store.Chunk(other.ID).Copies)
	}
	if d := r.disc().Detail; strings.Contains(d, "no longer counts") {
		t.Errorf("detail %q", d)
	}
}

func TestB3_AnotherPackagesDiscNotCheckedIsStillRetired(t *testing.T) {
	r := b3new(t)
	other, _ := b3shown(t, r)
	b3burnWithCheck(t, r, func() {})
	if ids := b3current(r.app.Store.Chunk(other.ID)); len(ids) != 0 {
		t.Errorf("the copy written over is still current: %v", ids)
	}
	if d := r.disc().Detail; !strings.Contains(d, "no longer counts") {
		t.Errorf("detail %q", d)
	}
}

// ---- a copy in a folder the staging setting now names ----------------------

func TestB3_ACopyWhereStagingNowPointsIsCreditedAfterARepair(t *testing.T) {
	r := b3new(t)
	dest := t.TempDir()
	dir := b3copyUnder(t, r, dest)
	cfg := mustConfig(t, r.app)
	cfg.StagingDir = dest
	if err := writeConfigForTest(r.app, cfg); err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(dir, payloadName(r.c))
	flipByte(t, payload)
	if _, err := r.app.VerifyChunk(r.c.ID, dest); err != nil {
		t.Fatal(err)
	}
	if n := r.chunk().VerifiedCopyCount(); n != 0 {
		t.Fatalf("%d verified copies after damage", n)
	}
	flipByte(t, payload)
	wantVerifies(t, r.app, r.c.ID, dest)
}

// ---- a check that runs while another disc is being burned over -------------

// b3checkDuringBurn starts a check of the package whose copy is at medium and holds
// it at its first read. finish lets it go and waits for it.
func b3checkDuringBurn(t *testing.T, medium string, verify func()) (start, finish func()) {
	t.Helper()
	reached, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	prev := readFault
	t.Cleanup(func() { readFault = prev })
	var first sync.Once
	readFault = func(p string) error {
		if pathRelated(p, medium) {
			first.Do(func() { close(reached); <-release })
		}
		return nil
	}
	return func() {
			go func() { defer close(done); verify() }()
			select {
			case <-reached:
			case <-done:
				t.Error("the check ended without reading")
			}
		}, func() {
			close(release)
			<-done
		}
}

// b3overwrite is a burner that writes this package's disc over what the drive shows.
func b3overwrite(t *testing.T, r *b3rig, shelf string) {
	b3empty(t, r.drive)
	r.load(t, r.drive)
	r.load(t, shelf)
}

func b3otherCount(r *b3rig, id int) int { return r.app.Store.Chunk(id).VerifiedCopyCount() }

func TestB3_ACheckThatEndsWhileTheBurnerRunsDoesNotCount(t *testing.T) {
	for name, fails := range map[string]bool{"the burn works": false, "the burn fails": true} {
		t.Run(name, func(t *testing.T) {
			r := b3new(t)
			other, medium := b3shown(t, r)
			shelf := filepath.Join(t.TempDir(), "shelf")
			r.burn = func() error {
				_, _ = r.app.VerifyChunk(other.ID, medium) // before anything is written
				b3overwrite(t, r, shelf)
				if fails {
					return errors.New("exit status 5")
				}
				return nil
			}
			if _, err := r.next(); (err != nil) != fails {
				t.Fatal(err)
			}
			if n := b3otherCount(r, other.ID); n != 0 {
				t.Errorf("%d verified copies of the disc written over: %+v", n, r.app.Store.Chunk(other.ID).Copies)
			}
		})
	}
}

// A copy that had no credit to hold back gains none from a check during the burn.
func TestB3_AnUncreditedDiscGainsNothingWhileItIsBurnedOver(t *testing.T) {
	r := b3new(t)
	other, medium := b3shown(t, r)
	c := r.app.Store.Chunk(other.ID)
	r.app.Store.mu.Lock()
	c.Copies[0].VerifyOK = nil
	r.app.Store.mu.Unlock()
	r.burn = func() error {
		_, _ = r.app.VerifyChunk(other.ID, medium)
		b3overwrite(t, r, t.TempDir())
		return nil
	}
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	if n := b3otherCount(r, other.ID); n != 0 {
		t.Errorf("%d verified copies of the disc written over", n)
	}
}

func TestB3_ACheckStartedBeforeTheBurnerEndedDoesNotCount(t *testing.T) {
	for name, kind := range map[string]struct {
		readBack bool
		verify   func(r *b3rig, id int, medium string)
	}{
		"package, read back":     {true, func(r *b3rig, id int, m string) { _, _ = r.app.VerifyChunk(id, m) }},
		"medium, read back":      {true, func(r *b3rig, _ int, m string) { _, _ = r.app.VerifyCampaign(m, VerifyB, noProg) }},
		"package, not read back": {false, func(r *b3rig, id int, m string) { _, _ = r.app.VerifyChunk(id, m) }},
	} {
		t.Run(name, func(t *testing.T) {
			r := b3new(t)
			other, medium := b3shown(t, r)
			start, finish := b3checkDuringBurn(t, medium, func() { kind.verify(r, other.ID, medium) })
			shelf := filepath.Join(t.TempDir(), "shelf")
			r.burn = func() error {
				start()
				b3empty(t, r.drive)
				r.load(t, shelf)
				return nil
			}
			if kind.readBack { // the check ends during the wait, then the disc is read
				b3wait(t, func(n int) {
					if n == 1 {
						finish()
						r.insert(t, shelf)
					}
				})
			}
			_, err := r.next()
			if (err == nil) != kind.readBack {
				t.Fatal(err)
			}
			if !kind.readBack {
				finish()
			}
			if n := b3otherCount(r, other.ID); n != 0 {
				t.Errorf("%d verified copies of the disc written over: %+v", n, r.app.Store.Chunk(other.ID).Copies)
			}
		})
	}
}

func TestB3_ABurnThatNeverStartedKeepsWhatWasThere(t *testing.T) {
	r := b3new(t)
	other, medium := b3shown(t, r)
	r.burn = func() error {
		_, _ = r.app.VerifyChunk(other.ID, medium)
		return &burnNotStarted{errors.New("no such program")}
	}
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	if n := b3otherCount(r, other.ID); n != 1 {
		t.Errorf("%d verified copies, want 1", n)
	}
}

// ---- staging that was moved ------------------------------------------------

func TestB3_MovedStagingNeverCounts(t *testing.T) {
	r := b3new(t)
	b3stuckID(t, r)
	old := b3staging(t, r)
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(old, moved); err != nil {
		t.Fatal(err)
	}
	cfg := mustConfig(t, r.app)
	cfg.StagingDir = moved
	if err := writeConfigForTest(r.app, cfg); err != nil {
		t.Fatal(err)
	}
	_, _ = r.app.VerifyCampaign(moved, VerifyB, noProg)
	r.b3want(t, "UNREAD", 0)
	_, _ = r.app.VerifyChunk(r.c.ID, moved)
	r.b3want(t, "UNREAD", 0)
}

// ---- one rule: nothing counts for a disc a burner may be writing over ------

// b3reopened is the catalog as it is on disk now: what a crash would leave.
func b3reopened(t *testing.T, r *b3rig) *Store {
	t.Helper()
	dir := t.TempDir()
	copyFolderFiles(t, r.data, dir, func(n string) bool {
		return strings.HasPrefix(n, "catalog.") && !strings.HasSuffix(n, "-shm")
	})
	s, err := openTestStore(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestB3_ACrashWhileTheBurnerRunsLeavesNoCredit(t *testing.T) {
	r := b3new(t)
	other, medium := b3shown(t, r)
	r.burn = func() error {
		_, _ = r.app.VerifyChunk(other.ID, medium)
		if n := b3reopened(t, r).Chunk(other.ID).VerifiedCopyCount(); n != 0 {
			t.Errorf("%d verified copies on disk while the disc is being written", n)
		}
		b3overwrite(t, r, t.TempDir())
		return nil
	}
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
}

// A burner that fails without writing leaves a check that runs on past it alone.
func TestB3_ABurnThatNeverWroteLetsARunningCheckCount(t *testing.T) {
	r := b3new(t)
	other, medium := b3shown(t, r)
	start, finish := b3checkDuringBurn(t, medium, func() { _, _ = r.app.VerifyChunk(other.ID, medium) })
	r.burn = func() error { start(); return errors.New("exit status 5") }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	finish()
	if cp := r.app.Store.Chunk(other.ID).Copies[0]; cp.VerifyOK == nil || !*cp.VerifyOK || cp.LastCheckAt == nil || !cp.LastCheckAt.After(*cp.WrittenAt) {
		t.Errorf("the check after a burn that wrote nothing: %+v", cp)
	}
}

func TestB3_AHardDriveCopyCheckedAcrossTheBurnerCounts(t *testing.T) {
	r := b3new(t)
	other, medium := b3shown(t, r)
	hdd := t.TempDir()
	if _, err := r.app.WriteChunk(other.ID, hdd, 0, 0, 0, r.app.Store.AddVolume(Volume{Label: "B3-HDD", Kind: "HDD"}).ID, noProg); err != nil {
		t.Fatal(err)
	}
	start, finish := b3checkDuringBurn(t, hdd, func() { wantVerifiesQuietly(t, r, other.ID, hdd) })
	r.burn = func() error { start(); b3overwrite(t, r, t.TempDir()); return nil }
	b3wait(t, func(int) {})
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	finish()
	if n := b3otherCount(r, other.ID); n != 1 {
		t.Errorf("%d verified copies, want the hard drive one: %+v (%s)", n, r.app.Store.Chunk(other.ID).Copies, medium)
	}
}

func wantVerifiesQuietly(t *testing.T, r *b3rig, id int, dir string) {
	res, err := r.app.VerifyChunk(id, dir)
	if err != nil {
		t.Errorf("verify: %v", err)
		return
	}
	if n, _ := res["credited"].(int); n != 1 {
		t.Errorf("credited %v: %v", res["credited"], res["not_credited"])
	}
}

// b3secondBurn builds another package and burns it over the drive, which the
// stand-in burner leaves showing what it showed.
func b3secondBurn(t *testing.T, r *b3rig) func() {
	t.Helper()
	c, _ := privateChunk(t, r.app, "B3-SECOND", false)
	qid := r.app.Store.AddBurnQueue(BurnQueue{Name: "Q-second", MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: c.ID, Status: "PENDING"}}}).ID
	return func() {
		prevBurn, prevFor := r.burn, burnDiscWaitFor
		r.burn, burnDiscWaitFor = nil, 0
		defer func() { r.burn, burnDiscWaitFor = prevBurn, prevFor }()
		_, _ = r.app.BurnNextOn(qid, BurnVolume{}, noProg)
	}
}

// b3atFirstRead runs do just before the disc in the drive is first read.
func b3atFirstRead(t *testing.T, r *b3rig, do func()) {
	t.Helper()
	prev := readFault
	t.Cleanup(func() { readFault = prev })
	done := false
	readFault = func(p string) error {
		if !done && filepath.Dir(p) == r.drive {
			done = true
			do()
		}
		return nil
	}
}

func TestB3_CheckThisDiscAcrossAnotherBurnDoesNotCount(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	burnOver := b3secondBurn(t, r)
	r.insert(t, shelf)
	b3atFirstRead(t, r, burnOver)
	if err := r.check(BurnVolume{}); err == nil {
		t.Error("want a refusal")
	}
	r.b3want(t, "UNREAD", 0)
}

func TestB3_AReadBackAcrossAnotherBurnDoesNotCount(t *testing.T) {
	r := b3new(t)
	burnOver := b3secondBurn(t, r)
	b3atFirstRead(t, r, burnOver)
	r.burn = func() error { r.load(t, r.drive); return nil }
	if _, err := r.next(); err == nil {
		t.Error("want an error")
	}
	r.b3want(t, "UNREAD", 0)
}

func TestB3_AFailedCheckAcrossTheBurnerBecomesHistory(t *testing.T) {
	r := b3new(t)
	other, medium := b3shown(t, r)
	flipByte(t, filepath.Join(medium, other.Name, payloadName(other))) // read as it is written over
	start, finish := b3checkDuringBurn(t, medium, func() { _, _ = r.app.VerifyChunk(other.ID, medium) })
	shelf := filepath.Join(t.TempDir(), "shelf")
	r.burn = func() error { start(); b3empty(t, r.drive); r.load(t, shelf); return nil }
	b3wait(t, func(n int) {
		if n == 1 {
			finish()
			r.insert(t, shelf)
		}
	})
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	if ids := b3current(r.app.Store.Chunk(other.ID)); len(ids) != 0 {
		t.Errorf("the disc written over is still current: %+v", r.app.Store.Chunk(other.ID).Copies)
	}
	if d := r.disc().Detail; !strings.Contains(d, "no longer counts") {
		t.Errorf("detail %q", d)
	}
}

// ---- adopting while a disc is burned ----------------------------------------

// b3foreign puts a package this catalog does not know into dir, and returns a
// function that adopts from there.
func b3foreign(t *testing.T, r *b3rig, dir string) (adopt func(progress func(float64, string)), verified func() int) {
	t.Helper()
	makeLegacyTar(t, nativeTools(t), dir, "b3-foreign", map[string][]byte{"a.txt": []byte("from another catalog\n")})
	coll := r.app.Store.AddCollection("B3-adopted")
	vol := r.app.Store.AddVolume(Volume{Label: "B3-ADOPT", Kind: "OPTICAL"})
	return func(progress func(float64, string)) {
			if _, err := r.app.AdoptMedia(dir, coll.ID, vol.ID, false, progress); err != nil {
				t.Errorf("adopt: %v", err)
			}
		}, func() (n int) {
			found := false
			for _, c := range r.app.Store.Chunks(0) {
				if c.CollectionID == coll.ID {
					found, n = true, n+c.VerifiedCopyCount()
				}
			}
			if !found {
				t.Error("nothing was adopted")
			}
			return n
		}
}

func TestB3_AdoptingTheDiscBeingBurnedOverIsNotVerified(t *testing.T) {
	r := b3new(t)
	adopt, verified := b3foreign(t, r, r.drive)
	r.burn = func() error {
		adopt(noProg)
		b3overwrite(t, r, t.TempDir())
		return nil
	}
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	if n := verified(); n != 0 {
		t.Errorf("%d verified copies of the adopted disc", n)
	}
}

func TestB3_AnAdoptionThatSpansTheBurnerIsNotVerified(t *testing.T) {
	r := b3new(t)
	adopt, verified := b3foreign(t, r, r.drive)
	reached, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	r.burn = func() error {
		var first sync.Once
		go func() {
			defer close(done)
			adopt(func(_ float64, m string) {
				if strings.HasPrefix(m, "hashing") {
					first.Do(func() { close(reached); <-release })
				}
			})
		}()
		select {
		case <-reached:
		case <-done:
			t.Error("the adoption did not read")
		}
		return errors.New("exit status 5")
	}
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	close(release)
	<-done
	if n := verified(); n != 0 {
		t.Errorf("%d verified copies of the adopted disc", n)
	}
}

func TestB3_AdoptingFromAnotherFolderDuringABurnIsUnaffected(t *testing.T) {
	r := b3new(t)
	adopt, verified := b3foreign(t, r, t.TempDir())
	r.burn = func() error {
		adopt(noProg)
		r.load(t, r.drive)
		return nil
	}
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	if n := verified(); n != 1 {
		t.Errorf("%d verified copies, want 1", n)
	}
}

// A verify folder that turns out to be another drive's records nothing: no volume is
// made, and the queue says the disc was burned.
func TestB3_ARefusedDriveMakesNoVolumeAndSaysItWasBurned(t *testing.T) {
	r := b3new(t)
	r.app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
	burned := false
	rc1Identity(t, func(p string) (string, string) {
		if burned && rc1Under(p, r.drive) {
			return "SER-B", "PART-B"
		}
		return "SER-SYSTEM", "PART-SYSTEM"
	})
	r.burn = func() error { burned = true; r.load(t, r.drive); return nil }
	if _, err := r.app.BurnNextOn(r.qid, BurnVolume{New: &Volume{Label: "B3-NEW", Kind: "OPTICAL"}}, noProg); err == nil {
		t.Fatal("want an error")
	}
	for _, v := range r.app.Store.Volumes() {
		if v.Label == "B3-NEW" {
			t.Error("a volume was made for a copy that was not recorded")
		}
	}
	if d := r.app.BurnQueueViews()[0].Discs[0]; d.Result != "not_recorded" || d.CanCheck {
		t.Errorf("the queue says %q, can check %v: %q", d.Result, d.CanCheck, d.Detail)
	}
}

// b3noLookup makes finding where a folder really is fail, as a drive that is not ready
// does, until the returned function is called.
func b3noLookup(t *testing.T) (restore func()) {
	t.Helper()
	prev := locateBurnFolder
	t.Cleanup(func() { locateBurnFolder = prev })
	locateBurnFolder = func(string) (gateFolder, error) { return gateFolder{}, errors.New("the device is not ready") }
	return func() { locateBurnFolder = prev }
}

func TestB3_AFolderThatCannotBeLocatedStillOverlaps(t *testing.T) {
	for name, atBurnStart := range map[string]bool{"the folder adopted from": false, "the verify folder": true} {
		t.Run(name, func(t *testing.T) {
			r := b3new(t)
			adopt, verified := b3foreign(t, r, r.drive)
			restore := func() {}
			if atBurnStart {
				restore = b3noLookup(t)
			}
			r.burn = func() error {
				if atBurnStart {
					restore()
				} else {
					restore = b3noLookup(t)
				}
				adopt(noProg)
				restore()
				b3overwrite(t, r, t.TempDir())
				return nil
			}
			if _, err := r.next(); err != nil {
				t.Fatal(err)
			}
			if n := verified(); n != 0 {
				t.Errorf("%d verified copies of the adopted disc", n)
			}
		})
	}
}

// Verify a medium that read good data and credited nothing says why in the row.
func TestB3_AGoodMediumWithNoCreditSaysWhy(t *testing.T) {
	r := b3new(t)
	_, medium := b3shown(t, r)
	var rows []map[string]any
	r.burn = func() error {
		res, err := r.app.VerifyCampaign(medium, VerifyB, noProg)
		if err != nil {
			t.Error(err)
		}
		rows, _ = res["results"].([]map[string]any)
		b3overwrite(t, r, t.TempDir())
		return nil
	}
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["ok"] != true || rows[0]["credited"] != 0 {
		t.Fatalf("rows %v", rows)
	}
	if why, _ := rows[0]["reason"].(string); !strings.Contains(why, "Verify it again") {
		t.Errorf("reason %q", why)
	}
}

// A read-back that is refused still says what the disc held before.
func TestB3_ARefusedReadBackSaysWhatTheDiscHeld(t *testing.T) {
	r := b3new(t)
	b3shown(t, r)
	burnOver := b3secondBurn(t, r)
	b3atFirstRead(t, r, burnOver)
	r.burn = func() error { b3empty(t, r.drive); r.load(t, r.drive); return nil }
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	if d := r.disc().Detail; !strings.Contains(d, "does not count yet") || !strings.Contains(d, "B3-OTHER") {
		t.Errorf("detail %q", d)
	}
}

// Check this disc records a copy, so the drive rules hold there: another drive is
// refused, and a drive that cannot be told is asked about once and marked.
func TestB3_CheckThisDiscFollowsTheDriveRules(t *testing.T) {
	// drive makes the verify folder read as the drive given, from now on.
	unread := func(t *testing.T) (*b3rig, func(serial, part string)) {
		r := b3new(t)
		shelf := r.keep(t)
		if _, err := r.next(); err == nil {
			t.Fatal("want an error")
		}
		r.insert(t, shelf)
		return r, func(serial, part string) {
			rc1Identity(t, func(p string) (string, string) {
				if rc1Under(p, r.drive) {
					return serial, part
				}
				return "SER-SYSTEM", "PART-SYSTEM"
			})
		}
	}
	for name, on := range map[string][2]string{
		"another volume's drive": {"SER-B", "PART-B"},
		"the system disk":        {"SER-SYSTEM", "PART-SYSTEM"},
	} {
		t.Run(name, func(t *testing.T) {
			r, drive := unread(t)
			r.app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
			drive(on[0], on[1])
			err := r.check(BurnVolume{})
			if err == nil || !strings.Contains(err.Error(), "does not count yet") || !strings.Contains(err.Error(), "Settings") {
				t.Fatalf("want a refusal that says what to do: %v", err)
			}
			r.b3want(t, discUnread, 0)
			// Before the job: files on another volume's drive are refused. The system disk
			// may be where the disc mounts, so that one is left to the check.
			early := r.app.checkDiscDrive(r.qid, r.c.ID, BurnVolume{}, false)
			if (early != nil) != (on[0] == "SER-B") {
				t.Errorf("asked before the job: %v", early)
			}
		})
	}
	t.Run("a drive that cannot be told", func(t *testing.T) {
		r, drive := unread(t)
		hdd := r.app.Store.AddVolume(Volume{Label: "No serial", Kind: "HDD"}).ID
		drive("", "")
		bv := BurnVolume{ID: hdd}
		var ask *driveRefusal
		if err := r.app.checkDiscDrive(r.qid, r.c.ID, bv, false); !errors.As(err, &ask) || ask.code != driveCodeUnconfirmed {
			t.Fatalf("want the question: %v", err)
		}
		if err := r.check(bv); !errors.As(err, &ask) || ask.code != driveCodeUnconfirmed {
			t.Fatalf("not answered, so not counted: %v", err)
		}
		r.b3want(t, discUnread, 0)
		if err := r.app.checkDiscDrive(r.qid, r.c.ID, bv, true); err != nil {
			t.Fatal(err)
		}
		if _, err := r.app.CheckBurnDisc(r.qid, r.c.ID, bv, noProg, true); err != nil {
			t.Fatal(err)
		}
		r.b3want(t, "DONE", 1)
		if cp := currentCopyAt(t, r.chunk(), r.drive); cp.VolumeID != hdd || !cp.DriveUnconfirmed {
			t.Errorf("want it on the volume, marked: %+v", cp)
		}
	})
}

// b3named burns onto a new volume named B3-NEW.
func b3named(r *b3rig) error {
	_, err := r.app.BurnNextOn(r.qid, BurnVolume{New: &Volume{Label: "B3-NEW", Kind: "OPTICAL"}}, noProg)
	return err
}

func b3newVolume(s *Store) int {
	for _, v := range s.Volumes() {
		if v.Label == "B3-NEW" {
			return v.ID
		}
	}
	return 0
}

// Closing Obelisk while it waits for the disc keeps the volume named for it.
func TestB3_ACrashDuringTheWaitKeepsTheNamedVolume(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	looked := false
	b3wait(t, func(n int) {
		if n == 1 {
			looked = true
			s := b3reopened(t, r)
			vol := b3newVolume(s)
			var on []Copy
			for _, cp := range s.Chunk(r.c.ID).Copies {
				if vol > 0 && cp.VolumeID == vol && cp.VerifyOK == nil {
					on = append(on, cp)
				}
			}
			if d := s.BurnQueue(r.qid).Discs[0]; d.Status != discUnread || len(on) != 1 {
				t.Errorf("after a restart: disc %s, volume %d, copies on it %+v", d.Status, vol, on)
			}
			r.insert(t, shelf)
		}
	})
	if err := b3named(r); err != nil {
		t.Fatal(err)
	}
	if !looked {
		t.Fatal("the burn did not wait")
	}
	if cp := currentCopyAt(t, r.chunk(), r.drive); cp.VolumeID != b3newVolume(r.app.Store) {
		t.Errorf("recorded on volume %d", cp.VolumeID)
	}
}

// A disc read back wrong, or a verify folder refused once the disc shows, leaves the
// volume named for it in place, empty, and says so.
func TestB3_ABadOrRefusedReadBackLeavesTheNewVolumeEmpty(t *testing.T) {
	for _, what := range []string{"wrong", "another drive", "edited"} {
		t.Run(what, func(t *testing.T) {
			r := b3new(t)
			shelf := r.keep(t)
			b3wait(t, func(n int) {
				if n != 1 {
					return
				}
				r.insert(t, shelf)
				if what == "edited" {
					v := r.app.Store.Volume(b3newVolume(r.app.Store))
					v.Notes = "in the blue box"
					r.app.Store.UpdateVolume(v)
				}
				if what != "another drive" {
					flipByte(t, filepath.Join(r.drive, payloadName(r.c)))
					return
				}
				r.app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
				rc1Identity(t, func(p string) (string, string) {
					if rc1Under(p, r.drive) {
						return "SER-B", "PART-B"
					}
					return "SER-SYSTEM", "PART-SYSTEM"
				})
			})
			if err := b3named(r); err == nil {
				t.Fatal("want an error")
			}
			s := b3reopened(t, r)
			id := b3newVolume(s)
			if id == 0 {
				t.Fatal("the named volume is gone")
			}
			if what == "edited" && s.Volume(id).Notes != "in the blue box" {
				t.Errorf("notes %q", s.Volume(id).Notes)
			}
			for _, cp := range r.chunk().Copies {
				if cp.VolumeID == id {
					t.Errorf("a copy is on it: %+v", cp)
				}
			}
			if d := r.disc().Detail; !strings.Contains(d, `Volume "B3-NEW" holds nothing from this disc; choose it for the next disc.`) {
				t.Errorf("detail %q", d)
			}
			if _, err := r.app.ResetBurnQueue(r.qid); err != nil {
				t.Fatal(err)
			}
			if err := b3named(r); err == nil || !strings.Contains(err.Error(), "choose it from the list") {
				t.Errorf("the same name again: %v", err)
			}
		})
	}
}

// Another queue burning onto the new volume keeps its copy on a volume that exists,
// though the first disc reads back wrong while that burner is still running.
func TestB3_AnotherBurnOntoTheNewVolumeKeepsItsCopy(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	c, _ := privateChunk(t, r.app, "B3-SECOND", false)
	qid := r.app.Store.AddBurnQueue(BurnQueue{Name: "Q-second", MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: c.ID, Status: "PENDING"}}}).ID
	running, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	vol := 0
	b3wait(t, func(n int) {
		if n != 1 {
			return
		}
		vol = b3newVolume(r.app.Store)
		r.burn = func() error { close(running); <-release; return nil }
		go func() {
			defer close(done)
			_, _ = r.app.BurnNextOn(qid, BurnVolume{ID: vol}, noProg)
		}()
		select {
		case <-running:
		case <-done:
			t.Error("the second burn did not start")
		}
		r.insert(t, shelf)
		flipByte(t, filepath.Join(r.drive, payloadName(r.c)))
	})
	if err := b3named(r); err == nil {
		t.Fatal("want an error")
	}
	burnDiscWaitFor = 0
	close(release)
	<-done
	on := 0
	for _, cp := range r.app.Store.Chunk(c.ID).Copies {
		if cp.VolumeID == vol {
			on++
		}
	}
	if vol == 0 || on != 1 || r.app.Store.Volume(vol) == nil {
		t.Errorf("volume %d exists %v, copies %+v", vol, r.app.Store.Volume(vol) != nil, r.app.Store.Chunk(c.ID).Copies)
	}
}

func TestB3_ADiscNotReadWholeStaysOnTheNamedVolume(t *testing.T) {
	r := b3new(t)
	b3fault(t, r.drive)
	r.burn = func() error { r.load(t, r.drive); return nil }
	if err := b3named(r); err == nil {
		t.Fatal("want an error")
	}
	vol := b3newVolume(r.app.Store)
	if cp := currentCopyAt(t, r.chunk(), r.drive); vol == 0 || cp.VolumeID != vol {
		t.Errorf("volume %d, copy %+v", vol, cp)
	}
}

// Retry does not burn again over a disc that can still be checked. Burn it again does,
// when asked.
func TestB3_RetryLeavesADiscThatCanBeChecked(t *testing.T) {
	r := b3new(t)
	b3oldFailure(r, "burned disc unreadable: stand-in")
	if n, err := r.app.ResetBurnQueue(r.qid); err != nil || n != 0 {
		t.Fatalf("retry took %d disc(s): %v", n, err)
	}
	if err := r.app.BurnDiscAgain(r.qid, r.c.ID); err != nil {
		t.Fatal(err)
	}
	if d := r.disc(); d.Status != "PENDING" {
		t.Errorf("disc is %s", d.Status)
	}
}

// Two queues of one name: only the one that started the job carries it.
func TestB3_OnlyTheQueueThatStartedAJobCarriesIt(t *testing.T) {
	r := b3new(t)
	shelf := r.keep(t)
	if _, err := r.next(); err == nil {
		t.Fatal("want an error")
	}
	other := r.app.Store.AddBurnQueue(BurnQueue{Name: "Q", MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: r.c.ID, Status: "PENDING"}}}).ID
	reached, release := make(chan struct{}), make(chan struct{})
	b3wait(t, func(n int) {
		if n == 1 {
			close(reached)
			<-release
			r.insert(t, shelf)
		}
	})
	mux := http.NewServeMux()
	burnRoutes(mux, r.app)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", fmt.Sprintf("/api/burnqueues/%d/discs/%d/check", r.qid, r.c.ID), strings.NewReader("{}")))
	var started struct {
		JobID int `json:"job_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil || started.JobID == 0 {
		t.Fatalf("check: %d %s", w.Code, w.Body)
	}
	<-reached
	jobs := map[int]int{}
	for _, v := range r.app.BurnQueueViews() {
		jobs[v.ID] = v.JobID
	}
	close(release)
	b3jobsEnd(t, r.app)
	if jobs[r.qid] != started.JobID || jobs[other] != 0 {
		t.Errorf("job %d, queues carry %v", started.JobID, jobs)
	}
}

// A bar whose verify folder could not be located may be any folder, so whatever it is
// called it overlaps a read. A burn with no verify folder overlaps nothing.
func TestB3_AnUnlocatedBarOverlapsAnyFolder(t *testing.T) {
	var w burnWaits
	restore := b3noLookup(t)
	w.bar(nil, "")
	restore()
	where, err := locateForGate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if w.overlapsRead(where, nil, 1) || w.overlapsRead(where, errors.New("not found"), 1) {
		t.Error("a burn with no verify folder overlaps a read")
	}
	b3noLookup(t)
	w.bar(nil, filepath.Join(t.TempDir(), "drive"))
	if !w.overlapsRead(where, nil, 1) {
		t.Error("an unlocated verify folder does not overlap a folder of another spelling")
	}
}
