package main

// ui_dialog_errors_test.go — what a window does when a box it needs is empty, where its
// errors show, the Browse… buttons, the stopped-server message and the sign-in command.
// It runs the real ui/index.html script under node, like syspicker_ui_test.go.

import "testing"

const dialogErrorsAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const tick=()=>new Promise(r=>setTimeout(r,30));
let __calls=[];
globalThis.__fetch=async(u,o)=>{
  const method=(o&&o.method)||'GET';__calls.push(method+' '+u);
  let body={};
  if(u==='/api/volumes'||u==='/api/chunks'||u==='/api/events'||u==='/api/locations')body=[];
  else if(u==='/api/collections')body=[{id:1,name:'Archive'}];
  return {status:200,ok:true,statusText:'OK',json:async()=>body};
};
const dlgEl=__el('#dlg');let closed=0;dlgEl.close=()=>{closed++};
const errEl=__el('#dlgerr');
const focused=[];
const hook=id=>{const e=__el('#'+id);e.focus=()=>focused.push(id)};

const cases=[
 ['verifyCampaignDlg()','d1',/drive or folder/],
 ['bagExportDlg(1,"A")','d1',/folder/],
 ['scanDlg(1,"A")','d1',/folder to scan/],
 ['bagPackageDlg(1,"A")','d1',/folder/],
 ['writeDlg(1,"P",0)','d1',/drive or folder/],
 ['restoreDlg(1,"P")','d2',/folder to restore into/],
 ['healthDlg(1)','d1',/mounted/],
 ['identifyDlg(1)','d1',/mounted/],
 ['readMediumDlg(1,"P")','d1',/mounted/],
 ['adoptDlg()','d1',/drive or folder/],
 ['recoveryKitDlg()','d1',/folder/],
 ['unsealDlg(1,"V")','d1',/reason/],
 ['newVolumeDlg()','d1',/label/],
 ['newEventDlg()','ne_name',/name/],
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
];
(async()=>{
  __el('#newname').value='';
  for(const [open,id,re] of cases){
    closed=0;errEl.textContent='';focused.length=0;hook(id);__el('#'+id).value='';
    try{await eval(open)}catch(e){__fail.push(open+' threw '+e.message);continue}
    await tick();
    if(open==='newVolumeDlg()')__el('#d0').value='';
    go();await tick();
    ck(closed===0,open+': the window closed on an empty box');
    ck(re.test(errEl.textContent),open+': the message does not name what to fill in: "'+errEl.textContent+'"');
    ck(focused.includes(id),open+': focus did not go to #'+id);
    ck(!globalThis.__toasts.some(t=>t.bad),open+': an error toast was shown as well');
  }

  // the error clears on a new try and when the window closes
  let n=0;
  dlg('<h1>x</h1>',async()=>{n++;if(n===1)throw new Error('first');});
  closed=0;go();await tick();
  ck(errEl.textContent==='first','a thrown error is shown in the window: '+errEl.textContent);
  go();await tick();
  ck(errEl.textContent==='','a new try did not clear the last error');
  ck(closed===1,'the window did not close after a good try');
  dlg('<h1>x</h1>',async()=>{throw new Error('again')});go();await tick();
  ck(errEl.textContent==='again','second error not shown');
  dlgEl.onclose();
  ck(errEl.textContent==='','closing the window did not clear the error');

  // a success removes an error toast still showing above it
  const old={removed:false,remove(){this.removed=true}};
  __el('#toast').querySelectorAll=()=>[old];
  toast('Saved');
  ck(old.removed,'an old error stayed above a success');
  old.removed=false;toast('bad again',1);
  ck(!old.removed,'an error removed another error');

  // a stopped server is named, one failed request is not called a stop
  const lampSpan={textContent:'tar · gpg · par2 · keys ready'};
  const lampEl=__el('#lamp');lampEl.querySelector=()=>lampSpan;lampEl.className='lamp ok';
  Object.defineProperty(globalThis,'navigator',{value:{userAgent:'Mozilla/5.0 (Windows NT 10.0)'},configurable:true});
  globalThis.__fetch=async()=>{throw new TypeError('Failed to fetch')};
  let msg='';try{await api('GET','/api/x')}catch(e){msg=e.message}
  ck(/not running/.test(msg)&&!/Failed to fetch/.test(msg),'a stopped server is not named: '+msg);
  ck(msg.includes('.\\obelisk.exe'),'no way to start it on Windows: '+msg);
  ck(lampEl.className==='lamp bad'&&/not running/.test(lampSpan.textContent),'the lamp still says ready: '+lampEl.className+' '+lampSpan.textContent);
  lampEl.className='lamp ok';lampSpan.textContent='tar · gpg · par2 · keys ready';
  let probes=0;
  globalThis.__fetch=async(u)=>{if(u==='/'){probes++;return {status:200,ok:true}}throw new TypeError('Failed to fetch')};
  msg='';try{await api('GET','/api/x')}catch(e){msg=e.message}
  ck(probes===1&&/still running/.test(msg)&&!/is not running/.test(msg),'one failed request was called a stop: '+msg);
  ck(lampEl.className==='lamp ok','the lamp changed although the server answers');
  globalThis.__fetch=async()=>{throw Object.assign(new Error('aborted'),{name:'AbortError'})};
  msg='';try{await api('GET','/api/x')}catch(e){msg=e.name}
  ck(msg==='AbortError','a cancelled request was turned into something else: '+msg);
  globalThis.__fetch=async()=>{throw new TypeError('Failed to fetch')};
  lampEl.className='lamp ok';lampSpan.textContent='tar · gpg · par2 · keys ready';
  _lampBusy=false;await lamp();
  ck(lampEl.className==='lamp bad'&&/not running/.test(lampSpan.textContent),'the lamp poll still says ready after a stop');

  // the sign-in command runs as typed
  const sd=__el('#dsignin');
  showOwnerSignIn();
  ck(sd.innerHTML.includes('.\\obelisk.exe -signin'),'Windows command: '+sd.innerHTML);
  Object.defineProperty(globalThis,'navigator',{value:{userAgent:'Mozilla/5.0 (X11; Linux x86_64)'},configurable:true});
  showOwnerSignIn();
  ck(sd.innerHTML.includes('./obelisk -signin')&&!sd.innerHTML.includes('.exe'),'Unix command: '+sd.innerHTML);

  // a Browse… button on every path box
  globalThis.__fetch=async(u)=>({status:200,ok:true,statusText:'OK',json:async()=>(u==='/api/volumes'||u==='/api/collections')?[]:{}});
  const withBrowse=[
   ['restoreDlg(1,"P")','d1'],['verifyMirrorDlg(1,"V")','d1'],['finalizeDlg(1,"V")','fz_mount'],
   ['healthDlg(1)','d1'],['identifyDlg(1)','d1'],['readMediumDlg(1,"P")','d1'],['newVolumeDlg()','d5']];
  for(const [open,id] of withBrowse){
    dlgEl.innerHTML='';
    try{await eval(open)}catch(e){__fail.push(open+' threw '+e.message)}
    await tick();
    ck(dlgEl.innerHTML.includes("pickFolder((($('#"+id+"')"),open+': no Browse… button for #'+id);
  }
  dlgEl.innerHTML='';driveKeyDlg();
  ck(dlgEl.innerHTML.includes("pickFile((($('#dkfile')"),'no Browse… button for the drive key file');
  window._mvols=[{id:1,label:'V'}];window._mtN=0;
  dlgEl.innerHTML='';addMirrorTarget();

  // Restore from an app backup asks for the system window first
  globalThis.__fetch=async(u,o)=>{
    if(u==='/api/system-picker')return {status:200,ok:true,json:async()=>({available:true})};
    if(u==='/api/system-picker/file')return {status:200,ok:true,json:async()=>({status:'chosen',path:'C:/b/x.tar'})};
    return {status:200,ok:true,json:async()=>({path:'',dirs:[],roots:true})}};
  let got=null,listOpened=false;__el('#pickf').showModal=()=>{listOpened=true};
  await pickFile('',p=>{got=p},'.tar');
  ck(got==='C:/b/x.tar'&&!listOpened,'pickFile did not use the system window first: '+got+' '+listOpened);

  // Custom size: the box shows only for Custom, and an empty one is named
  globalThis.__fetch=async(u)=>({status:200,ok:true,statusText:'OK',json:async()=>u==='/api/volumes'?[]:{}});
  dlgEl.innerHTML='';closed=0;errEl.textContent='';
  await planDlg(1,'A');
  ck(dlgEl.innerHTML.includes('id="d2row" style="display:none"'),'the custom size box shows before Custom is chosen');
  __el('#d1').value='CUSTOM';__el('#d2').value='';planDriveHint();
  ck(__el('#d2row').style.display==='','the custom size box stays hidden for Custom');
  go();await tick();
  ck(errEl.textContent==='Enter a custom size in GB.','empty custom size: "'+errEl.textContent+'"');
  ck(closed===0,'the plan window closed on an empty custom size');
  __el('#d1').value='LTO8';planDriveHint();
  ck(__el('#d2row').style.display==='none','the custom size box did not hide again');

  // a staging folder that is not ready is not saved
  __calls=[];globalThis.__toasts.length=0;
  globalThis.__fetch=async(u,o)=>{__calls.push(((o&&o.method)||'GET')+' '+u);return {status:200,ok:true,statusText:'OK',json:async()=>({})}};
  __el('#st').value='C:\\no\\such';__el('#st').defaultValue='';
  const realGate=destGate;
  destGate=async()=>false;
  await saveCfgRun({seq:0,where:'x'});
  ck(!__calls.includes('PUT /api/config'),'a staging folder that was not made was saved');
  ck(globalThis.__toasts.some(t=>t.bad&&/staging folder/.test(t.text)),'no message about the staging folder');
  destGate=async()=>true;__calls=[];
  await saveCfgRun({seq:0,where:'x'});
  ck(__calls.includes('PUT /api/config'),'a ready staging folder was not saved');
  destGate=realGate;

  console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
  process.exit(__fail.length?1:0);
})();
`

func TestUI_DialogErrorsBrowseAndStoppedServer(t *testing.T) {
	runUIHarness(t, "dialog_errors_ui_harness.js", dialogErrorsAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the dialog errors, Browse… buttons and stopped-server message were NOT executed here.")
}
