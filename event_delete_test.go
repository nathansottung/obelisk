package main

import (
	"errors"
	"testing"
)

func TestDeleteEventPreservesEventWhenClearingAssignmentsFails(t *testing.T) {
	s := openEngineStore(t, "sqlite", t.TempDir())
	archive := s.AddCollection("photos")
	folder := s.AddFolder(archive.ID, "/photos")
	event := s.AddEvent(&Event{Name: "Trip", CollectionID: archive.ID})
	file := s.UpsertFile(File{
		CollectionID: archive.ID,
		FolderID:     folder.ID,
		RelPath:      "photo.jpg",
		HashAlg:      "SHA256",
		Hash:         testHash("photo"),
	})
	if n, err := s.AssignFilesToEvent([]int{file.ID}, event.ID); n != 1 || err != nil {
		t.Fatalf("assigning file: %d changed, error %v", n, err)
	}

	backend := s.be.(*dbBackend)
	refused := errors.New("simulated file update failure")
	backend.failFileWrite = func() error { return refused }
	err := s.DeleteEvent(event.ID)
	backend.failFileWrite = nil
	if !errors.Is(err, refused) {
		t.Fatalf("DeleteEvent error = %v, want %v", err, refused)
	}
	if err := s.FlushPending(); err != nil {
		t.Fatal(err)
	}

	assertState := func(wantEvents, wantAssignments int) {
		t.Helper()
		var events, assignments int
		if err := backend.d.r.QueryRow("SELECT count(*) FROM event WHERE id = ?", event.ID).Scan(&events); err != nil {
			t.Fatal(err)
		}
		if err := backend.d.r.QueryRow("SELECT count(*) FROM file WHERE event_id = ?", event.ID).Scan(&assignments); err != nil {
			t.Fatal(err)
		}
		if events != wantEvents || assignments != wantAssignments {
			t.Fatalf("durable events = %d, assignments = %d. Want %d and %d", events, assignments, wantEvents, wantAssignments)
		}
	}
	assertState(1, 1)
	if s.Event(event.ID) == nil {
		t.Fatal("failed deletion removed the event from the live catalog")
	}
	if err := s.DeleteEvent(event.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.FlushPending(); err != nil {
		t.Fatal(err)
	}
	assertState(0, 0)
}
