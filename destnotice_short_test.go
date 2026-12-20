package main

import (
	"strings"
	"testing"
)

// The notice for a drive that cannot record permissions says what it cannot
// record, what that means and the choice in a few short lines; the full list of
// checks that could not run is kept apart as details.
func TestDestNotice_FATIsShortWithDetails(t *testing.T) {
	f := []destFinding{{Kind: destFindingUnchecked, Folder: `X:\backup`, FS: "FAT32", MaxFile: fatLimitForTest}}
	n := destNotice(`X:\backup`, f, nil, nil, false)
	if len(n.Lines) > 3 {
		t.Fatalf("the notice should be at most three lines, got %d:\n%s", len(n.Lines), strings.Join(n.Lines, "\n"))
	}
	joined := strings.Join(n.Lines, "\n")
	for _, want := range []string{"can't record who may change files", "What that means", "Who it's fine for"} {
		if !strings.Contains(joined, want) {
			t.Errorf("short notice lacks %q:\n%s", want, joined)
		}
	}
	if len(n.Details) < 3 || !strings.Contains(strings.Join(n.Details, "\n"), "4 GB") {
		t.Errorf("the full list of checks belongs in the details: %v", n.Details)
	}
	if len(n.Choices) != 2 {
		t.Errorf("the choice must stay: %v", n.Choices)
	}
}

const fatLimitForTest = 1<<32 - 1
