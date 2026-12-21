package main

import (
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
