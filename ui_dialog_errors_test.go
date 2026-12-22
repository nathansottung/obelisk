package main

// ui_dialog_errors_test.go — what a window does when a box it needs is empty, where its
// errors show, the Browse… buttons, the unreachable-server message and the sign-in command.
// It runs the real ui/index.html script under node, like syspicker_ui_test.go.

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

const dialogErrorsAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const tick=(ms)=>new Promise(r=>setTimeout(r,ms||30));
let __calls=[];
let __over={};
const J=b=>({status:200,ok:true,statusText:'OK',json:async()=>b});
globalThis.__fetch=async(u,o)=>{
  const method=(o&&o.method)||'GET';__calls.push(method+' '+u);
  if(__over[method+' '+u])return __over[method+' '+u](o);
  let body={};
  if(u==='/api/volumes'||u==='/api/chunks'||u==='/api/events'||u==='/api/locations')body=[];
  else if(u==='/api/collections')body=[{id:1,name:'Archive'}];
  else if(u==='/api/collections/1/folders')body=[];
  else if(u==='/api/events/1')body={event:{name:'n'}};
  else if(u==='/api/plans/1')body={plan:{name:'p'}};
  else if(u==='/api/templates')body={templates:[]};
  else if(u.startsWith('/api/chunks/'))body={id:1,name:'P',segments:[{index:1,status:'PENDING'}]};
  return J(body);
};
const baseFetch=globalThis.__fetch;
const dlgEl=__el('#dlg');let closed=0;dlgEl.close=()=>{closed++};
const errEl=__el('#dlgerr');
// The window's error line holds a warning built as HTML. Reading textContent gives the plain
// text of that markup; writing '' clears it. __starts checks the message leads with the text.
{let held='';Object.defineProperty(errEl,'textContent',{get(){return errEl.innerHTML?__plain({innerHTML:errEl.innerHTML}):held},set(v){held=String(v);errEl.innerHTML=''},configurable:true})}
const __starts=(t,x)=>{t=t.toLowerCase();x=x.toLowerCase();return t===x||t.startsWith(x+' ')||t.startsWith(x+'.')};
// the page itself must insert the alert line: record what it puts before the buttons
let inserted='';
dlgEl.querySelector=sel=>({insertAdjacentHTML:(w,h)=>{if(sel==='.dlgfoot')inserted+=h},prepend(){},children:[],remove(){}});
const focused=[];
const hook=id=>{const e=__el('#'+id);e.focus=()=>focused.push(id)};
const cases=[
 ['verifyCampaignDlg()','d1',/drive or folder/],
 ['bagExportDlg(1,"A")','d1',/folder/],
 ['scanDlg(1,"A")','d1',/folder is chosen to scan/],
 ['bagPackageDlg(1,"A")','d1',/folder/],
 ['writeDlg(1,"P",0)','d1',/drive or folder/],
 ['spanWriteDlg(1,"P")','d1',/folder/],
 ['restoreDlg(1,"P")','d2',/folder is chosen to restore into/],
 ['healthDlg(1)','d1',/mounted/],
 ['identifyDlg(1)','d1',/mounted/],
 ['readMediumDlg(1,"P")','d1',/mounted/],
 ['adoptDlg()','d1',/drive or folder/],
 ['recoveryKitDlg()','d1',/folder/],
 ['unsealDlg(1,"V")','d1',/reason/],
 ['newVolumeDlg()','d1',/label/],
 ['newEventDlg()','ne_name',/name/],
 ['editEventDlg(1)','ee_name',/name/],
 ['inferDlg()','if_root',/folder/],
 ['quarantineDlg()','q_path',/file or folder/],
 ['appBackupDlg()','abdest',/folder/],
 ['portableCatalogDlg()','pcdest',/folder/],
 ['appRestoreDlg()','arpath',/backup file/],
 ['locationDlg()','lname',/name/],
 ['profileDlg()','pf_name',/name/],
 ['addColl()','acname',/name/],
 ['adoptFolderDlg(1,"A")','afpath',/folder/],
 ['importDlg()','imp_file',/export file/],
 ['editPlanDlg(1)','ep_name',/name/],
 ['newPlanDlg()','np_name',/name/],
 ['execPlanDlg(1)','ex_mount',/copy from/],
 ['backupChangesDlg(1,"A")','bcvol',/volume/],
 ['driveKeyDlg()','dkconfirm',/confirm/],
];
(async()=>{
  __el('#newname').value='';
  for(const [open,id,re] of cases){
    closed=0;errEl.textContent='';focused.length=0;globalThis.__toasts.length=0;hook(id);__el('#'+id).value='';__el('#'+id).checked=false;
    inserted='';
    try{await eval(open)}catch(e){__fail.push(open+' threw '+e.message);continue}
    await tick();
    ck(inserted.includes('role="alert"')&&inserted.includes('id="dlgerr"'),open+': the page did not put an alert line in the window: '+inserted);
    if(open==='newVolumeDlg()')__el('#d0').value='';
    if(open==='backupChangesDlg(1,"A")')__el('#bcvol').value='';
    go();await tick();
    ck(closed===0,open+': the window closed on an empty box');
    ck(re.test(errEl.textContent),open+': the message does not name what to fill in: "'+errEl.textContent+'"');
    ck(focused.includes(id),open+': focus did not go to #'+id);
    ck(!globalThis.__toasts.some(t=>t.bad),open+': an error toast was shown as well');
  }
  // the drive key file: set, with the confirmation ticked but no file
  __el('#dkconfirm').checked=true;__el('#dkact').value='set';__el('#dkfile').value='';focused.length=0;hook('dkfile');
  driveKeyDlg();__el('#dkconfirm').checked=true;__el('#dkact').value='set';__el('#dkfile').value='';go();await tick();
  ck(/key file/.test(errEl.textContent)&&focused.includes('dkfile'),'drive key file: "'+errEl.textContent+'" '+focused);

  // mirror rows: none, blank folder, no volume — each stops the mirror and names the row
  const row=(dest,vol,id)=>({querySelector:s=>s==='.mdest'?{value:dest,id:'mt_dest'+id}:{value:vol,id:'mt_vol'+id}});
  const rowsCase=async(rows,re,label)=>{
    closed=0;errEl.textContent='';__calls=[];
    window._mvols=[{id:5,label:'V'}];
    await mirrorDlg(1,'A');
    const q=document.querySelectorAll;document.querySelectorAll=s=>s==='.mtarget'?rows:[];
    go();await tick();document.querySelectorAll=q;
    ck(re.test(errEl.textContent),label+': "'+errEl.textContent+'"');
    ck(closed===0&&!__calls.includes('POST /api/mirror'),label+': the mirror went on');
  };
  __over['GET /api/volumes']=()=>J([{volume:{id:5,label:'V'}}]);
  await rowsCase([],/No mirror target/,'no rows');
  await rowsCase([row('C:/a','5',1),row('','5',2)],/every row/,'a blank row among good ones');
  await rowsCase([row('C:/a','',1)],/Choose a volume/,'no volume');
  delete __over['GET /api/volumes'];

  // Back up changes: the new volume's name is named too
  __el('#bcvol').value='__new';__el('#bcnewlabel').value='';focused.length=0;hook('bcnewlabel');
  await backupChangesDlg(1,'A');__el('#bcvol').value='__new';__el('#bcnewlabel').value='';go();await tick();
  ck(/new volume has no name/.test(errEl.textContent)&&focused.includes('bcnewlabel'),'new volume name: "'+errEl.textContent+'"');

  // errors clear on a new try and on close
  let n=0;
  dlg('<h1>x</h1>',async()=>{n++;if(n===1)throw new Error('first');});
  closed=0;go();await tick();
  ck(__starts(errEl.textContent,'first'),'a thrown error is shown in the window: '+errEl.textContent);
  go();await tick();
  ck(errEl.innerHTML==='','a new try did not clear the last error');
  ck(closed===1,'the window did not close after a good try');
  dlg('<h1>x</h1>',async()=>{throw new Error('again')});go();await tick();
  ck(__starts(errEl.textContent,'again'),'second error not shown');
  dlgEl.onclose();
  ck(errEl.innerHTML==='','closing the window did not clear the error');

  // H1: a late answer from an earlier window does not close, or write into, a later one
  let release;const slow=new Promise(r=>{release=r});
  dlg('<h1>A</h1>',async()=>{await slow;});
  closed=0;const goA=dlgGo;goA();
  dlg('<h1>B</h1>',async()=>{});
  release();await tick();
  ck(closed===0,'a late success closed another window');
  let rel2;const slow2=new Promise(r=>{rel2=r});
  dlg('<h1>A2</h1>',async()=>{await slow2;throw new Error('late failure')});
  const goA2=dlgGo;goA2();errEl.textContent='';globalThis.__toasts.length=0;
  dlg('<h1>B2</h1>',async()=>{});
  rel2();await tick();
  ck(errEl.innerHTML==='','a late error was written into another window: '+errEl.textContent);
  ck(globalThis.__toasts.some(t=>t.bad&&__starts(t.text,'late failure')),'a late error from a closed window was lost');
  // "Records restored": the window onGo opens is not closed by the one that opened it
  closed=0;
  dlg('<h1>first</h1>',async()=>{dlg('<h1>Records restored</h1>',async()=>{})});
  go();await tick();
  ck(closed===0,'the window opened by onGo was closed at once');
  // two clicks send one request
  let sent=0,rel3;const slow3=new Promise(r=>{rel3=r});
  dlg('<h1>x</h1>',async()=>{sent++;await slow3});
  go();go();rel3();await tick();
  ck(sent===1,'two clicks sent '+sent+' requests');

  // a success does not remove an unrelated warning
  const old={removed:false,remove(){this.removed=true}};
  __el('#toast').querySelectorAll=()=>[old];
  toast('Saved');
  ck(!old.removed,'a success removed another message');

  // an unreachable server: say only what was checked
  const lampSpan={textContent:'tar · gpg · par2 · keys ready'};
  const lampEl=__el('#lamp');lampEl.querySelector=()=>lampSpan;lampEl.className='lamp ok';
  globalThis.location.hostname='127.0.0.1';
  globalThis.__fetch=async()=>{throw new TypeError('Failed to fetch')};
  let msg='';try{await api('GET','/api/x')}catch(e){msg=e.message}
  ck(/This page cannot reach Obelisk\. If it has stopped, start it the way you did before\./.test(msg)&&!/network/.test(msg)&&!/Failed to fetch/.test(msg),'loopback message: '+msg);
  ck(lampEl.className==='lamp bad'&&!/ready/.test(lampSpan.textContent),'the lamp still says ready: '+lampEl.className+' '+lampSpan.textContent);
  msg='';try{await api('POST','/api/x',{})}catch(e){msg=e.message}
  ck(/heck whether it went through before you try again/.test(msg)&&!/Jobs/.test(msg),'a change that starts no job names Jobs: '+msg);
  msg='';try{await api('POST','/api/chunks/1/build',{})}catch(e){msg=e.message}
  ck(/heck Jobs before you try again/.test(msg),'a request that starts a job does not point at Jobs: '+msg);
  globalThis.location.hostname='nas.local';
  msg='';try{await api('GET','/api/x')}catch(e){msg=e.message}
  ck(/network/.test(msg)&&!/\.\\|\.exe|\.\//.test(msg),'remote message: '+msg);
  globalThis.location.hostname='127.0.0.1';
  lampEl.className='lamp ok';lampSpan.textContent='tar · gpg · par2 · keys ready';
  // a probe that answers: not a stop. A proxy's 502 is not an answer from Obelisk.
  globalThis.__fetch=async(u)=>{if(u==='/')return {status:200,ok:true};throw new TypeError('Failed to fetch')};
  msg='';try{await api('GET','/api/x')}catch(e){msg=e.message}
  ck(msg==='That request did not get through. Try again.','one failed request: '+msg);
  ck(lampEl.className==='lamp ok','the lamp changed although the server answers');
  msg='';try{await api('PUT','/api/x',{})}catch(e){msg=e.message}
  ck(/No answer came back/.test(msg)&&!/Try again\./.test(msg),'a change that got no answer: '+msg);
  globalThis.__fetch=async(u)=>{if(u==='/')return {status:502,ok:false};throw new TypeError('Failed to fetch')};
  msg='';try{await api('GET','/api/x')}catch(e){msg=e.message}
  ck(/cannot reach Obelisk/.test(msg),'a proxy 502 was taken as an answer: '+msg);
  globalThis.__fetch=async()=>{throw Object.assign(new Error('aborted'),{name:'AbortError'})};
  msg='';try{await api('GET','/api/x')}catch(e){msg=e.name}
  ck(msg==='AbortError','a cancelled request was turned into something else: '+msg);
  globalThis.__fetch=async()=>{throw new TypeError('Failed to fetch')};
  lampEl.className='lamp ok';lampSpan.textContent='tar · gpg · par2 · keys ready';
  _lampBusy=false;await lamp();
  ck(lampEl.className==='lamp bad'&&!/ready/.test(lampSpan.textContent),'the lamp poll still says ready after a stop');

  // the sign-in command is built from what the server says
  const sd=__el('#dsignin');
  showOwnerSignIn({program:'obelisk-windows-amd64.exe',windows:true});
  ck(sd.innerHTML.includes('.\\obelisk-windows-amd64.exe -signin'),'Windows command: '+sd.innerHTML);
  showOwnerSignIn({program:'obelisk-linux-amd64',windows:false});
  ck(sd.innerHTML.includes('./obelisk-linux-amd64 -signin')&&!sd.innerHTML.includes('.exe'),'Unix command: '+sd.innerHTML);
  showOwnerSignIn({program:"a'; calc; '.exe",windows:true});
  ck(sd.innerHTML.includes("&amp; &#39;.\\a&#39;&#39;; calc; &#39;&#39;.exe&#39;")&&sd.innerHTML.includes('PowerShell'),'PowerShell quoting: '+sd.innerHTML);
  showOwnerSignIn({program:"a'; calc; '.exe",windows:false});
  ck(sd.innerHTML.includes("&#39;./a&#39;\\&#39;&#39;; calc; &#39;\\&#39;&#39;.exe&#39;"),'shell quoting: '+sd.innerHTML);
  showOwnerSignIn({program:'C:\\evil\\x.exe',windows:true});
  ck(!sd.innerHTML.includes('evil'),'a folder path reached the command: '+sd.innerHTML);

  // a Browse… button on every path box
  globalThis.__fetch=baseFetch;
  const withBrowse=[
   ['restoreDlg(1,"P")','d1'],['spanWriteDlg(1,"P")','d1'],['verifyMirrorDlg(1,"V")','d1'],['finalizeDlg(1,"V")','fz_mount'],
   ['healthDlg(1)','d1'],['identifyDlg(1)','d1'],['readMediumDlg(1,"P")','d1'],['newVolumeDlg()','d5']];
  for(const [open,id] of withBrowse){
    dlgEl.innerHTML='';
    try{await eval(open)}catch(e){__fail.push(open+' threw '+e.message)}
    await tick();
    ck(dlgEl.innerHTML.includes("pickFolder((($('#"+id+"')"),open+': no Browse… button for #'+id);
  }
  dlgEl.innerHTML='';driveKeyDlg();
  ck(dlgEl.innerHTML.includes("pickFile((($('#dkfile')")&&dlgEl.innerHTML.includes('Choose the key file'),'no Browse… button for the drive key file');
  {const made=[];const mk=document.createElement;document.createElement=t=>{const e=mk(t);made.push(e);return e};
   window._mvols=[{id:1,label:'V'}];window._mtN=0;addMirrorTarget();addMirrorTarget();document.createElement=mk;
   ck(made.length===2&&made.every((e,i)=>e.innerHTML.includes("pickFolder((($('#mt_dest"+(i+1)+"')")),'each mirror row needs its own Browse… button: '+made.map(e=>e.innerHTML.slice(0,80)))}

  // Restore from an app backup asks for the system window first
  globalThis.__fetch=async(u,o)=>{
    if(u==='/api/system-picker')return J({available:true});
    if(u==='/api/system-picker/file')return J({status:'chosen',path:'C:/b/x.tar'});
    return J({path:'',dirs:[],roots:true})};
  let got=null,listOpened=false;__el('#pickf').showModal=()=>{listOpened=true};
  await pickFile('',p=>{got=p},'.tar');
  ck(got==='C:/b/x.tar'&&!listOpened,'pickFile did not use the system window first: '+got+' '+listOpened);

  // Custom size: the box shows only for Custom, and an empty one is named
  globalThis.__fetch=async(u)=>J(u==='/api/volumes'?[]:{});
  dlgEl.innerHTML='';closed=0;errEl.textContent='';
  await planDlg(1,'A');
  ck(dlgEl.innerHTML.includes('id="d2row" style="display:none"'),'the custom size box shows before Custom is chosen');
  __el('#d1').value='CUSTOM';__el('#d2').value='';planDriveHint();
  ck(__el('#d2row').style.display==='','the custom size box stays hidden for Custom');
  go();await tick();
  ck(__starts(errEl.textContent,'The custom size is empty.'),'empty custom size: "'+errEl.textContent+'"');
  ck(closed===0,'the plan window closed on an empty custom size');
  __el('#d1').value='LTO8';planDriveHint();
  ck(__el('#d2row').style.display==='none','the custom size box did not hide again');

  // Finalize: errors and the real refusal reason show in the window
  globalThis.__fetch=baseFetch;
  finalizeDlg(1,'V');errEl.textContent='';__el('#fz_mount').value='';__el('#fz_by').value='';
  await doFinalize(1,false);
  ck(/mounted/.test(errEl.textContent),'finalize with no path: "'+errEl.textContent+'"');
  __over['POST /api/destinations/check']=()=>J({status:'refuse',reason:'That drive is not allowed: reason X'});
  __el('#fz_mount').value='C:/x';errEl.textContent='';globalThis.__toasts.length=0;
  await doFinalize(1,false);
  ck(__starts(errEl.textContent,'That drive is not allowed: reason X'),'finalize refusal reason: "'+errEl.textContent+'"');
  ck(!globalThis.__toasts.some(t=>t.bad),'finalize put its refusal in a toast too');
  // ... and the same reason for a write window
  writeDlg(1,'P',0);await tick();__el('#d1').value='C:/x';__el('#vol').value='';errEl.textContent='';
  go();await tick();
  ck(/^No volume is chosen/.test(errEl.textContent),'write with no volume chosen: "'+errEl.textContent+'"');
  __el('#vol').value='none';errEl.textContent='';
  go();await tick();
  ck(__starts(errEl.textContent,'That drive is not allowed: reason X'),'write refusal reason: "'+errEl.textContent+'"');
  delete __over['POST /api/destinations/check'];

  // Adopt a folder: the new volume is made once, and two clicks send one request
  __calls=[];let adoptTries=0;
  __over['POST /api/volumes']=()=>J({volume:{id:7}});
  __over['POST /api/collections/1/adopt-folder']=()=>{adoptTries++;if(adoptTries===1)return {status:500,ok:false,statusText:'x',json:async()=>({error:'first try failed'})};return J({})};
  await adoptFolderDlg(1,'A');__el('#afpath').value='C:/old';__el('#afvol').value='new';__el('#afkind').value='HDD';
  go();go();await tick();
  ck(__starts(errEl.textContent,'first try failed'),'first adopt failure: '+errEl.textContent);
  go();await tick();
  ck(__calls.filter(c=>c==='POST /api/volumes').length===1,'the new volume was made again on retry: '+__calls);
  ck(__calls.filter(c=>c==='POST /api/collections/1/adopt-folder').length===2,'two clicks sent more than one request: '+__calls);

  // a staging folder that is not there is not saved; one that is, is
  __over={};
  __calls=[];globalThis.__toasts.length=0;
  const stage=(c)=>{__over['POST /api/staging/check']=()=>J(c)};
  __el('#st').value='C:\\no\\such';__el('#st').defaultValue='';
  stage({status:'missing',path:'C:\\no\\such'});
  await saveCfgRun({seq:0,where:'x'});
  ck(!__calls.includes('PUT /api/config'),'a staging folder that is not there was saved');
  ck(!__calls.some(c=>c.startsWith('POST /api/destinations')),'the staging check used the destination guard');
  ck(globalThis.__toasts.some(t=>t.bad&&/staging folder/.test(t.text)&&/does not exist/.test(t.text)),'no message about the staging folder');
  for(const [st,re] of [['file',/is a file/],['refused',/inside a source/],['away',/not available/]]){
    globalThis.__toasts.length=0;__calls=[];
    stage({status:st,path:'C:\\no\\such',reason:'X '+(st==='file'?'is a file':st==='refused'?'inside a source':'not available')});
    await saveCfgRun({seq:0,where:'x'});
    ck(!__calls.includes('PUT /api/config')&&globalThis.__toasts.some(t=>t.bad&&re.test(t.text)),'staging '+st+': '+JSON.stringify(globalThis.__toasts));
  }
  // a request that fails is shown as that failure, not as a missing folder
  globalThis.__toasts.length=0;__calls=[];
  __over['POST /api/staging/check']=()=>({status:500,ok:false,statusText:'x',json:async()=>({error:'the disk list is unreadable'})});
  await saveCfgRun({seq:0,where:'x'});
  ck(!__calls.includes('PUT /api/config')&&globalThis.__toasts.some(t=>t.bad&&/disk list is unreadable/.test(t.text)&&!/does not exist/.test(t.text)),'a failed check: '+JSON.stringify(globalThis.__toasts));
  // on macOS the destination check refuses everything; the staging folder must not depend on it
  __over['POST /api/destinations/check']=()=>J({status:'refuse',reason:'not supported on this system'});
  stage({status:'exists',path:'C:\\no\\such'});
  __calls=[];
  await saveCfgRun({seq:0,where:'x'});
  ck(__calls.includes('PUT /api/config'),'an existing staging folder was not saved (stubbed Mac answer)');

  // the "Create this folder" button: shown for a missing folder only, makes folders only on
  // the click, then saves; a refusal or failure saves nothing and shows the reason
  __over={};
  const info=__el('#stginfo');
  __el('#st').value='C:\\data\\a\\stage';__el('#st').defaultValue='';
  stage({status:'missing',path:'C:\\data\\a\\stage',folder:'C:\\data\\a\\stage',parents:1,hint:'If this is on a drive, plug it in first.'});
  await stagingSpace();
  ck(info.innerHTML.includes('C:\\data\\a\\stage')&&info.innerHTML.includes('plug it in first'),'the full folder and the hint show beside the button: '+info.innerHTML);
  ck(info.innerHTML.includes('data-call="stagingCreate"')&&/2 empty folders \(1 above it too\)/.test(info.innerHTML),'a missing folder offers the button and says how many folders: '+info.innerHTML);
  ck(UI_CALLS.has('stagingCreate'),'the button is not in UI_CALLS');
  for(const st of ['file','refused','away','error']){
    stage({status:st,path:'X',reason:'reason '+st});await stagingSpace();
    ck(!info.innerHTML.includes('stagingCreate')&&info.innerHTML.toLowerCase().includes('reason '+st),'status '+st+' must not offer the button: '+info.innerHTML);
  }
  stage({status:'missing',path:'C:\\data\\a\\stage',folder:'C:\\data\\a\\stage',parents:0});
  __calls=[];await saveCfgRun({seq:0,where:'x'});
  ck(!__calls.some(c=>c.includes('/api/staging/create'))&&!__calls.includes('PUT /api/config'),'saving alone made a folder or saved: '+__calls);
  // the click
  stage({status:'missing',path:'C:\\data\\a\\stage',folder:'C:\\data\\a\\stage',parents:0});await stagingSpace();
  __calls=[];
  let __createBody=null;
  __over['POST /api/staging/create']=(o)=>{__createBody=JSON.parse(o.body);stage({status:'exists',path:'C:\\data\\a\\stage'});return J({status:'exists',made:1})};
  await stagingCreate();
  const iC=__calls.indexOf('POST /api/staging/create'),iP=__calls.indexOf('PUT /api/config');
  ck(iC>=0&&iP>iC,'the click should create, then save: '+__calls);
  ck(__calls.slice(iC+1,iP).includes('POST /api/staging/check'),'the line was not refreshed after the create step: '+__calls);
  ck(__createBody&&__createBody.folder==='C:\\data\\a\\stage','the create did not send the folder on screen: '+JSON.stringify(__createBody));
  // creation fails: nothing is saved, and the real reason shows
  stage({status:'missing',path:'C:\\data\\a\\stage',folder:'C:\\data\\a\\stage',parents:0});await stagingSpace();
  __calls=[];globalThis.__toasts.length=0;
  __over['POST /api/staging/create']=()=>({status:400,ok:false,statusText:'x',json:async()=>({error:'cannot create the staging folder component "a": access denied'})});
  await stagingCreate();
  ck(!__calls.includes('PUT /api/config')&&/access denied/.test(info.innerHTML)&&/Nothing was saved/.test(info.innerHTML),'a failed creation: '+info.innerHTML+' '+__calls);
  // a save that fails after the create step: the line already shows the folder as it is now
  stage({status:'missing',path:'C:\\data\\a\\stage',folder:'C:\\data\\a\\stage',parents:0});await stagingSpace();
  __over['POST /api/staging/create']=()=>{stage({status:'exists',path:'C:\\data\\a\\stage'});return J({status:'exists',made:1})};
  __over['PUT /api/config']=()=>({status:400,ok:false,statusText:'x',json:async()=>({error:'config not writable'})});
  await stagingCreate();
  ck(!info.innerHTML.includes('stagingCreate'),'the line still offers the button after the folder was made and the save failed: '+info.innerHTML);
  delete __over['PUT /api/config'];
  // the box changed since the line was drawn: nothing is made, the line is refreshed
  stage({status:'missing',path:'C:\\data\\a\\stage',folder:'C:\\data\\a\\stage',parents:0});await stagingSpace();
  __el('#st').value='C:\\data\\other';__calls=[];
  await stagingCreate();
  ck(!__calls.some(c=>c.includes('/api/staging/create'))&&__calls.includes('POST /api/staging/check'),'a changed box still made a folder, or was not refreshed: '+__calls);
  __el('#st').value='C:\\data\\a\\stage';

  // Esc on the "key would sit beside this package" window ends its promise
  {const p=keyDriveOffer('msg');__el('#dkeydrive').onclose();
   const r=await Promise.race([p,tick(200).then(()=>'pending')]);
   ck(r===false,'Esc left the key-drive offer pending: '+r)}

  // a failing Finalize shows its error in the window and can be tried again; a second
  // finalize while one runs is told so
  __over={};volDetail=async()=>{};
  finalizeDlg(1,'V');__el('#fz_mount').value='C:/v';__el('#fz_by').value='me';errEl.textContent='';
  let fin=0;
  __over['POST /api/destinations/check']=()=>J({status:'ok'});
  __over['POST /api/volumes/1/finalize']=()=>{fin++;return fin===1?{status:500,ok:false,statusText:'x',json:async()=>({error:'the seal could not be written'})}:J({})};
  await doFinalize(1,false);
  ck(__starts(errEl.textContent,'the seal could not be written'),'a failing Finalize: "'+errEl.textContent+'"');
  let relF;const slowF=new Promise(r=>{relF=r});
  __over['POST /api/volumes/1/finalize']=async()=>{await slowF;return J({})};
  const first=doFinalize(1,false);await tick();
  await doFinalize(1,false);
  ck(/Another volume is being finalized/.test(errEl.textContent),'a second finalize was ignored silently: "'+errEl.textContent+'"');
  relF();await first;

  // Adopt a drive: a failed location step is tried again; label and kind are locked once the volume exists
  __over={};__calls=[];let locTries=0;
  __over['GET /api/volumes']=()=>J([]);
  __over['GET /api/locations']=()=>J([{id:3,name:'Shelf',offsite:true}]);
  __over['POST /api/volumes']=()=>J({volume:{id:9}});
  __over['POST /api/volumes/9/location']=()=>{locTries++;return locTries===1?{status:500,ok:false,statusText:'x',json:async()=>({error:'location failed'})}:J({})};
  await adoptFolderDlg(1,'A');
  __el('#afpath').value='C:/old';__el('#afvol').value='new';__el('#afkind').value='HDD';__el('#afvloc').value='3';__el('#afvlabel').value='One';
  go();await tick();
  ck(__starts(errEl.textContent,'location failed'),'first adopt attempt: '+errEl.textContent);
  ck(__el('#afvlabel').disabled===true&&__el('#afkind').disabled===true,'label and kind were not locked once the volume existed');
  __el('#afvlabel').value='Two';
  go();await tick();
  ck(locTries===2,'the failed location step was not tried again: '+locTries);
  ck(__calls.filter(c=>c==='POST /api/volumes').length===1,'a second volume was made');
  ck(__calls.includes('POST /api/collections/1/adopt-folder'),'the adopt did not go on after the location was set');

  // which failed requests name Jobs
  globalThis.__fetch=async(u)=>{if(u==='/')return {status:200,ok:true};throw new TypeError('Failed to fetch')};
  for(const [u,jobs] of [['/api/chunks/1/repair-files',1],['/api/dock/session/1/ingest',1],['/api/card-check',1],['/api/escrow/fetch',1],['/api/plans/1/adopt-destination',1],['/api/keysheet/verify',0],['/api/quarantine/3/restore',0]]){
    let m='';try{await api('POST',u,{})}catch(e){m=e.message}
    ck(/Jobs/.test(m)===!!jobs,u+': '+m);
  }

  // the first-setup staging step: only a folder known to be missing is not done
  let routed=0;route=()=>{throw new Error('route() must not be used to redraw the checklist')};location.hash='';
  const gsOld={set innerHTML(v){routed++},get innerHTML(){return ''}};document.getElementById=id=>id==='gschk'?gsOld:null;
  gettingStarted({staging_dir:'x'},{},{},null,true);
  const step=cfg=>setupSteps(cfg,{},{},null).items.find(i=>i[0]==='Set a staging folder');
  const cfgS={staging_dir:'C:\\data\\gone'};
  ck(step(cfgS)[2]===true,'a set staging folder is done until it is known to be missing');
  globalThis.__fetch=baseFetch;__over={};
  __over['POST /api/staging/check']=()=>J({status:'away',path:cfgS.staging_dir});
  await stagingStepCheck(cfgS);
  ck(step(cfgS)[2]===true&&routed===0,'away must change nothing');
  __over['POST /api/staging/check']=()=>({status:500,ok:false,statusText:'x',json:async()=>({error:'slow'})});
  await stagingStepCheck(cfgS);
  ck(step(cfgS)[2]===true&&routed===0,'no answer must change nothing');
  __over['POST /api/staging/check']=()=>J({status:'missing',path:cfgS.staging_dir});
  await stagingStepCheck(cfgS);
  ck(step(cfgS)[2]===false&&/does not exist/.test(step(cfgS)[1])&&routed===1,'a missing folder must not show the step as done');
  await stagingStepCheck(cfgS);
  ck(routed===1,'the checklist was redrawn again for the same finding');
  __over['POST /api/staging/check']=()=>J({status:'exists',path:cfgS.staging_dir});
  await stagingStepCheck(cfgS);
  ck(step(cfgS)[2]===true&&routed===2,'a folder that now exists is done again');

  // M1: once the folder is made, the next step is no longer the staging step
  {const preOK={tar:{ok:true},par2:{ok:true},gpg:{ok:true},keystores:{ok:true}};const cfgM={staging_dir:'C:\\data\\made'};
   globalThis.__fetch=baseFetch;__over={};
   __el('#st').value=cfgM.staging_dir;__el('#st').defaultValue=cfgM.staging_dir;
   __over['POST /api/staging/check']=()=>J({status:'missing',path:cfgM.staging_dir,folder:cfgM.staging_dir});
   await stagingStepCheck(cfgM);
   ck(nextSetupStep(setupSteps(cfgM,preOK,{},null).items)[0]==='Set a staging folder','precondition: staging is the next step while missing');
   __over['POST /api/staging/check']=()=>J({status:'exists',path:cfgM.staging_dir});
   await stagingSpace();
   ck(nextSetupStep(setupSteps(cfgM,preOK,{},null).items)[0]!=='Set a staging folder','after the folder is made the note still says "Next: Set a staging folder"');
  }

  // M2: a change to the staging step redraws only the checklist element, and only if it is still there
  {let routed2=0;route=()=>{routed2++};
   const gs={innerHTML:'untouched'};const viewBefore=__el('#view').innerHTML='setup questions open';
   const cfgG={staging_dir:'C:\\data\\gone2'};_stagingMissing='';
   const html=gettingStarted(cfgG,{},{},null,true);
   ck(html.startsWith('<div id="gschk">'),'the checklist has no element of its own');
   document.getElementById=id=>id==='gschk'?gs:null;
   globalThis.__fetch=baseFetch;
   __over['POST /api/staging/check']=()=>J({status:'missing',path:cfgG.staging_dir});
   await stagingStepCheck(cfgG);
   ck(/does not exist/.test(gs.innerHTML)&&gs.innerHTML!=='untouched','the checklist element was not redrawn');
   ck(routed2===0&&__el('#view').innerHTML===viewBefore,'the whole page was redrawn (route called or the view replaced)');
   // the page was left: nothing to draw into, and no error
   document.getElementById=()=>null;_stagingMissing='';gs.innerHTML='untouched';
   let threw=null;try{await stagingStepCheck(cfgG)}catch(e){threw=e}
   ck(!threw&&gs.innerHTML==='untouched'&&routed2===0,'a page that was left was drawn into, or threw: '+threw);
   _stagingMissing='';
  }

  // M3: answers that come back out of order do not draw over a newer question
  {globalThis.__fetch=baseFetch;__over={};
   const info3=__el('#stginfo');info3.innerHTML='';
   let relA;const slowA=new Promise(r=>{relA=r});
   __over['POST /api/staging/check']=async(o)=>{const p=JSON.parse(o.body).path;if(p==='C:\\A'){await slowA;return J({status:'file',path:p,reason:'A is a file'})}return J({status:'refused',path:p,reason:'B is refused'})};
   __el('#st').value='C:\\A';const first=stagingSpace();
   __el('#st').value='C:\\B';await stagingSpace();
   relA();await first;
   ck(/B is refused/.test(info3.innerHTML)&&!/A is a file/.test(info3.innerHTML),'an older answer drew over the newer one: '+info3.innerHTML);
   // a late failure does not draw either
   let relF;const slowF2=new Promise(r=>{relF=r});
   __over['POST /api/staging/check']=async(o)=>{const p=JSON.parse(o.body).path;if(p==='C:\\A'){await slowF2;return {status:500,ok:false,statusText:'x',json:async()=>({error:'late failure text'})}}return J({status:'refused',path:p,reason:'B again'})};
   __el('#st').value='C:\\A';const f2=stagingSpace();
   __el('#st').value='C:\\B';await stagingSpace();
   relF();await f2;
   ck(/B again/.test(info3.innerHTML)&&!/late failure text/.test(info3.innerHTML),'a late failure drew over the newer line: '+info3.innerHTML);
   // the box changed while waiting, nothing newer asked: the line is not drawn for the old path
   let relG;const slowG=new Promise(r=>{relG=r});
   __over['POST /api/staging/check']=async()=>{await slowG;return J({status:'refused',path:'C:\\A',reason:'old path text'})};
   info3.innerHTML='kept';__el('#st').value='C:\\A';const g=stagingSpace();__el('#st').value='C:\\Z';relG();await g;
   ck(info3.innerHTML==='kept','a line was drawn for a path the box no longer holds');
  }

  // L2: typing does not ask the server; Browse… filling the box does
  {globalThis.__fetch=baseFetch;__over={};__calls=[];
   globalThis.stagingSpace=stagingSpace;
   const stEl=__el('#st');stEl.dataset={afterBrowse:'stagingSpace'};stEl.dispatchEvent=()=>true;stEl.value='C:\\typed';
   __over['GET /api/system-picker']=()=>J({available:true});
   __over['POST /api/system-picker/folder']=()=>J({status:'chosen',path:'C:\\picked'});
   const checked=[];__over['POST /api/staging/check']=(o)=>{checked.push(JSON.parse(o.body).path);return J({status:'exists',path:'C:\\picked'})};
   const onclick=browseBtn('st').match(/onclick="([^"]*)"/)[1];
   eval(onclick);await tick(100);
   ck(stEl.value==='C:\\picked'&&checked.includes('C:\\picked'),'Browse… did not refresh the staging line: '+__calls);
  }

  // L3: a relative setting saved before still works; the line says from where
  {globalThis.__fetch=baseFetch;__over={};
   const stEl=__el('#st'),info4=__el('#stginfo');stEl.value='rel\\x';stEl.defaultValue='rel\\x';
   __over['POST /api/staging/check']=()=>J({status:'error',relative:true,path:'rel\\x',reason:'Enter the full path, for example C:\\Obelisk\\staging.'});
   await stagingSpace();
   ck(/relative to where Obelisk was started/.test(info4.innerHTML),'no note for a saved relative setting: '+info4.innerHTML);
   stEl.defaultValue='';await stagingSpace();
   ck(!/relative to where Obelisk was started/.test(info4.innerHTML),'the note shows for a path that is only being typed');
  }

  // The verdict is written synchronously: process.exit() can cut off a buffered console.log
  // when output goes to a pipe, and then the failure message is lost.
  (await import('node:fs')).writeSync(1,(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS')+'\n');
  process.exit(__fail.length?1:0);
})();
`

func TestUI_DialogErrorsBrowseAndStoppedServer(t *testing.T) {
	runUIHarness(t, "dialog_errors_ui_harness.js", dialogErrorsAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the dialog errors, Browse… buttons and unreachable-server message were NOT executed here.")
}

// Browse… fills the box and fires only an input event, so the staging line must follow input.
func TestUI_StagingBoxRefreshesAfterBrowseNotOnTyping(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("ui", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`<input id="st"[^>]*data-after-browse="stagingSpace"`).Match(b) {
		t.Error("the staging box does not refresh its line after Browse… fills it")
	}
	if regexp.MustCompile(`<input id="st"[^>]*oninput=`).Match(b) {
		t.Error("typing in the staging box makes the server read a half-typed path")
	}
}
