//go:build !guionly

package main

import (
	"bytes"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// awakeCount stands in for the operating system: it counts what is asked of it.
type awakeCount struct {
	mu             sync.Mutex
	holds, release int
}

func (c *awakeCount) ask(string) (func() error, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.holds++
	return func() error {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.release++
		return nil
	}, nil
}

func (c *awakeCount) counts() (holds, releases int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.holds, c.release
}

func (c *awakeCount) want(t *testing.T, when string, holds, releases int) {
	t.Helper()
	if h, r := c.counts(); h != holds || r != releases {
		t.Errorf("%s: %d holds and %d releases, want %d and %d", when, h, r, holds, releases)
	}
}

// waitReleases waits for a job's goroutine to end: its hold goes after its end is
// recorded.
func (c *awakeCount) waitReleases(t *testing.T, n int) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, r := c.counts(); r >= n {
			return
		}
	}
	_, r := c.counts()
	t.Fatalf("%d releases, want %d", r, n)
}

func awakeApp(t *testing.T) (*App, *awakeCount) {
	t.Helper()
	app, _ := newTestApp(t, map[string]string{})
	c := &awakeCount{}
	app.awake.ask = c.ask
	return app, c
}

// gatedJob starts a job that runs until finish is closed or sent to, and returns
// once it is running.
func gatedJob(t *testing.T, app *App, label string) (id int, finish chan error) {
	t.Helper()
	started := make(chan struct{})
	finish = make(chan error)
	resp, err := runJob(app, "probe", label, func(func(float64, string)) (map[string]any, error) {
		close(started)
		return nil, <-finish
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	return resp["job_id"].(int), finish
}

func TestKeepAwake_HeldOnlyWhileAJobRuns(t *testing.T) {
	app, c := awakeApp(t)
	c.want(t, "idle", 0, 0)
	id, finish := gatedJob(t, app, "one")
	c.want(t, "running", 1, 0)
	close(finish)
	waitTerminalJob(t, app.Store, id)
	c.waitReleases(t, 1)
	c.want(t, "done", 1, 1)
}

func TestKeepAwake_ReleasedOnlyAfterTheLastJob(t *testing.T) {
	app, c := awakeApp(t)
	first, finishFirst := gatedJob(t, app, "one")
	second, finishSecond := gatedJob(t, app, "two")
	c.want(t, "both running", 1, 0)
	close(finishFirst)
	waitTerminalJob(t, app.Store, first)
	time.Sleep(50 * time.Millisecond) // the first job's goroutine ends
	c.want(t, "one still running", 1, 0)
	close(finishSecond)
	waitTerminalJob(t, app.Store, second)
	c.waitReleases(t, 1)
	c.want(t, "both done", 1, 1)
	third, finishThird := gatedJob(t, app, "three")
	c.want(t, "a later job", 2, 1)
	close(finishThird)
	waitTerminalJob(t, app.Store, third)
	c.waitReleases(t, 2)
}

func TestKeepAwake_ReleasedWhenAJobFails(t *testing.T) {
	app, c := awakeApp(t)
	id, finish := gatedJob(t, app, "fails")
	finish <- errors.New("refused")
	if j := waitTerminalJob(t, app.Store, id); j.Status != "FAILED" {
		t.Fatalf("job %q", j.Status)
	}
	c.waitReleases(t, 1)
	c.want(t, "failed", 1, 1)
}

// A job marked finished by something else is still working: the hold follows the
// work, and goes when it returns.
func TestKeepAwake_ReleasedWhenAJobMarkedFinishedElsewhereReturns(t *testing.T) {
	app, c := awakeApp(t)
	id, finish := gatedJob(t, app, "marked")
	if err := app.Store.FinishJob(id, -1, "marked elsewhere", "FAILED", nil, nil); err != nil {
		t.Fatal(err)
	}
	c.want(t, "still working", 1, 0)
	close(finish)
	c.waitReleases(t, 1)
	c.want(t, "returned", 1, 1)
}

// A panic in a job's own goroutine ends the program, and Windows then drops the
// request. One that is recovered above the job must release too.
func TestKeepAwake_ReleasedWhenTheWorkPanics(t *testing.T) {
	app, c := awakeApp(t)
	func() {
		defer func() { _ = recover() }()
		defer app.awake.hold()()
		c.want(t, "working", 1, 0)
		panic("job panicked")
	}()
	c.want(t, "after the panic", 1, 1)
}

func TestKeepAwake_AReleaseCalledTwiceCountsOnce(t *testing.T) {
	app, c := awakeApp(t)
	first, second := app.awake.hold(), app.awake.hold()
	first()
	first()
	c.want(t, "one of two released", 1, 0)
	second()
	c.want(t, "both released", 1, 1)
}

func TestKeepAwake_NotHeldForARefusedJob(t *testing.T) {
	app, c := awakeApp(t)
	app.Store.jobs.mu.Lock()
	app.Store.jobs.loadErr = errors.New("board refused (injected)")
	app.Store.jobs.mu.Unlock()
	if _, err := runJob(app, "probe", "refused", func(func(float64, string)) (map[string]any, error) { return nil, nil }); err == nil {
		t.Fatal("the job was not refused")
	}
	c.want(t, "refused", 0, 0)
}

// A job left RUNNING by an earlier run is not running: opening holds nothing.
func TestKeepAwake_NotHeldForJobsLeftRunningByAnEarlierRun(t *testing.T) {
	dir := t.TempDir()
	before, err := openTestStore(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	j, err := before.NewJob("write", "left running")
	if err != nil {
		t.Fatal(err)
	}
	if err := before.Close(); err != nil {
		t.Fatal(err)
	}
	c := &awakeCount{}
	app := &App{DataDir: dir}
	app.awake.ask = c.ask
	if app.Store, err = openTestStore(t, dir); err != nil {
		t.Fatal(err)
	}
	if got := app.Store.Job(j.ID); got == nil || got.Status != "INTERRUPTED" {
		t.Fatalf("job after the reopen: %+v", got)
	}
	c.want(t, "opened", 0, 0)
}

func TestKeepAwake_AFailureToHoldDoesNotFailTheJobAndIsLoggedOnce(t *testing.T) {
	app, _ := newTestApp(t, map[string]string{})
	asked := 0
	app.awake.ask = func(string) (func() error, error) {
		asked++
		return nil, errors.New("no power request (injected)")
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	for range 2 {
		id, finish := gatedJob(t, app, "unheld")
		close(finish)
		if j := waitTerminalJob(t, app.Store, id); j.Status != "COMPLETED" {
			t.Fatalf("job %q: %s", j.Status, j.Label)
		}
		time.Sleep(50 * time.Millisecond)
	}
	app.awake.mu.Lock() // orders this read after the last release
	defer app.awake.mu.Unlock()
	if asked != 2 {
		t.Errorf("asked %d times, want once for each run of jobs", asked)
	}
	if n := strings.Count(logged.String(), "no power request (injected)"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, logged.String())
	}
}

func TestKeepAwake_HeldWhileProtectionIsRecomputed(t *testing.T) {
	app, c := awakeApp(t)
	if res := app.recomputeJob(); res["error"] != nil {
		t.Fatal(res["error"])
	}
	c.want(t, "recomputed", 1, 1)
}

func TestKeepAwake_HeldWhileTheCatalogIsUpgraded(t *testing.T) {
	f := makeV8DataFolder(t)
	t.Setenv(catalogEngineEnv, "") // the default engine
	c := &awakeCount{}
	app := &App{DataDir: f.dir}
	app.awake.ask = c.ask
	var steps int
	app.upgradeStep = func(string) {
		steps++
		c.want(t, "upgrading", 1, 0)
	}
	<-app.beginCatalogUpgrade()
	defer app.Shutdown()
	if app.Store == nil || steps == 0 {
		t.Fatalf("the upgrade did not run (%d steps)", steps)
	}
	c.want(t, "upgraded", 1, 1)
}
