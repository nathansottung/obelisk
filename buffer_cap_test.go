//go:build !guionly

package main

import (
	"fmt"
	"strings"
	"testing"
)

func withMemory(t *testing.T, m MemInfo) {
	old := memoryNow
	memoryNow = func() MemInfo { return m }
	t.Cleanup(func() { memoryNow = old })
}

func TestCapBuffer(t *testing.T) {
	withMemory(t, MemInfo{TotalBytes: 16e9, AvailableBytes: 8e9})
	if got, note := capBuffer(64); got != 4 || !strings.Contains(note, "instead of 64.0 GB") {
		t.Errorf("a request over the cap: got %v %q, want 4 and a note", got, note)
	}
	if got, note := capBuffer(2); got != 2 || note != "" {
		t.Errorf("a request under the cap is used as asked: got %v %q", got, note)
	}
	withMemory(t, MemInfo{})
	if got, note := capBuffer(16); got != bufferUnknownGB || !strings.Contains(note, "could not be read") {
		t.Errorf("unreadable memory: got %v %q, want the small safe value and a note", got, note)
	}
}

// A write asked for far more buffer than is free uses the smaller one, says so in
// its result, and writes the same bytes.
func TestWrite_BufferIsCappedToFreeMemory(t *testing.T) {
	s := newIT(t)
	s.setConfig(nil)
	src := s.makeSource(map[string][]byte{"a.txt": []byte("buffer cap test data\n")})
	c := s.scanPlanBuild(src, 1, false, 10)
	pid := int(c["id"].(float64))
	vid := s.addVolume("BUF-A", "lab")

	withMemory(t, MemInfo{TotalBytes: 4e9, AvailableBytes: 2e9})
	resultOf := func(m map[string]any) map[string]any {
		s.job(m)
		for _, j := range s.arr("GET", "/api/jobs", nil) {
			if jm := j.(map[string]any); jm["id"] == m["job_id"] {
				r, _ := jm["result"].(map[string]any)
				return r
			}
		}
		t.Fatal("job not found")
		return nil
	}
	r := resultOf(s.obj("POST", fmt.Sprintf("/api/chunks/%d/write", pid), map[string]any{"dest_dir": t.TempDir(), "volume_id": vid, "buffer_gb": 64}))
	if note, _ := r["buffer_note"].(string); !strings.Contains(note, "instead of 64.0 GB") {
		t.Fatalf("the result should say the buffer was made smaller: %v", r)
	}
	if rb, _ := r["ring_buffer"].(map[string]any); rb == nil || rb["buffer_blocks"].(float64) > 16 {
		t.Fatalf("the ring should hold at most 1 GB of 64 MB blocks: %v", r["ring_buffer"])
	}
	if ok, _ := r["verify_ok"].(bool); !ok {
		t.Fatalf("the smaller buffer must not change the result: %v", r)
	}
	r = resultOf(s.obj("POST", fmt.Sprintf("/api/chunks/%d/write", pid), map[string]any{"dest_dir": t.TempDir(), "volume_id": vid, "buffer_gb": 0.25}))
	if _, has := r["buffer_note"]; has {
		t.Fatalf("a buffer under the cap needs no note: %v", r)
	}
}
