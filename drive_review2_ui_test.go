//go:build !guionly

package main

// drive_review2_ui_test.go: the Adopt windows ask about a drive and go on, and Detect
// drive identity asks before it replaces a drive, run from the real ui/index.html script.

import "testing"

const driveAdoptUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const tick=()=>new Promise(r=>setTimeout(r,30));
const sent=[];
let identify=()=>({status:200,body:{recorded:true,message:'Recorded'}});
globalThis.__fetch=async(u,o)=>{
  const method=(o&&o.method)||'GET',body=o&&o.body?JSON.parse(o.body):{};
  const reply=(status,out)=>({status,ok:status<300,statusText:'',json:async()=>out,text:async()=>JSON.stringify(out)});
  if(method==='POST')sent.push({u,body});
  if(u==='/api/volumes'&&method==='GET')return reply(200,[]);
  if(u==='/api/volumes')return reply(200,{volume:{id:7}});
  if(u==='/api/volumes/3')return reply(200,{volume:{id:3,label:'Old A',kind:'HDD'},chunks:[]});
  if(u==='/api/locations')return reply(200,[]);
  if(u==='/api/collections')return reply(200,[{id:1,name:'A'}]);
  if(u==='/api/collections/1/adopt-folder'||u==='/api/collections/1/adopt-folder/check'||u==='/api/adopt'){
    if(!body.confirm_drive)return reply(409,{code:'drive_unconfirmed',error:'x',what:'Obelisk can\'t tell.',why:'w',todo:'t'});
    return reply(200,{job_id:1})}
  if(u==='/api/volumes/3/identify'){const r=identify(body);return reply(r.status,r.body)}
  return reply(200,{});
};
let asked=0;driveOffer=async()=>{asked++;return true};
const posts=u=>sent.filter(x=>x.u===u);
(async()=>{
  await adoptFolderDlg(1,'A');
  __el('#afpath').value='C:/old';__el('#afvol').value='new';__el('#afkind').value='HDD';__el('#afvlabel').value='One';
  go();await tick();await tick();
  ck(posts('/api/volumes')[0]&&posts('/api/volumes')[0].body.mount_path==='C:/old','the new drive is registered without its folder: '+JSON.stringify(posts('/api/volumes')));
  let p=posts('/api/collections/1/adopt-folder');
  ck(asked===1&&p.length===1&&p[0].body.confirm_drive===true,'adopt a drive: asked '+asked+', sent '+JSON.stringify(p));

  // a no in the Adopt drive window makes no volume
  asked=0;sent.length=0;driveOffer=async()=>{asked++;return false};
  await adoptFolderDlg(1,'A');
  __el('#afpath').value='C:/old';__el('#afvol').value='new';__el('#afkind').value='HDD';__el('#afvlabel').value='One';
  go();await tick();await tick();
  ck(asked===1&&posts('/api/volumes').length===0&&posts('/api/collections/1/adopt-folder').length===0,'a no left something behind: '+JSON.stringify(sent));
  driveOffer=async()=>{asked++;return true};

  asked=0;sent.length=0;
  await adoptDlg(1);
  __el('#d1').value='C:/media';__el('#d0').value='1';__el('#vol').value='7';
  go();await tick();await tick();
  p=posts('/api/adopt');
  ck(asked===1&&p.length===2&&p[1].body.confirm_drive===true,'adopt media: asked '+asked+', sent '+JSON.stringify(p));

  // Detect: the question names both drives, and only a yes replaces
  sent.length=0;let questions=[];
  globalThis.confirm=t=>{questions.push(t);return true};
  __el('#main');
  identify=b=>b.replace_drive?{status:200,body:{recorded:true,message:'Recorded drive'}}:{status:409,body:{code:'drive_replace',error:'x',what:'Old A is recorded as another drive.',why:'Recorded: serial SER-W. This folder is on: serial SER-A.',todo:'t'}};
  identifyDlg(3);__el('#d1').value='E:/';go();await tick();await tick();
  p=posts('/api/volumes/3/identify');
  ck(questions.length===1&&questions[0].includes('SER-W')&&questions[0].includes('SER-A'),'detect: the question: '+questions);
  ck(p.length===2&&p[1].body.replace_drive===true,'detect: sent '+JSON.stringify(p));
  sent.length=0;globalThis.confirm=()=>false;
  identifyDlg(3);__el('#d1').value='E:/';go();await tick();await tick();
  ck(posts('/api/volumes/3/identify').length===1,'detect: a no must send nothing more');

  ck(driveMark({drive_unconfirmed:true,segments:[{index:1}]}).includes('spanned set keeps this label'),'a spanned set does not say the label stays');
  ck(verifiedCopies({verified_places:1,copies:[{volume_id:1,verify_ok:true},{volume_id:2,verify_ok:true}]})===1,'the page counts two volumes of one drive twice');
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})().catch(e=>{console.error('FAIL '+((e&&e.stack)||e));process.exit(1)});
`

func TestDriveConfirmUI_AdoptAsksAndDetectReplaces(t *testing.T) {
	runUIHarness(t, "drive_adopt_ui_harness.js", driveAdoptUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the adopt windows and Detect drive identity in ui/index.html were NOT executed here.")
}
