package main

import "testing"

func TestVerifyCopyUIReportsAnUncreditedMatch(t *testing.T) {
	runUIHarness(t, "verify_copy_harness.js", `
const seen = [];
__el("#toast").append = node => seen.push([node.textContent, node.className === "bad"]);
vChunks = () => {};
(async () => {
  for (const [result, expected, failed] of [
    [{verify_ok:true, credited:1}, "Medium verified ✓", false],
    [{verify_ok:true, credited:0, not_credited:"The copy ID is unreadable."}, "Bytes match. No backup copy was credited. The copy ID is unreadable.", false],
    [{verify_ok:false, credited:0}, "Verify failed. The medium does not match the catalog.", true],
  ]) {
    __fetch = async () => ({ok:true, status:200, json:async()=>result, text:async()=>JSON.stringify(result)});
    await doVerify(1);
    const [message, isError] = seen.pop();
    if (message !== expected || isError !== failed) {
      throw new Error(JSON.stringify({message, isError, expected, failed}));
    }
  }
  console.log('PASS');
  process.exit(0);
})().catch(error => {console.error(error); process.exit(1)});
`, "node is unavailable, so the verify result UI did not run")
}
