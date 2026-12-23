//go:build !guionly

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A copy counts for a file only when it holds that file's current version, at that
// file's path: an edited file is not protected by its old backup, and a file whose
// bytes equal another file's is still copied to its own path.

type creditFix struct {
	app  *App
	coll int
	vol  int
	src  string
	dest string
}

func newCreditFix(t *testing.T) *creditFix {
	t.Helper()
	app := newSetupApp(t)
	coll := app.Store.AddCollectionKind("Work", ArchiveSourced)
	if err := app.Store.SetAssignment(coll.ID, "", "single-copy"); err != nil {
		t.Fatal(err)
	}
	vol := app.Store.AddVolume(Volume{Label: "DRIVE-A", Kind: "HDD"})
	return &creditFix{app: app, coll: coll.ID, vol: vol.ID, src: t.TempDir(), dest: createdForTest(t, app, filepath.Join(t.TempDir(), "mirror"))}
}

func (x *creditFix) run(t *testing.T, base string) *BackupChangesResult {
	t.Helper()
	r, err := x.app.BackupChanges(x.coll, nil, x.vol, base, ModeMirror, x.dest, 0, "", func(float64, string) {})
	if err != nil {
		t.Fatal(err)
	}
	if r.Failed != 0 || len(r.Collisions) != 0 {
		t.Fatalf("failed=%d collisions=%v", r.Failed, r.Collisions)
	}
	return r
}

// runAllowingFailures is run for a step that may report a file it could not copy.
func (x *creditFix) runAllowingFailures(t *testing.T, base string) *BackupChangesResult {
	t.Helper()
	r, err := x.app.BackupChanges(x.coll, nil, x.vol, base, ModeMirror, x.dest, 0, "", func(float64, string) {})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (x *creditFix) preview(t *testing.T, base string) int {
	t.Helper()
	d, err := x.app.BackupDeltaPreview(x.coll, nil, x.vol, base, ModeMirror, x.dest, "")
	if err != nil {
		t.Fatal(err)
	}
	return d.Files
}

func (x *creditFix) file(t *testing.T, rel string) *File {
	t.Helper()
	for _, f := range testFiles(t, x.app.Store.FilesOf(x.coll)) {
		if f.RelPath == rel {
			return f
		}
	}
	t.Fatalf("no file %s", rel)
	return nil
}

func (x *creditFix) status(t *testing.T, rel string) string {
	t.Helper()
	return noErr[map[int]string](t)(x.app.Store.FileStatuses(x.coll))[x.file(t, rel).ID]
}

func (x *creditFix) onDrive(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(x.dest, filepath.FromSlash(rel)))
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return string(b)
}

// An edited file is not COMPLETE after its scan; the protection run copies the new
// version; the status then holds across a reopened catalog, and the old version
// stays listed with where it is.
func TestCopyCredit_EditedFileIsNotProtectedByItsOldVersion(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		x := newCreditFix(t)
		writeFile(t, x.src, "edit.xmp", "version-A")
		scanInto(t, x.app, x.coll, x.src)
		x.run(t, BaseVolume)
		if got := x.status(t, "edit.xmp"); got != StatusComplete {
			t.Fatalf("after the first backup: %s", got)
		}
		writeFile(t, x.src, "edit.xmp", "version-B")
		scanInto(t, x.app, x.coll, x.src)
		f := x.file(t, "edit.xmp")
		if f.Hash != sha256Of("version-B") {
			t.Fatal("the scan did not record the edit")
		}

		if got := x.status(t, "edit.xmp"); got == StatusComplete || got == StatusOverComplete {
			t.Errorf("an edited file shows %s", got)
		}
		prot := noErr[ProtectionResult](t)(x.app.Store.Protection(x.coll))
		if prot.Summary[StatusComplete] != 0 {
			t.Errorf("the protection tree counts %d complete files: %v", prot.Summary[StatusComplete], prot.Summary)
		}
		if n := x.preview(t, BaseProtection); n != 1 {
			t.Errorf("protection preview offers %d files, want 1", n)
		}
		if n := x.preview(t, BaseVolume); n != 1 {
			t.Errorf("volume preview offers %d files, want 1", n)
		}
		if hits, err := x.app.Store.Search(SearchQuery{Text: "edit.xmp", CollectionID: x.coll}); err != nil || len(hits) != 1 || hits[0]["protection_status"] == StatusComplete {
			t.Errorf("search shows %v (%v)", hits, err)
		}
		// The old version is still listed, and located in the package that holds it.
		vs := noErr[[]FileVersionView](t)(x.app.Store.FileVersions(f.ID))
		var old *FileVersionView
		for i := range vs {
			if vs[i].Hash == sha256Of("version-A") {
				old = &vs[i]
			}
		}
		if old == nil || old.Current || len(old.Packages) == 0 {
			t.Errorf("the old version is not listed and located: %+v", vs)
		}

		r := x.run(t, BaseProtection)
		if r.Files != 1 || x.onDrive(t, "edit.xmp") != "version-B" {
			t.Errorf("the run copied %d files; the drive holds %q", r.Files, x.onDrive(t, "edit.xmp"))
		}
		if got := x.status(t, "edit.xmp"); got != StatusComplete {
			t.Errorf("after the run: %s", got)
		}
		if n := x.preview(t, BaseProtection) + x.preview(t, BaseVolume); n != 0 {
			t.Errorf("previews offer %d files after the run", n)
		}
		if r := x.run(t, BaseVolume); r.Files != 0 {
			t.Errorf("an unchanged file was copied again (%d)", r.Files)
		}

		x.app = reopened(t, x.app, func() {})
		if got := x.status(t, "edit.xmp"); got != StatusComplete {
			t.Errorf("after reopening: %s", got)
		}
		if n := x.preview(t, BaseProtection) + x.preview(t, BaseVolume); n != 0 {
			t.Errorf("previews offer %d files after reopening", n)
		}
	})
}

// A file that goes back to the bytes of its backed-up version counts as backed up.
func TestCopyCredit_FileBackToItsBackedUpVersion(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		x := newCreditFix(t)
		writeFile(t, x.src, "a.xmp", "version-A")
		scanInto(t, x.app, x.coll, x.src)
		x.run(t, BaseVolume)
		writeFile(t, x.src, "a.xmp", "version-B")
		scanInto(t, x.app, x.coll, x.src)
		writeFile(t, x.src, "a.xmp", "version-A")
		scanInto(t, x.app, x.coll, x.src)
		if got := x.status(t, "a.xmp"); got != StatusComplete {
			t.Errorf("status %s", got)
		}
		if n := x.preview(t, BaseProtection) + x.preview(t, BaseVolume); n != 0 {
			t.Errorf("previews offer %d files", n)
		}
	})
}

// A changed file whose new bytes match another file, and a new file with the same
// bytes, land at their own paths.
func TestCopyCredit_VolumeBaseCopiesPathsNotJustBytes(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		x := newCreditFix(t)
		writeFile(t, x.src, "a.xmp", "one")
		writeFile(t, x.src, "b.xmp", "two")
		scanInto(t, x.app, x.coll, x.src)
		x.run(t, BaseVolume)
		writeFile(t, x.src, "a.xmp", "two")
		writeFile(t, x.src, "new.xmp", "two")
		scanInto(t, x.app, x.coll, x.src)

		if n := x.preview(t, BaseVolume); n != 2 {
			t.Errorf("volume preview offers %d files, want 2", n)
		}
		if r := x.run(t, BaseVolume); r.Files != 2 {
			t.Errorf("copied %d files, want 2", r.Files)
		}
		for _, rel := range []string{"a.xmp", "b.xmp", "new.xmp"} {
			if got := x.onDrive(t, rel); got != "two" {
				t.Errorf("%s on the drive holds %q", rel, got)
			}
		}
		if n := x.preview(t, BaseVolume) + x.preview(t, BaseProtection); n != 0 {
			t.Errorf("previews offer %d files after the run", n)
		}
		if r := x.run(t, BaseVolume); r.Files != 0 {
			t.Errorf("a clean rerun copied %d files", r.Files)
		}
	})
}

// Three rounds of 40 new NEF and XMP files, sidecars with the same content in one run
// and unique content in the other: every path lands with its own bytes.
func TestCopyCredit_BatchesLandEveryPath(t *testing.T) {
	const rounds, stems = 3, 40
	for _, shared := range []bool{false, true} {
		t.Run(fmt.Sprintf("shared_sidecars_%v", shared), func(t *testing.T) {
			onEachEngine(t, func(t *testing.T) {
				x := newCreditFix(t)
				want := map[string]string{}
				for r := 1; r <= rounds; r++ {
					for i := 1; i <= stems; i++ {
						stem := fmt.Sprintf("Shoot_%02d/IMG_%04d", r, i)
						raw, xmp := "photo "+stem, "sidecar "+stem
						if shared {
							xmp = "same sidecar"
						}
						writeFile(t, x.src, stem+".NEF", raw)
						writeFile(t, x.src, stem+".XMP", xmp)
						want[stem+".NEF"], want[stem+".XMP"] = raw, xmp
					}
					scanInto(t, x.app, x.coll, x.src)
					x.run(t, BaseVolume)
				}
				missing, wrong := 0, 0
				for rel, body := range want {
					switch got := x.onDrive(t, rel); {
					case got == body:
					case len(got) > 0 && got[0] == '<':
						missing++
					default:
						wrong++
					}
				}
				if missing+wrong != 0 {
					t.Errorf("of %d paths, %d never landed and %d hold other bytes", len(want), missing, wrong)
				}
				if r := x.run(t, BaseVolume); r.Files != 0 {
					t.Errorf("a clean rerun copied %d files", r.Files)
				}
				if n := x.preview(t, BaseVolume) + x.preview(t, BaseProtection); n != 0 {
					t.Errorf("previews offer %d files after the last round", n)
				}
			})
		})
	}
}

// The volume base on a volume of packages: a file whose ID and hash a package there
// holds is skipped; another file with the same bytes is not, but an adopted listing
// (no catalog file) skips only a file of its archive at its path with its bytes: the
// same bytes at another path, or a listing of another archive, do not.
func TestCopyCredit_VolumeBaseOnPackages(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app := newSetupApp(t)
		st := app.Store
		coll := st.AddCollectionKind("Work", ArchiveSourced)
		src := t.TempDir()
		writeFile(t, src, "held.txt", "held bytes")
		writeFile(t, src, "twin.txt", "held bytes")
		writeFile(t, src, "adopted.txt", "adopted bytes")
		writeFile(t, src, "other.txt", "other bytes")
		writeFile(t, src, "moved.txt", "adopted bytes") // the adopted bytes, at another path
		writeFile(t, src, "cross.txt", "cross bytes")   // listed at its path, but in another archive
		scanInto(t, app, coll.ID, src)
		vol := st.AddVolume(Volume{Label: "TAPE-01", Kind: "TAPE"})
		ids := map[string]*File{}
		for _, f := range testFiles(t, st.FilesOf(coll.ID)) {
			ids[f.RelPath] = f
		}
		refs := []ChunkFileRef{
			{FileID: ids["held.txt"].ID, RelPath: "held.txt", SizeBytes: ids["held.txt"].SizeBytes, Hash: ids["held.txt"].Hash},
			{FileID: 0, RelPath: "adopted.txt", SizeBytes: ids["adopted.txt"].SizeBytes, Hash: ids["adopted.txt"].Hash},
		}
		pkg := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "P1", Status: "WRITTEN", MediaKind: "TAPE", Files: refs})
		st.RecordCopy(pkg, vol.ID, "/p1", true)
		// An adopted listing of another archive, at the path and with the bytes of cross.txt.
		elsewhere := st.AddCollectionKind("Elsewhere", ArchiveSourced)
		pkg2 := st.AddChunk(Chunk{CollectionID: elsewhere.ID, Name: "P2", Status: "WRITTEN", MediaKind: "TAPE",
			Files: []ChunkFileRef{{FileID: 0, RelPath: "cross.txt", SizeBytes: ids["cross.txt"].SizeBytes, Hash: ids["cross.txt"].Hash}}})
		st.RecordCopy(pkg2, vol.ID, "/p2", true)

		d, err := app.BackupDeltaPreview(coll.ID, nil, vol.ID, BaseVolume, ModePackage, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if d.Files != 4 {
			t.Errorf("volume preview offers %d files, want twin, other, moved and cross", d.Files)
		}
		files, err := app.incrementalDelta(coll.ID, nil, vol.ID, BaseVolume, "")
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, f := range files {
			got[f.RelPath] = true
		}
		if !got["twin.txt"] || !got["other.txt"] || !got["moved.txt"] || !got["cross.txt"] || got["held.txt"] || got["adopted.txt"] {
			t.Errorf("offered %v", got)
		}
	})
}

// A listing that records no hash names no version: it keeps counting for its file, as
// it did before listings were compared by hash.
func TestCopyCredit_ListingWithoutAHashStillCounts(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app := newSetupApp(t)
		st := app.Store
		coll := st.AddCollectionKind("Work", ArchiveSourced)
		if err := st.SetAssignment(coll.ID, "", "single-copy"); err != nil {
			t.Fatal(err)
		}
		src := t.TempDir()
		writeFile(t, src, "a.txt", "alpha")
		writeFile(t, src, "b.txt", "bravo")
		scanInto(t, app, coll.ID, src)
		vol := st.AddVolume(Volume{Label: "DRIVE-A", Kind: "HDD"})
		var a, b *File
		for _, f := range testFiles(t, st.FilesOf(coll.ID)) {
			if f.RelPath == "a.txt" {
				a = f
			} else {
				b = f
			}
		}
		pkg := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "P1", Status: "WRITTEN", MediaKind: "HDD",
			Files: []ChunkFileRef{{FileID: a.ID, RelPath: "a.txt", SizeBytes: a.SizeBytes}, // no hash
				{FileID: b.ID, RelPath: "b.txt", SizeBytes: b.SizeBytes, Hash: sha256Of("not bravo")}}})
		st.RecordCopy(pkg, vol.ID, "/p1", true)
		got := noErr[map[int]string](t)(st.FileStatuses(coll.ID))
		if got[a.ID] != StatusComplete {
			t.Errorf("a listing with no hash stopped counting: %s", got[a.ID])
		}
		if got[b.ID] == StatusComplete {
			t.Errorf("a listing of other bytes counts for b.txt")
		}
	})
}

// A renamed file is a new catalog file with the same bytes. It keeps the credit of
// the copy that holds its bytes under the old name; the protection base does not
// offer it. The volume base still copies it to its new path, so the drive has it
// there too.
func TestCopyCredit_RenamedFileKeepsItsCopies(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		x := newCreditFix(t)
		writeFile(t, x.src, "old.nef", "raw bytes")
		scanInto(t, x.app, x.coll, x.src)
		x.run(t, BaseVolume)
		if err := os.Rename(filepath.Join(x.src, "old.nef"), filepath.Join(x.src, "new.nef")); err != nil {
			t.Fatal(err)
		}
		scanInto(t, x.app, x.coll, x.src)
		if got := x.status(t, "new.nef"); got != StatusComplete {
			t.Errorf("the renamed file shows %s", got)
		}
		hits, err := x.app.Store.Search(SearchQuery{Text: "new.nef", CollectionID: x.coll})
		if err != nil || len(hits) != 1 || hits[0]["protection_status"] != StatusComplete {
			t.Errorf("search shows %v (%v)", hits, err)
		}
		prot := noErr[ProtectionResult](t)(x.app.Store.Protection(x.coll))
		if prot.Summary[StatusComplete] != prot.TotalFiles {
			t.Errorf("the protection tree shows %v", prot.Summary)
		}
		if n := x.preview(t, BaseProtection); n != 0 {
			t.Errorf("protection preview offers %d files, want 0", n)
		}
		if n := x.preview(t, BaseVolume); n != 1 {
			t.Errorf("volume preview offers %d files, want the new path", n)
		}
		if r := x.run(t, BaseVolume); r.Files != 1 || x.onDrive(t, "new.nef") != "raw bytes" {
			t.Errorf("copied %d files; new path holds %q", r.Files, x.onDrive(t, "new.nef"))
		}
	})
}

// Two files with the same bytes and one copy of them: both count, because the bytes
// can be restored for each. This is intended.
func TestCopyCredit_FilesWithEqualBytesEachCount(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app := newSetupApp(t)
		st := app.Store
		coll := st.AddCollectionKind("Work", ArchiveSourced)
		if err := st.SetAssignment(coll.ID, "", "single-copy"); err != nil {
			t.Fatal(err)
		}
		src := t.TempDir()
		writeFile(t, src, "one.txt", "same bytes")
		writeFile(t, src, "two.txt", "same bytes")
		writeFile(t, src, "other.txt", "different")
		scanInto(t, app, coll.ID, src)
		vol := st.AddVolume(Volume{Label: "DRIVE-A", Kind: "HDD"})
		by := map[string]*File{}
		for _, f := range testFiles(t, st.FilesOf(coll.ID)) {
			by[f.RelPath] = f
		}
		one := by["one.txt"]
		pkg := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "P1", Status: "WRITTEN", MediaKind: "HDD",
			Files: []ChunkFileRef{{FileID: one.ID, RelPath: "one.txt", SizeBytes: one.SizeBytes, Hash: one.Hash}}})
		st.RecordCopy(pkg, vol.ID, "/p1", true)
		got := noErr[map[int]string](t)(st.FileStatuses(coll.ID))
		if got[by["one.txt"].ID] != StatusComplete || got[by["two.txt"].ID] != StatusComplete {
			t.Errorf("files with the bytes of the copy show %s and %s", got[by["one.txt"].ID], got[by["two.txt"].ID])
		}
		if got[by["other.txt"].ID] == StatusComplete {
			t.Error("a file with other bytes counts")
		}
		// Not across archives.
		other := st.AddCollectionKind("Other", ArchiveSourced)
		if err := st.SetAssignment(other.ID, "", "single-copy"); err != nil {
			t.Fatal(err)
		}
		src2 := t.TempDir()
		writeFile(t, src2, "one.txt", "same bytes")
		scanInto(t, app, other.ID, src2)
		if st2 := noErr[map[int]string](t)(st.FileStatuses(other.ID)); len(st2) != 1 {
			t.Fatal("fixture")
		} else {
			for id, s := range st2 {
				if s == StatusComplete {
					t.Errorf("file %d of another archive counts", id)
				}
			}
		}
	})
}

// A listing with an empty hash names no bytes: it counts for its own file only, and
// never for another file by content, on either engine.
func TestCopyCredit_EmptyHashListingCreditsOnlyItsOwnFile(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app := newSetupApp(t)
		st := app.Store
		coll := st.AddCollectionKind("Work", ArchiveSourced)
		if err := st.SetAssignment(coll.ID, "", "single-copy"); err != nil {
			t.Fatal(err)
		}
		src := t.TempDir()
		writeFile(t, src, "a.txt", "alpha")
		writeFile(t, src, "b.txt", "bravo")
		scanInto(t, app, coll.ID, src)
		vol := st.AddVolume(Volume{Label: "DRIVE-A", Kind: "HDD"})
		by := map[string]*File{}
		for _, f := range testFiles(t, st.FilesOf(coll.ID)) {
			by[f.RelPath] = f
		}
		// The listing names a.txt and records no hash; b.txt has bytes of its own.
		pkg := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "P1", Status: "WRITTEN", MediaKind: "HDD",
			Files: []ChunkFileRef{{FileID: by["a.txt"].ID, RelPath: "a.txt", SizeBytes: by["a.txt"].SizeBytes}}})
		st.RecordCopy(pkg, vol.ID, "/p1", true)
		app = reopened(t, app, func() {})
		got := noErr[map[int]string](t)(app.Store.FileStatuses(coll.ID))
		if got[by["a.txt"].ID] != StatusComplete {
			t.Errorf("its own file shows %s", got[by["a.txt"].ID])
		}
		if got[by["b.txt"].ID] == StatusComplete {
			t.Error("a listing with no hash credited another file")
		}
	})
}

// A listing that records a hash and no size names its own file by that hash, and
// nothing else: another file with the same bytes does not count by it.
func TestCopyCredit_ListingWithAHashAndNoSize(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app := newSetupApp(t)
		st := app.Store
		coll := st.AddCollectionKind("Work", ArchiveSourced)
		if err := st.SetAssignment(coll.ID, "", "single-copy"); err != nil {
			t.Fatal(err)
		}
		src := t.TempDir()
		writeFile(t, src, "a.txt", "same bytes")
		writeFile(t, src, "twin.txt", "same bytes")
		writeFile(t, src, "b.txt", "other bytes")
		scanInto(t, app, coll.ID, src)
		vol := st.AddVolume(Volume{Label: "DRIVE-A", Kind: "HDD"})
		by := map[string]*File{}
		for _, f := range testFiles(t, st.FilesOf(coll.ID)) {
			by[f.RelPath] = f
		}
		pkg := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "P1", Status: "WRITTEN", MediaKind: "HDD",
			Files: []ChunkFileRef{{FileID: by["a.txt"].ID, RelPath: "a.txt", Hash: by["a.txt"].Hash},
				{FileID: by["b.txt"].ID, RelPath: "b.txt", Hash: sha256Of("not b")}}})
		st.RecordCopy(pkg, vol.ID, "/p1", true)
		app = reopened(t, app, func() {})
		got := noErr[map[int]string](t)(app.Store.FileStatuses(coll.ID))
		if got[by["a.txt"].ID] != StatusComplete {
			t.Errorf("its own file shows %s", got[by["a.txt"].ID])
		}
		if got[by["twin.txt"].ID] == StatusComplete {
			t.Error("a listing with no size credited another file by content")
		}
		if got[by["b.txt"].ID] == StatusComplete {
			t.Error("a listing of other bytes counted by its file ID")
		}
	})
}

// Files with no hash yet, and a listing of one of them with no hash: it credits that
// file and not the other.
func TestCopyCredit_UnhashedListingCreditsOnlyItsFile(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app := newSetupApp(t)
		st := app.Store
		coll := st.AddCollectionKind("Work", ArchiveSourced)
		if err := st.SetAssignment(coll.ID, "", "single-copy"); err != nil {
			t.Fatal(err)
		}
		fo := st.AddFolder(coll.ID, "/srv/a")
		a := st.UpsertFile(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: "a.nef", SizeBytes: 5})
		b := st.UpsertFile(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: "b.nef", SizeBytes: 5})
		vol := st.AddVolume(Volume{Label: "DRIVE-A", Kind: "HDD"})
		pkg := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "P1", Status: "WRITTEN", MediaKind: "HDD",
			Files: []ChunkFileRef{{FileID: a.ID, RelPath: "a.nef", SizeBytes: 5}}})
		st.RecordCopy(pkg, vol.ID, "/p1", true)
		app = reopened(t, app, func() {})
		got := noErr[map[int]string](t)(app.Store.FileStatuses(coll.ID))
		if got[a.ID] != StatusComplete {
			t.Errorf("its own file shows %s", got[a.ID])
		}
		if got[b.ID] == StatusComplete {
			t.Error("an unhashed listing of a.nef credited b.nef")
		}
	})
}

// Protection is never shown for a copy that restore cannot reach: a renamed file,
// and a file with the same bytes as a packaged one, are found in the package under
// the other name, listed there, shown in Search, and restored with their bytes.
func TestCopyCredit_CreditedCopiesCanBeRestored(t *testing.T) {
	tools := nativeTools(t)
	for _, name := range []string{"renamed", "twin"} {
		t.Run(name, func(t *testing.T) {
			onEachEngine(t, func(t *testing.T) {
				app, _ := newTestApp(t, tools)
				st := app.Store
				coll := st.AddCollectionKind("Work", ArchiveSourced)
				if err := st.SetAssignment(coll.ID, "", "single-copy"); err != nil {
					t.Fatal(err)
				}
				vol := st.AddVolume(Volume{Label: "DRIVE-A", Kind: "HDD"})
				src, medium := t.TempDir(), t.TempDir()
				writeFile(t, src, "first.txt", "the quick brown fox\n")
				scanInto(t, app, coll.ID, src)
				plan := noErr[*PlanResult](t)(app.Plan(coll.ID, "CUSTOM", 1, 5, false, ""))
				if len(plan.Chunks) != 1 {
					t.Fatalf("planned %d packages", len(plan.Chunks))
				}
				id := plan.Chunks[0].ID
				if err := app.BuildChunk(id, noProg); err != nil {
					t.Fatal(err)
				}
				if _, err := app.WriteChunk(id, medium, 0.02, 1, 0, vol.ID, noProg); err != nil {
					t.Fatal(err)
				}
				noErr[map[string]any](t)(app.VerifyCampaign(medium, VerifyB, noProg))
				if name == "renamed" {
					if err := os.Rename(filepath.Join(src, "first.txt"), filepath.Join(src, "second.txt")); err != nil {
						t.Fatal(err)
					}
				} else {
					writeFile(t, src, "second.txt", "the quick brown fox\n")
				}
				scanInto(t, app, coll.ID, src)
				var f *File
				for _, x := range testFiles(t, st.FilesOf(coll.ID)) {
					if x.RelPath == "second.txt" {
						f = x
					}
				}
				if f == nil {
					t.Fatal("no second.txt")
				}
				if got := noErr[map[int]string](t)(st.FileStatuses(coll.ID))[f.ID]; got != StatusComplete {
					t.Fatalf("second.txt shows %s", got)
				}
				vs := noErr[[]FileVersionView](t)(st.FileVersions(f.ID))
				cur := vs[len(vs)-1]
				if len(cur.Packages) != 1 || cur.Packages[0].ChunkID != id || cur.Packages[0].Member != "first.txt" {
					t.Fatalf("the current version is located at %+v", cur.Packages)
				}
				hits, err := st.Search(SearchQuery{Text: "second.txt", CollectionID: coll.ID})
				if err != nil || len(hits) != 1 || hits[0]["chunk"] != cur.Packages[0].Chunk {
					t.Errorf("search shows the package as %v (%v)", hits, err)
				}
				out := t.TempDir()
				res, err := app.RestoreFileVersion(f.ID, VersionSelector{}, medium, out, noProg)
				if err != nil {
					t.Fatalf("restore: %v", err)
				}
				b, rerr := os.ReadFile(filepath.Join(out, "first.txt"))
				if rerr != nil || string(b) != "the quick brown fox\n" || res["hash_verified"] != true {
					t.Errorf("restored %q (%v); verified=%v", b, rerr, res["hash_verified"])
				}
			})
		})
	}
}

// The folder tree's "failed" mark is for the version whose copy failed a check, like a
// verified copy: an edited file is not marked by the failed copy of its old version.
func TestCopyCredit_FailedMarkFollowsTheVersion(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app := newSetupApp(t)
		st := app.Store
		coll := st.AddCollectionKind("Work", ArchiveSourced)
		src := t.TempDir()
		writeFile(t, src, "a.txt", "old bytes")
		writeFile(t, src, "b.txt", "bravo")
		scanInto(t, app, coll.ID, src)
		vol := st.AddVolume(Volume{Label: "DRIVE-A", Kind: "HDD"})
		by := map[string]*File{}
		for _, f := range testFiles(t, st.FilesOf(coll.ID)) {
			by[f.RelPath] = f
		}
		bad := false
		pkg := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "P1", Status: "WRITTEN", MediaKind: "HDD",
			Files: []ChunkFileRef{
				{FileID: by["a.txt"].ID, RelPath: "a.txt", SizeBytes: by["a.txt"].SizeBytes, Hash: by["a.txt"].Hash},
				{FileID: by["b.txt"].ID, RelPath: "b.txt", SizeBytes: by["b.txt"].SizeBytes, Hash: by["b.txt"].Hash}},
			Copies: []Copy{{VolumeID: vol.ID, Path: "/p1", VerifyOK: &bad}}})
		_ = pkg
		writeFile(t, src, "a.txt", "new bytes") // edited after the failed check
		scanInto(t, app, coll.ID, src)
		_, res, _, err := st.levelAggregate(coll.ID, "", "validation")
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusBytes["FAILED"] != by["b.txt"].SizeBytes {
			t.Errorf("failed bytes %d, want only b.txt's %d (%v)", res.StatusBytes["FAILED"], by["b.txt"].SizeBytes, res.StatusBytes)
		}
	})
}

// The folder tree keeps what it learned from the packages' listings until the catalog
// changes, and never credits a copy after a change that takes the credit away: a copy
// that fails a check, a file edited, a package removed.
func TestCopyCredit_TreeCreditIsNotStale(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app := newSetupApp(t)
		st := app.Store
		coll := st.AddCollectionKind("Work", ArchiveSourced)
		if err := st.SetAssignment(coll.ID, "", "single-copy"); err != nil {
			t.Fatal(err)
		}
		src := t.TempDir()
		writeFile(t, src, "a.txt", "alpha")
		writeFile(t, src, "b.txt", "bravo")
		scanInto(t, app, coll.ID, src)
		vol := st.AddVolume(Volume{Label: "DRIVE-A", Kind: "HDD"})
		by := map[string]*File{}
		for _, f := range testFiles(t, st.FilesOf(coll.ID)) {
			by[f.RelPath] = f
		}
		refs := []ChunkFileRef{}
		for _, f := range by {
			refs = append(refs, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
		}
		pkg := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "P1", Status: "WRITTEN", MediaKind: "HDD", Files: refs})
		st.RecordCopy(pkg, vol.ID, "/p1", true)
		complete := func() int64 {
			t.Helper()
			_, res, _, err := st.levelAggregate(coll.ID, "", "protection")
			if err != nil {
				t.Fatal(err)
			}
			return res.StatusBytes[StatusComplete]
		}
		both := by["a.txt"].SizeBytes + by["b.txt"].SizeBytes
		if got := complete(); got != both {
			t.Fatalf("complete bytes %d, want %d", got, both)
		}
		builds := st.creditBuilds
		if got := complete(); got != both || st.creditBuilds != builds { // from what was kept
			t.Fatalf("complete bytes %d the second time (index built %d more times), want %d and none", got, st.creditBuilds-builds, both)
		}
		// An edit: the tree reads the file as it is now.
		writeFile(t, src, "a.txt", "alpha, edited")
		scanInto(t, app, coll.ID, src)
		if got := complete(); got != by["b.txt"].SizeBytes {
			t.Errorf("after an edit: complete bytes %d, want b.txt's %d", got, by["b.txt"].SizeBytes)
		}
		// A copy that fails a check no longer credits anything.
		bad := false
		c := st.Chunk(pkg.ID)
		c.Copies[0].VerifyOK = &bad
		if err := st.UpdateChunkErr(c); err != nil {
			t.Fatal(err)
		}
		if got := complete(); got != 0 {
			t.Errorf("after a failed check: complete bytes %d, want 0", got)
		}
		if st.creditBuilds <= builds {
			t.Error("the index was not built again after the catalog changed")
		}
	})
}

// A renamed file whose copies are a mirror and a package restores from the package,
// even when the mirror comes first in the catalog.
func TestCopyCredit_RestorePrefersAPackageToAMirror(t *testing.T) {
	tools := nativeTools(t)
	onEachEngine(t, func(t *testing.T) {
		app, _ := newTestApp(t, tools)
		st := app.Store
		coll := st.AddCollectionKind("Work", ArchiveSourced) // no profile, so the mirror does not stop the plan
		drive := st.AddVolume(Volume{Label: "MIRROR-DRIVE", Kind: "HDD"})
		disk := st.AddVolume(Volume{Label: "PACKAGE-DRIVE", Kind: "HDD"})
		src, medium := t.TempDir(), t.TempDir()
		mirror := createdForTest(t, app, filepath.Join(t.TempDir(), "mirror"))
		writeFile(t, src, "first.txt", "the quick brown fox\n")
		scanInto(t, app, coll.ID, src)
		if _, err := app.BackupChanges(coll.ID, nil, drive.ID, BaseVolume, ModeMirror, mirror, 0, "", noProg); err != nil {
			t.Fatal(err)
		}
		// The package is made after the mirror, so the mirror is first in the catalog.
		first := testFiles(t, st.FilesOf(coll.ID))[0]
		pkgRec := st.AddChunk(Chunk{CollectionID: coll.ID, Name: "PKG-1", Status: "PLANNED", MediaKind: "CUSTOM",
			TargetBytes: 1 << 30, DataBytes: first.SizeBytes, FileCount: 1, SrcRoot: src, HashAlg: "SHA256", Par2: 5,
			Files: []ChunkFileRef{{FileID: first.ID, RelPath: first.RelPath, SizeBytes: first.SizeBytes, Hash: first.Hash}}})
		id := pkgRec.ID
		if err := app.BuildChunk(id, noProg); err != nil {
			t.Fatal(err)
		}
		if _, err := app.WriteChunk(id, medium, 0.02, 1, 0, disk.ID, noProg); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(src, "first.txt"), filepath.Join(src, "second.txt")); err != nil {
			t.Fatal(err)
		}
		scanInto(t, app, coll.ID, src)
		var f *File
		for _, x := range testFiles(t, st.FilesOf(coll.ID)) {
			if x.RelPath == "second.txt" {
				f = x
			}
		}
		vs := noErr[[]FileVersionView](t)(st.FileVersions(f.ID))
		pk := vs[len(vs)-1].Packages
		if len(pk) != 2 || !pk[0].Mirror || pk[1].Mirror {
			t.Fatalf("the version is located at %+v, want the mirror then the package", pk)
		}
		out := t.TempDir()
		res, err := app.RestoreFileVersion(f.ID, VersionSelector{}, medium, out, noProg)
		if err != nil {
			t.Fatalf("restore: %v", err)
		}
		b, rerr := os.ReadFile(filepath.Join(out, "first.txt"))
		if rerr != nil || string(b) != "the quick brown fox\n" || res["from_package"] != pk[1].Chunk {
			t.Errorf("restored %q (%v) from %v, want the package %s", b, rerr, res["from_package"], pk[1].Chunk)
		}
	})
}

// Two files share a path, then one is renamed and the catalog still holds its old
// name. The renamed file is copied; the old name, whose bytes the drive now holds, is
// not one of the clash, so the other file is copied too, and nothing is warned of.
func TestCopyCredit_RenamedClashingFileDoesNotBlockTheOther(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		x := newCreditFix(t)
		a, b := filepath.Join(t.TempDir(), "Photos"), filepath.Join(t.TempDir(), "photos")
		writeFile(t, a, "x.jpg", "FIRST")
		writeFile(t, b, "x.jpg", "SECOND")
		scanInto(t, x.app, x.coll, a)
		scanInto(t, x.app, x.coll, b)
		first, err := x.app.BackupChanges(x.coll, nil, x.vol, BaseVolume, ModeMirror, x.dest, 0, "", noProg)
		if err != nil || first.Files != 0 || len(first.Collisions) != 2 {
			t.Fatalf("the clash: %+v (%v)", first, err)
		}
		if err := os.Rename(filepath.Join(b, "x.jpg"), filepath.Join(b, "y.jpg")); err != nil {
			t.Fatal(err)
		}
		scanInto(t, x.app, x.coll, b)
		// The old name stays in the catalog, so the runs go on: the second copies the
		// file the clash held back, and the third and fourth have nothing to say.
		for run := 1; run <= 4; run++ {
			res, err := x.app.BackupChanges(x.coll, nil, x.vol, BaseVolume, ModeMirror, x.dest, 0, "", noProg)
			if err != nil {
				t.Fatal(err)
			}
			if run >= 2 && (len(res.Collisions) != 0 || res.Failed != 0 || strings.Contains(res.Message, "Warning")) {
				t.Errorf("run %d after the rename: %q (%+v)", run, res.Message, res)
			}
		}
		// Not intended: folder names label the paths only while a run holds files of both
		// folders, so the file may land under its folder's name or at the top. That drift of
		// a mirror of two or more folders is the existing known issue "Checking a mirror of
		// two or more folders" (docs/KNOWN_ISSUES.md), and is not changed here.
		if got := x.onDrive(t, "Photos/x.jpg"); got != "FIRST" && x.onDrive(t, "x.jpg") != "FIRST" {
			t.Errorf("the first file is not on the drive: Photos/x.jpg holds %q, x.jpg holds %q", got, x.onDrive(t, "x.jpg"))
		}
		if got := x.onDrive(t, "photos/y.jpg"); got != "SECOND" {
			t.Errorf("photos/y.jpg holds %q", got)
		}
	})
}

// A file renamed before its first backup: its old name stays in the catalog with no
// file behind it. The new name lands, and after the first run the old name, whose
// bytes the drive holds, is neither offered nor warned of, run after run.
func TestCopyCredit_RenamedBeforeItsFirstBackupGoesQuiet(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		x := newCreditFix(t)
		writeFile(t, x.src, "old.nef", "raw bytes")
		scanInto(t, x.app, x.coll, x.src)
		if err := os.Rename(filepath.Join(x.src, "old.nef"), filepath.Join(x.src, "new.nef")); err != nil {
			t.Fatal(err)
		}
		scanInto(t, x.app, x.coll, x.src)
		for run := 1; run <= 4; run++ {
			res := x.runAllowingFailures(t, BaseVolume)
			if run >= 2 && (res.Failed != 0 || len(res.Collisions) != 0 || strings.Contains(res.Message, "Warning")) {
				t.Errorf("run %d: %q", run, res.Message)
			}
			if got := x.onDrive(t, "new.nef"); got != "raw bytes" {
				t.Errorf("run %d: new.nef holds %q", run, got)
			}
		}
		if n := x.preview(t, BaseVolume); n != 0 {
			t.Errorf("the volume preview offers %d files", n)
		}
	})
}

// A file still at its source is copied to its own path, whatever else the drive holds
// of the same bytes.
func TestCopyCredit_LiveFileWithBytesElsewhereIsStillCopied(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		x := newCreditFix(t)
		writeFile(t, x.src, "a.xmp", "same bytes")
		scanInto(t, x.app, x.coll, x.src)
		x.run(t, BaseVolume)
		writeFile(t, x.src, "b.xmp", "same bytes")
		scanInto(t, x.app, x.coll, x.src)
		if n := x.preview(t, BaseVolume); n != 1 {
			t.Errorf("the volume preview offers %d files, want b.xmp", n)
		}
		if r := x.run(t, BaseVolume); r.Files != 1 || x.onDrive(t, "b.xmp") != "same bytes" {
			t.Errorf("copied %d files; b.xmp holds %q", r.Files, x.onDrive(t, "b.xmp"))
		}
	})
}

// With the source unplugged (its folder gone), or mounted but empty, a file whose
// bytes the drive holds under another path is not read as "gone": it stays in the
// delta, and the run does not say the drive is current.
func TestCopyCredit_OfflineSourceIsNotReadAsGone(t *testing.T) {
	for _, what := range []string{"folder", "empty folder"} {
		t.Run(what, func(t *testing.T) {
			onEachEngine(t, func(t *testing.T) {
				x := newCreditFix(t)
				writeFile(t, x.src, "a.xmp", "same bytes")
				scanInto(t, x.app, x.coll, x.src)
				x.run(t, BaseVolume)
				writeFile(t, x.src, "b.xmp", "same bytes") // a twin: its bytes are on the drive
				scanInto(t, x.app, x.coll, x.src)
				away := x.src + "-away"
				if err := os.Rename(x.src, away); err != nil {
					t.Fatal(err)
				}
				if what == "empty folder" {
					if err := os.Mkdir(x.src, 0o755); err != nil { // the mount folder, nothing mounted
						t.Fatal(err)
					}
					defer os.Remove(x.src)
				}
				defer func() {
					os.Remove(x.src)
					os.Rename(away, x.src)
				}()
				if n := x.preview(t, BaseVolume); n != 1 {
					t.Errorf("the volume preview offers %d files, want the twin", n)
				}
				res := x.runAllowingFailures(t, BaseVolume)
				if strings.Contains(res.Message, "Already current") {
					t.Errorf("the run says %q", res.Message)
				}
			})
		})
	}
}

// A subfolder renamed or deleted: its records stay in the catalog with no file behind
// them. The new paths land, and the old ones are not offered or warned of, run after run.
func TestCopyCredit_RenamedOrDeletedSubfolderGoesQuiet(t *testing.T) {
	quiet := func(t *testing.T, x *creditFix, runs int) {
		t.Helper()
		for i := 0; i < runs; i++ {
			res := x.runAllowingFailures(t, BaseVolume)
			if res.Failed != 0 || len(res.Collisions) != 0 || strings.Contains(res.Message, "Warning") {
				t.Errorf("quiet run %d: %q", i+1, res.Message)
			}
		}
		if n := x.preview(t, BaseVolume) + x.preview(t, BaseProtection); n != 0 {
			t.Errorf("previews offer %d files", n)
		}
	}
	for _, backedUp := range []bool{true, false} {
		t.Run(fmt.Sprintf("renamed_after_backup_%v", backedUp), func(t *testing.T) {
			onEachEngine(t, func(t *testing.T) {
				x := newCreditFix(t)
				writeFile(t, x.src, "Shoot_01/a.nef", "alpha")
				writeFile(t, x.src, "Shoot_01/b.nef", "bravo")
				scanInto(t, x.app, x.coll, x.src)
				if backedUp {
					x.run(t, BaseVolume)
				}
				if err := os.Rename(filepath.Join(x.src, "Shoot_01"), filepath.Join(x.src, "Shoot_01_Smith")); err != nil {
					t.Fatal(err)
				}
				scanInto(t, x.app, x.coll, x.src)
				x.runAllowingFailures(t, BaseVolume) // the first run may still say the old names are missing
				for _, rel := range []string{"Shoot_01_Smith/a.nef", "Shoot_01_Smith/b.nef"} {
					if got := x.onDrive(t, rel); got == "" || got[0] == '<' {
						t.Errorf("%s did not land: %q", rel, got)
					}
				}
				quiet(t, x, 3)
			})
		})
	}
	t.Run("deleted", func(t *testing.T) {
		onEachEngine(t, func(t *testing.T) {
			x := newCreditFix(t)
			writeFile(t, x.src, "keep/a.xmp", "same bytes")
			scanInto(t, x.app, x.coll, x.src)
			x.run(t, BaseVolume)
			writeFile(t, x.src, "sub/deep/t1.xmp", "same bytes") // twins of a backed-up file
			writeFile(t, x.src, "sub/t2.xmp", "same bytes")
			scanInto(t, x.app, x.coll, x.src)
			if err := os.RemoveAll(filepath.Join(x.src, "sub")); err != nil {
				t.Fatal(err)
			}
			quiet(t, x, 2)
		})
	})
}

// The same name stored in two forms (a catalog name with a composed letter, a disk name
// with a letter and its accent apart) is the same file, and is not read as gone, in a
// folder read once.
func TestCopyCredit_NamesInTwoUnicodeFormsAreOneFile(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		x := newCreditFix(t)
		writeFile(t, x.src, "keep/a.xmp", "same bytes")
		scanInto(t, x.app, x.coll, x.src)
		x.run(t, BaseVolume)
		const n = 40
		for i := 0; i < n; i++ {
			writeFile(t, x.src, fmt.Sprintf("sub/Caf\u00e9%02d.xmp", i), "same bytes") // composed
		}
		scanInto(t, x.app, x.coll, x.src)
		for i := 0; i < n; i++ {
			from := filepath.Join(x.src, "sub", fmt.Sprintf("Caf\u00e9%02d.xmp", i))
			to := filepath.Join(x.src, "sub", fmt.Sprintf("Cafe\u0301%02d.xmp", i)) // letter and accent apart
			if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
		}
		if got := x.preview(t, BaseVolume); got != n {
			t.Errorf("the volume preview offers %d files, want the %d still at the source", got, n)
		}
	})
}

// In a folder with many candidates the folder is read once; the live files are still
// offered and only those that have gone are skipped.
func TestCopyCredit_GoneFilesInABigFolderAreToldFromLiveOnes(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		x := newCreditFix(t)
		writeFile(t, x.src, "sub/a.xmp", "same bytes")
		scanInto(t, x.app, x.coll, x.src)
		x.run(t, BaseVolume)
		for i := 0; i < 80; i++ {
			writeFile(t, x.src, fmt.Sprintf("sub/Twin%02d.xmp", i), "same bytes") // bytes the drive holds
		}
		scanInto(t, x.app, x.coll, x.src)
		for i := 1; i < 80; i += 2 {
			if err := os.Remove(filepath.Join(x.src, "sub", fmt.Sprintf("Twin%02d.xmp", i))); err != nil {
				t.Fatal(err)
			}
		}
		if n := x.preview(t, BaseVolume); n != 40 {
			t.Errorf("the volume preview offers %d files, want the 40 still at the source", n)
		}
	})
}
