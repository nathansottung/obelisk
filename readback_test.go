//go:build !guionly

package main

// readback_test.go — the read-back after a write reads past the system's cache
// where it can, falls back where it cannot, and says which it did.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sumHex(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func readBackBytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i>>8)
	}
	return b
}

// The cache-bypassing reader returns the same bytes as a normal read, at sizes
// either side of the sector size.
func TestReadBack_SameBytesAsNormalRead(t *testing.T) {
	for _, n := range []int{0, 1, 4095, 4096, 4097, 1<<20 + 3} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			data := readBackBytes(n)
			p := filepath.Join(t.TempDir(), "f")
			f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := f.Write(data); err != nil {
				t.Fatal(err)
			}
			if err := f.Sync(); err != nil {
				t.Fatal(err)
			}
			got, kind, err := hashReadBack(f)
			if err != nil {
				t.Fatal(err)
			}
			if got != sumHex(data) {
				t.Errorf("hash differs from the bytes written (kind %s)", kind)
			}
			if kind == readBackCached {
				t.Errorf("this platform can read past the cache, but the read was recorded as a normal read")
			}
		})
	}
}

// A cache-bypassing open that fails falls back to a normal read, which is recorded.
func TestReadBack_FallsBackAndSaysSo(t *testing.T) {
	orig := openUncachedRead
	openUncachedRead = func(*os.File) (*uncachedReader, error) {
		return nil, fmt.Errorf("%w: not supported here", errNoUncachedRead)
	}
	t.Cleanup(func() { openUncachedRead = orig })
	data := readBackBytes(5000)
	f, err := os.CreateTemp(t.TempDir(), "f")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	got, kind, err := hashReadBack(f)
	if err != nil || got != sumHex(data) {
		t.Fatalf("fallback read: %v, hash ok=%v", err, got == sumHex(data))
	}
	if kind != readBackCached {
		t.Errorf("kind = %s, want the fallback recorded as cached", kind)
	}
}

// A read that fails after the open succeeded is an error, never a silent fall back.
func TestReadBack_ReadFailureIsNotSilentlyRetriedFromCache(t *testing.T) {
	orig := openUncachedRead
	openUncachedRead = func(*os.File) (*uncachedReader, error) {
		return &uncachedReader{Reader: failingReader{}, Close: func() error { return nil }, Kind: readBackUncached}, nil
	}
	t.Cleanup(func() { openUncachedRead = orig })
	f, err := os.CreateTemp(t.TempDir(), "f")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, _, err := hashReadBack(f); err == nil {
		t.Fatal("a failed read from the drive was answered from the cache")
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("I/O error") }

// A staged file on the authorized destination (an exclusive handle) is read back
// past the cache too, through the same handle.
func TestReadBack_StagedFileIsReadPastCache(t *testing.T) {
	if !destGuardAvailable {
		t.Skip("no destination guard on this platform")
	}
	app, _ := newTestApp(t, nativeTools(t))
	d, err := app.Store.AuthorizeDestination(createdForTest(t, app, filepath.Join(t.TempDir(), "out")))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	data := readBackBytes(1<<20 + 3)
	tmp, f, err := d.stagingFor("x.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := d.VerifyStage(tmp, sumHex(data)); err != nil {
		t.Fatal(err)
	}
	if k := d.reads.kind(); k == "" || k == readBackCached {
		t.Errorf("read kind recorded = %q, want a read past the cache", k)
	}
	if err := d.VerifyStage(tmp, sumHex(append(data, 1))); err == nil {
		t.Error("a different digest verified")
	}
}

// The write's own result and its check record say how it was read.
func readBackWrite(t *testing.T) (map[string]any, *Chunk) {
	app, _ := newTestApp(t, nativeTools(t))
	src, refs := makeSource(t)
	c := app.Store.AddChunk(Chunk{
		Name: "READBACK-PKG", Status: "PLANNED", MediaKind: "CUSTOM",
		TargetBytes: 1 << 30, DataBytes: 4096, FileCount: len(refs),
		SrcRoot: src, HashAlg: "SHA256", Par2: 5, Encrypted: false,
		Files: append([]ChunkFileRef{}, refs...),
	})
	if err := app.BuildChunk(c.ID, noProg); err != nil {
		t.Fatal(err)
	}
	vol := app.Store.AddVolume(Volume{Label: "RB-01", Kind: "HDD", Location: "office"})
	res, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, vol.ID, noProg)
	if err != nil {
		t.Fatal(err)
	}
	return res, app.Store.Chunk(c.ID)
}

func lastCheckNote(c *Chunk) string {
	for i := len(c.VerifyEvents) - 1; i >= 0; i-- {
		return c.VerifyEvents[i].Note
	}
	return ""
}

func testWriteSaysHowItWasRead(t *testing.T, wantCached bool) {
	res, c := readBackWrite(t)
	got, _ := res["read_back"].(string)
	note := lastCheckNote(c)
	cachedWords := readBackCached.Words()
	if wantCached {
		if got != cachedWords || !strings.Contains(note, cachedWords) {
			t.Errorf("result %q, check note %q: want the cached wording", got, note)
		}
		return
	}
	if got == "" || got == cachedWords || !strings.Contains(note, got) {
		t.Errorf("result %q, check note %q: want a read past the cache, in the note", got, note)
	}
}

func TestReadBack_WriteResultAndCheckNoteSayHowItWasRead(t *testing.T) {
	testWriteSaysHowItWasRead(t, false)
}

func TestReadBack_WriteWithoutGuardSaysHowItWasRead(t *testing.T) {
	orig := destGuardAvailable
	destGuardAvailable = false
	t.Cleanup(func() { destGuardAvailable = orig })
	testWriteSaysHowItWasRead(t, false)
}

func TestReadBack_WriteSaysWhenItFellBack(t *testing.T) {
	orig := openUncachedRead
	openUncachedRead = func(*os.File) (*uncachedReader, error) { return nil, fmt.Errorf("%w: refused", errNoUncachedRead) }
	t.Cleanup(func() { openUncachedRead = orig })
	testWriteSaysHowItWasRead(t, true)
}

// The job list shows how the read-back was done: destNotes, which the job rows
// call, writes the read_back text of a job's result.
func TestReadBack_UIShowsHowItWasRead(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	ui := string(b)
	i := strings.Index(ui, "function destNotes(j)")
	if i < 0 {
		t.Fatal("no destNotes in the page")
	}
	body := ui[i:]
	if k := strings.Index(body, "\n// jobMessages"); k > 0 {
		body = body[:k]
	}
	if !strings.Contains(body, "result.read_back") || !strings.Contains(body, "After writing, each file was ${esc(rb)}") {
		t.Error("destNotes does not show the read_back of a job's result")
	}
	row := ""
	for _, line := range strings.Split(ui, "\n") {
		if strings.Contains(line, "esc(jobLabel(j))") && strings.Contains(line, "<tr>") {
			row = line
			break
		}
	}
	if !strings.Contains(row, "${destNotes(j)}") {
		t.Error("the job rows do not show destNotes")
	}
}

// An error that is not "this cannot be done here" is returned, never answered
// from the cache.
func TestReadBack_OtherOpenErrorIsReturnedNotReadFromCache(t *testing.T) {
	orig := openUncachedRead
	openUncachedRead = func(*os.File) (*uncachedReader, error) { return nil, errors.New("the device is not ready") }
	t.Cleanup(func() { openUncachedRead = orig })
	f, err := os.CreateTemp(t.TempDir(), "f")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write([]byte("bytes")); err != nil {
		t.Fatal(err)
	}
	if h, kind, err := hashReadBack(f); err == nil {
		t.Fatalf("an unexpected open error was read from the cache instead (hash %s, kind %s)", h, kind)
	}
}

// A file already there with the same bytes is credited from a read, and that read
// is counted: a write over an identical file says how it was read.
func TestReadBack_IdenticalExistingFileIsCounted(t *testing.T) {
	for _, guard := range []bool{true, false} {
		t.Run(fmt.Sprint("guard=", guard), func(t *testing.T) {
			if guard && !destGuardAvailable {
				t.Skip("no destination guard on this platform")
			}
			orig, origOpen := destGuardAvailable, openUncachedRead
			destGuardAvailable = guard
			openUncachedRead = func(*os.File) (*uncachedReader, error) { return nil, fmt.Errorf("%w: refused", errNoUncachedRead) }
			t.Cleanup(func() { destGuardAvailable, openUncachedRead = orig, origOpen })
			app, _ := newTestApp(t, nativeTools(t))
			dir := createdForTest(t, app, filepath.Join(t.TempDir(), "out"))
			data := readBackBytes(5000)
			if err := os.WriteFile(filepath.Join(dir, "same.bin"), data, 0o644); err != nil {
				t.Fatal(err)
			}
			o, err := app.openOutFolder(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer o.Close()
			tmp, f, err := o.Create("same.bin")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write(data); err != nil {
				t.Fatal(err)
			}
			if err := o.Commit(tmp, "same.bin", 0o644, sumHex(data)); err != nil {
				t.Fatal(err)
			}
			if k := o.readKind(); k != readBackCached {
				t.Errorf("read kind = %q, want the read of the file already there counted (cached, as the uncached read was refused)", k)
			}
		})
	}
}

// Each kind has its own words; the macOS kind does not claim the cache was bypassed.
func TestReadBack_WordsAreTrueToEachKind(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range []readBackKind{readBackUncached, readBackDropped, readBackCacheOff, readBackCached} {
		w := k.Words()
		if w == "" || seen[w] {
			t.Errorf("%s: words %q empty or shared with another kind", k, w)
		}
		seen[w] = true
	}
	if w := readBackCacheOff.Words(); !strings.Contains(w, "may still have answered") {
		t.Errorf("cache-off words %q must say pages already cached may have answered", w)
	}
}

// Speed of the read past the cache against a normal read of a 256 MiB file. Run
// by hand: OBELISK_READBACK_BENCH=1 go test -run ReadBackSpeed -v .
func TestReadBack_SpeedAgainstNormalRead(t *testing.T) {
	if os.Getenv("OBELISK_READBACK_BENCH") == "" {
		t.Skip("set OBELISK_READBACK_BENCH=1 to measure")
	}
	const size = 256 << 20
	f, err := os.CreateTemp(t.TempDir(), "bench")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	chunk := readBackBytes(1 << 20)
	for i := 0; i < size>>20; i++ {
		if _, err := f.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		t0 := time.Now()
		f.Seek(0, 0)
		a, _ := hashReader(f)
		tn := time.Since(t0)
		t0 = time.Now()
		b, kind, err := hashReadBack(f)
		tu := time.Since(t0)
		if err != nil || a != b {
			t.Fatalf("hashes differ or failed: %v", err)
		}
		t.Logf("round %d: normal %.0f MB/s, %s %.0f MB/s", i+1, size/1e6/tn.Seconds(), kind, size/1e6/tu.Seconds())
	}
}
