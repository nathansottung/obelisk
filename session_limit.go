//go:build !guionly

package main

// session_limit.go: a brake on repeated wrong access tokens.
//
// Each client address gets ten wrong attempts a minute. After that its attempts are
// refused for a delay that doubles each time it is earned, up to maxFailureDelay, even
// when the token is right. A quiet stretch forgives earlier failures, so nobody is
// locked out for good. One client's mistakes never block another. A ceiling on the
// whole process slows guessing spread over many addresses. State is in memory.
// A session that is already signed in is not affected.
//
// An attempt is counted when it starts, before the token is compared, so parallel
// requests cannot get more tries than the limit.

import (
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	maxFailuresPerWindow = 10
	maxGlobalFailures    = 100
	failureWindow        = time.Minute
	firstFailureDelay    = 5 * time.Second
	maxFailureDelay      = 5 * time.Minute
	failureForgetAfter   = 10 * time.Minute
	maxTrackedClients    = 1024
)

// attemptBucket counts the attempts of one client, or of the whole process.
type attemptBucket struct {
	recent       []time.Time
	strikes      int
	blockedUntil time.Time
	lastFailure  time.Time
}

func (b *attemptBucket) refresh(now time.Time) {
	if !b.lastFailure.IsZero() && now.Sub(b.lastFailure) > failureForgetAfter && !now.Before(b.blockedUntil) {
		b.strikes = 0
	}
	kept := b.recent[:0]
	for _, t := range b.recent {
		if now.Sub(t) < failureWindow {
			kept = append(kept, t)
		}
	}
	b.recent = kept
}

// wait is how long an attempt at now must wait, or zero.
func (b *attemptBucket) wait(now time.Time, max int) time.Duration {
	b.refresh(now)
	if now.Before(b.blockedUntil) {
		return b.blockedUntil.Sub(now)
	}
	if len(b.recent) >= max { // the last allowed attempt is still being checked
		return time.Second
	}
	return 0
}

func (b *attemptBucket) refund() {
	if n := len(b.recent); n > 0 {
		b.recent = b.recent[:n-1]
	}
}

func (b *attemptBucket) fail(now time.Time, max int) {
	b.lastFailure = now
	if len(b.recent) < max {
		return
	}
	delay := maxFailureDelay
	if b.strikes < 16 {
		if d := firstFailureDelay << b.strikes; d < delay {
			delay = d
		}
	}
	b.strikes++
	b.recent = b.recent[:0]
	b.blockedUntil = now.Add(delay)
}

// idle reports whether forgetting this client loses nothing.
func (b *attemptBucket) idle(now time.Time) bool {
	b.refresh(now)
	return len(b.recent) == 0 && !now.Before(b.blockedUntil) &&
		(b.lastFailure.IsZero() || now.Sub(b.lastFailure) > failureForgetAfter)
}

type failureLimiter struct {
	mu      sync.Mutex
	clients map[string]*attemptBucket
	shared  attemptBucket // clients beyond maxTrackedClients
	global  attemptBucket
}

// begin counts an attempt by client key. A positive wait means it is refused and
// done is nil. Otherwise call done(true) if the token was right, done(false) if not.
func (l *failureLimiter) begin(key string, now time.Time) (wait time.Duration, done func(ok bool)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.clients == nil {
		l.clients = map[string]*attemptBucket{}
	}
	b := l.clients[key]
	if b == nil {
		if len(l.clients) >= maxTrackedClients {
			for k, c := range l.clients {
				if c.idle(now) {
					delete(l.clients, k)
				}
			}
		}
		if len(l.clients) >= maxTrackedClients {
			b = &l.shared
		} else {
			b = &attemptBucket{}
			l.clients[key] = b
		}
	}
	if w := l.global.wait(now, maxGlobalFailures); w > 0 {
		return w, nil
	}
	if w := b.wait(now, maxFailuresPerWindow); w > 0 {
		return w, nil
	}
	b.recent = append(b.recent, now)
	l.global.recent = append(l.global.recent, now)
	return 0, func(ok bool) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if ok {
			b.refund()
			l.global.refund()
			return
		}
		b.fail(now, maxFailuresPerWindow)
		l.global.fail(now, maxGlobalFailures)
	}
}

// clientKey is the host part of the connection's address.
func clientKey(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// checkToken counts one access-token attempt and reports whether the token was right.
// If the client is held back it answers 429 itself and reports blocked.
func (s *sessionAuth) checkToken(w http.ResponseWriter, r *http.Request) (valid, blocked bool) {
	wait, done := s.badTokens.begin(clientKey(r), s.now())
	if wait > 0 {
		secs := int((wait + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"too many wrong access tokens; wait ` + strconv.Itoa(secs) + ` seconds and try again"}`))
		return false, true
	}
	ok := s.validBearer(r)
	done(ok)
	return ok, false
}
