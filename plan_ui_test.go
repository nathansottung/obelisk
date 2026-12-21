package main

import "testing"

// The Plan dialog opens at once, then fills in the drives and the encryption state.
// Encrypt is unticked and disabled only when encryption was never set up (no keystore
// path and no key on record). With a keystore away it stays ticked and enabled.
const planUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const drive=(o)=>({path:'X:\\',label:'TESTDRIVE',fs:'exFAT',size_bytes:500e9,free_bytes:412e9,target_bytes:400e9,removable:true,...o});
let KEYS={}, DRIVES=[], NOTE='', DRIVES_DELAY=0, KEYS_DELAY=0, KEYS_HANG=false, calls=[];
globalThis.__fetch=async(u,o)=>{
  calls.push(u);
  let out={};
  if(u.startsWith('/api/keys')){if(KEYS_HANG)return new Promise(()=>{});if(KEYS_DELAY)await new Promise(r=>setTimeout(r,KEYS_DELAY));out=KEYS;}
  else if(u.startsWith('/api/plan/drives')){if(DRIVES_DELAY)await new Promise(r=>setTimeout(r,DRIVES_DELAY));out={drives:DRIVES,note:NOTE};}
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)};
};
const settle=()=>new Promise(r=>setTimeout(r,60));
async function open(){
  _els.clear();
  const p=planDlg(1,'Family','');
  const early=__el('#dlg').innerHTML;
  await p;await _planLoad;await settle();
  return early;
}
// 1. the dialog is there before the drives are
DRIVES_DELAY=40;KEYS={status:{ok:true,stores:[{path:'a'},{path:'b'}]},keys:[{ref:'k'}]};DRIVES=[drive({})];
let early=await open();
ck(!/id="d_go"[^>]*disabled/.test(early),'Plan must be usable at once for tape, disc and custom size: '+early.slice(-300));
ck(early.includes('Looking for drives'),'the dialog should open at once with "Looking for drives…": '+early.slice(0,300));
ck(!early.includes('TESTDRIVE'),'the drives cannot be in the first paint');
ck(__el('#d1drives').innerHTML.includes('TESTDRIVE (X:) · 412 GB free'),'the drive list was not filled in: '+__el('#d1drives').innerHTML);
DRIVES_DELAY=0;
// 2. never set up: unticked, disabled, no link, no promise
KEYS={status:{ok:false,stores:[],reason:'Only 0 keystore path(s) registered; 2 required.'},keys:[]};
await open();
ck(__el('#d4').checked===false&&__el('#d4').disabled===true,'never set up: Encrypt must be unticked and disabled');
let why=__el('#d4why').innerHTML+__el('#d4why').textContent;
ck(why.includes('Encryption is not set up'),'never set up: should say "Encryption is not set up": '+why);
ck(!why.includes('href'),'never set up: no link to a place that cannot make the first key: '+why);
// 3. a keystore unplugged (normal use): still ticked and enabled, with the note
KEYS={status:{ok:false,stores:[{path:'a',reachable:true},{path:'b',reachable:false}],reason:'One or more keystores are missing'},keys:[{ref:'k'}]};
await open();
ck(__el('#d4').disabled!==true,'a keystore away: Encrypt must stay enabled');
ck(__el('#d4').checked!==false,'a keystore away: Encrypt must stay ticked');
why=__el('#d4why').innerHTML+__el('#d4why').textContent;
ck(why.includes('A keystore is not connected. You can plan now; connect it before you build.'),'a keystore away: wrong note: '+why);
// paths but no key yet, and a key but no paths, are set up enough to keep the default
KEYS={status:{ok:false,stores:[{path:'a'},{path:'b'}]},keys:[]};
await open();
ck(__el('#d4').disabled!==true&&__el('#d4').checked!==false,'keystore paths are registered: keep the default');
KEYS={status:{ok:false,stores:[]},keys:[{ref:'k'}]};
await open();
ck(__el('#d4').disabled!==true&&__el('#d4').checked!==false,'a key is on record: keep the default');
// 4. everything fine
KEYS={status:{ok:true,stores:[{path:'a'},{path:'b'}]},keys:[{ref:'k'}]};
await open();
ck(__el('#d4').disabled!==true&&__el('#d4').checked!==false,'keys ready: ticked and enabled');
ck(!(__el('#d4why').textContent||'').length,'keys ready: no note');
// 5. state cannot be read: as today, ticked
const f0=globalThis.__fetch;
globalThis.__fetch=async(u,o)=>{if(u.startsWith('/api/keys'))throw new Error('down');return f0(u,o)};
await open();
ck(__el('#d4').disabled!==true&&__el('#d4').checked!==false,'unreadable state: ticked as today');
globalThis.__fetch=f0;
// 5b. the key check never answers: after its time limit Encrypt stays ticked and the note says so
_planKeysMs=100;KEYS_HANG=true;
await open();
ck(__el('#d4').disabled!==true&&__el('#d4').checked!==false,'a silent key check: Encrypt stays ticked');
ck((__el('#d4why').textContent||'').includes('could not be read'),'a silent key check: the note must say the state could not be read: '+__el('#d4why').textContent);
KEYS_HANG=false;_planKeysMs=5000;
// 5c. a keystore problem that is not an unplugged keystore says its own reason
KEYS={status:{ok:false,stores:[{path:'a',reachable:true}],reason:'Only 1 keystore path(s) registered; 2 required.'},keys:[{ref:'k'}]};
await open();
why=__el('#d4why').innerHTML+__el('#d4why').textContent;
ck(why.includes('Only 1 keystore path(s) registered; 2 required.'),'the reason from the server is shown when no keystore is unplugged: '+why);
ck(!why.includes('is not connected'),'nothing is unplugged, so it must not say so: '+why);
ck(__el('#d4').disabled!==true&&__el('#d4').checked!==false,'still ticked and enabled');
// 5d. a container lists no drives and says why
NOTE='Obelisk runs in a container and cannot see plugged-in drives. Use Custom size.';DRIVES=[];
await open();
ck(__el('#d1hint').dataset.base===NOTE||(__el('#d1hint').textContent||'').includes('Use Custom size'),'the container note is shown: '+JSON.stringify(__el('#d1hint').dataset));
NOTE='';
// 6. start on "Choose…" unless exactly one removable drive; never the system drive or the source's drive
KEYS={status:{ok:true,stores:[{path:'a'}]},keys:[{ref:'k'}]};
DRIVES=[drive({}),drive({path:'Y:\\',label:'TWO'})];
await open();
ck(__el('#d1').value==='','two removable drives: start on Choose…, got '+__el('#d1').value);
DRIVES=[drive({})];
await open();
ck(__el('#d1').value==='drive:X:\\','one removable drive: preselect it, got '+__el('#d1').value);
DRIVES=[drive({system:true,removable:false,path:'C:\\',label:'Windows'})];
await open();
ck(__el('#d1').value==='','the system drive is never preselected');
ck(__el('#d1drives').innerHTML.includes('system drive'),'the system drive is labelled');
DRIVES=[drive({holds_source:true})];
await open();
ck(__el('#d1').value==='','a drive that holds the source is never preselected');
ck(__el('#d1drives').innerHTML.includes('holds your source files'),'the source drive is labelled');
// 7. a damaged keystore shows its own error; a missing one says it is not connected
KEYS={status:{ok:false,stores:[{path:'a',reachable:true},{path:'b',reachable:false,error:'keystore b is damaged: invalid JSON'}],reason:'One or more keystores are missing, unreadable or invalid'},keys:[{ref:'k'}]};
await open();
why=__el('#d4why').innerHTML;
ck(why.includes('keystore b is damaged: invalid JSON')&&!why.includes('is not connected'),'a damaged keystore must show its error, not "not connected": '+why);
KEYS={status:{ok:false,stores:[{path:'a',reachable:true},{path:'b',reachable:false,error:'keystore b is missing; reconnect it'}]},keys:[{ref:'k'}]};
await open();
ck(__el('#d4why').innerHTML.includes('A keystore is not connected.'),'a missing keystore is not connected');
// 8. a late key answer never changes a box the person has changed
KEYS={status:{ok:false,stores:[],reason:'x'},keys:[]};KEYS_DELAY=80;
_els.clear();
let pp=planDlg(1,'F','');
__el('#d4').checked=true;planEncChanged(); // the person ticks it while the check is running
await pp;await settle();
ck(__el('#d4').checked===true&&__el('#d4').disabled!==true,'a late "never set up" answer must not turn a box the person touched to plaintext');
KEYS={status:{ok:true,stores:[{path:'a'},{path:'b'}]},keys:[{ref:'k'}]};
_els.clear();
pp=planDlg(1,'F','');
__el('#d4').checked=false;planEncChanged(); // the person unticks it
await pp;await settle();
ck(__el('#d4').checked===false,'a late answer must not tick a box the person unticked');
KEYS_DELAY=0;
// 9. Plan clicked while the key check runs: disabled, "Checking keys…", and no plan if the dialog went away
KEYS={status:{ok:true,stores:[{path:'a'},{path:'b'}]},keys:[{ref:'k'}]};KEYS_DELAY=120;
let posts=[];
const f1=globalThis.__fetch;
globalThis.__fetch=async(u,o)=>{if(o&&o.method==='POST'&&u==='/api/plan')posts.push(u);return f1(u,o)};
_els.clear();
pp=planDlg(1,'F','');await new Promise(r=>setTimeout(r,10));
__el('#d1').value='LTO8';
const goP=dlgGo();await new Promise(r=>setTimeout(r,20));
ck(__el('#d_go').disabled===true&&(__el('#d_go').textContent||'').includes('Checking keys'),'while the key check runs after a click Plan is disabled and says so: '+__el('#d_go').textContent);
__el('#dlg').open=false; // cancelled meanwhile
await pp;await new Promise(r=>setTimeout(r,400)); // the stopped click never settles, by design
ck(posts.length===0,'a cancelled dialog must not create the plan: '+posts.length);
// cancelled and opened again while the old click still waits: the old click makes no plan
_els.clear();
pp=planDlg(1,'F','');await new Promise(r=>setTimeout(r,10));
__el('#d1').value='LTO8';
dlgGo();await new Promise(r=>setTimeout(r,20));
const pp2=planDlg(2,'G','');await new Promise(r=>setTimeout(r,10));
__el('#d1').value='LTO8';
await pp;await pp2;await new Promise(r=>setTimeout(r,400));
ck(posts.length===0,'a click in a cancelled dialog must not plan after the dialog is opened again: '+posts.length);
KEYS_DELAY=0;
console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
process.exit(__fail.length?1:0);
`

func TestUI_PlanDialogStatesAndDrives(t *testing.T) {
	runUIHarness(t, "plan_ui_harness.js", planUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the Plan dialog in ui/index.html was NOT executed here.")
}
