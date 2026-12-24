//go:build !guionly

package main

// drive_confirm_ui_test.go: the page's side of "drive not confirmed", run from the real
// ui/index.html script: the label on a marked copy, and the one question for a drive that
// cannot be identified.

import "testing"

const driveConfirmUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
(async()=>{
  // the label
  const ok={verify_ok:true,last_verified_at:'2026-12-23T10:00:00Z'};
  ck(!copyVerifyLabel(ok,{}).includes('drive not confirmed'),'an ordinary copy must not say drive not confirmed');
  ck(copyVerifyLabel({...ok,drive_unconfirmed:true},{}).includes('drive not confirmed'),'a marked copy must say drive not confirmed');
  ck(copyVerifyLabel({...ok,drive_unconfirmed:true},{}).includes('verified'),'a marked copy still shows it is verified: the label is added to it');
  ck(ccCopyLine({where:'Drive One',last_verified_at:'2026-12-23T10:00:00Z',drive_unconfirmed:true}).includes('drive not confirmed'),'the card check shows the mark');
  ck(!ccCopyLine({where:'Drive One',last_verified_at:'2026-12-23T10:00:00Z'}).includes('drive not confirmed'),'the card check shows no mark on an ordinary copy');

  // no line says a count of volumes where one of the copies may not be on a drive of its own
  const found=drive=>searchCopies({verified_copies:2,copies:[{volume_label:'A',verify_ok:true},{volume_label:'B',verify_ok:true,drive_unconfirmed:drive}]});
  ck(found(false).includes('verified on 2 volumes'),'two checked copies on two checked drives say so: '+found(false));
  ck(!found(true).includes('on 2 volumes'),'a marked copy must not be claimed as a second volume: '+found(true));
  ck(found(true).includes('2 verified copies'),'a marked copy still counts as a copy: '+found(true));

  // the question: asked once, then the request goes again with confirm_drive
  const refusal=()=>{const e=new Error('x');e.body={code:'drive_unconfirmed',what:'Obelisk can\'t tell which drive Drive One is.',why:'It reports no serial number.',todo:'Go on only if you are sure.'};return e};
  let asked=0,sent=[];
  driveOffer=async()=>{asked++;return true};
  let body={dest_dir:'E:\\x',volume_id:1};
  let r=await driveRetry(body,async b=>{sent.push(b.confirm_drive===true);if(!b.confirm_drive)throw refusal();return {ok:1}});
  ck(asked===1,'the person is asked once; asked '+asked);
  ck(JSON.stringify(sent)==='[false,true]','the request is sent again with confirm_drive; sent '+JSON.stringify(sent));
  ck(r&&r.ok===1,'the answer to the second send is returned');
  // a second send in the same run does not ask again
  await driveRetry(body,async b=>{if(!b.confirm_drive)throw refusal();return {ok:1}});
  ck(asked===1,'a resend in the same run must not ask again; asked '+asked);
  // cancel
  asked=0;driveOffer=async()=>{asked++;return false};
  sent=[];r=await driveRetry({a:1},async b=>{sent.push(1);throw refusal()});
  ck(r===false&&sent.length===1,'cancelling sends nothing more and returns false; got '+r+' after '+sent.length+' sends');
  // another refusal is not swallowed
  let thrown=null;
  try{await driveRetry({a:1},async()=>{const e=new Error('boom');e.body={code:'wrong_drive'};throw e})}catch(e){thrown=e}
  ck(thrown&&thrown.body.code==='wrong_drive','a refusal for the wrong drive reaches the person unchanged');
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestDriveConfirmUI_AsksOnceAndLabelsTheCopy(t *testing.T) {
	runUIHarness(t, "drive_confirm_ui_harness.js", driveConfirmUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the drive question and the drive-not-confirmed label in ui/index.html were NOT executed here.")
}

// The real write-over and re-write paths of the page: the drive question comes from the
// prepare step, and the confirmed request carries confirm_drive into the typed-word step.
const driveOverwriteUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const sent=[];let executed=0;
globalThis.__fetch=async(u,o)=>{
  const method=(o&&o.method)||'GET',body=o&&o.body?JSON.parse(o.body):{};
  const reply=(status,out)=>({status,ok:status<300,statusText:'',json:async()=>out,text:async()=>JSON.stringify(out)});
  if(u==='/api/destructive/prepare'){
    sent.push(body);
    if(!body.params.confirm_drive)return reply(409,{ok:false,code:'drive_unconfirmed',error:'x',what:'Obelisk can\'t tell if this folder is on Drive One.',why:'w',todo:'t'});
    return reply(200,{title:'Overwrite',word:'Overwrite',token:'tok',targets:[{kind:'file',path:'f'}]});
  }
  if(u==='/api/destructive/execute'){executed++;return reply(200,{job_id:1})}
  if(u==='/api/chunks/7')return reply(200,{copies:[{volume_id:3,path:'E:/x/PKG'}]});
  if(u==='/api/destinations/check')return reply(200,{status:'pass'});
  return reply(200,{});
};
// Each dialog keeps its buttons, so the test can press them.
for(const sel of ['#dwriteover','#ddrive','#ddestructive']){
  const d=__el(sel),kids=new Map();
  d.querySelector=s=>{if(!kids.has(s))kids.set(s,makeEl());return kids.get(s)};
}
const press=async(dialog,button)=>{
  for(let i=0;i<200;i++){const b=__el(dialog).querySelector(button);
    if(b.onclick){const f=b.onclick;b.onclick=null;f();return true}
    await new Promise(r=>setTimeout(r,5))}
  __fail.push('no button '+button+' in '+dialog);return false};
const answer=async()=>{
  await press('#ddrive','#dddgo');
  __el('#ddestructive').querySelector('#ddword').value='Overwrite';
  await press('#ddestructive','#ddok');
  await new Promise(r=>setTimeout(r,20));
};
(async()=>{
  for(const [name,start] of [
    ['write over',async()=>{writeOverOffer({state:'other',message:'m',files:[]},7,'write-over',{dest_dir:'E:/x',volume_id:3});await press('#dwriteover','#dwoover')}],
    ['re-write',async()=>{doRewriteCopy(7,3,'Drive One')}],
  ]){
    sent.length=0;executed=0;
    await start();await answer();
    ck(sent.length===2,name+': the question is answered and the request sent again; prepares '+sent.length);
    ck(sent[0]&&!sent[0].params.confirm_drive,name+': the first request does not confirm by itself');
    ck(sent[1]&&sent[1].params.confirm_drive===true,name+': the second request says confirm_drive');
    ck(__el('#ddrive').innerHTML.includes('Drive One'),name+': the question names the drive');
    ck(executed===1,name+': the overwrite runs once after the typed word; ran '+executed);
  }
  const title=driveMark({drive_unconfirmed:true});
  ck(title.includes('not as offsite or a second kind of media'),'the tooltip says what the copy does not count for: '+title);
  ck(title.includes('reads this copy\'s ID'),'the tooltip says what clears the mark: '+title);
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestDriveConfirmUI_WriteOverAndRewriteAsk(t *testing.T) {
	runUIHarness(t, "drive_overwrite_ui_harness.js", driveOverwriteUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the drive question of write-over and re-write in ui/index.html was NOT executed here.")
}
