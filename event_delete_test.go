//go:build !guionly

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A refused deletion of an event changes nothing, wherever it fails: the event
// and its files' assignments are still there in memory and on disk, after a later
// flush and after a reopen, and other changes are kept. Trying again then works.
func TestDeleteEvent_AFailureChangesNothing(t *testing.T) {
	refused := errors.New("simulated failure")
	fail := func() error { return refused }
	// refuseSQL makes the database itself refuse a change to table.
	refuseSQL := func(change, table string) func(*testing.T, *Store) func() {
		return func(t *testing.T, s *Store) func() {
			if err := s.FlushPending(); err != nil {
				t.Fatal(err)
			}
			w := s.be.(*dbBackend).d.w
			if _, err := w.Exec("CREATE TRIGGER refuse_test BEFORE " + change + " ON " + table +
				" BEGIN SELECT RAISE(ABORT, 'simulated failure'); END"); err != nil {
				t.Fatal(err)
			}
			return func() {
				// The trigger goes in the open transaction, if a save left one.
				var err error
				if tx := s.be.(*dbBackend).tx; tx != nil {
					_, err = tx.Exec("DROP TRIGGER refuse_test")
				} else {
					_, err = w.Exec("DROP TRIGGER refuse_test")
				}
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	saveFails := func(_ *testing.T, s *Store) func() {
		s.failSave = fail
		return func() { s.failSave = nil }
	}
	for _, c := range []struct {
		name, engine string
		batch        bool // inside a batched job, with a change not yet saved
		arm          func(*testing.T, *Store) func()
	}{
		{"json save", "json", false, saveFails},
		{"save before commit", "sqlite", false, saveFails},
		{"clearing the files", "sqlite", false, func(_ *testing.T, s *Store) func() {
			b := s.be.(*dbBackend)
			b.failFileWrite = fail
			return func() { b.failFileWrite = nil }
		}},
		{"commit", "sqlite", false, func(_ *testing.T, s *Store) func() {
			b := s.be.(*dbBackend)
			b.failCommit = fail
			return func() { b.failCommit = nil }
		}},
		{"commit in a batch", "sqlite", true, func(_ *testing.T, s *Store) func() {
			b, n := s.be.(*dbBackend), 0
			b.failCommit = func() error { // the change already waiting commits first
				if n++; n == 1 {
					return nil
				}
				return refused
			}
			return func() { b.failCommit = nil }
		}},
		{"event row refused", "sqlite", false, refuseSQL("DELETE", "event")},
		{"audit entry refused", "sqlite", false, refuseSQL("INSERT", "audit")},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			s := openEngineStore(t, c.engine, dir)
			archive := s.AddCollection("photos")
			folder := s.AddFolder(archive.ID, "/photos")
			before := s.AddEvent(&Event{Name: "Before", CollectionID: archive.ID})
			event := s.AddEvent(&Event{Name: "Trip", CollectionID: archive.ID})
			after := s.AddEvent(&Event{Name: "After", CollectionID: archive.ID})
			add := func(name string, eventID int) int {
				t.Helper()
				f, err := s.UpsertFileErr(File{CollectionID: archive.ID, FolderID: folder.ID, RelPath: name,
					HashAlg: "SHA256", Hash: testHash(name)})
				if err != nil {
					t.Fatal(err)
				}
				if n, err := s.AssignFilesToEvent([]int{f.ID}, eventID); n != 1 || err != nil {
					t.Fatalf("assigning %s: %d changed, error %v", name, n, err)
				}
				return f.ID
			}
			want := map[int]int{add("a.jpg", event.ID): event.ID, add("b.jpg", event.ID): event.ID,
				add("other.jpg", after.ID): after.ID}
			check := func(when string, eventIDs ...int) {
				t.Helper()
				got := s.c.Events
				ok := len(got) == len(eventIDs)
				for i := 0; ok && i < len(got); i++ {
					ok = got[i].ID == eventIDs[i]
				}
				if !ok {
					t.Errorf("%s: %d events, want %v", when, len(got), eventIDs)
				}
				for id, ev := range want {
					if f, err := s.fileLocked(id); err != nil || f == nil || f.EventID != ev {
						t.Errorf("%s: file %d = %+v (error %v), want it in event %d", when, id, f, err, ev)
					}
				}
			}
			reopen := func() {
				t.Helper()
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
				s = openEngineStore(t, c.engine, dir)
			}
			if err := s.FlushPending(); err != nil {
				t.Fatal(err)
			}
			if c.batch {
				s.BeginBatch()
				want[add("waiting.jpg", event.ID)] = event.ID
			}

			disarm := c.arm(t, s)
			if c.name == "audit entry refused" {
				s.be.auditAdd(Audit{Action: "test"})
			}
			err := s.DeleteEvent(event.ID)
			disarm()
			if err == nil || !strings.Contains(err.Error(), refused.Error()) {
				t.Fatalf("DeleteEvent error = %v, want %v", err, refused)
			}
			check("after the failure", before.ID, event.ID, after.ID)
			// What a crash now would leave on disk.
			if c.engine == "json" {
				var disk catalog
				b, err := os.ReadFile(filepath.Join(dir, "catalog.json"))
				if err == nil {
					err = json.Unmarshal(b, &disk)
				}
				if err != nil || len(disk.Events) != 3 {
					t.Errorf("catalog.json holds %d events (error %v), want 3", len(disk.Events), err)
				}
			} else {
				var events, files int
				if err := s.be.(*dbBackend).d.r.QueryRow(`SELECT (SELECT count(*) FROM event),
					(SELECT count(*) FROM file WHERE event_id <> 0)`).Scan(&events, &files); err != nil {
					t.Fatal(err)
				}
				if events != 3 || files != len(want) {
					t.Errorf("on disk: %d events and %d assigned files, want 3 and %d", events, files, len(want))
				}
			}
			if c.batch {
				if err := s.EndBatch(); err != nil {
					t.Errorf("EndBatch: %v", err)
				}
			}
			if err := s.FlushPending(); err != nil {
				t.Errorf("later flush: %v", err)
			}
			check("after a later flush", before.ID, event.ID, after.ID)
			reopen()
			check("after a reopen", before.ID, event.ID, after.ID)

			if err := s.DeleteEvent(event.ID); err != nil {
				t.Fatal(err)
			}
			for id, ev := range want {
				if ev == event.ID {
					want[id] = 0
				}
			}
			check("after the retry", before.ID, after.ID)
			reopen()
			check("after the retry and a reopen", before.ID, after.ID)
		})
	}
}
