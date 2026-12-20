//go:build !guionly

package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestKinds_FlashIsHandledLikeADrive(t *testing.T) {
	flash := &Volume{Kind: "FLASH"}
	if got := kindWord("FLASH"); got != "drive" {
		t.Errorf("kindWord(FLASH) = %q, want drive", got)
	}
	if got := defaultModeForVolume(flash); got != ModeMirror {
		t.Errorf("a flash drive should default to a mirror, like a drive; got %q", got)
	}
	// A kind this build has never heard of (written by a newer Obelisk) must not
	// break anything: it reads as a plain volume and a mirror.
	if got := kindWord("QUANTUM"); got != "volume" {
		t.Errorf("kindWord(unknown) = %q, want volume", got)
	}
	if got := defaultModeForVolume(&Volume{Kind: "QUANTUM"}); got != ModeMirror {
		t.Errorf("unknown kind mode = %q", got)
	}
}

func TestKinds_FlashCountsAsItsOwnKindInProtection(t *testing.T) {
	st, cid, _, shootDir, _ := buildPhotographyArchive(t)
	// The tape in the canonical example becomes a flash drive: still two kinds.
	for _, v := range st.Volumes() {
		if v.Kind == "TAPE" {
			v.Kind = "FLASH"
			st.UpdateVolume(v)
		}
	}
	res := noErr[ProtectionResult](t)(st.Protection(cid))
	if n := nodeByPath(res, shootDir); n == nil || n.Status != StatusComplete {
		t.Fatalf("HDD + FLASH + HDD is two kinds and should be COMPLETE, got %v", n)
	}
	// And a flash drive is the same kind as another flash drive, not as an HDD.
	for _, v := range st.Volumes() {
		v.Kind = "FLASH"
		st.UpdateVolume(v)
	}
	res = noErr[ProtectionResult](t)(st.Protection(cid))
	if n := nodeByPath(res, shootDir); n == nil || n.Status != StatusPartial || !strings.Contains(n.Detail, "kinds") {
		t.Fatalf("three flash drives are one kind and should be PARTIAL on kinds, got %v", n)
	}
}

func TestKinds_FlashVolumeIsStoredAndKeptByTheAPI(t *testing.T) {
	s := newIT(t)
	m := s.obj("POST", "/api/volumes", map[string]any{"label": "STICK-1", "kind": "FLASH"})
	v, _ := m["volume"].(map[string]any)
	if v == nil || v["kind"] != "FLASH" {
		t.Fatalf("a FLASH volume should be accepted as is: %v", m)
	}
	got := s.obj("GET", fmt.Sprintf("/api/volumes/%d", int(v["id"].(float64))), nil)
	if vv, _ := got["volume"].(map[string]any); vv == nil || vv["kind"] != "FLASH" {
		t.Fatalf("the kind should survive a read: %v", got)
	}
}

func TestDestinationKind_FromTheSystemsFacts(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		name string
		f    destFacts
		want string
	}{
		{"ltfs tape", destFacts{LTFS: true, Fixed: true}, "TAPE"},
		{"disc drive", destFacts{Optical: true}, "OPTICAL"},
		{"usb stick", destFacts{Removable: true}, "FLASH"},
		{"removable no moving parts", destFacts{Removable: true, Rotating: &no}, "FLASH"},
		{"spinning disk", destFacts{Fixed: true, Rotating: &yes}, "HDD"},
		{"fixed flash", destFacts{Fixed: true, Rotating: &no}, "SSD"},
		{"fixed, cannot tell", destFacts{Fixed: true}, ""},
		{"network share", destFacts{Network: true}, ""},
		{"nothing known", destFacts{}, ""},
	} {
		if got, _ := kindFromFacts(c.f); got != c.want {
			t.Errorf("%s: kind %q, want %q", c.name, got, c.want)
		}
	}
	old := destFactsOf
	destFactsOf = func(string) destFacts { return destFacts{Removable: true} }
	defer func() { destFactsOf = old }()
	abs := t.TempDir()
	if k, why := DestinationKind(abs); k != "FLASH" || why == "" {
		t.Errorf("DestinationKind = %q, %q", k, why)
	}
	if k, _ := DestinationKind("relative/dir"); k != "" {
		t.Errorf("a relative path is not a drive: %q", k)
	}
	s := newIT(t)
	m := s.obj("GET", "/api/destination-kind?path="+abs, nil)
	if m["kind"] != "FLASH" {
		t.Errorf("endpoint: %v", m)
	}
}
