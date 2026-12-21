//go:build !guionly

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePar2Src is a stand-in for par2: what it prints is chosen by the first line of
// the file "mode" beside it. It writes the set file it is asked for, as par2 does.
const fakePar2Src = `package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	exe, _ := os.Executable()
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), "mode"))
	mode := strings.TrimSpace(string(b))
	for _, a := range os.Args[1:] {
		if strings.HasSuffix(a, ".par2") && os.Args[1] == "create" {
			os.WriteFile(a, []byte("set"), 0o644)
		}
	}
	step := func(label string, from, to, by int, wait time.Duration) {
		for v := from; v <= to; v += by {
			fmt.Printf("%s: %d.%d%%\r", label, v/10, v%10)
			time.Sleep(wait)
		}
	}
	switch mode {
	case "slow":
		fmt.Print("Computing Reed Solomon matrix.\r\nConstructing: 0.5%\rConstructing: done.\r\n")
		step("Processing", 0, 1000, 125, 120*time.Millisecond)
		fmt.Print("\r\nDone\r\n")
	case "none":
		fmt.Print("Done, no progress to show\r\n")
	case "rubbish":
		fmt.Print("Processing: nan%\rProcessing: 250%\rProcessing: -5%\rProcessing: 1e2%\rProcessing: 5%%\rProcessing: %\r")
		fmt.Print("Processing: 40.0%\rProcessing: 10.0%\rProcessing:   55.0%\rXProcessing: 60.0%\r")
		fmt.Print(strings.Repeat("Processing: 99.9", 100000)) // a very long line with no end
		fmt.Print("\r\n\x00\xff\xfe garbage \x1b[2J\r\nProcessing: 70.0%\r")
		fmt.Print(strings.Repeat("noise ", 500000)) // megabytes of it
		fmt.Print("\nProcessing: 100.0%\r\n")
	case "fail":
		step("Processing", 0, 300, 100, 0)
		fmt.Print("\r\nthe disk is full\r\n")
		os.Exit(2)
	case "retry":
		if len(os.Args) > 6 { // extra option given: refuse after some progress
			step("Processing", 0, 600, 200, 0)
			fmt.Print("\r\nInvalid option specified: -t0\r\n")
			os.Exit(2)
		}
		step("Processing", 0, 1000, 250, 0)
	}
}
`

func buildFakePar2(t *testing.T, mode string) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte(fakePar2Src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module fakepar2\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "par2.exe")
	cmd := exec.Command("go", "build", "-o", exe, ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the fake par2: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte(mode+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return exe
}

type readings struct {
	mu   sync.Mutex
	f    []float64
	when []time.Time
}

func (r *readings) add(f float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.f = append(r.f, f)
	r.when = append(r.when, time.Now())
}

func assertRising(t *testing.T, f []float64) {
	t.Helper()
	for i, v := range f {
		if v < 0 || v > 1 || (i > 0 && v <= f[i-1]) {
			t.Fatalf("readings must rise inside 0..1, got %v", f)
		}
	}
}

func TestPar2Progress_SlowOutputIsReportedAsItArrives(t *testing.T) {
	exe := buildFakePar2(t, "slow")
	dir := t.TempDir()
	var r readings
	begun := time.Now()
	if err := runPar2CreateProgress(exe, "", 10, filepath.Join(dir, "x.par2"), filepath.Join(dir, "x"), r.add); err != nil {
		t.Fatal(err)
	}
	ended := time.Now()
	if len(r.f) < 6 {
		t.Fatalf("got %d readings: %v", len(r.f), r.f)
	}
	assertRising(t, r.f)
	if r.f[len(r.f)-1] != 1 {
		t.Fatalf("last reading %v, want 1", r.f[len(r.f)-1])
	}
	// Seen while par2 was still working, not all at the end.
	if mid := r.when[2]; !mid.Before(ended.Add(-300*time.Millisecond)) || !mid.After(begun) {
		t.Fatalf("readings arrived late: third at %v of a run of %v", mid.Sub(begun), ended.Sub(begun))
	}
}

func TestPar2Progress_NoProgressChangesNothing(t *testing.T) {
	exe := buildFakePar2(t, "none")
	dir := t.TempDir()
	var r readings
	if err := runPar2CreateProgress(exe, "", 10, filepath.Join(dir, "x.par2"), filepath.Join(dir, "x"), r.add); err != nil {
		t.Fatal(err)
	}
	if len(r.f) != 0 {
		t.Fatalf("readings from nothing: %v", r.f)
	}
}

func TestPar2Progress_RubbishChangesNothingAndMemoryIsBounded(t *testing.T) {
	exe := buildFakePar2(t, "rubbish")
	dir := t.TempDir()
	var r readings
	if err := runPar2CreateProgress(exe, "", 10, filepath.Join(dir, "x.par2"), filepath.Join(dir, "x"), r.add); err != nil {
		t.Fatal(err)
	}
	assertRising(t, r.f)
	// Only the plain lines count: 40, 70 and 100 (10 is lower, "Processing:   55" and "XProcessing" are not lines).
	want := []float64{0.4, 0.7, 1}
	if len(r.f) != len(want) {
		t.Fatalf("readings %v, want %v", r.f, want)
	}
	for i := range want {
		if r.f[i] != want[i] {
			t.Fatalf("readings %v, want %v", r.f, want)
		}
	}
	// The kept output stays bounded however much par2 prints.
	w := newPar2Output(par2LabelCreate, nil)
	chunk := []byte(strings.Repeat("x", 100000))
	for i := 0; i < 200; i++ {
		if n, err := w.Write(chunk); n != len(chunk) || err != nil {
			t.Fatalf("Write(%d) = %d, %v", len(chunk), n, err)
		}
	}
	if len(w.tailB) > 2*par2TailKeep+len(chunk) || cap(w.seg) > 4*par2SegmentMax {
		t.Fatalf("output kept %d bytes, segment %d", len(w.tailB), cap(w.seg))
	}
}

func TestPar2Progress_ErrorStillCarriesTheOutput(t *testing.T) {
	exe := buildFakePar2(t, "fail")
	dir := t.TempDir()
	var r readings
	err := runPar2CreateProgress(exe, "", 10, filepath.Join(dir, "x.par2"), filepath.Join(dir, "x"), r.add)
	if err == nil || !strings.Contains(err.Error(), "the disk is full") || !strings.Contains(err.Error(), "par2.exe failed") {
		t.Fatalf("error %v", err)
	}
	if len(r.f) == 0 {
		t.Fatal("progress before the failure was lost")
	}
}

func TestPar2Progress_AFailingReaderCannotFailTheRun(t *testing.T) {
	exe := buildFakePar2(t, "slow")
	dir := t.TempDir()
	if err := runPar2CreateProgress(exe, "", 10, filepath.Join(dir, "x.par2"), filepath.Join(dir, "x"),
		func(float64) { panic("broken progress") }); err != nil {
		t.Fatalf("a failing reader failed the build: %v", err)
	}
}

func TestPar2Progress_RetryWithoutExtrasNeverGoesBack(t *testing.T) {
	exe := buildFakePar2(t, "retry")
	dir := t.TempDir()
	var r readings
	if err := runPar2CreateProgress(exe, "-t0", 10, filepath.Join(dir, "x.par2"), filepath.Join(dir, "x"), r.add); err != nil {
		t.Fatal(err)
	}
	assertRising(t, r.f)
	if r.f[len(r.f)-1] != 1 {
		t.Fatalf("readings %v", r.f)
	}
}

// The real par2, on a file big enough to give several steps: create, verify, repair.
func TestPar2Progress_RealPar2CreateVerifyRepair(t *testing.T) {
	par2 := nativeTools(t)["par2"]
	dir := t.TempDir()
	payload := filepath.Join(dir, "data.bin")
	buf := make([]byte, 1<<20)
	f, err := os.Create(payload)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		for j := range buf {
			buf[j] = byte(i*131 + j*7 + j>>8)
		}
		if _, err := f.Write(buf); err != nil {
			t.Fatal(err)
		}
	}
	f.Close()

	var cr readings
	if err := runPar2CreateProgress(par2, "", 10, payload+".par2", payload, cr.add); err != nil {
		t.Fatal(err)
	}
	if len(cr.f) < 5 {
		t.Fatalf("create gave %d readings: %v", len(cr.f), cr.f)
	}
	assertRising(t, cr.f)

	var vr readings
	if err := runPar2(par2, par2LabelVerify, par2Rising(vr.add), "verify", payload+".par2"); err != nil {
		t.Fatal(err)
	}
	// par2 prints percentages now and then, not on every step: a fast verify that passed has
	// ended at 73%, and on Linux at 99.9%. So the last reading is not checked, only that
	// readings came and that they rise. runPar2 returning no error is what says it passed.
	if len(vr.f) == 0 {
		t.Fatal("verify gave no readings")
	}
	assertRising(t, vr.f)

	// Damage a few blocks and repair.
	fh, err := os.OpenFile(payload, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.WriteAt(make([]byte, 200000), 5<<20); err != nil {
		t.Fatal(err)
	}
	fh.Close()
	var vr2, rr readings
	if err := runPar2(par2, par2LabelVerify, par2Rising(vr2.add), "verify", payload+".par2"); err == nil {
		t.Fatal("verify passed on damaged data")
	}
	if err := runPar2(par2, par2LabelRepair, par2Rising(rr.add), "repair", payload+".par2"); err != nil {
		t.Fatal(err)
	}
	if len(rr.f) == 0 {
		t.Fatal("repair gave no readings")
	}
	assertRising(t, rr.f)
}
