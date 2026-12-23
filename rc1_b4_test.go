//go:build !guionly

package main

// rc1_b4_test.go: nothing may be planned, mirrored or backed up from an archive while
// a scan of it is still running.
//
// The two tests whose names start TestRC1_B4_ and do not end in _Control are expected
// to FAIL until the fix lands: today a plan made mid-scan packs only the files the
// scan has reached, and a mirror or back-up mid-scan copies only those, with no
// warning. The _Control tests pass today: the same requests, once the scan has
// finished, cover every file, so a failure cannot come from a broken request.
//
// The scan is held with scanFaultHook (pipeline.go), the seam the scan-problem tests
// use: the first two files are hashed and recorded, and every later file waits.

import (
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const rc1ScanFiles = 6

var rc1UserFile = regexp.MustCompile(`^f[0-9]\.txt$`)

// rc1HeldScan starts a scan of rc1ScanFiles files through the real route and holds it
// after two files are recorded. release lets it finish; it is also called on cleanup.
type rc1HeldScan struct {
	s       *itServer
	cid     int
	jobID   float64
	release func()
}

func rc1StartHeldScan(t *testing.T, s *itServer) *rc1HeldScan {
	t.Helper()
	files := map[string][]byte{}
	for i := 0; i < rc1ScanFiles; i++ {
		files["f"+itoa(i)+".txt"] = []byte("file number " + itoa(i) + "\n")
	}
	src := s.makeSource(files)
	cid := int(s.obj("POST", "/api/collections", map[string]any{"name": "B4"})["id"].(float64))

	var calls int32
	entered, free := make(chan struct{}), make(chan struct{})
	var enterOnce, freeOnce sync.Once
	release := func() { freeOnce.Do(func() { close(free) }) }
	scanFaultHook = func(string) string {
		if atomic.AddInt32(&calls, 1) > 2 {
			enterOnce.Do(func() { close(entered) })
			<-free
		}
		return ""
	}
	h := &rc1HeldScan{s: s, cid: cid, release: release}
	t.Cleanup(func() { // the scan must be over before the hook is taken away
		release()
		if h.jobID != 0 {
			h.waitScanEnd(t)
		}
		scanFaultHook = nil
	})
	m := s.obj("POST", "/api/collections/"+itoa(cid)+"/scan", map[string]any{"path": src})
	jid, ok := m["job_id"].(float64)
	if !ok {
		t.Fatalf("the scan did not start: %v", m)
	}
	h.jobID = jid
	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("the scan never reached the held file (broken fixture)")
	}
	// two files are in the catalog, four are not
	deadline := time.Now().Add(30 * time.Second)
	for rc1RecordedFiles(s, cid) < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("the scan recorded %d files, want 2 (broken fixture)", rc1RecordedFiles(s, cid))
		}
		time.Sleep(20 * time.Millisecond)
	}
	return h
}

func rc1RecordedFiles(s *itServer, cid int) int {
	n := 0
	for _, err := range s.app.Store.FilesOf(cid) {
		if err == nil {
			n++
		}
	}
	return n
}

// waitScanEnd waits for the scan job to leave RUNNING.
func (h *rc1HeldScan) waitScanEnd(t *testing.T) {
	t.Helper()
	if st, _ := rc1JobEnd(h.s, h.jobID); st == "" {
		t.Error("the scan job did not end")
	}
}

// rc1JobEnd waits for a job to leave RUNNING and returns its status and label.
func rc1JobEnd(s *itServer, jid float64) (status, label string) {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		for _, j := range s.arr("GET", "/api/jobs", nil) {
			jm := j.(map[string]any)
			if jm["id"].(float64) == jid && jm["status"] != "RUNNING" {
				st, _ := jm["status"].(string)
				lb, _ := jm["label"].(string)
				return st, lb
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	return "", ""
}

func rc1PlanBody(cid int) map[string]any {
	return map[string]any{"collection_id": cid, "media_kind": "CUSTOM", "target_gb": 1, "encrypted": false, "par2": 10}
}

func rc1PlannedFiles(s *itServer, cid int) (files, chunks int) {
	for _, c := range s.app.Store.Chunks(cid) {
		files += c.FileCount
		chunks++
	}
	return files, chunks
}

// B4 test 1: asking to plan an archive whose scan is running is refused, and the
// words say a scan is running. Nothing is planned.
func TestRC1_B4_PlanDuringScanIsRefused(t *testing.T) {
	s := newIT(t)
	s.setConfig(nil)
	h := rc1StartHeldScan(t, s)

	code, body := s.do("POST", "/api/plan", rc1PlanBody(h.cid))
	files, chunks := rc1PlannedFiles(s, h.cid)
	if code == 200 {
		t.Errorf("a plan made while the scan runs was accepted: it packed %d of %d files in %d package(s)", files, rc1ScanFiles, chunks)
	} else if !strings.Contains(strings.ToLower(string(body)), "scan") {
		t.Errorf("the refusal must say a scan is running; got %d: %s", code, body)
	}
	if chunks != 0 {
		t.Errorf("%d package(s) were planned during the scan, holding %d of %d files", chunks, files, rc1ScanFiles)
	}
}

// Control for test 1: once the scan has finished, the same plan covers every file.
func TestRC1_B4_PlanDuringScan_Control(t *testing.T) {
	s := newIT(t)
	s.setConfig(nil)
	h := rc1StartHeldScan(t, s)
	h.release()
	h.waitScanEnd(t)
	if n := rc1RecordedFiles(s, h.cid); n != rc1ScanFiles {
		t.Fatalf("the finished scan recorded %d files, want %d (broken fixture)", n, rc1ScanFiles)
	}
	if code, body := s.do("POST", "/api/plan", rc1PlanBody(h.cid)); code != 200 {
		t.Fatalf("the plan after the scan was refused: %d %s", code, body)
	}
	if files, _ := rc1PlannedFiles(s, h.cid); files != rc1ScanFiles {
		t.Errorf("the plan after the scan covers %d of %d files", files, rc1ScanFiles)
	}
}

// rc1Request is a request that copies the archive's files into a folder: Mirror, or
// Back up changes in mirror mode.
type rc1Request struct {
	name string
	// send makes the request and returns the status of the job it started ("" when
	// none started) and the text of any refusal.
	send func(t *testing.T, s *itServer, cid, vol int, dest string) (jobStatus, refusal string)
}

func rc1Requests() []rc1Request {
	jobOf := func(t *testing.T, s *itServer, m map[string]any) (string, string) {
		if jid, ok := m["job_id"].(float64); ok {
			st, label := rc1JobEnd(s, jid)
			return st, label
		}
		return "", ""
	}
	return []rc1Request{
		{"mirror", func(t *testing.T, s *itServer, cid, vol int, dest string) (string, string) {
			m := s.obj("POST", "/api/mirror", map[string]any{"collection_id": cid,
				"targets": []any{map[string]any{"dest_dir": dest, "volume_id": vol}}})
			if s.status(m) != 200 {
				return "", toJSONText(m)
			}
			if jobs, _ := m["jobs"].([]any); len(jobs) > 0 {
				jm, _ := jobs[0].(map[string]any)
				if e, _ := jm["error"].(string); e != "" {
					return "", e
				}
				return jobOf(t, s, jm)
			}
			return "", ""
		}},
		{"back up changes", func(t *testing.T, s *itServer, cid, vol int, dest string) (string, string) {
			m := s.obj("POST", "/api/collections/"+itoa(cid)+"/backup-changes", map[string]any{
				"volume_id": vol, "mode": "mirror", "dest_dir": dest})
			if s.status(m) != 200 {
				return "", toJSONText(m)
			}
			return jobOf(t, s, m)
		}},
	}
}

func toJSONText(m map[string]any) string {
	var b strings.Builder
	for k, v := range m {
		b.WriteString(k + "=")
		if s, ok := v.(string); ok {
			b.WriteString(s)
		}
		b.WriteString(" ")
	}
	return b.String()
}

// B4 test 2: Mirror and Back up changes copy nothing while the scan runs, and say why.
func TestRC1_B4_CopyRequestsDuringScanAreRefused(t *testing.T) {
	for _, rq := range rc1Requests() {
		t.Run(rq.name, func(t *testing.T) {
			rc1QuietDestinations(t)
			s := newIT(t)
			s.setConfig(nil)
			h := rc1StartHeldScan(t, s)
			vol := s.addVolume("B4-VOL", "lab")
			dest := t.TempDir()

			status, refusal := rq.send(t, s, h.cid, vol, dest)
			if files := rc1Files(t, dest); len(files) != 0 {
				t.Errorf("%s during the scan copied %d of %d files (job status %q)", rq.name, len(files), rc1ScanFiles, status)
			}
			if status != "FAILED" && status != "" {
				t.Errorf("%s during the scan ended %q, want it refused", rq.name, status)
			}
			if !strings.Contains(strings.ToLower(refusal), "scan") {
				t.Errorf("%s during the scan: the refusal must say a scan is running; got %q", rq.name, refusal)
			}
		})
	}
}

// Control for test 2: the same requests after the scan copy every file.
func TestRC1_B4_CopyRequestsDuringScan_Control(t *testing.T) {
	for _, rq := range rc1Requests() {
		t.Run(rq.name, func(t *testing.T) {
			rc1QuietDestinations(t)
			s := newIT(t)
			s.setConfig(nil)
			h := rc1StartHeldScan(t, s)
			h.release()
			h.waitScanEnd(t)
			vol := s.addVolume("B4-VOL", "lab")
			dest := t.TempDir()

			status, refusal := rq.send(t, s, h.cid, vol, dest)
			if status != "COMPLETED" {
				t.Fatalf("%s after the scan ended %q (%s)", rq.name, status, refusal)
			}
			// the sidecar and listing files are not counted: the user's files are
			n := 0
			for _, p := range rc1Files(t, dest) {
				if rc1UserFile.MatchString(filepath.Base(p)) {
					n++
				}
			}
			if n < rc1ScanFiles {
				t.Errorf("%s after the scan copied %d of %d files: %v", rq.name, n, rc1ScanFiles, rc1Files(t, dest))
			}
		})
	}
}

// rc1QuietDestinations stops the destination gate from reading the machine's drives.
func rc1QuietDestinations(t *testing.T) {
	t.Helper()
	oldFacts, oldVol := destFactsOf, volumeIdentityOf
	destFactsOf = func(string) destFacts { return destFacts{} }
	volumeIdentityOf = func(string, bool) (string, bool) { return "", false }
	t.Cleanup(func() { destFactsOf, volumeIdentityOf = oldFacts, oldVol })
}
