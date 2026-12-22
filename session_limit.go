//go:build !guionly

package main

// session_limit.go: a brake on repeated wrong sign-in attempts.
//
// After maxFailuresPerWindow wrong attempts inside failureWindow, further attempts are
// refused for a delay that doubles each time it is earned, up to maxFailureDelay. The
// delay always ends, and a quiet stretch forgives earlier failures, so the owner is
// never locked out for good. State is in memory and covers the whole process: Obelisk
// serves one local user. A session that is already signed in is not affected.

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	maxFailuresPerWindow = 10
	failureWindow        = time.Minute
	firstFailureDelay    = 5 * time.Second
	maxFailureDelay      = 5 * time.Minute
	failureForgetAfter   = 10 * time.Minute
)

type failureLimiter struct {
	mu           sync.Mutex
	recent       []time.Time
	strikes      int
	blockedUntil time.Time
	lastFailure  time.Time
}

// wait returns how long an attempt made at now must wait, or zero.
func (l *failureLimiter) wait(now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Before(l.blockedUntil) {
		return l.blockedUntil.Sub(now)
	}
	return 0
}

// fail records a wrong attempt made at now.
func (l *failureLimiter) fail(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.lastFailure.IsZero() && now.Sub(l.lastFailure) > failureForgetAfter {
		l.strikes = 0
	}
	l.lastFailure = now
	kept := l.recent[:0]
	for _, t := range l.recent {
		if now.Sub(t) < failureWindow {
			kept = append(kept, t)
		}
	}
	l.recent = append(kept, now)
	if len(l.recent) < maxFailuresPerWindow {
		return
	}
	delay := maxFailureDelay
	if l.strikes < 16 {
		if d := firstFailureDelay << l.strikes; d < delay {
			delay = d
		}
	}
	l.strikes++
	l.recent = l.recent[:0]
	l.blockedUntil = now.Add(delay)
}

// refuseIfBlocked answers 429 with Retry-After while the limiter holds attempts back.
func (s *sessionAuth) refuseIfBlocked(w http.ResponseWriter, l *failureLimiter) bool {
	d := l.wait(s.now())
	if d <= 0 {
		return false
	}
	secs := int((d + time.Second - 1) / time.Second)
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"error":"too many wrong sign-in attempts; wait ` + strconv.Itoa(secs) + ` seconds and try again"}`))
	return true
}
