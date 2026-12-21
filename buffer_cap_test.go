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

// Writes that run together share the memory that was free when none was running:
// each takes half of what is left of it, whether or not the earlier rings have filled.
func TestReserveBuffer_WritesTogetherHalveWhatIsLeft(t *testing.T) {
	withCgroup(t, nil)
	for _, filled := range []bool{false, true} {
		for _, freeGiB := range []int64{12, 16, 20, 24, 32} {
			withMemory(t, MemInfo{AvailableBytes: freeGiB * gibT})
			var rels []func()
			taken := int64(0)
			for i, div := range []int64{2, 4, 8} {
				gb, _, rel := reserveBuffer(64, 64)
				rels = append(rels, rel)
				if want := freeGiB * gibT / div; ringBytes(gb, 64) != want {
					t.Errorf("free %d GiB, write %d (rings filled %v): got %d bytes, want %d", freeGiB, i+1, filled, ringBytes(gb, 64), want)
				}
				taken += ringBytes(gb, 64)
				if filled { // the ring is allocated: that memory is no longer free
					withMemory(t, MemInfo{AvailableBytes: freeGiB*gibT - taken})
				}
			}
			for _, r := range rels {
				r()
			}
			if bufferReserved != 0 {
				t.Fatalf("reserved after release: %d", bufferReserved)
			}
		}
	}
	// Only the total known (macOS): half of it is the idle figure, so 16 GiB gives 4, 2, 1.
	for _, c := range []struct {
		total int64
		want  [3]int64
	}{{16, [3]int64{4, 2, 1}}, {32, [3]int64{8, 4, 2}}} {
		withMemory(t, MemInfo{TotalBytes: c.total * gibT})
		var rels []func()
		for i := 0; i < 3; i++ {
			gb, _, rel := reserveBuffer(64, 64)
			rels = append(rels, rel)
			if ringBytes(gb, 64) != c.want[i]*gibT {
				t.Errorf("total %d GiB, write %d: got %d, want %d GiB", c.total, i+1, ringBytes(gb, 64), c.want[i])
			}
		}
		for _, r := range rels {
			r()
		}
	}
	// Once nothing is reserved the idle figure is read again.
	withMemory(t, MemInfo{AvailableBytes: 8 * gibT})
	gb, _, rel := reserveBuffer(64, 64)
	rel()
	if ringBytes(gb, 64) != 4*gibT {
		t.Errorf("after everything ended the idle memory is read again: got %d", ringBytes(gb, 64))
	}
}

// When the budget is used up the dialog still shows a real size: the two-block minimum.
func TestBufferRoom_ShowsTheRealSizeWhenUsedUp(t *testing.T) {
	withCgroup(t, nil)
	withMemory(t, MemInfo{AvailableBytes: 16 * gibT})
	var rels []func()
	for i := 0; i < 8; i++ {
		_, _, rel := reserveBuffer(64, 64)
		rels = append(rels, rel)
	}
	defer func() {
		for _, r := range rels {
			r()
		}
	}()
	if gb, known := bufferRoomGB(64); !known || gb != 0.125 {
		t.Errorf("used up: got %v GB, want 0.125 (two 64 MB blocks)", gb)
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
	// v1: total_inactive_file is preferred wherever it stands in the file.
	withCgroup(t, map[string]string{
		"/proc/self/cgroup":                             "4:memory:/g\n",
		"/sys/fs/cgroup/memory/g/memory.limit_in_bytes": fmt.Sprint(2 * gibT),
		"/sys/fs/cgroup/memory/g/memory.usage_in_bytes": fmt.Sprint(2 * gibT),
		"/sys/fs/cgroup/memory/g/memory.stat":           "total_inactive_file " + fmt.Sprint(gibT) + "\ninactive_file 5\n",
	})
	if got, _ := availableMemory(); got != gibT {
		t.Errorf("v1 should use total_inactive_file even when inactive_file comes first: got %d", got)
	}
	withCgroup(t, map[string]string{
		"/proc/self/cgroup":                             "4:memory:/g\n",
		"/sys/fs/cgroup/memory/g/memory.limit_in_bytes": fmt.Sprint(2 * gibT),
		"/sys/fs/cgroup/memory/g/memory.usage_in_bytes": fmt.Sprint(2 * gibT),
		"/sys/fs/cgroup/memory/g/memory.stat":           "inactive_file 5\ntotal_inactive_file " + fmt.Sprint(gibT) + "\n",
	})
	if got, _ := availableMemory(); got != gibT {
		t.Errorf("v1 order: got %d", got)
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
