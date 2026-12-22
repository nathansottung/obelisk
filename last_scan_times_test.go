//go:build !guionly

package main

import (
	"testing"
)

// LastScanTimes reads every job row, not only the newest hundred that the job list
// shows, so a scan stays known after many later jobs.
func TestStore_LastScanTimes_SurvivesManyLaterJobs(t *testing.T) {
	app := dockApp(t)
	scan := func(coll int, status string) int {
		j, err := app.Store.NewJob("scan", "Scan x")
		if err != nil {
			t.Fatal(err)
		}
		res := map[string]any{"collection_id": coll}
		if err := app.Store.FinishJob(j.ID, 1, "done", status, nil, res); err != nil {
			t.Fatal(err)
		}
		return j.ID
	}
	scan(1, "COMPLETED")
	scan(2, "FAILED") // a failed scan counts for nothing
	for i := 0; i < 150; i++ {
		j, err := app.Store.NewJob("verify", "later job")
		if err != nil {
			t.Fatal(err)
		}
		if err := app.Store.FinishJob(j.ID, 1, "done", "COMPLETED", nil, map[string]any{"collection_id": 1}); err != nil {
			t.Fatal(err)
		}
	}
	got := app.Store.LastScanTimes()
	if got[1].IsZero() {
		t.Fatalf("a scan more than 100 jobs ago must still be known: %v", got)
	}
	if _, has := got[2]; has {
		t.Fatalf("a failed scan is not a scan: %v", got)
	}
	// the newest of two scans wins
	first := got[1]
	scan(1, "COMPLETED")
	if !app.Store.LastScanTimes()[1].After(first) && !app.Store.LastScanTimes()[1].Equal(first) {
		t.Fatalf("the newest scan must win: %v", app.Store.LastScanTimes())
	}
}
