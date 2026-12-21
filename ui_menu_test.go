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
  ck(grp('INGEST').situational,'INGEST must start folded');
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
  ck(__el('#navmode').innerHTML.includes('HOW MUCH TO SHOW')&&!h.includes('HOW MUCH TO SHOW'),'the foot is its own element, outside the scrolling list, and uses the heading');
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

// Packages and Restore: below 1200px the panel scrolls sideways and the buttons stay pinned at its right edge.
// These are CSS rules: a browser is needed to see them work, and this test only checks they are still there.
func TestMenu_PackagesFitsSmallWindow(t *testing.T) {
	s := menuPage(t)
	for _, want := range []string{
		"@media (max-width:1200px){#view[data-v=packages] .panel,#view[data-v=restore] .panel{overflow-x:auto}",
		"td.row{display:table-cell;position:sticky;right:0;background:var(--panel);box-shadow:18px 0 0 var(--panel);text-align:right}",
		"#view[data-v=packages] td:first-child,#view[data-v=restore] td:first-child{overflow-wrap:anywhere}",
		"nav .lamp{flex:none;min-height:50px;",
		"view.dataset.v=v;",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("ui/index.html lost %q", want)
		}
	}
}

const menuRestoreAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
let chunks=[];
globalThis.__fetch=async(u,o)=>{
  const m=(o&&o.method)||'GET';
  const out=/\/api\/chunks$/.test(u)?chunks:/\/api\/config$/.test(u)?{config:{}}:/\/api\/volumes$/.test(u)?[]:/verify$/.test(u)?{ok:true}:{};
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)};
};
const tick=()=>new Promise(r=>setTimeout(r,80));
const written={id:7,name:'Pkg-1',status:'VERIFIED',data_bytes:1,file_count:1,staged_dir:'C:\\w',written_dest:'C:\\d',copies:[]};
(async()=>{
  // one written package: the line, the page title and the row's button
  chunks=[written];
  await views.restore();
  let h=__el('#view').innerHTML;
  ck(h.includes('<h1>Restore</h1>'),'the page is titled Restore');
  ck(h.includes('To restore a package')&&!h.includes('Nothing to restore'),'with a written package the line says what to press');
  ck(h.includes('Restore package…'),'the written package has its Restore button');
  ck(!h.includes('Go to Packages'),'a Guided user is not sent to Packages from here');
  // a redraw after a check (doVerify, the medium check) keeps the line
  location.hash='#restore';
  __el('#view').innerHTML='';
  await doVerify(7);await tick();
  h=__el('#view').innerHTML;
  ck(h.includes('To restore a package')&&h.includes('Restore package…'),'after a check the Restore page still has its line and button; got: '+h.slice(0,200));
  // none written
  chunks=[{...written,written_dest:'',id:8}];
  await views.restore();
  h=__el('#view').innerHTML;
  ck(h.includes('Nothing to restore yet: no package has been written'),'with nothing written the line says so');
  ck(!h.includes('Restore package…'),'no Restore button without a written package');
  chunks=[];
  await views.restore();
  ck(__el('#view').innerHTML.includes('Nothing to restore yet'),'with no packages at all the line says so');
  // Packages itself has no Restore line
  await views.packages();
  ck(!__el('#view').innerHTML.includes('To restore a package')&&__el('#view').innerHTML.includes('<h1>Packages</h1>'),'Packages is unchanged');
  // a choice saved by the user survives a redraw of the menu
  localStorage.setItem('navCollapsed',JSON.stringify({SYSTEM:true,PROTECT:false}));
  _uiMode='standard';
  renderNav();
  const nav=__el('#navgroups').innerHTML;
  ck(/class="grp collapsed" data-grp="SYSTEM"/.test(nav),'a folded SYSTEM stays folded after renderNav');
  ck(!/class="grp collapsed" data-grp="PROTECT"/.test(nav),'an opened PROTECT stays open after renderNav');
  // a narrow window folds the long groups by default, and a saved choice still wins
  localStorage.clear();window.innerWidth=700;location.hash='#home';
  renderNav();
  const narrow=__el('#navgroups').innerHTML;
  for(const id of ['CHECK','RECOVER','SYSTEM'])ck(new RegExp('class="grp collapsed" data-grp="'+id+'"').test(narrow),id+' starts folded at 700 wide');
  ck(!/class="grp collapsed" data-grp="ORGANIZE"/.test(narrow),'ORGANIZE stays open at 700 wide');
  localStorage.setItem('navCollapsed',JSON.stringify({SYSTEM:false}));
  renderNav();
  ck(!/class="grp collapsed" data-grp="SYSTEM"/.test(__el('#navgroups').innerHTML),'a saved open SYSTEM wins at 700 wide');
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestMenu_RestorePageAndSavedFolds(t *testing.T) {
	runUIHarness(t, "menu_restore_harness.js", menuRestoreAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the Restore page and the menu were NOT executed here.")
}

// The menu list's scroll behaviour, run against the page's own renderNav with stand-in
// elements that report fixed sizes. This checks the page's logic only. That a browser keeps
// a list's scroll position when its contents are replaced was checked by hand in a browser
// (scrolled to 660 of 660 and to 100, then redrawn: both unchanged); it is not tested here.
const menuScrollAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const box=__el('#navgroups');
let item=null,anchors=[],pageScrolls=[],itemScrolls=0;
box.scrollTop=0;
box.getBoundingClientRect=()=>({top:100,bottom:400,left:0,right:200,width:200,height:300});
box.querySelector=sel=>sel==='a.on'?item:null;
box.querySelectorAll=sel=>sel==='a'?anchors:[];
globalThis.scrollTo=(x,y)=>pageScrolls.push([x,y]);
const mkItem=(top,bottom)=>({getBoundingClientRect:()=>({top,bottom,left:0,right:200,width:200,height:bottom-top}),scrollIntoView:()=>{itemScrolls++}});
const mkAnchor=()=>{const a={h:{}};a.addEventListener=(t,f)=>{a.h[t]=f};return a};
(async()=>{
  _uiMode='standard';location.hash='#home';window.innerWidth=1280;localStorage.clear();

  // 1. a redraw leaves the list where it was when the current item is in view
  item=mkItem(200,240);box.scrollTop=120;pageScrolls=[];itemScrolls=0;
  renderNav();
  ck(box.scrollTop===120,'an item in view must leave the list where it was; scrollTop='+box.scrollTop);

  // 2. out of view: only the list moves, just enough
  item=mkItem(450,490);box.scrollTop=120;
  renderNav();
  ck(box.scrollTop===210,'an item below the list must scroll the list down by 90; scrollTop='+box.scrollTop);
  item=mkItem(50,90);box.scrollTop=120;
  renderNav();
  ck(box.scrollTop===70,'an item above the list must scroll the list up by 50; scrollTop='+box.scrollTop);
  ck(pageScrolls.length===0&&itemScrolls===0,'a redraw must move only the list, not the page ('+pageScrolls.length+' page scrolls, '+itemScrolls+' scrollIntoView calls)');

  // 3. a click on a menu link: on a wide window the page goes to the top; on a narrow one it does not
  item=null;anchors=[mkAnchor(),mkAnchor()];
  renderNav();
  ck(typeof anchors[0].h.click==='function','every menu link needs a click handler');
  pageScrolls=[];anchors[0].h.click();
  ck(pageScrolls.length===1&&pageScrolls[0][0]===0&&pageScrolls[0][1]===0,'a menu click on a wide window must scroll the page to the top: '+JSON.stringify(pageScrolls));
  window.innerWidth=700;pageScrolls=[];anchors[1].h.click();
  ck(pageScrolls.length===0,'a menu click on a narrow window must not scroll the page');
  // Back (a hash change runs route) and a mode change do not scroll the page; Back opens the old page at its top
  window.innerWidth=1280;pageScrolls=[];
  route();await new Promise(r=>setTimeout(r,50));
  setUIMode('guided');await new Promise(r=>setTimeout(r,50));
  ck(pageScrolls.length===0,'Back and a mode change must not scroll the page: '+JSON.stringify(pageScrolls));

  // 4. which groups start folded, and a saved choice wins
  localStorage.clear();_uiMode='standard';location.hash='#home';window.innerWidth=1280;item=null;
  renderNav();
  let h=box.innerHTML;
  const folded=id=>new RegExp('class="grp collapsed" data-grp="'+id+'"').test(h);
  ck(folded('INGEST'),'INGEST starts folded');
  for(const id of ['ORGANIZE','PROTECT','CHECK','RECOVER','SYSTEM'])ck(!folded(id),id+' starts open on a wide window');
  localStorage.setItem('navCollapsed',JSON.stringify({INGEST:false,CHECK:true}));
  renderNav();h=box.innerHTML;
  ck(!folded('INGEST'),'a saved open INGEST must stay open');
  ck(folded('CHECK'),'a saved folded CHECK must stay folded');
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestMenu_ListScrollClickAndDefaultFolds(t *testing.T) {
	runUIHarness(t, "menu_scroll_harness.js", menuScrollAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the menu scroll and fold logic was NOT executed here.")
}
