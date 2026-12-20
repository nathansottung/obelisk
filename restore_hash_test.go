//go:build !guionly

package main

// A restore hands over only data that matches a hash the catalog holds for the package.

import (
	"archive/tar"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// swapPayload puts another package's data, with a par2 set made for it, under this
// package's names in dir.
func swapPayload(t *testing.T, dir, payload string) {
	t.Helper()
	for _, p := range filesNamed(dir, false, "", ".par2") {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	theirs := strings.Repeat("another package's data", 5000)
	if err := w.WriteHeader(&tar.Header{Name: "theirs.txt", Mode: 0o644, Size: int64(len(theirs))}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(theirs)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, payload, b.String())
	if err := runPar2Create(nativeTools(t)["par2"], "", 5, payload+".par2", payload); err != nil {
		t.Fatal(err)
	}
}

func wantRestoreRefused(t *testing.T, app *App, id int, dir string) {
	t.Helper()
	out := t.TempDir()
	_, err := app.RestoreChunk(id, dir, out, nil, noProg)
	if err == nil {
		t.Fatal("another package's data was restored as this one's")
	}
	for _, part := range []string{"does not match", "nothing was restored", "by hand", "par2", "tar", "RESTORE.txt"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("the message does not say %q: %v", part, err)
		}
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("the refused restore left %d entries in the output folder", len(entries))
	}
}

// par2 accepts data that fits the set beside it, whoever's it is; so does its repair.
func TestRestoreHash_AnotherPackagesDataIsRefused(t *testing.T) {
	for name, make_ := range map[string]func(t *testing.T, app *App) (*Chunk, string){
		"plain": func(t *testing.T, app *App) (*Chunk, string) {
			c := builtTestChunk(t, app, "WRONG-PLAIN")
			return c, c.StagedDir
		},
		"private": func(t *testing.T, app *App) (*Chunk, string) {
			c, medium, _ := copiedPackage(t, app, "WRONG-PRIVATE")
			return c, filepath.Join(medium, c.Name)
		},
	} {
		for _, damaged := range []bool{false, true} {
			t.Run(name+map[bool]string{false: " as it is", true: " after a repair"}[damaged], func(t *testing.T) {
				app, _ := newTestApp(t, nativeTools(t))
				c, dir := make_(t, app)
				payload := payloadPathIn(dir, c)
				swapPayload(t, dir, payload)
				if damaged {
					flipByte(t, payload)
				}
				wantRestoreRefused(t, app, c.ID, dir)
			})
		}
	}
	t.Run("a frozen catalog", func(t *testing.T) {
		h := newFrozenHome(t, "catalog-v8-packages")
		app := h.open(t, nativeTools(t))
		c := frozenChunk(t, app, "FROZEN-SINGLE")
		dir := filepath.Join(h.root, "medium", c.Name)
		swapPayload(t, dir, payloadPathIn(dir, c))
		wantRestoreRefused(t, app, c.ID, dir)
	})
	t.Run("a spanned set rejoined", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, pool, _ := spannedPool(t, app, "WRONG-SPAN")
		// The joined file takes the place of the tapes' segments.
		payload := filepath.Join(pool, payloadName(c))
		swapPayload(t, pool, payload)
		wantRestoreRefused(t, app, c.ID, pool)
	})
}

// adoptDamagedMedium records a medium whose data is already damaged as adoption did before
// it checked anything, so the damaged data's hash is on record. It returns the package's
// folder, and the folder of the undamaged one.
func adoptDamagedMedium(t *testing.T, app *App, name string) (*Chunk, string, string) {
	t.Helper()
	built := builtTestChunk(t, app, name)
	mount := t.TempDir()
	dir := filepath.Join(mount, name)
	copyFolderFiles(t, built.StagedDir, dir, all)
	flipByte(t, payloadPathIn(dir, built))
	h, err := hashFileHex(payloadPathIn(dir, built))
	if err != nil {
		t.Fatal(err)
	}
	coll, vol := app.Store.AddCollection("Found"), app.Store.AddVolume(Volume{Label: "FOUND-1", Kind: "HDD"})
	ok := true
	c, err := app.Store.AddChunkErr(Chunk{CollectionID: coll.ID, Name: name, Status: StatusAdoptedVerified, MediaKind: "HDD",
		EncHash: h, TarHash: built.TarHash, HashAlg: "SHA256", Adopted: true, WrittenDest: dir, VerifyOK: &ok,
		Copies: []Copy{{VolumeID: vol.ID, Path: dir, VerifyOK: &ok, PayloadHash: h, TarHash: built.TarHash}}})
	if err != nil {
		t.Fatal(err)
	}
	app.Store.AppendVerifyEvent(c, VerifyEvent{OK: true, Path: payloadPathIn(dir, built), Note: adoptedBeforeCheck})
	return c, dir, built.StagedDir
}

// The recorded hash of an adopted package may be of data that was damaged that day. Data
// its par2 set accepts or repairs is restored, and is a clean success only when a record
// made with the package has its hash.
func TestRestoreHash_AdoptedFromDamagedData(t *testing.T) {
	warnedOf := func(t *testing.T, app *App, id int, dir, out string) (warned, repaired bool) {
		t.Helper()
		res, err := app.RestoreChunk(id, dir, out, nil, noProg)
		if err != nil {
			t.Fatalf("it was refused: %v", err)
		}
		w, _ := res["warnings"].([]string)
		return strings.Contains(strings.Join(w, "\n"), "Nothing has shown this copy to be intact"), res["repaired"] == true
	}
	for _, byHand := range []bool{false, true} { // repaired by this restore, or on the drive before it
		for _, records := range []string{"both", "manifest", "RESTORE.txt", "neither"} {
			t.Run(fmt.Sprintf("repaired by hand %v, records %s", byHand, records), func(t *testing.T) {
				app, _ := newTestApp(t, nativeTools(t))
				c, dir, good := adoptDamagedMedium(t, app, "ADOPTED-DAMAGED")
				payload := payloadPathIn(dir, c)
				if byHand {
					removeNamed(t, payload)
					if err := copyFile(filepath.Join(good, payloadName(c)), payload); err != nil {
						t.Fatal(err)
					}
				}
				if records == "manifest" || records == "neither" {
					removeNamed(t, filepath.Join(dir, "RESTORE.txt"))
				}
				if records == "RESTORE.txt" || records == "neither" {
					removeNamed(t, filepath.Join(dir, c.Name+".manifest.json"))
				}
				out, want := t.TempDir(), t.TempDir()
				warned, repaired := warnedOf(t, app, c.ID, dir, out)
				if warned != (records == "neither") || repaired == byHand {
					t.Errorf("warned=%v repaired=%v", warned, repaired)
				}
				f, err := os.Open(filepath.Join(good, payloadName(c)))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := extractTarRecording(f, want, nil, nil); err != nil {
					t.Fatal(err)
				}
				if got := folderContent(t, out); len(got) == 0 || !reflect.DeepEqual(got, folderContent(t, want)) {
					t.Error("the restored files differ from the package's")
				}
			})
		}
	}
	t.Run("another package's data is never a clean success", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, dir, _ := adoptDamagedMedium(t, app, "ADOPTED-OTHER-DATA")
		for _, damaged := range []bool{false, true} {
			payload := payloadPathIn(dir, c)
			swapPayload(t, dir, payload)
			if damaged {
				flipByte(t, payload)
			}
			if warned, _ := warnedOf(t, app, c.ID, dir, t.TempDir()); !warned {
				t.Errorf("damaged=%v: restored with no warning", damaged)
			}
		}
		// With no par2 set nothing speaks for it.
		removeNamed(t, filesNamed(dir, false, "", ".par2")...)
		wantRestoreRefused(t, app, c.ID, dir)
	})
}

// Data that gpg cannot open gets the same message as any other that is not on record.
func TestRestoreHash_AdoptedPrivateWithOtherData(t *testing.T) {
	f := newAdoptFix(t, true)
	payload := f.put(frozenEncDir, nil)
	c := f.oldAdoption(payload)
	c.KeyRef = "K-977128B4"
	f.app.Store.UpdateChunk(c)
	swapPayload(t, filepath.Dir(payload), payload)
	wantRestoreRefused(t, f.app, c.ID, filepath.Dir(payload))
}

// Only a failure of gpg itself, on data nothing confirms, is called the wrong data. Any
// other error is named as it is.
func TestRestoreHash_OtherErrorsKeepTheirText(t *testing.T) {
	const key = "K-977128B4"
	older := func(t *testing.T, ref string) (*adoptFix, *Chunk, string) {
		f := newAdoptFix(t, false)
		f.keystore(1)
		payload := f.put(frozenEncDir, nil)
		flipByte(t, payload)
		c := f.oldAdoption(payload)
		c.KeyRef = ref
		f.app.Store.UpdateChunk(c)
		return f, c, payload
	}
	check := func(t *testing.T, f *adoptFix, c *Chunk, members []string, want string) {
		t.Helper()
		_, err := f.app.RestoreChunk(c.ID, "", t.TempDir(), members, noProg)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "does not match the recorded hash") {
			t.Errorf("want %q: %v", want, err)
		}
	}
	// sealed puts a tar with one member, encrypted with the package's own key, in its place.
	sealed := func(t *testing.T, f *adoptFix, payload string, content []byte) {
		t.Helper()
		dir := t.TempDir()
		plain, pass := filepath.Join(dir, "t.tar"), filepath.Join(dir, "pass")
		mustWrite(t, plain, string(content))
		phrase, err := f.app.Passphrase(key)
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, pass, phrase)
		dropFiles(t, filepath.Dir(payload), dropRecords)
		removeNamed(t, payload)
		if err := run(nativeTools(t)["gpg"], "", "--batch", "--yes", "--pinentry-mode", "loopback", "--passphrase-file", pass, "-c", "-o", payload, plain); err != nil {
			t.Fatal(err)
		}
		if err := runPar2Create(nativeTools(t)["par2"], "", 10, payload+".par2", payload); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("a file not in the package", func(t *testing.T) {
		f, c, payload := older(t, key)
		dropFiles(t, filepath.Dir(payload), anyOf(isManifest, isNote))
		check(t, f, c, []string{"no-such-file.txt"}, "not in the package: no-such-file.txt")
	})
	t.Run("a file that cannot be written", func(t *testing.T) {
		f, c, payload := older(t, key)
		name := strings.Repeat("n", 300)
		var b bytes.Buffer
		w := tar.NewWriter(&b)
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		sealed(t, f, payload, b.Bytes())
		check(t, f, c, nil, name)
	})
	t.Run("a tar that cannot be read", func(t *testing.T) {
		f, c, payload := older(t, key)
		sealed(t, f, payload, bytes.Repeat([]byte("not a tar "), 500))
		check(t, f, c, nil, "reading the package tar")
	})
	t.Run("the wrong key, data its records confirm", func(t *testing.T) {
		f, c, _ := older(t, "K-00000000")
		check(t, f, c, nil, "gpg decrypt failed")
	})
	t.Run("the wrong data", func(t *testing.T) {
		f, c, payload := older(t, key)
		swapPayload(t, filepath.Dir(payload), payload)
		_, err := f.app.RestoreChunk(c.ID, "", t.TempDir(), nil, noProg)
		if err == nil || !strings.Contains(err.Error(), "does not match the recorded hash") || !strings.Contains(err.Error(), "(gpg: ") || strings.Contains(err.Error(), "gpg: gpg:") {
			t.Errorf("%v", err)
		}
	})
}

// With no par2 set the message still gives the steps by hand.
func TestRestoreHash_NoPar2GivesTheStepsByHand(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c := builtTestChunk(t, app, "NO-PAR2")
	swapPayload(t, c.StagedDir, payloadPathIn(c.StagedDir, c))
	removeNamed(t, filesNamed(c.StagedDir, false, "", ".par2")...)
	wantRestoreRefused(t, app, c.ID, c.StagedDir)
}

func removeNamed(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
}

// folderContent is every file under dir with its content.
func folderContent(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		out[rel] = mustRead(t, p)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// spannedPool is a spanned package written to its tapes, with every tape's files in one
// folder.
func spannedPool(t *testing.T, app *App, name string) (*Chunk, string, []byte) {
	t.Helper()
	c, body := privateChunk(t, app, name, true)
	pool := t.TempDir()
	for _, tape := range writeSpanSet(t, app, c.ID, t.TempDir(), "tape", 0) {
		copyFolderFiles(t, filepath.Join(tape, c.Name), pool, all)
	}
	return app.Store.Chunk(c.ID), pool, body
}

// What is on record restores as before, whole or repaired by par2.
func TestRestoreHash_TheRightDataIsRestored(t *testing.T) {
	restore := func(t *testing.T, app *App, id int, dir string, repaired bool) string {
		t.Helper()
		out := t.TempDir()
		res, err := app.RestoreChunk(id, dir, out, nil, noProg)
		if err != nil {
			t.Fatal(err)
		}
		if res["repaired"] != repaired {
			t.Errorf("repaired=%v, want %v", res["repaired"], repaired)
		}
		return out
	}
	t.Run("private", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, medium, body := copiedPackage(t, app, "RIGHT-PRIVATE")
		dir := filepath.Join(medium, c.Name)
		for _, repaired := range []bool{false, true} {
			if repaired {
				flipByte(t, payloadPathIn(dir, c))
			}
			if got := mustRead(t, filepath.Join(restore(t, app, c.ID, dir, repaired), privateFileName)); got != string(body) {
				t.Errorf("repaired=%v: the file differs", repaired)
			}
		}
	})
	t.Run("an earlier build still on record", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, medium, body := copiedPackage(t, app, "RIGHT-EARLIER")
		c = rebuildPackage(t, app, c)
		if got := mustRead(t, filepath.Join(restore(t, app, c.ID, filepath.Join(medium, c.Name), false), privateFileName)); got != string(body) {
			t.Error("the file differs")
		}
	})
	t.Run("a frozen catalog", func(t *testing.T) {
		h := newFrozenHome(t, "catalog-v8-packages")
		app := h.open(t, nativeTools(t))
		c := frozenChunk(t, app, "FROZEN-SINGLE")
		dir := filepath.Join(h.root, "medium", c.Name)
		for _, repaired := range []bool{false, true} {
			if repaired {
				flipByte(t, payloadPathIn(dir, c))
			}
			files := filesNamed(restore(t, app, c.ID, dir, repaired), false, "", ".bin")
			if len(files) != 1 {
				t.Fatalf("restored %v", files)
			}
			if got, err := hashFileHex(files[0]); err != nil || got != h.restored {
				t.Errorf("repaired=%v: the file differs: %v", repaired, err)
			}
		}
	})
	t.Run("spanned", func(t *testing.T) {
		app, _ := newTestApp(t, nativeTools(t))
		c, pool, body := spannedPool(t, app, "RIGHT-SPAN")
		for _, repaired := range []bool{false, true} {
			if repaired {
				flipByte(t, filesNamed(pool, false, c.Name+".seg", "")[0])
			}
			if got := mustRead(t, filepath.Join(restore(t, app, c.ID, pool, repaired), privateFileName)); got != string(body) {
				t.Errorf("repaired=%v: the file differs", repaired)
			}
		}
	})
}
