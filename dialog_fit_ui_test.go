//go:build !guionly

package main

// dialog_fit_ui_test.go — dialogs in a small window. A dialog must never outgrow the
// window: its body scrolls and its buttons stay in view, long paths wrap, and a wide
// table scrolls inside its own box. The measuring was done in a real browser at 800x500
// and 1280x800; this test keeps the rules that made it pass from being dropped.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDialogFit_SmallWindowRules(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("ui", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"dialog{max-height:calc(100vh - 24px);overflow-wrap:break-word}", // never taller than the window
		"dialog .mono{overflow-wrap:anywhere}",                           // long paths wrap
		"dialog table{display:block;max-width:100%;overflow-x:auto}",     // a wide table scrolls in its own box
		"dialog.dsh[open]{display:flex;flex-direction:column;overflow:hidden}",
		".dsh .dlgbody{flex:1 1 auto;min-height:0;overflow:auto",
		"dialog .dlgfoot{flex:none",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("ui/index.html lost the small-window rule %q", want)
		}
	}
	// Every dialog the page builds itself, apart from the pickers and the sign-in box, puts
	// its buttons in the footer. dlg() does it for the rest.
	if n := strings.Count(s, "dlgShell(d,"); n < 7 {
		t.Errorf("dlgShell is used %d times; want the definition, dlg() and the five dialogs that list paths or files", n)
	}
	if !strings.Contains(s, "d.querySelector('.dlgfoot').prepend(...kids)") {
		t.Error("dlg() must move the main button into the footer next to Cancel")
	}
	// No dialog body may be a fixed pixel width.
	for i, line := range strings.Split(s, "\n") {
		if strings.Contains(line, "<dialog") && strings.Contains(line, "width:") && !strings.Contains(line, "max-width") {
			t.Errorf("ui/index.html:%d gives a dialog a fixed width", i+1)
		}
	}
}
