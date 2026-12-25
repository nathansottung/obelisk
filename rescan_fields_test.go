package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

// exifRaw is a camera RAW stand-in: a bare TIFF block with a capture date and a
// body serial, which is how a .nef starts.
func exifRaw(dt, serial string) string {
	j := buildExifJPEG(dt, serial)
	return string(j[bytes.Index(j, []byte("Exif\x00\x00"))+6:])
}

// scannedRecords returns an archive's records by path, without the fields that
// differ between two scans of the same file: IDs and when it was first seen.
// Every other field is compared, so one added later is compared too.
func scannedRecords(t *testing.T, app *App, id int) map[string]File {
	t.Helper()
	out := map[string]File{}
	for _, f := range testFiles(t, app.Store.FilesOf(id)) {
		r := *f
		r.ID, r.CollectionID, r.FolderID, r.FirstSeen = 0, 0, 0, time.Time{}
		r.Versions = slices.Clone(r.Versions)
		for i := range r.Versions {
			r.Versions[i].FirstSeen, r.Versions[i].SupersededAt = time.Time{}, time.Time{}
		}
		out[r.RelPath] = r
	}
	return out
}

func scanNew(t *testing.T, src string) (*App, int) {
	t.Helper()
	app, _ := newTestApp(t, map[string]string{})
	id := app.Store.AddCollection("Shoots").ID
	if _, _, err := app.ScanFolder(id, src, noProg); err != nil {
		t.Fatal(err)
	}
	return app, id
}

// sameAsFirstScan checks that each file now in src has, in app, the record a
// first scan of src makes.
func sameAsFirstScan(t *testing.T, app *App, id int, src string) {
	t.Helper()
	fresh, freshID := scanNew(t, src)
	got := scannedRecords(t, app, id)
	for rel, want := range scannedRecords(t, fresh, freshID) {
		have := got[rel]
		have.Versions, want.Versions = nil, nil // a first scan has no history
		if !reflect.DeepEqual(have, want) {
			t.Errorf("%s after a rescan:\n %+v\nfirst scan:\n %+v", rel, have, want)
		}
	}
}

func rescan(t *testing.T, app *App, id int) {
	t.Helper()
	if _, err := app.ReconcileCollection(id, "", noProg); err != nil {
		t.Fatal(err)
	}
}

func TestRescan_RecordsMatchAFirstScan(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{
		"keep.nef":    exifRaw("2024:05:01 10:00:00", "BODY-AAA"),
		"edit.nef":    exifRaw("2024:05:01 11:00:00", "BODY-AAA"),
		"strip.nef":   exifRaw("2024:05:01 12:00:00", "BODY-AAA"),
		"rename.nef":  exifRaw("2024:05:01 13:00:00", "BODY-AAA"),
		"goes.nef":    exifRaw("2024:05:01 14:00:00", "BODY-AAA"),
		"notes.txt":   "no date here\n",
		"session.xmp": "<x/>",
	})
	app, id := scanNew(t, src)
	sameAsFirstScan(t, app, id, src)

	away := filepath.Join(t.TempDir(), "goes.nef")
	if err := os.Rename(filepath.Join(src, "goes.nef"), away); err != nil {
		t.Fatal(err)
	}
	rescan(t, app, id)
	if err := os.Rename(away, filepath.Join(src, "goes.nef")); err != nil {
		t.Fatal(err)
	}
	writeTree(t, src, map[string]string{
		"edit.nef":      exifRaw("2025:01:02 03:04:05", "BODY-BBB"),
		"strip.nef":     "rewritten with no metadata",
		"new/shot.nef":  exifRaw("2025:02:03 04:05:06", "BODY-CCC"),
		"new/shot.xmp":  "<x/>",
		"new/shot.jpg":  string(buildExifJPEG("2025:02:03 04:05:06", "BODY-CCC")),
		"new/blank.nef": "no metadata",
	})
	if err := os.Rename(filepath.Join(src, "rename.nef"), filepath.Join(src, "new", "renamed.nef")); err != nil {
		t.Fatal(err)
	}
	rescan(t, app, id)
	sameAsFirstScan(t, app, id, src)

	got := scannedRecords(t, app, id)
	if r := got["new/shot.nef"]; r.Role != RoleOriginals || r.ShotAt.IsZero() || r.CameraSerial != "BODY-CCC" {
		t.Errorf("a new RAW file: %+v", r)
	}
}

// Records an older build's rescan made have no role or date. A rescan fills
// them, waits while the source is away, and does not read a file's metadata
// again once it has a role.
func TestRescan_FillsRecordsFromOlderBuilds(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	raw := exifRaw("2024:05:01 10:00:00", "BODY-AAA")
	writeTree(t, src, map[string]string{"old.nef": raw, "seen.nef": raw})
	app, _ := newTestApp(t, map[string]string{})
	id := app.Store.AddCollection("Shoots").ID
	folder, err := app.Store.RegisterSource(id, src)
	if err != nil {
		t.Fatal(err)
	}
	sha, err := hashFileHex(filepath.Join(src, "old.nef"))
	if err != nil {
		t.Fatal(err)
	}
	for rel, role := range map[string]string{"old.nef": "", "seen.nef": RoleOriginals} {
		if _, err := app.Store.UpsertFileErr(File{CollectionID: id, FolderID: folder.ID, RelPath: rel,
			SizeBytes: int64(len(raw)), HashAlg: "SHA256", Hash: sha}); err != nil {
			t.Fatal(err)
		}
		if role != "" {
			for _, f := range testFiles(t, app.Store.FilesOf(id)) {
				if f.RelPath == rel {
					if _, err := app.Store.BackfillFileMedia(f.ID, time.Time{}, role, ""); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}

	if err := os.Rename(src, src+"-away"); err != nil {
		t.Fatal(err)
	}
	rescan(t, app, id)
	if r := scannedRecords(t, app, id)["old.nef"]; r.Role != "" || !r.ShotAt.IsZero() {
		t.Errorf("filled while the source was away: %+v", r)
	}
	if err := os.Rename(src+"-away", src); err != nil {
		t.Fatal(err)
	}
	rescan(t, app, id)
	got := scannedRecords(t, app, id)
	if r := got["old.nef"]; r.Role != RoleOriginals || r.ShotAt.IsZero() || r.CameraSerial != "BODY-AAA" {
		t.Errorf("not filled: %+v", r)
	}
	if r := got["seen.nef"]; !r.ShotAt.IsZero() {
		t.Errorf("a file already looked at was read for metadata again: %+v", r)
	}
}

func TestRescan_SearchOriginalsFindsNewRAWFiles(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{"readme.txt": "first\n"})
	app, id := scanNew(t, src)
	want := []string{"1.nef", "2.nef", "3.nef", "4.nef", "5.nef"}
	for _, n := range want {
		writeTree(t, src, map[string]string{n: exifRaw("2024:05:01 10:00:00", "BODY-AAA") + n})
	}
	rescan(t, app, id)
	rows, err := app.Store.Search(SearchQuery{CollectionID: id, Role: RoleOriginals,
		From: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r["rel_path"].(string))
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("searching Originals found %v, want %v", got, want)
	}
}
