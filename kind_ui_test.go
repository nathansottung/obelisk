package main

import "testing"

// The kind that a destination probe suggests is dropped when the person picked a kind,
// or changed the path, while the probe was running.
const kindUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
let REPLY={kind:'FLASH',why:'it is a removable drive'},DELAY=0;
globalThis.__fetch=async(u,o)=>{
  if(DELAY)await new Promise(r=>setTimeout(r,DELAY));
  const out=u.startsWith('/api/destination-kind')?REPLY:{};
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)};
};
const wait=ms=>new Promise(r=>setTimeout(r,ms));
function fresh(path){_els.clear();__el('#d1').value=path;__el('#nvkind').value='';__el('#nvkind').dataset={};__el('#nvkindnote').textContent=''}
// positive control: nothing in the way, the kind is filled in
DELAY=0;fresh('C:\\stick');kindDetectSoon('d1');await wait(500);
ck(__el('#nvkind').value==='FLASH','positive control: kind not preselected: '+__el('#nvkind').value);
// the person picks a kind while the probe runs
DELAY=300;fresh('C:\\stick');kindDetectSoon('d1');await wait(450);
__el('#nvkind').value='TAPE';__el('#nvkind').dataset.touched='1';
await wait(400);
ck(__el('#nvkind').value==='TAPE','a kind the person picked meanwhile was overwritten: '+__el('#nvkind').value);
ck(!/Looks like/.test(__el('#nvkindnote').textContent),'the note still talks about the probe');
// the path changes while the probe runs
DELAY=300;fresh('C:\\stick');kindDetectSoon('d1');await wait(450);
__el('#d1').value='C:\\other';
await wait(400);
ck(__el('#nvkind').value==='','the answer for an old path was applied to a new one: '+__el('#nvkind').value);
console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
process.exit(__fail.length?1:0);
`

func TestUI_KindProbeAnswerIsDroppedWhenStale(t *testing.T) {
	runUIHarness(t, "kind_ui_harness.js", kindUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the kind probe in ui/index.html was NOT executed here.")
}
