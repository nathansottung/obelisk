//go:build !guionly

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The readiness route needs no sign-in, answers "ok" and nothing else, and the
// anti-framing headers still go out with it.
func TestHealthz_NeedsNoSessionAndSaysOnlyOK(t *testing.T) {
	for _, token := range []string{"", "a-long-test-token"} {
		app := sessionTestApp(t)
		auth, err := newSessionAuth(token, 7821)
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewServer(serverHandler(app, auth))
		res, err := http.Get(ts.URL + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "ok" {
			t.Errorf("token %q: /healthz answered %d %q, want 200 \"ok\"", token, res.StatusCode, body)
		}
		if res.Header.Get("X-Frame-Options") != "DENY" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Errorf("token %q: /healthz lacks the anti-framing headers: %v", token, res.Header)
		}
		if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
			t.Errorf("token %q: content type %q", token, ct)
		}
		// Only reading is allowed.
		post, err := http.Post(ts.URL+"/healthz", "text/plain", strings.NewReader("x"))
		if err != nil {
			t.Fatal(err)
		}
		post.Body.Close()
		if post.StatusCode == http.StatusOK {
			t.Errorf("token %q: POST /healthz answered 200", token)
		}
		ts.Close()
	}
}

func TestDockerfile_BaseImagesArePinnedByDigest(t *testing.T) {
	b, err := os.ReadFile("Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	from := regexp.MustCompile(`(?m)^FROM\s+(\S+)`)
	pinned := regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
	found := from.FindAllStringSubmatch(string(b), -1)
	if len(found) < 2 {
		t.Fatalf("expected at least two FROM lines, found %d", len(found))
	}
	for _, m := range found {
		if !pinned.MatchString(m[1]) {
			t.Errorf("FROM %s has no @sha256 digest", m[1])
		}
	}
	if strings.Contains(string(b), "alpine:3.20") {
		t.Errorf("Dockerfile still uses the retired alpine:3.20")
	}
	if !strings.Contains(string(b), "/healthz") {
		t.Errorf("Dockerfile healthcheck does not use /healthz")
	}
}

func TestCompose_NoLatestTagAndAHealthcheck(t *testing.T) {
	b, err := os.ReadFile("docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(b), "\n") {
		code := strings.SplitN(line, "#", 2)[0]
		if strings.Contains(code, ":latest") {
			t.Errorf("docker-compose.yml line %d uses :latest", i+1)
		}
	}
	if !strings.Contains(string(b), "/healthz") {
		t.Errorf("compose healthcheck does not use /healthz")
	}
}
