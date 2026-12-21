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
let PRE_FAIL=false,cfgCalls=0,MIG_DELAY=0,HOME,ONLINE,ONLINE_DELAY=0,ONLINE_FAIL=false,HOME_DELAY=0,HOME_FAIL=false,PRE_DELAY=0,onlineCalls=0,preCalls=0;
const resp=out=>({status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)});
globalThis.__fetch=async(u,o)=>{
  if(u==='/api/home'){if(HOME_DELAY)await wait(HOME_DELAY);if(HOME_FAIL)return {status:500,ok:false,statusText:'x',json:async()=>({error:'disk is unreadable'}),text:async()=>'{"error":"disk is unreadable"}'};return resp(HOME)}
  if(u==='/api/home/online'){onlineCalls++;await wait(ONLINE_DELAY);if(ONLINE_FAIL)return {status:500,ok:false,statusText:'x',json:async()=>({error:'x'}),text:async()=>'{"error":"x"}'};return resp(ONLINE||{volumes_online:1,volumes_snapshot:0})}
  if(u==='/api/config')cfgCalls++;
  if(u==='/api/data-migration'){if(MIG_DELAY)await wait(MIG_DELAY)}
  if(u==='/api/preflight'){preCalls++;await wait(PRE_DELAY);if(PRE_FAIL)return {status:500,ok:false,statusText:'x',json:async()=>({error:'tool check broke'}),text:async()=>'{"error":"tool check broke"}'}}
  return resp({});
};
const base=()=>({empty:false,setup:{verified_copy:true},ungrouped:null,incremental:[],
  totals:{files_known:0,bytes_known:0,archives:1,volumes_known:1,volumes_online:0,volumes_snapshot:0,locations:0},
  archives:[{id:1,name:'Adopted',sourceless:true,files:0,bytes:0,protection:{},under_protected:0,protected:0,packages:1,packages_due:0}],
  health:{under_protected:0,not_backed_up:0,goal_not_met:0,out_of_policy:0,unassigned:0,packages:{goal:2,goal_from:'settings',no_copy:0,failed:0,unchecked:0,short:0},drift_alarms:0,drift_archives:0,verify_due:0,failing_volumes:0,open_conflicts:0}});
const view=()=>__el('#view').innerHTML;
const text=()=>view().replace(/<[^>]*>/g,' ').replace(/\s+/g,' ');
const slots={};document.getElementById=id=>slots[id]||null;
// 1. loading shows at once, before Home answers
HOME=base();HOME_DELAY=200;
let p=vHome();await wait(20);
ck(/Loading/.test(view()),'Home shows nothing while it loads: '+view());
await p;HOME_DELAY=0;
// 2. M4: a failed Home says so and how to retry
HOME_FAIL=true;await vHome();HOME_FAIL=false;
ck(/Home could not be read: disk is unreadable\. Open Home again to retry\./.test(text())&&!/Loading Home/.test(view()),'a failed Home leaves "Loading": '+text());
// 3. an adopted package short of its goal, no scanned files: never "all clear"
HOME=base();HOME.health.packages.short=1;HOME.archives[0].packages_due=1;HOME.archives[0].package_goal=2;HOME.archives[0].goal_from='settings';
await vHome();
ck(!/All clear|Nothing in your archives needs/.test(text()),'says all clear with a package short of its goal');
ck(/1 package with fewer checked copies than the 2 checked copies set in Settings/.test(text()),'does not say which goal was used: '+text().slice(0,500));
ck(/1 package to look at/.test(text())&&/Goal: 2 checked copies \(Settings\)/.test(view()),'the archive card does not show the package and goal');
ck(/href="#packages"/.test(view()),'the warning does not link to Packages');
HOME.health.packages.goal=3;HOME.health.packages.goal_from='profile';await vHome();
ck(/than the 3 checked copies in its protection profile/.test(text()),'the profile goal is not named');
HOME.health.packages.goal=0;HOME.health.packages.goal_from='mixed';await vHome();
ck(/goal set in Settings or in its protection profile/.test(text()),'mixed goals are not said');
// 4. package groups each get their own words
HOME=base();HOME.health.packages.no_copy=2;HOME.health.packages.unchecked=1;HOME.health.packages.failed=1;HOME.archives[0].packages=4;HOME.archives[0].packages_due=4;
await vHome();
ck(/2 packages are not on any drive yet/.test(text())&&/1 package written but not checked yet/.test(text())&&/failed its check/.test(text()),'package groups are not worded apart');
ck(!/Nothing in your archives needs/.test(text())&&!/every package meets its goal/.test(text()),'a failed package reads as fine');
// 4a. enough checked copies, but the profile wants more: counted apart from "fewer copies"
HOME=base();HOME.health.packages.not_met=1;HOME.health.packages.not_met_why='a second kind of media, an offsite copy';HOME.health.packages.not_met_add_copy=true;HOME.archives[0].packages_due=1;
await vHome();
ck(/1 package has a backup that does not meet its protection goal yet/.test(text())&&!/fewer checked copies/.test(text()),'a package that lacks media kinds or offsite is called short of copies: '+text().slice(0,300));
ck(/title="[^"]*Why: a second kind of media, an offsite copy\. Write another copy/.test(view()),'the tooltip does not say what is missing');
HOME.health.packages.not_met_why='one copy is on media the profile does not allow';HOME.health.packages.not_met_add_copy=false;await vHome();
ck(/Why: one copy is on media the profile does not allow\./.test(view())&&!/Write another copy/.test(view()),'advice to write another copy where it would not help');
// 4b. good copies meet the goal and one old copy failed: calm, not red, and no green sentence
HOME=base();HOME.health.packages.failed_old=1;HOME.archives[0].packages_old_failed=1;
await vHome();
ck(/<a class="btn ghost"[^>]*>1 package whose files have enough good copies elsewhere, and one copy that failed its check/.test(view()),'the old failed copy is not a calm chip: '+text().slice(0,300));
ck(/title="[^"]*Re-write that copy if you still use the drive\./.test(view()),'the old failed copy has no tooltip');
ck(!/btn danger/.test(view())&&!/Nothing in your archives needs/.test(text())&&!/every package meets its goal/.test(text()),'an old failed copy reads as red or as all clear');
// 5. no backup, goal not met, out of policy: separate words, honest links
HOME=base();HOME.archives[0].files=36;HOME.archives[0].packages=0;HOME.archives[0].protection={NOT_BACKED_UP:36};
HOME.health.under_protected=36;HOME.health.not_backed_up=36;
await vHome();
ck(/36 files have no backup/.test(text())&&!/protection goal yet/.test(text()),'no-backup files are not worded as no backup');
ck(/href="#vault"[^>]*>Warning: 36 files have no backup/.test(view()),'the no-backup warning does not lead to Archives');
ck(!/under-protected/.test(view()),'the old catch-all word is still shown');
HOME=base();HOME.archives[0].files=36;HOME.archives[0].packages=0;HOME.archives[0].protection={PARTIAL:36};
HOME.health.under_protected=36;HOME.health.goal_not_met=36;
await vHome();
ck(/36 files have a backup that does not meet your protection goal yet/.test(text())&&!/no backup/.test(text())&&!/fewer copies/.test(text()),'goal-not-met files are not worded apart: '+text().slice(0,300));
ck(/href="#vault"[^>]*>Warning: 36 files have a backup/.test(view()),'the goal-not-met warning does not lead to Archives');
ck(/title="In: Adopted\. Open Archives and use Protection… on the archive&#39;s row/.test(view())||/In: Adopted\. Open Archives and use Protection/.test(view()),'the tooltip does not name the archive and the Protection button: '+view().match(/title="[^"]*Protection[^"]*"/));
HOME=base();HOME.archives[0].files=2;HOME.archives[0].packages=0;HOME.archives[0].protection={OUT_OF_POLICY:2};
HOME.health.under_protected=2;HOME.health.out_of_policy=2;
await vHome();
ck(/href="#vault"[^>]*>Warning: 2 files need a new check/.test(view()),'the out-of-policy warning does not lead to Archives');
ck(/2 files need a new check, or are on media you did not allow/.test(text())&&!/fewer copies/.test(text()),'out-of-policy files are not worded apart: '+text().slice(0,300));
// 6. files on drives that are in no archive: a chip, and no all-clear
HOME=base();HOME.ungrouped={files:5,bytes:1,drives:1,labels:['X']};HOME.archives[0].packages=1;
await vHome();
ck(/5 files on drives are in no archive yet/.test(text())&&/href="#dock"/.test(view()),'files in no archive are not flagged');
ck(!/Nothing in your archives needs/.test(text()),'says all clear while files sit in no archive');
// 7. clean archive: the all-clear is allowed, limited to the archives
HOME=base();HOME.archives[0].packages=1;
await vHome();
ck(/Nothing in your archives needs your attention/.test(text()),'a clean archive is not told so');
HOME=base();HOME.archives[0].packages=0;
await vHome();
ck(/Nothing to check yet/.test(text())&&!/Nothing in your archives needs/.test(text()),'an empty archive claims it was checked');
// 8. connected-drive tile: "checking", then the answer; a failure is said; doubt is said
const slot={textContent:''};slots.homevolu=slot;
HOME=base();HOME.totals.online_pending=true;ONLINE_DELAY=150;onlineCalls=0;
await vHome();
ck(/checking which are connected/.test(view()),'the drive tile does not say checking: '+view());
ck(!/connected now/.test(view()),'the drive tile claims a connected state before the lookup');
ck(onlineCalls===1,'the lookup was not requested after the page showed: '+onlineCalls);
await wait(300);
ck(slot.textContent==='1 connected now','the answer was not filled in: '+slot.textContent);
ONLINE={volumes_online:0,volumes_snapshot:0,unsure:true};slot.textContent='';await vHome();await wait(300);
ck(slot.textContent==='could not tell which are connected'&&!/none connected/.test(slot.textContent),'unidentified drives read as none connected: '+slot.textContent);
ONLINE={volumes_online:1,volumes_snapshot:0,unsure:true};slot.textContent='';await vHome();await wait(300);
ck(/1 connected now/.test(slot.textContent)&&/could not be identified/.test(slot.textContent),'the doubt is not said beside a found drive: '+slot.textContent);
ONLINE=null;ONLINE_FAIL=true;slot.textContent='';await vHome();await wait(300);
ck(/could not check/.test(slot.textContent),'a failed lookup is not said: '+slot.textContent);
ONLINE_FAIL=false;
HOME=base();HOME.totals.online_unsure=true;await vHome();
ck(/could not tell which are connected/.test(view())&&!/none connected now/.test(view()),'known-but-unsure reads as none connected');
HOME=base();await vHome();
ck(/none connected now/.test(view())&&!/none registered yet/.test(view()),'one registered drive reads as none registered');
// 9. L1: Home draws before the checklist; the checklist fills in after
HOME=base();HOME.setup={verified_copy:false};PRE_DELAY=300;preCalls=0;slots.hchecklist={innerHTML:''};slots.hgs={innerHTML:''};
const t0=Date.now();await vHome();
ck(Date.now()-t0<250,'Home waited for the tool check: '+(Date.now()-t0)+' ms');
ck(/Loading the checklist/.test(view())&&/hchecklist/.test(view()),'no place for the checklist');
await wait(500);
ck(preCalls>=1&&/Getting started|GETTING STARTED|checklist/i.test(slots.hchecklist.innerHTML),'the checklist never filled in: '+slots.hchecklist.innerHTML.slice(0,100));
ck(/id="hgs"[^>]*min-height/.test(view()),'no fixed-height line for the checklist before it loads: '+view().slice(0,300));
const sv=setupSteps({},{},{verified_copy:false},null).items,leftN=sv.filter(i=>!i[2]&&!i[5]).length;
ck(leftN<sv.filter(i=>!i[2]).length,'test needs an optional step to prove it is left out');
ck(slots.hgs&&slots.hgs.innerHTML.includes('Getting started: '+leftN+' step'+(leftN===1?'':'s')+' left')&&/<button[^>]*onclick="homeShowSteps\(\)"[^>]*>Show the steps<\/button>/.test(slots.hgs.innerHTML),'the count includes optional steps or is missing: '+(slots.hgs&&slots.hgs.innerHTML)+' expected '+leftN);
ck(slots.hgs&&true&&/<button[^>]*onclick="homeShowSteps\(\)"[^>]*>Show the steps<\/button>/.test(slots.hgs.innerHTML),'the line does not say how many steps are left: '+(slots.hgs&&slots.hgs.innerHTML));
let scrolled=0,focused=0;slots.hchecklist.scrollIntoView=()=>{scrolled++};slots.hchecklist.focus=()=>{focused++};
homeShowSteps();
ck(scrolled===1&&focused===1,'"Show the steps" does not scroll to the checklist and move the keyboard there');
ck(view().indexOf('hchecklist')>view().toUpperCase().indexOf('HEALTH'),'the checklist is above Health, so it pushes Health down when it fills in');
PRE_DELAY=0;delete slots.hchecklist;delete slots.hgs;
// setup finished: no line at all
HOME=base();await vHome();
ck(!/id="hgs"/.test(view())&&!/Getting started:/.test(text()),'the checklist line stays after setup is finished');
// 9b. an empty data folder whose tool check fails says so, the same way
HOME=base();HOME.empty=true;PRE_FAIL=true;
await vHome();PRE_FAIL=false;
ck(/Home could not be read: .*Open Home again to retry\./.test(text())&&!/Loading Home/.test(view()),'a failed tool check on an empty data folder leaves "Loading": '+text().slice(0,200));
// 10. L4: a late Home answer must not draw over another page
HOME=base();HOME_DELAY=200;
p=vHome();await wait(20);
location.hash='#packages';__el('#view').innerHTML='PACKAGES PAGE';
await p;
ck(view()==='PACKAGES PAGE','a late Home answer drew over another page: '+view().slice(0,80));
location.hash='';HOME_DELAY=0;
// a late answer for an empty catalog must not start the setup over another page
HOME=base();HOME.empty=true;HOME_DELAY=200;cfgCalls=0;
p=vHome();await wait(20);
location.hash='#packages';__el('#view').innerHTML='PACKAGES PAGE';
await p;HOME_DELAY=0;
ck(view()==='PACKAGES PAGE'&&cfgCalls===0,'a late empty-catalog answer went on to draw: '+view().slice(0,60)+' / config calls '+cfgCalls);
location.hash='';
// the same while the old-records check is running
HOME=base();MIG_DELAY=200;
p=vHome();await wait(60);
location.hash='#packages';__el('#view').innerHTML='PACKAGES PAGE';
await p;MIG_DELAY=0;
ck(view()==='PACKAGES PAGE','a late Home answer drew over another page after the records check: '+view().slice(0,80));
location.hash='';
console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
process.exit(__fail.length?1:0);
`

func TestUI_HomeTellsTheTruth(t *testing.T) {
	runUIHarness(t, "home_truth_ui_harness.js", homeTruthUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the Home page in ui/index.html was NOT executed here.")
}
