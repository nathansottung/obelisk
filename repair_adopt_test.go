//go:build !guionly

package main

// Where the check of repair files meets what adopting a package proves, and what a
// restore and the page say of both.

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// checkBoth runs Verify medium and Verify a medium, and hands each result to see.
func (f *adoptFix) checkBoth(see func(how string, r map[string]any)) {
	f.t.Helper()
	r, err := f.app.VerifyChunk(f.pkg().ID, f.mount)
	if err != nil {
		f.t.Fatal(err)
	}
	see("verify", r)
	res, err := f.app.VerifyCampaign(f.mount, VerifyB, noProg)
	if err != nil {
		f.t.Fatal(err)
	}
	row := res["results"].([]map[string]any)[0]
	row["verify_ok"] = row["ok"]
	see("campaign", row)
}

// The data decides whether an adopted copy counts. Its repair files are not on record, so
// what is wrong with them is never judged, and adoption and Verify agree.
func TestRepairAdopt_DataIsJudgedRepairFilesAreNot(t *testing.T) {
	missing := func(t *testing.T, p string) { removeAllOf(t, par2In(t, filepath.Dir(p))[1]) }
	badPar2 := func(t *testing.T, p string) { flipByte(t, par2In(t, filepath.Dir(p))[1]) }
	badData := func(t *testing.T, p string) { flipByte(t, p) }
	for _, tc := range []struct {
		name  string
		spoil []func(*testing.T, string)
		good  bool
	}{
		{"nothing wrong", nil, true},
		{"a repair file missing", []func(*testing.T, string){missing}, true},
		{"bad repair files", []func(*testing.T, string){badPar2}, true},
		{"bad data", []func(*testing.T, string){badData}, false},
		{"bad data and a repair file missing", []func(*testing.T, string){badData, missing}, false},
		{"bad data and bad repair files", []func(*testing.T, string){badData, badPar2}, false},
	} {
		for _, how := range []string{"spoiled before adoption", "spoiled after adoption", "adopted before the check"} {
			t.Run(tc.name+" "+how, func(t *testing.T) {
				f := newAdoptFix(t, false)
				payload := f.put(frozenPlainDir, nil)
				spoil := func() {
					for _, s := range tc.spoil {
						s(t, payload)
					}
				}
				var res map[string]any
				switch how {
				case "spoiled before adoption":
					spoil()
					res = f.adopt()
					f.want(res, map[bool]string{true: "verified", false: "damaged"}[tc.good], true)
				case "spoiled after adoption":
					res = f.adopt()
					f.want(res, "verified", true)
					spoil()
				default:
					spoil()
					f.oldAdoption(payload)
				}
				if tc.good && res != nil && adoptedList(t, res, "adopted")[0]["repair_files"] != repairUnrecorded {
					t.Errorf("the adoption does not say that repair files are not on record: %v", res)
				}
				if rec := repairRecord(f.pkg().Copies[0].Sidecars); len(rec) != 0 {
					t.Errorf("adoption recorded repair files it cannot vouch for: %v", rec)
				}
				f.checkBoth(func(how string, r map[string]any) {
					c := f.pkg()
					if r["verify_ok"] != tc.good || r["payload_ok"] != tc.good || (c.VerifiedCopyCount() == 1) != tc.good || c.Copies[0].repairFilesLost() {
						t.Errorf("%s: %v, %d verified", how, r, c.VerifiedCopyCount())
					}
					msg, _ := r["message"].(string)
					if tc.good {
						if r["repair_files"] != repairUnrecorded || !strings.Contains(msg, "Warning") || r["reason"] != "" {
							t.Errorf("%s of good data: %v", how, r)
						}
					} else if r["repair_files"] != nil || msg != "" || r["reason"] == "" {
						t.Errorf("%s of bad data speaks of its repair files: %v", how, r)
					}
				})
			})
		}
	}
}

// Data that nothing can prove earns no credit, and nothing is said of its repair files.
func TestRepairAdopt_UnprovenData(t *testing.T) {
	f := newAdoptFix(t, false)
	f.put(frozenPlainDir, dropRecords)
	f.want(f.adopt(), "not_verified", true)
	f.checkBoth(func(how string, r map[string]any) {
		if r["verify_ok"] != true || r["payload_ok"] != true || r["credited"] != 0 || r["repair_files"] != nil || r["message"] != nil || r["reason"] == "" {
			t.Errorf("%s: %v", how, r)
		}
		if cp := f.pkg().Copies[0]; cp.VerifyOK != nil || cp.repairFilesLost() {
			t.Errorf("%s: %+v", how, cp)
		}
	})
}

// A drive known by its serial and partition keeps its adopted copy's credit at another
// letter with a repair file missing. One that is not known changes no record.
func TestRepairAdopt_MovedDrive(t *testing.T) {
	wasP, wasS := partitionIDAt, driveSerialAt
	defer func() { partitionIDAt, driveSerialAt = wasP, wasS }()
	partitionIDAt, driveSerialAt = func(string) string { return "gpt:one" }, func(string) string { return "SER1" }
	for _, known := range []bool{true, false} {
		f := newAdoptFix(t, false)
		if known {
			f.vol = f.app.Store.AddVolume(Volume{Label: "FOUND-9", Kind: "HDD", Serial: "SER1", PartitionID: "gpt:one"})
		}
		f.put(frozenPlainDir, nil)
		f.want(f.adopt(), "verified", true)
		if known { // adopting put the test machine's own drive on it
			f.vol.Serial, f.vol.PartitionID = "SER1", "gpt:one"
			f.app.Store.UpdateVolume(f.vol)
		}
		was := f.pkg().Copies[0].Path
		f.moved(filepath.Join(t.TempDir(), "new"))
		now := filepath.Join(f.mount, "FROZEN-PLAIN")
		removeAllOf(t, par2In(t, now)[1])
		f.checkBoth(func(how string, r map[string]any) {
			cp := f.pkg().Copies[0]
			if f.pkg().VerifiedCopyCount() != 1 || cp.repairFilesLost() || (normPath(cp.Path) == normPath(now)) != known {
				t.Errorf("known=%v %s: %+v", known, how, cp)
			}
			if _, says := r["message"]; says != known || strings.Contains(fmt.Sprint(r["reason"]), was) == known {
				t.Errorf("known=%v %s: %v", known, how, r)
			}
		})
	}
}

// The way on for an unknown drive is given once, with what the repair files lack.
func TestRepairAdopt_TheWayOnIsSaidOnce(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	res := map[string]any{"reason": noCopyRead + ". Connect it at X again"}
	app.addRepairResult(res, repairCheck{State: repairMissing, Missing: []string{"A.par2"}}, &Chunk{Name: "A", Adopted: true}, true, 0, nil)
	if msg := fmt.Sprint(res["message"]); res["reason"] != "" || !strings.HasSuffix(msg, "Connect it at X again.") || strings.Count(strings.ToLower(msg), noCopyRead) != 0 && strings.Count(msg, "Connect it") != 1 {
		t.Errorf("%v", res)
	}
}

// An old copy that fails for another reason is not said to count.
func TestRepairAdopt_AnOldCopyWithoutItsManifest(t *testing.T) {
	app, c, medium, dir := oldPackage(t)
	dropFiles(t, dir, isManifest)
	r, err := app.VerifyChunk(c.ID, medium)
	if err != nil || r["verify_ok"] != false || strings.Contains(fmt.Sprint(r["message"]), "still counts") {
		t.Errorf("%v %v", r, err)
	}
}

// A copy that lost its repair files holds good data: it restores, and is not called
// damaged. The same holds for a new copy of an adopted package, which has them on record.
func TestRepairAdopt_RestoreOfACopyThatLostThem(t *testing.T) {
	for _, index := range []bool{true, false} {
		t.Run(fmt.Sprintf("native index=%v", index), func(t *testing.T) {
			app, _ := newTestApp(t, nativeTools(t))
			c, medium, body := copiedPackage(t, app, "LOST-RESTORE")
			files := par2In(t, filepath.Join(medium, c.Name))
			if index {
				files = files[:1]
			} else {
				files = files[1:]
			}
			removeAllOf(t, files...)
			if _, err := app.VerifyChunk(c.ID, medium); err != nil {
				t.Fatal(err)
			}
			wantRepairLost(t, app, c.ID)
			out := t.TempDir()
			res, err := app.RestoreChunk(c.ID, medium, out, nil, noProg)
			if err != nil || strings.Contains(fmt.Sprint(res["warnings"]), "damaged") {
				t.Fatalf("%v %v", res, err)
			}
			found := false
			for _, content := range folderContent(t, out) {
				found = found || content == string(body)
			}
			if !found {
				t.Error("the restored data is not right")
			}
		})
	}
	t.Run("adopted, written again", func(t *testing.T) {
		f := newAdoptFix(t, false)
		f.put(frozenPlainDir, nil)
		f.want(f.adopt(), "verified", true)
		id := f.pkg().ID
		if _, err := f.app.RefillStaging(id, f.vol.ID, "", noProg); err != nil {
			t.Fatal(err)
		}
		medium := t.TempDir()
		vol := f.app.Store.AddVolume(Volume{Label: "NEW", Kind: "HDD"})
		if _, err := f.app.WriteChunk(id, medium, 0, 0, 0, vol.ID, noProg); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(medium, "FROZEN-PLAIN")
		if len(repairRecord(f.app.Store.Chunk(id).Copies[1].Sidecars)) < 2 {
			t.Fatal("the new copy has no repair files on record")
		}
		removeAllOf(t, par2In(t, dir)[1])
		r, err := f.app.VerifyChunk(id, medium)
		c := f.app.Store.Chunk(id)
		if err != nil || r["verify_ok"] != false || r["repair_files"] != repairMissing || r["reason"] != "" || !c.Copies[1].repairFilesLost() || c.VerifiedCopyCount() != 1 {
			t.Fatalf("%v %v %+v", r, err, c.Copies)
		}
		if foundDamaged(c) {
			t.Error("its data is called damaged")
		}
		res, err := f.app.RestoreChunk(id, medium, t.TempDir(), nil, noProg)
		if err != nil || strings.Contains(fmt.Sprint(res["warnings"]), "damaged") {
			t.Errorf("%v %v", res, err)
		}
	})
}

const repairAdoptUI = `
const __fail=[];const ck=(c,m)=>{if(!c)__fail.push(m)};
const count=(s,w)=>s.split(w).length-1;
const job=(kind,r)=>({id:1,status:'COMPLETED',kind,label:kind,result:r});
const lost={verify_ok:false,last_check_ok:true,last_check_level:'B'},failed={verify_ok:false,last_check_ok:false,last_check_level:'B'},unproven={last_check_ok:true,last_check_level:'B'};
const label=(...copies)=>rail({status:'WRITTEN',verify_ok:false,copies});
for(const [got,want] of [[label(lost),'REPAIR FILES'],[label(lost,unproven),'REPAIR FILES'],[label(failed,lost),'REPAIR FILES'],[label(unproven),'NOT VERIFIED'],
  [label(failed,unproven),'MEDIA CHECK FAILED'],[label(failed),'MEDIA CHECK FAILED'],[label(),'MEDIA CHECK FAILED']])
  for(const l of ['REPAIR FILES','NOT VERIFIED','MEDIA CHECK FAILED'])ck(got.includes(l)===(l===want),want+': '+got);
ck(!/REPAIR|NOT VERIFIED|MEDIA/.test(rail({status:'VERIFIED',verify_ok:true,copies:[{verify_ok:true}]})),'a good copy has no label');
const row=jobArtifact(job('verify',{checked:4,skipped:1,results:[{chunk:'BUSY',ok:false,skipped:'busy'},{chunk:'OLD',ok:true,message:'OLD matches. Warning: no record.',reason:''},
  {chunk:'LOST',ok:false,message:'LOST lacks repair files.',reason:''},{chunk:'BAD',ok:false,reason:'it does not match'}]}));
for(const w of ['BUSY','OLD matches','LOST lacks','it does not match'])ck(count(row.replace(/<details[\s\S]*?<\/details>/g,''),w)===1,w+' is said once outside Details: '+row);
ck(count(row,'class="wbox')===3,'each message and each reason is one warning box: '+row);
ck(count(jobArtifact(job('restore',{warnings:['Check the files']})),'Check the files')===1,'a restore says its warning once');
{const rep=jobArtifact(job('restore',{repaired:true,output:'C:/out <b>',files:3,repair_note:'It was <i>damaged</i> and NOT changed.'}));
ck(rep.includes('Repaired.')&&rep.includes('NOT changed')&&rep.includes('&lt;i&gt;damaged&lt;/i&gt;')&&!rep.includes('<i>'),'the repair note is shown and escaped: '+rep);
ck(rep.includes('Restored 3 files to')&&rep.includes('C:/out &lt;b&gt;'),'a restore says how many files and where: '+rep);
const plain=jobArtifact(job('restore',{repaired:false,output:'C:/out',files:1}));
ck(!plain.includes('Repaired')&&plain.includes('Restored 1 file to'),'no note, no Repaired: '+plain)}
ck(jobLabel({kind:'incremental',status:'COMPLETED',label:'Back up — done',result:{message:'done'}})==='Back up','the label of a backup does not repeat its message');
const say=r=>{__toasts.length=0;verifyToast(r);return __toasts.map(t=>t.text).join('|')};
ck(say({verify_ok:false,message:'Data matches.',reason:''})==='Data matches.','repair files: '+JSON.stringify(__toasts));
ck(say({verify_ok:false,reason:'it does not match its manifest'}).includes('does not match its manifest'),'bad data');
ck(say({verify_ok:true,credited:0,not_credited:'nothing recorded'}).includes('nothing recorded'),'no credit');
ck(say({verify_ok:true,credited:1,message:'Warning: not recorded.',reason:''})==='Warning: not recorded.','an old copy');
const adopted=jobArtifact(job('adopt',{verified:2,adopted:[{id:1,name:'A',state:'verified',repair_files:'unrecorded'},{id:2,name:'B',state:'verified'}]}));
ck(count(adopted,'class="wbox')===1&&adopted.includes('1 verified package(s)'),'an adoption says repair files are not on record: '+adopted);
ck(!jobArtifact(job('adopt',{verified:1,adopted:[{id:2,name:'B',state:'verified'}]})).includes('wbox'),'no repair files, no warning');
for(const kind of ['write','burn'])ck(jobArtifact(job(kind,{repair_set:'kept in <X>'})).includes('kept in &lt;X&gt;'),kind+' says what was made');
if(__fail.length){console.error('FAIL: '+__fail.join(' | '));process.exit(1)}
console.log('PASS');process.exit(0);
`

func TestRepairAdopt_UI(t *testing.T) {
	runUIHarness(t, "repair_adopt_ui.js", repairAdoptUI, "node is not on PATH, so the page was not run")
}
