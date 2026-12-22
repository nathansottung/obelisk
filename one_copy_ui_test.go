//go:build !guionly

package main

import (
	"strings"
	"testing"
)

const oneCopyUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const wait=ms=>new Promise(r=>setTimeout(r,ms));
// --- verifiedCopies counts places, not rows
const cp=(vol,ok,extra)=>({volume_id:vol,verify_ok:ok,...(extra||{})});
ck(verifiedCopies({copies:[cp(1,true),cp(1,true)]})===1,'two copies on one volume must count once');
ck(verifiedCopies({copies:[cp(1,true),cp(2,true)]})===2,'two volumes count twice');
ck(verifiedCopies({copies:[cp(1,true),cp(2,false),cp(3,true,{superseded:true})]})===1,'failed and superseded copies do not count');
ck(verifiedCopies({copies:[cp(1,true,{segments:[{volume_id:1},{volume_id:2}]}),cp(3,true,{segments:[{volume_id:3},{volume_id:4}]})]})===2,'two spanned sets on different tapes count twice');
ck(verifiedCopies({copies:[cp(1,true,{segments:[{volume_id:1},{volume_id:2}]}),cp(2,true,{segments:[{volume_id:2},{volume_id:1}]})]})===1,'two spanned sets on the same tapes count once');
ck(copyTag({copies:[cp(1,true),cp(1,true)]},2).includes('under-protected (1 of 2'),'two copies on one volume must stay under-protected');
ck(heldVolumes({copies:[cp(1,true),cp(2,false),cp(3,true)]}).join()==='1,3','held volumes are those with a verified copy');
// --- the picker starts on Choose and says when a second copy adds nothing
const vols=[{volume:{id:1,label:'A',kind:'HDD'}},{volume:{id:2,label:'B',kind:'TAPE'}}];
let h=volPicker(vols,[1]);
ck(/<option value="" selected disabled>Choose…<\/option>/.test(h),'with volumes the picker must start on Choose…');
ck(h.includes('data-held="1"'),'the picker must know which volumes hold a copy');
ck(!/e\.g\. NSP-0007/.test(h),'the label example must not be a tape barcode');
ck(!/<option value="1" selected/.test(h),'no volume is preselected');
ck(!/id="vol"[^>]*>\s*<option value="" selected/.test(volPicker([],[])),'with no volumes there is nothing to choose');
let threw='';try{__el('#vol').value='';volChoice()}catch(e){threw=e.message}
ck(/No volume is chosen/.test(threw),'leaving Choose… must stop the write: '+threw);
__el('#vol').value='1';__el('#vol').dataset={held:'1'};volChanged(__el('#vol'));
ck(/already holds a verified copy/.test(__el('#volnote').textContent)&&/no protection/.test(__el('#volnote').textContent),'chosen volume that holds a copy must say so: '+__el('#volnote').textContent);
__el('#vol').value='2';volChanged(__el('#vol'));
ck(__el('#volnote').textContent==='','another volume carries no note');
// --- the Advanced fold: opens for tape, never closes over a typed value
const adv=__el('#wadv');adv.open=false;window._wkinds={1:'HDD',2:'TAPE'};
__el('#vol').value='1';__el('#d2').value='';__el('#d4').value='';__el('#d5').value='';wadvSync();
ck(adv.open===false,'a hard drive keeps the speed boxes folded');
__el('#vol').value='2';wadvSync();ck(adv.open===true,'a tape opens them');
adv.open=false;__el('#vol').value='1';__el('#d5').value='20';wadvSync();
ck(adv.open===true&&__el('#d5').value==='20','a value the person typed is kept and shown');
// --- same-disk warning
globalThis.__fetch=async(u)=>{const out={dest:{package_bytes:1,free_bytes:5e9,verdict:'green',same_disk_as_source:!!globalThis.__same}};
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)}};
__el('#d1').value='C:\\x';globalThis.__same=true;checkDest(5);await wait(500);
ck(/same disk as your original files/.test(__el('#dwarn').innerHTML),'same disk must warn: '+__el('#dwarn').innerHTML);
globalThis.__same=false;checkDest(5);await wait(500);
ck(!/same disk/.test(__el('#dwarn').innerHTML),'a different disk must not warn');
// --- sets that share a volume count once, in any order
const seg=(...v)=>v.map(x=>({volume_id:x}));
for(const order of [[0,1],[1,0]]){
  const cs=[cp(1,true,{segments:seg(1,2)}),cp(2,true,{segments:seg(2,3)})];
  ck(verifiedCopies({copies:order.map(i=>cs[i])})===1,'two sets sharing a tape count once, order '+order);
  const rep=[cp(1,true,{segments:seg(1,1,2)}),cp(1,true,{segments:seg(1,2)})];
  ck(verifiedCopies({copies:order.map(i=>rep[i])})===1,'repeated volumes in a set do not make it two, order '+order);
}
ck(verifiedCopies({copies:[cp(1,true),cp(1,true,{segments:seg(1,2)})]})===1,'a plain copy and a set on one volume count once');
// --- the repair-files hint names a step that works, and does not say 0% when it is not known
const lbl=(par,extra,c)=>copyVerifyLabel({verify_ok:true,volume_id:1,last_verified_at:'2026-01-01T00:00:00Z'},c===null?undefined:{adopted:true,par2_redundancy:par,sidecars:{},...(extra||{})});
ck(/Refill staging[^"]*Write to volume/.test(lbl(10)),'must name Refill staging, then Write to volume: '+lbl(10));
ck(!/A new copy has them on record/.test(lbl(10)),'the old sentence is gone');
ck(/does not know whether this package has repair files/.test(lbl(0))&&!/par2 is 0%/.test(lbl(0))&&/Restore it to a folder and back those files up as a new package/.test(lbl(0))&&!/Refill|Write to volume/.test(lbl(0)),'an adopted package with no known percentage is not called 0%: '+lbl(0));
ck(!/Refill|Write to volume|0%|does not know/.test(copyVerifyLabel({verify_ok:true,volume_id:1,repair_files:'unrecorded'})),'a Search row, where the package is not known, gets no advice');
ck(!/Refill|Write to volume/.test(lbl(10,{spanned:true})),'a spanned package has no single step');
// --- Search says how many volumes, and how many copies are listed
const sc=searchCopies({chunk:1,verified_copies:1,copies:[{volume_id:1,verify_ok:true},{volume_id:1,verify_ok:true}]});
ck(/verified on 1 volume, 2 copies listed/.test(sc),'search line: '+sc);
// --- the speed boxes open for every kind of tape
for(const k of ['TAPE','LTO8','lto9']){const a=__el('#wadv');a.open=false;window._wkinds={7:k};__el('#vol').value='7';__el('#d2').value='';__el('#d4').value='';__el('#d5').value='';wadvSync();ck(a.open===true,k+' must open Advanced')}
// --- a disc volume asks for its disc size in Back up changes
__el('#bcmedia').style={display:'none'};
__el('#bcvol').value='__new';__el('#bcnewkind').value='OPTICAL';bcDiscSync();
ck(__el('#bcmedia').style.display==='block','a disc volume shows the disc size choice');
__el('#bcnewkind').value='HDD';bcDiscSync();
ck(__el('#bcmedia').style.display==='none','a hard drive does not');
// --- the volume page can set its kind
ck(UI_CALLS.has('setVolKindDlg'),'setVolKindDlg must be callable from a button');
// --- the burn page: a disc may be given a volume, and starts on no choice
ck(UI_CALLS.has('burnNextDlg'),'the burn button must be callable');
const bp=volPicker([{volume:{id:5,label:'DISC-RW',kind:'OPTICAL'}}],[],{none:'No volume of its own (counts with other such discs)'});
ck(/<option value="" selected disabled>Choose…<\/option>\s*<option value="none">No volume of its own/.test(bp),'the burn picker starts on Choose… and offers no volume: '+bp.slice(0,400));
ck(/style="display:none;border-left/.test(bp),'the new-volume form is hidden until chosen');
ck(/id="vol"[^>]*>\s*<option value="" selected disabled>Choose…<\/option>\s*<option value="none"/.test(volPicker([],[],{none:'x'})),'with no disc volumes the burn picker still starts on Choose…');
__el('#vol').value='none';ck(JSON.stringify(volChoice())==='{}','no volume means nothing is sent');
__el('#vol').value='';let t2='';try{volChoice()}catch(e){t2=e.message}ck(/No volume is chosen/.test(t2),'no choice stops the burn');
window._burnName='PKG-1';__el('#vol').value='none';burnLabelSync();ck(/PKG-1/.test(__el('#burnlabel').innerHTML),'the label to write is the package name');
__el('#vol').value='new';__el('#nvlabel').value='DISC-7';burnLabelSync();ck(/DISC-7/.test(__el('#burnlabel').innerHTML),'the label to write follows a new volume: '+__el('#burnlabel').innerHTML);
// --- discs on (unregistered) are said to count as one
const cl=copiesLine({id:1,copies:[{volume_id:9,verify_ok:true},{volume_id:9,verify_ok:true}]},{9:{label:'(unregistered)'}});
ck(/Give each disc its own volume to count it/.test(cl),'the note on unlabelled discs: '+cl);
ck(!/Give each disc/.test(copiesLine({id:1,copies:[{volume_id:9,verify_ok:true}]},{9:{label:'(unregistered)'}})),'one disc needs no note');
// --- the burn dialog's volume list reads kinds as the server does
for(const k of ['OPTICAL','optical','disc','Disc','BD-R25','DVD-R','OTHER']) ck(isDiscKind(k),k+' must be offered for a disc');
for(const k of ['HDD','Hard drive','SSD','TAPE','Flash drive']) ck(!isDiscKind(k),k+' must not be offered for a disc');
// --- the dialog says "already holds a verified copy" for a volume the package is on, and the toast names the label
globalThis.__fetch=async(u)=>{const out=u.startsWith('/api/volumes')?[{volume:{id:5,label:'DISC-RW',kind:'disc'}},{volume:{id:6,label:'HD',kind:'HDD'}}]:u.startsWith('/api/chunks/')?{id:7,copies:[{volume_id:5,verify_ok:true}]}:{};
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)}};
await burnNextDlg(3,'PKG-1',7);
const dd=__el('#dlg').innerHTML+'';
ck(/data-held="5"/.test(dd),'held list is passed: '+dd.slice(0,300));
window._burnName='PKG-1';__el('#vol').value='5';__el('#vol').dataset={held:'5'};__el('#vol').selectedOptions=[{textContent:'DISC-RW · office'}];
volChanged(__el('#vol'));
ck(/already holds a verified copy/.test(__el('#volnote').textContent),'burn dialog: chosen volume already holds a copy: '+__el('#volnote').textContent);
ck(burnLabelText()==='DISC-RW','the label to write is the volume name: '+burnLabelText());
await doBurnNext(3,{},'DISC-RW');
ck(__toasts.some(t=>/DISC-RW/.test(t.text)&&!/package name once/.test(t.text)),'the toast names the label: '+JSON.stringify(__toasts.slice(-1)));
// --- an error from starting the burn reaches the dialog, so it stays open with what was typed
globalThis.__fetch=async(u,o)=>({status:409,ok:false,statusText:'Conflict',json:async()=>({error:'a volume named "X" already exists: choose it from the list, or use another name'}),text:async()=>JSON.stringify({error:'a volume named "X" already exists: choose it from the list, or use another name'})});
let burnErr='';try{await burnStart(3,{},'X')}catch(e){burnErr=e.message}
ck(/choose it from the list, or use another name/.test(burnErr),'the 409 must reach the dialog: '+burnErr);
// --- a finished disc's detail is shown as a line on the burn page
globalThis.__fetch=async(u)=>{const out=u.startsWith('/api/burnqueues')?[{id:1,name:'Q1',media_kind:'BD-R25',discs:[{chunk_id:7,status:'DONE',detail:'The disc is recorded on (unregistered), because a volume named "X" already exists.'}]}]:u.startsWith('/api/chunks')?[{id:7,name:'PKG-7',data_bytes:1}]:{};
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)}};
await vBurn();
ck(/recorded on \(unregistered\)/.test(__el('#view').innerHTML),'the finished disc detail is shown: '+__el('#view').innerHTML.slice(0,500));
console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
process.exit(__fail.length?1:0);
`

func TestUI_OneCopyPerVolumeAndWriteWindow(t *testing.T) {
	runUIHarness(t, "one_copy_ui_harness.js", oneCopyUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the copy counting and write window in ui/index.html were NOT executed here.")
}

func TestPackages_UnrecordedRepairMessageNamesAWorkingStep(t *testing.T) {
	r := repairCheck{State: repairUnrecorded}
	next := "use Refill staging on a copy that is verified, then use Write to volume."
	c := &Chunk{Name: "P", Par2: 10}
	if m := r.message(c, true, next); !strings.Contains(m, next) || strings.Contains(m, "A new copy has them on record") {
		t.Errorf("par2 on: %q", m)
	}
	if m := r.message(c, true, ""); strings.Contains(m, "Refill") || strings.Contains(m, "Write to volume") {
		t.Errorf("no step known, none given: %q", m)
	}
	c = &Chunk{Name: "P", Par2: 0}
	if m := r.message(c, true, next); !strings.Contains(m, "par2 is 0%") || strings.Contains(m, "Write to volume") {
		t.Errorf("made by Obelisk with par2 0%%: %q", m)
	}
	c = &Chunk{Name: "P", Par2: 0, Adopted: true}
	for _, nx := range []string{next, ""} {
		if m := r.message(c, true, nx); strings.Contains(m, "0%") || strings.Contains(m, "Write to volume") || strings.Contains(m, "Refill") ||
			!strings.Contains(m, "does not know whether this package has repair files") || !strings.Contains(m, "Restore it to a folder and back those files up as a new package.") {
			t.Errorf("adopted, percentage not recorded: %q", m)
		}
	}
}
