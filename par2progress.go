package main

// par2progress.go — read par2's own percentage while it works.
//
// par2cmdline (and par2cmdline-turbo) print "Processing: 12.3%" with a carriage
// return after each value while they create, "Scanning: 12.3%" while they verify
// and "Repairing: 12.3%" while they repair. The output is read as it arrives and
// the percentage is passed on as that step's progress. It is only a reading:
// text that is not exactly one of those lines changes nothing, the output is
// still kept (its tail, bounded) for the error message, and reading never fails,
// blocks or slows the process.
//
// Only par2cmdline 1.4.0 output was seen. par2cmdline-turbo was not tried; it is
// expected to print the same lines, and where it does not nothing is reported.

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// The line par2 prints with a percentage, by what it is doing.
const (
	par2LabelCreate = "Processing"
	par2LabelVerify = "Scanning"
	par2LabelRepair = "Repairing"
)

const (
	par2SegmentMax = 48 // longer than "Processing: 100.0%" with room to spare; longer text is not a reading
	par2TailKeep   = 4 * toolOutputMax
)

// par2Output is the writer par2's output goes to. Write always accepts everything.
type par2Output struct {
	label  string
	report func(float64)
	seg    []byte
	skip   bool // the current segment is too long to be a reading
	tailB  []byte
}

func newPar2Output(label string, report func(float64)) *par2Output {
	return &par2Output{label: label, report: report}
}

func (w *par2Output) Write(p []byte) (int, error) {
	n := len(p)
	// Keep the end of the output for the error message, in bounded memory. The kept
	// part is at most twice the limit, trimmed in one move when it passes it.
	w.tailB = append(w.tailB, p...)
	if len(w.tailB) > 2*par2TailKeep {
		w.tailB = append([]byte(nil), w.tailB[len(w.tailB)-par2TailKeep:]...)
	}
	for _, b := range p {
		if b == '\r' || b == '\n' {
			if !w.skip {
				w.reading(string(w.seg))
			}
			w.seg, w.skip = w.seg[:0], false
			continue
		}
		if w.skip {
			continue
		}
		if len(w.seg) >= par2SegmentMax {
			w.seg, w.skip = w.seg[:0], true
			continue
		}
		w.seg = append(w.seg, b)
	}
	return n, nil
}

// tail is the end of what par2 printed, as the error message wants it.
func (w *par2Output) tail() []byte {
	if len(w.tailB) > par2TailKeep {
		return w.tailB[len(w.tailB)-par2TailKeep:]
	}
	return w.tailB
}

// reading takes one segment of output. Only "<label>: <number>%" counts, and the
// number must be plain digits with at most one point, from 0 to 100.
func (w *par2Output) reading(seg string) {
	rest, ok := strings.CutPrefix(seg, w.label+": ")
	if !ok {
		return
	}
	num, ok := strings.CutSuffix(rest, "%")
	if !ok || !plainPercent(num) {
		return
	}
	v, err := strconv.ParseFloat(num, 64)
	if err != nil || v < 0 || v > 100 {
		return
	}
	if w.report == nil {
		return
	}
	defer func() { _ = recover() }() // a reader of progress must never fail the work
	w.report(v / 100)
}

func plainPercent(s string) bool {
	if s == "" || len(s) > 6 {
		return false
	}
	points := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
		case c == '.' && points == 0 && i > 0 && i < len(s)-1:
			points++
		default:
			return false
		}
	}
	return true
}

// runPar2 runs par2 as run does (same start, same output kept for the error) and
// passes on the percentage of its step (see par2Output). report may be nil; a
// caller that shows a bar wraps it in par2Rising so the bar does not go back.
func runPar2(bin, label string, report func(float64), args ...string) error {
	cmd := helperCommand(bin, args...)
	out := newPar2Output(label, report)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s failed: %w: %s", filepath.Base(bin), err, toolOutputTail(out.tail()))
	}
	return nil
}

// par2Rising passes on only readings higher than every one before, so a second file
// or a second try of par2 never makes a bar go back.
func par2Rising(send func(float64)) func(float64) {
	top := -1.0
	return func(f float64) {
		if f > top {
			top = f
			send(f)
		}
	}
}
