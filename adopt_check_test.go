//go:build !guionly

package main

// adopt_check_test.go — an adopted copy earns credit only when its bytes were checked
// against something recorded when the package was made. The packages are the frozen
// ones, copied to a temp folder, so the formats are those older builds really wrote.

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	frozenPlainDir = "testdata/frozen/medium-v8-before-copy-id/drive/archive/FROZEN-PLAIN"
	frozenEncDir   = "testdata/frozen/catalog-v8-packages/medium/FROZEN-SINGLE"
	frozenTapes    = "testdata/frozen/catalog-v8-packages/tapes"
	frozenKeys     = "testdata/frozen/catalog-v8-packages/keystore.json"
)

type adoptFix struct {
	t     *testing.T
	app   *App
	coll  *Collection
	vol   *Volume
	mount string
}

// newAdoptFix is an app with an empty catalog, and with the fixtures' keys when asked.
func newAdoptFix(t *testing.T, withKey bool) *adoptFix {
	t.Helper()
	app, _ := newTestApp(t, nativeTools(t))
	if withKey {
		b, err := os.ReadFile(frozenKeys)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := app.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range cfg.KeystorePaths {
			if err := os.WriteFile(p, b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return &adoptFix{t: t, app: app, coll: app.Store.AddCollection("Found"),
		vol: app.Store.AddVolume(Volume{Label: "FOUND-1", Kind: "HDD"}), mount: t.TempDir()}
}

// put copies a package folder onto the medium, without the files drop matches, and
// returns the payload's path.
func (f *adoptFix) put(from string, drop func(string) bool) string {
	f.t.Helper()
	dir := filepath.Join(f.mount, filepath.Base(from))
	copyFolderFiles(f.t, from, dir, func(n string) bool { return drop == nil || !drop(n) })
	for _, ext := range []string{".tar", ".tar.gpg"} {
		if p := filepath.Join(dir, filepath.Base(from)+ext); fileExists(p) {
			return p
		}
	}
	f.t.Fatalf("no payload in %s", from)
	return ""
}

func isPar2(n string) bool     { return strings.HasSuffix(n, ".par2") }
func isManifest(n string) bool { return strings.Contains(n, ".manifest.json") }

func treeHashes(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		h, err := hashFileHex(p)
		out[p] = h
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// adopt runs an adoption and checks that it wrote nothing to the medium.
func (f *adoptFix) adopt() map[string]any {
	f.t.Helper()
	before := treeHashes(f.t, f.mount)
	res, err := f.app.AdoptMedia(f.mount, f.coll.ID, f.vol.ID, false, noProg)
	if err != nil {
		f.t.Fatalf("adopt: %v", err)
	}
	after := treeHashes(f.t, f.mount)
	if len(before) != len(after) {
		f.t.Fatalf("adopting changed the medium: %d files, then %d", len(before), len(after))
	}
	for p, h := range before {
		if after[p] != h {
			f.t.Fatalf("adopting changed %s", p)
		}
	}
	return res
}

func (f *adoptFix) pkg() *Chunk {
	f.t.Helper()
	all := f.app.Store.Chunks(0)
	if len(all) != 1 || len(all[0].Copies) != 1 {
		f.t.Fatalf("want one package with one copy, got %d package(s)", len(all))
	}
	return all[0]
}

// want checks the one adopted package's state in the summary, the record and the count.
func (f *adoptFix) want(res map[string]any, state string) (item map[string]any) {
	f.t.Helper()
	items := adoptedList(f.t, res, "adopted")
	if len(items) != 1 {
		f.t.Fatalf("adopted %d packages, want 1: %v", len(items), res)
	}
	item = items[0]
	c := f.pkg()
	cp := c.Copies[0]
	credited := 0
	if state == "verified" {
		credited = 1
	}
	if c.VerifiedCopyCount() != credited {
		f.t.Errorf("%s: %d verified copies on record, want %d", state, c.VerifiedCopyCount(), credited)
	}
	if (c.Status == StatusAdoptedVerified) != (state == "verified") {
		f.t.Errorf("%s: status %s", state, c.Status)
	}
	switch state {
	case "damaged":
		if cp.VerifyOK == nil || *cp.VerifyOK {
			f.t.Errorf("a damaged copy is not recorded as failed: %+v", cp)
		}
	case "not_verified":
		if cp.VerifyOK != nil || c.VerifyOK != nil || c.VerifiedAt != nil || cp.LastVerifiedAt != nil {
			f.t.Errorf("a copy nothing checked is recorded as checked: %+v", cp)
		}
	}
	if item["state"] != state {
		f.t.Errorf("state %v (%v), want %s", item["state"], item["reason"], state)
	}
	if r, _ := item["reason"].(string); r == "" {
		f.t.Error("no reason was given")
	}
	for _, k := range []string{"verified", "not_verified", "damaged"} {
		n := 0
		if k == state {
			n = 1
		}
		if res[k] != n {
			f.t.Errorf("the summary counts %v %s, want %d (%v)", res[k], k, n, res["summary"])
		}
	}
	for _, ev := range c.VerifyEvents {
		if ev.OK && !ev.Advisory && state != "verified" {
			f.t.Errorf("a passing check was logged: %+v", ev)
		}
	}
	return item
}

func TestAdoptCheck_States(t *testing.T) {
	none := func(string) bool { return false }
	both := func(n string) bool { return isPar2(n) || isManifest(n) }
	for _, tc := range []struct {
		name, from string
		key        bool
		drop       func(string) bool
		flip       bool
		state      string
		repairable any // checked when damaged
	}{
		{"plain good", frozenPlainDir, false, none, false, "verified", nil},
		{"plain damaged", frozenPlainDir, false, none, true, "damaged", true},
		{"plain, manifest only, good", frozenPlainDir, false, isPar2, false, "verified", nil},
		{"plain, manifest only, damaged", frozenPlainDir, false, isPar2, true, "damaged", false},
		{"plain, par2 only, good", frozenPlainDir, false, isManifest, false, "verified", nil},
		{"plain, par2 only, damaged", frozenPlainDir, false, isManifest, true, "damaged", true},
		{"plain, neither", frozenPlainDir, false, both, false, "not_verified", nil},
		{"plain, neither, damaged", frozenPlainDir, false, both, true, "not_verified", nil},
		{"encrypted good, key here", frozenEncDir, true, none, false, "verified", nil},
		{"encrypted damaged, key here", frozenEncDir, true, none, true, "damaged", true},
		{"encrypted, key here, no par2, good", frozenEncDir, true, isPar2, false, "verified", nil},
		{"encrypted, key here, no par2, damaged", frozenEncDir, true, isPar2, true, "damaged", false},
		{"encrypted good, no key", frozenEncDir, false, none, false, "verified", nil},
		{"encrypted damaged, no key", frozenEncDir, false, none, true, "damaged", true},
		{"encrypted, no key, no par2", frozenEncDir, false, isPar2, false, "not_verified", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdoptFix(t, tc.key)
			payload := f.put(tc.from, tc.drop)
			if tc.flip {
				flipByte(t, payload)
			}
			item := f.want(f.adopt(), tc.state)
			if tc.repairable != nil {
				if item["repairable"] != tc.repairable || f.pkg().Copies[0].Repairable != tc.repairable {
					t.Errorf("repairable: %v on record %v, want %v", item["repairable"], f.pkg().Copies[0].Repairable, tc.repairable)
				}
			}
			// A second run adds nothing, whatever the state.
			res := f.adopt()
			if n := len(adoptedList(t, res, "adopted")); n != 0 || len(f.app.Store.Chunks(0)) != 1 {
				t.Errorf("adopting again added %d package(s): %v", n, res)
			}
			// Verify without any change to the medium says the same.
			r, err := f.app.VerifyChunk(f.pkg().ID, "")
			if err != nil {
				t.Fatal(err)
			}
			if (r["credited"] == 1 && r["verify_ok"] == true) != (tc.state == "verified") || (f.pkg().VerifiedCopyCount() == 1) != (tc.state == "verified") {
				t.Errorf("verify after adopting %s: %v", tc.state, r)
			}
			if tc.state == "damaged" && r["verify_ok"] != false {
				t.Errorf("verify passed a damaged copy: %v", r)
			}
			if tc.state == "not_verified" && !strings.Contains(r["not_credited"].(string), "recorded when") {
				t.Errorf("verify does not say why it gave no credit: %v", r)
			}
		})
	}
}

// Bytes that are there but badly wrong: cut short, or damaged past repair.
func TestAdoptCheck_DamagePastRepair(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, nil)
	st, err := os.Stat(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(payload, make([]byte, st.Size()), 0o644); err != nil {
		t.Fatal(err)
	}
	if item := f.want(f.adopt(), "damaged"); item["repairable"] != false {
		t.Errorf("said par2 can repair it: %v", item)
	}
}

// A par2 set that protects some other file proves nothing about this one.
func TestAdoptCheck_Par2SetOfAnotherFileProvesNothing(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, isManifest)
	dir := filepath.Dir(payload)
	other := filepath.Join(dir, "other.bin")
	if err := os.WriteFile(other, []byte(strings.Repeat("another file\n", 500)), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range filesNamed(dir, false, "", ".par2") {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := runPar2Create(nativeTools(t)["par2"], "", 5, payload+".par2", other); err != nil {
		t.Fatal(err)
	}
	f.want(f.adopt(), "not_verified")
}

// A manifest and a par2 set that disagree settle nothing.
func TestAdoptCheck_ManifestOfAnotherBuild(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, nil)
	man := strings.TrimSuffix(payload, ".tar") + ".manifest.json"
	b, err := os.ReadFile(man)
	if err != nil {
		t.Fatal(err)
	}
	h, err := hashFileHex(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(man, []byte(strings.ReplaceAll(string(b), h, strings.Repeat("ab", 32))), 0o644); err != nil {
		t.Fatal(err)
	}
	f.want(f.adopt(), "not_verified")
}

// A damaged package whose manifest gives the true hash verifies once it is repaired,
// and a proof made when it was adopted still counts if the manifest is lost later.
func TestAdoptCheck_VerifyAfterTheMediumChanges(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, nil)
	flipByte(t, payload)
	f.want(f.adopt(), "damaged")
	flipByte(t, payload)
	wantVerifies(t, f.app, f.pkg().ID, "")

	f = newAdoptFix(t, false)
	payload = f.put(frozenPlainDir, nil)
	f.want(f.adopt(), "verified")
	for _, p := range filesNamed(filepath.Dir(payload), false, "", "") {
		if p != payload {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
	}
	wantVerifies(t, f.app, f.pkg().ID, "")
	flipByte(t, payload)
	if r, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil || r["verify_ok"] != false {
		t.Fatalf("new damage passed: %v %v", r, err)
	}
}

// A damaged copy of a package already on record is reported, and not added.
func TestAdoptCheck_DamagedCopyOfAKnownPackage(t *testing.T) {
	f := newAdoptFix(t, false)
	f.put(frozenPlainDir, nil)
	f.want(f.adopt(), "verified")
	f.mount = t.TempDir()
	flipByte(t, f.put(frozenPlainDir, nil))
	res := f.adopt()
	if res["damaged"] != 1 || len(adoptedList(t, res, "damaged_known")) != 1 {
		t.Fatalf("the damaged copy was not reported: %v", res)
	}
	if c := f.pkg(); c.VerifiedCopyCount() != 1 {
		t.Fatal("the good copy lost its credit")
	}
}

// A good medium found after a damaged one gives the package its first verified copy.
func TestAdoptCheck_GoodCopyAfterADamagedOne(t *testing.T) {
	f := newAdoptFix(t, false)
	flipByte(t, f.put(frozenPlainDir, nil))
	f.want(f.adopt(), "damaged")
	f.mount, f.vol = t.TempDir(), f.app.Store.AddVolume(Volume{Label: "FOUND-2", Kind: "HDD"})
	f.put(frozenPlainDir, nil)
	if res := f.adopt(); res["verified"] != 1 {
		t.Fatalf("the good copy was not added: %v", res)
	}
	all := f.app.Store.Chunks(0)
	if len(all) != 1 || len(all[0].Copies) != 2 || all[0].VerifiedCopyCount() != 1 || all[0].Status != StatusAdoptedVerified {
		t.Fatalf("want one package, two copies, one verified: %+v", all[0])
	}
}

// oldAdoption records a package exactly as adoption did before it checked anything.
func (f *adoptFix) oldAdoption(payload string) *Chunk {
	f.t.Helper()
	h, err := hashFileHex(payload)
	if err != nil {
		f.t.Fatal(err)
	}
	now, ok := time.Now().UTC().Add(-time.Hour), true
	name := filepath.Base(filepath.Dir(payload))
	c, err := f.app.Store.AddChunkErr(Chunk{CollectionID: f.coll.ID, Name: name, Status: StatusAdoptedVerified,
		MediaKind: "HDD", EncHash: h, Encrypted: strings.HasSuffix(payload, ".gpg"), HashAlg: "SHA256", Adopted: true,
		WrittenDest: filepath.Dir(payload), ListingUnknown: true, WrittenAt: &now, VerifiedAt: &now, VerifyOK: &ok,
		Copies: []Copy{{VolumeID: f.vol.ID, Path: filepath.Dir(payload), WrittenAt: &now, LastVerifiedAt: &now, VerifyOK: &ok, PayloadHash: h}}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.app.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: true, Path: payload, Note: "adopt: payload hashed"})
	return f.pkg()
}

// Packages adopted before the check keep their record until the user verifies them,
// and Verify, in both forms, then gives the true answer.
func TestAdoptCheck_VerifyOfAnOlderAdoption(t *testing.T) {
	for _, tc := range []struct {
		name     string
		drop     func(string) bool
		flip     bool
		ok       bool
		credited bool
	}{
		{"good", nil, false, true, true},
		{"damaged", nil, true, false, false},
		{"damaged, par2 only", isManifest, true, false, false},
		{"nothing to check it by", func(n string) bool { return isPar2(n) || isManifest(n) }, false, true, false},
	} {
		for _, campaign := range []bool{false, true} {
			t.Run(tc.name+map[bool]string{false: "", true: ", campaign"}[campaign], func(t *testing.T) {
				f := newAdoptFix(t, false)
				payload := f.put(frozenPlainDir, tc.drop)
				if tc.flip {
					flipByte(t, payload)
				}
				f.oldAdoption(payload)
				f.adopt()
				if f.pkg().VerifiedCopyCount() != 1 {
					t.Fatal("adopting again rewrote an older record")
				}
				if campaign {
					r, err := f.app.VerifyCampaign(f.mount, VerifyB, noProg)
					if err != nil {
						t.Fatal(err)
					}
					if (r["passed"] == 1) != tc.ok || (r["ok"] == 1) != tc.credited {
						t.Errorf("campaign: %v", r)
					}
				} else {
					r, err := f.app.VerifyChunk(f.pkg().ID, "")
					if err != nil {
						t.Fatal(err)
					}
					if r["verify_ok"] != tc.ok || (r["credited"] == 1 && tc.ok) != tc.credited {
						t.Errorf("verify: %v", r)
					}
				}
				if (f.pkg().VerifiedCopyCount() == 1) != tc.credited {
					t.Errorf("credit after verify: %+v", f.pkg().Copies)
				}
			})
		}
	}
}

// A package adopted damaged, with no manifest to give its true hash, is repaired on its
// medium. Verify says the file changed, and adopting again records it as verified.
func TestAdoptCheck_RepairedWithOnlyAPar2Set(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, isManifest)
	flipByte(t, payload)
	f.want(f.adopt(), "damaged")
	flipByte(t, payload)
	r, err := f.app.VerifyChunk(f.pkg().ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if reason, _ := r["reason"].(string); r["verify_ok"] != false || !strings.Contains(reason, "adopt this medium again") {
		t.Fatalf("verify of a repaired payload: %v", r)
	}
	if res := f.adopt(); res["verified"] != 1 {
		t.Fatalf("the repaired package was not adopted as verified: %v", res)
	}
}

func TestAdoptCheck_Spanned(t *testing.T) {
	// One tape of a set cannot be adopted, and the refusal says why.
	f := newAdoptFix(t, false)
	if _, err := f.app.AdoptMedia(filepath.Join(frozenTapes, "tape00"), f.coll.ID, f.vol.ID, false, noProg); err == nil || !strings.Contains(err.Error(), "spanned") {
		t.Errorf("one tape of a set: %v", err)
	}
	for _, flip := range []bool{false, true} {
		f := newAdoptFix(t, false)
		dir := filepath.Join(f.mount, "FROZEN-SPANNED")
		var joined []byte
		for _, tape := range []string{"tape00", "tape01", "tape02", "tape03"} {
			from := filepath.Join(frozenTapes, tape, "FROZEN-SPANNED")
			copyFolderFiles(t, from, dir, isPar2)
			for _, seg := range filesNamed(from, false, "FROZEN-SPANNED.seg", "") {
				b, err := os.ReadFile(seg)
				if err != nil {
					t.Fatal(err)
				}
				joined = append(joined, b...)
			}
		}
		payload := filepath.Join(dir, "FROZEN-SPANNED.tar.gpg")
		if err := os.WriteFile(payload, joined, 0o644); err != nil {
			t.Fatal(err)
		}
		state := "verified"
		if flip {
			flipByte(t, payload)
			state = "damaged"
		}
		f.want(f.adopt(), state)
	}
}

const adoptResultUI = `
const __fail=[];const ck=(c,m)=>{if(!c)__fail.push(m)};
const job=r=>({id:1,status:'COMPLETED',kind:'adopt',label:'Adopt',result:r});
const bad=job({verified:1,not_verified:1,damaged:1,damaged_known:[],adopted:[
  {name:'GOOD',state:'verified',reason:'it matches the hash in its manifest'},
  {name:'UNKNOWN',state:'not_verified',reason:'no manifest'},
  {name:'BROKEN',state:'damaged',reason:'it does not match'}]});
const row=jobArtifact(bad);
ck(row.includes('verified: 1')&&row.includes('not verified: 1')&&row.includes('DAMAGED: 1'),'the three counts must show; got '+row);
ck(row.includes('BROKEN')&&row.includes('UNKNOWN')&&!row.includes('GOOD'),'only the packages without credit are named; got '+row);
ck(jobStampText(bad)==='CHECK FAILED','damage found must not read COMPLETED; got '+jobStampText(bad));
ck(jobStampText(job({verified:1,not_verified:0,damaged:0,adopted:[]}))==='COMPLETED','a clean adoption is COMPLETED');
ck(rail({status:'WRITTEN',verify_ok:false,copies:[{}]}).includes('NOT VERIFIED'),'an unproven copy is not a failed one');
ck(rail({status:'WRITTEN',verify_ok:false,copies:[{verify_ok:false}]}).includes('MEDIA CHECK FAILED'),'a damaged copy is a failed one');
verifyToast({verify_ok:true,credited:0,not_credited:'nothing recorded'});
ck(__toasts.some(t=>t.text.includes('not counted')&&t.text.includes('nothing recorded')),'a verify without credit must say so; got '+JSON.stringify(__toasts));
if(__fail.length){console.error('FAIL: '+__fail.join(' | '));process.exit(1)}
console.log('PASS');process.exit(0);
`

func TestAdoptCheck_UIShowsWhatWasProven(t *testing.T) {
	runUIHarness(t, "adopt_result_ui.js", adoptResultUI,
		"SKIPPED, NOT PASSED: node is not on PATH, so the page's adoption result was not run.")
}
