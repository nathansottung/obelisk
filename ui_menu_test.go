//go:build !guionly

package main

// ui_menu_test.go — the left menu and the "how much to show" control.

import "testing"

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
