//go:build !guionly

package main

// A package adopted by a version that did not check it: its recorded hash may be of
// damaged bytes, so nothing is made from staged data only because it has that hash.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// uncheckedStaged is such a package, with the par2 percent its manifest gave, refilled
// into staging from its copy. It returns the hashes of the repair files it was made with.
func uncheckedStaged(t *testing.T, from string, damaged bool) (*adoptFix, *Chunk, map[string]string) {
	t.Helper()
	f := newAdoptFix(t, true)
	payload := f.put(from, nil)
	made := parOf(t, filepath.Dir(payload))
	var m map[string]any
	if from == frozenPlainDir {
		if err := json.Unmarshal([]byte(readText(t, filepath.Join(from, filepath.Base(from)+".manifest.json"))), &m); err != nil {
			t.Fatal(err)
		}
	}
	if damaged {
		flipByte(t, payload)
	}
	c := f.oldAdoption(payload)
	c.Par2, c.PrivateManifest = 10, from == frozenEncDir
	c.TarHash, _ = m["tar_hash"].(string)
	if c.PrivateManifest {
		c.KeyRef, c.TarHash = readAdoptNote(payload).key, strings.Repeat("ab", 32)
	}
	c.Copies[0].KeyRef, c.Copies[0].TarHash = c.KeyRef, c.TarHash // as an upgrade records them
	f.app.Store.UpdateChunk(c)
	if _, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg); err != nil {
		t.Fatal(err)
	}
	return f, f.app.Store.Chunk(c.ID), made
}

func parOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, p := range par2In(t, dir) {
		h, err := hashFileHex(p)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(p)] = h
	}
	return out
}

// restores restores the package from dir and says whether its files came back right.
func (f *adoptFix) restores(id int, from, dir string, repaired bool) {
	f.t.Helper()
	out := f.t.TempDir()
	res, err := f.app.RestoreChunk(id, dir, out, nil, noProg)
	if err != nil || res["repaired"] != repaired {
		f.t.Errorf("restore: %v %v", res, err)
		return
	}
	if from != frozenPlainDir {
		return // gpg checks the data itself
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(readText(f.t, filepath.Join(from, filepath.Base(from)+".manifest.json"))), &m); err != nil {
		f.t.Fatal(err)
	}
	for _, file := range filesFromManifest(m) {
		if h, err := hashFileHex(filepath.Join(out, filepath.FromSlash(file.RelPath))); err != nil || h != file.Hash {
			f.t.Errorf("%s came back wrong: %v", file.RelPath, err)
		}
	}
}

func TestUnchecked_WritesKeepTheRepairFilesItCameWith(t *testing.T) {
	for _, from := range []string{frozenPlainDir, frozenEncDir} {
		for _, damaged := range []bool{true, false} {
			for _, how := range []string{"write", "write over", "span", "burn"} {
				t.Run(fmt.Sprintf("%s damaged=%v %s", filepath.Base(from), damaged, how), func(t *testing.T) {
					f, c, made := uncheckedStaged(t, from, damaged)
					medium := t.TempDir()
					vol := f.app.Store.AddVolume(Volume{Label: "NEW", Kind: "HDD"}).ID
					var err error
					switch how {
					case "write":
						_, err = f.app.WriteChunk(c.ID, medium, 0, 0, 0, vol, noProg)
					case "write over": // the only medium
						medium, vol = f.mount, f.vol.ID
						_, err = writeOver(t, f.app, c.ID, medium, vol)
					case "span":
						giveOneDrive(t, f.app.Store, vol, "NEW-DRIVE")
						first := c.EncBytes / 2
						c.Spanned, c.Copies = true, nil
						c.Segments = []Segment{{Index: 1, Bytes: first, Status: "PENDING"}, {Index: 2, Bytes: c.EncBytes - first, Status: "PENDING"}, {Index: 3, Par2: true, Status: "PENDING"}}
						f.app.Store.UpdateChunk(c)
						for _, tape := range writeSpanSet(t, f.app, c.ID, t.TempDir(), "tape", vol) {
							copyFolderFiles(t, filepath.Join(tape, c.Name), filepath.Join(medium, c.Name), all)
						}
					case "burn":
						medium, _, err = burnPackage(t, f.app, c, false, func(string) {})
					}
					if err != nil {
						t.Fatal(err)
					}
					c = f.app.Store.Chunk(c.ID)
					if got := parOf(t, c.StagedDir); !reflect.DeepEqual(got, made) {
						t.Errorf("the repair files in staging were changed: %v", got)
					}
					if n := entryNames(t, filepath.Dir(c.StagedDir)); len(n) != 1 {
						t.Errorf("staging holds %v", n)
					}
					if got := parOf(t, filepath.Join(medium, c.Name)); !reflect.DeepEqual(got, made) {
						t.Errorf("the copy has other repair files: %v", got)
					}
					cp := c.Copies[len(c.Copies)-1]
					if cp.VerifyOK == nil || !*cp.VerifyOK || c.repairFilesLabel(&cp) != repairUnrecorded || len(repairRecord(c.Sidecars)) != 0 {
						t.Errorf("the new copy: %+v", cp)
					}
					f.restores(c.ID, from, medium, damaged)
					if how == "span" {
						return
					}
					r, err := f.app.VerifyChunk(c.ID, medium)
					if err != nil || r["verify_ok"] != !damaged {
						t.Errorf("verify: %v %v", r, err)
					}
					f.restores(c.ID, from, medium, damaged)
				})
			}
		}
	}
}

// The button makes nothing until a Verify has proven the package. What a Verify finds
// damaged can still be repaired by a restore.
func TestUnchecked_TheButtonWaitsForAVerify(t *testing.T) {
	for _, from := range []string{frozenPlainDir, frozenEncDir} {
		for _, damaged := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s damaged=%v", filepath.Base(from), damaged), func(t *testing.T) {
				f, c, made := uncheckedStaged(t, from, damaged)
				refused := func() {
					t.Helper()
					_, err := f.app.MakeRepairFiles(c.ID, noProg)
					if err == nil || !strings.Contains(err.Error(), "Verify medium") || !strings.Contains(err.Error(), "othing was changed") {
						t.Errorf("got %v", err)
					}
					if got := f.app.Store.Chunk(c.ID); got.Status == "FAILED" || !reflect.DeepEqual(parOf(t, got.StagedDir), made) || len(entryNames(t, filepath.Dir(got.StagedDir))) != 1 {
						t.Errorf("something was changed: %s %v", got.Status, entryNames(t, got.StagedDir))
					}
				}
				refused()
				if r, err := f.app.VerifyChunk(c.ID, f.mount); err != nil || r["verify_ok"] != !damaged {
					t.Fatalf("%v %v", r, err)
				}
				if damaged {
					refused()
					f.restores(c.ID, from, f.mount, true)
					return
				}
				res, err := f.app.MakeRepairFiles(c.ID, noProg)
				if err != nil || res["made"] != true {
					t.Fatalf("after a Verify proved it: %v %v", res, err)
				}
				medium := t.TempDir()
				if _, err := f.app.WriteChunk(c.ID, medium, 0, 0, 0, 0, noProg); err != nil {
					t.Fatal(err)
				}
				if r, err := f.app.VerifyChunk(c.ID, medium); err != nil || r["repair_files"] != repairOK {
					t.Errorf("%v %v", r, err)
				}
			})
		}
	}
}

// A job that made a new set before writing says where the files it replaced are.
func TestRepairMade_TheJobNamesTheFolder(t *testing.T) {
	for _, how := range []string{"write", "burn", "span"} {
		t.Run(how, func(t *testing.T) {
			app, c := oldStaged(t)
			flipByte(t, par2In(t, c.StagedDir)[1])
			var res map[string]any
			var err error
			switch how {
			case "write":
				res, err = app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg)
			case "span":
				c.Spanned, c.Segments = true, []Segment{{Index: 1, Bytes: c.EncBytes, Status: "PENDING"}, {Index: 2, Par2: true, Status: "PENDING"}}
				app.Store.UpdateChunk(c)
				res, err = app.SpanWriteNext(c.ID, t.TempDir(), 0, 0, 0, 0, noProg)
			default:
				prev := runBurnProgram
				runBurnProgram = func([]string) error { return nil }
				t.Cleanup(func() { runBurnProgram = prev })
				cfg := mustConfig(t, app)
				cfg.BurnCommand = `xorriso -outdev /dev/sr0 -volid "{LABEL}" -map "{SRC}" / -commit`
				if err := writeConfigForTest(app, cfg); err != nil {
					t.Fatal(err)
				}
				q := app.Store.AddBurnQueue(BurnQueue{Name: "Q", MediaKind: "CUSTOM", Discs: []*BurnDisc{{ChunkID: c.ID, Status: "PENDING"}}})
				res, err = app.BurnNext(q.ID, noProg)
			}
			if err != nil {
				t.Fatal(err)
			}
			folder := ""
			for _, n := range entryNames(t, filepath.Dir(c.StagedDir)) {
				if strings.Contains(n, ".old-repair-files-") {
					folder = filepath.Join(filepath.Dir(c.StagedDir), n)
				}
			}
			if msg, _ := res["repair_set"].(string); folder == "" || !strings.Contains(msg, folder) {
				t.Errorf("%q does not name %q", msg, folder)
			}
		})
	}
}

// A copy that only lost its repair files does not hold its files for a later backup, and
// the job says why they are included again.
func TestFailedCopy_LostRepairFilesAreSaid(t *testing.T) {
	yes, no := true, false
	for _, kind := range []string{"HDD", "TAPE"} {
		for _, lost := range []bool{true, false} {
			app, coll, _, _, dest := changesFixture(t)
			vol := app.Store.AddVolume(Volume{Label: "V", Kind: kind})
			cp := Copy{VolumeID: vol.ID, Path: filepath.Join(dest, "PKG-0001"), VerifyOK: &no, LastCheckLevel: VerifyB, LastCheckOK: &no}
			if lost {
				cp.LastCheckOK = &yes
			}
			c := Chunk{CollectionID: coll.ID, Name: "PKG-0001", Status: "WRITTEN", HashAlg: "SHA256", EncHash: "e1", Copies: []Copy{cp}}
			for _, f := range testFiles(t, app.Store.FilesOf(coll.ID)) {
				c.Files = append(c.Files, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
			}
			app.Store.AddChunk(c)
			res, err := app.BackupChanges(coll.ID, nil, vol.ID, BaseVolume, "", dest, 0, "", noProgMirror)
			if err != nil || res.Files != 2 {
				t.Fatalf("%+v %v", res, err)
			}
			if says := strings.Contains(res.Message, "PKG-0001") && strings.Contains(res.Message, "repair files"); says != lost {
				t.Errorf("%s lost=%v: %q", kind, lost, res.Message)
			}
		}
	}
}

// A copy that lost a repair file and RESTORE.txt too: both are named, and the message does
// not call the data right beside a failed check.
func TestRepairAdopt_RepairFileAndNoteGone(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, medium, _ := copiedPackage(t, app, "BOTH-GONE")
	dir := filepath.Join(medium, c.Name)
	gone := par2In(t, dir)[1]
	removeAllOf(t, gone, filepath.Join(dir, "RESTORE.txt"))
	if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	r, err := app.VerifyChunk(c.ID, medium)
	if err != nil {
		t.Fatal(err)
	}
	res, err := app.VerifyCampaign(medium, VerifyB, noProg)
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range []string{fmt.Sprint(r["message"]), fmt.Sprint(res["results"].([]map[string]any)[0]["message"])} {
		if !strings.Contains(msg, "RESTORE.txt") || !strings.Contains(msg, filepath.Base(gone)) || strings.Contains(msg, "matches") {
			t.Errorf("the message says %q", msg)
		}
	}
}
