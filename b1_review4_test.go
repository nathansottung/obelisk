//go:build !guionly

package main

// b1_review4_test.go: a replacement stopped part way, the burn check of an empty folder,
// the adopt check, a first drive read that fails, and the yes of the Adopt drive window.
// No test probes a real disk.

import (
	"errors"
	"path/filepath"
	"testing"
)

// However far a replacement got before the app stopped, the catalog never holds the new
// drive beside a copy that still has full credit, and Detect again finishes the job.
func TestDriveReplace_StoppedPartWay(t *testing.T) {
	for writes := 0; writes < 3; writes++ {
		t.Run(itoa(writes)+" writes get through", func(t *testing.T) {
			u, id := onDrive(t, "mirror")
			app := u.s.app
			rc1Folders(t, map[string]rc1Drive{u.dest: {"SER-A", "PART-A"}})
			*id = DeviceIdentity{Serial: "SER-A", Partition: "PART-A"}
			left := writes
			app.Store.mu.Lock()
			app.Store.failSave = func() error {
				if left > 0 {
					left--
					return nil
				}
				return errors.New("stopped here")
			}
			app.Store.mu.Unlock()
			detect(u, u.dest, true)
			_ = app.Store.Close() // the seam still refuses: nothing more reaches the disk
			s, err := openTestStore(t, app.DataDir)
			if err != nil {
				t.Fatal(err)
			}
			app.Store = s
			u.vol = s.Volume(u.vol.ID)
			_, marked := u.marked(t)
			if u.vol.Serial == "SER-A" && marked != 1 {
				t.Errorf("the new drive is on record and the copy keeps full credit")
			}
			if m := detect(u, u.dest, true); u.s.status(m) != 200 {
				t.Fatalf("detect again: %v", m)
			}
			if _, marked = u.marked(t); s.Volume(u.vol.ID).Serial != "SER-A" || marked != 1 {
				t.Errorf("detect again did not finish: %q, %d marked", s.Volume(u.vol.ID).Serial, marked)
			}
		})
	}
}

// A verify folder that is an empty mount folder on a data drive does not stop a burn.
func TestDriveCases_BurnEmptyMountOnADataDrive(t *testing.T) {
	r := newRewritable(t, true)
	r.app.Store.AddVolume(Volume{Label: "Passport B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
	mounted := false
	rc1Identity(t, func(p string) (string, string) {
		switch {
		case !rc1Under(p, r.disc):
			return "SER-SYSTEM", "PART-SYSTEM"
		case mounted:
			return "", ""
		}
		return "SER-B", "PART-B"
	})
	r.program = func() error {
		copyFolderFiles(t, r.app.Store.Chunk(r.c.ID).StagedDir, r.disc, all)
		mounted = true
		return nil
	}
	if _, err := r.burn(t, named("DISC-A")); err != nil || r.count() != 1 {
		t.Errorf("burn: %v, %d copies", err, r.count())
	}
}

// The check before a new volume is made refuses what adopting would refuse.
func TestDriveAdopt_CheckRefusesWhatAdoptRefuses(t *testing.T) {
	rc1QuietDestinations(t)
	s := newIT(t)
	loose := s.app.Store.AddCollectionKind("Loose", ArchiveSourceless)
	sourced := s.app.Store.AddCollection("Sourced")
	src := t.TempDir()
	rc1Folders(t, map[string]rc1Drive{src: {"SER-A", "PART-A"}})
	for _, x := range []struct {
		name string
		id   int
		path string
		want int
	}{
		{"no such archive", 999, src, 404},
		{"a sourced archive", sourced.ID, src, 400},
		{"no such folder", loose.ID, filepath.Join(src, "nope"), 400},
		{"all right", loose.ID, src, 200},
	} {
		m := s.obj("POST", "/api/collections/"+itoa(x.id)+"/adopt-folder/check",
			map[string]any{"path": x.path, "new_volume": map[string]any{"label": "New", "kind": "HDD"}})
		if s.status(m) != x.want {
			t.Errorf("%s: %d, want %d: %v", x.name, s.status(m), x.want, m)
		}
	}
	if len(s.app.Store.Chunks(0)) != 0 {
		t.Error("the check made something")
	}
}

// A first read that returns nothing is "can't tell", not a swapped drive: the mirror is
// checked, the mark stays and no drive is learned from it.
func TestDriveCheck_FirstReadFails(t *testing.T) {
	for _, how := range []string{"campaign", "mirror"} {
		for _, x := range []struct {
			name, serial, part, later string
			skipped                   int
		}{
			{"the volume's drive", "SER-A", "PART-A", "SER-A", 0},
			{"a volume with no identity", "", "", "SER-A", 0},
			{"another volume's drive", "SER-A", "PART-A", "SER-B", map[string]int{"campaign": 0, "mirror": 1}[how]},
		} {
			t.Run(how+"/"+x.name, func(t *testing.T) {
				app := dockApp(t)
				a := app.Store.AddVolume(Volume{Label: "A", Kind: "HDD"})
				app.Store.AddVolume(Volume{Label: "B", Kind: "HDD", Serial: "SER-B", PartitionID: "PART-B"})
				src, d := t.TempDir(), t.TempDir()
				writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
				co := app.Store.AddCollection("C")
				if _, _, err := app.ScanFolder(co.ID, src, noProgMirror); err != nil {
					t.Fatal(err)
				}
				rc1Folders(t, map[string]rc1Drive{d: {}})
				if _, err := app.MirrorToVolume(co.ID, nil, d, a.ID, 0, "", noProgMirror); err != nil {
					t.Fatal(err)
				}
				a.Serial, a.PartitionID = x.serial, x.part
				app.Store.UpdateVolume(a)
				c := app.Store.Chunks(0)[0]
				app.Store.SetCopyDriveMark(c, a.ID, d, true)
				serials, parts := 0, 0
				rc1Identity(t, func(string) (string, string) { return "", "" })
				later := rc1Drive{x.later, "PART-" + x.later[4:]}
				driveSerialAt = func(p string) string {
					if !rc1Under(p, d) {
						return "SER-SYSTEM"
					}
					if serials++; serials == 1 {
						return ""
					}
					return later.serial
				}
				partitionIDAt = func(p string) string {
					if !rc1Under(p, d) {
						return "PART-SYSTEM"
					}
					if parts++; parts == 1 {
						return ""
					}
					return later.part
				}
				var res map[string]any
				var err error
				if how == "campaign" {
					res, err = app.VerifyCampaign(d, VerifyB, noProg)
				} else {
					res, err = app.VerifyMirrorVolume(a.ID, d, VerifyB, noProg)
				}
				if err != nil {
					t.Fatal(err)
				}
				if n, _ := res["unreadable"].(int); n != x.skipped {
					t.Errorf("%d not checked, want %d: %v", n, x.skipped, res)
				}
				if !app.Store.Chunks(0)[0].Copies[0].DriveUnconfirmed {
					t.Error("the mark was cleared")
				}
				if v := app.Store.Volume(a.ID); v.Serial != x.serial || v.PartitionID != x.part {
					t.Errorf("the volume's drive changed: %q %q", v.Serial, v.PartitionID)
				}
			})
		}
	}
}

const driveAdoptYesUIAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
const tick=()=>new Promise(r=>setTimeout(r,30));
const sent=[];let failLocation=false,failVolume=false;
globalThis.__fetch=async(u,o)=>{
  const method=(o&&o.method)||'GET',body=o&&o.body?JSON.parse(o.body):{};
  const reply=(status,out)=>({status,ok:status<300,statusText:'',json:async()=>out,text:async()=>JSON.stringify(out)});
  if(method==='POST')sent.push({u,body});
  if(u==='/api/volumes'&&method==='GET')return reply(200,[{volume:{id:5,label:'Old'}}]);
  if(u==='/api/volumes')return failVolume?reply(500,{error:'x'}):reply(200,{volume:{id:7}});
  if(u==='/api/volumes/7/location')return failLocation?reply(500,{error:'x'}):reply(200,{});
  if(u==='/api/locations')return reply(200,[{id:3,name:'Shelf'}]);
  if(u.startsWith('/api/collections/1/adopt-folder'))return body.confirm_drive?reply(200,{job_id:1}):reply(409,{code:'drive_unconfirmed',error:'x',what:'w',why:'w',todo:'t'});
  return reply(200,{});
};
let asked=0;driveOffer=async()=>{asked++;return true};
const adopts=()=>sent.filter(x=>x.u==='/api/collections/1/adopt-folder');
const open=async()=>{sent.length=0;asked=0;await adoptFolderDlg(1,'A');
  __el('#afpath').value='C:/old';__el('#afvol').value='new';__el('#afkind').value='HDD';__el('#afvlabel').value='One';__el('#afvloc').value='3'};
const click=async()=>{go();await tick();await tick()};
(async()=>{
  // the yes holds for the same folder and volume on a retry
  await open();failLocation=true;await click();failLocation=false;await click();
  ck(asked===1&&adopts().length===1&&adopts()[0].body.confirm_drive===true,'same folder: asked '+asked+' '+JSON.stringify(adopts()));
  // another folder is asked about again
  await open();failLocation=true;await click();failLocation=false;__el('#afpath').value='D:/other';await click();
  ck(asked===2&&adopts()[0]&&!adopts()[0].body.confirm_drive,'other folder: asked '+asked+' '+JSON.stringify(adopts()));
  // so is another volume
  await open();failVolume=true;await click();failVolume=false;__el('#afvol').value='5';await click();
  ck(asked===2&&adopts()[0]&&!adopts()[0].body.confirm_drive,'other volume: asked '+asked+' '+JSON.stringify(adopts()));
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})().catch(e=>{console.error('FAIL '+((e&&e.stack)||e));process.exit(1)});
`

func TestDriveConfirmUI_AdoptYesIsForOneFolderAndVolume(t *testing.T) {
	runUIHarness(t, "drive_adopt_yes_ui_harness.js", driveAdoptYesUIAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the Adopt drive window in ui/index.html was NOT executed here.")
}
