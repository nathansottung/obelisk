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
	need, err := repairSpaceNeed(c, chunkFiles(t, app, c), payload, nil, true)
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
	for _, want := range []string{"needs " + spaceWord(need), "only " + floorWord(need-1) + " is free", out, "Nothing was copied", "restore into a folder"} {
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
	need, err := repairSpaceNeed(c, chunkFiles(t, app, c), payload, []string{"x"}, true) // one that matches nothing
	if err != nil {
		t.Fatal(err)
	}
	if used+unpackSpace(c, chunkFiles(t, app, c), 0, []string{"x"}, true) > need {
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
	got, err := repairSpaceNeed(c, files, payload, nil, true)
	if want := 2*pay + sets + c.DataBytes + big; err != nil || got != want {
		t.Errorf("whole package: %d, want %d (%v)", got, want, err)
	}
	one := []string{files[0].RelPath}
	got, _ = repairSpaceNeed(c, files, payload, one, true)
	if want := 2*pay + sets + 2*files[0].SizeBytes; got != want {
		t.Errorf("one member: %d, want %d", got, want)
	}
	got, _ = repairSpaceNeed(c, files, payload, []string{"nothing/here"}, true)
	if want := 2*pay + sets + c.DataBytes + big; got != want {
		t.Errorf("a member that matches nothing: %d, want %d", got, want)
	}
	if got, _ = repairSpaceNeed(c, nil, payload, nil, true); got != 2*pay+sets+c.DataBytes {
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
			need, err := repairSpaceNeed(c, chunkFiles(t, app, c), p, members, true)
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
	// Free is rounded down and the need up, so "needs 4.1 MB, only 4.1 MB is free" is never said.
	if n, f := spaceWord(4_090_001), freeWord(4_090_000); n != "4.1 MB" || f != "only 4.0 MB" {
		t.Error(n, f)
	}
	if got := spaceWord(999_950_001); got != "1.0 GB" {
		t.Errorf("%q", got)
	}
	if got := floorWord(999_999_999); got != "999.9 MB" {
		t.Errorf("%q", got)
	}
}

func TestRepairRestore_UnpackSpaceCases(t *testing.T) {
	files := []ChunkFileRef{{RelPath: "a", SizeBytes: 10}, {RelPath: "d/b", SizeBytes: 30}}
	// The data size, when it is not recorded, is the sum of the file sizes.
	if got := unpackSpace(&Chunk{}, files, 999, nil, false); got != 40 {
		t.Errorf("no data size on record: %d", got)
	}
	if got := unpackSpace(&Chunk{}, nil, 999, nil, true); got != 999 {
		t.Errorf("no sizes at all: %d", got)
	}
	// Not knowing the sizes counts the data once.
	if got := unpackSpace(&Chunk{DataBytes: 40}, nil, 999, nil, true); got != 40 {
		t.Errorf("no file sizes: %d", got)
	}
	// The largest file is added only when files are placed one by one (the destination guard).
	if g, n := unpackSpace(&Chunk{DataBytes: 40}, files, 0, nil, true), unpackSpace(&Chunk{DataBytes: 40}, files, 0, nil, false); g != 70 || n != 40 {
		t.Errorf("guard %d, none %d", g, n)
	}
	if g, n := unpackSpace(&Chunk{DataBytes: 40}, files, 0, []string{"d"}, true), unpackSpace(&Chunk{DataBytes: 40}, files, 0, []string{"d"}, false); g != 60 || n != 30 {
		t.Errorf("a folder: guard %d, none %d", g, n)
	}
}

func TestRepairRestore_NoGuardNeedsNoPlacingRoom(t *testing.T) {
	old := destGuardAvailable
	destGuardAvailable = false
	defer func() { destGuardAvailable = old }()
	app, _ := newTestApp(t, nativeTools(t))
	c := bigChunk(t, app, "NOGUARD", 20<<20, false, 0)
	dir := filepath.Join(t.TempDir(), "m")
	copyFolderFiles(t, c.StagedDir, dir, all)
	p := payloadPathIn(dir, c)
	flipByte(t, p)
	files := chunkFiles(t, app, c)
	need, _ := repairSpaceNeed(c, files, p, nil, false)
	if with, _ := repairSpaceNeed(c, files, p, nil, true); with-need != 20<<20 {
		t.Fatalf("the guard adds the largest file: %d and %d", with, need)
	}
	orig := destFree
	defer func() { destFree = orig }()
	destFree = func(string) (int64, error) { return need, nil }
	out := filepath.Join(t.TempDir(), "new")
	if _, err := app.RestoreChunk(c.ID, dir, out, nil, noProg); err != nil {
		t.Errorf("room for exactly %d, files unpacked straight into the new folder: %v", need, err)
	}
}

func TestRepairRestore_UnknownSizesDoNotBlockARestoreThatFits(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	src := t.TempDir()
	var refs []ChunkFileRef
	for i := 0; i < 20; i++ {
		b := make([]byte, 2<<20)
		rand.New(rand.NewSource(int64(i))).Read(b)
		n := "d/f" + strconv.Itoa(i) + ".bin"
		os.MkdirAll(filepath.Join(src, "d"), 0o755)
		os.WriteFile(filepath.Join(src, n), b, 0o644)
		refs = append(refs, ChunkFileRef{RelPath: n, SizeBytes: int64(len(b))})
	}
	c := app.Store.AddChunk(Chunk{Name: "UNKNOWN", Status: "PLANNED", MediaKind: "CUSTOM", TargetBytes: 1 << 40, DataBytes: 40 << 20, FileCount: 20, SrcRoot: src, HashAlg: "SHA256", Par2: 10, Files: refs})
	if err := app.BuildChunk(c.ID, noProg); err != nil {
		t.Fatal(err)
	}
	c = app.Store.Chunk(c.ID)
	dir := filepath.Join(t.TempDir(), "m")
	copyFolderFiles(t, c.StagedDir, dir, all)
	p := payloadPathIn(dir, c)
	flipByte(t, p)
	// The real peak, with every size on record.
	out := t.TempDir()
	done, stop := make(chan int64), make(chan bool)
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
	if _, err := app.RestoreChunk(c.ID, dir, out, nil, noProg); err != nil {
		t.Fatal(err)
	}
	stop <- true
	peak := <-done
	// Then nothing known about sizes, and room for exactly that peak.
	if err := app.Store.SetChunkFiles(c, nil); err != nil {
		t.Fatal(err)
	}
	c.DataBytes = 0
	app.Store.UpdateChunk(c)
	orig := destFree
	defer func() { destFree = orig }()
	destFree = func(string) (int64, error) { return peak + (64 << 10), nil }
	if _, err := app.RestoreChunk(c.ID, dir, t.TempDir(), nil, noProg); err != nil {
		t.Errorf("room for the real peak, sizes unknown: %v", err)
	}
}

func TestRepairRestore_Par2RepairedShapes(t *testing.T) {
	f := filepath.Join(t.TempDir(), "p")
	os.WriteFile(f, []byte("data"), 0o644)
	before, _ := os.Stat(f)
	if par2Repaired(f, before) {
		t.Error("an unchanged file is repaired")
	}
	os.WriteFile(f+".1", []byte("x"), 0o644)
	if !par2Repaired(f, before) {
		t.Error("a kept NAME.1 is not a repair")
	}
	os.Remove(f + ".1")
	os.WriteFile(f, []byte("fixed"), 0o644) // size changed, no NAME.1
	if !par2Repaired(f, before) {
		t.Error("a changed size is not a repair")
	}
	os.WriteFile(f, []byte("data"), 0o644)
	// A time that moved by a rounding (exFAT keeps 2 seconds) is not a repair; a clear move is.
	os.Chtimes(f, before.ModTime().Add(2*time.Second), before.ModTime().Add(2*time.Second))
	if par2Repaired(f, before) {
		t.Error("a time rounded by two seconds is a repair")
	}
	os.Chtimes(f, before.ModTime().Add(time.Hour), before.ModTime().Add(time.Hour))
	if !par2Repaired(f, before) {
		t.Error("a changed time is not a repair")
	}
}

// "Restored N files" counts what the user backed up, not the package's own list.
func TestRepairRestore_FileCountIsTheUsersFiles(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "COUNT")
	files := chunkFiles(t, app, c)
	res, err := app.RestoreChunk(c.ID, c.StagedDir, t.TempDir(), nil, noProg)
	if err != nil || res["files"] != len(files) {
		t.Errorf("whole package: %v of %d: %v", res["files"], len(files), err)
	}
	res, err = app.RestoreChunk(c.ID, c.StagedDir, t.TempDir(), []string{files[0].RelPath}, noProg)
	if err != nil || res["files"] != 1 {
		t.Errorf("one named file: %v: %v", res["files"], err)
	}
	// The list is taken off whenever it was unpacked, unless it was asked for by name.
	if restoredCount(3, true, nil) != 2 || restoredCount(3, false, nil) != 3 || restoredCount(1, true, []string{"x"}) != 0 {
		t.Error("the list is not left out, or a count without it is changed")
	}
	if got := restoredCount(1, true, []string{"./manifest-sha256.txt"}); got != 1 {
		t.Errorf("the list asked for by name: %d", got)
	}
}
