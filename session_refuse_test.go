//go:build !guionly

package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// The owner's sign-in window gets the program's file name and whether this is Windows,
// never a folder; token mode gives neither.
func TestRefuse_OwnerModeNamesTheProgramOnly(t *testing.T) {
	owner, _ := newSessionAuth("", 7821)
	rec := httptest.NewRecorder()
	owner.refuse(rec)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	prog, _ := got["program"].(string)
	if prog == "" || prog != filepath.Base(prog) || strings.ContainsAny(prog, `/\`) {
		t.Errorf("program should be a base name, got %q", prog)
	}
	if _, ok := got["windows"].(bool); !ok {
		t.Errorf("no windows flag: %v", got)
	}
	tok, _ := newSessionAuth("s3cret", 7821)
	rec = httptest.NewRecorder()
	tok.refuse(rec)
	if strings.Contains(rec.Body.String(), "program") || strings.Contains(rec.Body.String(), "windows") {
		t.Errorf("token mode gave program details: %s", rec.Body.String())
	}
}
