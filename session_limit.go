//go:build !guionly

package main

// session_limit.go: a brake on repeated wrong access tokens.
//
// Each client address gets ten wrong attempts a minute. After that its attempts are
// refused for a delay that doubles each time it is earned, up to maxFailureDelay, even
// when the token is right. A quiet stretch forgives earlier failures, so nobody is
// locked out for good. One client's mistakes never block another, so there is no
// process-wide refusal; a spread of failures is only logged. State is in memory.
// A session that is already signed in is not affected.
//
// An attempt is counted when it starts, before the token is compared, so parallel
// requests cannot get more tries than the limit.

import (
	"log"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxFailuresPerWindow = 10
	maxGlobalFailures    = 100
	failureWindow        = time.Minute
	firstFailureDelay    = 5 * time.Second
	maxFailureDelay      = 5 * time.Minute
	failureForgetAfter   = 10 * time.Minute
	maxTrackedClients    = 1024
	minSafeTokenLength   = 20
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
	mu        sync.Mutex
	clients   map[string]*attemptBucket
	lastPrune time.Time
	failures  []time.Time // every client's failures in the last minute, for one log line
	lastNote  time.Time
	logf      func(string, ...any) // nil means log.Printf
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
	if b != nil {
		if w := b.wait(now, maxFailuresPerWindow); w > 0 { // before any pruning
			return w, nil
		}
	} else {
		l.makeRoom(now)
		b = &attemptBucket{}
		l.clients[key] = b
	}
	b.recent = append(b.recent, now)
	return 0, func(ok bool) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if ok {
			b.refund()
			return
		}
		b.fail(now, maxFailuresPerWindow)
		l.noteFailure(now)
	}
}

// makeRoom keeps the map under its bound. It forgets idle clients (at most once a
// second), then, if still full, the client that failed least recently.
func (l *failureLimiter) makeRoom(now time.Time) {
	if len(l.clients) < maxTrackedClients {
		return
	}
	if now.Sub(l.lastPrune) >= time.Second {
		l.lastPrune = now
		for k, c := range l.clients {
			if c.idle(now) {
				delete(l.clients, k)
			}
		}
	}
	if len(l.clients) < maxTrackedClients {
		return
	}
	oldest, oldestKey := time.Time{}, ""
	for k, c := range l.clients {
		if oldestKey == "" || c.lastFailure.Before(oldest) {
			oldest, oldestKey = c.lastFailure, k
		}
	}
	delete(l.clients, oldestKey)
}

// noteFailure logs one line, at most once a minute, when wrong tokens arrive from
// all clients together at more than maxGlobalFailures a minute. It refuses nothing.
func (l *failureLimiter) noteFailure(now time.Time) {
	kept := l.failures[:0]
	for _, t := range l.failures {
		if now.Sub(t) < failureWindow {
			kept = append(kept, t)
		}
	}
	l.failures = append(kept, now)
	if len(l.failures) >= maxGlobalFailures && now.Sub(l.lastNote) >= failureWindow {
		l.lastNote = now
		logf := l.logf
		if logf == nil {
			logf = log.Printf
		}
		logf("many wrong access tokens are arriving from several addresses; each address is slowed on its own")
	}
}

// shortTokenWarning is what to log at startup for an access token that is easy to
// guess, or "" for a good one. It never names the token or its length.
func shortTokenWarning(token string) string {
	if token == "" || utf8.RuneCountInString(token) >= minSafeTokenLength {
		return ""
	}
	return "the access token is short.\n" +
		"Short tokens can be guessed, and Obelisk's limit on wrong attempts only slows guessing.\n" +
		"Set an access token of " + strconv.Itoa(minSafeTokenLength) + " or more characters (OBELISK_AUTH_TOKEN or auth_token in config.json)."
}

// clientKey is the host part of the connection's address. An IPv6 address counts as
// its /64, since one machine usually holds a whole /64 of them.
func clientKey(r *http.Request) string {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return host
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String()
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
