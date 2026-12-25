package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync/atomic"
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
// them, and waits while the source is away.
func TestRescan_FillsRecordsFromOlderBuilds(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	raw := exifRaw("2024:05:01 10:00:00", "BODY-A")
	writeTree(t, src, map[string]string{"old.nef": raw})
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
	if _, err := app.Store.UpsertFileErr(File{CollectionID: id, FolderID: folder.ID, RelPath: "old.nef",
		SizeBytes: int64(len(raw)), HashAlg: "SHA256", Hash: sha}); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(src, src+"-away"); err != nil {
		t.Fatal(err)
	}
	rescan(t, app, id)
	if r := fieldsOf(t, app, id, "old.nef"); r.Role != "" || !r.ShotAt.IsZero() {
		t.Errorf("filled while the source was away: %+v", r)
	}
	if err := os.Rename(src+"-away", src); err != nil {
		t.Fatal(err)
	}
	rescan(t, app, id)
	if r := fieldsOf(t, app, id, "old.nef"); r.Role != RoleOriginals || r.ShotAt.IsZero() || r.CameraSerial != "BODY-A" {
		t.Errorf("not filled: %+v", r)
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

const (
	oldDate = "2024:05:01 10:00:00"
	newDate = "2025:01:02 03:04:05"
)

// editedUnderOldBuild leaves rel's record as an older build's rescan did after an
// edit: the new hash, with the role, date and serial of the old bytes.
func editedUnderOldBuild(t *testing.T, app *App, id int, src, rel, body string) {
	t.Helper()
	before := fieldsOf(t, app, id, rel)
	writeTree(t, src, map[string]string{rel: body})
	sha, err := hashFileHex(filepath.Join(src, rel))
	if err != nil {
		t.Fatal(err)
	}
	// The older rescan supplied no role, date or serial.
	f, err := app.Store.UpsertFileErr(File{CollectionID: id, FolderID: before.FolderID, RelPath: rel,
		SizeBytes: int64(len(body)), HashAlg: "SHA256", Hash: sha})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Store.BackfillFileMedia(f.ID, before.ShotAt, before.Role, before.CameraSerial); err != nil {
		t.Fatal(err)
	}
	if got := fieldsOf(t, app, id, rel); !got.ShotAt.Equal(before.ShotAt) || got.Hash != sha || len(got.Versions) != 1 {
		t.Fatalf("the older build's record was not set up: %+v", got)
	}
}

func fieldsOf(t *testing.T, app *App, id int, rel string) File {
	t.Helper()
	for _, f := range testFiles(t, app.Store.FilesOf(id)) {
		if f.RelPath == rel {
			return *f
		}
	}
	t.Fatalf("no record of %s", rel)
	return File{}
}

// sourceReads reads a source again, by Rescan & compare or by a folder scan.
var sourceReads = map[string]func(*testing.T, *App, int, string){
	"rescan": func(t *testing.T, app *App, id int, src string) { rescan(t, app, id) },
	"folder scan": func(t *testing.T, app *App, id int, src string) {
		t.Helper()
		if _, _, err := app.ScanFolder(id, src, noProg); err != nil {
			t.Fatal(err)
		}
	},
}

// fakeProbe stands in for ffprobe: a file holds its date, or "none".
func fakeProbe(t *testing.T) (calls *atomic.Int32, broken *atomic.Bool) {
	t.Helper()
	calls, broken = new(atomic.Int32), new(atomic.Bool)
	real := probeMedia
	t.Cleanup(func() { probeMedia = real })
	probeMedia = func(path string, _ Config) (time.Time, bool) {
		calls.Add(1)
		b, err := os.ReadFile(path)
		if err != nil || broken.Load() {
			return time.Time{}, false
		}
		return parseExifTime(string(b)), true
	}
	return calls, broken
}

func TestRescan_CorrectsWhatAnOldBuildLeftAfterAnEdit(t *testing.T) {
	for how, read := range sourceReads {
		t.Run(how, func(t *testing.T) {
			fakeProbe(t)
			src := t.TempDir()
			writeTree(t, src, map[string]string{
				"dated.nef": exifRaw(oldDate, "BODY-A"), "bare.nef": exifRaw(oldDate, "BODY-A"),
				"dated.mov": oldDate, "bare.mov": oldDate,
			})
			app, id := scanNew(t, src)
			editedUnderOldBuild(t, app, id, src, "dated.nef", exifRaw(newDate, "BODY-B"))
			editedUnderOldBuild(t, app, id, src, "bare.nef", "no metadata")
			editedUnderOldBuild(t, app, id, src, "dated.mov", newDate)
			editedUnderOldBuild(t, app, id, src, "bare.mov", "none")
			read(t, app, id, src)
			for _, rel := range []string{"dated.nef", "dated.mov"} {
				if r := fieldsOf(t, app, id, rel); !r.ShotAt.Equal(parseExifTime(newDate)) {
					t.Errorf("%s keeps %v", rel, r.ShotAt)
				}
			}
			for _, rel := range []string{"bare.nef", "bare.mov"} {
				if r := fieldsOf(t, app, id, rel); !r.ShotAt.IsZero() || r.CameraSerial != "" || r.Role == "" {
					t.Errorf("%s keeps the old bytes' metadata: %v %q %q", rel, r.ShotAt, r.CameraSerial, r.Role)
				}
			}
		})
	}
}

func TestRescan_AFailedReadKeepsTheValue(t *testing.T) {
	for how, read := range sourceReads {
		t.Run(how, func(t *testing.T) {
			_, broken := fakeProbe(t)
			src := t.TempDir()
			writeTree(t, src, map[string]string{"a.nef": exifRaw(oldDate, "BODY-A"), "a.mov": oldDate})
			app, id := scanNew(t, src)
			// An edited record is read again for video too.
			editedUnderOldBuild(t, app, id, src, "a.mov", newDate)
			broken.Store(true)
			real := readShotMeta
			t.Cleanup(func() { readShotMeta = real })
			readShotMeta = func(string) (time.Time, string, bool) { return time.Time{}, "", false }
			read(t, app, id, src)
			for _, rel := range []string{"a.nef", "a.mov"} {
				if r := fieldsOf(t, app, id, rel); !r.ShotAt.Equal(parseExifTime(oldDate)) {
					t.Errorf("%s lost its date to a failed read: %v", rel, r.ShotAt)
				}
			}
		})
	}
}

func TestRescan_RetriesAFailedHeaderReadOfANewImage(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{"readme.txt": "first\n"})
	app, id := scanNew(t, src)
	writeTree(t, src, map[string]string{"new.nef": exifRaw(oldDate, "BODY-A")})
	real := readShotMeta
	t.Cleanup(func() { readShotMeta = real })
	readShotMeta = func(string) (time.Time, string, bool) { return time.Time{}, "", false }
	rescan(t, app, id)
	readShotMeta = real
	rescan(t, app, id)
	if r := fieldsOf(t, app, id, "new.nef"); r.ShotAt.IsZero() || r.CameraSerial != "BODY-A" {
		t.Errorf("not read again: %+v", r)
	}
}

// A rescan of unchanged files probes no unedited audio or video again, and on the
// catalog database writes nothing.
func TestRescan_UnchangedFilesAreNotProbedOrWritten(t *testing.T) {
	calls, _ := fakeProbe(t)
	src := t.TempDir()
	writeTree(t, src, map[string]string{
		"a.nef": exifRaw(oldDate, "BODY-A"), "bare.nef": "no metadata", "notes.txt": "x\n",
		"a.mov": oldDate, "bare.mov": "none",
	})
	app, id := scanNew(t, src)
	calls.Store(0)
	saved := app.Store.saveGen
	// Scoped, so the rescan saves no drift report of its own.
	if _, err := app.ReconcileCollection(id, filepath.ToSlash(src), noProg); err != nil {
		t.Fatal(err)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("ffprobe ran %d times on unchanged files", n)
	}
	// One save is the rescan's own log entry; a file record written adds another.
	if n := app.Store.saveGen - saved; app.Store.be != nil && n != 1 {
		t.Errorf("an unchanged rescan made %d catalog changes, want only its log entry", n)
	}
}
