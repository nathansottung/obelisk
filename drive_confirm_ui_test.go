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
  ck(copyVerifyLabel({...ok,drive_unconfirmed:true},{}).includes('verified'),'a marked copy still shows it is verified: credit counts as before');
  ck(ccCopyLine({where:'Drive One',last_verified_at:'2026-12-23T10:00:00Z',drive_unconfirmed:true}).includes('drive not confirmed'),'the card check shows the mark');
  ck(!ccCopyLine({where:'Drive One',last_verified_at:'2026-12-23T10:00:00Z'}).includes('drive not confirmed'),'the card check shows no mark on an ordinary copy');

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
