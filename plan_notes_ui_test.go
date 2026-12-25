//go:build !guionly

package main

// plan_notes_ui_test.go: the page shows the file count and the warnings the server sends
// with a plan, a preview, a saved plan and a finished job, and a refused structure export
// says so on the page. Run from the real ui/index.html script.

import "testing"

const planNotesUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const tick=()=>new Promise(r=>setTimeout(r,30));
const count=(s,sub)=>s.split(sub).length-1;
const count_='75 of 388 files on record in this plan.';
const hostile='The last scan of C:\\a\\<img src=x onerror=alert(1)> did not finish, so files may be missing. Run Rescan & compare, then try again.';
const linked='2 file(s) were left out, because they are now links or are inside a folder that is now a link, and Obelisk does not follow links. Put the real file back, or add the folder it now lives in: C:\\photos\\one.jpg, C:\\photos\\two.jpg';
const clean=h=>!h.includes('<img src=x');
const warned=h=>h.includes('Warning:</b>')&&h.includes('var(--warn)')&&h.includes('wbox');

(async()=>{
  // the shared helper
  let h=planNotes(count_,[hostile,linked]);
  ck(h.includes(count_),'count line: '+h);
  ck(warned(h),'a warning is shown as one: '+h);
  ck(clean(h)&&h.includes('&lt;img src=x'),'hostile text is escaped: '+h);
  ck(h.includes('C:\\photos\\two.jpg'),'the whole of a long warning is kept: '+h);
  ck(planNotes(undefined,undefined)===''&&planNotes('',[])==='','nothing sent, nothing shown');
  h=planNotes('',[hostile]);
  ck(warned(h)&&!h.includes('undefined'),'warnings without files_text: '+h);
  h=planNotes(count_);
  ck(h.includes(count_)&&!h.includes('wbox'),'no warnings, no box: '+h);
  ck(planNotes('<b>x</b>').includes('&lt;b&gt;x'),'files_text is escaped');
  const many=Array.from({length:8},(_,i)=>'Folder '+i+' was not read. Check the drive.');
  h=planNotes('',many);
  ck(h.includes('And 3 more warnings')&&h.indexOf('And 3 more')>h.indexOf('Folder 4')&&h.indexOf('Folder 5')>h.indexOf('And 3 more'),'first five, then the rest folded: '+h);
  ck(foldWarnings(['one']).includes('And 1 more warning<'),'one more: '+foldWarnings(['one']));

  // a long path does not push the point of the sentence into a fold
  const long='The last scan of D:\\My Photos\\'+'Summer Holiday With The Whole Family\\'.repeat(4)+'raw files did not finish, so files may be missing. Run Rescan & compare, then try again.';
  h=planNotes('',[long]);
  const open=h.replace(/<details[\s\S]*?<\/details>/g,'');
  ck(open.includes(long.replace('&','&amp;')),'the whole warning is in the open: '+h);
  ck(h.includes('overflow-wrap:anywhere'),'a long path wraps: '+h);

  // after Plan
  renderPlanResult({chunks_created:[],files_text:count_,warnings:[linked,hostile]},null);
  h=__el('#view').innerHTML;
  ck(h.includes(count_)&&warned(h)&&clean(h)&&h.includes('two.jpg'),'plan result: '+h);
  renderPlanResult({chunks_created:[]},null);
  h=__el('#view').innerHTML;
  ck(h.includes('Plan created')&&!h.includes('wbox')&&!h.includes('undefined'),'plan result with neither: '+h);

  // Back up changes preview
  for(const files of [0,3]){
    h=bcPreviewHTML({files,bytes:5,mode:'mirror',files_text:'3 of 9 files on record in this run.',warnings:[hostile]});
    ck(h.includes('3 of 9 files on record in this run.'),'preview count, '+files+' files: '+h);
    ck(warned(h)&&clean(h),'preview warning, '+files+' files: '+h);
  }

  // saved plan view (also what Compile redraws)
  const plan={plan:{id:4,name:'P',status:'DRAFT'},report:{},unrouted:[],files_text:count_,warnings:[hostile]};
  let jobs=[];
  globalThis.__fetch=async u=>{
    const out=u==='/api/plans/4'?plan:u==='/api/jobs'?jobs:u.startsWith('/api/jobs/')?jobs.find(j=>'/api/jobs/'+j.id===u):{};
    return {status:200,ok:true,statusText:'',json:async()=>out,text:async()=>JSON.stringify(out)}};
  await vPlanDetail(4);
  h=__el('#view').innerHTML;
  ck(h.includes(count_)&&warned(h)&&clean(h),'saved plan: '+h);

  // finished jobs
  const job=(id,kind,label,result)=>({id,kind,label,status:'COMPLETED',progress:1,created_at:'2026-01-01T00:00:00Z',result,artifacts:[]});
  const all=async j=>{jobs=[j];await vJobs();const a=__el('#view').innerHTML;await vJobDetail(j.id);return [['list',a],['detail',__el('#view').innerHTML]]};
  for(const [where,h] of await all(job(1,'build','Build PKG',{chunk_id:1,warnings:[hostile]}))){
    ck(warned(h)&&clean(h),'build job, '+where+': '+h)}
  // the closing text of a mirror already holds its warnings: they are not repeated
  for(const [where,h] of await all(job(2,'mirror','Mirror A → D — mirrored 1 file(s) to V. '+linked,{mirrored:1,sidecar:'s',warnings:[linked]}))){
    ck(count(h,'Warning:</b>')===0,'mirror job repeats its closing text, '+where+': '+h)}
  for(const [where,h] of await all(job(3,'mirror','Mirror A → D',{mirrored:1,sidecar:'s',warnings:[hostile]}))){
    ck(count(h,'Warning:</b>')===1&&clean(h),'mirror job, '+where+': '+h)}
  // as the server makes it: the label has the closing text from before the warning was added,
  // and only the list shows result.message
  const said='Copied 3 file(s).',msg=said+' Warning: '+linked;
  const [[,list],[,detail]]=await all(job(4,'incremental','Back up changes — A → V — '+said,{message:msg,files_text:'3 of 9 files on record in this run.',warnings:[linked,hostile]}));
  for(const h of [list,detail])ck(h.includes('3 of 9 files on record in this run.')&&h.includes('did not finish')&&clean(h),'back-up job: '+h);
  ck(count(list,'class="wbox')===1&&count(list,'two.jpg')===1,'the list does not repeat its message: '+list);
  ck(count(detail,'class="wbox')===2&&detail.includes('two.jpg'),'the detail page shows the warning its label does not have: '+detail);
  // many warnings: the list, which is redrawn while jobs run, links to the job; the job shows all
  const [[,ml],[,md]]=await all(job(6,'build','Build PKG',{warnings:many}));
  ck(!ml.includes('<details')&&ml.includes('href="#job/6"')&&ml.includes('And 3 more warnings')&&!ml.includes('Folder 7'),'many, list: '+ml);
  ck(md.includes('Folder 7')&&!md.includes('And 3 more'),'many, detail: '+md);
  for(const [where,h] of await all(job(5,'build','Build PKG',{chunk_id:1}))){
    ck(!h.includes('Warning:')&&!h.includes('undefined'),'job with nothing to say, '+where+': '+h)}

  // structure export: a refusal is shown on the page, a good one goes through a ticket
  const what='This archive is being scanned.';
  let status=409,seen=[],opened=[],aborted=0;
  globalThis.__fetch=async(u,o)=>{
    seen.push({u,method:(o&&o.method)||'GET',h:(o&&o.headers)||{}});
    if(o&&o.signal)o.signal.addEventListener('abort',()=>aborted++);
    if(u==='/api/session/ticket')return {status:200,ok:true,json:async()=>({url:'/api/collections/1/structure-export?format=json&ticket=T'})};
    const out=status===200?null:{error:'x',what,why:'An export made now would miss files.',todo:'Wait for the scan to finish, then try again.'};
    return {status,ok:status<300,statusText:'',json:async()=>{ck(status!==200,'a good export is read into the page');return out}}};
  window.open=()=>{const w={closed:false,location:'about:blank',close(){this.closed=true}};opened.push(w);return w};
  const url='/api/collections/1/structure-export?format=json';
  await openMedia(url);
  let box=__el('#exporterr').innerHTML;
  ck(box.includes(what)&&box.includes('Wait for the scan'),'refusal on the page: '+box);
  ck(opened[0].closed&&opened[0].location==='about:blank','the empty tab is closed: '+JSON.stringify(opened[0]));
  ck(!seen.some(s=>s.u==='/api/session/ticket'),'no ticket for a refused export');
  ck(seen[0].h['X-Requested-By']==='obelisk-ui'&&'X-Obelisk-Page-Key' in seen[0].h,'the check is signed: '+JSON.stringify(seen[0]));
  status=200;seen=[];
  await openMedia(url);
  ck(!opened[1].closed&&String(opened[1].location).includes('ticket=T'),'a good export opens with its ticket: '+JSON.stringify(opened[1]));
  ck(aborted===1,'the check stops before reading the file; aborted '+aborted);
  ck(__el('#exporterr').innerHTML==='','the old refusal is cleared');
  // the refusal is brought into view
  status=409;let scrolled=0;__el('#exporterr').scrollIntoView=()=>scrolled++;
  await openMedia(url);
  ck(scrolled===1,'the refusal is scrolled into view; '+scrolled);
  // Obelisk stopped: the same words as any other download
  globalThis.__fetch=async()=>{throw new TypeError('Failed to fetch')};
  __toasts.length=0;
  await openMedia(url);
  ck(__toasts.length===1&&__toasts[0].text.includes('This page cannot reach Obelisk.'),'stopped: '+JSON.stringify(__toasts));
  ck(opened[opened.length-1].closed,'the empty tab is closed when Obelisk is stopped');
  globalThis.__fetch=async(u,o)=>{seen.push({u});return {status:200,ok:true,json:async()=>({url:'x'})}};
  // other downloads are not checked first
  seen=[];
  await openMedia('/api/plans/1/export');
  ck(seen.length===1&&seen[0].u==='/api/session/ticket','only the structure export is checked: '+JSON.stringify(seen));

  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})().catch(e=>{console.error('FAIL '+((e&&e.stack)||e));process.exit(1)});
`

func TestPlanNotesUI_CountsAndWarningsAreShown(t *testing.T) {
	runUIHarness(t, "plan_notes_ui_harness.js", planNotesUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the plan counts and warnings in ui/index.html were NOT executed here.")
}
