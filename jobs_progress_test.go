//go:build !guionly

package main

import (
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

var estT0 = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

func TestJobEstimate_StepEstimateIsForThatStep(t *testing.T) {
	e := newJobEstimate(estT0)
	// A long tar stage first: no percentage, so no time, however long it has run.
	got := e.observe(0.05, progStep("tar", -1, "tar…"), estT0.Add(600*time.Second))
	if got.eta != 0 || got.scope != "" {
		t.Fatalf("a stage with no percentage must show no time; got eta %v scope %q", got.eta, got.scope)
	}
	// par2 starts: one reading is not enough to say anything.
	got = e.observe(0.75, progStep("par2", 0.10, "par2 10%"), estT0.Add(1000*time.Second))
	if got.eta != 0 {
		t.Fatalf("one reading gave eta %v, want none", got.eta)
	}
	got = e.observe(0.78, progStep("par2", 0.30, "par2 30%"), estT0.Add(1009*time.Second))
	if got.scope != "step" || math.Abs(got.eta-31.5) > 0.01 {
		t.Fatalf("eta %v scope %q, want 31.5 for this step", got.eta, got.scope)
	}
	if got.human != "par2 30%" {
		t.Fatalf("human text %q", got.human)
	}
	// The next stage has no percentage: the time goes away instead of jumping.
	got = e.observe(0.92, progStep("manifest", -1, "manifest"), estT0.Add(1015*time.Second))
	if got.eta != 0 || got.scope != "" {
		t.Fatalf("after the step ended eta %v scope %q, want none", got.eta, got.scope)
	}
}

func TestJobEstimate_StageJobNeverGuessesFromTheWholeBar(t *testing.T) {
	e := newJobEstimate(estT0)
	// 0.75 after 1000s would extrapolate to 333s for a stage whose length is unrelated.
	got := e.observe(0.75, progStep("par2", -1, "par2…"), estT0.Add(1000*time.Second))
	if got.eta != 0 {
		t.Fatalf("a job that reports its stages got a whole-bar guess: %v", got.eta)
	}
}

func TestJobEstimate_BarDoesNotGoBack(t *testing.T) {
	e := newJobEstimate(estT0)
	e.observe(0.80, progStep("par2", 0.5, "x"), estT0.Add(time.Second))
	got := e.observe(0.76, progStep("par2", 0.1, "x"), estT0.Add(2*time.Second))
	if got.p != 0.80 {
		t.Fatalf("bar went from 0.80 to %v", got.p)
	}
}

func TestJobEstimate_PlainJobsKeepTheirEstimate(t *testing.T) {
	e := newJobEstimate(estT0)
	got := e.observe(0.5, "hashing", estT0.Add(10*time.Second))
	if math.Abs(got.eta-10) > 0.01 || got.scope != "job" {
		t.Fatalf("plain job eta %v scope %q, want 10 for the job", got.eta, got.scope)
	}
	// And a plain job's bar is left as it reports it.
	if got := e.observe(0.2, "again", estT0.Add(11*time.Second)); got.p != 0.2 {
		t.Fatalf("plain job bar changed to %v", got.p)
	}
}

func TestJobEstimate_BytesStillGiveRateAndEta(t *testing.T) {
	e := newJobEstimate(estT0)
	e.observe(0.1, progBytes(10_000_000, 100_000_000, "copy"), estT0)
	got := e.observe(0.2, progBytes(20_000_000, 100_000_000, "copy"), estT0.Add(time.Second))
	if got.rate != 10 || got.scope != "job" || math.Abs(got.eta-8) > 0.01 {
		t.Fatalf("rate %v eta %v scope %q", got.rate, got.eta, got.scope)
	}
}

func TestJobEstimate_BadTagIsOnlyText(t *testing.T) {
	e := newJobEstimate(estT0)
	got := e.observe(0.3, "\x1dpar2\x1dnan\x1dpar2 ?", estT0.Add(time.Second))
	if got.human != "par2 ?" || got.eta != 0 {
		t.Fatalf("human %q eta %v", got.human, got.eta)
	}
}

// Through the real job runner: a step's own percentage shows as a time for that step,
// the next step without one shows no time, and nothing is left behind at the end.
func TestJobRunner_StepTimeIsLabelledAndCleared(t *testing.T) {
	app, _ := dcApp(t)
	say, next := make(chan struct{}), make(chan struct{})
	resp, err := runJob(app, "build", "Build probe", func(p func(float64, string)) (map[string]any, error) {
		p(0.75, progStep("par2", 0.10, "par2 10%"))
		time.Sleep(1200 * time.Millisecond)
		p(0.78, progStep("par2", 0.40, "par2 40%"))
		say <- struct{}{}
		<-next
		p(0.70, progStep("build", -1, "manifest")) // lower than before, and no percentage
		say <- struct{}{}
		<-next
		return map[string]any{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	id := resp["job_id"].(int)
	<-say
	j := app.Store.Job(id)
	if j.ETAScope != "step" || j.ETASeconds <= 0 || j.ETASeconds > 10 {
		t.Fatalf("during par2: eta %v scope %q", j.ETASeconds, j.ETAScope)
	}
	if !strings.Contains(j.Label, "par2 40%") || strings.ContainsRune(j.Label, 0x1d) {
		t.Fatalf("label %q", j.Label)
	}
	next <- struct{}{}
	<-say
	j = app.Store.Job(id)
	if j.ETASeconds != 0 || j.ETAScope != "" || j.Progress < 0.78 {
		t.Fatalf("next step: eta %v scope %q progress %v", j.ETASeconds, j.ETAScope, j.Progress)
	}
	next <- struct{}{}
	done := waitTerminalJob(t, app.Store, id)
	if done.ETASeconds != 0 || done.ETAScope != "" {
		t.Fatalf("finished job keeps eta %v scope %q", done.ETASeconds, done.ETAScope)
	}
}

func TestJobsPage_SaysTimeUnknownRatherThanNothing(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	ui := string(b)
	for _, want := range []string{"time unknown", "left in this step", "bits.push(etaText(j))", "b.push(etaText(j))"} {
		if !strings.Contains(ui, want) {
			t.Errorf("ui/index.html lacks %q", want)
		}
	}
	if strings.Contains(ui, "if(j.eta_seconds)") {
		t.Error("a job row still skips its time when it is not known")
	}
}

// A time left that is not renewed goes back to "unknown" instead of staying on screen.
func TestJobRunner_TimeLeftGoesStale(t *testing.T) {
	app, _ := dcApp(t)
	say, next := make(chan struct{}), make(chan struct{})
	resp, err := runJob(app, "build", "Stale probe", func(p func(float64, string)) (map[string]any, error) {
		p(0.75, progStep("par2", 0.10, "par2 10%"))
		time.Sleep(1200 * time.Millisecond)
		p(0.78, progStep("par2", 0.40, "par2 40%"))
		say <- struct{}{}
		<-next
		return map[string]any{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	id := resp["job_id"].(int)
	<-say
	if j := app.Store.Job(id); j.ETASeconds <= 0 {
		t.Fatalf("no time shown while readings are fresh: %v", j.ETASeconds)
	}
	app.Store.jobs.mu.Lock()
	for _, j := range app.Store.jobs.rows {
		if j.ID == id {
			j.etaAt = time.Now().Add(-jobETAStale - time.Second)
		}
	}
	app.Store.jobs.mu.Unlock()
	if j := app.Store.Job(id); j.ETASeconds != 0 || j.ETAScope != "" {
		t.Fatalf("a stale time is still shown: %v %q", j.ETASeconds, j.ETAScope)
	}
	next <- struct{}{}
	waitTerminalJob(t, app.Store, id)
}

// ---- slow, normal work must keep its time and rate ----------------------------------

// shownAfter counts the readings after the first few that carry a rate or a time.
func shownAfter(t *testing.T, n int, gap time.Duration, wantRate bool, mk func(i int) (float64, string)) (shown int) {
	t.Helper()
	e := newJobEstimate(estT0)
	for i := 0; i < n; i++ {
		p, msg := mk(i)
		r := e.observe(p, msg, estT0.Add(time.Duration(i)*gap))
		if i < 4 {
			continue
		}
		if r.eta > 0 && (!wantRate || r.rate > 0) {
			shown++
		}
	}
	return shown
}

func TestJobEstimate_Par2StepFollowsItsOwnPace(t *testing.T) {
	for _, gap := range []time.Duration{time.Second, 13 * time.Second, 60 * time.Second} {
		n := 40
		got := shownAfter(t, n, gap, false, func(i int) (float64, string) {
			return 0.75, progStep("par2", float64(i)*0.02, "par2")
		})
		if got != n-4 {
			t.Errorf("par2 with a reading every %v showed a time on %d of %d readings", gap, got, n-4)
		}
	}
}

func TestJobEstimate_SlowWriteKeepsRateAndTime(t *testing.T) {
	// 64 MB blocks at 5 MB/s: a reading every 13.4 s.
	got := shownAfter(t, 100, 13400*time.Millisecond, true, func(i int) (float64, string) {
		return float64(i) / 200, progBytes(int64(i)*67_108_864, 100*67_108_864*2, "write")
	})
	if got != 96 {
		t.Fatalf("a write with a reading every 13.4 s showed rate and time on %d of 96 readings", got)
	}
}

func TestJobEstimate_ScanWithMinutesBetweenReadingsKeepsItsTime(t *testing.T) {
	for _, gap := range []time.Duration{3 * time.Second, 40 * time.Second, 4 * time.Minute} {
		got := shownAfter(t, 50, gap, false, func(i int) (float64, string) {
			return float64(i+1) / 60, progStats(int64(i)*4e9, 200e9, int64(i)*25, 1500, "hashing")
		})
		if got != 46 {
			t.Errorf("hashing with a reading every %v showed a time on %d of 46 readings", gap, got)
		}
	}
}

func TestJobEstimate_Par2StepAfterAPCSleep(t *testing.T) {
	e := newJobEstimate(estT0)
	at := estT0
	read := func(f float64, after time.Duration) jobReading {
		at = at.Add(after)
		return e.observe(0.8, progStep("par2", f, "par2"), at)
	}
	for i := 0; i < 10; i++ {
		read(float64(i)*0.02, time.Second)
	}
	// The PC sleeps for an hour: the time over that gap is not a pace.
	if got := read(0.22, time.Hour); got.eta != 0 {
		t.Fatalf("the reading after a sleep gave a time of %v", got.eta)
	}
	read(0.24, time.Second)
	got := read(0.26, time.Second)
	if math.Abs(got.eta-37) > 1 {
		t.Fatalf("time after the sleep %v, want about 37 (0.74 left at 0.02 a second)", got.eta)
	}
}

// What the store does with a time that is not renewed: only a par2 step's time
// expires, after a limit that follows the step's own pace; other jobs' times stay.
func TestJobStore_OnlyAStepsTimeExpires(t *testing.T) {
	app, _ := dcApp(t)
	hold := make(chan struct{})
	resp, err := runJob(app, "build", "Expiry probe", func(p func(float64, string)) (map[string]any, error) {
		<-hold
		return map[string]any{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	id := resp["job_id"].(int)
	age := func(d time.Duration) {
		app.Store.jobs.mu.Lock()
		defer app.Store.jobs.mu.Unlock()
		for _, j := range app.Store.jobs.rows {
			if j.ID == id {
				j.etaAt = time.Now().Add(-d)
			}
		}
	}
	// A write or a scan: readings may be minutes apart, and the time stays.
	app.Store.SetJobTelemetry(id, 5, 600, "job", 0, 1, 2, 3, 4)
	age(30 * time.Minute)
	if j := app.Store.Job(id); j.ETASeconds != 600 || j.RateMBps != 5 {
		t.Fatalf("a whole-job time expired: eta %v rate %v", j.ETASeconds, j.RateMBps)
	}
	// A par2 step at a pace of 60 s between readings: kept for 4 gaps, cleared after.
	app.Store.SetJobTelemetry(id, 7, 600, "step", 240*time.Second, 0, 0, 0, 0)
	age(100 * time.Second)
	if j := app.Store.Job(id); j.ETASeconds != 600 {
		t.Fatalf("a step time at a slow pace expired after 100 s: %v", j.ETASeconds)
	}
	age(241 * time.Second)
	if j := app.Store.Job(id); j.ETASeconds != 0 || j.ETAScope != "" || j.RateMBps != 0 {
		t.Fatalf("a stalled step keeps eta %v scope %q rate %v", j.ETASeconds, j.ETAScope, j.RateMBps)
	}
	close(hold)
	waitTerminalJob(t, app.Store, id)
}

func TestJobEstimate_StepLimitFollowsThePace(t *testing.T) {
	for gap, want := range map[time.Duration]time.Duration{time.Second: jobETAStale, 60 * time.Second: 240 * time.Second} {
		e := newJobEstimate(estT0)
		var r jobReading
		for i := 0; i < 10; i++ {
			r = e.observe(0.8, progStep("par2", float64(i)*0.02, "x"), estT0.Add(time.Duration(i)*gap))
		}
		if r.keepFor != want {
			t.Errorf("gap %v: time kept %v, want %v", gap, r.keepFor, want)
		}
	}
}

// A step whose readings start fast and then settle far apart gets its time back.
func TestJobEstimate_StepThatSlowsDownKeepsATime(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	e := newJobEstimate(now)
	shown, n := 0, 0
	for i := 0; i <= 500; i++ {
		f := float64(i) / 1000
		r := e.observe(f, progStep("par2", f, "x"), now)
		if i > 100 {
			n++
			if r.eta > 0 {
				shown++
			}
		}
		if i < 2 {
			now = now.Add(300 * time.Millisecond)
		} else {
			now = now.Add(13 * time.Second)
		}
	}
	if shown != n {
		t.Fatalf("a time on %d of %d readings", shown, n)
	}
}
