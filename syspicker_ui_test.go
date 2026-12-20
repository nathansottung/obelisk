package main

// syspicker_ui_test.go — the Browse… buttons, run from the real ui/index.html script:
// the system dialog when the server offers it, the page's own list otherwise.

import "testing"

const sysPickUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
let __reply={},__seen=[],__signal=null,__release=null,__made=[];
const __mk=document.createElement;
document.createElement=t=>{const e=__mk(t);e.shown=0;e.closed=0;e.showModal=()=>{e.shown++};e.close=()=>{e.closed++};__made.push(e);return e};
globalThis.__fetch=async(u,o)=>{
  const method=(o&&o.method)||'GET';
  __seen.push(method+' '+u);
  const r=__reply[method+' '+u];
  if(r&&r.hold){
    return new Promise((res,rej)=>{
      __signal=o.signal;
      o.signal.addEventListener('abort',()=>rej(Object.assign(new Error('aborted'),{name:'AbortError'})));
      __release=()=>res({status:200,ok:true,statusText:'OK',json:async()=>r.body});
    });
  }
  if(r===undefined)return {status:200,ok:true,statusText:'OK',json:async()=>({path:'',dirs:[],roots:true})};
  return {status:r.status||200,ok:(r.status||200)<400,statusText:'x',json:async()=>r.body};
};
let listOpened=false;
__el('#pick').showModal=()=>{listOpened=true};
const reset=()=>{__made=[];__signal=null;__release=null;__seen=[];listOpened=false;globalThis.__toasts.length=0};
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
  // 8. while the system dialog is open the page is blocked by a small modal with Cancel,
  //    which aborts the request and fills in nothing
  reset();__reply={'GET /api/system-picker':{body:{available:true}},'POST /api/system-picker/folder':{hold:true,body:{status:'chosen',path:'D:\\\\Late'}}};
  got=null;let p8=pickFolder('',x=>{got=x});await new Promise(r=>setTimeout(r,50));
  let wait=__made.find(e=>e.id==='syspickwait');
  ck(wait&&wait.shown===1&&/in the window that opened/.test(wait.innerHTML),'no modal told the person to choose in the window that opened; innerHTML: '+(wait&&wait.innerHTML));
  ck(wait&&/sysPickCancel/.test(wait.innerHTML),'the modal has no Cancel that calls sysPickCancel');
  ck(!__toasts.some(t=>/window opened/.test(t.text)),'the old toast is still shown');
  sysPickCancel();await p8;
  ck(__signal&&__signal.aborted,'Cancel did not abort the request');
  ck(wait.closed>=1,'the modal stayed open after Cancel');
  ck(got===null&&!listOpened,'Cancel filled the field or opened the list');
  // 9. the answer reaches only the form that asked: a page that changed meanwhile gets nothing
  for(const change of ['hash','dialog']){
    reset();__reply={'GET /api/system-picker':{body:{available:true}},'POST /api/system-picker/folder':{hold:true,body:{status:'chosen',path:'D:\\\\Late'}}};
    got=null;const oldHash=location.hash,oldQ=document.querySelector;
    let p9=pickFolder('',x=>{got=x});await new Promise(r=>setTimeout(r,50));
    if(change==='hash')location.hash='#other';else document.querySelector=sel=>sel==='#dlg'?{other:true}:oldQ(sel);
    __release();await p9;
    location.hash=oldHash;document.querySelector=oldQ;
    ck(got===null,'a path landed in a form that did not ask ('+change+' changed)');
    ck(__made.find(e=>e.id==='syspickwait').closed>=1,'the modal stayed open after the answer ('+change+')');
  }
  // the form that asked still gets its path
  reset();__reply={'GET /api/system-picker':{body:{available:true}},'POST /api/system-picker/folder':{hold:true,body:{status:'chosen',path:'D:\\\\Right'}}};
  got=null;let p10=pickFolder('',x=>{got=x});await new Promise(r=>setTimeout(r,50));__release();await p10;
  ck(got==='D:\\\\Right','the form that asked did not get its path: '+got);
  console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
  process.exit(__fail.length?1:0);
})();
`

func TestUI_BrowseUsesTheSystemDialogOrFallsBackToTheList(t *testing.T) {
	runUIHarness(t, "syspicker_ui_harness.js", sysPickUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the Browse… fallback was NOT executed here.")
}
