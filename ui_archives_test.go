//go:build !guionly

package main

// ui_archives_test.go — the Archives page, run from the REAL ui/index.html script
// through the same harness as the other UI tests: file search comes first and says
// what it searches, and the copies explanation is built from the profile's own numbers.

import "testing"

const archivesUIAssertions = `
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
const P=(n,k,o)=>({required_copies:n,required_distinct_media_kinds:k,required_offsite_copies:o});
(async()=>{
  // ---- search is the first thing on the page, above exports and the list ----------
  __routes={'GET /api/collections':[{id:1,name:'Family',files:3,bytes:30,chunks:1,kind:'SOURCED'}],
    'GET /api/chunks':[],'GET /api/config':{config:{}}};
  await vVault();
  const h=__el('#view').innerHTML;
  const s=h.indexOf('Find a file'),e=h.indexOf('Portable exports'),l=h.indexOf('<h2>Archives</h2>'),n=h.indexOf('New archive name');
  ck(s>=0&&e>s&&l>s&&n>s,'the file search must come before the export panel, the new-archive box and the list; got positions '+[s,e,l,n]);
  ck(h.includes('also finds files on drives that are not plugged in'),'one line must say what the search covers');

  // ---- 3-2-1: every number comes from the profile --------------------------------
  let t=copiesWhy(P(3,2,1));
  ck(t.includes('3 verified copies')&&t.includes('of at least 2 kinds')&&t.includes('loss of any 2')&&t.includes('With at least 1 in a location marked offsite')&&t.includes('fire or theft'),'3-2-1: '+t);
  ck(t.includes('does not check where the medium is'),'offsite is the location setting, not a checked fact: '+t);
  // ---- two copies, none offsite: survives one drive, and says fire is not covered -
  t=copiesWhy(P(2,1,0));
  ck(t.includes('2 verified copies')&&t.includes('one drive failing')&&t.includes('None needs to be offsite')&&t.includes('can still lose them all'),'2 copies: '+t);
  ck(!t.includes('marked offsite'),'no offsite promise when none is required: '+t);
  // ---- a custom profile ------------------------------------------------------------
  t=copiesWhy(P(5,3,2));
  ck(t.includes('5 verified copies')&&t.includes('at least 3 kinds')&&t.includes('loss of any 4')&&t.includes('With at least 2 in a location'),'custom: '+t);
  // ---- one copy, and no copies --------------------------------------------------------
  t=copiesWhy(P(1,1,0));
  ck(t.includes('data is gone')&&!t.includes('survive'),'one copy: '+t);
  ck(copiesWhy(P(0,0,0))==='','no copies required says nothing');
  // ---- only a count (the global goal): nothing is said about offsite ----------------
  t=copiesWhy({required_copies:2});
  ck(t.includes('one drive failing')&&!/offsite|fire|theft/.test(t),'count only: '+t);
  // the explanation follows the chosen profile in the assign dialog
  window._profs=[{id:'a',name:'A',...P(2,1,0)},{id:'b',name:'B',...P(3,2,1)}];
  ck(profWhy('b').includes('3 verified copies')&&profWhy('zzz')==='','profWhy picks the profile by id');

  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestArchivesUI_SearchFirstAndCopiesExplained(t *testing.T) {
	runUIHarness(t, "archives_ui_harness.js", archivesUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so ui/index.html's Archives page was NOT executed here.")
}
