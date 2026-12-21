//go:build !guionly

package main

// ui_pages_test.go - the Archives, Volumes, Verify and Settings pages and the setup
// checklist, run from the REAL ui/index.html script through the shared harness.

import "testing"

const pagesUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
let __routes={};
globalThis.__fetch=async(u,o)=>{
  const method=(o&&o.method)||'GET';
  const body=__routes[method+' '+u];
  const out=body===undefined?{}:body;
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)};
};
const wait=ms=>new Promise(r=>setTimeout(r,ms));
const cut=(h,a,n)=>{const i=h.indexOf(a);return i<0?'(missing: '+a+')':h.slice(i,i+(n||300))};
(async()=>{
  // ---- Remove archive: the export is not "content-free" and not "safe anywhere" ----
  __routes={'GET /api/collections/1/removal-info':{guarded:true,files:3,volumes:1}};
  await removeDlg(1,'Family');
  let h=__el('#dlg').innerHTML;
  ck(/file and folder names/.test(h),'the Remove dialog must say the export lists file and folder names: '+cut(h,'Save a fresh',500));
  ck(!/Safe to store anywhere|content-free/i.test(h),'the Remove dialog still calls the export safe or content-free');

  // ---- Verify page: says what it sets, and opens the medium check ------------------
  __routes={'GET /api/integrity':{presets:[{name:'ARCHIVAL'},{name:'BALANCED'},{name:'FAST'}],effective:{preset:'ARCHIVAL'},global:{preset:'ARCHIVAL'}}};
  await vIntegrity();
  h=__el('#view').innerHTML;
  ck(h.includes('verifyCampaignDlg()'),'the Verify page must open the "Verify a medium" window');
  ck(/does not (check|verify) a drive|sets how thoroughly/i.test(h),'the Verify page must say it only sets how thoroughly copies are checked');
  ck(!h.includes('or check now'),'the Verify page still promises a check it does not do');
  ck(h.includes('Most careful (ARCHIVAL)'),'the integrity name must read "Most careful (ARCHIVAL)" on the Verify page');
  ck(ivName('ARCHIVAL')==='Most careful (ARCHIVAL)'&&ivName('FAST')==='Fastest (FAST)'&&ivName('BALANCED')==='Balanced'&&ivName('Custom')==='Custom','ivName: '+[ivName('ARCHIVAL'),ivName('FAST'),ivName('BALANCED'),ivName('Custom')]);
  ck(SETUP_Q5.every(q=>q[1]===ivName(q[0]).replace(/ \(.*/,'')),'the setup choices must use the same names');

  // ---- Volumes: a drive from another computer ------------------------------------
  __routes={'GET /api/volumes':[],'GET /api/tape/status':{}};
  await vVolumes();
  h=__el('#view').innerHTML;
  ck(/written by Obelisk on another computer/.test(h)&&/Nothing on it is changed/.test(h),'Volumes must say what to do with a drive written elsewhere: '+cut(h,'Adopt media',400));
  ck(/<button class="btn" onclick="adoptDlg\(\)"/.test(h),'with no volumes, Adopt media must be the green button');
  ck(/class="btn ghost" onclick="newVolumeDlg\(\)"/.test(h.slice(0,h.indexOf('Registered media'))),'with no volumes, the top Register volume button must be quiet');

  // ---- a volume: Finalize is not the only green button --------------------------------
  __routes={'GET /api/volumes/1':{volume:{id:1,label:'V1',kind:'HDD'},chunks:[]}};
  await volDetail(1);
  h=__el('#view').innerHTML;
  ck(/class="btn ghost"[^>]*data-call="finalizeDlg"/.test(h),'Finalize must be a quiet button: '+cut(h,'finalizeDlg',200));
  ck(!/<button class="btn"[^>]*data-call="finalizeDlg"/.test(h),'Finalize is green');

  // ---- Archives: next step is green, the rest under More..., list above exports -------
  const arch=(o)=>({id:1,name:'Family',files:0,bytes:0,chunks:0,kind:'SOURCED',...o});
  const page=async(c)=>{__routes={'GET /api/collections':[c],'GET /api/chunks':[],'GET /api/config':{config:{}}};await vVault();return __el('#view').innerHTML};
  h=await page(arch({}));
  ck(h.indexOf('<h2>Archives</h2>')>0&&h.indexOf('<h2>Archives</h2>')<h.indexOf('Portable exports'),'the list of archives must come before Portable exports');
  ck(h.indexOf('Find a file')<h.indexOf('<h2>Archives</h2>'),'search stays first');
  ck(/<button class="btn" data-call="scanDlg"/.test(h),'an empty archive: Scan folder is the green button');
  ck(/<details class="more"/.test(h)&&/More…/.test(h),'the other actions sit under More…');
  const row=h.slice(h.indexOf('<h2>Archives</h2>'),h.indexOf('Portable exports')>0?h.length:h.length);
  ck((row.match(/<button class="btn" /g)||[]).length<=2,'only the next step is green in an archive row (plus Create archive): '+(row.match(/<button class="btn" /g)||[]).length);
  h=await page(arch({files:5,bytes:50}));
  ck(/<button class="btn" data-call="planDlg"/.test(h),'a scanned archive: Plan packages is the green button');
  h=await page(arch({files:5,bytes:50,chunks:2}));
  ck(!/<button class="btn" data-call="(scanDlg|planDlg)"/.test(h),'a planned archive: scan and plan are no longer the next step');
  ck(/data-call="removeDlg"/.test(h)&&/data-call="retireDlg"/.test(h),'every old action is still there');
  // keyboard: <details>/<summary> is reachable by Tab and opens with Enter or Space.
  ck(!/<summary[^>]*tabindex="-1"/.test(h),'More… must be reachable by keyboard');
  // the extension box has a label
  ck(/<label[^>]*>\s*<span[^>]*>Extension/.test(h)||/aria-label="Extension/.test(h),'the extension box needs a label');

  // ---- Find a file: results in a clear order -----------------------------------------
  __routes={'GET /api/collections':[],'GET /api/chunks':[],'GET /api/config':{config:{}},
    'GET /api/search?q=a':[{file_id:2,rel_path:'b/zed.nef',size_bytes:1},{file_id:1,rel_path:'a/Alpha.nef',size_bytes:1},{file_id:3,rel_path:'b/Beta.nef',size_bytes:1}]};
  await vVault();
  __el('#q').value='a';doSearch();await wait(500);
  h=__el('#sres').innerHTML;
  const ia=h.indexOf('a/Alpha.nef'),ib=h.indexOf('b/Beta.nef'),iz=h.indexOf('b/zed.nef');
  ck(ia>0&&ia<ib&&ib<iz,'results must be sorted by path: '+[ia,ib,iz]);
  ck(/sorted by (file )?path/i.test(h),'results must say how they are ordered');

  // ---- setup checklist: plan and build are separate steps -------------------------------
  let r=setupSteps({},{},{archives:1,scanned:true,packages:0,built:false},null).items;
  const titles=r.map(i=>i[0]);
  const pi=titles.findIndex(t=>/^Plan/.test(t)),bi=titles.findIndex(t=>/^Build/.test(t));
  ck(pi>=0&&bi===pi+1,'there must be a Plan step followed by a Build step: '+titles.join(' | '));
  ck(r[pi][3]==='vault'&&!r[pi][2],'Plan goes to Archives and is open when nothing is planned');
  ck(r[bi][3]==='packages','Build goes to Packages');
  r=setupSteps({},{},{archives:1,scanned:true,packages:1,built:false},null).items;
  ck(r[pi][2]===true&&r[bi][2]===false,'a planned, unbuilt package: plan done, build open');
  r=setupSteps({},{},{archives:1,scanned:true,packages:1,built:true,verified_copy:false},null).items;
  ck(r[bi][2]===true&&!r[r.length-2][2],'built but not verified: the write step stays open so the checklist stays');
  ck(!titles.join('|').includes('Preflight')&&!r[0][1].includes('Preflight'),'the tools step must not use the word Preflight');

  // ---- Settings ---------------------------------------------------------------------------
  __routes={'GET /api/config':{config:{required_copies:2}},'GET /api/integrity':{presets:[{name:'ARCHIVAL'},{name:'BALANCED'},{name:'FAST'}],effective:{preset:'ARCHIVAL'}},'GET /api/profiles':[]};
  location.hash='#settings';try{await vSettings()}catch(e){ck(false,'vSettings threw: '+e.stack)}
  h=__el('#view').innerHTML;
  ck(h.length>3000,'Settings did not render: '+h.length);ck(h.includes('Jump to'),'no jump row; head: '+h.slice(0,400));
  ck(!/mnemo-staging/.test(h),'old name mnemo-staging in Settings');
  ck(!/catalog\.json/.test(h.slice(0,h.indexOf('Back up this app'))),'Settings names catalog.json as the data folder file: '+cut(h,'catalog.json',120));
  ck(!/the "3" in 3-2-1/.test(h),'Settings still calls the goal of 2 the "3" in 3-2-1');
  const jumps=(h.match(/settingsJump\('([a-z-]+)'/g)||[]).map(x=>x.slice(14,-1));
  ck(jumps.length>=6,'Settings needs links to its panels at the top: '+jumps);
  for(const id of jumps)ck(h.includes('id="'+id+'"'),'a Settings link points at a missing panel: '+id);
  ck(h.indexOf('settingsJump')<h.indexOf('<h2>General</h2>'),'the links come before the first panel');
  ck(jumps.some(j=>/tool/.test(j)),'a link goes to External tools');
  ck(!/Preflight at the top/.test(JSON.stringify(HELP||{})),'the Settings help still says Preflight at the top');
  ck(!/Preflight/.test(JSON.stringify(HELP.settings))&&/External tools/.test(HELP.settings[1]),'the Settings help must point at the External tools panel: '+HELP.settings[1]);

  // ---- RAM buffer advice agrees with the app: half of what is free ----------------------------
  __routes={'GET /api/sysinfo':{data_dir:'x',cpus:8,memory:{total_bytes:64e9,available_bytes:20e9}}};
  await loadSysinfo();
  let m=__el('#meminfo').innerHTML;
  ck(/half of the free/.test(m)&&/<b>10 GB<\/b>/.test(m)&&!/25%/.test(m),'the advice must be half of free memory (10 GB): '+m);
  __el('#bg').value='15';bufCheck();
  ck(__el('#bgwarn').style.display==='block'&&!/25%/.test(__el('#bgwarn').innerHTML),'15 GB is over half of 20 GB free and must warn: '+__el('#bgwarn').innerHTML);
  __el('#bg').value='8';bufCheck();
  ck(__el('#bgwarn').style.display==='none','8 GB is under half of the free memory');

  console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
  process.exit(__fail.length?1:0);
})().catch(e=>{console.log('FAIL\n'+__fail.join('\n')+'\nthrew: '+(e&&e.stack||e));process.exit(1)});
`

func TestUI_PagesArchivesVolumesSettings(t *testing.T) {
	runUIHarness(t, "ui_pages_harness.js", pagesUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the Archives, Volumes, Verify and Settings pages were NOT executed here.")
}
