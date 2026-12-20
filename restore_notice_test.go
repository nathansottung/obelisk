//go:build !guionly

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRestoreKillHelper is the process the kill tests stop: it restores a backup
// and, at the step named, says so and waits to be killed.
func TestRestoreKillHelper(t *testing.T) {
	dir, tarPath, step := os.Getenv("OBELISK_TEST_RESTORE_DIR"), os.Getenv("OBELISK_TEST_RESTORE_TAR"), os.Getenv("OBELISK_TEST_RESTORE_STEP")
	if dir == "" {
		t.Skip("only runs as the process a kill test starts")
	}
	app := &App{DataDir: dir}
	app.noticeInterruptedRestore()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	app.Store = s
	var journalStep string
	var nth int
	if n, _ := fmt.Sscanf(step, "%s %d", &journalStep, &nth); n == 2 {
		stopAtJournalStep(t, journalStep, nth) // inside SQLite, between two steps of the restore
	}
	restoreStep = func(got string) {
		if got == step {
			fmt.Println("REACHED")
			time.Sleep(time.Minute)
		}
	}
	_, err = app.RestoreAppBackup(tarPath)
	fmt.Println("ENDED", err)
}

// killRestoreAt restores tarPath into dir in another process and kills that
// process at step.
func killRestoreAt(t *testing.T, dir, tarPath, step string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestoreKillHelper$", "-test.v")
	cmd.Env = append(os.Environ(), "OBELISK_TEST_RESTORE_DIR="+dir, "OBELISK_TEST_RESTORE_TAR="+tarPath, "OBELISK_TEST_RESTORE_STEP="+step)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var seen []string
	reached := false
	for sc := bufio.NewScanner(out); sc.Scan(); {
		if seen = append(seen, sc.Text()); strings.HasSuffix(sc.Text(), "REACHED") {
			reached = true
			_ = cmd.Process.Kill()
			break
		}
	}
	_ = cmd.Wait()
	if !reached {
		t.Fatalf("the restore never reached %q:\n%s", step, strings.Join(seen, "\n"))
	}
}

// restoreFixture is a closed data folder holding the archive "Old one", and a
// backup holding "Backup Me", a job and a keystore.
func restoreFixture(t *testing.T, engine string) (dir, tarPath string) {
	t.Helper()
	t.Setenv(catalogEngineEnv, engine)
	src := abTestApp(t)
	abPopulate(t, src)
	exp, err := src.ExportAppBackup(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	dst := abTestApp(t)
	dst.Store.AddCollection("Old one")
	if err := dst.Store.Close(); err != nil {
		t.Fatal(err)
	}
	return dst.DataDir, exp.TarPath
}

// nextStart does what a start of Obelisk does: the notice first, then the catalog.
func nextStart(t *testing.T, dir string) *App {
	t.Helper()
	app := &App{DataDir: dir}
	app.noticeInterruptedRestore()
	s, err := openTestStore(t, dir)
	if err != nil {
		t.Fatalf("the next start could not open the catalog: %v", err)
	}
	app.Store = s
	t.Cleanup(func() { app.Store.Close() })
	return app
}

// wantNotice checks the notice holds every one of words, and no replacement
// catalog or folder it should not name.
func wantNotice(t *testing.T, app *App, words ...string) {
	t.Helper()
	got := app.restoreNotice()
	for _, w := range words {
		if !strings.Contains(got, w) {
			t.Errorf("the notice does not say %q:\n%q", w, got)
		}
	}
}

const (
	saysOld     = "catalog open now is the one you had before"
	saysNew     = "catalog open now is the one from the backup"
	saysPartial = "may not all be back"
	saysUnsure  = "cannot tell which catalog is open now"
)

// Killed at any step, on either engine, the next start opens a whole catalog, the
// old one or the backup's, and says which; the catalog it replaced is kept whole
// where the notice says. Starting again says the same until the user dismisses it.
func TestRestoreKill_NextStartOpensAWholeCatalogAndSaysWhich(t *testing.T) {
	if testing.Short() {
		t.Skip("starts and kills processes")
	}
	const oldC, partial, finished, none = "old", "partial", "finished", "none"
	type kill struct{ step, want string }
	for engine, kills := range map[string][]kill{
		"sqlite": {{"started", oldC}, {"staged", oldC}, {"copied", oldC}, {"marked", oldC},
			{"sync 2", oldC}, {"delete 1", oldC}, {"released", oldC}, // a live journal of the old catalog
			{"swapped", partial}, {"keystores/keystore1.json", partial}, {"installed", finished},
			{"sync 4", finished}, {"delete 2", finished}, {"reopened", finished}, {"done", none}}, // and of the restored one
		"json": {{"started", oldC}, {"staged", oldC}, {"copied", oldC}, {"marked", oldC},
			{"catalog.json", partial}, {"jobs.json", partial}, {"keystores/keystore1.json", partial}, {"installed", finished}, {"reopened", finished}, {"done", none}},
	} {
		for _, k := range kills {
			t.Run(engine+"/"+strings.ReplaceAll(k.step, "/", "_"), func(t *testing.T) {
				dir, tarPath := restoreFixture(t, engine)
				killRestoreAt(t, dir, tarPath, k.step)
				app := nextStart(t, dir)
				cfg, err := app.LoadConfig()
				if err != nil {
					t.Fatalf("the settings after the kill: %v", err)
				}
				open := strings.Join(collectionNames(app.Store), ",")
				_, kerr := os.Stat(filepath.Join(dir, "keystores", "keystore1.json"))
				t.Logf("after a kill at %s: catalog [%s], %d job(s), backup's keystore there %v, keystore paths %v, notice %q",
					k.step, open, len(app.Store.Jobs()), kerr == nil, cfg.KeystorePaths, app.restoreNotice())
				if want := map[bool]string{true: "Old one", false: "Backup Me"}[k.want == oldC]; open != want {
					t.Fatalf("the catalog holds [%s], want [%s]", open, want)
				}
				if k.want == none {
					if n := app.restoreNotice(); n != "" {
						t.Fatalf("a finished restore left the notice %q", n)
					}
					return
				}
				words := []string{tarPath, "Next: ", time.Now().Format("2006")}
				if k.want == oldC {
					words = append(words, saysOld, "was not replaced")
				} else {
					pre, _ := filepath.Glob(filepath.Join(dir, "pre-restore-*"))
					if len(pre) != 1 {
						t.Fatalf("pre-restore folders: %v", pre)
					}
					words = append(words, saysNew, pre[0])
					copyDir := t.TempDir() // opened as a copy: the folder kept for the user is not touched
					for _, n := range []string{"catalog.json", catalogDBName} {
						if b, err := os.ReadFile(filepath.Join(pre[0], n)); err == nil {
							if err := os.WriteFile(filepath.Join(copyDir, n), b, 0o600); err != nil {
								t.Fatal(err)
							}
						}
					}
					if got := collectionNames(openEngineStore(t, engine, copyDir)); strings.Join(got, ",") != "Old one" {
						t.Fatalf("the catalog set aside holds %v", got)
					}
				}
				wantNotice(t, app, words...)
				if got := strings.Contains(app.restoreNotice(), saysPartial); got != (k.want == partial) {
					t.Errorf("the notice says some records may be missing: %v\n%s", got, app.restoreNotice())
				}

				// Another start, after the open catalog changed, says the same.
				first := app.restoreNotice()
				app.Store.AddCollection("Added since")
				if err := app.Store.Close(); err != nil {
					t.Fatal(err)
				}
				app = nextStart(t, dir)
				if got := app.restoreNotice(); got != first || first == "" {
					t.Errorf("the second start says %q, the first said %q", got, first)
				}
				before := dirNames(t, dir)
				if err := app.dismissRestoreNotice(); err != nil {
					t.Fatal(err)
				}
				if gone := len(before) - len(dirNames(t, dir)); gone != 1 {
					t.Errorf("dismissing removed %d files, want only Obelisk's own note", gone)
				}
				if err := app.Store.Close(); err != nil {
					t.Fatal(err)
				}
				if n := nextStart(t, dir).restoreNotice(); n != "" {
					t.Errorf("the notice came back after it was dismissed: %q", n)
				}
			})
		}
	}
}

// onEachRestoreEngine runs fn on each catalog engine.
func onEachRestoreEngine(t *testing.T, fn func(t *testing.T, engine string)) {
	for _, engine := range []string{"sqlite", "json"} {
		t.Run(engine, func(t *testing.T) { fn(t, engine) })
	}
}

// firstReplaced is the step at which the backup's catalog is in place and nothing
// else of the backup is.
var firstReplaced = map[string]string{"sqlite": "swapped", "json": "catalog.json"}

// Restoring the same backup again, the step the notice gives, finishes the job and
// clears the notice for good. The first catalog set aside stays where it is.
func TestRestoreNotice_RestoringAgainFinishesAndClearsIt(t *testing.T) {
	onEachRestoreEngine(t, func(t *testing.T, engine string) {
		dir, tarPath := restoreFixture(t, engine)
		killRestoreAt(t, dir, tarPath, firstReplaced[engine])
		app := nextStart(t, dir)
		wantNotice(t, app, saysNew, saysPartial, "again")
		first, _ := filepath.Glob(filepath.Join(dir, "pre-restore-*"))
		if _, err := app.RestoreAppBackup(tarPath); err != nil {
			t.Fatal(err)
		}
		if n := app.restoreNotice(); n != "" {
			t.Errorf("after a finished restore the notice still says %q", n)
		}
		if _, err := os.Stat(filepath.Join(dir, "keystores", "keystore1.json")); err != nil {
			t.Errorf("the second restore did not put the keystore back: %v", err)
		}
		if _, err := os.Stat(first[0]); err != nil {
			t.Errorf("the catalog set aside first is gone: %v", err)
		}
		app.Store.Close()
		if n := nextStart(t, dir).restoreNotice(); n != "" {
			t.Errorf("the notice came back: %q", n)
		}
	})
}

// A second restore that is refused, or killed before it changes anything, leaves
// the first one's notice standing: what it says is still true. One killed later
// names both catalogs set aside.
func TestRestoreNotice_ASecondRestoreDoesNotHideTheFirst(t *testing.T) {
	onEachRestoreEngine(t, func(t *testing.T, engine string) {
		dir, tarPath := restoreFixture(t, engine)
		killRestoreAt(t, dir, tarPath, firstReplaced[engine])
		app := nextStart(t, dir)
		first := app.restoreNotice()
		prev := preRestoreWriteFile
		preRestoreWriteFile = func(string, []byte, os.FileMode) error { return errors.New("no space") }
		_, err := app.RestoreAppBackup(tarPath)
		preRestoreWriteFile = prev
		if err == nil {
			t.Fatal("the restore went on without its copy")
		}
		app.Store.Close()
		if got := nextStartClosed(t, dir); got != first {
			t.Errorf("after a refused second restore: %q, want %q", got, first)
		}
		killRestoreAt(t, dir, tarPath, "marked")
		if got := nextStartClosed(t, dir); got != first {
			t.Errorf("after a second restore killed before it changed anything: %q, want %q", got, first)
		}
		app = nextStart(t, dir)
		app.Store.AddCollection("Edited since")
		app.Store.Close()
		killRestoreAt(t, dir, tarPath, firstReplaced[engine])
		got := nextStartClosed(t, dir)
		pre, _ := filepath.Glob(filepath.Join(dir, "pre-restore-*"))
		named := 0
		for _, p := range pre {
			if strings.Contains(got, p+". ") {
				named++
			}
		}
		if named != 2 {
			t.Errorf("the notice names %d of the catalogs set aside, want both that a restore replaced:\n%s\n%v", named, got, pre)
		}
	})
}

func nextStartClosed(t *testing.T, dir string) string {
	t.Helper()
	app := nextStart(t, dir)
	defer app.Store.Close()
	return app.restoreNotice()
}

// A refused restore changed nothing and told the user so: it leaves no notice, and
// neither does one that worked.
func TestRestoreNotice_NoneAfterARefusalOrASuccess(t *testing.T) {
	onEachRestoreEngine(t, func(t *testing.T, engine string) {
		dir, tarPath := restoreFixture(t, engine)
		app := nextStart(t, dir)
		j, err := app.Store.NewJob("scan", "busy")
		if err != nil {
			t.Fatal(err)
		}
		before := dirNames(t, dir)
		if _, err := app.RestoreAppBackup(tarPath); err == nil {
			t.Fatal("a restore ran beside a job")
		}
		if err := app.Store.SetJob(j.ID, 1, "", "COMPLETED"); err != nil {
			t.Fatal(err)
		}
		app.Store.holdEditsForTest(t, func() {
			if _, err := app.RestoreAppBackup(tarPath); err == nil {
				t.Fatal("a restore ran while the catalog was held")
			}
		})
		if after := dirNames(t, dir); len(after) != len(before) {
			t.Errorf("refused restores left files:\n%v\nwas\n%v", after, before)
		}
		if _, err := app.RestoreAppBackup(tarPath); err != nil {
			t.Fatal(err)
		}
		app.Store.Close()
		if n := nextStartClosed(t, dir); n != "" {
			t.Errorf("a notice after a restore that worked: %q", n)
		}
	})
}

func (s *Store) holdEditsForTest(t *testing.T, fn func()) {
	t.Helper()
	release, err := s.holdEdits("a test")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	fn()
}

// A restore that fails after the catalog was replaced is as unfinished as one that
// was killed: on the database the page says so at once, and on either engine the
// next start does, also when the catalog was edited in between.
func TestRestoreNotice_AFailurePartwayIsSaidToo(t *testing.T) {
	onEachRestoreEngine(t, func(t *testing.T, engine string) {
		dir, tarPath := restoreFixture(t, engine)
		app := nextStart(t, dir)
		prev := restoreStep
		t.Cleanup(func() { restoreStep = prev })
		// A file where the keystores folder goes, so the first keystore cannot be
		// written. It comes after the copy of the old records, which it would stop.
		restoreStep = func(step string) {
			if step == "marked" {
				_ = os.WriteFile(filepath.Join(dir, "keystores"), []byte("in the way"), 0o600)
			}
		}
		if _, err := app.RestoreAppBackup(tarPath); err == nil {
			t.Fatal("the restore reported success")
		}
		if engine == "sqlite" {
			wantNotice(t, app, saysNew, saysPartial)
			app.Store.AddCollection("Edited since")
		} else if n := app.restoreNotice(); n != "" {
			t.Errorf("the old catalog is still held in memory, and the notice says %q", n)
		}
		app.Store.Close()
		wantNotice(t, nextStart(t, dir), saysNew, saysPartial)
	})
}

// When the files changed before the note was first read (an older version opened the
// catalog, or the stage was removed), the notice does not claim to know which catalog
// is open. It says where the old one is kept.
func TestRestoreNotice_DoesNotClaimMoreThanItKnows(t *testing.T) {
	check := func(t *testing.T, dir, tarPath string) {
		t.Helper()
		first := nextStartClosed(t, dir)
		pre, _ := filepath.Glob(filepath.Join(dir, "pre-restore-*"))
		for _, w := range []string{saysUnsure, tarPath, pre[0], "Next: "} {
			if !strings.Contains(first, w) {
				t.Errorf("the notice does not say %q:\n%s", w, first)
			}
		}
		if strings.Contains(first, saysOld) || strings.Contains(first, saysNew) || strings.Contains(first, "not replaced") {
			t.Errorf("the notice claims to know which catalog is open:\n%s", first)
		}
		if again := nextStartClosed(t, dir); again != first {
			t.Errorf("the second start says %q, the first said %q", again, first)
		}
	}
	t.Run("catalog.json edited", func(t *testing.T) {
		dir, tarPath := restoreFixture(t, "json")
		killRestoreAt(t, dir, tarPath, "catalog.json")
		s := openEngineStore(t, "json", dir)
		s.AddCollection("Edited by an older version")
		s.Close()
		check(t, dir, tarPath)
	})
	t.Run("stage removed", func(t *testing.T) {
		dir, tarPath := restoreFixture(t, "sqlite")
		killRestoreAt(t, dir, tarPath, "marked")
		stages, _ := filepath.Glob(filepath.Join(dir, catalogDBName+".restore-*"))
		if len(stages) == 0 {
			t.Fatal("no stage was left")
		}
		for _, p := range stages {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
		check(t, dir, tarPath)
	})
	t.Run("catalog.db edited", func(t *testing.T) { // still the same file, so still known
		dir, tarPath := restoreFixture(t, "sqlite")
		killRestoreAt(t, dir, tarPath, "swapped")
		s := openEngineStore(t, "sqlite", dir)
		s.AddCollection("Edited by an older version")
		s.Close()
		if got := nextStartClosed(t, dir); !strings.Contains(got, saysNew) {
			t.Errorf("the notice does not say the backup's catalog is open:\n%s", got)
		}
	})
}

// Two restores, both stopped before they changed anything: the notice names the
// newer one.
func TestRestoreNotice_TheNewerOfTwoThatChangedNothing(t *testing.T) {
	onEachRestoreEngine(t, func(t *testing.T, engine string) {
		dir, tarPath := restoreFixture(t, engine)
		newer := filepath.Join(t.TempDir(), "newer backup.tar")
		b, err := os.ReadFile(tarPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(newer, b, 0o600); err != nil {
			t.Fatal(err)
		}
		killRestoreAt(t, dir, tarPath, "marked")
		killRestoreAt(t, dir, newer, "marked")
		got := nextStartClosed(t, dir)
		if !strings.Contains(got, newer) || strings.Contains(got, tarPath) || !strings.Contains(got, saysOld) {
			t.Errorf("want the newer restore %s named:\n%s", newer, got)
		}
	})
}

// A note that cannot be read, or says nothing this version understands, is not
// silence: the user is told a restore was interrupted, and can dismiss that.
func TestRestoreNotice_ADamagedNoteStillSpeaks(t *testing.T) {
	const rest = `"started":"2026-01-02T03:04:05Z","old_saved":"2026-01-02T03:04:05Z"`
	for name, note := range map[string]string{
		"cut short": `{"bac`, "empty": ``, "null": `null`, "no fields": `{}`,
		"no dates":              `{"backup":"b.tar"}`,
		"a newer version's":     `{"backup":"b.tar","left":"sideways",` + rest + `}`,
		"an odd earlier one":    `{"backup":"b.tar","earlier":{},` + rest + `}`,
		"far too large to read": `{"backup":"` + strings.Repeat("b", 1<<20) + `",` + rest + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			onEachRestoreEngine(t, func(t *testing.T, engine string) {
				t.Setenv(catalogEngineEnv, engine)
				dir := t.TempDir()
				openEngineStore(t, engine, dir).Close()
				if err := os.WriteFile(filepath.Join(dir, "restore-unfinished.json"), []byte(note), 0o600); err != nil {
					t.Fatal(err)
				}
				app := nextStart(t, dir)
				wantNotice(t, app, "note about that restore cannot be read", "Next: ", time.Now().Format("2006"))
				if n := len(app.restoreNotice()); n > 1000 {
					t.Errorf("the notice is %d characters long", n)
				}
				if err := app.dismissRestoreNotice(); err != nil {
					t.Fatal(err)
				}
				app.Store.Close()
				if n := nextStartClosed(t, dir); n != "" {
					t.Errorf("the notice came back: %q", n)
				}
			})
		})
	}
}

// The real binary says it in its log and to the page, and stops once dismissed.
func TestRestoreNotice_EndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the server binary")
	}
	bin := buildBinary(t, t.TempDir(), "obelisk-restore-notice-e2e", "")
	onEachRestoreEngine(t, func(t *testing.T, engine string) {
		dir, tarPath := restoreFixture(t, engine)
		killRestoreAt(t, dir, tarPath, firstReplaced[engine])
		start := func() (*e2eServer, map[string]any) {
			port := freePort(t)
			s := &e2eServer{cmd: exec.Command(bin, "-data", dir, "-listen", fmt.Sprintf("127.0.0.1:%d", port)),
				base: fmt.Sprintf("http://127.0.0.1:%d", port), out: &syncBuffer{}}
			s.cmd.Stdout, s.cmd.Stderr = s.out, s.out
			if err := s.cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.stop(t) })
			s.waitOpen(t)
			var h map[string]any
			if _, err := s.get("/api/health", &h); err != nil {
				t.Fatal(err)
			}
			return s, h
		}
		s, h := start()
		text, _ := h["restore_notice"].(string)
		if !strings.Contains(text, saysNew) || !strings.Contains(s.out.String(), text) {
			t.Fatalf("health says %q; the log:\n%s", text, s.out)
		}
		req, _ := http.NewRequest("POST", s.base+"/api/restore-notice/dismiss", strings.NewReader("{}"))
		req.Header.Set(requestedByHeader, requestedByValue)
		req.Header.Set("Authorization", "Bearer secret-token-should-not-travel")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		_ = json.NewDecoder(res.Body).Decode(&body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("dismiss: %d %v", res.StatusCode, body)
		}
		s.stop(t)
		s, h = start()
		if h["restore_notice"] != nil || strings.Contains(s.out.String(), "restoring") {
			t.Fatalf("after it was dismissed: %v\n%s", h, s.out)
		}
	})
}

const uiRestoreNoticeAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
let text='It stopped <b>x</b>',sent=[];
globalThis.__fetch=async(u,o)=>{const m=(o&&o.method)||'GET';sent.push(m+' '+u);
  if(u.endsWith('/dismiss'))text=undefined;
  const out=u==='/api/health'?{ok:true,version:'v',restore_notice:text}:{};
  return {status:200,ok:true,statusText:'OK',json:async()=>out,text:async()=>JSON.stringify(out)}};
(async()=>{
  await restoreNotice();
  let h=__el('#rnotice').innerHTML;
  ck(h.includes('It stopped &lt;b&gt;x&lt;/b&gt;')&&h.includes('<b>Warning:</b>')&&h.includes('Dismiss'),'the notice is not shown (escaped, with its button): '+h);
  await dismissRestoreNotice();
  ck(sent.includes('POST /api/restore-notice/dismiss'),'dismissing does not reach the server: '+sent);
  ck(__el('#rnotice').innerHTML==='','the notice stays after it is dismissed: '+__el('#rnotice').innerHTML);
  console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');
  process.exit(__fail.length?1:0);
})();
`

func TestUI_RestoreNoticeShowsAndGoes(t *testing.T) {
	runUIHarness(t, "ui_restore_notice_harness.js", uiRestoreNoticeAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so the restore notice in ui/index.html was NOT executed here.")
}
