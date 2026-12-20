//go:build !guionly

package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestDriveTarget_FitsWithMarginAndFAT32Limit(t *testing.T) {
	const gb = int64(1_000_000_000)
	if _, err := driveTargetBytes(-1, "NTFS", 10); err == nil {
		t.Fatal("unreadable free space must be an error, not a guess")
	}
	if _, err := driveTargetBytes(20<<20, "NTFS", 10); err == nil {
		t.Fatal("a drive with almost no room must be refused")
	}
	got, err := driveTargetBytes(400*gb, "exFAT", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got >= 400*gb || got < 380*gb {
		t.Fatalf("target %d should be under the free space with a small margin", got)
	}
	small, err := driveTargetBytes(1000*gb, "FAT32", 10)
	if err != nil {
		t.Fatal(err)
	}
	// The payload Plan will size from this target must stay under FAT32's limit.
	if payload := float64(small) / 1.10 * 0.985; payload >= float64(planFATMaxFile) {
		t.Fatalf("FAT32 payload %.0f reaches the 4 GiB file limit", payload)
	}
	// A FAT32 drive with less room than the cap keeps the free-space target.
	if tight, _ := driveTargetBytes(2*gb, "FAT32", 10); tight >= 2*gb {
		t.Fatalf("target %d does not leave a margin", tight)
	}
}

func withDrives(t *testing.T, ds []TargetDrive) {
	old := targetDriveList
	targetDriveList = func() []TargetDrive { return append([]TargetDrive(nil), ds...) }
	t.Cleanup(func() { targetDriveList = old })
}

func TestTargetDrives_PlansToTheDrivesFreeSpace(t *testing.T) {
	withDrives(t, []TargetDrive{
		{Path: "X:/", Label: "TESTDRIVE", FS: "exFAT", SizeBytes: 500e9, FreeBytes: 412e9},
		{Path: "Y:/", Label: "NOROOM", FS: "NTFS", SizeBytes: 500e9, FreeBytes: -1},
	})
	s := newIT(t)
	s.setConfig(nil)
	src := s.makeSource(map[string][]byte{"a.txt": []byte("hello")})
	cid := int(s.obj("POST", "/api/collections", map[string]any{"name": "D"})["id"].(float64))
	s.job(s.obj("POST", fmt.Sprintf("/api/collections/%d/scan", cid), map[string]any{"path": src}))

	list := s.arr("GET", "/api/plan/drives", nil)
	if len(list) != 2 {
		t.Fatalf("drives: %v", list)
	}
	first := list[0].(map[string]any)
	if first["target_bytes"].(float64) <= 0 || first["target_bytes"].(float64) >= 412e9 {
		t.Fatalf("first drive target: %v", first)
	}
	if second := list[1].(map[string]any); second["target_bytes"].(float64) != 0 || second["reason"] == "" {
		t.Fatalf("a drive with unreadable free space must say so and get no target: %v", second)
	}

	// Free space that cannot be read: refused, nothing planned.
	m := s.obj("POST", "/api/plan", map[string]any{"collection_id": cid, "drive_path": "Y:/", "encrypted": false})
	if s.status(m) != 400 || !strings.Contains(fmt.Sprint(m["error"]), "could not be read") {
		t.Fatalf("unreadable free space must be refused: %v", m)
	}
	// A drive that is not listed: refused.
	if m := s.obj("POST", "/api/plan", map[string]any{"collection_id": cid, "drive_path": "Z:/", "encrypted": false}); s.status(m) != 400 {
		t.Fatalf("an unlisted drive must be refused: %v", m)
	}
	if n := len(s.arr("GET", fmt.Sprintf("/api/chunks?collection_id=%d", cid), nil)); n != 0 {
		t.Fatalf("a refused plan must create nothing, found %d packages", n)
	}

	plan := s.obj("POST", "/api/plan", map[string]any{"collection_id": cid, "drive_path": "X:/", "encrypted": false})
	pkgs, _ := plan["chunks_created"].([]any)
	if len(pkgs) != 1 {
		t.Fatalf("plan: %v", plan)
	}
	target := pkgs[0].(map[string]any)["target_bytes"].(float64)
	if target <= 0 || target > first["target_bytes"].(float64) {
		t.Fatalf("package target %v must fit the drive's target %v", target, first["target_bytes"])
	}
}
