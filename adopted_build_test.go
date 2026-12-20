//go:build !guionly

package main

// An adopted package has no source files in the catalog, so a build of it can only make a
// package with nothing in it. Its way out of a damaged staging is Refill staging.

import (
	"encoding/json"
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

// A package an earlier version turned into an empty one (Adopted, with a build's own
// attestation) is not written over any copy; Refill staging puts the copy's data back.
func TestAdoptedBuild_EmptiedByAnEarlierVersion(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, _ := uncheckedStaged(t, k.dir, false)
			c.BuildVerified, c.BuildTimings = &BuildVerified{Mode: BuildVerifyFull}, map[string]float64{"tar": 0.1}
			f.app.Store.UpdateChunk(c)
			dest := t.TempDir()
			_, err := f.app.WriteChunk(c.ID, dest, 0, 0, 0, 0, noProg)
			if err == nil {
				t.Fatal("an emptied adoption was written")
			}
			notRebuild(t, "the write refusal", err.Error())
			if ents, _ := os.ReadDir(dest); len(ents) != 0 {
				t.Errorf("the refused write put %d entries in the destination", len(ents))
			}
			if _, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg); err != nil {
				t.Fatalf("refill: %v", err)
			}
			c = f.app.Store.Chunk(c.ID)
			if c.BuildVerified != nil || c.BuildTimings != nil {
				t.Error("the refilled package still carries a build's attestation")
			}
			if _, err := f.app.WriteChunk(c.ID, dest, 0, 0, 0, 0, noProg); err != nil {
				t.Fatalf("write after the refill: %v", err)
			}
		})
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
