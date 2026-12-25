//go:build !guionly

package main

// rc1_b5_test.go: disc names and sizes on Windows.

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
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

// A 20 GiB file, the big disc of docs/INTERNAL-TEST.md, plans as one BD-R 25.
func TestB5BigFilePlansAsOneDisc(t *testing.T) {
	app := newSetupApp(t)
	coll := app.Store.AddCollectionKind("Big Test", ArchiveSourced)
	fo := app.Store.AddFolder(coll.ID, t.TempDir())
	app.Store.UpsertFile(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: "big.bin", SizeBytes: 320 * 64 << 20})
	res, err := app.Plan(coll.ID, "BD-R25", 0, 10, false, "")
	if err != nil {
		t.Fatal(err)
	}
	chunks := app.Store.Chunks(coll.ID)
	if len(chunks) != 1 || chunks[0].MediaKind != "BD-R25" {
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
globalThis.__fetch=async(u)=>{
  const out=u==='/api/config'?{config:{burn_command:'xorriso -map {SRC} / -commit'},burn_suggestion:suggestion,burn_note:note,
      optical_requirement:{target:'optical',label:'Blu-ray / DVD',need:'n',link_text:'Install ImgBurn',link_url:'https://www.imgburn.com/'}}
    :u==='/api/burnqueues'?[{id:1,name:'Q',media_kind:'BD-R25',discs:[{chunk_id:7,status:'PENDING',result:'pending',can_check:false,label:'LABEL_7'}]}]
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
  location.hash='#burn';await vBurn();
  h=__el('#view').innerHTML;
  ck(h.includes(note),'the burn page shows the note');
  ck(h.includes('disc label <span class="mono">LABEL_7</span>'),'the next disc shows its label: '+h);
  await burnNextDlg(1,'PKG-7',7);
  ck((__el('#dlg').innerHTML+'').includes('LABEL_7'),'the burn dialog shows the label');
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
