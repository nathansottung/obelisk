//go:build !guionly

package main

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"
)

// limitFixture is a token-mode gate with a clock the test moves by hand.
type limitFixture struct {
	t    *testing.T
	auth *sessionAuth
	base string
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
	return f
}

func (f *limitFixture) bearer(path, bearer string) *http.Response {
	f.t.Helper()
	req := uiCall(http.MethodPost, f.base+path, nil)
	req.Header.Set("Authorization", "Bearer "+bearer)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	res.Body.Close()
	return res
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

func TestSignIn_WrongLinksAreSlowedThenAllowed(t *testing.T) {
	f := newLimitFixture(t, "")
	for i := 0; i < 10; i++ {
		if got := f.code("not-a-real-code"); got != http.StatusUnauthorized {
			t.Fatalf("guess %d: %d", i, got)
		}
	}
	good, _ := f.auth.mintCode()
	res, err := signInClient().Get(f.base + signInPath + "?code=" + url.QueryEscape(good))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	wait := retryAfter(t, res)
	f.now = f.now.Add(wait)
	if got := f.code(good); got != http.StatusOK {
		t.Fatalf("a good link after the delay: %d", got)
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
