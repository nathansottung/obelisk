//go:build !guionly

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func keyRespFixture(t *testing.T) (kvFixture, *http.ServeMux) {
	t.Helper()
	f := newKV(t, []map[string]any{}, []map[string]any{})
	mux := http.NewServeMux()
	api(mux, f.app)
	return f, mux
}

func mustNoStore(t *testing.T, what string, h http.Header) {
	t.Helper()
	if got := h.Get("Cache-Control"); got != "no-store" {
		t.Errorf("%s: Cache-Control %q, want no-store", what, got)
	}
	if got := h.Get("Pragma"); got != "no-cache" {
		t.Errorf("%s: Pragma %q, want no-cache", what, got)
	}
}

func TestKeyResponses_AreNeverCached(t *testing.T) {
	_, mux := keyRespFixture(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/keys", strings.NewReader(`{"note":"x"}`)))
	if rec.Code != 200 {
		t.Fatalf("create key: %d %s", rec.Code, rec.Body.String())
	}
	mustNoStore(t, "POST /api/keys", rec.Header())
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	ref, _ := out["key_ref"].(string)

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/keys/"+ref+"/qr.png", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("qr: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	mustNoStore(t, "GET qr.png", rec.Header())

	// An error answer for the same route is not cached either.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/keys/K-NOPE/qr.png", nil))
	mustNoStore(t, "GET qr.png (unknown key)", rec.Header())
}

func TestServer_SecurityHeadersOnEveryResponse(t *testing.T) {
	f := newKV(t, []map[string]any{}, []map[string]any{})
	auth, _ := newSessionAuth("", 7821)
	ts := httptest.NewServer(serverHandler(f.app, auth))
	defer ts.Close()
	sess := signInCookie(t, ts.URL, auth)
	ref, _, _, err := f.app.GenerateKey("")
	if err != nil {
		t.Fatal(err)
	}
	// Signed in, and with no cookie at all (the 401, the sign-in page, the redirect).
	cases := []struct {
		path string
		sess *browserSession
	}{{"/", sess}, {"/api/config", sess}, {"/api/keys/" + ref + "/qr.png", sess}, {"/no-such-page", sess},
		{"/api/config", nil}, {"/api/keys/" + ref + "/qr.png", nil}, {signInPath, nil}, {"/index.html", nil}}
	for _, c := range cases {
		path := c.path
		res, err := signInClient().Do(uiCall(http.MethodGet, ts.URL+path, c.sess))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		for k, want := range map[string]string{
			"X-Content-Type-Options": "nosniff",
			"Referrer-Policy":        "no-referrer",
			"X-Frame-Options":        "DENY",
		} {
			if got := res.Header.Get(k); got != want {
				t.Errorf("%s: %s %q, want %q", path, k, got, want)
			}
		}
		csp := res.Header.Get("Content-Security-Policy")
		for _, part := range []string{"default-src 'self'", "frame-ancestors 'none'", "base-uri 'none'", "form-action 'self'", "connect-src 'self'"} {
			if !strings.Contains(csp, part) {
				t.Errorf("%s: Content-Security-Policy %q lacks %q", path, csp, part)
			}
		}
		if strings.Contains(path, "qr.png") && c.sess != nil {
			mustNoStore(t, path, res.Header)
		}
	}
}

func TestKeySheetVerify_IncompleteSheetNeverPasses(t *testing.T) {
	f, mux := keyRespFixture(t)
	ref, pass, fpr, err := f.app.GenerateKey("")
	if err != nil {
		t.Fatal(err)
	}
	full := keySheet(ref, "", fpr, pass)
	lines := strings.Split(full, "\n")
	var payloadIdx []int
	for i, ln := range lines {
		if keySheetLineRe.MatchString(ln) {
			payloadIdx = append(payloadIdx, i)
		}
	}
	if len(payloadIdx) < 3 {
		t.Fatalf("fixture needs 3+ payload lines, got %d", len(payloadIdx))
	}
	drop := func(src []string, at int) string {
		var out []string
		for i, ln := range src {
			if i != at {
				out = append(out, ln)
			}
		}
		return strings.Join(out, "\n")
	}
	payloadOnly := func(src []string) []string {
		var out []string
		for _, ln := range src {
			if keySheetLineRe.MatchString(ln) {
				out = append(out, ln)
			}
		}
		return out
	}
	verify := func(sheet, key string) map[string]any {
		body, _ := json.Marshal(map[string]string{"sheet": sheet, "key_ref": key})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/keysheet/verify", strings.NewReader(string(body))))
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("verify: %v %s", err, rec.Body.String())
		}
		return out
	}
	last, mid := payloadIdx[len(payloadIdx)-1], payloadIdx[1]
	po := payloadOnly(lines)
	sheets := map[string]string{
		"last line missing, header kept":    drop(lines, last),
		"middle line missing, header kept":  drop(lines, mid),
		"last line missing, payload only":   strings.Join(po[:len(po)-1], "\n"),
		"middle line missing, payload only": drop(po, 1),
	}
	for name, sheet := range sheets {
		for refName, key := range map[string]string{"right reference": ref, "no reference": "", "unknown reference": "K-NOSUCH"} {
			if out := verify(sheet, key); out["ok"] == true {
				t.Errorf("%s / %s: an incomplete sheet passed: %v", name, refName, out)
			}
		}
	}

	// A whole sheet still passes with its reference, and on its own structure
	// when it carries its header.
	if out := verify(full, ref); out["ok"] != true {
		t.Errorf("whole sheet, right reference: %v", out)
	}
	if out := verify(full, ""); out["ok"] != true {
		t.Errorf("whole sheet with header, no reference: %v", out)
	}
	if out := verify(full, "K-NOSUCH"); out["ok"] == true {
		t.Errorf("an unknown reference must not pass: %v", out)
	}
	// Payload lines alone cannot show that the last line is there.
	out := verify(strings.Join(po, "\n"), "")
	if out["ok"] == true || out["needs_reference"] != true {
		t.Errorf("payload only, no reference must not pass: %v", out)
	}
	if notes, _ := json.Marshal(out["notes"]); !strings.Contains(string(notes), "cannot be checked without the key's reference") {
		t.Errorf("payload only, no reference: notes %s", notes)
	}
	if out := verify(strings.Join(po, "\n"), ref); out["ok"] != true {
		t.Errorf("payload only, right reference: %v", out)
	}
}
