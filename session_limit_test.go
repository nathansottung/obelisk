//go:build !guionly

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// limitFixture is a token-mode gate with a clock the test moves by hand.
type limitFixture struct {
	t    *testing.T
	auth *sessionAuth
	base string
	h    http.Handler
	now  time.Time
}

func newLimitFixture(t *testing.T, token string) *limitFixture {
	t.Helper()
	auth, err := newSessionAuth(token, 7821)
	if err != nil {
		t.Fatal(err)
	}
	f := &limitFixture{t: t, auth: auth, now: time.Unix(1_800_000_000, 0)}
	auth.now = func() time.Time { return f.now }
	f.base = sessionGateServer(t, auth).URL
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	f.h = auth.middleware(inner, func(p string) bool { return p == "/" })
	return f
}

func (f *limitFixture) bearer(path, bearer string) *http.Response {
	return f.bearerFrom("192.0.2.1:50000", path, bearer)
}

// bearerFrom sends the request as if it came from remote ("host:port").
func (f *limitFixture) bearerFrom(remote, path, bearer string) *http.Response {
	f.t.Helper()
	req := uiCall(http.MethodPost, "http://127.0.0.1:7821"+path, nil)
	req.RemoteAddr = remote
	req.Header.Set("Authorization", "Bearer "+bearer)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec.Result()
}

func (f *limitFixture) code(code string) int {
	f.t.Helper()
	res, err := signInClient().Get(f.base + signInPath + "?code=" + url.QueryEscape(code))
	if err != nil {
		f.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// retryAfter returns the Retry-After seconds of a 429, failing if it is missing.
func retryAfter(t *testing.T, res *http.Response) time.Duration {
	t.Helper()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", res.StatusCode)
	}
	n, err := strconv.Atoi(res.Header.Get("Retry-After"))
	if err != nil || n <= 0 {
		t.Fatalf("Retry-After %q", res.Header.Get("Retry-After"))
	}
	return time.Duration(n) * time.Second
}

const limitToken = "fixture-configured-token-with-enough-length"

func TestToken_WrongGuessesAreSlowedAndOwnerGetsBackIn(t *testing.T) {
	f := newLimitFixture(t, limitToken)
	for i := 0; i < 10; i++ {
		if res := f.bearer(sessionExchangePath, "wrong"); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("guess %d: %d", i, res.StatusCode)
		}
		f.now = f.now.Add(time.Second)
	}
	// Past ten failures in a minute: refused, even for the right token.
	wait := retryAfter(t, f.bearer(sessionExchangePath, limitToken))
	// Not permanent: after the delay the right token works.
	f.now = f.now.Add(wait)
	if res := f.bearer(sessionExchangePath, limitToken); res.StatusCode != http.StatusOK {
		t.Fatalf("after the delay: %d", res.StatusCode)
	}
}

func TestToken_DelayGrowsButIsCapped(t *testing.T) {
	f := newLimitFixture(t, limitToken)
	var last, biggest time.Duration
	for round := 0; round < 12; round++ {
		for i := 0; i < 10; i++ {
			f.bearer(sessionExchangePath, "wrong")
		}
		wait := retryAfter(t, f.bearer(sessionExchangePath, "wrong"))
		if round > 0 && round < 4 && wait <= last {
			t.Fatalf("round %d: delay %v did not grow past %v", round, wait, last)
		}
		last = wait
		if wait > biggest {
			biggest = wait
		}
		f.now = f.now.Add(wait)
	}
	if biggest > 10*time.Minute {
		t.Fatalf("delay reached %v; the owner must never be locked out for long", biggest)
	}
}

func TestToken_QuietTimeForgivesEarlierFailures(t *testing.T) {
	f := newLimitFixture(t, limitToken)
	for i := 0; i < 9; i++ {
		f.bearer(sessionExchangePath, "wrong")
	}
	f.now = f.now.Add(2 * time.Minute)
	for i := 0; i < 9; i++ {
		f.bearer(sessionExchangePath, "wrong")
	}
	if res := f.bearer(sessionExchangePath, limitToken); res.StatusCode != http.StatusOK {
		t.Fatalf("spread-out mistakes were counted together: %d", res.StatusCode)
	}
}

func TestToken_WrongBearerOnAnyRouteCounts(t *testing.T) {
	f := newLimitFixture(t, limitToken)
	for i := 0; i < 10; i++ {
		f.bearer("/api/anything", "wrong")
	}
	retryAfter(t, f.bearer(sessionExchangePath, limitToken))
}

func TestToken_ValidSessionKeepsWorkingWhileGuessesAreBlocked(t *testing.T) {
	f := newLimitFixture(t, limitToken)
	session := signInCookie(t, f.base, f.auth)
	for i := 0; i < 11; i++ {
		f.bearer(sessionExchangePath, "wrong")
	}
	res, err := http.DefaultClient.Do(uiCall(http.MethodGet, f.base+"/", session))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	req := uiCall(http.MethodPost, f.base+"/api/x", session)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("a signed-in browser was refused while guesses were blocked: %d", res.StatusCode)
	}
}

func TestSignIn_WrongLinksNeverBlockAGoodLink(t *testing.T) {
	f := newLimitFixture(t, "")
	for i := 0; i < 60; i++ {
		if got := f.code("not-a-real-code"); got != http.StatusUnauthorized {
			t.Fatalf("guess %d: %d", i, got)
		}
	}
	good, _ := f.auth.mintCode()
	if got := f.code(good); got != http.StatusOK {
		t.Fatalf("a good link after wrong ones: %d", got)
	}
}

func TestToken_ClientsAreCountedSeparately(t *testing.T) {
	f := newLimitFixture(t, limitToken)
	for i := 0; i < 12; i++ {
		f.bearerFrom("198.51.100.7:4000", sessionExchangePath, "wrong")
	}
	retryAfter(t, f.bearerFrom("198.51.100.7:4001", sessionExchangePath, limitToken))
	if res := f.bearerFrom("203.0.113.9:4000", sessionExchangePath, limitToken); res.StatusCode != http.StatusOK {
		t.Fatalf("another client was blocked by the first: %d", res.StatusCode)
	}
}

func TestToken_GuessesSpreadAcrossAddressesNeverBlockACorrectToken(t *testing.T) {
	f := newLimitFixture(t, limitToken)
	var lines []string
	f.auth.badTokens.logf = func(format string, a ...any) { lines = append(lines, fmt.Sprintf(format, a...)) }
	for i := 0; i < 300; i++ {
		f.bearerFrom(fmt.Sprintf("10.1.%d.%d:4000", i/200, i%200+1), sessionExchangePath, "wrong")
	}
	if res := f.bearerFrom("203.0.113.50:4000", sessionExchangePath, limitToken); res.StatusCode != http.StatusOK {
		t.Fatalf("a fresh address with the right token: %d", res.StatusCode)
	}
	if len(lines) != 1 {
		t.Fatalf("expected one log line for the spread, got %d: %v", len(lines), lines)
	}
}

func TestToken_OneIPv6BlockIsOneClient(t *testing.T) {
	f := newLimitFixture(t, limitToken)
	for i := 0; i < 12; i++ {
		f.bearerFrom(fmt.Sprintf("[2001:db8:1:2:%x::1]:4000", i+1), sessionExchangePath, "wrong")
	}
	retryAfter(t, f.bearerFrom("[2001:db8:1:2:ffff::9]:4000", sessionExchangePath, limitToken))
	if res := f.bearerFrom("[2001:db8:1:3::1]:4000", sessionExchangePath, limitToken); res.StatusCode != http.StatusOK {
		t.Fatalf("another /64 was blocked: %d", res.StatusCode)
	}
	r := &http.Request{RemoteAddr: "[::ffff:192.0.2.5]:80"}
	if got := clientKey(r); got != "192.0.2.5" {
		t.Fatalf("IPv4-mapped address keyed as %q", got)
	}
}

func TestToken_AttemptsAreCountedBeforeTheyAreChecked(t *testing.T) {
	var l failureLimiter
	now := time.Unix(1_800_000_000, 0)
	for i := 0; i < maxFailuresPerWindow; i++ {
		if w, done := l.begin("c", now); w != 0 || done == nil {
			t.Fatalf("attempt %d refused", i+1)
		}
	}
	if w, done := l.begin("c", now); w <= 0 || done != nil {
		t.Fatal("the attempt past the limit was allowed while others were still being checked")
	}
}

func TestToken_FullMapForgetsTheLeastRecentFailure(t *testing.T) {
	var l failureLimiter
	now := time.Unix(1_800_000_000, 0)
	for i := 0; i < maxTrackedClients; i++ {
		_, done := l.begin(fmt.Sprintf("c%d", i), now.Add(time.Duration(i)*time.Millisecond))
		done(false)
	}
	_, done := l.begin("newcomer", now.Add(time.Second))
	done(true)
	if len(l.clients) != maxTrackedClients {
		t.Fatalf("map holds %d", len(l.clients))
	}
	if _, ok := l.clients["c0"]; ok {
		t.Fatal("the least recent failure was kept")
	}
}

func TestStartup_ShortTokenWarnsWithoutNamingIt(t *testing.T) {
	short := "abcdef-ghijk" // 12 characters
	w := shortTokenWarning(short)
	if w == "" || strings.Count(w, "\n") != 2 {
		t.Fatalf("expected a three-line warning, got %q", w)
	}
	if strings.Contains(w, short) || strings.Contains(w, "12") {
		t.Fatalf("the warning names the token or its length: %q", w)
	}
	if shortTokenWarning(strings.Repeat("x", 20)) != "" || shortTokenWarning("") != "" {
		t.Fatal("a good or absent token was warned about")
	}
	if shortTokenWarning(strings.Repeat("\U0001F512", 7)) == "" { // 7 characters, 28 bytes
		t.Fatal("a short token of wide characters was not warned about")
	}
}

func TestToken_DelayReachesExactlyThreeHundredSecondsAndForgetsAfterQuiet(t *testing.T) {
	f := newLimitFixture(t, limitToken)
	var waits []time.Duration
	for round := 0; round < 9; round++ {
		for i := 0; i < 10; i++ {
			f.bearer(sessionExchangePath, "wrong")
		}
		w := retryAfter(t, f.bearer(sessionExchangePath, "wrong"))
		waits = append(waits, w)
		f.now = f.now.Add(w)
	}
	want := []time.Duration{5, 10, 20, 40, 80, 160, 300, 300, 300}
	for i, w := range waits {
		if w != want[i]*time.Second {
			t.Fatalf("delays %v, want %v", waits, want)
		}
	}
	f.now = f.now.Add(11 * time.Minute)
	for i := 0; i < 10; i++ {
		f.bearer(sessionExchangePath, "wrong")
	}
	if w := retryAfter(t, f.bearer(sessionExchangePath, "wrong")); w != 5*time.Second {
		t.Fatalf("after a quiet stretch the delay is %v, want 5s", w)
	}
}

func TestSignIn_WrongTokensDoNotBlockTheLocalCommandsLink(t *testing.T) {
	isolateSigninFolder(t)
	f := newLimitFixture(t, "")
	// Owner mode: stray Authorization headers are not guesses at anything.
	for i := 0; i < 30; i++ {
		f.bearer(sessionExchangePath, "wrong")
	}
	key := f.auth.reentryKey()
	code, err := requestReentryCode(f.base, f.auth.addr, key)
	if err != nil || code == "" {
		t.Fatalf("the sign-in command was blocked: %v", err)
	}
	if got := f.code(code); got != http.StatusOK {
		t.Fatalf("its link: %d", got)
	}
}
