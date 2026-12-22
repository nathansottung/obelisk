//go:build !guionly

package main

// refusal_shape_test.go — a refusal the API sends says what happened, why it matters and
// what to do as three short fields, with the technical text kept as detail. The old
// "error" sentence is unchanged, so anything that reads it still works.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRefusal_APIBodyCarriesThreeLinesAndDetail(t *testing.T) {
	w := httptest.NewRecorder()
	old := fmt.Errorf("%q is a sourceless archive — it has no source folder to scan", "A")
	jsonErr(w, 400, refusal("This archive has no source folder.", "Its files come from adopted media.", "Adopt a drive into it instead.", old))
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["error"] != old.Error() {
		t.Errorf("error text changed: %q", got["error"])
	}
	for _, k := range []string{"what", "why", "todo", "detail"} {
		if got[k] == "" {
			t.Errorf("field %q missing: %v", k, got)
		}
	}
	if got["detail"] != old.Error() {
		t.Errorf("detail should hold the technical text: %q", got["detail"])
	}
}

func TestRefusal_PlainErrorKeepsOnlyErrorField(t *testing.T) {
	w := httptest.NewRecorder()
	jsonErr(w, 404, errors.New("archive not found"))
	var got map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if len(got) != 1 || got["error"] != "archive not found" {
		t.Errorf("a plain error must stay one field: %v", got)
	}
}

// Each refusal the UI shows by name has all three lines, and each line is short.
func TestRefusal_NamedRefusalsAreShort(t *testing.T) {
	for name, e := range map[string]error{
		"sourceless scan":      refusalSourcelessScan("A"),
		"sourceless reconcile": refusalSourcelessReconcile("A"),
		"drive gone":           refusalDriveGone(),
		"cannot plan":          refusalCannotPlan("E:", "not enough room"),
		"volume exists":        refusalVolumeExists("V"),
		"no device":            refusalNoDevice("E:"),
		"drive key":            refusalDriveKeyUnconfirmed(),
		"needs confirmation":   refusalNeedsConfirmation("x"),
		"too many downloads":   refusalTooManyDownloads(),
	} {
		var se *shapedError
		if !errors.As(e, &se) {
			t.Errorf("%s: not a shaped refusal", name)
			continue
		}
		for field, line := range map[string]string{"what": se.what, "why": se.why, "todo": se.todo} {
			if n := len(strings.Fields(line)); n == 0 || n > 14 {
				t.Errorf("%s: %s is %d words: %q", name, field, n, line)
			}
		}
		if e.Error() == "" {
			t.Errorf("%s: empty error text", name)
		}
	}
}
