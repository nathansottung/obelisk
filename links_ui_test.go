package main

import "testing"

// The Back up changes preview shows what was left out, with something to copy or
// without, and does not count "0 file(s)" when only left-out files remain.
func TestUI_BackUpPreviewShowsWhatIsLeftOut(t *testing.T) {
	runUIHarness(t, "bc_preview_harness.js", `
const fails=[];
const ck=(cond,msg)=>{if(!cond)fails.push(msg)};
const warnings=['1 file(s) were left out: C:\\photos\\<b>&.jpg'];
const shown='1 file(s) were left out: C:\\photos\\&lt;b&gt;&amp;.jpg';
const only=bcPreviewHTML({already_current:false,files:0,bytes:0,files_left_out:1,warnings,mode:'mirror'});
ck(only.includes('Nothing new to back up.'),'only left out: '+only);
ck(!only.includes('file(s)</b>')&&!only.includes('<b>0</b>')&&!only.includes('No files to copy'),'only left out counts nothing: '+only);
ck(only.includes(shown),'only left out, no warning: '+only);
const some=bcPreviewHTML({already_current:false,files:2,bytes:10,files_left_out:1,warnings,mode:'mirror'});
ck(some.includes('<b>2</b>')&&some.includes(shown),'with files to copy: '+some);
const none=bcPreviewHTML({already_current:true,files:0,bytes:0,mode:'mirror'});
ck(none.includes('No files to copy'),'nothing to do: '+none);
const unread=bcPreviewHTML({already_current:true,files:0,bytes:0,warnings,mode:'mirror'});
ck(unread.includes('No files to copy')&&unread.includes(shown),'nothing to do, with a warning: '+unread);
if(fails.length){console.error('FAIL '+fails.join('\n'));process.exit(1)}
console.log('PASS');process.exit(0);
`, "SKIPPED, NOT PASSED: node is not on PATH, so the Back up changes preview was not run")
}
