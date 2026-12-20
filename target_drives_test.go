//go:build !guionly

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
	if tight, _ := driveTargetBytes(2*gb, "FAT32", 10); tight >= 2*gb {
		t.Fatalf("target %d does not leave a margin", tight)
	}
}

// On FAT32 neither the payload nor a spanned segment may reach 4 GiB: a file over
// about 4.2 GB is cut into segments of segmentBytes(target).
func TestDriveTarget_FAT32SegmentsFitTheFileLimit(t *testing.T) {
	for _, par2 := range []int{0, 5, 10, 40} {
		target, err := driveTargetBytes(1000_000_000_000, "FAT32", par2)
		if err != nil {
			t.Fatal(err)
		}
		if seg := segmentBytes(target); seg >= planFATMaxFile {
			t.Errorf("par2 %d: a segment of %d bytes does not fit FAT32's %d byte file limit", par2, seg, int64(planFATMaxFile))
		}
		if payload := float64(target) / (1 + float64(par2)/100) * 0.985; payload >= float64(planFATMaxFile) {
			t.Errorf("par2 %d: payload %.0f reaches the file limit", par2, payload)
		}
	}
}

func TestMountRoots_OnlyRealMounts(t *testing.T) {
	text := strings.Join([]string{
		"/dev/sda2 / ext4 rw 0 0",
		"/dev/sda1 /boot/efi vfat rw 0 0",
		"/dev/sdb1 /media/user/STICK\\040ONE vfat rw 0 0",
		"/dev/sdc1 /mnt/backup ext4 rw 0 0",
		"/dev/sdc1 /mnt/backup ext4 rw 0 0",
		"server:/export /mnt/nas nfs4 rw 0 0",
		"//srv/share /mnt/share cifs rw 0 0",
		"tmpfs /mnt/ramdisk tmpfs rw 0 0",
		"/dev/loop3 /snap/core/1 squashfs ro 0 0",
		"proc /proc proc rw 0 0",
	}, "\n")
	got := parseMountRoots(text)
	want := []string{"/", "/media/user/STICK ONE", "/mnt/backup"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("mount roots = %q, want %q (plain folders, network, ram and boot mounts are not drives)", got, want)
	}
}

func TestTarCost_CountsHeadersAndPadding(t *testing.T) {
	if got := tarCost(0, "a.txt"); got != 512 {
		t.Errorf("empty file = %d, want one 512-byte header", got)
	}
	if got := tarCost(1, "a.txt"); got != 1024 {
		t.Errorf("1 byte = %d, want header plus one padded block", got)
	}
	if got := tarCost(1024, "a.txt"); got != 1536 {
		t.Errorf("1024 bytes = %d, want header plus two blocks", got)
	}
	if got := tarCost(1, strings.Repeat("d/", 80)+"f"); got != 2048 {
		t.Errorf("a long name needs an extended header too: %d", got)
	}
}

func stubDrives(t *testing.T, roots []string, probe func(string) (TargetDrive, bool)) {
	oldR, oldP := targetDriveRoots, targetDriveProbe
	targetDriveRoots = func() []string { return roots }
	targetDriveProbe = probe
	t.Cleanup(func() { targetDriveRoots, targetDriveProbe = oldR, oldP })
}

// A disk that does not answer must not hang the list: it is shown with a reason,
// the others are listed as usual.
func TestTargetDrives_DeadDiskDoesNotHangTheList(t *testing.T) {
	old := targetDriveTimeout
	targetDriveTimeout = 150 * time.Millisecond
	t.Cleanup(func() { targetDriveTimeout = old })
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	stubDrives(t, []string{"X:/", "Y:/"}, func(p string) (TargetDrive, bool) {
		if p == "Y:/" {
			<-block
		}
		return TargetDrive{Path: p, Label: p, FS: "NTFS", FreeBytes: 100e9}, true
	})
	start := time.Now()
	ds := PlugInDrives(10, nil)
	if time.Since(start) > 3*time.Second {
		t.Fatalf("the list took %v", time.Since(start))
	}
	if len(ds) != 2 || ds[0].TargetBytes <= 0 || ds[1].TargetBytes != 0 || ds[1].Reason == "" {
		t.Fatalf("drives: %+v", ds)
	}
}

func TestTargetDrives_HoldsSourceAndRemovable(t *testing.T) {
	src := t.TempDir()
	parent := filepath.Dir(src)
	stubDrives(t, []string{parent, "Z:/"}, func(p string) (TargetDrive, bool) {
		return TargetDrive{Path: p, FS: "NTFS", FreeBytes: 100e9, Removable: p == "Z:/"}, true
	})
	ds := PlugInDrives(10, []string{src})
	if !ds[0].HoldsSource || ds[1].HoldsSource {
		t.Fatalf("only the drive holding the source folder is marked: %+v", ds)
	}
}

func TestTargetDrives_PlansToTheDrivesFreeSpace(t *testing.T) {
	var probed atomic.Int32
	var probedPaths []string
	stubDrives(t, []string{"X:/", "Y:/", "W:/"}, func(p string) (TargetDrive, bool) {
		probed.Add(1)
		probedPaths = append(probedPaths, p)
		switch p {
		case "X:/":
			return TargetDrive{Path: p, Label: "TESTDRIVE", FS: "exFAT", SizeBytes: 500e9, FreeBytes: 300e6}, true
		case "Y:/":
			return TargetDrive{Path: p, Label: "NOROOM", FS: "NTFS", SizeBytes: 500e9, FreeBytes: -1}, true
		}
		return TargetDrive{Path: p, Label: "BIG", FS: "NTFS", FreeBytes: 400e9}, true
	})
	s := newIT(t)
	s.setConfig(nil)
	cid := catalogFiles(t, s, "D", 3, 120_000_000)
	list := s.arr("GET", fmt.Sprintf("/api/plan/drives?collection_id=%d", cid), nil)
	if len(list) != 3 {
		t.Fatalf("drives: %v", list)
	}
	if second := list[1].(map[string]any); second["target_bytes"].(float64) != 0 || second["reason"] == "" {
		t.Fatalf("a drive with unreadable free space must say so and get no target: %v", second)
	}

	probed.Store(0)
	probedPaths = nil
	m := s.obj("POST", "/api/plan", map[string]any{"collection_id": cid, "drive_path": "Y:/", "encrypted": false})
	if s.status(m) != 400 || !strings.Contains(fmt.Sprint(m["error"]), "could not be read") {
		t.Fatalf("unreadable free space must be refused: %v", m)
	}
	if probed.Load() != 1 || probedPaths[0] != "Y:/" {
		t.Fatalf("planning must read only the chosen drive, read %v", probedPaths)
	}
	if m := s.obj("POST", "/api/plan", map[string]any{"collection_id": cid, "drive_path": "Z:/", "encrypted": false}); s.status(m) != 400 {
		t.Fatalf("an unlisted drive must be refused: %v", m)
	}
	if n := len(s.arr("GET", fmt.Sprintf("/api/chunks?collection_id=%d", cid), nil)); n != 0 {
		t.Fatalf("a refused plan must create nothing, found %d packages", n)
	}

	// Three 120 MB files, a drive with 300 MB free: each package is sized for the whole
	// drive, so the result says that together they do not fit, and names the drive.
	plan := s.obj("POST", "/api/plan", map[string]any{"collection_id": cid, "drive_path": "X:/", "encrypted": false})
	pkgs, _ := plan["chunks_created"].([]any)
	if len(pkgs) < 2 {
		t.Fatalf("expected several packages: %v", plan)
	}
	for _, p := range pkgs {
		if tb := p.(map[string]any)["target_bytes"].(float64); tb <= 0 || tb > 300e6 {
			t.Fatalf("package target %v must fit the drive's free space", tb)
		}
	}
	drv, _ := plan["drive"].(map[string]any)
	if drv == nil || drv["label"] != "TESTDRIVE" || drv["fits"] != false || drv["total_bytes"].(float64) <= drv["free_bytes"].(float64) {
		t.Fatalf("the result must compare the total with the drive's free space: %v", plan["drive"])
	}
}

// With a drive as the target, each file counts with its tar header and padding, so
// many small files are not packed past what the drive can hold.
func TestPlan_DriveTargetCountsTarOverhead(t *testing.T) {
	s := newIT(t)
	s.setConfig(nil)
	count := func(name string, overhead bool) int {
		cid := catalogFiles(t, s, name, 120, 1000)
		res, err := s.app.planSized(cid, "CUSTOM", 0.00004, 10, false, "", overhead)
		if err != nil {
			t.Fatal(err)
		}
		return len(res.Chunks)
	}
	plain, withTar := count("P", false), count("T", true)
	if withTar <= plain {
		t.Fatalf("counting tar headers should need more packages (%d) than raw sizes (%d)", withTar, plain)
	}
}

// catalogFiles records n files of size bytes in a new archive without making them on
// disk: planning reads only the catalog.
func catalogFiles(t *testing.T, s *itServer, name string, n int, size int64) int {
	t.Helper()
	coll := s.app.Store.AddCollection(name)
	fo := s.app.Store.AddFolder(coll.ID, t.TempDir())
	for i := 0; i < n; i++ {
		s.app.Store.UpsertFile(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: fmt.Sprintf("f%03d.bin", i), SizeBytes: size, HashAlg: "SHA256", Hash: testHash(fmt.Sprint(name, i)), Role: RoleOriginals})
	}
	return coll.ID
}
