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

func TestJobEstimate_RateUsesARecentWindow(t *testing.T) {
	e := newJobEstimate(estT0)
	e.observe(0.1, progBytes(10_000_000, 100_000_000, "copy"), estT0)
	e.observe(0.2, progBytes(20_000_000, 100_000_000, "copy"), estT0.Add(time.Second)) // 10 MB/s
	// The PC sleeps for an hour; one reading afterwards must not read as a crawl.
	got := e.observe(0.3, progBytes(30_000_000, 100_000_000, "copy"), estT0.Add(time.Hour))
	if got.rate != 0 || got.eta != 0 {
		t.Fatalf("after a gap: rate %v eta %v, want none until a new window", got.rate, got.eta)
	}
	got = e.observe(0.4, progBytes(40_000_000, 100_000_000, "copy"), estT0.Add(time.Hour+time.Second))
	if got.rate != 10 {
		t.Fatalf("rate after the gap %v, want 10", got.rate)
	}
}

func TestJobEstimate_StepWindowRestartsAfterAGap(t *testing.T) {
	e := newJobEstimate(estT0)
	e.observe(0.75, progStep("par2", 0.10, "x"), estT0)
	got := e.observe(0.78, progStep("par2", 0.30, "x"), estT0.Add(10*time.Second)) // gap of 10s: new window
	if got.eta != 0 {
		t.Fatalf("eta %v from a window that has one reading", got.eta)
	}
	got = e.observe(0.80, progStep("par2", 0.50, "x"), estT0.Add(15*time.Second)) // 0.2 in 5s
	if math.Abs(got.eta-12.5) > 0.01 {
		t.Fatalf("eta %v, want 12.5", got.eta)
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
