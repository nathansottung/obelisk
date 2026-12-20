//go:build !guionly

package main

import "testing"

const restorePathsAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
const __posts=[];
globalThis.__fetch=async(u,o)=>{
  if(o&&o.method==='POST')__posts.push({u,b:o.body?JSON.parse(o.body):null});
  return {status:200,ok:true,statusText:'OK',json:async()=>({}),text:async()=>'{}'};
};
(async()=>{
  restoreGate=async()=>true;
  restoreDlg(7,'P');
  __el('#d2').value='C:\\out';
  __el('#d3').value='photos/a.jpg\r\n\n  photos/b c.jpg  \nphotos/d.jpg';
  __el('#d1').value='';
  await dlgGo();
  const p=__posts.find(x=>x.u.includes('/api/chunks/7/restore'));
  ck(p,'restore was not sent');
  const m=p&&p.b.members;
  ck(JSON.stringify(m)===JSON.stringify(['photos/a.jpg','photos/b c.jpg','photos/d.jpg']),'one path per line, blanks dropped; got '+JSON.stringify(m));
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestRestoreUI_OnlyThesePathsOnePerLine(t *testing.T) {
	runUIHarness(t, "restore_paths_harness.js", restorePathsAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the restore dialog was NOT executed here.")
}
