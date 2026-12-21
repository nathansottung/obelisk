//go:build !guionly

package main

// ui_menu_test.go — the left menu and the "how much to show" control.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const menuModeAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
globalThis.__fetch=async(u,o)=>({status:200,ok:true,statusText:'OK',json:async()=>({}),text:async()=>'{}'});
(async()=>{
  // Every mode can be chosen from every other, Guided included (its rank is 0).
  for(const [from,to] of [['standard','guided'],['complete','guided'],['guided','standard'],['guided','complete'],['complete','standard']]){
    _uiMode=from;
    await setUIMode(to);
    ck(_uiMode===to,'choosing '+to+' from '+from+' left the mode at '+_uiMode);
  }
  // The nav button and the Settings picker call the same function, with the same names.
  for(const [m] of UI_MODES){
    ck(modeBtns().includes("setUIMode('"+m+"')"),'the buttons must offer '+m);
  }
  // A name that is not a mode is still refused.
  _uiMode='standard';
  await setUIMode('nonsense');
  ck(_uiMode==='standard','an unknown mode must be ignored; mode is '+_uiMode);
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestMenu_EveryModeCanBeChosenFromEveryMode(t *testing.T) {
	runUIHarness(t, "menu_mode_harness.js", menuModeAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so setUIMode was NOT executed here.")
}

func menuPage(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("ui", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The page is at least one screen high and grows with its content, so the sticky menu
// is not left behind by a long page; the lamp stays outside the scrolling list; the
// dark menu has a dark scroll bar.
func TestMenu_LayoutRules(t *testing.T) {
	s := menuPage(t)
	for _, want := range []string{
		"display:flex;min-height:100vh}",          // body grows with the page
		"flex-direction:column;color-scheme:dark", // dark scroll bar, lamp pinned below the list
		"nav #navgroups{flex:1 1 auto;min-height:0}",
		"nav .lamp{flex:none;",
		"nav #navgroups{overflow-y:auto",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("ui/index.html lost the menu rule %q", want)
		}
	}
	if strings.Contains(s, "html,body{margin:0;height:100%}") {
		t.Error("body must not be held to one screen high: the sticky menu scrolls away on a long page")
	}
}

const menuNavAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
(async()=>{
  const grp=id=>NAV_GROUPS.find(g=>g.id===id);
  // Standard promises every tool: the groups with Verify, Restore, Jobs, Volumes and Settings start open.
  for(const id of ['CHECK','RECOVER','SYSTEM'])ck(!grp(id).situational,id+' must start open');
  // Restore sits under RECOVER, shows in Guided, and has a page.
  const r=grp('RECOVER').items.find(i=>i[0]==='restore');
  ck(r&&r[1]==='Restore'&&r[3]==='guided','RECOVER must hold a Restore entry shown in Guided');
  ck(typeof views.restore==='function','the Restore entry needs a view');
  _uiMode='standard';localStorage.clear();
  renderNav();
  const h=__el('#navgroups').innerHTML;
  for(const id of ['CHECK','RECOVER','SYSTEM'])ck(!new RegExp('class="grp collapsed" data-grp="'+id+'"').test(h),id+' is folded in Standard');
  // one heading for the control, in the nav, and the same string wherever it is built
  ck(MODE_HEADING==='How much to show','the heading is '+MODE_HEADING);
  ck(h.includes('HOW MUCH TO SHOW'),'the menu foot uses the heading');
  ck(modePicker().includes('<h2>How much to show</h2>'),'the picker uses the heading');
  ck(modeControl().includes('aria-label="How much to show"'),'Settings uses the heading');
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestMenu_StandardOpensEveryToolAndRestoreIsThere(t *testing.T) {
	runUIHarness(t, "menu_nav_harness.js", menuNavAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the menu was NOT executed here.")
}

func TestMenu_NoOldHeadings(t *testing.T) {
	s := menuPage(t)
	for _, bad := range []string{"How much do you want to see?", "line('Guidance'", "and hide the rest"} {
		if strings.Contains(s, bad) {
			t.Errorf("ui/index.html still says %q", bad)
		}
	}
}

// Packages and Restore: below 1100px the buttons wrap and the panel scrolls, so none sits past the window edge.
func TestMenu_PackagesFitsSmallWindow(t *testing.T) {
	s := menuPage(t)
	for _, want := range []string{
		"#view[data-v=packages] .panel,#view[data-v=restore] .panel{overflow-x:auto}",
		"td.row{max-width:210px}",
		"view.dataset.v=v;",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("ui/index.html lost %q", want)
		}
	}
}
