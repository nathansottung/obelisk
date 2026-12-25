package main

import "testing"

// The panel says how many of the archive's files a drive holds, and a partial drive
// reads as partial.
const homeRecognizedUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
let HOME;
const resp=out=>({status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)});
globalThis.__fetch=async(u,o)=>resp(u==='/api/home'?HOME:u==='/api/home/online'?{volumes_online:0,volumes_snapshot:1}:{});
const entry=(held,files,badge)=>({volume_id:1,label:'SMALL',archive_id:1,archive_name:'Trip',match_files:held,contain_pct:100,
  archive_held:held,archive_files:files,partial:held<files,badge,as_of:'2026-03-04'});
const base=e=>({empty:false,setup:{verified_copy:true},ungrouped:null,incremental:[e],
  totals:{files_known:0,bytes_known:0,archives:1,volumes_known:1,volumes_online:0,volumes_snapshot:0,locations:0},archives:[],
  health:{under_protected:0,packages:{},drift_alarms:0,drift_archives:0,verify_due:0,failing_volumes:0,open_conflicts:0}});
const text=()=>__el('#view').innerHTML.replace(/<[^>]*>/g,' ').replace(/\s+/g,' ');
const slots={};document.getElementById=id=>slots[id]||null;
HOME=base(entry(6,393,'holds part of Trip'));await vHome();
ck(/6 of 393 files in Trip are on this drive · only part of the archive · newest file dated 2026-03-04/.test(text()),'does not say 6 of 393: '+text());
ck(!/100% of its content/.test(text()),'still says 100% of its content');
ck(!/Recognized backups/.test(text())&&/Drives holding your files/.test(text()),'a partial drive is listed as a backup');
ck(!/safe to (delete|format)/i.test(text()),'says safe to delete or format');
HOME=base(entry(393,393,'looks like a backup of Trip'));await vHome();
ck(/Recognized backups/.test(text())&&/393 of 393 files in Trip are on this drive · newest/.test(text())&&!/only part/.test(text()),'the full set is worded wrong: '+text());
HOME=base(entry(1,1,'looks like a backup of Trip'));await vHome();
ck(/1 of 1 file in Trip is on this drive/.test(text()),'one file is worded wrong: '+text());
console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
process.exit(__fail.length?1:0);
`

func TestUI_HomeRecognizedBackups(t *testing.T) {
	runUIHarness(t, "home_recognized_ui_harness.js", homeRecognizedUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the Home page in ui/index.html was NOT executed here.")
}
