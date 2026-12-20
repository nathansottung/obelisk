//go:build !guionly

package main

// An adopted package has no source files in the catalog, so a build of it can only make a
// package with nothing in it. Its way out of a damaged staging is Refill staging.

import (
	"archive/tar"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// oldBuild makes the empty package an earlier version made, with the ordinary build and no
// switch in production code: the package is native for the build, and the tar the build
// made is replaced by one that lists nothing.
func oldBuild(t *testing.T, f *adoptFix, c *Chunk) {
	t.Helper()
	src := t.TempDir()
	writeText(t, filepath.Join(src, "x"), "x")
	coll := f.app.Store.Collection(c.CollectionID)
	was := coll.Integrity
	iv := integrityPresets()["FAST"]
	coll.Integrity = &iv
	lu := c.ListingUnknown
	c.Adopted, c.SrcRoot, c.Status = false, src, "FAILED"
	if err := f.app.Store.SetChunkFiles(c, []ChunkFileRef{{RelPath: "x", SizeBytes: 1}}); err != nil {
		t.Fatal(err)
	}
	buildAfterTarHook = func(p string) {
		os.Remove(p)
		m := filepath.Join(src, "m")
		writeText(t, m, bagPayloadManifest(nil))
		if err := writePackageTar(p, m, "", nil); err != nil {
			t.Error(err)
		}
	}
	err := f.app.BuildChunk(c.ID, noProg)
	buildAfterTarHook = nil
	if err != nil {
		t.Fatalf("setup build: %v", err)
	}
	coll.Integrity = was
	c = f.app.Store.Chunk(c.ID)
	c.Adopted, c.SrcRoot, c.ListingUnknown = true, "", lu
	if err := f.app.Store.SetChunkFiles(c, nil); err != nil {
		t.Fatal(err)
	}
	f.app.Store.UpdateChunk(c)
}

// asOld runs do as the earlier version would: the package is not adopted for its length.
func asOld(f *adoptFix, id int, do func()) {
	c := f.app.Store.Chunk(id)
	c.Adopted = false
	do()
	c = f.app.Store.Chunk(id)
	c.Adopted = true
	f.app.Store.UpdateChunk(c)
}

// emptiedByOldVersion: the staged payload of an adopted package is damaged, a write finds it,
// and the earlier version's build replaces staging with a package that holds nothing.
func emptiedByOldVersion(t *testing.T, dir string) (*adoptFix, *Chunk, string) {
	t.Helper()
	f, c, _ := uncheckedStaged(t, dir, false)
	orig := c.EncHash
	flipByte(t, payloadPathIn(c.StagedDir, c))
	if _, err := f.app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err == nil {
		t.Fatal("setup: a damaged staging was written")
	}
	oldBuild(t, f, c)
	c = f.app.Store.Chunk(c.ID)
	if c.EncHash == orig || c.EncBytes > 4096 {
		t.Fatalf("setup: the build did not empty the package: %d bytes, hash kept %v", c.EncBytes, c.EncHash == orig)
	}
	if dir == frozenPlainDir {
		if names := tarMembers(t, payloadPathIn(c.StagedDir, c)); len(names) != 1 || names[0] != bagPayloadManifestName {
			t.Fatalf("setup: the emptied package holds %v", names)
		}
	}
	return f, c, orig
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

// the earlier version writes the emptied package to a second volume.
func oldWrite(t *testing.T, f *adoptFix, id int) (*Volume, string) {
	t.Helper()
	v2, d2 := f.app.Store.AddVolume(Volume{Label: "SECOND", Kind: "HDD"}), t.TempDir()
	asOld(f, id, func() {
		if _, err := f.app.WriteChunk(id, d2, 0, 0, 0, v2.ID, noProg); err != nil {
			t.Fatalf("setup: the write: %v", err)
		}
	})
	return v2, d2
}

func reopen(t *testing.T, f *adoptFix) {
	t.Helper()
	if err := f.app.Store.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := openTestStore(t, f.app.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	f.app.Store = s
}

// wantNoCreditFor fails when a copy of the package on volume vol counts as verified.
func wantNoCreditFor(t *testing.T, app *App, id, vol int) {
	t.Helper()
	for _, cp := range app.Store.Chunk(id).Copies {
		if cp.VolumeID == vol && !cp.Superseded && cp.VerifyOK != nil && *cp.VerifyOK {
			t.Errorf("the empty copy on volume %d counts as verified", vol)
		}
	}
}

func wantOriginalIntact(t *testing.T, f *adoptFix, c *Chunk, orig string) {
	t.Helper()
	if h, _ := hashFileHex(findPayload(f.mount, c)); h != orig {
		t.Error("the original copy was replaced")
	}
}

// Route a: refilled from the good copy, staging lost later, then a refill from the empty
// copy must not bring the empty package back.
func TestAdoptedEmptied_RouteA_LaterRefillFromTheEmptyCopy(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, orig := emptiedByOldVersion(t, k.dir)
			v2, _ := oldWrite(t, f, c.ID)
			if _, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg); err != nil {
				t.Fatal(err)
			}
			c = f.app.Store.Chunk(c.ID)
			os.RemoveAll(c.StagedDir)
			if _, err := f.app.RefillStaging(c.ID, v2.ID, "", noProg); err == nil && f.app.Store.Chunk(c.ID).EncHash != orig {
				t.Error("staging was refilled from the empty copy")
			}
			wantNoCreditFor(t, f.app, c.ID, v2.ID)
			reopen(t, f)
			wantNoCreditFor(t, f.app, c.ID, v2.ID)
			c = f.app.Store.Chunk(c.ID)
			wantOriginalIntact(t, f, c, orig)
			if c.EncHash != orig {
				t.Errorf("staging holds %.8s, not the original", c.EncHash)
			}
		})
	}
}

// Route b: refill asked from the empty copy comes from the good one; Verify medium on the
// empty copy then does not credit it again.
func TestAdoptedEmptied_RouteB_VerifyDoesNotRecredit(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, orig := emptiedByOldVersion(t, k.dir)
			v2, d2 := oldWrite(t, f, c.ID)
			res, err := f.app.RefillStaging(c.ID, v2.ID, "", noProg)
			if err != nil || res["from_volume"] != f.vol.ID || f.app.Store.Chunk(c.ID).EncHash != orig {
				t.Fatalf("refill: %v %v", res, err)
			}
			wantNoCreditFor(t, f.app, c.ID, v2.ID)
			vr, err := f.app.VerifyChunk(c.ID, d2)
			if err != nil {
				t.Fatal(err)
			}
			if vr["verify_ok"] != false {
				t.Errorf("verify credited the empty copy: %v", vr)
			}
			wantNoCreditFor(t, f.app, c.ID, v2.ID)
			reopen(t, f)
			wantNoCreditFor(t, f.app, c.ID, v2.ID)
			if _, err := writeOver(t, f.app, c.ID, f.mount, f.vol.ID); err != nil {
				t.Fatal(err)
			}
			wantOriginalIntact(t, f, c, orig)
		})
	}
}

// Route c: with the empty package still staged, nothing is written, whatever else happens.
func TestAdoptedEmptied_RouteC_StagedEmptyIsNotWritten(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, orig := emptiedByOldVersion(t, k.dir)
			v2, _ := oldWrite(t, f, c.ID)
			reopen(t, f)
			dest := t.TempDir()
			if _, err := f.app.WriteChunk(c.ID, dest, 0, 0, 0, 0, noProg); err == nil {
				t.Fatal("an empty package was written")
			}
			if ents, _ := os.ReadDir(dest); len(ents) != 0 {
				t.Error("the refused write put files in the destination")
			}
			if _, err := f.app.RewriteCopy(c.ID, f.vol.ID, 0, 0, 0, noProg); err == nil {
				t.Error("an empty package was written over the original")
			}
			if _, err := f.app.MakeRepairFiles(c.ID, noProg); err == nil {
				t.Error("repair files were made for an empty package")
			}
			if _, err := f.app.ExportPackageBag(c.ID, t.TempDir(), noProg); err == nil {
				t.Error("an empty package was exported as a bag")
			}
			if _, err := f.app.ExportBag(c.CollectionID, t.TempDir(), noProg); err == nil {
				t.Error("an archive with an empty package was exported as a bag")
			}
			wantOriginalIntact(t, f, c, orig)
			_ = v2
		})
	}
}

// Written over the only medium: the copy is empty, is not credited by Verify medium and no
// refill claims otherwise.
func TestAdoptedEmptied_OverTheOnlyMedium(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, _ := emptiedByOldVersion(t, k.dir)
			asOld(f, c.ID, func() { writeOver(t, f.app, c.ID, f.mount, f.vol.ID) })
			os.RemoveAll(f.app.Store.Chunk(c.ID).StagedDir)
			_, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg)
			if err == nil || !strings.Contains(err.Error(), "empty package") || !strings.Contains(err.Error(), "not on any") {
				t.Fatalf("refill: %v", err)
			}
			if strings.Contains(err.Error(), "Refill staging") {
				t.Errorf("the refusal sends the person to a refill: %q", err)
			}
			vr, err := f.app.VerifyChunk(c.ID, f.mount)
			if err != nil || vr["verify_ok"] == true {
				t.Errorf("verify: %v %v", vr, err)
			}
			wantNoCreditFor(t, f.app, c.ID, f.vol.ID)
			if c = f.app.Store.Chunk(c.ID); c.Status == "VERIFIED" || c.VerifiedCopyCount() != 0 {
				t.Errorf("the package counts as protected: %s", c.Status)
			}
		})
	}
}

// The good copy is not connected: the message says so, and does not say the data is gone.
func TestAdoptedEmptied_GoodCopyNotConnected(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, _ := emptiedByOldVersion(t, k.dir)
			v2, _ := oldWrite(t, f, c.ID)
			if err := os.Rename(f.mount, f.mount+"-away"); err != nil {
				t.Fatal(err)
			}
			defer os.Rename(f.mount+"-away", f.mount)
			_, err := f.app.RefillStaging(c.ID, v2.ID, "", noProg)
			if err == nil || !strings.Contains(err.Error(), "not connected") || strings.Contains(err.Error(), "not on any") {
				t.Errorf("refill: %v", err)
			}
			wantNoCreditFor(t, f.app, c.ID, v2.ID)
		})
	}
}

// One volume (the unregistered one holds many drives) with an empty copy and a good copy.
func TestAdoptedEmptied_GoodAndEmptyCopyOnOneVolume(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, orig := emptiedByOldVersion(t, k.dir)
			u := f.app.Store.EnsureUnregistered().ID
			asOld(f, c.ID, func() {
				if _, err := f.app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err != nil {
					t.Fatal(err)
				}
			})
			if _, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg); err != nil {
				t.Fatal(err)
			}
			if _, err := f.app.WriteChunk(c.ID, t.TempDir(), 0, 0, 0, 0, noProg); err != nil {
				t.Fatal(err)
			}
			os.RemoveAll(f.app.Store.Chunk(c.ID).StagedDir)
			res, err := f.app.RefillStaging(c.ID, u, "", noProg)
			if err != nil || f.app.Store.Chunk(c.ID).EncHash != orig {
				t.Fatalf("refill: %v %v", res, err)
			}
		})
	}
}

// The earlier version built it twice, or refilled it properly: the good copy still refills
// and a good staging is written.
func TestAdoptedEmptied_TwiceAndRefilledByTheOldVersion(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, orig := emptiedByOldVersion(t, k.dir)
			oldBuild(t, f, c)
			if _, err := f.app.RefillStaging(c.ID, f.vol.ID, "", noProg); err != nil {
				t.Fatal(err)
			}
			if f.app.Store.Chunk(c.ID).EncHash != orig {
				t.Fatal("not the original")
			}
			dest := t.TempDir()
			vol := f.app.Store.AddVolume(Volume{Label: "THIRD", Kind: "HDD"})
			if _, err := f.app.WriteChunk(c.ID, dest, 0, 0, 0, vol.ID, noProg); err != nil {
				t.Fatalf("write: %v", err)
			}
			wantVerifies(t, f.app, c.ID, dest)
		})
	}
}

// What counts as the empty build: exactly one member, the file list, of no bytes, under 64 KB.
func TestAdoptedEmptied_WhatIsEmpty(t *testing.T) {
	app, _ := newTestApp(t, nativeTools(t))
	d := t.TempDir()
	mk := func(n string, hs ...*tar.Header) string {
		p := filepath.Join(d, n)
		w, _ := os.Create(p)
		tw := tar.NewWriter(w)
		for _, h := range hs {
			h.ModTime = time.Unix(1, 0)
			tw.WriteHeader(h)
			if h.Size > 0 {
				tw.Write(make([]byte, h.Size))
			}
		}
		tw.Close()
		w.Close()
		return p
	}
	reg := func(n string, s int64) *tar.Header {
		return &tar.Header{Name: n, Typeflag: tar.TypeReg, Size: s, Mode: 0o644}
	}
	dir := func(n string) *tar.Header { return &tar.Header{Name: n, Typeflag: tar.TypeDir, Mode: 0o755} }
	put := func(n string, b []byte) string {
		p := filepath.Join(d, n)
		os.WriteFile(p, b, 0o644)
		return p
	}
	full := mk("full", reg(bagPayloadManifestName, 600), reg("z", 5000))
	fb, _ := os.ReadFile(full)
	zeroed := append([]byte(nil), fb...)
	for i := 0; i < 1024; i++ {
		zeroed[i] = 0
	}
	empty := mk("empty", reg(bagPayloadManifestName, 0))
	eb, _ := os.ReadFile(empty)
	big := mk("big", reg(bagPayloadManifestName, 0))
	bf, _ := os.OpenFile(big, os.O_WRONLY, 0)
	bf.Truncate(64 << 10)
	bf.Close()
	for _, c := range []struct {
		name, path string
		want       emptyVerdict
	}{
		{"the empty build", empty, isEmptyBuild},
		{"folders only", mk("dirs", dir("x/"), dir("x/y/")), notEmptyBuild},
		{"a file list with content", mk("own", reg(bagPayloadManifestName, 100)), notEmptyBuild},
		{"the file list and a zero-length file", mk("zero", reg(bagPayloadManifestName, 0), reg("z", 0)), notEmptyBuild},
		{"a zero-length file", put("nothing", nil), notEmptyBuild},
		{"cut after the header", put("cut", eb[:512]), notEmptyBuild},
		{"cut in a header", put("cut2", eb[:300]), notEmptyBuild},
		{"first blocks zeroed", put("zeroed", zeroed), notEmptyBuild},
		{"a bit flipped in the header", put("flip", append([]byte{eb[0] ^ 1}, eb[1:]...)), notEmptyBuild},
		{"64 KB or more is not read", big, notEmptyBuild},
	} {
		if got, why := app.emptyBuild(c.path, "", false); got != c.want {
			t.Errorf("%s: verdict %d (%s), want %d", c.name, got, why, c.want)
		}
	}
	if got, _ := app.emptyBuild(filepath.Join(d, "missing"), "", false); got != cannotTellBuild {
		t.Errorf("a file that cannot be read: %d", got)
	}
}

// A real adopted package under 64 KB is not called empty, and a payload of 64 KB or more is
// not called empty without a key.
func TestAdoptedEmptied_RealPackagesAreNotEmpty(t *testing.T) {
	for _, k := range adoptedKinds {
		t.Run(k.name, func(t *testing.T) {
			f, c, _ := uncheckedStaged(t, k.dir, false)
			if got, why := f.app.emptyBuild(payloadPathIn(c.StagedDir, c), c.KeyRef, c.Encrypted); got != notEmptyBuild {
				t.Errorf("verdict %d (%s)", got, why)
			}
		})
	}
	app, _ := newTestApp(t, nativeTools(t))
	p := filepath.Join(t.TempDir(), "big.tar.gpg")
	os.WriteFile(p, make([]byte, 70<<10), 0o644)
	if got, _ := app.emptyBuild(p, "no-such-key", true); got != notEmptyBuild {
		t.Errorf("a large payload without a key: %d", got)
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
