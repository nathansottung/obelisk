//go:build !guionly

package main

// wording_ui_test.go — one set of words for the same thing. The page that lists
// archives is "Archives" everywhere a person reads it (the #vault link and the
// internal names stay); "how much to show" has one list, Guided / Standard /
// Everything, defined once; the restore button names the action; and an export is
// never called safe to email or print, because it lists file names.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// vaultInternal matches the spellings that are code, not words a person reads: the
// handler name, the hash and view key, and two example values in placeholders.
var vaultInternal = regexp.MustCompile(`vVault|'vault'|&#39;vault&#39;|#vault|\bvault:|vault-01|/mnt/vault/`)

func TestWording_NoVaultInUIText(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("ui", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(b), "\n") {
		rest := vaultInternal.ReplaceAllString(line, "")
		if strings.Contains(strings.ToLower(rest), "vault") {
			t.Errorf("ui/index.html:%d still says vault in text a person reads: %.160s", i+1, strings.TrimSpace(line))
		}
	}
	// the old link keeps working
	s := string(b)
	if !strings.Contains(s, "vault:vVault") {
		t.Error("the #vault hash must still open the Archives page")
	}
}

func TestWording_NoSafeToEmail(t *testing.T) {
	files := []string{"ui/index.html", "exports.go", "README.md", "docs/ARCHITECTURE.md",
		"docs/handbook/12-moving-to-a-new-computer.md"}
	for _, f := range files {
		b, err := os.ReadFile(filepath.FromSlash(f))
		if err != nil {
			t.Fatal(err)
		}
		low := strings.ToLower(string(b))
		for _, bad := range []string{"safe to email", "safe to print", "safe to hand"} {
			if strings.Contains(low, bad) {
				t.Errorf("%s says %q: exports list file names", f, bad)
			}
		}
	}
	if !strings.Contains(exportNoContentNote, "file names") || strings.Contains(exportNoContentNote, "Safe to") {
		t.Errorf("the note written into an export must say it lists file names: %q", exportNoContentNote)
	}
}

const wordingUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
globalThis.__fetch=async()=>({status:200,ok:true,statusText:'OK',json:async()=>({}),text:async()=>'{}'});
(async()=>{
  const names=['Guided','Standard','Everything'];
  const places={picker:modePicker(),settings:modeControl(),nav:navModeControl(),
    setup:SETUP_Q4.map(q=>q[1]).join('|')};
  for(const [where,h] of Object.entries(places)){
    for(const n of names)ck(h.includes(n),where+' must offer '+n+'; got: '+h.slice(0,300));
    ck(!/Essentials|>More<|>All<|Core journey only|no hand-holding|dense/.test(h),where+' still uses an old mode name or text');
  }
  ck(modeLabel('guided')==='Guided'&&modeLabel('standard')==='Standard'&&modeLabel('complete')==='Everything','modeLabel');
  // the one list: each description is the same wherever it is shown
  for(const m of UI_MODES){
    ck(modePicker().includes(esc(m[2]))&&modeControl().includes(esc(m[2]))&&navModeControl().includes(esc(m[2])),'description of '+m[1]+' differs between places');
    ck(SETUP_Q4.some(q=>q[0]===m[0]&&q[1]===m[1]&&q[2]===m[2]),'setup question differs for '+m[1]);
  }
  ck(UI_MODES.map(m=>m[0]).join()==='guided,standard,complete','the saved values stay guided, standard, complete');
  // the restore dialog
  restoreDlg(1,'PKG-1');
  const d=__el('#dlg').innerHTML;
  ck(d.includes('>Restore</button>'),'the restore dialog needs a Restore button; got: '+d.slice(-600));
  ck(!d.includes('par2 → decrypt → extract'),'the button must not name the steps');
  ck(d.includes('Repairs with par2 if needed, decrypts if encrypted, then unpacks.'),'one line says what Restore does');
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`

func TestWording_UIModesAndRestoreButton(t *testing.T) {
	runUIHarness(t, "wording_ui_harness.js", wordingUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the mode lists and the restore dialog in ui/index.html were NOT executed here.")
}
