package main

// jobestimate.go — what a running job reports about itself: its bar, throughput
// and time left. runJob feeds every progress message through one jobEstimate.
//
// A job that works in stages of unrelated length (a build: tar, encrypt, par2)
// tags its messages with progStep. For such a job the whole bar says nothing
// about the time left, so none is guessed from it. The time left is shown only
// where a step reports its own percentage, and is then for that step, which the
// job row says. Its bar never goes back.

import (
	"math"
	"strconv"
	"strings"
	"time"
)

const stepMark = "\x1d"

// A par2 step's time restarts after a gap of at least jobRateGap seconds and four
// times its usual gap (the PC slept), and expires after at least jobETAStale
// and four times its usual gap without a reading (it stalled). Other jobs have no such
// limits: their readings can be minutes apart.
const jobRateGap = 10.0 // seconds
const jobETAStale = 30 * time.Second

// progStep tags a progress message with the step it belongs to and how far through
// the step the work is (0 to 1; below 0 when that is not known).
func progStep(step string, frac float64, human string) string {
	f := "-"
	if frac >= 0 {
		f = strconv.FormatFloat(frac, 'f', 4, 64)
	}
	return stepMark + strings.ReplaceAll(step, stepMark, "") + stepMark + f + stepMark + human
}

type jobEstimate struct {
	start    time.Time
	lastDone int64
	lastT    time.Time
	lastRate float64

	staged  bool // the job tags its steps
	topP    float64
	step    string
	stepF0  float64
	stepT0  time.Time
	stepHas bool
	stepAt  time.Time
	stepGap float64 // seconds: the usual gap between readings of this step
}

func newJobEstimate(start time.Time) *jobEstimate { return &jobEstimate{start: start} }

type jobReading struct {
	p          float64
	human      string
	rate, eta  float64
	scope      string        // "job" or "step" when eta is set
	keepFor    time.Duration // for a step: how long the time stays without a new reading
	done, size int64
	files      int64
	filesSize  int64
}

func (e *jobEstimate) observe(p float64, msg string, now time.Time) jobReading {
	var r jobReading
	step, frac := "", -1.0
	if rest, ok := strings.CutPrefix(msg, stepMark); ok {
		e.staged = true
		parts := strings.SplitN(rest, stepMark, 3)
		if len(parts) == 3 {
			step, msg = parts[0], parts[2]
			if f, err := strconv.ParseFloat(parts[1], 64); err == nil && !math.IsNaN(f) && f >= 0 && f <= 1 {
				frac = f
			}
		}
	}
	human := msg
	if strings.HasPrefix(msg, "\x1f") {
		if parts := strings.SplitN(msg, "\x1f", 6); len(parts) == 6 {
			r.done, _ = strconv.ParseInt(parts[1], 10, 64)
			r.size, _ = strconv.ParseInt(parts[2], 10, 64)
			r.files, _ = strconv.ParseInt(parts[3], 10, 64)
			r.filesSize, _ = strconv.ParseInt(parts[4], 10, 64)
			human = parts[5]
		} else if p2 := strings.SplitN(msg, "\x1f", 4); len(p2) == 4 { // legacy bytes-only
			r.done, _ = strconv.ParseInt(p2[1], 10, 64)
			r.size, _ = strconv.ParseInt(p2[2], 10, 64)
			human = p2[3]
		}
	}
	r.human = human
	if e.staged {
		if p < e.topP {
			p = e.topP
		}
		e.topP = p
	}
	r.p = p

	switch {
	case r.size > 0:
		if e.lastT.IsZero() {
			e.lastDone, e.lastT = r.done, now
		} else if dt := now.Sub(e.lastT).Seconds(); dt >= 0.5 {
			if rate := float64(r.done-e.lastDone) / 1e6 / dt; rate >= 0 {
				e.lastRate = round1(rate)
			}
			e.lastDone, e.lastT = r.done, now
		}
		r.rate = e.lastRate
		if r.rate > 0 && r.size > r.done {
			r.eta, r.scope = float64(r.size-r.done)/(r.rate*1e6), "job"
		}
	case e.staged:
		// A step that reports its own percentage: the time left is read from how fast
		// that step has moved since it was first seen, and says so.
		if step != e.step {
			e.step, e.stepHas, e.stepGap = step, false, 0
		}
		if frac < 0 {
			break
		}
		gap := now.Sub(e.stepAt).Seconds()
		if !e.stepHas || (e.stepGap > 0 && gap >= math.Max(jobRateGap, 4*e.stepGap)) {
			// First reading of the step, or one far later than this step's usual gap
			// (the PC slept): a new window, with no time until it has moved.
			e.stepGap = math.Min(gap, 4*e.stepGap) // stays 0 on the first reading; else follows a step that slowed down
			e.stepF0, e.stepT0, e.stepHas, e.stepAt = frac, now, true, now
			break
		}
		// The usual gap between readings. A long one counts at most 4 times the usual.
		if e.stepGap == 0 {
			e.stepGap = gap
		} else {
			e.stepGap = (e.stepGap + math.Min(gap, 4*e.stepGap)) / 2
		}
		e.stepAt = now
		dt := now.Sub(e.stepT0).Seconds()
		if frac < 1 && frac-e.stepF0 >= 0.02 && dt >= 1 {
			r.eta, r.scope = (1-frac)*dt/(frac-e.stepF0), "step"
			// Shown while readings keep coming at about this pace; a stall clears it.
			r.keepFor = time.Duration(math.Max(float64(jobETAStale), 4*e.stepGap*float64(time.Second)))
		}
	case p > 0.01 && p < 1:
		r.eta, r.scope = now.Sub(e.start).Seconds()*(1-p)/p, "job"
	}
	return r
}
