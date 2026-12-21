package main

import "testing"

// A volume found in a dock is recorded as the kind the system reports, and as
// "other" when that cannot be told, never as a hard drive by default.
func TestPackages_FoundVolumeKindIsNotGuessed(t *testing.T) {
	old := destFactsOf
	defer func() { destFactsOf = old }()
	dir := t.TempDir()
	destFactsOf = func(string) destFacts { return destFacts{Removable: true} }
	if got := kindOrUnknown(dir); got != "FLASH" {
		t.Errorf("a removable drive: %q, want FLASH", got)
	}
	destFactsOf = func(string) destFacts { return destFacts{} }
	if got := kindOrUnknown(dir); got != "OTHER" {
		t.Errorf("an unknown drive: %q, want OTHER", got)
	}
}
