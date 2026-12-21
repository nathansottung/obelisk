//go:build !guionly

package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// "Back up changes" to a disc or tape volume plans packages that fit that kind,
// not an 11 TB tape.
func TestPackages_BackupChangesSizesByKind(t *testing.T) {
	cases := []struct {
		kind    string
		want    int64
		wantErr bool
	}{
		{"OPTICAL", MediaPresets["DVD-R"], false},
		{"TAPE", MediaPresets["LTO8"], false},
		{"BD-R25", MediaPresets["BD-R25"], false},
	}
	for _, tc := range cases {
		app := newSetupApp(t)
		coll := app.Store.AddCollectionKind("Work", ArchiveSourced)
		src := t.TempDir()
		writeFile(t, src, "a.txt", "alpha")
		scanInto(t, app, coll.ID, src)
		vol := app.Store.AddVolume(Volume{Label: "V-01", Kind: tc.kind})
		r, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, ModePackage, t.TempDir(), 0, "", func(float64, string) {})
		if err != nil {
			t.Fatalf("%s: %v", tc.kind, err)
		}
		if len(r.Planned) != 1 {
			t.Fatalf("%s: planned %v", tc.kind, r.Planned)
		}
		var got int64
		for _, c := range app.Store.Chunks(coll.ID) {
			got = c.TargetBytes
		}
		if got != tc.want {
			t.Errorf("%s: package size %d, want %d", tc.kind, got, tc.want)
		}
		if tc.kind != "BD-R25" && !strings.Contains(r.Message, "sized for") {
			t.Errorf("%s: the message must say what size was assumed: %q", tc.kind, r.Message)
		}
	}
}

// The person chooses the disc size for a disc volume; the default is DVD-R, and the
// result says which was used. A choice that does not fit the kind is refused.
func TestPackages_DiscSizeIsChosen(t *testing.T) {
	disc := &Volume{Label: "DISC", Kind: "OPTICAL"}
	k, target, note, err := deltaPackageSize(disc, "", "", 10)
	if err != nil || k != "DVD-R" || target != MediaPresets["DVD-R"] || !strings.Contains(note, "DVD-R") {
		t.Errorf("default: %s %d %q %v", k, target, note, err)
	}
	k, target, note, err = deltaPackageSize(disc, "", "bd-r50", 10)
	if err != nil || k != "BD-R50" || target != MediaPresets["BD-R50"] || !strings.Contains(note, "BD-R50") {
		t.Errorf("chosen: %s %d %q %v", k, target, note, err)
	}
	if _, _, _, err = deltaPackageSize(disc, "", "LTO8", 10); err == nil {
		t.Error("a tape type for a disc volume must be refused")
	}
	if _, _, note, err = deltaPackageSize(&Volume{Label: "T", Kind: "TAPE"}, "", "", 10); err != nil || !strings.Contains(note, "LTO-7 or older") || !strings.Contains(note, "custom size") {
		t.Errorf("tape: %q %v", note, err)
	}
}

// A FAT32 folder is not given a package over what a FAT32 file can hold.
func TestPackages_DriveSizeKnowsFAT32(t *testing.T) {
	dir := t.TempDir()
	root := filepath.VolumeName(dir) + string(filepath.Separator)
	for _, fs := range []string{"FAT32", "NTFS"} {
		stubDrives(t, []string{root}, func(r string) (TargetDrive, bool) { return TargetDrive{Path: r, FS: fs, FreeBytes: 1 << 40}, true })
		_, target, _, err := deltaPackageSize(&Volume{Label: "D", Kind: "HDD"}, dir, "", 10)
		if err != nil {
			t.Fatal(err)
		}
		payload := int64(float64(target) / 1.10 * 0.985) // what a package's one data file holds, at par2 10
		if fs == "FAT32" && payload > planFATMaxFile {
			t.Errorf("%s: a data file of %d bytes is over what FAT32 holds", fs, payload)
		}
		if fs == "NTFS" && payload <= planFATMaxFile {
			t.Errorf("%s: a data file of %d bytes is needlessly small", fs, payload)
		}
	}
}

// A chosen media type is refused for a drive or a mirror, or when it does not fit the
// volume's kind, before any volume is made.
func TestPackages_MediaKindChoiceIsChecked(t *testing.T) {
	cases := []struct {
		chosen, vol, mode string
		ok                bool
	}{
		{"", "HDD", ModeMirror, true},
		{"BD-R25", "OPTICAL", ModePackage, true},
		{"LTO9", "TAPE", ModePackage, true},
		{"BD-R25", "HDD", ModePackage, false},
		{"BD-R25", "OPTICAL", ModeMirror, false},
		{"BD-R25", "TAPE", ModePackage, false},
		{"LTO8", "OPTICAL", ModePackage, false},
		{"NOPE", "OPTICAL", ModePackage, false},
	}
	for _, tc := range cases {
		if err := checkMediaKind(tc.chosen, tc.vol, tc.mode); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}
