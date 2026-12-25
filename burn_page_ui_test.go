//go:build !guionly

package main

// burn_page_ui_test.go: the Burn page says what each disc came to and offers what can be
// done with it, run from the real ui/index.html script.

import (
	"os"
	"strings"
	"testing"
)

const burnPageUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const tick=()=>new Promise(r=>setTimeout(r,30));
const count=(s,sub)=>s.split(sub).length-1;
const sent=[];
let queues=[],jobs=[],stopped=false;
globalThis.__fetch=async(u,o)=>{
  const method=(o&&o.method)||'GET',body=o&&o.body?JSON.parse(o.body):{};
  const reply=(status,out)=>({status,ok:status<300,statusText:'',json:async()=>out,text:async()=>JSON.stringify(out)});
  if(method==='POST')sent.push({u,body});
  if(u==='/api/burnqueues')return reply(200,queues);
  if(u==='/api/jobs')return reply(200,jobs);
  if(u==='/api/chunks')return reply(200,[]);
  if(u.startsWith('/api/chunks/'))return reply(200,{copies:[]});
  if(u==='/api/volumes')return reply(200,[{volume:{id:5,label:'DISC-05',kind:'OPTICAL'}},{volume:{id:9,label:'Passport',kind:'HDD'}}]);
  if(u.endsWith('/check')){
    if(!body.confirm_drive)return reply(409,{code:'drive_unconfirmed',error:'x',what:'Obelisk can\'t tell.',why:'w',todo:'t'});
    return reply(200,{job_id:1})}
  if(u.endsWith('/stop-waiting'))return reply(200,{stopped});
  return reply(200,{});
};
const disc=(chunk_id,status,result,more)=>({chunk_id,status,result,can_check:false,detail:'',...more});
const queue=(id,name,all_done,waiting_to_read,failed,discs,more)=>({id,name,media_kind:'BD-R25',all_done,waiting_to_read,failed,discs,...more});
const mixed=queue(1,'Mixed',false,1,4,[
  disc(1,'DONE','verified'),
  disc(2,'UNREAD','not_read',{can_check:true,volume_id:5,detail:'KEEP-THIS-DISC'}),
  disc(3,'FAILED','read_error',{can_check:true,detail:'COULD-NOT-READ-ALL'}),
  disc(4,'FAILED','wrong',{detail:'MISMATCH'}),
  disc(5,'FAILED','burn_failed',{detail:'EXIT-1'}),
  disc(6,'DONE','check_failed',{detail:'LATER-CHECK-FAILED'}),
  disc(7,'DONE','burned_unchecked',{can_check:true}),
  disc(8,'FAILED','not_recorded',{detail:'NOT-RECORDED-WHY'}),
  disc(9,'PENDING','pending')]);
const show=async(qs,js)=>{queues=qs;jobs=js||[];await vBurn();return __el('#view').innerHTML};
(async()=>{
  let h=await show([mixed]);
  // 1 squares
  for(const [cls,n] of [['done',1],['unread',2],['failed',5],['pending',1]])
    ck(count(h,'class="disc '+cls+'"')===n,'1: '+cls+' squares: '+count(h,'class="disc '+cls+'"')+', want '+n);
  // 2 count line
  ck(h.includes('1 of 9 read back and good')&&h.includes('1 waiting to be read'),'2: count line');
  // 4 failed boxes
  ck(count(h,'That disc was not burned')===1,'4: not-burned said '+count(h,'That disc was not burned')+' times');
  ck(h.includes('is not what was burned'),'4: a wrong disc says it was read');
  ck(h.includes('COULD-NOT-READ-ALL'),'4: read_error detail');
  ck(h.includes('the verify folder is not the disc drive'),'4: burned and not recorded');
  // 5, 6 actions
  ck(count(h,'data-call="burnCheckDlg"')===3,'5: check buttons: '+count(h,'data-call="burnCheckDlg"'));
  ck(count(h,'data-call="burnAgain"')===2,'6: burn-again buttons: '+count(h,'data-call="burnAgain"'));
  // 7 details
  ck(h.includes('KEEP-THIS-DISC')&&h.includes('LATER-CHECK-FAILED'),'7: detail lines');
  // 8 retry
  ck(h.includes('Retry failed discs (3)'),'8: retry counts the ones it will burn');
  // added: a reopened queue
  ck(h.includes('can\'t go into a new queue until this disc is checked or burned again')||h.includes('can&#39;t go into a new queue until this disc is checked or burned again'),'added: reopened queue');

  h=await show([queue(2,'Unreadable',false,0,1,[disc(3,'FAILED','read_error',{can_check:true})])]);
  ck(!h.includes('Retry failed discs'),'8: nothing to retry, no button');
  ck(!h.includes('All discs burned'),'3: an open queue is not all burned');

  // a disc an earlier version may have marked failed for reading too soon
  h=await show([queue(8,'Old',false,0,1,[disc(1,'FAILED','burn_failed',{can_check:true})])]);
  ck(!h.includes('That disc was not burned')&&h.includes('data-call="burnCheckDlg"'),'an old failure that can be checked is not called unburned');
  ck(!h.includes('Retry failed discs')&&h.includes('data-call="burnAgain"'),'an old failure that can be checked is left out of retry');
  ck(h.includes('1 to check')&&!h.includes('to burn again'),'and is still to be checked');

  // 3 all burned
  h=await show([queue(3,'Bad later',true,0,0,[disc(1,'DONE','verified'),disc(2,'DONE','check_failed')])]);
  ck(!h.includes('All discs burned'),'3: a failed later check');
  ck(h.includes('1 failed a later check'),'3: says what is left');
  h=await show([queue(4,'Unchecked',true,0,0,[disc(1,'DONE','burned_unchecked',{can_check:true})])]);
  ck(!h.includes('All discs burned')&&h.includes('1 to check'),'3: not read back');
  h=await show([queue(5,'Good',true,0,0,[disc(1,'DONE','verified'),disc(2,'DONE','done')])]);
  ck(!h.includes('All discs burned')&&h.includes('1 with no record of a read'),'3: no record of a read');
  h=await show([queue(9,'Read',true,0,0,[disc(1,'DONE','verified')])]);
  ck(h.includes('All discs burned ✓'),'3: all good');

  // 9 while waiting
  h=await show([queue(6,'Now',false,0,0,[disc(1,'VERIFYING','burning'),disc(2,'PENDING','pending')],{job_id:4})],
    [{id:4,kind:'burn',status:'RUNNING',label:'Burn next disc in Now — Close the tray to check this disc'}]);
  ck(h.includes('Close the tray to check this disc')&&h.includes('data-call="burnStopWait"'),'9: progress and Stop waiting');
  // two queues of one name: the job is the one the server names
  h=await show([queue(10,'Twin',false,1,0,[disc(1,'UNREAD','not_read',{can_check:true})],{job_id:6}),
    queue(11,'Twin',false,1,0,[disc(2,'UNREAD','not_read',{can_check:true})])],
    [{id:6,kind:'burn',status:'RUNNING',label:'Check a disc in Twin — Reading PKG back'}]);
  ck(count(h,'data-call="burnStopWait"')===1&&count(h,'data-call="burnCheckDlg"')===1,'9: one of two same-named queues is busy');
  h=await show([queue(7,'Again',false,1,0,[disc(1,'UNREAD','not_read',{can_check:true})],{job_id:5})],
    [{id:5,kind:'burn',status:'RUNNING',label:'Check a disc in Again — Reading PKG back'}]);
  ck(h.includes('Reading PKG back')&&h.includes('data-call="burnStopWait"'),'9: a check in progress');
  ck(!h.includes('data-call="burnCheckDlg"')&&!h.includes('data-call="burnAgain"'),'9: no second action while a check runs');
  jobs=[];__toasts.length=0;stopped=false;
  await burnStopWait(7);await tick();
  ck(__toasts.some(t=>t.text.includes('already being read')),'9: stopped:false: '+JSON.stringify(__toasts));

  // 10 help
  const help=HELP.burn[1];
  ck(!help.includes('green = done')&&help.includes('not read back')&&help.includes('Check this disc'),'10: help: '+help);

  // Check this disc: the named volume is preselected, and B1's question is used
  let asked=0;driveOffer=async()=>{asked++;return true};
  sent.length=0;
  await burnCheckDlg(1,2,'PKG-2',5);
  ck(__el('#vol').value==='5','check: the named volume is not preselected: '+__el('#vol').value);
  go();await tick();await tick();
  let p=sent.filter(x=>x.u==='/api/burnqueues/1/discs/2/check');
  ck(asked===1&&p.length===2&&p[1].body.volume_id===5&&p[1].body.confirm_drive===true,'check: asked '+asked+', sent '+JSON.stringify(p));
  sent.length=0;asked=0;
  await burnCheckDlg(1,7,'PKG-7',0);
  ck(__el('#vol').value==='none','check: with no volume of its own it stays where it is: '+__el('#vol').value);

  // Burn it again asks first
  sent.length=0;let q=[];globalThis.confirm=t=>{q.push(t);return false};
  await burnAgain(1,2,'PKG-2');await tick();
  ck(q.length===1&&sent.length===0,'again: a no sends nothing: '+JSON.stringify(sent));
  globalThis.confirm=()=>true;
  await burnAgain(1,2,'PKG-2');await tick();
  ck(sent.length===1&&sent[0].u==='/api/burnqueues/1/discs/2/again','again: '+JSON.stringify(sent));
  ck(![...q,h].some(t=>/safe to (delete|format)/i.test(t)),'no line says safe to delete or format');

  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})().catch(e=>{console.error('FAIL '+((e&&e.stack)||e));process.exit(1)});
`

func TestBurnPageUI_DiscStatesAndActions(t *testing.T) {
	runUIHarness(t, "burn_page_ui_harness.js", burnPageUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the Burn page in ui/index.html was NOT executed here.")
}

// 11: neither the settings placeholder nor the xorriso default button ejects.
func TestBurnPageUI_TheSuggestedCommandDoesNotEject(t *testing.T) {
	page, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(page), "-commit -eject"); n != 0 {
		t.Errorf("the page still suggests -eject %d time(s)", n)
	}
}
