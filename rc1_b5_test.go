//go:build !guionly

package main

// rc1_b5_test.go: disc names and sizes on Windows.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var discLabelShape = regexp.MustCompile(`^[A-Z0-9_]+$`).MatchString

func TestB5DiscLabel(t *testing.T) {
	// A plain name that fits is used as it is.
	for _, n := range []string{"PHOTOS-c0001", "My \"Disc\" & 1; $(x)", strings.Repeat("a", 24) + "-inc0001"} {
		if l := discLabel(n); l != n {
			t.Errorf("label of %q is %q", n, l)
		}
	}
	long := "A-Very-Long-Archive-Name"
	names := []string{long + "-inc10001", long + "-inc10002", "MIRROR-" + long + "-V1-root-aaaaaa",
		"MIRROR-" + long + "-V1-root-bbbbbb", "Photos-été-c0001", "Photos-èté-c0001", strings.Repeat("é", 40)}
	seen := map[string]string{}
	for _, n := range names {
		l := discLabel(n)
		if len(l) > 32 || !discLabelShape(l) {
			t.Errorf("label %q of %q is not up to 32 of A-Z 0-9 _", l, n)
		}
		if l != discLabel(n) {
			t.Errorf("label of %q changes between calls", n)
		}
		if seen[l] != "" {
			t.Errorf("%q and %q share the label %q", seen[l], n, l)
		}
		seen[l] = n
		for _, cmd := range []string{xorrisoBurnCommand, imgburnBurnCommand} {
			if _, err := burnArgv(cmd, `C:\stage`, l); err != nil {
				t.Errorf("label %q refused: %v", l, err)
			}
		}
	}
	if l := discLabel(long + "-inc10001"); !strings.Contains(l, "INC10001") {
		t.Errorf("label %q lost the package number", l)
	}
}

// A file of 300 x 64 MiB, the big disc of docs/INTERNAL-TEST.md, plans as one BD-R 25.
func TestB5BigFilePlansAsOneDisc(t *testing.T) {
	app := newSetupApp(t)
	coll := app.Store.AddCollectionKind("Big Test", ArchiveSourced)
	fo := app.Store.AddFolder(coll.ID, t.TempDir())
	app.Store.UpsertFile(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: "big.bin", SizeBytes: 300 * 64 << 20})
	res, err := app.Plan(coll.ID, "BD-R25", 0, 10, false, "")
	if err != nil {
		t.Fatal(err)
	}
	chunks := app.Store.Chunks(coll.ID)
	if len(chunks) != 1 || chunks[0].MediaKind != "BD-R25" || chunks[0].Spanned {
		t.Fatalf("planned %d packages: %+v", len(chunks), res)
	}
}

func TestB5SetupLinksTheSuggestedBurner(t *testing.T) {
	prev := burnGOOS
	t.Cleanup(func() { burnGOOS = prev })
	for goos, want := range map[string]string{"windows": "https://www.imgburn.com/", "linux": "https://www.gnu.org/software/xorriso/"} {
		burnGOOS = goos
		if r := requirementFor(TargetOptical); r.LinkURL != want {
			t.Errorf("%s: setup links %s", goos, r.LinkURL)
		}
		if r, _ := configResponse(Config{}, nil)["optical_requirement"].(SetupRequirement); r.LinkURL != want {
			t.Errorf("%s: the target choice links %s", goos, r.LinkURL)
		}
	}
}

const b5UIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
const suggestion='"C:\\\\ImgBurn.exe" /SRC "{SRC}"';
let note='NOTE-ABOUT-THE-SAVED-COMMAND';
let queues=null;
globalThis.__fetch=async(u,o)=>{
  const out=u==='/api/config'?{config:{burn_command:'xorriso -map {SRC} / -commit'},burn_suggestion:suggestion,burn_note:note,
      optical_requirement:{target:'optical',label:'Blu-ray / DVD',need:'n',link_text:'Install ImgBurn',link_url:'https://www.imgburn.com/'}}
    :u==='/api/burnqueues'&&(o&&o.method)==='POST'?{name:'Q',discs:[1],left_out:['SPAN-A']}
    :u==='/api/collections'?[]
    :u==='/api/burnqueues'?queues||[{id:1,name:'Q',media_kind:'BD-R25',discs:[{chunk_id:7,status:'PENDING',result:'pending',can_check:false,label:'LABEL_7'}]}]
    :u==='/api/chunks'?[{id:7,name:'PKG-7',data_bytes:1}]
    :u.startsWith('/api/chunks/')?{copies:[]}
    :u==='/api/volumes'||u==='/api/jobs'||u==='/api/profiles'?[]:u==='/api/integrity'?{presets:[{name:'ARCHIVAL'}],effective:{preset:'ARCHIVAL'}}:{};
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)};
};
(async()=>{
  location.hash='#settings';await vSettings();
  let h=__el('#view').innerHTML;
  ck(h.includes('id="burnnote"')&&h.includes(note),'settings shows the note');
  ck(h.includes('data-cmd="'+esc(suggestion)+'"')&&h.includes('Use the suggested command'),'the button carries the suggestion');
  ck(h.includes('placeholder="'+esc(suggestion)+'"'),'the placeholder is the suggestion');
  ck(h.includes('E: is only an example'),'settings says to change the drive letter');
  location.hash='#burn';await vBurn();
  h=__el('#view').innerHTML;
  ck(h.includes(note),'the burn page shows the note');
  ck(h.includes('disc label <span class="mono">LABEL_7</span>'),'the next disc shows its label: '+h);
  await burnNextDlg(1,'PKG-7',7);
  ck((__el('#dlg').innerHTML+'').includes('LABEL_7'),'the burn dialog shows the label');
  const split=(chunk_id,status,result,can_check)=>({chunk_id,status,result,can_check,split:true,detail:''});
  queues=[{id:2,name:'Old',media_kind:'BD-R25',all_done:true,failed:1,discs:[split(7,'FAILED','split',false)]},
    {id:3,name:'Unread',media_kind:'BD-R25',discs:[split(7,'UNREAD','not_read',true),split(7,'FAILED','burn_failed',true)]}];
  await vBurn();h=__el('#view').innerHTML;
  ck(h.includes('PKG-7 can&#39;t be burned to a disc yet')||h.includes("PKG-7 can't be burned to a disc yet"),'a split disc says why: '+h);
  ck(!h.includes('Retry')&&!h.includes('Burn it again')&&!h.includes('data-call="burnAgain"'),'no dead end offered: '+h);
  ck(h.includes('data-call="burnCheckDlg"'),'it can still be checked');
  ck(h.includes('Packages split into parts were not burned'),'the finished queue says so');
  let go;dlg=(x,f)=>{go=f};
  await burnQueueDlg();await go();
  ck(__toasts.some(t=>t.text.includes('SPAN-A')&&t.text.includes('split into parts')&&!t.text.includes('larger disc size')),'the toast names what was left out: '+JSON.stringify(__toasts.slice(-2)));
  const segs=st=>[{index:1,status:st},{index:2,status:'PENDING',par2:true}];
  for(const st of ['STAGED','WRITTEN','VERIFIED'])ck(actions({id:9,name:'S',spanned:true,staged_dir:'x',status:st,segments:segs('PENDING'),copies:[]}).includes('spanWriteDlg'),'parts still to write can be written, status '+st);
  ck(!actions({id:9,name:'S',spanned:true,staged_dir:'x',status:'VERIFIED',segments:[{index:1,status:'VERIFIED'}],copies:[]}).includes('spanWriteDlg'),'nothing left to write, no button');
  for(const st of ['PLANNED','BUILDING','FAILED'])ck(!actions({id:9,name:'S',spanned:true,staged_dir:'x',status:st,segments:segs('PENDING'),copies:[]}).includes('spanWriteDlg'),'not built, no button: '+st);
  note='';location.hash='#settings';await vSettings();
  ck(!__el('#view').innerHTML.includes('id="burnnote"'),'no note, no box');
  await startSetup(true);_setup.step=3;_setup.backup_targets=['optical'];renderSetup();
  ck(__el('#view').innerHTML.includes('https://www.imgburn.com/'),'the target choice links the burner of the server');
  console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
  process.exit(__fail.length?1:0);
})().catch(e=>{console.error('FAIL '+((e&&e.stack)||e));process.exit(1)});
`

func TestB5BurnerUI(t *testing.T) {
	runUIHarness(t, "b5_burner_ui_harness.js", b5UIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the disc burner parts of ui/index.html were NOT executed here.")
}

func TestB5SuggestedCommandPerPlatform(t *testing.T) {
	prev := burnGOOS
	t.Cleanup(func() { burnGOOS = prev })
	for goos, prog := range map[string]string{"windows": "ImgBurn.exe", "linux": "xorriso", "darwin": "xorriso"} {
		burnGOOS = goos
		cmd := suggestedBurnCommand()
		argv, err := burnArgv(cmd, `C:\stage dir\PKG`, "PKG_1")
		if err != nil {
			t.Fatalf("%s: suggested command refused: %v", goos, err)
		}
		if got := burnProgramName(argv[0]); got != prog {
			t.Errorf("%s: suggests %q, want %s", goos, got, prog)
		}
		if note := burnCommandNote(cmd); note != "" {
			t.Errorf("%s: the suggested command is warned about: %s", goos, note)
		}
		at := func(a string) int { return slices.Index(argv, a) }
		if prog == "xorriso" {
			if i := at("-joliet"); i < 0 || argv[i+1] != "on" || i > at("-map") {
				t.Errorf("%s: no -joliet on before -map: %q", goos, argv)
			}
		} else if i := at("/FILESYSTEM"); i < 0 || argv[i+1] != "UDF" {
			t.Errorf("%s: no /FILESYSTEM UDF: %q", goos, argv)
		}
		resp := configResponse(Config{}, nil)
		if resp["burn_suggestion"] != cmd {
			t.Errorf("%s: the config answer suggests %v", goos, resp["burn_suggestion"])
		}
	}
}

func TestB5OldSavedCommandIsNotedNotChanged(t *testing.T) {
	for _, old := range []string{
		`xorriso -outdev /dev/sr0 -volid "{LABEL}" -blank as_needed -map "{SRC}" / -commit`,
		`"C:\Program Files (x86)\ImgBurn\ImgBurn.exe" /MODE BUILD /BUILDOUTPUTMODE DEVICE /BUILDINPUTMODE STANDARD /DEST E: /SRC "{SRC}" /VOLUMELABEL "{LABEL}" /START /CLOSESUCCESS /NOIMAGEDETAILS`,
	} {
		resp := configResponse(Config{BurnCommand: old}, nil)
		if note, _ := resp["burn_note"].(string); note == "" {
			t.Errorf("no note for %s", old)
		}
		if resp["config"].(Config).BurnCommand != old {
			t.Errorf("the saved command was changed: %s", old)
		}
	}
	for _, ok := range []string{"", "not a command (", `growisofs -Z /dev/sr0 -R -J -udf -V "{LABEL}" "{SRC}"`} {
		if note := burnCommandNote(ok); note != "" {
			t.Errorf("%q noted: %s", ok, note)
		}
	}
}

// The commands in the documents are the ones Obelisk suggests.
func TestB5DocumentedCommandsMatch(t *testing.T) {
	for file, cmds := range map[string][]string{
		"README.md":                            {xorrisoBurnCommand, imgburnBurnCommand},
		"docs/handbook/06-discs-and-drives.md": {xorrisoBurnCommand, imgburnBurnCommand},
		"docs/INTERNAL-TEST.md":                {imgburnBurnCommand},
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// INTERNAL-TEST names the tester's own drive letter.
		text := strings.ReplaceAll(string(b), "/DEST Y:", "/DEST E:")
		for _, c := range cmds {
			if !strings.Contains(text, c) {
				t.Errorf("%s does not give the suggested command %s", file, c)
			}
		}
	}
}

func b5BurnSetup(t *testing.T, name string) (*App, int) {
	t.Helper()
	app, qid, _ := burnSetupForTest(t, name)
	cfg := mustConfig(t, app)
	cfg.BurnCommand = xorrisoBurnCommand
	if err := writeConfigForTest(app, cfg); err != nil {
		t.Fatal(err)
	}
	return app, qid
}

// A long package name is burned under its short label.
func TestB5BurnUsesTheDiscLabel(t *testing.T) {
	name := "A-Very-Long-Archive-Name-inc10001"
	app, qid := b5BurnSetup(t, name)
	var got []string
	prev := runBurnProgram
	runBurnProgram = func(argv []string) error { got = argv; return errStopBurnForTest }
	t.Cleanup(func() { runBurnProgram = prev })
	_, _ = app.BurnNextOn(qid, BurnVolume{}, func(float64, string) {})
	i := slices.Index(got, "-volid")
	if i < 0 || got[i+1] != discLabel(name) || got[i+1] == name {
		t.Fatalf("burned with %q, want -volid %s", got, discLabel(name))
	}
}

// A package split into parts is neither queued nor burned.
func TestB5SpannedPackageIsNotBurned(t *testing.T) {
	app, qid := b5BurnSetup(t, "SPAN-c0001")
	c := app.Store.Chunks(0)[0]
	c.Spanned = true
	app.Store.UpdateChunk(c)
	ran := false
	prev := runBurnProgram
	runBurnProgram = func([]string) error { ran = true; return errStopBurnForTest }
	t.Cleanup(func() { runBurnProgram = prev })
	_, err := app.BurnNextOn(qid, BurnVolume{}, func(float64, string) {})
	if ran || err == nil || refusalBody(err)["todo"] == "" {
		t.Fatalf("a queued spanned package: burner ran=%v, err=%v", ran, err)
	}
	if d := app.Store.BurnQueue(qid).Discs[0]; d.Status != "FAILED" || !strings.Contains(d.Detail, "parts") {
		t.Errorf("the disc says %s %q", d.Status, d.Detail)
	}

	app2 := newSetupApp(t)
	app2.Store.AddChunk(Chunk{Name: "SPAN", Status: "STAGED", MediaKind: "BD-R25", Spanned: true})
	if _, err := app2.CreateBurnQueue(0, "BD-R25", ""); err == nil || refusalBody(err)["todo"] == "" {
		t.Errorf("only a spanned package: %v", err)
	}
	app2.Store.AddChunk(Chunk{Name: "WHOLE", Status: "STAGED", MediaKind: "BD-R25"})
	if q, err := app2.CreateBurnQueue(0, "BD-R25", ""); err != nil || len(q.Discs) != 1 {
		t.Errorf("the spanned one should be left out: %v %v", q, err)
	}
	if n := app2.spannedLeftOut(0, "BD-R25"); len(n) != 1 || n[0] != "SPAN" {
		t.Errorf("left out %v, want SPAN", n)
	}
	mux := http.NewServeMux()
	api(mux, app2)
	app2.Store.AddChunk(Chunk{Name: "WHOLE-2", Status: "STAGED", MediaKind: "BD-R25"})
	app2.Store.AddChunk(Chunk{Name: "WHOLE-3", Status: "STAGED", MediaKind: "BD-R50"})
	app2.Store.AddChunk(Chunk{Name: "SPAN-50", Status: "STAGED", MediaKind: "BD-R50", Spanned: true})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/burnqueues", strings.NewReader(`{"media_kind":"BD-R50"}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"left_out":["SPAN-50"]`) {
		t.Errorf("POST answered %d %s", w.Code, w.Body)
	}
}

// The advice must work: planning again finds nothing, writing the parts does.
func TestB5SplitAdvice(t *testing.T) {
	for _, names := range [][]string{{"ONE"}, {"ONE", "TWO"}} {
		body := refusalBody(refusalSpannedBurn(names...))
		all := body["what"] + body["why"] + body["todo"]
		if strings.Contains(all, "larger disc size") || !strings.Contains(body["todo"], "Write next segment") || !strings.Contains(body["todo"], "from the start") {
			t.Errorf("advice: %q", all)
		}
		want := "ONE"
		if len(names) > 1 {
			want = "These packages"
		}
		if !strings.Contains(body["what"], want) {
			t.Errorf("what: %q", body["what"])
		}
	}
}

// A split package queued by an earlier version: no dead end, and nothing is lost.
func TestB5SpannedDiscFromAnOlderQueue(t *testing.T) {
	app, qid := b5BurnSetup(t, "SPAN-c0001")
	c := app.Store.Chunks(0)[0]
	c.Spanned = true
	app.Store.UpdateChunk(c)
	q := app.Store.BurnQueue(qid)
	d := q.Discs[0]
	view := func() (BurnQueueView, BurnDiscView) {
		v := app.BurnQueueViews()[0]
		return v, v.Discs[0]
	}
	at := time.Now().UTC()

	// refused once: finished, not retried
	if _, err := app.BurnNextOn(qid, BurnVolume{}, func(float64, string) {}); err == nil {
		t.Fatal("burned")
	}
	if n, err := app.ResetBurnQueue(qid); err != nil || n != 0 {
		t.Errorf("Retry put back %d, %v", n, err)
	}
	if v, dv := view(); !v.AllDone || dv.Result != "split" || !dv.Split {
		t.Errorf("after the refusal: all done %v, %+v", v.AllDone, dv)
	}

	// an unread disc cannot be set to burn again, and can still be checked
	d.Status, d.Detail, d.BurnedAt = discUnread, "not read", &at
	if err := app.BurnDiscAgain(qid, c.ID); err == nil || refusalBody(err)["todo"] == "" {
		t.Errorf("burn again: %v", err)
	}
	if _, dv := view(); dv.Status != discUnread || !dv.CanCheck || dv.BurnedAt == nil {
		t.Errorf("after burn again: %+v", dv)
	}

	// one an earlier version already set to burn again keeps its burn
	d.Status, d.Detail, d.BurnedAt = "PENDING", burnAgainDetail, &at
	if _, err := app.BurnNextOn(qid, BurnVolume{}, func(float64, string) {}); err == nil {
		t.Fatal("burned")
	}
	if _, dv := view(); dv.Status != discUnread || !dv.CanCheck || dv.BurnedAt == nil || !dv.BurnedAt.Equal(at) {
		t.Errorf("the earlier burn was lost: %+v", dv)
	}
}

// A split disc, whatever its state, does not hold its queue's other packages back
// from a new queue.
func TestB5SpannedDiscDoesNotHoldAQueueOpen(t *testing.T) {
	app := newSetupApp(t)
	split := app.Store.AddChunk(Chunk{Name: "SPAN", Status: "STAGED", MediaKind: "BD-R25", Spanned: true})
	whole := app.Store.AddChunk(Chunk{Name: "WHOLE", Status: "STAGED", MediaKind: "BD-R25"})
	for _, st := range []string{"FAILED", "PENDING", discUnread} {
		q := app.Store.AddBurnQueue(BurnQueue{Name: "old", MediaKind: "BD-R25", Discs: []*BurnDisc{
			{ChunkID: split.ID, Status: st}, {ChunkID: whole.ID, Status: "DONE"}}})
		if app.Store.ChunksInOpenBurnQueues()[whole.ID] {
			t.Errorf("a split disc that is %s holds the queue open", st)
		}
		q.Discs[1].Status = "PENDING"
		if !app.Store.ChunksInOpenBurnQueues()[whole.ID] {
			t.Errorf("an ordinary disc still to burn must hold the queue open (split disc %s)", st)
		}
		q.Discs[1].Status = "DONE"
	}
	if q, err := app.CreateBurnQueue(0, "BD-R25", ""); err != nil || len(q.Discs) != 1 {
		t.Errorf("a second disc of the ordinary package: %v %v", q, err)
	}
}

func TestB5BurnCommandNoteCases(t *testing.T) {
	prev := burnGOOS
	t.Cleanup(func() { burnGOOS = prev })
	burnGOOS = "linux"
	img := imgburnBurnCommand
	for cmd, noted := range map[string]bool{
		"xorriso -outdev /dev/sr0 -JOLIET ON -map {SRC} / -commit":             false,
		"xorriso -outdev /dev/sr0 -joliet on -joliet off -map {SRC} / -commit": true,
		"xorriso -outdev /dev/sr0 -joliet off -joliet on -map {SRC} / -commit": false,
		"xorriso -as cdrecord -v dev=/dev/sr0 {SRC}":                           false,
		img: false,
		strings.Replace(img, `/FILESYSTEM "UDF"`, `/FILESYSTEM "ISO9660 + UDF"`, 1): false,
		strings.Replace(img, `/FILESYSTEM "UDF"`, `/FILESYSTEM "ISO9660"`, 1):       true,
		strings.Replace(img, " /ROOTFOLDER YES", "", 1):                             true,
		strings.Replace(img, "/ROOTFOLDER YES", "/ROOTFOLDER NO", 1):                false,
	} {
		if got := burnCommandNote(cmd) != ""; got != noted {
			t.Errorf("noted=%v, want %v: %s", got, noted, cmd)
		}
	}
	if !strings.Contains(img, " /ROOTFOLDER YES ") {
		t.Error("the suggested ImgBurn command does not answer the root folder question")
	}
	old := "xorriso -outdev E: -map {SRC} / -commit"
	if strings.Contains(burnCommandNote(old), "ImgBurn") {
		t.Error("ImgBurn named away from Windows")
	}
	burnGOOS = "windows"
	if !strings.Contains(burnCommandNote(old), "ImgBurn, a different program") {
		t.Errorf("on Windows: %s", burnCommandNote(old))
	}
}

func TestB5ToolsDoNotCallXorrisoTheWindowsDefault(t *testing.T) {
	prev := burnGOOS
	t.Cleanup(func() { burnGOOS = prev })
	burnGOOS = "windows"
	if d := xorrisoAdds(); strings.Contains(d, "default") || !strings.Contains(d, "ImgBurn") {
		t.Error(d)
	}
}
