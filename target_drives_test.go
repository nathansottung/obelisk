//go:build !guionly

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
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
		"/dev/sda2 / btrfs rw,subvol=/@ 0 0",
		"/dev/sda2 /home btrfs rw,subvol=/@home 0 0",
		"/dev/sda2 /var/log btrfs rw,subvol=/@log 0 0",
		"/dev/sda1 /boot/efi vfat rw 0 0",
		"/dev/sdb1 /media/user/STICK\\040ONE vfat rw 0 0",
		"/dev/sdc1 /mnt/readonly ext4 ro,relatime 0 0",
		"/dev/sdd1 /mnt/backup ext4 rw 0 0",
		"/dev/sdd1 /mnt/backup ext4 rw 0 0",
		"server:/export /mnt/nas nfs4 rw 0 0",
		"//srv/share /mnt/share cifs rw 0 0",
		"tmpfs /mnt/ramdisk tmpfs rw 0 0",
		"/dev/loop3 /snap/core/1 squashfs ro 0 0",
		"proc /proc proc rw 0 0",
	}, "\n")
	got := parseMountRoots(text, func(string) bool { return true })
	want := []string{"/", "/media/user/STICK ONE", "/mnt/backup"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("mount roots = %q, want %q (each device once, no read-only, plain folders, network, ram or boot mounts)", got, want)
	}
	// A file mounted over on a device (resolv.conf) must not use the device up: the
	// real folder mounted from the same device is still a drive.
	two := "/dev/sdx1 /etc/resolv.conf ext4 rw 0 0\n/dev/sdx1 /data ext4 rw 0 0"
	if got := parseMountRoots(two, func(p string) bool { return p != "/etc/resolv.conf" }); fmt.Sprint(got) != "[/data]" {
		t.Fatalf("directory check must come before a device counts as seen: %q", got)
	}
	// Every mount on the device of / belongs to the system.
	if !mountOnSystemDevice(text, "/home") || !mountOnSystemDevice(text, "/") || mountOnSystemDevice(text, "/mnt/backup") {
		t.Fatal("a mount on the device of / is the system's; others are not")
	}
}

func TestContainer_ListsNoDrivesAndSaysWhy(t *testing.T) {
	old := drivesHidden
	drivesHidden = func() bool { return true }
	t.Cleanup(func() { drivesHidden = old })
	stubDrives(t, []string{"X:/"}, func(p string) (TargetDrive, bool) {
		return TargetDrive{Path: p, FS: "NTFS", FreeBytes: 100e9}, true
	})
	s := newIT(t)
	m := s.obj("GET", "/api/plan/drives", nil)
	if ds, _ := m["drives"].([]any); len(ds) != 0 {
		t.Fatalf("a container cannot see plugged-in drives: %v", m)
	}
	if !strings.Contains(fmt.Sprint(m["note"]), "Obelisk runs in a container and cannot see plugged-in drives. Use Custom size.") {
		t.Fatalf("note: %v", m["note"])
	}
	for name, f := range map[string]containerFacts{
		"containerenv": {ContainerEnvFile: true}, "dockerenv": {DockerEnvFile: true},
		"cgroup": {Cgroup: "12:memory:/docker/abc"}, "container variable": {EnvContainer: "podman"},
		"kubernetes": {K8sHost: "10.0.0.1"}, "overlay root": {Mounts: "overlay / overlay rw 0 0\n/dev/sda1 /data ext4 rw 0 0"},
	} {
		if !containerFromFacts(f) {
			t.Errorf("%s should be a container", name)
		}
	}
	if containerFromFacts(containerFacts{Cgroup: "0::/user.slice", Mounts: "/dev/sda1 / ext4 rw 0 0\noverlay /mnt/x overlay rw 0 0"}) {
		t.Error("a host with an overlay mount that is not / is not a container")
	}
}

// One probe per drive at a time: a disk that is slow to answer is asked once, not once per caller.
func TestProbeWithin_OneProbePerDriveInFlight(t *testing.T) {
	old := targetDriveTimeout
	targetDriveTimeout = 100 * time.Millisecond
	t.Cleanup(func() { targetDriveTimeout = old })
	release := make(chan struct{})
	var calls atomic.Int32
	stubDrives(t, []string{"Q:/"}, func(p string) (TargetDrive, bool) {
		calls.Add(1)
		<-release
		return TargetDrive{Path: p, FreeBytes: 1}, true
	})
	for i := 0; i < 3; i++ {
		if d, _ := probeWithin("Q:/"); d.Reason == "" {
			t.Fatal("a slow drive should be reported as not answering")
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("the drive was probed %d times while the first probe was still running", n)
	}
	close(release)
	time.Sleep(50 * time.Millisecond)
	if d, ok := probeWithin("Q:/"); !ok || d.Reason != "" {
		t.Fatalf("after the probe ends a new one starts: %+v %v", d, ok)
	}
}

// A probe that never returns does not block its drive for good: after the stale time
// one new probe may start.
func TestProbeWithin_AStuckProbeIsReplacedAfterAWhile(t *testing.T) {
	oldT, oldS := targetDriveTimeout, probeStale
	targetDriveTimeout, probeStale = 50*time.Millisecond, 150*time.Millisecond
	t.Cleanup(func() { targetDriveTimeout, probeStale = oldT, oldS })
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	var calls atomic.Int32
	stubDrives(t, []string{"S:/"}, func(p string) (TargetDrive, bool) {
		if calls.Add(1) == 1 {
			<-block // the first one never returns
		}
		return TargetDrive{Path: p, FreeBytes: 1}, true
	})
	probeWithin("S:/")
	time.Sleep(250 * time.Millisecond)
	if d, ok := probeWithin("S:/"); !ok || d.Reason != "" || calls.Load() != 2 {
		t.Fatalf("one new probe should start after the stale time: %+v calls %d", d, calls.Load())
	}
}

// A source belongs to the longest mount that contains it.
func TestTargetDrives_SourceBelongsToTheLongestMount(t *testing.T) {
	outer := t.TempDir()
	inner := filepath.Join(outer, "mnt")
	src := filepath.Join(inner, "photos")
	stubDrives(t, []string{outer, inner}, func(p string) (TargetDrive, bool) {
		return TargetDrive{Path: p, FS: "ext4", FreeBytes: 100e9}, true
	})
	ds := PlugInDrives(10, []string{src})
	if ds[0].HoldsSource || !ds[1].HoldsSource {
		t.Fatalf("only the inner mount holds the source: %+v", ds)
	}
	d, _ := targetDriveByPath(outer, 10, []string{src})
	if d.HoldsSource {
		t.Fatal("the outer mount does not hold a source that lies on the inner one")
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
	if got := tarCost(1, "caf\u00e9.txt"); got != 2048 {
		t.Errorf("a name with non-ASCII letters needs an extended header: %d", got)
	}
}

func stubDrives(t *testing.T, roots []string, probe func(string) (TargetDrive, bool)) {
	oldR, oldP := targetDriveRoots, targetDriveProbe
	targetDriveRoots = func() []string { return roots }
	targetDriveProbe = probe
	clearFlights := func() { probeMu.Lock(); probeFlights = map[string]*probeFlight{}; probeMu.Unlock() }
	clearFlights() // no probe left over from another test answers for this one
	t.Cleanup(func() { targetDriveRoots, targetDriveProbe = oldR, oldP; clearFlights() })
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
	var pathsMu sync.Mutex // drives are probed at the same time
	stubDrives(t, []string{"X:/", "Y:/", "W:/"}, func(p string) (TargetDrive, bool) {
		probed.Add(1)
		pathsMu.Lock()
		probedPaths = append(probedPaths, p)
		pathsMu.Unlock()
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
	list, _ := s.obj("GET", fmt.Sprintf("/api/plan/drives?collection_id=%d", cid), nil)["drives"].([]any)
	if len(list) != 3 {
		t.Fatalf("drives: %v", list)
	}
	if second := list[1].(map[string]any); second["target_bytes"].(float64) != 0 || second["reason"] == "" {
		t.Fatalf("a drive with unreadable free space must say so and get no target: %v", second)
	}

	probed.Store(0)
	pathsMu.Lock()
	probedPaths = nil
	pathsMu.Unlock()
	m := s.obj("POST", "/api/plan", map[string]any{"collection_id": cid, "drive_path": "Y:/", "encrypted": false})
	if s.status(m) != 400 || !strings.Contains(fmt.Sprint(m["error"]), "could not be read") {
		t.Fatalf("unreadable free space must be refused: %v", m)
	}
	pathsMu.Lock()
	read := append([]string(nil), probedPaths...)
	pathsMu.Unlock()
	if probed.Load() != 1 || len(read) != 1 || read[0] != "Y:/" {
		t.Fatalf("planning must read only the chosen drive, read %v", read)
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
