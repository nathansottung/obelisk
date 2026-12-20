//go:build !guionly

package main

// An adopted package has no source files in the catalog, so a build of it can only make a
// package with nothing in it. Its way out of a damaged staging is Refill staging.

import (
	"archive/tar"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var adoptedKinds = []struct {
	name, dir string
}{{"plain", frozenPlainDir}, {"encrypted", frozenEncDir}}

// chunkJSON is everything the catalog records of a package.
func chunkJSON(t *testing.T, app *App, id int) string {
	t.Helper()
	b, err := json.Marshal(app.Store.Chunk(id))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// adoptedDamaged is an adopted package refilled into staging, and its staged payload then
// damaged, as a write finds it.
func adoptedDamaged(t *testing.T, dir string) (*adoptFix, *Chunk) {
	t.Helper()
	f, c, _ := uncheckedStaged(t, dir, false)
	flipByte(t, payloadPathIn(c.StagedDir, c))
	return f, c
}

func notRebuild(t *testing.T, what, msg string) {
	t.Helper()
	low := strings.ToLower(msg)
	if strings.Contains(low, "rebuild") || strings.Contains(low, "build it again") || strings.Contains(low, "build the package") || strings.Contains(low, "build again") {
		t.Errorf("%s sends an adopted package to a rebuild: %q", what, msg)
	}
	if !strings.Contains(msg, "Refill staging") {
		t.Errorf("%s does not name Refill staging: %q", what, msg)
	}
}

// A build of an adopted package is refused whatever its status, and changes nothing.
func TestAdoptedBuild_RefusedInEveryStatus(t *testing.T) {
	for _, k := range adoptedKinds {
		for _, st := range []string{"PLANNED", "FAILED", "STAGED", "WRITTEN", StatusAdoptedVerified, "VERIFIED"} {
			t.Run(k.name+"/"+st, func(t *testing.T) {
				f, c := adoptedDamaged(t, k.dir)
				c.Status = st
				f.app.Store.UpdateChunk(c)
				before, staged := chunkJSON(t, f.app, c.ID), treeHashes(t, c.StagedDir)
				err := f.app.BuildChunk(c.ID, noProg)
				if err == nil {
					t.Fatal("an adopted package was built")
				}
				if st == "FAILED" || st == "PLANNED" {
					notRebuild(t, "the refusal", err.Error())
				}
				if after := chunkJSON(t, f.app, c.ID); after != before {
					t.Errorf("the refused build changed the record:\n%s\n%s", before, after)
				}
				if treeHashes(t, c.StagedDir) != staged {
					t.Error("the refused build changed staging")
				}
				left, _ := filepath.Glob(filepath.Join(filepath.Dir(c.StagedDir), ".*"+c.Name+".build-*"))
				if len(left) != 0 {
					t.Errorf("the refused build left %v", left)
				}
			})
		}
	}
}

// The failed write names the way out, which works: staging is refilled from the copy and
// the package is written again.
func TestAdoptedBuild_DamagedStagingWayOut(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c := adoptedDamaged(t, k.dir)
			_, err := f.app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg)
			if err == nil {
				t.Fatal("a damaged staging was written")
			}
			notRebuild(t, "the write failure", err.Error())
			c = f.app.Store.Chunk(c.ID)
			if c.Status != "FAILED" {
				t.Fatalf("status %s, want FAILED", c.Status)
			}
			notRebuild(t, "the Packages row", c.Error)
			berr := f.app.BuildChunk(c.ID, noProg)
			if berr == nil {
				t.Fatal("built")
			}
			notRebuild(t, "the build refusal", berr.Error())
			if _, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg); err != nil {
				t.Fatalf("refill: %v", err)
			}
			c = f.app.Store.Chunk(c.ID)
			if c.Status != "VERIFIED" || c.Error != "" {
				t.Errorf("after the refill: %s %q, want VERIFIED", c.Status, c.Error)
			}
			second := t.TempDir()
			vol := f.app.Store.AddVolume(Volume{Label: "SECOND", Kind: "HDD"})
			if _, err := f.app.WriteChunk(c.ID, second, 0, 0, 0, vol.ID, noProg); err != nil {
				t.Fatalf("write after the refill: %v", err)
			}
			wantVerifies(t, f.app, c.ID, second)
			f.restores(c.ID, k.dir, filepath.Join(second, c.Name), false)
		})
	}
}

// With no copy on record as verified, the messages say there is nothing to refill from.
func TestAdoptedBuild_NoCopyLeft(t *testing.T) {
	f, c := adoptedDamaged(t, frozenPlainDir)
	_, werr := f.app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg)
	if werr == nil {
		t.Fatal("written")
	}
	c = f.app.Store.Chunk(c.ID)
	bad := false
	for i := range c.Copies {
		c.Copies[i].VerifyOK = &bad
	}
	c.VerifyOK = &bad
	f.app.Store.UpdateChunk(c)
	berr := f.app.BuildChunk(c.ID, noProg)
	if berr == nil {
		t.Fatal("built")
	}
	for _, m := range []string{berr.Error(), werr.Error()} {
		if strings.Contains(strings.ToLower(m), "rebuild") && !strings.Contains(m, "no copy") {
			t.Errorf("message: %q", m)
		}
	}
	if !strings.Contains(berr.Error(), "no copy") {
		t.Errorf("the refusal does not say that no verified copy is on record: %q", berr)
	}
}

// A native package that failed still rebuilds, and its write failure still says so.
func TestAdoptedBuild_NativeFailedStillRebuilds(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	c, _, _ := copiedPackage(t, app, "NATIVE-FAILED")
	flipByte(t, payloadPathIn(c.StagedDir, c))
	_, err := app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg)
	if err == nil || !strings.Contains(err.Error(), "rebuild") {
		t.Fatalf("write: %v", err)
	}
	if st := app.Store.Chunk(c.ID).Status; st != "FAILED" {
		t.Fatalf("status %s", st)
	}
	if err := app.BuildChunk(c.ID, noProg); err != nil {
		t.Fatalf("a failed native package must rebuild: %v", err)
	}
}

// A package with no files at all is not built.
func TestAdoptedBuild_NoFilesNoBuild(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	coll := app.Store.AddCollection("Empty")
	c, err := app.Store.AddChunkErr(Chunk{CollectionID: coll.ID, Name: "EMPTY-0001", Status: "PLANNED", MediaKind: "HDD", SrcRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	before := chunkJSON(t, app, c.ID)
	if err := app.BuildChunk(c.ID, noProg); err == nil || !strings.Contains(err.Error(), "no files") {
		t.Fatalf("build: %v", err)
	}
	if chunkJSON(t, app, c.ID) != before {
		t.Error("the refused build changed the record")
	}
}

// ---- packages an earlier version emptied ----------------------------------------------

// emptiedByOldVersion replays the earlier version: the staged payload of an adopted
// package is damaged, a write finds it, and a build is allowed, which replaces staging
// with a package that holds nothing. It returns the hash of the real payload.
func emptiedByOldVersion(t *testing.T, dir string) (*adoptFix, *Chunk, string) {
	t.Helper()
	f, c, _ := uncheckedStaged(t, dir, false)
	orig := c.EncHash
	flipByte(t, payloadPathIn(c.StagedDir, c))
	if _, err := f.app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err == nil {
		t.Fatal("setup: a damaged staging was written")
	}
	replay(t, func() {
		if err := f.app.BuildChunk(c.ID, noProg); err != nil {
			t.Fatalf("setup: the replayed build: %v", err)
		}
	})
	c = f.app.Store.Chunk(c.ID)
	if c.EncHash == orig || c.EncBytes > 8192 || c.BuildVerified == nil {
		t.Fatalf("setup: the replay did not empty the package: %d bytes, hash kept %v", c.EncBytes, c.EncHash == orig)
	}
	if dir == frozenPlainDir {
		if names := tarMembers(t, payloadPathIn(c.StagedDir, c)); len(names) != 1 || names[0] != bagPayloadManifestName {
			t.Fatalf("setup: the emptied package holds %v", names)
		}
	}
	return f, c, orig
}

func replay(t *testing.T, do func()) {
	t.Helper()
	oldVersionReplay = true
	defer func() { oldVersionReplay = false }()
	do()
}

func tarMembers(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	for tr := tar.NewReader(f); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, h.Name)
	}
}

// the old version writes the emptied package to a second volume.
func oldWrite(t *testing.T, f *adoptFix, id int) (*Volume, string) {
	t.Helper()
	v2, d2 := f.app.Store.AddVolume(Volume{Label: "SECOND", Kind: "HDD"}), t.TempDir()
	replay(t, func() {
		if _, err := f.app.WriteChunk(id, d2, 0, 0, 0, v2.ID, noProg); err != nil {
			t.Fatalf("setup: the replayed write: %v", err)
		}
	})
	return v2, d2
}

func noRefillAdvice(t *testing.T, what, msg string) {
	t.Helper()
	if strings.Contains(msg, "Refill staging") && !strings.Contains(msg, "Do not refill") {
		t.Errorf("%s sends the person to a refill that cannot work: %q", what, msg)
	}
}

// One good copy and one empty one: a refill picks the good one, in either order, and the
// empty copy stops counting as verified.
func TestAdoptedEmptied_SecondVolumeHoldsTheEmptyPackage(t *testing.T) {
	for _, k := range adoptedKinds {
		for _, ask := range []string{"empty", "good"} {
			t.Run(k.name+"/asks "+ask, func(t *testing.T) {
				f, c, orig := emptiedByOldVersion(t, k.dir)
				v2, d2 := oldWrite(t, f, c.ID)
				if _, err := f.app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err == nil {
					t.Fatal("an emptied package was written")
				}
				vol := v2.ID
				if ask == "good" {
					vol = f.vol.ID
				}
				res, err := f.app.RefillStaging(c.ID, vol, "", noProg)
				if err != nil {
					t.Fatalf("refill: %v", err)
				}
				c = f.app.Store.Chunk(c.ID)
				if res["from_volume"] != f.vol.ID || c.EncHash != orig || c.BuildVerified != nil {
					t.Fatalf("the refill did not come from the original: %v hash kept %v marked %v", res["from_volume"], c.EncHash == orig, c.BuildVerified != nil)
				}
				if ask == "empty" {
					for _, cp := range c.Copies {
						if cp.VolumeID == v2.ID && cp.VerifyOK != nil && *cp.VerifyOK {
							t.Error("the empty copy still counts as verified")
						}
					}
				}
				// The write over the original is now safe, and it is the real data.
				if _, err := writeOver(t, f.app, c.ID, f.mount, f.vol.ID); err != nil {
					t.Fatal(err)
				}
				if h, _ := hashFileHex(findPayload(f.mount, c)); h != orig {
					t.Error("the original copy was replaced")
				}
				_ = d2
			})
		}
	}
}

// The empty package was written over the only medium: nothing is left to refill from, and
// nothing says otherwise.
func TestAdoptedEmptied_WrittenOverTheOnlyMedium(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, _ := emptiedByOldVersion(t, k.dir)
			replay(t, func() { writeOver(t, f.app, c.ID, f.mount, f.vol.ID) })
			c = f.app.Store.Chunk(c.ID)
			before, staged := c.EncHash, treeHashes(t, c.StagedDir)
			_, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg)
			if err == nil {
				t.Fatal("staging was refilled from an empty package")
			}
			if !strings.Contains(err.Error(), "empty package") {
				t.Errorf("the refusal does not say the package is empty: %q", err)
			}
			noRefillAdvice(t, "the refill refusal", err.Error())
			c = f.app.Store.Chunk(c.ID)
			if c.EncHash != before || treeHashes(t, c.StagedDir) != staged || c.BuildVerified == nil {
				t.Error("the refused refill changed the package")
			}
			if c.VerifiedCopyCount() != 0 || c.Status == "VERIFIED" {
				t.Errorf("the empty copy still counts: %d verified, %s", c.VerifiedCopyCount(), c.Status)
			}
			_, werr := f.app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg)
			if werr == nil {
				t.Fatal("written")
			}
			noRefillAdvice(t, "the write refusal", werr.Error())
		})
	}
}

// Built again by the old version a second time, the original copy still refills.
func TestAdoptedEmptied_Twice(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, orig := emptiedByOldVersion(t, k.dir)
			c.Status = "FAILED"
			f.app.Store.UpdateChunk(c)
			replay(t, func() {
				if err := f.app.BuildChunk(c.ID, noProg); err != nil {
					t.Fatal(err)
				}
			})
			if _, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg); err != nil {
				t.Fatalf("refill: %v", err)
			}
			if c = f.app.Store.Chunk(c.ID); c.EncHash != orig || c.BuildVerified != nil {
				t.Error("the refill did not bring the original back")
			}
		})
	}
}

// The old version also refilled properly but kept the mark: the write goes ahead and the
// mark goes.
func TestAdoptedEmptied_RefilledProperlyByTheOldVersion(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, _ := emptiedByOldVersion(t, k.dir)
			mark := c.BuildVerified
			if _, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg); err != nil {
				t.Fatal(err)
			}
			c = f.app.Store.Chunk(c.ID)
			c.BuildVerified = mark
			f.app.Store.UpdateChunk(c)
			dest := t.TempDir()
			vol := f.app.Store.AddVolume(Volume{Label: "THIRD", Kind: "HDD"})
			if _, err := f.app.WriteChunk(c.ID, dest, 0, 0, 0, vol.ID, noProg); err != nil {
				t.Fatalf("write: %v", err)
			}
			if f.app.Store.Chunk(c.ID).BuildVerified != nil {
				t.Error("the mark stayed")
			}
			wantVerifies(t, f.app, c.ID, dest)
		})
	}
}

// With no key, the content cannot be told: the refill is refused and says why.
func TestAdoptedEmptied_NoKey(t *testing.T) {
	f, c, _ := emptiedByOldVersion(t, frozenEncDir)
	for i := range c.Copies {
		c.Copies[i].KeyRef = "no-such-key"
	}
	f.app.Store.UpdateChunk(c)
	before := f.app.Store.Chunk(c.ID).EncHash
	_, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg)
	if err == nil || !strings.Contains(err.Error(), "cannot tell") {
		t.Fatalf("refill: %v", err)
	}
	c = f.app.Store.Chunk(c.ID)
	if c.EncHash != before || c.BuildVerified == nil {
		t.Error("the refused refill changed the package")
	}
}

// ---- interrupted, and the other messages --------------------------------------------------

func TestAdoptedBuild_InterruptedBuildHasAWayOut(t *testing.T) {
	for _, st := range []string{"PLANNED", "BUILDING", "FAILED"} {
		for _, k := range adoptedKinds {
			t.Run(st+"/"+k.name, func(t *testing.T) {
				f, c := adoptedDamaged(t, k.dir)
				c.Status = st
				f.app.Store.UpdateChunk(c)
				_, err := f.app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg)
				if err == nil {
					t.Fatal("written")
				}
				notRebuild(t, "the write refusal", err.Error())
				if _, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg); err != nil {
					t.Fatal(err)
				}
				if c = f.app.Store.Chunk(c.ID); c.Status != "VERIFIED" || c.Error != "" {
					t.Errorf("after the refill: %s %q", c.Status, c.Error)
				}
			})
		}
	}
}

// A shutdown during an older version's build of an adopted package names the refill.
func TestAdoptedBuild_ReopenAfterAnInterruptedBuild(t *testing.T) {
	f, c := adoptedDamaged(t, frozenPlainDir)
	c.Status = "BUILDING"
	f.app.Store.UpdateChunk(c)
	if err := f.app.Store.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := openTestStore(t, f.app.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	f.app.Store = s
	c = s.Chunk(c.ID)
	notRebuild(t, "the recovered package", c.Error)
	if strings.Contains(c.Error, "re-run Build") {
		t.Errorf("the recovered package says to build: %q", c.Error)
	}
}

// A copy that failed its check and is damaged: the way on is Restore, not another verify.
func TestAdoptedBuild_OnlyCopyDamaged(t *testing.T) {
	f, c := adoptedDamaged(t, frozenPlainDir)
	c = f.app.Store.Chunk(c.ID)
	bad := false
	for i := range c.Copies {
		c.Copies[i].VerifyOK = &bad
	}
	f.app.Store.UpdateChunk(c)
	err := f.app.BuildChunk(c.ID, noProg)
	if err == nil || !strings.Contains(err.Error(), "Restore to a folder") || strings.Contains(err.Error(), "Verify the medium") {
		t.Errorf("refusal: %v", err)
	}
}

// Make repair files does not say an emptied package can be written.
func TestAdoptedEmptied_RepairFilesAndBagIt(t *testing.T) {
	f, c, _ := emptiedByOldVersion(t, frozenPlainDir)
	res, err := f.app.MakeRepairFiles(c.ID, noProg)
	if err == nil || (res != nil && strings.Contains(fmt.Sprint(res["message"]), "can be written")) {
		t.Errorf("make repair files: %v %v", res, err)
	}
	if _, err := f.app.ExportPackageBag(c.ID, t.TempDir(), noProg); err == nil {
		t.Error("an emptied package was exported as a bag")
	}
}

// A mirror has its own words.
func TestAdoptedBuild_MirrorText(t *testing.T) {
	f, c := adoptedDamaged(t, frozenPlainDir)
	c.Mirror = true
	f.app.Store.UpdateChunk(c)
	err := f.app.BuildChunk(c.ID, noProg)
	if err == nil || !strings.Contains(err.Error(), "mirror") || strings.Contains(err.Error(), "source files") {
		t.Errorf("refusal: %v", err)
	}
}
