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

func withCgroup(t *testing.T, files map[string]string) {
	old := cgroupRead
	cgroupRead = func(p string) (string, bool) { v, ok := files[p]; return v, ok }
	t.Cleanup(func() { cgroupRead = old })
}

const gibT = int64(1) << 30

func TestReserveBuffer_UsesOneUnitAndSaysTheRealSize(t *testing.T) {
	withCgroup(t, nil)
	withMemory(t, MemInfo{TotalBytes: 16 * gibT, AvailableBytes: 8 * gibT})
	// Half of 8 GiB is 4 GiB: asking for exactly that is fine, a little more is cut.
	gb, note, rel := reserveBuffer(4, 64)
	rel()
	if note != "" || ringBytes(gb, 64) != 4*gibT {
		t.Errorf("4 GB under a 4 GB cap: got %v GB %q", gb, note)
	}
	gb, note, rel = reserveBuffer(4.5, 64)
	rel()
	if ringBytes(gb, 64) != 4*gibT || !strings.Contains(note, "4.0 GB") || !strings.Contains(note, "4.5 GB") {
		t.Errorf("a request over the cap: got %v GB, ring %d, note %q; the note must state the size really used", gb, ringBytes(gb, 64), note)
	}
	gb, note, rel = reserveBuffer(64, 64)
	rel()
	if !strings.Contains(note, "instead of 64.0 GB") {
		t.Errorf("note %q", note)
	}
}

func TestReserveBuffer_TinyMemoryStatesTheTwoBlockMinimum(t *testing.T) {
	withCgroup(t, nil)
	withMemory(t, MemInfo{AvailableBytes: 40 << 20})
	gb, note, rel := reserveBuffer(8, 64)
	defer rel()
	// The ring never holds fewer than two blocks, so that is what is really used.
	if ringBytes(gb, 64) != 128<<20 || !strings.Contains(note, "128 MB") {
		t.Errorf("got ring %d, note %q", ringBytes(gb, 64), note)
	}
}

func TestReserveBuffer_UnreadableMemoryUsesASmallValue(t *testing.T) {
	withCgroup(t, nil)
	withMemory(t, MemInfo{})
	gb, note, rel := reserveBuffer(16, 64)
	defer rel()
	if ringBytes(gb, 64) != gibT || !strings.Contains(note, "could not be read") {
		t.Errorf("got ring %d, note %q", ringBytes(gb, 64), note)
	}
}

// Writes that run together share one budget. The memory the first write's buffer has
// already taken is no longer free, so it is not counted twice: the budget is the share
// of (free + reserved), less what is reserved.
func TestReserveBuffer_WritesTogetherShareOneBudget(t *testing.T) {
	withCgroup(t, nil)
	withMemory(t, MemInfo{AvailableBytes: 16 * gibT})
	g1, n1, r1 := reserveBuffer(3, 64)
	if n1 != "" || ringBytes(g1, 64) != 3*gibT {
		t.Errorf("first: %v %q", g1, n1)
	}
	// The first ring has filled: 3 GiB of the 16 are gone from "free".
	withMemory(t, MemInfo{AvailableBytes: 13 * gibT})
	g2, n2, r2 := reserveBuffer(8, 64)
	if ringBytes(g2, 64) != 5*gibT || n2 == "" {
		t.Errorf("second should get half of (13+3) less the 3 held = 5 GiB, got ring %d note %q", ringBytes(g2, 64), n2)
	}
	r1()
	r1() // releasing twice must not give back more than was taken
	r2()
	if bufferReserved != 0 {
		t.Errorf("reserved after both released: %d", bufferReserved)
	}
}

// Only total memory known (macOS): up to a quarter of it, as Settings suggests.
func TestReserveBuffer_OnlyTotalKnownAllowsAQuarter(t *testing.T) {
	withCgroup(t, nil)
	withMemory(t, MemInfo{TotalBytes: 16 * gibT})
	gb, note, rel := reserveBuffer(8, 64)
	defer rel()
	if ringBytes(gb, 64) != 4*gibT || !strings.Contains(note, "4.0 GB") || !strings.Contains(note, "could not be read") {
		t.Errorf("got ring %d, note %q", ringBytes(gb, 64), note)
	}
}

// The buffer is held for the copy only, not through the read-back that follows.
func TestWrite_BufferIsReleasedBeforeTheReadBack(t *testing.T) {
	withCgroup(t, nil)
	withMemory(t, MemInfo{AvailableBytes: 8 * gibT})
	s := newIT(t)
	s.setConfig(nil)
	src := s.makeSource(map[string][]byte{"a.txt": []byte("release test\n")})
	c := s.scanPlanBuild(src, 1, false, 10)
	pid := int(c["id"].(float64))
	vid := s.addVolume("REL-A", "lab")
	held := int64(-1)
	_, err := s.app.WriteChunk(pid, t.TempDir(), 1, 64, 0, vid, func(p float64, msg string) {
		if msg == "read-back verify" {
			bufferMu.Lock()
			held = bufferReserved
			bufferMu.Unlock()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if held != 0 {
		t.Fatalf("%d bytes were still reserved during the read-back", held)
	}
}

// A container's memory limit counts: the smaller of what the machine and the cgroup have left.
func TestAvailableMemory_TakesTheCgroupLimit(t *testing.T) {
	withMemory(t, MemInfo{AvailableBytes: 64 * gibT})
	withCgroup(t, map[string]string{
		"/proc/self/cgroup":             "0::/\n",
		"/sys/fs/cgroup/memory.max":     fmt.Sprint(2 * gibT),
		"/sys/fs/cgroup/memory.current": fmt.Sprint(gibT),
	})
	if got, ok := availableMemory(); !ok || got != gibT {
		t.Errorf("cgroup v2: got %d %v, want 1 GiB", got, ok)
	}
	withCgroup(t, map[string]string{"/sys/fs/cgroup/memory.max": "max", "/sys/fs/cgroup/memory.current": "123"})
	if got, _ := availableMemory(); got != 64*gibT {
		t.Errorf("no cgroup limit: got %d", got)
	}
	withCgroup(t, map[string]string{
		"/proc/self/cgroup": "4:memory:/docker/abc\n",
		"/sys/fs/cgroup/memory/docker/abc/memory.limit_in_bytes": fmt.Sprint(gibT),
		"/sys/fs/cgroup/memory/docker/abc/memory.usage_in_bytes": fmt.Sprint(gibT / 2),
	})
	if got, _ := availableMemory(); got != gibT/2 {
		t.Errorf("cgroup v1: got %d, want half a GiB", got)
	}
	// Page cache the kernel can drop (inactive_file) is not "used".
	withCgroup(t, map[string]string{
		"/proc/self/cgroup":             "0::/\n",
		"/sys/fs/cgroup/memory.max":     fmt.Sprint(2 * gibT),
		"/sys/fs/cgroup/memory.current": fmt.Sprint(2*gibT - 1<<20),
		"/sys/fs/cgroup/memory.stat":    "anon 1000\ninactive_file " + fmt.Sprint(gibT) + "\n",
	})
	if got, _ := availableMemory(); got != gibT+1<<20 {
		t.Errorf("inactive file cache must be subtracted from used: got %d", got)
	}
	withCgroup(t, map[string]string{"/sys/fs/cgroup/memory/memory.limit_in_bytes": "9223372036854771712", "/sys/fs/cgroup/memory/memory.usage_in_bytes": "5"})
	if got, _ := availableMemory(); got != 64*gibT {
		t.Errorf("v1 'no limit' value must be ignored: got %d", got)
	}
}

// A write asked for far more buffer than is free uses the smaller one, says so in
// its result, and writes the same bytes.
func TestWrite_BufferIsCappedToFreeMemory(t *testing.T) {
	withCgroup(t, nil)
	s := newIT(t)
	s.setConfig(nil)
	src := s.makeSource(map[string][]byte{"a.txt": []byte("buffer cap test data\n")})
	c := s.scanPlanBuild(src, 1, false, 10)
	pid := int(c["id"].(float64))
	vid := s.addVolume("BUF-A", "lab")

	withMemory(t, MemInfo{TotalBytes: 4 * gibT, AvailableBytes: 2 * gibT})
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
	if note, _ := r["buffer_note"].(string); !strings.Contains(note, "instead of 64.0 GB") || !strings.Contains(note, "1.0 GB") {
		t.Fatalf("the result should say the buffer was made smaller, and to what: %v", r)
	}
	if rb, _ := r["ring_buffer"].(map[string]any); rb == nil || rb["buffer_blocks"].(float64) != 16 {
		t.Fatalf("the ring should hold 1 GiB of 64 MB blocks: %v", r["ring_buffer"])
	}
	if ok, _ := r["verify_ok"].(bool); !ok {
		t.Fatalf("the smaller buffer must not change the result: %v", r)
	}
	r = resultOf(s.obj("POST", fmt.Sprintf("/api/chunks/%d/write", pid), map[string]any{"dest_dir": t.TempDir(), "volume_id": vid, "buffer_gb": 0.25}))
	if _, has := r["buffer_note"]; has {
		t.Fatalf("a buffer under the cap needs no note: %v", r)
	}
}
