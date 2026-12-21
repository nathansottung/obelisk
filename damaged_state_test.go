//go:build !guionly

package main

// damaged_state_test.go: after a later check of a copy fails, nothing that read an
// earlier pass may go on saying "verified" without saying the later check failed,
// and a check that finds damage says what par2 reported and one next step.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type damageRig struct {
	t    *testing.T
	app  *App
	url  string
	c    *Chunk
	vols []*Volume
	dirs []string
}

func newDamageRig(t *testing.T, name string, copies int) *damageRig {
	t.Helper()
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, name)
	r := &damageRig{t: t, app: app, c: c}
	for i := 0; i < copies; i++ {
		v := app.Store.AddVolume(Volume{Label: "DRIVE-" + string(rune('A'+i)), Kind: "HDD"})
		dir := t.TempDir()
		if _, err := app.WriteChunk(c.ID, dir, 0, 0, 0, v.ID, noProg); err != nil {
			t.Fatal(err)
		}
		r.vols, r.dirs = append(r.vols, v), append(r.dirs, dir)
	}
	mux := http.NewServeMux()
	api(mux, app)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	r.url = ts.URL
	return r
}

func (r *damageRig) get(path string, into any) {
	r.t.Helper()
	resp, err := http.Get(r.url + path)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(b, into); err != nil {
		r.t.Fatalf("GET %s: %v: %s", path, err, b)
	}
}

func (r *damageRig) chunk() map[string]any {
	r.t.Helper()
	m := map[string]any{}
	r.get("/api/chunks/"+itoa(r.c.ID), &m)
	return m
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func (r *damageRig) job(id int) map[string]any {
	r.t.Helper()
	m := map[string]any{}
	r.get("/api/jobs/"+itoa(id), &m)
	return m
}

// campaignJob runs a verify campaign as a job and waits for it to finish.
func (r *damageRig) campaignJob(dir string) int {
	r.t.Helper()
	j, err := runJob(r.app, "verify", "Verify campaign — "+dir, func(p func(float64, string)) (map[string]any, error) {
		return r.app.VerifyCampaign(dir, "B", p)
	})
	_ = j
	if err != nil {
		r.t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		for _, jb := range r.app.Store.Jobs() {
			if jb.Kind == "verify" && jb.Status == "COMPLETED" {
				return jb.ID
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	r.t.Fatal("the campaign job did not finish")
	return 0
}

func strOf(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// An earlier pass is flagged wherever it can be read once a later check of the copy
// fails; the records of the earlier pass stay as they were.
func TestDamaged_EarlierPassIsFlagged(t *testing.T) {
	r := newDamageRig(t, "FLAG-1", 2)
	jobID := r.campaignJob(r.dirs[0])
	if _, err := r.app.VerifyChunk(r.c.ID, r.dirs[0]); err != nil {
		t.Fatal(err)
	}
	eventsBefore := len(r.app.Store.Chunk(r.c.ID).VerifyEvents)

	// Before any damage nothing is flagged.
	if m := r.chunk(); m["check_note"] != nil || m["failed_copies"] != nil {
		t.Fatalf("a package whose copies all passed carries a note: %v", m["check_note"])
	}
	if j := r.job(jobID); j["later_failed"] != nil {
		t.Fatalf("a job is flagged with no later failure: %v", j["later_failed"])
	}

	corrupt(t, findPayload(r.dirs[0], r.c))
	res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	if res["verify_ok"] != false {
		t.Fatal("the damaged copy passed")
	}
	today := time.Now().UTC().Format("2006-01-02")

	// package: still VERIFIED by the other copy, and it says one failed
	m := r.chunk()
	if m["status"] != "VERIFIED" {
		t.Fatalf("status %v: another copy passed, so the package stays VERIFIED", m["status"])
	}
	want := "1 of 2 copies failed its last check on " + today + "."
	if m["check_note"] != want {
		t.Errorf("package note = %q, want %q", m["check_note"], want)
	}
	var list []map[string]any
	r.get("/api/chunks", &list)
	if len(list) != 1 || list[0]["check_note"] != want {
		t.Errorf("the package list does not carry the note: %v", list)
	}

	// the old job's own row says a later check failed, with the date
	j := r.job(jobID)
	lf, _ := j["later_failed"].([]any)
	if len(lf) != 1 {
		t.Fatalf("the earlier passing job is not flagged: %v", j["later_failed"])
	}
	if f := lf[0].(map[string]any); f["package"] != "FLAG-1" || f["at"] != today {
		t.Errorf("later_failed = %v, want FLAG-1 on %s", f, today)
	}
	var jobs []map[string]any
	r.get("/api/jobs", &jobs)
	if len(jobs) == 0 || jobs[0]["later_failed"] == nil {
		t.Errorf("the job list does not flag it: %v", jobs)
	}
	if j["status"] != "COMPLETED" || j["result"] == nil {
		t.Error("the job's own record was changed")
	}

	// volumes: the failed copy's drive has no verified date, and says why
	var vols []map[string]any
	r.get("/api/volumes", &vols)
	for _, row := range vols {
		id := int(row["volume"].(map[string]any)["id"].(float64))
		switch id {
		case r.vols[0].ID:
			if row["last_verified_at"] != nil {
				t.Errorf("the drive that failed shows a verified date: %v", row["last_verified_at"])
			}
			if row["failed_copies"] != float64(1) || row["last_failed_check_at"] == nil {
				t.Errorf("the drive that failed does not say so: %v", row)
			}
		case r.vols[1].ID:
			if row["last_verified_at"] == nil || row["failed_copies"] != nil {
				t.Errorf("the drive that passed is wrongly flagged: %v", row)
			}
		}
	}

	// history is kept: the earlier OK events are still there, one event was added
	ev := r.app.Store.Chunk(r.c.ID).VerifyEvents
	if len(ev) != eventsBefore+1 || !ev[len(ev)-2].OK || ev[len(ev)-1].OK {
		t.Errorf("verify history changed: %d events, was %d", len(ev), eventsBefore)
	}

	// the recovery kit text dates the failure as a failed check, not as a verification
	cp := copyOn(r.app.Store.Chunk(r.c.ID), r.vols[0].ID)
	if txt := copyResult(*cp); !strings.HasPrefix(txt, "damaged, repairable with par2 (checked "+today+")") || strings.Contains(txt, "FAILED") || strings.Contains(txt, "verified") {
		t.Errorf("kit line for the failed copy: %q", txt)
	}

	// a later passing check clears every flag
	corrupt(t, findPayload(r.dirs[0], r.c)) // flips the byte back
	if res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0]); err != nil || res["verify_ok"] != true {
		t.Fatalf("the repaired bytes did not pass: %v %v", res, err)
	}
	if m := r.chunk(); m["check_note"] != nil {
		t.Errorf("a passing check left the note: %v", m["check_note"])
	}
	if j := r.job(jobID); j["later_failed"] != nil {
		t.Errorf("a passing check left the job flagged: %v", j["later_failed"])
	}
}

// A package whose only copy failed must not look backed up: no verified date, and a
// plain sentence.
func TestDamaged_OnlyCopyFailedLooksNotBackedUp(t *testing.T) {
	r := newDamageRig(t, "FLAG-2", 1)
	if _, err := r.app.VerifyChunk(r.c.ID, r.dirs[0]); err != nil {
		t.Fatal(err)
	}
	if m := r.chunk(); m["verified_at"] == nil {
		t.Fatal("setup: a passing package has a verified date")
	}
	corrupt(t, findPayload(r.dirs[0], r.c))
	if _, err := r.app.VerifyChunk(r.c.ID, r.dirs[0]); err != nil {
		t.Fatal(err)
	}
	m := r.chunk()
	if m["status"] == "VERIFIED" {
		t.Fatalf("status %v", m["status"])
	}
	if !strings.HasPrefix(strOf(m, "check_note"), "Its only copy failed its last check on ") {
		t.Errorf("note = %q", m["check_note"])
	}
	if m["verified_at"] != nil || m["verified_before_failure_at"] == nil {
		t.Errorf("the old verified date is still served as current: verified_at=%v before=%v", m["verified_at"], m["verified_before_failure_at"])
	}
}

// A drive that is not there, or cannot be read, is not a failed check: nothing is
// recorded on the copy and nothing is flagged.
func TestDamaged_AbsentDriveIsNotAFailedCheck(t *testing.T) {
	r := newDamageRig(t, "FLAG-3", 1)
	if _, err := r.app.VerifyChunk(r.c.ID, r.dirs[0]); err != nil {
		t.Fatal(err)
	}
	before := len(r.app.Store.Chunk(r.c.ID).VerifyEvents)
	if _, err := r.app.VerifyChunk(r.c.ID, filepath.Join(t.TempDir(), "no-such-drive")); err == nil {
		t.Fatal("a check of a folder that is not there did not stop")
	}
	if _, err := r.app.VerifyCampaign(filepath.Join(t.TempDir(), "no-such-drive"), "B", noProg); err == nil {
		t.Fatal("a campaign on a folder that is not there did not stop")
	}
	if m := r.chunk(); m["check_note"] != nil || m["status"] != "VERIFIED" {
		t.Errorf("an absent drive flagged the package: %v %v", m["check_note"], m["status"])
	}
	if got := len(r.app.Store.Chunk(r.c.ID).VerifyEvents); got != before {
		t.Errorf("an absent drive added %d verify events", got-before)
	}
}

// A restore that has to repair what it reads has found that copy damaged.
func TestDamaged_RestoreThatRepairsFlagsTheCopy(t *testing.T) {
	r := newDamageRig(t, "FLAG-4", 2)
	corrupt(t, findPayload(r.dirs[0], r.c))
	res, err := r.app.RestoreChunk(r.c.ID, filepath.Join(r.dirs[0], r.c.Name), t.TempDir(), nil, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if res["repaired"] != true {
		t.Skipf("par2 did not repair this damage (%v); nothing to flag", res)
	}
	cp := copyOn(r.app.Store.Chunk(r.c.ID), r.vols[0].ID)
	if cp.VerifyOK == nil || *cp.VerifyOK || !cp.Repairable {
		t.Fatalf("the copy the restore had to repair is not flagged: %+v", cp)
	}
	if m := r.chunk(); !strings.HasPrefix(strOf(m, "check_note"), "1 of 2 copies failed its last check") {
		t.Errorf("note = %q", m["check_note"])
	}
	if cp := copyOn(r.app.Store.Chunk(r.c.ID), r.vols[1].ID); cp.VerifyOK == nil || !*cp.VerifyOK {
		t.Error("the other copy lost its credit")
	}
}

// What a check says about a damaged copy, and the one next step.
func TestDamaged_RepairableIsReportedByBothChecks(t *testing.T) {
	r := newDamageRig(t, "REPAIR-1", 2)
	corrupt(t, findPayload(r.dirs[0], r.c)) // one byte: par2 can repair it
	res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	if res["repair_state"] != "repairable" || res["repairable"] != true {
		t.Fatalf("Verify medium: repair_state=%v repairable=%v", res["repair_state"], res["repairable"])
	}
	if !strings.Contains(strOf(res, "damage"), "par2 says its repair files can repair it") {
		t.Errorf("damage = %q", res["damage"])
	}
	if next := strOf(res, "next_step"); !strings.Contains(next, "Restore package") || !strings.Contains(next, "leaves this copy as it is") || !strings.Contains(next, r.dirs[0]) {
		t.Errorf("next_step = %q", next)
	}

	camp, err := r.app.VerifyCampaign(r.dirs[0], "B", noProg)
	if err != nil {
		t.Fatal(err)
	}
	rows := camp["results"].([]map[string]any)
	if len(rows) != 1 || rows[0]["repair_state"] != "repairable" || rows[0]["next_step"] == "" {
		t.Fatalf("Verify a medium: %v", rows)
	}
	if camp["damaged"] != 1 || camp["repairable"] != 1 {
		t.Errorf("campaign totals: damaged=%v repairable=%v", camp["damaged"], camp["repairable"])
	}
}

func TestDamaged_NotRepairableAndCouldNotTell(t *testing.T) {
	r := newDamageRig(t, "REPAIR-2", 1)
	payload := findPayload(r.dirs[0], r.c)
	// ruin the payload and its repair files: par2 cannot say
	b, _ := os.ReadFile(payload)
	for i := range b {
		b[i] ^= 0xFF
	}
	if err := os.WriteFile(payload, b, 0o644); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(payload), "*.par2"))
	if len(matches) == 0 {
		t.Fatal("setup: the package has no par2 files")
	}
	res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	if res["repair_state"] != "not_repairable" || res["repairable"] != false {
		t.Fatalf("a payload with every byte wrong: repair_state=%v", res["repair_state"])
	}
	if !strings.Contains(strOf(res, "damage"), "cannot repair it") {
		t.Errorf("damage = %q", res["damage"])
	}
	if next := strOf(res, "next_step"); !strings.Contains(next, "Re-write this copy") && !strings.Contains(next, "nothing to replace it from") {
		t.Errorf("next_step = %q", next)
	}

	for _, p := range matches {
		os.Remove(p)
	}
	res, err = r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	if res["repair_state"] != "unknown" || !strings.Contains(strOf(res, "damage"), "could not tell") || !strings.Contains(strOf(res, "damage"), "no par2 files") {
		t.Errorf("without par2 files: %v / %q", res["repair_state"], res["damage"])
	}
}

// A check that passes says nothing about damage.
func TestDamaged_PassingCheckHasNoDamageFields(t *testing.T) {
	r := newDamageRig(t, "REPAIR-3", 1)
	res, err := r.app.VerifyChunk(r.c.ID, r.dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"repair_state", "damage", "next_step"} {
		if _, has := res[k]; has {
			t.Errorf("a passing check carries %s", k)
		}
	}
}

// The page: a package that is VERIFIED by another copy says one failed; a job that
// passed says a later check failed; a failed copy's line is dated as a failed check;
// and a check that found damage says what par2 reported, with one next step.
func TestDamaged_UIWords(t *testing.T) {
	runUIHarness(t, "damaged_ui_harness.js", `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
(async()=>{
  // package: VERIFIED by one copy, the other failed
  const pkg={id:1,name:'P',status:'VERIFIED',verify_ok:true,check_note:'1 of 2 copies failed its last check on 2026-12-21.',copies:[]};
  const r=rail(pkg);
  ck(r.includes('VERIFIED')&&r.includes('1 of 2 copies failed its last check on 2026-12-21.'),'the rail hides a failed copy: '+r);
  ck(!rail({...pkg,check_note:undefined}).includes('failed'),'a package with no failed copy says nothing about failure');
  // copy lines
  const failed=copyVerifyLabel({verify_ok:false,last_check_at:'2026-12-21T01:00:00Z',last_verified_at:'2026-12-21T01:00:00Z',last_check_level:'B',last_check_ok:false},pkg);
  ck(failed.includes('FAILED its last check')&&failed.includes('2026-12-21')&&!/verified/i.test(failed.replace(/not verified/,'')),'a failed copy line: '+failed);
  const a_c=copyVerifyLabel({verify_ok:false,last_check_at:'2026-12-21T01:00:00Z',last_verified_at:'2026-01-02T01:00:00Z',last_check_level:'C',last_check_ok:false},pkg);
  ck(a_c.includes('2026-12-21')&&!a_c.includes('2026-01-02'),'a failed sample check is dated as the failed check, not the old pass: '+a_c);
  const rep=copyVerifyLabel({verify_ok:false,repairable:true,last_check_at:'2026-12-21T01:00:00Z',last_check_level:'B',last_check_ok:false},pkg);
  ck(rep.includes('par2 says it can be repaired')&&rep.includes('Restore package'),'a repairable copy line: '+rep);
  // jobs
  const done={id:1,kind:'verify',label:'Verify campaign — verified 1/1 ok',status:'COMPLETED',progress:1,created_at:'2026-12-20T00:00:00Z',finished_at:'2026-12-20T00:00:05Z',result:{checked:1,ok:1,passed:1}};
  ck(jobStampText(done)==='VERIFIED','control: a passing job reads VERIFIED');
  const later={...done,later_failed:[{package:'P',at:'2026-12-21'}]};
  ck(jobStamp(later)==='CHECKFAIL','a job a later check contradicts is not green');
  ck(jobStampText(later)==='LATER CHECK FAILED','the stamp says a later check failed: '+jobStampText(later));
  const note=jobLaterNote(later);
  ck(note.includes('A later check failed')&&note.includes('P')&&note.includes('2026-12-21')&&note.includes('passed when it ran'),'the job note: '+note);
  ck(jobLaterNote(done)==='','no note without a later failure');
  ck(jobStampText({...later,result:{checked:1,ok:0,passed:0}})==='CHECK FAILED','a job that failed itself still says so');
  // damage: Verify a medium rows
  const rows=damageRows({results:[
    {chunk:'A',repair_state:'repairable',damage:'Damaged, but par2 says its repair files can repair it.',next_step:'Restore it.'},
    {chunk:'B',repair_state:'not_repairable',damage:'Damaged, and par2 says its repair files cannot repair it.',next_step:'Re-write it.'},
    {chunk:'C',repair_state:'unknown',damage:'Damaged. Obelisk could not tell whether it can be repaired: there are no par2 files beside it.',next_step:'Use another copy.'},
    {chunk:'D'}]});
  ck(rows.includes('can repair it')&&rows.includes('cannot repair it')&&rows.includes('could not tell'),'the three outcomes are told apart: '+rows);
  ck(!rows.includes('>D<'),'a package that passed has no damage row');
  const jr=jobArtifact({...done,result:{checked:1,ok:0,passed:0,results:[{chunk:'A',ok:false,repair_state:'repairable',damage:'Damaged, but par2 says its repair files can repair it.',next_step:'Restore it.'}]}});
  ck(jr.includes('Damaged, but par2 says'),'the finished job shows it: '+jr);
  // Verify medium: the result on screen
  const dlgBox=__el('#dverifyres');
  verifyToast({verify_ok:false,chunk:'P',repairable:true,repair_state:'repairable',damage:'Damaged, but par2 says its repair files can repair it.',next_step:'Use Restore package.',reason:'x'});
  ck(dlgBox.innerHTML.includes('Damaged, but par2 says')&&dlgBox.innerHTML.includes('Use Restore package.'),'Verify medium shows the damage and next step on screen: '+dlgBox.innerHTML);
  dlgBox.innerHTML='';
  verifyToast({verify_ok:true,credited:1});
  ck(dlgBox.innerHTML==='','a passing check opens no damage dialog');
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`, "SKIPPED, NOT PASSED: node is not on PATH, so the damaged-copy words in ui/index.html were NOT executed here.")
}

// The volume page's rows say whether a failed copy is repairable.
func TestDamaged_VolumeRowCarriesRepairable(t *testing.T) {
	r := newDamageRig(t, "REPAIR-4", 1)
	corrupt(t, findPayload(r.dirs[0], r.c))
	if _, err := r.app.VerifyChunk(r.c.ID, r.dirs[0]); err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	r.get("/api/volumes/"+itoa(r.vols[0].ID), &m)
	rows, _ := m["chunks"].([]any)
	if len(rows) == 0 {
		t.Fatalf("no package rows: %v", m)
	}
	row := rows[0].(map[string]any)
	if row["repairable"] != true || row["check_failed_at"] == nil || row["last_verified_at"] != nil {
		t.Errorf("row = %v", row)
	}
}

// The page: files that could not be read say so and are not a pass; the verify history
// flags an old OK only for a copy it can tell; verify due ignores a failed copy's older
// pass; a failure with no known date claims none.
func TestDamaged_UIReadAndHistory(t *testing.T) {
	runUIHarness(t, "damaged_ui2_harness.js", `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
process.on('unhandledRejection',e=>{__fail.push('unhandled rejection: '+((e&&e.message)||e))});
let __routes={};
globalThis.__fetch=async(u,o)=>{const body=__routes[((o&&o.method)||'GET')+' '+u];const out=body===undefined?{}:body;return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)}};
(async()=>{
  const base={id:1,kind:'verify',label:'Verify campaign',status:'COMPLETED',progress:1,created_at:'2026-12-20T00:00:00Z',finished_at:'2026-12-20T00:00:05Z'};
  const unread={...base,result:{checked:1,ok:0,passed:0,skipped:1,unreadable:1,results:[{chunk:'P',ok:false,unreadable:true,skipped:'could not be read, so not checked'}]}};
  ck(jobStampText(unread)!=='CHECK FAILED'&&jobStampText(unread)!=='VERIFIED','a campaign that could not read a file is neither failed nor verified: '+jobStampText(unread));
  const note=jobSkippedNote(unread);
  ck(note.includes('could not be read, so not checked')&&note.includes('P')&&!note.includes('busy'),'the unreadable note: '+note);
  const mir={...base,result:{all_ok:false,unreadable:1,results:[{chunk:'M',ok:false,unreadable:true,skipped:'could not be read, so not checked'}]}};
  ck(jobStampText(mir)==='COMPLETED','a mirror re-verify that read nothing is not VERIFIED: '+jobStampText(mir));
  ck(jobSkippedNote(mir).includes('M'),'the mirror note names it');
  ck(jobStampText({...base,result:{all_ok:true,results:[{chunk:'M',ok:true}]}})==='VERIFIED','control: a mirror re-verify that passed');
  // verify history: flagged only for a copy it can tell
  const one={id:1,name:'P',copies:[{path:'E:\\P',verify_ok:false,last_check_ok:false,last_check_at:'2026-12-21T01:00:00Z',last_check_level:'B',last_verified_at:'2026-12-21T01:00:00Z'}]};
  const ev={at:'2026-12-20T01:00:00Z',ok:true,path:'E:\\P\\P.tar'};
  ck(laterFailureOf(one,ev)&&laterFailureOf(one,ev).at==='2026-12-21T01:00:00Z','an OK event of the one copy at that folder is flagged');
  const two={...one,copies:[...one.copies,{path:'e:/p',superseded:true,verify_ok:true}]};
  ck(laterFailureOf(two,ev)===null,'two copies ever at that folder: which one it read is not known');
  ck(laterFailureOf(one,{...ev,at:'2026-12-22T01:00:00Z'})===null,'a failure before the event is not a later one');
  const nodate={...one,copies:[{path:'E:\\P',verify_ok:false,last_check_ok:true,last_check_level:'C',last_check_at:'2026-12-21T01:00:00Z',last_verified_at:'2026-01-01T00:00:00Z'}]};
  ck(laterFailureOf(nodate,ev)&&laterFailureOf(nodate,ev).at==='','a copy that fails now with no recorded date still contradicts the OK row');
  ck(laterFailureOf({...one,copies:[{...one.copies[0],written_at:'2026-12-21T00:00:00Z'}]},ev)===null,'a copy written after the event is another copy');
  ck(laterFailureOf({...one,copies:[{...one.copies[0],verify_ok:true}]},ev)===null,'a copy that passes now is not flagged');
  // verify due
  const old='2024-01-01T00:00:00Z',recent='2026-12-19T00:00:00Z';
  const due={status:'VERIFIED',verify_ok:true,copies:[{verify_ok:true,last_verified_at:old},{verify_ok:false,last_verified_at:recent}],verify_events:[{ok:true,at:recent}]};
  ck(latestOKTime(due)===old,'a failed copy\'s newer pass is not the package\'s: '+latestOKTime(due));
  ck(latestOKTime({status:'WRITTEN',copies:[{verify_ok:false}],verify_events:[{ok:true,at:recent}]})===null,'only failed copies: no pass to count');
  // a mirror has no Verify medium button; its own check is on its volume
  ck(!actions({id:1,written_dest:'E:\\M',mirror:true}).includes('Verify medium'),'a mirror offers Verify medium');
  ck(actions({id:1,written_dest:'E:\\P'}).includes('Verify medium'),'control: a package offers Verify medium');
  // the date shown for a failed copy is the failure's, not a later advisory check's
  const adv=copyVerifyLabel({verify_ok:false,last_check_ok:true,last_check_level:'C',last_check_at:'2026-12-21T01:00:00Z',last_verified_at:'2026-01-02T00:00:00Z'},{});
  ck(!adv.includes('2026-12-21')&&!adv.includes('2026-01-02'),'a failure whose date is not held shows none: '+adv);
  // all_ok false with nothing read is not a failure, with a bad file it is
  const noread={...base,result:{all_ok:false,unreadable:1,results:[{chunk:'M',ok:false,unreadable:true}]}};
  ck(jobStampText(noread)==='COMPLETED','nothing could be read: not CHECK FAILED: '+jobStampText(noread));
  const mixed={...base,result:{all_ok:false,unreadable:1,results:[{chunk:'M',ok:false,unreadable:true},{chunk:'N',ok:false}]}};
  ck(jobStampText(mixed)==='CHECK FAILED','a file found bad is still a failure: '+jobStampText(mixed));
  // a drive read error row says so, with the system's text
  const dr=damageRows({results:[{chunk:'P',ok:false,reason:'The drive reported an error reading this copy, so it cannot be relied on. Restore from another copy, or try again on another port or cable.',read_error:'sector not found'}]});
  ck(dr.includes('The drive reported an error')&&dr.includes('sector not found')&&!/damaged/i.test(dr),'the drive error row: '+dr);
  ck(jobSkippedNote({result:{results:[{chunk:'P',ok:false,unreadable:true,skipped:'x',error:'The process cannot access the file'}]}}).includes('The process cannot access the file'),'the unreadable note shows the system text');
  // verify history: the warning above the rows when a folder has had more than one copy
  __routes={'GET /api/chunks/7':{id:7,name:'P',copies:[{path:'E:\\P'},{path:'e:/p',superseded:true}],verify_events:[{at:'2026-12-20T01:00:00Z',ok:true,path:'E:\\P\\P.tar'}]}};
  await verifyHistory(7);
  ck(__el('#dlg').innerHTML.includes('More than one copy has been at some of these folders, so an OK row there may be about another copy.'),'the history warning: '+__el('#dlg').innerHTML.slice(0,300));
  // a folder with no data file: a row that says so, not counted as a pass
  const nodata={...base,result:{checked:2,ok:1,passed:1,skipped:1,left_out_note:'1 mirror record(s) of single folders on this volume were not checked.',results:[{chunk:'A',ok:true},{chunk:'B',ok:false,no_data_file:true,skipped:'Its data file is not on this drive, so it was not checked'}]}};
  ck(jobStampText(nodata)==='COMPLETED','a campaign with a folder that has no data file is not VERIFIED: '+jobStampText(nodata));
  ck(jobSkippedNote(nodata).includes('B')&&jobSkippedNote(nodata).includes('Its data file is not on this drive, so it was not checked'),'the no-data-file row: '+jobSkippedNote(nodata));
  ck(jobArtifact(nodata).includes('single folders'),'the records left out are said');
  // no date claimed
  ck(!jobLaterNote({later_failed:[{package:'P'}]}).includes(' on '),'no date, none claimed: '+jobLaterNote({later_failed:[{package:'P'}]}));
  if(__fail.length){console.error('FAIL\n - '+__fail.join('\n - '));process.exit(1)}
  console.log('PASS');process.exit(0);
})();
`, "SKIPPED, NOT PASSED: node is not on PATH, so the damaged-copy page rules were NOT executed here.")
}
