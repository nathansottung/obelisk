package main

// ui_handlers_test.go — the legacy UI never puts data into inline JavaScript.

import (
	"regexp"
	"testing"
)

// No inline event handler in ui/index.html interpolates escaped data: esc()
// makes text safe for HTML, not for a JavaScript string inside an attribute
// (the browser decodes the attribute first, and esc leaves ' alone), so a name
// holding a quote could run code. Data travels in data-args instead.
func TestUI_NoInlineHandlerInterpolatesData(t *testing.T) {
	script := uiScript(t)
	bad := regexp.MustCompile(`on[a-z]+="[^"]*\$\{esc\(|on[a-z]+='[^']*\$\{esc\(`).FindAllString(script, -1)
	if len(bad) > 0 {
		t.Fatalf("%d inline handler(s) still interpolate esc() into JavaScript, e.g. %q", len(bad), bad[0])
	}
}

const uiDispatchAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
let got=null;
globalThis.__probe=(...a)=>{got=a};
UI_CALLS.add('__probe');
const hostile="x');alert(1);('\"<b>&";
const fakeEl=(attrs,tag)=>{const e={tagName:tag||'BUTTON',getAttribute:k=>attrs[k]===undefined?null:attrs[k]};e.closest=()=>e;return e};
// The attribute value the browser hands back is the JSON itself.
const decoded=s=>s.replace(/&quot;/g,'"').replace(/&#39;/g,"'").replace(/&lt;/g,'<').replace(/&gt;/g,'>').replace(/&amp;/g,'&');
const attr=callArgs(hostile,7,'');
ck(!/"/.test(attr),'callArgs output can end its attribute: '+attr);
_uiDispatch('data-call',{target:fakeEl({'data-call':'__probe','data-args':decoded(attr)})});
ck(JSON.stringify(got)===JSON.stringify([hostile,7,'']),'the call did not receive its arguments exactly: '+JSON.stringify(got));
// Only listed functions are called.
let evil=false;globalThis.__notListed=()=>{evil=true};
_uiDispatch('data-call',{target:fakeEl({'data-call':'__notListed','data-args':'[]'})});
ck(!evil,'a function not in UI_CALLS was called');
// A link's navigation is cancelled.
let prevented=false;
_uiDispatch('data-call',{target:fakeEl({'data-call':'__probe','data-args':'[1]'},'A'),preventDefault:()=>{prevented=true}});
ck(prevented,'a data-call link still navigates');
console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
process.exit(__fail.length?1:0);
`

// TestUI_DelegatedHandlersPassDataExactly runs the page's dispatcher: hostile
// text reaches the function as plain data, and only listed functions run.
func TestUI_DelegatedHandlersPassDataExactly(t *testing.T) {
	runUIHarness(t, "ui_dispatch_harness.js", uiDispatchAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so ui/index.html's delegated handlers were NOT executed here.")
}

const uiEscAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
ck(esc("it's")==='it&#39;s','esc left an apostrophe: '+esc("it's"));
ck(esc('<a href="x">&\'</a>')==='&lt;a href=&quot;x&quot;&gt;&amp;&#39;&lt;/a&gt;','esc of mixed text: '+esc('<a href="x">&\'</a>'));
ck(esc(null)==='' && esc(7)==='7','esc of empty and numbers');
console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
process.exit(__fail.length?1:0);
`

// TestUI_EscEscapesTheApostrophe: text placed in single-quoted HTML attributes
// stays inside them.
func TestUI_EscEscapesTheApostrophe(t *testing.T) {
	runUIHarness(t, "ui_esc_harness.js", uiEscAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so esc() in ui/index.html was NOT executed here.")
}

const uiQueueAndSheetAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{});
let __body={};
globalThis.__fetch=async(u,o)=>({status:200,ok:true,statusText:'OK',json:async()=>__body});
(async()=>{
  // The queue-created toast is plain text: a name with an apostrophe shows as typed.
  let go=null;const realDlg=dlg;dlg=(h,fn)=>{go=fn};
  __body=[];await burnQueueDlg();dlg=realDlg;
  __el('#d1').value='1';__el('#d2').value='BD-R25';__el('#d3').value="Bob's \"set\" <b>";
  __body={name:"Bob's \"set\" <b>",discs:[1,2]};
  __toasts.length=0;
  try{await go()}catch(e){__fail.push("go threw: "+e.message+" go="+typeof go)}
  ck(__toasts.some(t=>t.text==='Queue “Bob\'s "set" <b>” created — 2 disc(s)'),'queue toast text: '+JSON.stringify(__toasts));
  // A sheet with a missing line and the right reference shows the server's notes.
  __el('#kstext').value='x';__el('#ksref').value='K-1';
  __body={ok:false,lines:2,bad_lines:[],key_ref:'K-1',fingerprint_matches:false,fingerprint:'ab',notes:['the sheet says 48 characters but the lines hold 40 — a line is missing or cut short']};
  await keySheetCheck();
  let h=__el('#ksout').innerHTML;
  ck(h.includes('a line is missing or cut short')&&!h.includes('does NOT match'),'notes not shown for a missing line: '+h);
  // A plain fingerprint mismatch (no notes) keeps its own message.
  __body={ok:false,lines:3,bad_lines:[],key_ref:'K-1',fingerprint_matches:false,fingerprint:'ab',notes:[]};
  await keySheetCheck();
  h=__el('#ksout').innerHTML;
  ck(h.includes('does NOT match'),'mismatch message lost: '+h);
  console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
  process.exit(__fail.length?1:0);
})();
`

// TestUI_QueueToastAndKeySheetNotes: the queue-created toast is not double-escaped,
// and a key sheet that is not whole shows why.
func TestUI_QueueToastAndKeySheetNotes(t *testing.T) {
	runUIHarness(t, "ui_queue_sheet_harness.js", uiQueueAndSheetAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the queue toast and key sheet messages were NOT executed here.")
}
