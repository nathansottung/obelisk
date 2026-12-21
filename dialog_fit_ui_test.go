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

func TestDialogFit_NavAndRestoreLayout(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("ui", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "@media (min-width:761px){nav{position:sticky;top:0;height:100vh;overflow:hidden}nav #navgroups{overflow-y:auto;overscroll-behavior:contain}}") {
		t.Error("on a wide window the nav column must stay put and scroll on its own")
	}
	// the line that explains Restore comes before the row of buttons, so the button can move to the footer
	h, r := strings.Index(s, "Repairs with par2 if needed"), strings.Index(s, `onclick="go()">Restore</button>`)
	if h < 0 || r < 0 || h > r {
		t.Errorf("the Restore help line must come before the Restore button row (%d, %d)", h, r)
	}
}

const dialogFocusAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
(async()=>{
  const mk=(t,vis,extra)=>Object.assign({type:t,offsetParent:vis?{}:null,focused:false,focus(){this.focused=true},closest:()=>null},extra||{});
  const hidden=mk('text',false),box=mk('checkbox',true),ro=mk('text',true,{readOnly:true}),typed=mk('text',true),later=mk('text',true);
  // the page's own selector decides what is a candidate; the fake returns what it would match
  const d={querySelectorAll:sel=>{globalThis.__sel=sel;return [hidden,ro,typed,later]}};
  dlgFocus(d);
  ck(typed.focused&&!hidden.focused&&!ro.focused&&!later.focused,'the first visible, editable field must take focus');
  ck(/checkbox/.test(globalThis.__sel)&&/radio/.test(globalThis.__sel),'checkboxes and radio buttons are not chosen: '+globalThis.__sel);
  dlgFocus({querySelectorAll:()=>[]}); // nothing to focus: no error
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestDialogFit_FocusFirstField(t *testing.T) {
	runUIHarness(t, "dialog_focus_harness.js", dialogFocusAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so dlgFocus was NOT executed here.")
}
