package main

import (
	"strings"
	"testing"
)

// The notice for a drive that cannot record permissions says what it cannot
// record, what that means and the choice in a few short lines; the full list of
// checks that could not run is kept apart as details.
func TestDestNotice_FATIsShortWithDetails(t *testing.T) {
	f := []destFinding{{Kind: destFindingUnchecked, Folder: `X:\backup`, FS: "exFAT"}}
	n := destNotice(`X:\backup`, f, nil, nil, false)
	if len(n.Lines) > 3 {
		t.Fatalf("the notice should be at most three lines, got %d:\n%s", len(n.Lines), strings.Join(n.Lines, "\n"))
	}
	joined := strings.Join(n.Lines, "\n")
	for _, want := range []string{"is on an exFAT drive, which can't record who may change files", "What that means", "Who it's fine for"} {
		if !strings.Contains(joined, want) {
			t.Errorf("short notice lacks %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "4 GB") {
		t.Errorf("exFAT has no 4 GB limit, so the notice must not mention one:\n%s", joined)
	}
	if len(n.Details) < 3 {
		t.Errorf("the full list of checks belongs in the details: %v", n.Details)
	}
	if len(n.Choices) != 2 {
		t.Errorf("the choice must stay: %v", n.Choices)
	}
}

// FAT32 cannot hold a file over 4 GB, which changes what a job can do: that is the
// fourth line, for FAT32 only.
func TestDestNotice_FAT32ShowsItsFileSizeLimit(t *testing.T) {
	f := []destFinding{{Kind: destFindingUnchecked, Folder: `X:\backup`, FS: "FAT32", MaxFile: fatLimitForTest}}
	n := destNotice(`X:\backup`, f, nil, nil, false)
	if len(n.Lines) != 4 {
		t.Fatalf("FAT32 should show four lines, got %d:\n%s", len(n.Lines), strings.Join(n.Lines, "\n"))
	}
	joined := strings.Join(n.Lines, "\n")
	if !strings.Contains(joined, "is on a FAT32 drive") || !strings.Contains(joined, "can't hold a file larger than 4 GB") {
		t.Errorf("FAT32 notice:\n%s", joined)
	}
}

const fatLimitForTest = 1<<32 - 1
