package main

// syspicker_ui_test.go — the Browse… buttons, run from the real ui/index.html script:
// the system dialog when the server offers it, the page's own list otherwise.

import "testing"

const sysPickUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
let __reply={},__seen=[];
globalThis.__fetch=async(u,o)=>{
  const method=(o&&o.method)||'GET';
  __seen.push(method+' '+u);
  const r=__reply[method+' '+u];
  if(r===undefined)return {status:200,ok:true,statusText:'OK',json:async()=>({path:'',dirs:[],roots:true})};
  return {status:r.status||200,ok:(r.status||200)<400,statusText:'x',json:async()=>r.body};
};
let listOpened=false;
__el('#pick').showModal=()=>{listOpened=true};
const reset=()=>{__seen=[];listOpened=false;globalThis.__toasts.length=0};
(async()=>{
  // 1. the server says no: the list opens
  reset();__reply={'GET /api/system-picker':{body:{available:false,reason:'container'}}};
  let got=null;await pickFolder('',p=>{got=p});
  ck(listOpened,'the list did not open when the system dialog is not available');
  ck(__seen.includes('GET /api/browse'),'the list did not ask the server for folders; saw '+__seen);
  ck(!__seen.some(s=>s.startsWith('POST')),'a dialog was requested although the server said it is unavailable');
  // 2. the availability check itself fails: the list opens
  reset();__reply={'GET /api/system-picker':{status:500,body:{error:'x'}}};
  await pickFolder('',()=>{});
  ck(listOpened,'the list did not open when the availability check failed');
  // 3. the server offers it and a folder is chosen: no list, the callback gets the path
  reset();__reply={'GET /api/system-picker':{body:{available:true}},'POST /api/system-picker/folder':{body:{status:'chosen',path:'D:\\\\Photos'}}};
  got=null;await pickFolder('',p=>{got=p});
  ck(got==='D:\\\\Photos','the chosen path did not reach the field: '+got);
  ck(!listOpened&&!__seen.includes('GET /api/browse'),'the list opened although the system dialog answered');
  // 4. cancelled: nothing is filled in, no list
  reset();__reply={'GET /api/system-picker':{body:{available:true}},'POST /api/system-picker/folder':{body:{status:'cancelled'}}};
  got=null;await pickFolder('',p=>{got=p});
  ck(got===null&&!listOpened,'a cancelled dialog filled the field or opened the list');
  // 5. the POST is refused (the rule changed between the two calls): the list opens
  reset();__reply={'GET /api/system-picker':{body:{available:true}},'POST /api/system-picker/folder':{status:403,body:{error:'no',status:'unavailable'}}};
  await pickFolder('',()=>{});
  ck(listOpened,'the list did not open after the server refused the dialog');
  // 6. a dialog is already open: say so, do not open a second thing
  reset();__reply={'GET /api/system-picker':{body:{available:true}},'POST /api/system-picker/folder':{status:409,body:{error:'open',status:'busy'}}};
  await pickFolder('',()=>{});
  ck(!listOpened,'the list opened over a dialog that is already open');
  ck(__toasts.some(t=>t.bad&&/already open/.test(t.text)),'no message said a window is already open');
  // 7. choosing a program uses the file dialog, and falls back the same way
  reset();__reply={'GET /api/system-picker':{body:{available:false}}};
  await pickBinary('',()=>{});
  ck(__seen.some(s=>s.indexOf('/api/browse?files=1')>=0),'the program list did not open when the system dialog is not available');
  reset();__reply={'GET /api/system-picker':{body:{available:true}},'POST /api/system-picker/file':{body:{status:'chosen',path:'C:\\\\bin\\\\par2.exe'}}};
  got=null;await pickBinary('',p=>{got=p});
  ck(got==='C:\\\\bin\\\\par2.exe','the chosen program did not reach the callback: '+got);
  console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
  process.exit(__fail.length?1:0);
})();
`

func TestUI_BrowseUsesTheSystemDialogOrFallsBackToTheList(t *testing.T) {
	runUIHarness(t, "syspicker_ui_harness.js", sysPickUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the Browse… fallback was NOT executed here.")
}
