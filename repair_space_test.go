//go:build !guionly

package main

// A restore that repairs a damaged copy checks its space before copying anything,
// and says on the job that it repaired.

import (
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// damagedMedium copies a built package to a folder of its own and damages the copy there.
func damagedMedium(t *testing.T, app *App, name string) (*Chunk, string, string) {
	t.Helper()
	built := builtTestChunk(t, app, name)
	dir := filepath.Join(t.TempDir(), name)
	copyFolderFiles(t, built.StagedDir, dir, all)
	payload := payloadPathIn(dir, built)
	flipByte(t, payload)
	return built, dir, payload
}

func TestRepairRestore_SaysRepairedAndLeavesTheDamagedCopy(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, dir, payload := damagedMedium(t, app, "REPAIRED-SAYS")
	before, err := hashFileHex(payload)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	res, err := app.RestoreChunk(c.ID, dir, out, nil, noProg)
	if err != nil {
		t.Fatal(err)
	}
	note, _ := res["repair_note"].(string)
	for _, want := range []string{"was damaged", dir, "repaired it with par2", "NOT changed", "still damaged"} {
		if !strings.Contains(note, want) {
			t.Errorf("the repair note does not say %q: %q", want, note)
		}
	}
	if res["repaired"] != true {
		t.Errorf("repaired = %v", res["repaired"])
	}
	if after, _ := hashFileHex(payload); after != before {
		t.Error("the damaged copy was changed")
	}
	if n, _ := res["files"].(int); n == 0 {
		t.Error("nothing was restored")
	}
}

func TestRepairRestore_UndamagedDoesNotSayRepaired(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "NOT-REPAIRED")
	res, err := app.RestoreChunk(c.ID, c.StagedDir, t.TempDir(), nil, noProg)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := res["repair_note"]; has || res["repaired"] != false {
		t.Errorf("an undamaged restore says it repaired: %v", res)
	}
}

func TestRepairRestore_OutOfSpaceStopsBeforeCopying(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, dir, payload := damagedMedium(t, app, "REPAIR-FULL")
	need, err := repairSpaceNeed(c, chunkFiles(t, app, c), payload, nil)
	if err != nil || need <= 0 {
		t.Fatalf("need %d: %v", need, err)
	}
	orig := destFree
	defer func() { destFree = orig }()
	var asked string
	destFree = func(p string) (int64, error) {
		asked = p
		if _, err := os.Stat(filepath.Join(p, "repair")); err == nil {
			t.Error("something was copied before the space was checked")
		}
		return need - 1, nil
	}
	out := t.TempDir()
	_, err = app.RestoreChunk(c.ID, dir, out, nil, noProg)
	if err == nil {
		t.Fatal("a repair that does not fit went on")
	}
	for _, want := range []string{"needs " + spaceWord(need), "only " + humanBytes(need-1) + " is free", out, "Nothing was copied", "restore into a folder"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the message does not say %q: %v", want, err)
		}
	}
	if asked == "" {
		t.Error("free space was not read")
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("%d entries left in the output folder", len(entries))
	}
	// Exactly enough goes through.
	destFree = func(string) (int64, error) { return need, nil }
	if _, err := app.RestoreChunk(c.ID, dir, t.TempDir(), nil, noProg); err != nil {
		t.Errorf("with exactly the space needed: %v", err)
	}
}

func TestRepairRestore_FreeSpaceUnreadableGoesOn(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, dir, _ := damagedMedium(t, app, "REPAIR-UNKNOWN")
	orig := destFree
	defer func() { destFree = orig }()
	destFree = func(string) (int64, error) { return 0, os.ErrInvalid }
	res, err := app.RestoreChunk(c.ID, dir, t.TempDir(), nil, noProg)
	if err != nil || res["repaired"] != true {
		t.Errorf("%v %v", res, err)
	}
}

func TestRepairRestore_NoCheckWithoutRepair(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "NO-REPAIR-NO-CHECK")
	orig := destFree
	defer func() { destFree = orig }()
	destFree = func(string) (int64, error) { return 1, nil }
	if _, err := app.RestoreChunk(c.ID, c.StagedDir, t.TempDir(), nil, noProg); err != nil {
		t.Error(err)
	}
}

// What par2 really keeps in the work folder is no more than the repair part of the estimate.
func TestRepairRestore_NeedCoversWhatPar2Keeps(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _, payload := damagedMedium(t, app, "REPAIR-MEASURE")
	work := t.TempDir()
	copied, err := copyForRepair(payload, work)
	if err != nil {
		t.Fatal(err)
	}
	if err := runPar2(nativeTools(t)["par2"], par2LabelRepair, nil, "repair", copied+".par2"); err != nil {
		t.Fatal(err)
	}
	var used int64
	entries, _ := os.ReadDir(work)
	names := map[string]bool{}
	for _, e := range entries {
		fi, _ := e.Info()
		used += fi.Size()
		names[e.Name()] = true
	}
	if !names[filepath.Base(payload)+".1"] {
		t.Errorf("par2 did not keep the damaged copy as .1: %v", names)
	}
	need, err := repairSpaceNeed(c, chunkFiles(t, app, c), payload, []string{"x"}) // one that matches nothing
	if err != nil {
		t.Fatal(err)
	}
	if used+unpackSpace(c, chunkFiles(t, app, c), 0, []string{"x"}) > need {
		t.Errorf("par2 kept %d bytes, the estimate is %d", used, need)
	}
}

func chunkFiles(t *testing.T, app *App, c *Chunk) []ChunkFileRef {
	t.Helper()
	files, err := app.Store.ChunkFiles(c.ID)
	if err != nil || len(files) == 0 {
		t.Fatalf("files of %s: %d, %v", c.Name, len(files), err)
	}
	return files
}

func dirBytes(d string) (n int64) {
	filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			if fi, err := os.Lstat(p); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return
}

// bigChunk builds a package of one file of random data, plain or private, spanned when target > 0.
func bigChunk(t *testing.T, app *App, name string, size int, private bool, target int64) *Chunk {
	t.Helper()
	src := t.TempDir()
	b := make([]byte, size)
	rand.New(rand.NewSource(1)).Read(b)
	if err := os.WriteFile(filepath.Join(src, "big.bin"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "small.txt"), []byte("small"), 0o644); err != nil {
		t.Fatal(err)
	}
	if private {
		if _, err := app.SaveConfig(map[string]any{"private_media": true}); err != nil {
			t.Fatal(err)
		}
	}
	ch := Chunk{Name: name, Status: "PLANNED", MediaKind: "CUSTOM", TargetBytes: 1 << 40, DataBytes: int64(size) + 5, FileCount: 2,
		SrcRoot: src, HashAlg: "SHA256", Par2: 10, Encrypted: private,
		Files: []ChunkFileRef{{RelPath: "big.bin", SizeBytes: int64(size)}, {RelPath: "small.txt", SizeBytes: 5}}}
	if target > 0 {
		ch.TargetBytes, ch.Spanned = target, true
		ch.Segments = planSegments(int64(size)+8192, target)
	}
	c := app.Store.AddChunk(ch)
	if err := app.BuildChunk(c.ID, noProg); err != nil {
		t.Fatal(err)
	}
	return app.Store.Chunk(c.ID)
}

// The estimate is exactly the copy, the par2 files, the repaired payload, and the unpacked files plus the largest one.
func TestRepairRestore_EstimateIsExact(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _, payload := damagedMedium(t, app, "REPAIR-EXACT")
	files := chunkFiles(t, app, c)
	names, _ := repairFileNames(payload)
	var pay, sets, sum, big int64
	for i, n := range names {
		fi, _ := os.Stat(filepath.Join(filepath.Dir(payload), n))
		if i == 0 {
			pay = fi.Size()
		} else {
			sets += fi.Size()
		}
	}
	for _, f := range files {
		sum += f.SizeBytes
		big = max(big, f.SizeBytes)
	}
	if len(files) < 2 || big == sum {
		t.Fatalf("the fixture needs several files: %v", files)
	}
	got, err := repairSpaceNeed(c, files, payload, nil)
	if want := 2*pay + sets + c.DataBytes + big; err != nil || got != want {
		t.Errorf("whole package: %d, want %d (%v)", got, want, err)
	}
	one := []string{files[0].RelPath}
	got, _ = repairSpaceNeed(c, files, payload, one)
	if want := 2*pay + sets + 2*files[0].SizeBytes; got != want {
		t.Errorf("one member: %d, want %d", got, want)
	}
	got, _ = repairSpaceNeed(c, files, payload, []string{"nothing/here"})
	if want := 2*pay + sets + c.DataBytes + big; got != want {
		t.Errorf("a member that matches nothing: %d, want %d", got, want)
	}
	if got, _ = repairSpaceNeed(c, nil, payload, nil); got != 2*pay+sets+2*c.DataBytes {
		t.Errorf("no file sizes on record: %d", got)
	}
}

// The most a whole restore holds in the output folder is no more than the estimate, so a drive
// with what the message asks for does not fill while placing the files.
func TestRepairRestore_PeakFitsEstimate(t *testing.T) {
	for _, private := range []bool{false, true} {
		for _, members := range [][]string{nil, {"big.bin"}, {"small.txt"}} {
			app, _ := newTestApp(t, nativeTools(t))
			c := bigChunk(t, app, "PEAK", 20<<20, private, 0)
			dir := filepath.Join(t.TempDir(), "m")
			copyFolderFiles(t, c.StagedDir, dir, all)
			p := payloadPathIn(dir, c)
			flipByte(t, p)
			need, err := repairSpaceNeed(c, chunkFiles(t, app, c), p, members)
			if err != nil {
				t.Fatal(err)
			}
			out := t.TempDir()
			stop, done := make(chan bool), make(chan int64)
			go func() {
				var m int64
				for {
					select {
					case <-stop:
						done <- m
						return
					default:
						m = max(m, dirBytes(out))
						time.Sleep(time.Millisecond)
					}
				}
			}()
			_, err = app.RestoreChunk(c.ID, dir, out, members, noProg)
			stop <- true
			peak := <-done
			if err != nil {
				t.Fatal(err)
			}
			if peak > need+(64<<10) {
				t.Errorf("private=%v members=%v: peak %d is more than the estimate %d", private, members, peak, need)
			}
		}
	}
}

var adviceRe = regexp.MustCompile(`at least ([0-9.]+) (B|KB|MB|GB) free`)

func adviceBytes(t *testing.T, err error) int64 {
	t.Helper()
	m := adviceRe.FindStringSubmatch(err.Error())
	if m == nil {
		t.Fatalf("no advice in %v", err)
	}
	f, _ := strconv.ParseFloat(m[1], 64)
	return int64(f * map[string]float64{"B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9}[m[2]])
}

// A spanned package is rejoined in the work folder before the check. The message names the
// folder the user gave, does not say nothing was copied, and asks for what is enough.
func TestRepairRestore_SpannedAdviceWorks(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := bigChunk(t, app, "SPAN-ADVICE", 8<<20, false, 3<<20)
	pool := t.TempDir()
	first := true
	for _, tape := range writeSpanSet(t, app, c.ID, t.TempDir(), "t", 0) {
		filepath.WalkDir(tape, func(p string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() && (strings.Contains(p, ".seg") || strings.HasSuffix(p, ".par2")) {
				b, _ := os.ReadFile(p)
				if strings.HasSuffix(p, ".seg001") && first {
					b[len(b)/2] ^= 0xff
					first = false
				}
				os.WriteFile(filepath.Join(pool, filepath.Base(p)), b, 0o644)
			}
			return nil
		})
	}
	orig := destFree
	defer func() { destFree = orig }()
	var out string
	capacity := int64(12 << 20)
	destFree = func(string) (int64, error) { return capacity - dirBytes(out), nil }
	out = t.TempDir()
	_, err := app.RestoreChunk(c.ID, pool, out, nil, noProg)
	if err == nil {
		t.Fatal("it fitted in a drive that is too small")
	}
	if strings.Contains(err.Error(), "Nothing was copied") || strings.Contains(err.Error(), ".obelisk-restore") || !strings.Contains(err.Error(), pool) {
		t.Errorf("the message is about the wrong folder, or says nothing was copied: %v", err)
	}
	capacity = adviceBytes(t, err)
	out = t.TempDir()
	res, err := app.RestoreChunk(c.ID, pool, out, nil, noProg)
	if err != nil {
		t.Fatalf("on a drive of the size it asked for: %v", err)
	}
	if res["repaired"] != true {
		t.Errorf("%v", res)
	}
}

// par2 that says a repair is not possible gets its own error, not a plea for more room.
func TestRepairRestore_UnrepairableIsNotAnAskForRoom(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := bigChunk(t, app, "DEAD", 4<<20, false, 0)
	dir := filepath.Join(t.TempDir(), "m")
	copyFolderFiles(t, c.StagedDir, dir, all)
	p := payloadPathIn(dir, c)
	b, _ := os.ReadFile(p)
	for i := range b[:len(b)*3/4] {
		b[i] = 0xee
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	orig := destFree
	defer func() { destFree = orig }()
	destFree = func(string) (int64, error) { return 0, nil }
	_, err := app.RestoreChunk(c.ID, dir, t.TempDir(), nil, noProg)
	if err == nil || strings.Contains(err.Error(), "not enough room") || !strings.Contains(err.Error(), "par2 repair failed") {
		t.Errorf("%v", err)
	}
}

// A copy that reads bad once and good the next time was not repaired, and is not said to be.
func TestRepairRestore_ReadsGoodTheSecondTimeIsNotRepaired(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, dir, p := damagedMedium(t, app, "HEALS")
	good, err := os.ReadFile(payloadPathIn(c.StagedDir, c))
	if err != nil {
		t.Fatal(err)
	}
	orig := destFree
	defer func() { destFree = orig }()
	destFree = func(string) (int64, error) { os.WriteFile(p, good, 0o644); return 1 << 40, nil }
	res, err := app.RestoreChunk(c.ID, dir, t.TempDir(), nil, noProg)
	if err != nil {
		t.Fatal(err)
	}
	warns, _ := res["warnings"].([]string)
	if _, has := res["repair_note"]; has || res["repaired"] != false || len(warns) != 1 || !strings.Contains(warns[0], "second read") {
		t.Errorf("%v", res)
	}
}

func TestRepairRestore_AmountsInMessages(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 999: "999 B", 4_000_001: "4.1 MB", 4_000_000: "4.0 MB", 13_400_001: "13.5 MB"} {
		if got := spaceWord(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
	if freeWord(0) != "nothing" || freeWord(5000) != "only 5.0 KB" {
		t.Error(freeWord(0), freeWord(5000))
	}
}
