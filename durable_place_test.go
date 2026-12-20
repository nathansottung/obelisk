//go:build !guionly

package main

// durable_place_test.go — credit follows the place on the drive: a mirror that
// replaces a file recorded there for another source folder, or for another archive,
// takes that file's credit too, however the run ends. The flushPublishedName seam is
// used, so these do not run in parallel.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDurableMirror_OtherRecordsFileReplaced(t *testing.T) {
	for _, tc := range []struct {
		name, over string
		archive    bool // the new files are another archive's, not another folder's
		damaged    bool // the recorded file was changed on the drive before the run
	}{
		{"another folder", "a.txt", false, false},
		{"another archive", "a.txt", true, false},
		{"another folder, other letter case", "A.TXT", false, false},
		{"another archive, other letter case", "A.TXT", true, false},
		{"another archive, damaged file", "a.txt", true, true},
	} {
		for _, end := range []string{"killed", "unconfirmed", "completed"} {
			t.Run(tc.name+", "+end, func(t *testing.T) {
				onEachEngine(t, func(t *testing.T) {
					app, one, _, vol := mirrorSetup(t, "Place", map[string]string{"a.txt": "from one\n", "b.txt": "b\n", "same.txt": "same\n"})
					first := app.Store.FoldersOf(one)[0].ID
					dest := t.TempDir()
					if _, err := app.MirrorToVolume(one, []int{first}, dest, vol.ID, 0, "", noProgMirror); err != nil {
						t.Fatal(err)
					}
					if _, err := os.Stat(filepath.Join(dest, tc.over)); err != nil {
						t.Skip("this drive tells letter case apart")
					}
					if tc.damaged {
						writeTree(t, dest, map[string]string{"a.txt": "damaged!\n"})
					}
					id, src := one, t.TempDir()
					if tc.archive {
						id = app.Store.AddCollection("Two").ID
					}
					files := map[string]string{tc.over: "from two, other\n"}
					if tc.archive { // alone in its folder, an unconfirmed file leaves nothing to record
						files["same.txt"] = "same\n"
					}
					writeTree(t, src, files)
					if _, _, err := app.ScanFolder(id, src, noProgMirror); err != nil {
						t.Fatal(err)
					}
					fs := app.Store.FoldersOf(id)
					folder := fs[len(fs)-1].ID

					switch end {
					case "killed":
						t.Setenv("OBELISK_KILL_FOLDER", strconv.Itoa(folder))
						app = reopened(t, app, func() { killJobAt(t, "mirror", "flushed", app.DataDir, dest, tc.over, id, vol.ID) })
					default:
						on := end == "unconfirmed"
						failPublishOf(t, &on, func(final string) bool { return final == tc.over })
						res, err := app.MirrorToVolume(id, []int{folder}, dest, vol.ID, 0, "", noProgMirror)
						if err != nil || (res.Failed == 1) != on {
							t.Fatalf("%+v, %v", res, err)
						}
					}
					if got := mustRead(t, filepath.Join(dest, "a.txt")); got != "from two, other\n" {
						t.Fatalf("setup: a.txt was not replaced: %q", got)
					}
					// What is credited at each place is what is there.
					for _, c := range app.Store.Chunks(0) {
						for _, r := range noErr[[]ChunkFileRef](t)(app.Store.ChunkFiles(c.ID)) {
							if got := mustRead(t, filepath.Join(dest, r.RelPath)); !strings.EqualFold(sha256Hex([]byte(got)), r.Hash) {
								t.Errorf("%s credits %s, which holds %q", c.Name, r.RelPath, got)
							}
						}
					}
					if tc.archive || end != "completed" { // a full mirror rewrites its own record
						for _, rel := range []string{"b.txt", "same.txt"} {
							if !mirroredRel(t, app, one, vol.ID, rel) {
								t.Errorf("%s, which is still there, lost its credit", rel)
							}
						}
					}
					if end == "completed" && !mirroredRel(t, app, id, vol.ID, tc.over) {
						t.Error("the new file is not credited")
					}
				})
			})
		}
	}
}

// "Back up changes" replaces a file that another archive's record credits too, because
// both archives had the same one there.
func TestDurableChanges_SharedFileReplaced(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app, one, _, vol := mirrorSetup(t, "Shared", map[string]string{"a.txt": "shared\n", "b.txt": "b\n"})
		two, src, dest := app.Store.AddCollection("Two").ID, t.TempDir(), t.TempDir()
		for i, text := range []string{"shared\n", "changed, longer\n"} {
			writeTree(t, src, map[string]string{"a.txt": text})
			if _, _, err := app.ScanFolder(two, src, noProgMirror); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				for _, id := range []int{one, two} {
					if _, err := app.MirrorToVolume(id, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		res, err := app.BackupChanges(two, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
		if err != nil || res.Files != 1 {
			t.Fatalf("%+v, %v", res, err)
		}
		if mirroredRel(t, app, one, vol.ID, "a.txt") {
			t.Error("the first archive still credits the file that was replaced")
		}
		if !mirroredRel(t, app, two, vol.ID, "a.txt") || !mirroredRel(t, app, one, vol.ID, "b.txt") {
			t.Error("a file that is there is not credited")
		}
	})
}

// Two archives in two folders of one drive: replacing a file in one takes no credit
// from the same content in the other.
func TestDurableMirror_OtherFolderOnTheDriveKeepsCredit(t *testing.T) {
	app, one, _, vol := mirrorSetup(t, "Apart", map[string]string{"a.txt": "shared\n"})
	two, src := app.Store.AddCollection("Two").ID, t.TempDir()
	destOne, destTwo := t.TempDir(), t.TempDir()
	mirror := func(id int, dest string) {
		t.Helper()
		if _, err := app.MirrorToVolume(id, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
			t.Fatal(err)
		}
	}
	mirror(one, destOne)
	for _, text := range []string{"shared\n", "changed, longer\n"} {
		writeTree(t, src, map[string]string{"a.txt": text})
		if _, _, err := app.ScanFolder(two, src, noProgMirror); err != nil {
			t.Fatal(err)
		}
		mirror(two, destTwo)
	}
	if got := mustRead(t, filepath.Join(destTwo, "a.txt")); got != "changed, longer\n" {
		t.Fatalf("setup: not replaced: %q", got)
	}
	if !mirroredRel(t, app, one, vol.ID, "a.txt") {
		t.Error("the copy in the other folder lost its credit")
	}
}

// When the recorded folder cannot be asked, the names decide.
func TestDurableMirror_RecordedPlaceOutOfReach(t *testing.T) {
	dest := t.TempDir()
	writeTree(t, dest, map[string]string{"a.txt": "x", "label/b.txt": "y"})
	for _, tc := range []struct {
		base, rel, mrel, source string
		want                    bool
	}{
		{"", "A.txt", "a.txt", "a.txt", true},
		{"", "b.txt", "label/b.txt", "b.txt", true},
		{"", "c.txt", "a.txt", "a.txt", false},
		{dest, "a.txt", "a.txt", "a.txt", true},
		{dest, "a.txt", "label/b.txt", "b.txt", false},
	} {
		if got := recordedAtPlace(tc.base, tc.rel, dest, tc.mrel, tc.source); got != tc.want {
			t.Errorf("%+v: %v", tc, got)
		}
	}
}

// Killed, and then the source changed again: "Back up changes" cannot tell that the
// file there is Obelisk's own. It says what to do, and that works.
func TestDurableChanges_BlockedFileSaysWhatWorks(t *testing.T) {
	onEachEngine(t, func(t *testing.T) {
		app, id, src, vol := mirrorSetup(t, "Blocked", map[string]string{"a.txt": "v1\n"})
		dest := t.TempDir()
		change := func(text string) {
			t.Helper()
			writeTree(t, src, map[string]string{"a.txt": text})
			if _, _, err := app.ScanFolder(id, src, noProgMirror); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := app.MirrorToVolume(id, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
			t.Fatal(err)
		}
		change("v2 two\n")
		app = reopened(t, app, func() { killJobAt(t, "changes", "flushed", app.DataDir, dest, "a.txt", id, vol.ID) })
		change("v3 three\n")
		var said string
		res, err := app.BackupChanges(id, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", func(_ float64, s string) { said = s })
		if err != nil || len(res.Collisions) != 1 {
			t.Fatalf("%+v, %v", res, err)
		}
		if !strings.Contains(res.Message, "Mirror this archive to the same folder") || !strings.Contains(said, res.Message) {
			t.Errorf("the message gives no step that works: %q; the job says %q", res.Message, said)
		}
		time.Sleep(1100 * time.Millisecond) // kept versions are named by the second
		if _, err := app.MirrorToVolume(id, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
			t.Fatal(err)
		}
		if !mirroredRel(t, app, id, vol.ID, "a.txt") || mustRead(t, filepath.Join(dest, "a.txt")) != "v3 three\n" {
			t.Error("the mirror did not finish the file")
		}
	})
}
