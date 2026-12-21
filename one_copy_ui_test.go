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
ck(/Choose the volume/.test(threw),'leaving Choose… must stop the write: '+threw);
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
// --- the repair-files hint names a step that works, and not when par2 is 0%
const lbl=(par)=>copyVerifyLabel({verify_ok:true,volume_id:1,last_verified_at:'2026-01-01T00:00:00Z'},{adopted:true,par2_redundancy:par,sidecars:{}});
ck(/Refill staging[^"]*Write to volume/.test(lbl(10)),'must name Refill staging, then Write to volume: '+lbl(10));
ck(!/A new copy has them on record/.test(lbl(10)),'the old sentence is gone');
ck(/par2 is 0%/.test(lbl(0))&&!/Write to volume/.test(lbl(0)),'with par2 0% it must not promise a new copy has them');
console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
process.exit(__fail.length?1:0);
`

func TestUI_OneCopyPerVolumeAndWriteWindow(t *testing.T) {
	runUIHarness(t, "one_copy_ui_harness.js", oneCopyUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the copy counting and write window in ui/index.html were NOT executed here.")
}

func TestPackages_UnrecordedRepairMessageNamesAWorkingStep(t *testing.T) {
	r := repairCheck{State: repairUnrecorded}
	c := &Chunk{Name: "P", Par2: 10}
	if m := r.message(c, true, ""); !strings.Contains(m, "Refill staging") || !strings.Contains(m, "Write to volume") || strings.Contains(m, "A new copy has them on record") {
		t.Errorf("par2 on: %q", m)
	}
	c.Par2 = 0
	if m := r.message(c, true, ""); !strings.Contains(m, "par2 is 0%") || strings.Contains(m, "Write to volume") {
		t.Errorf("par2 0%%: %q", m)
	}
}
