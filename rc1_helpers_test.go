//go:build !guionly

package main

// Helpers shared by the release candidate blocker tests.

import (
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// rc1UserFile matches the made-up user files the blocker tests copy.
var rc1UserFile = regexp.MustCompile(`^f[0-9]\.txt$`)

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

// rc1QuietDestinations stops the destination gate from reading the machine's drives.
func rc1QuietDestinations(t *testing.T) {
	t.Helper()
	oldFacts, oldVol := destFactsOf, volumeIdentityOf
	destFactsOf = func(string) destFacts { return destFacts{} }
	volumeIdentityOf = func(string, bool) (string, bool) { return "", false }
	t.Cleanup(func() { destFactsOf, volumeIdentityOf = oldFacts, oldVol })
}

// confirmDriveForTests adds confirm_drive to a write, mirror or back-up request that does
// not say, as a person who has been asked about an unidentified drive would. Tests that
// are not about drive identity write to made-up volumes whose drive reads no serial;
// the tests of the question itself send the field themselves.
func confirmDriveForTests(method, path string, body any) any {
	m, ok := body.(map[string]any)
	if !ok || method != "POST" {
		return body
	}
	if !strings.HasSuffix(path, "/write") && path != "/api/mirror" && !strings.HasSuffix(path, "/backup-changes") {
		return body
	}
	if _, said := m["confirm_drive"]; said {
		return body
	}
	out := make(map[string]any, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	out["confirm_drive"] = true
	// A mirror to several drives takes the answer for each one.
	if targets, ok := m["targets"].([]any); ok {
		each := make([]any, len(targets))
		for i, x := range targets {
			each[i] = x
			if tm, ok := x.(map[string]any); ok {
				each[i] = confirmedParams(tm)
			}
		}
		out["targets"] = each
	}
	return out
}

// confirmedParams is params with confirm_drive set, for a gated operation whose test is not
// about the drive question.
func confirmedParams(params map[string]any) map[string]any {
	out := make(map[string]any, len(params)+1)
	for k, v := range params {
		out[k] = v
	}
	out["confirm_drive"] = true
	return out
}

// stubOneDrive makes every folder read as the one made-up drive named.
func stubOneDrive(t *testing.T, name string) {
	t.Helper()
	rc1Identity(t, func(string) (string, string) { return "SER-" + name, "PART-" + name })
}

// giveOneDrive records the made-up drive on the volume and makes every folder read as
// it, for a test that is not about drive identity but writes where the app checks it.
func giveOneDrive(t *testing.T, store *Store, vol int, name string) {
	t.Helper()
	stubOneDrive(t, name)
	v := store.Volume(vol)
	v.Serial, v.PartitionID = "SER-"+name, "PART-"+name
	store.UpdateVolume(v)
}

// stubDrivePerFolder makes each folder given to the returned function a made-up drive of
// its own, recorded on the volume. Every other folder reads as the system disk.
func stubDrivePerFolder(t *testing.T) func(store *Store, vol int, folder string) {
	t.Helper()
	var mu sync.Mutex
	onto := map[string]string{}
	rc1Identity(t, func(p string) (string, string) {
		mu.Lock()
		defer mu.Unlock()
		for root, name := range onto {
			if rc1Under(p, root) {
				return "SER-" + name, "PART-" + name
			}
		}
		return "SER-SYSTEM", "PART-SYSTEM"
	})
	return func(store *Store, vol int, folder string) {
		mu.Lock()
		name := itoa(vol)
		onto[folder] = name
		mu.Unlock()
		v := store.Volume(vol)
		v.Serial, v.PartitionID = "SER-"+name, "PART-"+name
		store.UpdateVolume(v)
	}
}

// checkNoDriveMark fails if a current copy is marked "drive not confirmed". A test whose
// drives can all be checked expects none.
func checkNoDriveMark(t *testing.T, store *Store) {
	t.Helper()
	for _, c := range store.Chunks(0) {
		for _, cp := range c.Copies {
			if cp.DriveUnconfirmed && !cp.Superseded {
				t.Errorf("%s: the copy on volume %d is marked drive not confirmed, on a drive that can be checked", c.Name, cp.VolumeID)
			}
		}
	}
}
