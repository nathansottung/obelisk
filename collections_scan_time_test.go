//go:build !guionly

package main

import (
	"fmt"
	"testing"
)

// GET /api/collections says when each archive was last scanned, from the finished scan
// jobs: the Archives page uses it to tell a compare that is older than the catalog.
func TestCollections_LastScanAt(t *testing.T) {
	s := newIT(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	coll := s.obj("POST", "/api/collections", map[string]any{"name": "S"})
	other := s.obj("POST", "/api/collections", map[string]any{"name": "Other"})
	cid := int(coll["id"].(float64))
	find := func(id float64) map[string]any {
		for _, r := range s.arr("GET", "/api/collections", nil) {
			if m := r.(map[string]any); m["id"].(float64) == id {
				return m
			}
		}
		t.Fatalf("archive %v missing", id)
		return nil
	}
	if v, has := find(coll["id"].(float64))["last_scan_at"]; has {
		t.Fatalf("an archive that was never scanned has no last_scan_at: %v", v)
	}
	s.job(s.obj("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src}))
	if v, _ := find(coll["id"].(float64))["last_scan_at"].(string); v == "" {
		t.Fatalf("a scanned archive must carry last_scan_at: %v", find(coll["id"].(float64)))
	}
	if v, has := find(other["id"].(float64))["last_scan_at"]; has {
		t.Fatalf("another archive's scan must not count: %v", v)
	}
}
