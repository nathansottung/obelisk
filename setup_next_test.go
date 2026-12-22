package main

import "testing"

// The status lamp reads "ready" without keystores when encryption is not in use,
// and keeps today's red state when it is.
func TestPreflightReady_Table(t *testing.T) {
	cases := []struct {
		name                        string
		tar, par2, gpg, inUse, ksOK bool
		want                        bool
	}{
		{"no encryption, tar and par2", true, true, false, false, false, true},
		{"no encryption, gpg present, no keystores", true, true, true, false, false, true},
		{"no encryption, par2 missing", true, false, true, false, false, false},
		{"no encryption, tar missing", false, true, true, false, false, false},
		{"encryption in use, all present", true, true, true, true, true, true},
		{"encryption in use, keystore missing or disagreeing", true, true, true, true, false, false},
		{"encryption in use, gpg missing", true, true, false, true, true, false},
	}
	for _, c := range cases {
		if got := preflightReady(c.tar, c.par2, c.gpg, c.inUse, c.ksOK); got != c.want {
			t.Errorf("%s: ready=%v, want %v", c.name, got, c.want)
		}
	}
}

func TestPreflight_EncryptionInUse(t *testing.T) {
	app := newHomeApp(t)
	pf := app.computePreflight()
	if pf["encryption_in_use"] != false {
		t.Fatalf("a fresh app does not use encryption: %v", pf["encryption_in_use"])
	}
	if ok, _ := pf["ok"].(bool); ok {
		t.Fatal(`"ok" keeps its meaning: it is false without keystores`)
	}
	if _, has := pf["ready"].(bool); !has {
		t.Fatal(`preflight has no "ready"`)
	}

	// A key on record means encryption is in use, with no keystore configured.
	app.Store.AddKeyMeta(KeyMeta{Ref: "key-1", Fingerprint: "ABCD"})
	if pf := app.computePreflight(); pf["encryption_in_use"] != true || pf["ready"] != false {
		t.Fatalf("a recorded key: in_use=%v ready=%v, want true/false", pf["encryption_in_use"], pf["ready"])
	}
}

func TestPreflight_EncryptedPackageMeansInUse(t *testing.T) {
	app := newHomeApp(t)
	coll := app.Store.AddCollection("A")
	app.Store.AddChunk(Chunk{Name: "P1", CollectionID: coll.ID, Status: "STAGED", Encrypted: true, MediaKind: "HDD", HashAlg: "SHA256"})
	if pf := app.computePreflight(); pf["encryption_in_use"] != true {
		t.Fatalf("an encrypted package means encryption is in use: %v", pf["encryption_in_use"])
	}
}

// The light facts the checklist needs, without the whole Home overview.
func TestSetupFacts_Light(t *testing.T) {
	app := newHomeApp(t)
	f := app.setupFacts()
	if !f.Empty || f.Archives != 0 || f.Scanned || f.Packages != 0 || f.Built || f.VerifiedCopy {
		t.Fatalf("fresh catalog: %+v", f)
	}
	coll := app.Store.AddCollection("A")
	if f = app.setupFacts(); f.Empty || f.Archives != 1 || f.Scanned {
		t.Fatalf("an archive with no scan: %+v", f)
	}
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.jpg": "AAA"})
	if _, _, err := app.ScanFolder(coll.ID, src, func(float64, string) {}); err != nil {
		t.Fatal(err)
	}
	if f = app.setupFacts(); !f.Scanned {
		t.Fatalf("a scanned archive: %+v", f)
	}
	ch := app.Store.AddChunk(Chunk{Name: "P1", CollectionID: coll.ID, Status: "STAGED", MediaKind: "HDD", HashAlg: "SHA256"})
	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1"})
	app.Store.RecordCopy(ch, vol.ID, "/x/P1", true)
	if f = app.setupFacts(); !f.VerifiedCopy || !f.Built || f.Packages != 1 {
		t.Fatalf("a verified package: %+v", f)
	}
}

// Home says whether a backup has been verified, so the checklist can stay until then.
func TestHome_SetupFacts(t *testing.T) {
	app := newHomeApp(t)
	coll := app.Store.AddCollection("A")
	d := testValue(app.HomeOverview(nil))
	if d.Setup.VerifiedCopy || d.Setup.Built || d.Setup.Packages != 0 {
		t.Fatalf("nothing built yet: %+v", d.Setup)
	}

	ch := app.Store.AddChunk(Chunk{Name: "P1", CollectionID: coll.ID, Status: "STAGED", MediaKind: "HDD", HashAlg: "SHA256"})
	d = testValue(app.HomeOverview(nil))
	if d.Setup.VerifiedCopy || !d.Setup.Built || d.Setup.Packages != 1 {
		t.Fatalf("a staged build is not a verified copy: %+v", d.Setup)
	}

	vol := app.Store.AddVolume(Volume{Label: "V", Kind: "HDD", Serial: "S1"})
	app.Store.RecordCopy(ch, vol.ID, "/x/P1", false)
	if d = testValue(app.HomeOverview(nil)); d.Setup.VerifiedCopy {
		t.Fatalf("a copy that failed its check is not verified: %+v", d.Setup)
	}
	app.Store.RecordCopy(ch, vol.ID, "/x/P1", true)
	if d = testValue(app.HomeOverview(nil)); !d.Setup.VerifiedCopy {
		t.Fatalf("a copy that passed its check is verified: %+v", d.Setup)
	}
}

const uiSetupGoAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
const pre={tar:{ok:false},par2:{ok:true},gpg:{ok:true},keystores:{ok:false}};
const f={archives:0,scanned:false,packages:0,built:false,verified_copy:false};
const {items}=setupSteps({staging_dir:''},pre,f,null);
const by=t=>items.find(i=>i[0]===t);
const tools=by('Install the tools'),stg=by('Set a staging folder');
ck(tools&&tools[4]==='Go to tools'&&tools[7]==='toolsbox','tools step: '+JSON.stringify(tools&&[tools[3],tools[4],tools[7]]));
ck(stg&&stg[4]==='Go to staging folder'&&stg[7]==='st','staging step: '+JSON.stringify(stg&&[stg[3],stg[4],stg[7]]));
// The button runs setupGo with the page and the field.
ck(typeof setupGo==='function','setupGo is missing');
// A step on Settings, seen from Settings, scrolls to and focuses its field.
let focused=null,scrolled=0;
const field=__el('#st');
field.setAttribute=()=>{};field.scrollIntoView=()=>{scrolled++};field.focus=()=>{focused='st'};
location.hash='#settings';
(async()=>{
  if(typeof setupGo==='function'){setupGo('settings','st');await new Promise(r=>setTimeout(r,50));}
  ck(focused==='st'&&scrolled>0,'the field was not scrolled to and focused');
  console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
  process.exit(__fail.length?1:0);
})();
`

func TestSetupUI_StepsOnSettingsGoToTheirField(t *testing.T) {
	runUIHarness(t, "setup_go_ui_harness.js", uiSetupGoAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so ui/index.html's setup steps were NOT executed here.")
}

// "Planned" counts only packages planned here for an archive that is still active:
// not mirrors, not packages adopted from a drive, and not those of a removed archive.
func TestSetupFacts_PlannedCountsOnlyPlannedPackages(t *testing.T) {
	app := newHomeApp(t)
	coll := app.Store.AddCollection("A")
	gone := app.Store.AddCollection("B")
	app.Store.AddChunk(Chunk{Name: "mirror", CollectionID: coll.ID, Status: "WRITTEN", Mirror: true, HashAlg: "SHA256"})
	app.Store.AddChunk(Chunk{Name: "adopted", CollectionID: coll.ID, Status: "ADOPTED-VERIFIED", Adopted: true, HashAlg: "SHA256"})
	app.Store.AddChunk(Chunk{Name: "orphan", CollectionID: 99999, Status: "PLANNED", HashAlg: "SHA256"})
	app.Store.AddChunk(Chunk{Name: "ofgone", CollectionID: gone.ID, Status: "PLANNED", HashAlg: "SHA256"})
	if _, err := app.Store.RemoveCollection(gone.ID); err != nil {
		t.Fatal(err)
	}
	if f := app.setupFacts(); f.Planned != 0 || f.Packages != 4 {
		t.Fatalf("mirrors, adopted, orphaned and removed packages must not count as planned: %+v", f)
	}
	app.Store.AddChunk(Chunk{Name: "P1", CollectionID: coll.ID, Status: "PLANNED", HashAlg: "SHA256"})
	if f := app.setupFacts(); f.Planned != 1 {
		t.Fatalf("a planned package counts: %+v", f)
	}
}
