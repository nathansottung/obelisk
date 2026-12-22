package main

// ui_warnings_review_test.go — the rules a review set for the three-line warning shape:
// a message says only what the code knows (no filler lines), Details is built whenever a line
// points to it, a path is never cut at a period inside it, a job that finished but was not
// recorded never invites a second run, and a success note is not shown as a failure.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const uiWarningsReviewAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const P=h=>({w1:(h.match(/<p class="w1">/g)||[]).length,w2:(h.match(/<p class="w2">/g)||[]).length,w3:(h.match(/<p class="w3">/g)||[]).length,det:(h.match(/<details/g)||[]).length});
const L=(h,k)=>{const m=h.match(new RegExp('<p class="'+k+'">(.*?)(?: <a |</p>)'));return m?m[1]:''};
const plain=h=>h.replace(/<[^>]*>/g,' ').replace(/&amp;/g,'&').replace(/\s+/g,' ').trim();

// M1: a one-sentence message is that sentence alone: no filler, no Details
let h=warnHtml('volume not found');
ck(P(h).w1===1&&P(h).w2===0&&P(h).w3===0&&P(h).det===0,'a one-sentence message shows alone: '+h);
// ...and a todo that points to Details never appears without a Details block
for(const m of ['archive not found','The disk is read-only. Data cannot be saved there.',{what:'The medium read without errors.',why:'It was not counted as verified.',todo:'Open Details to see the reason.'}]){
  h=warnHtml(m);ck(!(/Details/.test(L(h,'w3'))&&P(h).det===0),'a todo names Details with no Details block: '+h)}
ck(!/did not happen|fix the cause/.test(warnHtml('volume not found')),'the filler lines are gone');

// M2: a period inside a path is not a sentence end
for(const t of ['cannot open E:\\Backups\\v1.2. Release\\pkg.tar: access denied','C:\\Users\\you\\J. Smith\\x.tar']){
  h=warnHtml(t);ck(P(h).w1===1&&P(h).w2===0&&plain(L(h,'w1')).includes(t.split(' ').slice(-2).join(' ')),'a path was cut: '+h)}
// a split text always keeps its full text in Details
h=warnHtml('The disk is read-only. Data cannot be saved there. Choose another folder. More text follows here.');
ck(P(h).det===1&&h.includes('More text follows here.'),'split text keeps Details: '+h);

// M3: more verbs of instruction, and an "If ..., do this" sentence
ck(L(warnHtml('The drive is full. Copy the files elsewhere.'),'w3')==='Copy the files elsewhere.','copy is an instruction');
for(const v of ['Insert the disc.','Eject the tape.','Mount the volume.','Plug the drive in.','Re-verify the copy.'])
  ck(L(warnHtml('Something failed. '+v),'w3')===v,v+' is not taken as the todo');
ck(L(warnHtml('The copy is damaged. If it keeps failing, check the cable.'),'w3')==='If it keeps failing, check the cable.','an If ... instruction is the todo: '+warnHtml('The copy is damaged. If it keeps failing, check the cable.'));
ck(L(warnHtml('The copy is damaged. If it was moved, the catalog may be out of date.'),'w3')==='','an If sentence that is not an instruction is not a todo');
// order is kept: a todo before a later sentence leaves no why, and the later sentence folds into Details
h=warnHtml('Failed to read. Check the cable. The tape may be worn.');
ck(L(h,'w1')==='Failed to read.'&&L(h,'w2')===''&&L(h,'w3')==='Check the cable.'&&P(h).w2===0&&P(h).det===1&&h.includes('The tape may be worn.'),'the sentence order is kept: '+h);
// L-a: an instruction followed by an "If …, do this" is one todo
h=warnHtml('The copy is open elsewhere. Close the program and verify again. If it says the same, use Write to volume.');
ck(L(h,'w1')==='The copy is open elsewhere.'&&P(h).w2===0,'the first sentence is the what, with no why: '+h);
ck(L(h,'w3').startsWith('Close the program and verify again. If it says the same'),'the two instructions are one todo: '+h);
// M-a: "To get X, do this." is a todo; an initial or a path keeps the sentence whole; a clock time does not
ck(L(warnHtml('This copy failed its check. To get a whole copy, use Write to volume.'),'w3')==='To get a whole copy, use Write to volume.','a To …, do this sentence is the todo');
h=warnHtml('Saved at 15:04. Check the folder.');ck(L(h,'w1')==='Saved at 15:04.'&&L(h,'w3')==='Check the folder.','a clock time ends a sentence: '+h);
h=warnHtml('The backup is at D:\\b\\x.tar. Check it.');ck(L(h,'w1')==='The backup is at D:\\b\\x.tar.'&&L(h,'w3')==='Check it.','a path at the end of a sentence still ends it: '+h);
h=warnHtml('Opened C:\\Users\\you\\J. Smith\\x.tar. Check it.');ck(L(h,'w1')==='Opened C:\\Users\\you\\J. Smith\\x.tar.'&&L(h,'w3')==='Check it.','an initial inside a path keeps it whole: '+h);

// M5: only the page's own lines carry a link or markup, never a server body
const eb=new Error('x');eb.body={what:'A.',why:'B.',todo:'C.',link:{href:'javascript:alert(1)',text:'x'},extra:'<img src=x onerror=alert(1)>'};
h=warnHtml(eb);ck(!h.includes('javascript:')&&!h.includes('<img'),'a server body supplied a link or markup: '+h);
h=warnHtml({what:'A.',why:'B.',todo:'C.',link:{href:'#conflicts',text:'Open'}});ck(h.includes('href="#conflicts"'),'the page can still give a link');

// M6: a line that is shortened is kept whole in Details
const longLine='This is a very long line that says far more than eighteen words so that the clip must cut it short somewhere near the end of it all.';
h=warnHtml({what:'A.',why:longLine,todo:'C.'});ck(h.includes('…')&&P(h).det===1&&h.includes('near the end of it all.'),'a shortened line is not kept whole: '+h);

// H1: a job that finished but was not recorded never invites a second run
const ue=jobUnrecordedError({persist_error:'jobs.json unwritable'});
h=warnHtml(ue);
ck(L(h,'w1')==='The work finished, but it was not saved in the record.'&&L(h,'w2')==='The job board may not show it after a restart.'&&L(h,'w3')==='Do not run it again; the next job update saves it.','the unrecorded error lines: '+h);
ck(h.includes('jobs.json unwritable')&&P(h).det===1&&!/try again|did not happen/i.test(h),'the unrecorded error detail or invites a retry: '+h);

// M4: a failed check does not advise rewriting
__toasts.length=0;verifyToast({verify_ok:false,reason:'it does not match its manifest'});
ck(/right drive/.test(__toasts[0].text)&&!/write|rewrite/i.test(__toasts[0].text.replace(/it does not match its manifest/,'')),'verify failure advice: '+__toasts[0].text);
__toasts.length=0;verifyToast({verify_ok:false,reason:'The data does not match. Put the original disc back.'});
ck(/Put the original disc back\./.test(L(__toasts[0].html,'w3')),'the server\'s own next step is used: '+__toasts[0].html);

(async()=>{
  // H2: a success note is not a failure
  globalThis.confirm=()=>true;
  globalThis.__fetch=async()=>({status:200,ok:true,statusText:'OK',json:async()=>({note:'Token removed. It stays until restart.'}),text:async()=>'{}'});
  __toasts.length=0;await removeAuthToken();
  ck(__toasts.length>0&&__toasts.every(t=>!t.bad)&&/Token removed/.test(__toasts[0].text),'the token note was shown as a failure: '+JSON.stringify(__toasts));
  // L4: the token confirm matches the server
  let asked='';globalThis.confirm=m=>{asked=m;return false};await removeAuthToken();
  ck(/reachable from other machines/.test(asked),'the token confirm does not match the server: '+asked);
  // L4: the app-restore warning is red, the drive-key reason does not say it cannot be undone
  globalThis.__fetch=async()=>({status:200,ok:true,statusText:'OK',json:async()=>({}),text:async()=>'{}'});
  __el('#dlg').innerHTML='';appRestoreDlg();
  ck(/class="wbox inline" role="alert"/.test(__el('#dlg').innerHTML)&&!/wbox inline warn/.test(__el('#dlg').innerHTML.split('Backup file')[0]),'the app-restore box is not red: '+__el('#dlg').innerHTML.slice(0,400));
  console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');process.exit(__fail.length?1:0);
})();
`

func TestUI_WarningRulesFromReview(t *testing.T) {
	runUIHarness(t, "ui_warnings_review_harness.js", uiWarningsReviewAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the warning rules in ui/index.html were NOT executed here.")
}

func TestUI_ToastStackScrolls(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("ui", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, "#toast{")
	if i < 0 || !strings.Contains(s[i:i+260], "max-height:calc(100vh - 40px);overflow-y:auto") {
		t.Error("the toast stack must scroll inside the window: max-height:calc(100vh - 40px);overflow-y:auto")
	}
	if strings.Contains(s, "cannot be undone by Obelisk") {
		t.Error("the drive-key confirm must not say the change cannot be undone: there is a Clear option")
	}
}

// The restore notice's own texts: the "Next:" step is the third line, whatever the paths and times in the text.
func TestUI_RestoreNoticeNextStepIsTheThirdLine(t *testing.T) {
	when := time.Date(2026, 1, 2, 15, 4, 0, 0, time.Local)
	base := restoreNote{Backup: `C:\Users\you\J. Smith\obelisk-appbackup-2026.tar`, BackupMade: when.Format(time.RFC3339), Started: when, OldSaved: when.Add(-5 * time.Hour),
		PreRestoreDir: `C:\Users\you\J. Smith\.obelisk\pre-restore-20260102-1004`}
	var cases []string
	for _, left := range []string{"old", "partial", "done", "unsure", "unknown"} {
		n := base
		n.Left = left
		cases = append(cases, n.text())
	}
	js, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	runUIHarness(t, "ui_restore_notice_lines_harness.js", `
const __fail=[];const ck=(c,m)=>{if(!c)__fail.push(m)};
const L=(h,k)=>{const m=h.match(new RegExp('<p class="'+k+'">(.*?)(?: <a |</p>)'));return m?m[1].replace(/&amp;/g,'&'):''};
for(const text of `+string(js)+`){
  const next=text.match(/Next: (.*)$/)[1],want=next.charAt(0).toUpperCase()+next.slice(1);
  const h=warnHtml(text);
  ck(L(h,'w3')===want,'the Next: step is not the third line.\n want: '+want+'\n got:  '+L(h,'w3')+'\n in: '+text);
  ck(/[.…]$/.test(L(h,'w1'))&&!/Next:/.test(L(h,'w1')+L(h,'w2')),'the first lines hold the Next: step: '+h);
  ck(/<details/.test(h)&&h.includes('Next: '+next.slice(0,20)),'the whole notice is kept in Details');
}
console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');process.exit(__fail.length?1:0);
`, "SKIPPED, NOT PASSED: node is not on PATH, so the restore notice lines were NOT executed here.")
}
