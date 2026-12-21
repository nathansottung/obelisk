package main

import "testing"

// Home says it is loading at once, never says all clear while a package is short of its
// goal, tells "no backup" from "fewer copies than your goal", and says "checking" for the
// connected-drive tile until the slow lookup answers.
const homeTruthUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const wait=ms=>new Promise(r=>setTimeout(r,ms));
let HOME,ONLINE_DELAY=0,ONLINE_FAIL=false,HOME_DELAY=0,onlineCalls=0;
globalThis.__fetch=async(u,o)=>{
  let out={};
  if(u==='/api/home'){if(HOME_DELAY)await wait(HOME_DELAY);out=HOME}
  else if(u==='/api/home/online'){onlineCalls++;await wait(ONLINE_DELAY);if(ONLINE_FAIL)return {status:500,ok:false,statusText:'x',json:async()=>({error:'x'}),text:async()=>'{"error":"x"}'};out={volumes_online:1,volumes_snapshot:0}}
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)};
};
const base=()=>({empty:false,setup:{verified_copy:true},ungrouped:null,incremental:[],
  totals:{files_known:0,bytes_known:0,archives:1,volumes_known:1,volumes_online:0,volumes_snapshot:0,locations:0},
  archives:[{id:1,name:'Adopted',sourceless:true,files:0,bytes:0,protection:{},under_protected:0,protected:0,packages:1,packages_due:0}],
  health:{under_protected:0,not_backed_up:0,short_of_goal:0,unassigned:0,packages:{goal:2,no_copy:0,failed:0,unchecked:0,short:0},drift_alarms:0,drift_archives:0,verify_due:0,failing_volumes:0,open_conflicts:0}});
let tiles=[];const view=()=>__el('#view').innerHTML;
// 1. loading shows at once, before Home answers
HOME=base();HOME_DELAY=200;
const p=vHome();await wait(20);
ck(/Loading/.test(view()),'Home shows nothing while it loads: '+view());
await p;
// 2. an adopted package short of its goal, no scanned files: never "all clear"
HOME_DELAY=0;HOME=base();HOME.health.packages.short=1;HOME.archives[0].packages_due=1;
await vHome();
ck(!/All clear|Nothing needs your attention/.test(view()),'says all clear with a package short of its goal');
ck(/1 package with fewer verified copies than your goal of 2/.test(view()),'does not say what is short: '+view().replace(/<[^>]*>/g,' ').slice(0,400));
ck(/short of the goal or not checked/.test(view()),'the archive card does not show the package');
ck(/href="#packages"/.test(view()),'the warning does not link to Packages');
// 3. packages not written / not checked / failed each get their own words
HOME=base();HOME.health.packages.no_copy=2;HOME.health.packages.unchecked=1;HOME.health.packages.failed=1;
await vHome();
ck(/2 packages are not on any drive yet/.test(view())&&/1 package written but not checked yet/.test(view())&&/failed its check/.test(view()),'package groups are not worded apart');
// 4. no backup vs fewer copies than the goal
HOME=base();HOME.archives[0].files=36;HOME.archives[0].packages=0;HOME.archives[0].protection={NOT_BACKED_UP:36};
HOME.health.under_protected=36;HOME.health.not_backed_up=36;
await vHome();
ck(/36 files have no backup/.test(view())&&!/fewer copies than your goal/.test(view()),'no-backup files are not worded as no backup');
ck(!/under-protected/.test(view()),'the old catch-all word is still shown');
HOME=base();HOME.archives[0].files=36;HOME.archives[0].packages=0;HOME.archives[0].protection={PARTIAL:36};
HOME.health.under_protected=36;HOME.health.short_of_goal=36;
await vHome();
ck(/36 files have a backup, but fewer copies than your goal/.test(view())&&!/no backup/.test(view()),'short-of-goal files are not worded apart');
// 5. clean archive: the all-clear is allowed, and an empty one does not claim a check
HOME=base();HOME.archives[0].packages=1;
await vHome();
ck(/Nothing needs your attention/.test(view()),'a clean archive is not told so');
HOME=base();HOME.archives[0].packages=0;
await vHome();
ck(/Nothing to check yet/.test(view())&&!/Nothing needs your attention/.test(view()),'an empty archive claims it was checked');
// 6. connected-drive tile: "checking", then the answer; a failure is said
const slot={textContent:''};
document.getElementById=id=>id==='homevolu'?slot:null;
HOME=base();HOME.totals.online_pending=true;ONLINE_DELAY=150;onlineCalls=0;
await vHome();
ck(/checking which are connected/.test(view()),'the drive tile does not say checking: '+view());
ck(!/connected now/.test(view()),'the drive tile claims a connected state before the lookup');
ck(onlineCalls===1,'the lookup was not requested after the page showed: '+onlineCalls);
await wait(300);
ck(slot.textContent==='1 connected now','the answer was not filled in: '+slot.textContent);
ONLINE_FAIL=true;slot.textContent='';await vHome();await wait(300);
ck(/could not check/.test(slot.textContent),'a failed lookup is not said: '+slot.textContent);
// 7. not pending and none connected: says so, not "none registered yet"
HOME=base();ONLINE_FAIL=false;await vHome();
ck(/none connected now/.test(view())&&!/none registered yet/.test(view()),'one registered drive reads as none registered');
console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
process.exit(__fail.length?1:0);
`

func TestUI_HomeTellsTheTruth(t *testing.T) {
	runUIHarness(t, "home_truth_ui_harness.js", homeTruthUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the Home page in ui/index.html was NOT executed here.")
}
