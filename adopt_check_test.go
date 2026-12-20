//go:build !guionly

package main

// adopt_check_test.go — an adopted copy earns credit only when its bytes were checked
// against the records made with the package. The packages are the frozen ones, copied
// to a temp folder, so the formats are those older builds really wrote.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	frozenPlainDir    = "testdata/frozen/medium-v8-before-copy-id/drive/archive/FROZEN-PLAIN"
	frozenEncDir      = "testdata/frozen/catalog-v8-packages/medium/FROZEN-SINGLE"
	frozenOldPlainDir = "testdata/frozen/package-plain-tar-gpg/OLDPLAIN-C0001"
	frozenKeys        = "testdata/frozen/catalog-v8-packages/keystore.json"
)

type adoptFix struct {
	t     *testing.T
	app   *App
	coll  *Collection
	vol   *Volume
	mount string
}

// newAdoptFix is an app with an empty catalog, and with the fixtures' keys when asked.
func newAdoptFix(t *testing.T, withKey bool) *adoptFix {
	t.Helper()
	app, _ := newTestApp(t, nativeTools(t))
	f := &adoptFix{t: t, app: app, coll: app.Store.AddCollection("Found"),
		vol: app.Store.AddVolume(Volume{Label: "FOUND-1", Kind: "HDD"}), mount: t.TempDir()}
	if withKey {
		f.keystore(0)
	}
	return f
}

// keystore fills every keystore with wrong keys that open nothing here, then the
// fixtures' own.
func (f *adoptFix) keystore(wrong int) {
	f.t.Helper()
	var ks map[string]any
	if err := json.Unmarshal([]byte(readText(f.t, frozenKeys)), &ks); err != nil {
		f.t.Fatal(err)
	}
	var keys []any
	for i := 0; i < wrong; i++ {
		keys = append(keys, map[string]any{"key_ref": fmt.Sprintf("K-%08X", i), "algorithm": "GPG-AES256",
			"passphrase": fmt.Sprintf("wrong passphrase %d", i), "created_at": "2026-01-01T00:00:00Z"})
	}
	ks["keys"] = append(keys, ks["keys"].([]any)...)
	b, err := json.Marshal(ks)
	if err != nil {
		f.t.Fatal(err)
	}
	cfg, err := f.app.LoadConfig()
	if err != nil {
		f.t.Fatal(err)
	}
	for _, p := range cfg.KeystorePaths {
		if err := os.WriteFile(p, b, 0o600); err != nil {
			f.t.Fatal(err)
		}
	}
}

func readText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeText(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// put copies a package folder onto the medium, without the files drop matches, and
// returns the payload's path.
func (f *adoptFix) put(from string, drop func(string) bool) string {
	f.t.Helper()
	dir := filepath.Join(f.mount, filepath.Base(from))
	copyFolderFiles(f.t, from, dir, func(n string) bool { return drop == nil || !drop(n) })
	for _, ext := range []string{".tar", ".tar.gpg"} {
		if p := filepath.Join(dir, filepath.Base(from)+ext); fileExists(p) {
			return p
		}
	}
	f.t.Fatalf("no payload in %s", from)
	return ""
}

func isAdoptPar2(n string) bool { return strings.HasSuffix(n, ".par2") }
func isManifest(n string) bool  { return strings.Contains(n, ".manifest.json") }
func isNote(n string) bool      { return n == "RESTORE.txt" }
func anyOf(fs ...func(string) bool) func(string) bool {
	return func(n string) bool {
		for _, f := range fs {
			if f(n) {
				return true
			}
		}
		return false
	}
}

var dropRecords = anyOf(isAdoptPar2, isManifest, isNote)

func dropFiles(t *testing.T, dir string, which func(string) bool) {
	t.Helper()
	for _, p := range filesNamed(dir, false, "", "") {
		if which(filepath.Base(p)) {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func treeHashes(t *testing.T, root string) string {
	t.Helper()
	var out strings.Builder
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		h, err := hashFileHex(p)
		fmt.Fprintln(&out, p, h)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// adopt runs an adoption and checks that it wrote nothing to the medium.
func (f *adoptFix) adopt() map[string]any {
	f.t.Helper()
	before := treeHashes(f.t, f.mount)
	res, err := f.app.AdoptMedia(f.mount, f.coll.ID, f.vol.ID, false, noProg)
	if err != nil {
		f.t.Fatalf("adopt: %v", err)
	}
	if before != treeHashes(f.t, f.mount) {
		f.t.Fatal("adopting changed the medium")
	}
	return res
}

func (f *adoptFix) pkg() *Chunk {
	f.t.Helper()
	all := f.app.Store.Chunks(0)
	if len(all) != 1 || len(all[0].Copies) != 1 {
		f.t.Fatalf("want one package with one copy, got %d package(s)", len(all))
	}
	return all[0]
}

// want checks the one payload's state in the summary and the record.
func (f *adoptFix) want(res map[string]any, state string, added bool) {
	f.t.Helper()
	for _, k := range []string{"verified", "not_verified", "damaged"} {
		if want := map[bool]int{true: 1}[k == state]; res[k] != want {
			f.t.Errorf("want %s; the summary says %v", state, res["summary"])
		}
	}
	list := "adopted"
	if !added {
		list = "not_added"
	}
	items := adoptedList(f.t, res, list)
	if len(items) != 1 || items[0]["state"] != state || items[0]["reason"] == "" {
		f.t.Errorf("%s: %v", list, res)
	}
	if !added {
		if n := len(f.app.Store.Chunks(0)); n != 0 {
			f.t.Errorf("%d package(s) were added", n)
		}
		return
	}
	c := f.pkg()
	cp := c.Copies[0]
	if good := state == "verified"; (c.VerifiedCopyCount() == 1) != good || (c.Status == StatusAdoptedVerified) != good || (c.VerifiedAt != nil) != good {
		f.t.Errorf("%s: status %s, %d verified", state, c.Status, c.VerifiedCopyCount())
	}
	if (cp.VerifyOK != nil && !*cp.VerifyOK) != (state == "damaged") || (cp.LastVerifiedAt == nil) != (state == "not_verified") {
		f.t.Errorf("%s: copy %+v", state, cp)
	}
}

// restore restores a package and says whether every file its fixture's manifest lists
// came back right.
func (f *adoptFix) restore(id int, fixture string) (res map[string]any, right bool, err error) {
	f.t.Helper()
	out := f.t.TempDir()
	res, err = f.app.RestoreChunk(id, "", out, nil, noProg)
	if fixture == frozenEncDir {
		return res, err == nil, err // its list is encrypted; gpg checks the payload itself
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(readText(f.t, filepath.Join(fixture, filepath.Base(fixture)+".manifest.json"))), &m); err != nil {
		f.t.Fatal(err)
	}
	right = true
	for _, file := range filesFromManifest(m) {
		h, herr := hashFileHex(filepath.Join(out, filepath.FromSlash(file.RelPath)))
		right = right && herr == nil && h == file.Hash
	}
	return res, right, err
}

func unprovenWarning(res map[string]any) bool {
	w, _ := res["warnings"].([]string)
	return strings.Contains(strings.Join(w, "\n"), "Nothing has shown this copy to be intact")
}

// oldAdoption records a package exactly as adoption did before it checked anything.
func (f *adoptFix) oldAdoption(payload string) *Chunk {
	f.t.Helper()
	h, err := hashFileHex(payload)
	if err != nil {
		f.t.Fatal(err)
	}
	now, ok := time.Now().UTC().Add(-time.Hour), true
	dir := filepath.Dir(payload)
	c, err := f.app.Store.AddChunkErr(Chunk{CollectionID: f.coll.ID, Name: filepath.Base(dir), Status: StatusAdoptedVerified,
		MediaKind: "HDD", EncHash: h, Encrypted: strings.HasSuffix(payload, ".gpg"), HashAlg: "SHA256", Adopted: true,
		WrittenDest: dir, ListingUnknown: true, WrittenAt: &now, VerifiedAt: &now, VerifyOK: &ok,
		Copies: []Copy{{VolumeID: f.vol.ID, Path: dir, WrittenAt: &now, LastVerifiedAt: &now, VerifyOK: &ok, PayloadHash: h}}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.app.Store.AppendVerifyEvent(c, VerifyEvent{At: now, OK: true, Path: payload, Note: "adopt: payload hashed"})
	return f.pkg()
}

// ---- first adoption -----------------------------------------------------------------

func TestAdoptCheck_States(t *testing.T) {
	noPar2 := anyOf(isAdoptPar2, isNote)
	onlyPar2 := anyOf(isManifest, isNote)
	onlyNote := anyOf(isManifest, isAdoptPar2)
	for _, tc := range []struct {
		name, from string
		key        bool
		drop       func(string) bool
		flip       bool
		state      string
		added      bool
		restores   string // "clean", "repaired", "warned" or "refused"
	}{
		{"plain good", frozenPlainDir, false, nil, false, "verified", true, "clean"},
		{"plain damaged", frozenPlainDir, false, nil, true, "damaged", true, "repaired"},
		{"plain, manifest only", frozenPlainDir, false, noPar2, false, "verified", true, "clean"},
		{"plain, manifest only, damaged", frozenPlainDir, false, noPar2, true, "damaged", true, "refused"},
		{"plain, par2 only", frozenPlainDir, false, onlyPar2, false, "verified", true, "clean"},
		{"plain, par2 only, damaged", frozenPlainDir, false, onlyPar2, true, "damaged", false, ""},
		{"plain, RESTORE.txt only", frozenPlainDir, false, onlyNote, false, "verified", true, "clean"},
		{"plain, RESTORE.txt only, damaged", frozenPlainDir, false, onlyNote, true, "damaged", true, "refused"},
		{"plain, no records", frozenPlainDir, false, dropRecords, false, "not_verified", true, "warned"},
		{"plain, no records, changed", frozenPlainDir, false, dropRecords, true, "not_verified", true, ""},
		{"encrypted, key here", frozenEncDir, true, nil, false, "verified", true, "clean"},
		{"encrypted, key here, damaged", frozenEncDir, true, nil, true, "damaged", true, "repaired"},
		{"encrypted, key here, manifest only", frozenEncDir, true, noPar2, false, "verified", true, "clean"},
		{"encrypted, no key", frozenEncDir, false, nil, false, "verified", true, ""},
		{"encrypted, no key, damaged", frozenEncDir, false, nil, true, "damaged", true, ""},
		{"encrypted, no key, RESTORE.txt only", frozenEncDir, false, onlyNote, false, "verified", true, ""},
		{"encrypted, no key, manifest only", frozenEncDir, false, noPar2, false, "not_verified", true, ""},
		{"old plain .tar.gpg", frozenOldPlainDir, false, nil, false, "verified", true, "clean"},
		{"old plain .tar.gpg, damaged", frozenOldPlainDir, false, nil, true, "damaged", true, "repaired"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdoptFix(t, tc.key)
			payload := f.put(tc.from, tc.drop)
			good, err := hashFileHex(payload)
			if err != nil {
				t.Fatal(err)
			}
			if tc.flip {
				flipByte(t, payload)
			}
			f.want(f.adopt(), tc.state, tc.added)
			if !tc.added {
				return
			}
			if c := f.pkg(); tc.state == "damaged" && c.EncHash != good {
				t.Error("a damaged package is not recorded under its true hash")
			} else if c.Encrypted != (tc.from == frozenEncDir) {
				t.Errorf("encrypted: %v", c.Encrypted)
			}
			res, right, err := f.restore(f.pkg().ID, tc.from)
			switch tc.restores {
			case "refused":
				if err == nil || !strings.Contains(err.Error(), "by hand") {
					t.Errorf("restore: %v %v", res, err)
				}
			case "clean", "repaired", "warned":
				if err != nil || !right || res["repaired"] != (tc.restores == "repaired") || unprovenWarning(res) != (tc.restores == "warned") {
					t.Errorf("want a %s restore: right=%v %v %v", tc.restores, right, res, err)
				}
			}
			// A second run changes nothing.
			was := f.pkg().Copies[0]
			if again := f.adopt(); len(adoptedList(t, again, "adopted")) != 0 || fmt.Sprint(f.pkg().Copies[0]) != fmt.Sprint(was) {
				t.Errorf("adopting again changed the record: %v", again)
			}
			r, err := f.app.VerifyChunk(f.pkg().ID, "")
			if err != nil {
				t.Fatal(err)
			}
			if (f.pkg().VerifiedCopyCount() == 1) != (tc.state == "verified") || (r["verify_ok"] == false) != (tc.state == "damaged") {
				t.Errorf("verify after %s: %v", tc.state, r)
			}
			if reason, _ := r["reason"].(string); (reason == "") != (tc.state == "verified") {
				t.Errorf("verify's reason after %s: %q", tc.state, reason)
			}
		})
	}
}

// A hand-decrypted tar beside its encrypted package is another file: no record there is
// about it, and it changes nothing of the package.
func TestAdoptCheck_HandDecryptedTarBeside(t *testing.T) {
	for _, after := range []bool{false, true} {
		f := newAdoptFix(t, true)
		payload := f.put(frozenEncDir, nil)
		if after {
			f.want(f.adopt(), "verified", true)
		}
		ks := f.app.adoptKeyRefs(true)
		for _, ref := range ks {
			pass, err := f.app.Passphrase(ref)
			if err != nil {
				t.Fatal(err)
			}
			if plain, err := gpgDecryptToMem(nativeTools(t)["gpg"], pass, payload); err == nil {
				writeText(t, strings.TrimSuffix(payload, ".gpg"), string(plain))
			}
		}
		res := f.adopt()
		if res["damaged"] != 0 {
			t.Errorf("after=%v: damage was reported: %v", after, res["summary"])
		}
		all := f.app.Store.Chunks(0)
		if len(all) != 2 {
			t.Fatalf("after=%v: %d packages", after, len(all))
		}
		for _, c := range all {
			if c.Encrypted && (c.VerifiedCopyCount() != 1 || c.KeyRef == "") || !c.Encrypted && c.VerifiedCopyCount() != 0 {
				t.Errorf("after=%v: encrypted=%v key=%q verified=%d", after, c.Encrypted, c.KeyRef, c.VerifiedCopyCount())
			}
			if _, _, err := f.restore(c.ID, frozenEncDir); err != nil {
				t.Errorf("after=%v: restore, encrypted=%v: %v", after, c.Encrypted, err)
			}
		}
	}
}

// Records that disagree settle nothing, whichever one the payload matches, and Verify
// says the same as adoption.
func TestAdoptCheck_RecordsThatDisagree(t *testing.T) {
	for _, which := range []string{"manifest", "RESTORE.txt", "payload and manifest changed", "private manifest"} {
		t.Run(which, func(t *testing.T) {
			f := newAdoptFix(t, true)
			from := frozenPlainDir
			if which == "private manifest" {
				from = frozenEncDir
			}
			payload := f.put(from, nil)
			dir := filepath.Dir(payload)
			h, err := hashFileHex(payload)
			if err != nil {
				t.Fatal(err)
			}
			swap := func(name, to string) {
				p := filepath.Join(dir, name)
				writeText(t, p, strings.ReplaceAll(readText(t, p), h, to))
			}
			switch which {
			case "manifest":
				swap("FROZEN-PLAIN.manifest.json", strings.Repeat("ab", 32))
			case "RESTORE.txt":
				swap("RESTORE.txt", strings.Repeat("ab", 32))
			case "payload and manifest changed":
				flipByte(t, payload)
				now, err := hashFileHex(payload)
				if err != nil {
					t.Fatal(err)
				}
				swap("FROZEN-PLAIN.manifest.json", now)
			case "private manifest":
				dropFiles(t, dir, anyOf(isNote, isAdoptPar2))
				flipByte(t, payload)
				if err := runPar2Create(nativeTools(t)["par2"], "", 5, payload+".par2", payload); err != nil {
					t.Fatal(err)
				}
			}
			f.want(f.adopt(), "not_verified", true)
			if r, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil || f.pkg().VerifiedCopyCount() != 0 || !strings.Contains(fmt.Sprint(r["reason"]), "disagree") {
				t.Errorf("verify: %v %v", r, err)
			}
			if which == "manifest" || which == "RESTORE.txt" { // the data is good, and must come back
				if res, right, err := f.restore(f.pkg().ID, from); err != nil || !right {
					t.Errorf("restore: right=%v %v %v", right, res, err)
				}
			}
		})
	}
}

// One wrong digit in the only record: good data does not match it. The user is told how
// to get it back.
func TestAdoptCheck_OneWrongRecordNamesTheWayOn(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, anyOf(isAdoptPar2, isNote))
	h, err := hashFileHex(payload)
	if err != nil {
		t.Fatal(err)
	}
	man := filepath.Join(filepath.Dir(payload), "FROZEN-PLAIN.manifest.json")
	writeText(t, man, strings.ReplaceAll(readText(t, man), h, "0"+h[1:]))
	res := f.adopt()
	f.want(res, "damaged", true)
	if s := fmt.Sprint(res); !strings.Contains(s, "by hand") {
		t.Errorf("no way on: %s", s)
	}
	if _, _, err := f.restore(f.pkg().ID, frozenPlainDir); err == nil || !strings.Contains(err.Error(), "by hand") {
		t.Errorf("the refusal names no way on: %v", err)
	}
}

// Par2 files of two builds: nothing is restored as another build's content.
func TestAdoptCheck_Par2FilesOfTwoBuilds(t *testing.T) {
	for _, manifest := range []bool{true, false} {
		f := newAdoptFix(t, false)
		drop := anyOf(isManifest, isNote)
		if manifest {
			drop = nil
		}
		payload := f.put(frozenPlainDir, drop)
		other := filepath.Join(t.TempDir(), filepath.Base(payload))
		b := []byte(readText(t, payload))
		b[12000] ^= 1
		writeText(t, other, string(b))
		if err := runPar2Create(nativeTools(t)["par2"], "", 10, other+".par2", other); err != nil {
			t.Fatal(err)
		}
		writeText(t, payload+".par2", readText(t, other+".par2"))
		for _, p := range filesNamed(filepath.Dir(other), false, "", ".par2") {
			if strings.Contains(p, ".vol") {
				writeText(t, payload+".vol000+191.par2", readText(t, p))
			}
		}
		flipByte(t, payload)
		res := f.adopt()
		f.want(res, "damaged", manifest)
		if !strings.Contains(fmt.Sprint(res), "more than one build") {
			t.Errorf("the reason: %v", res)
		}
		if p := f.app.proveAdopted(payload, payloadSums{MD5: "a"}, adoptNote{}, []adoptPar2Entry{{MD5: "a"}, {MD5: "b"}}, nil, nil, nil); strings.Contains(p.Reason, "checksum") || !strings.Contains(p.Reason, "more than one build") {
			t.Errorf("a payload that matches one build's set: %s", p.Reason)
		}
		if manifest {
			if res, right, err := f.restore(f.pkg().ID, frozenPlainDir); err == nil && !right {
				t.Errorf("restored another build's content: %v", res)
			}
		}
	}
}

// Damage found by par2 alone gives the steps to repair a copy, and they work.
func TestAdoptCheck_Par2OnlyRepairSteps(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, dropRecords)
	set := strings.TrimSuffix(payload, ".tar") + ".par2"
	if err := runPar2Create(nativeTools(t)["par2"], "", 10, set, payload); err != nil {
		t.Fatal(err)
	}
	flipByte(t, payload)
	res := f.adopt()
	f.want(res, "damaged", false)
	if !strings.Contains(fmt.Sprint(res), "par2 repair FROZEN-PLAIN.par2") {
		t.Errorf("no steps: %v", res)
	}
	from := filepath.Dir(payload)
	f.mount = t.TempDir()
	to := filepath.Join(f.mount, "FROZEN-PLAIN")
	copyFolderFiles(t, from, to, func(string) bool { return true })
	if err := run(nativeTools(t)["par2"], "", "repair", filepath.Join(to, "FROZEN-PLAIN.par2")); err != nil {
		t.Fatal(err)
	}
	f.want(f.adopt(), "verified", true)
	if res, right, err := f.restore(f.pkg().ID, frozenPlainDir); err != nil || !right {
		t.Errorf("restore: right=%v %v %v", right, res, err)
	}
}

// A private package whose key nothing names opens with the 13th key here, and the one
// RESTORE.txt names is tried first.
func TestAdoptCheck_EveryKeyIsTriedTheNamedOneFirst(t *testing.T) {
	for _, named := range []bool{false, true} {
		f := newAdoptFix(t, false)
		f.keystore(12)
		drop := isNote
		if named {
			drop = nil
		}
		f.put(frozenEncDir, drop)
		tried := 0
		if _, err := f.app.AdoptMedia(f.mount, f.coll.ID, f.vol.ID, false, func(_ float64, m string) {
			if strings.Contains(m, "trying key") {
				tried++
			}
		}); err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int{true: 1, false: 13}[named]; tried != want {
			t.Errorf("named=%v: tried %d keys, want %d", named, tried, want)
		}
		if c := f.pkg(); c.KeyRef == "" || c.ListingUnknown || c.VerifiedCopyCount() != 1 {
			t.Errorf("named=%v: key %q, listing unknown %v", named, c.KeyRef, c.ListingUnknown)
		}
		if _, _, err := f.restore(f.pkg().ID, frozenEncDir); err != nil {
			t.Errorf("named=%v: restore: %v", named, err)
		}
		// Verify of an older adoption settles it by par2, and tries only the key on record.
		g := newAdoptFix(t, false)
		g.keystore(12)
		old := g.oldAdoption(g.put(frozenEncDir, isNote))
		old.KeyRef = f.pkg().KeyRef
		g.app.Store.UpdateChunk(old)
		tried = 0
		if _, err := g.app.VerifyCampaign(g.mount, VerifyB, func(_ float64, m string) {
			if strings.Contains(m, "trying key") {
				tried++
			}
		}); err != nil || tried != 1 || g.pkg().VerifiedCopyCount() != 1 {
			t.Errorf("verify tried %d keys: %v", tried, err)
		}
	}
}

// ---- payloads already on record -------------------------------------------------------

// A copy that changes is reported, its record is not touched, and Verify finds it.
func TestAdoptCheck_ChangedSinceAdopted(t *testing.T) {
	for _, drop := range []func(string) bool{nil, anyOf(isManifest, isNote), dropRecords} {
		f := newAdoptFix(t, false)
		payload := f.put(frozenPlainDir, nil)
		f.want(f.adopt(), "verified", true)
		if drop != nil {
			dropFiles(t, filepath.Dir(payload), drop)
		}
		flipByte(t, payload)
		was := fmt.Sprint(*f.pkg())
		res := f.adopt()
		if fmt.Sprint(*f.pkg()) != was {
			t.Error("adopting again changed the record")
		}
		if s := fmt.Sprint(res["skipped_duplicate"]); !strings.Contains(s, "differs from the copy on record") || !strings.Contains(s, "Verify the medium") {
			t.Errorf("the change was not reported: %v", res)
		}
		if r, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil || r["verify_ok"] != false || f.pkg().VerifiedCopyCount() != 0 {
			t.Errorf("verify: %v %v", r, err)
		}
	}
}

// A hand-made tar with no records is replaced by a newer one. It is never called
// damaged, and the newer one can be adopted and restored.
func TestAdoptCheck_HandMadeTarReplaced(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, dropRecords)
	f.want(f.adopt(), "not_verified", true)
	old := f.pkg().ID
	writeText(t, payload, readText(t, filepath.Join(frozenOldPlainDir, "OLDPLAIN-C0001.tar.gpg")))
	r, err := f.app.VerifyChunk(old, "")
	if err != nil || !strings.Contains(fmt.Sprint(r["reason"]), "nothing recorded when it was made says which is right") {
		t.Errorf("verify: %v %v", r, err)
	}
	res := f.adopt()
	if strings.Contains(fmt.Sprint(res["adopted"], res["skipped_duplicate"]), "damaged") || res["damaged"] != 0 || len(f.app.Store.Chunks(0)) != 2 {
		t.Fatalf("adopting the newer tar: %v", res)
	}
	newer := f.app.Store.Chunks(0)[1].ID
	if res, right, err := f.restore(newer, frozenOldPlainDir); err != nil || !right || !unprovenWarning(res) {
		t.Errorf("restore: right=%v %v %v", right, res, err)
	}
}

// Packages adopted before the check keep their record until the user verifies them, and
// Verify, in both forms, then says what lost its credit, why and what to do.
func TestAdoptCheck_VerifyOfAnOlderAdoption(t *testing.T) {
	for _, tc := range []struct {
		name         string
		drop         func(string) bool
		flip         bool
		ok, credited bool
		says         string
	}{
		{"good", nil, false, true, true, ""},
		{"damaged", nil, true, false, false, "does not match the hash in its manifest"},
		{"damaged, par2 only", anyOf(isManifest, isNote), true, false, false, "par2 repair"},
		{"no records", dropRecords, false, true, false, "Package its files again"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, campaign := range []bool{false, true} {
				f := newAdoptFix(t, false)
				payload := f.put(frozenPlainDir, tc.drop)
				if tc.flip {
					flipByte(t, payload)
				}
				f.oldAdoption(payload)
				f.adopt()
				if f.pkg().VerifiedCopyCount() != 1 {
					t.Fatal("adopting again changed an older record")
				}
				var row map[string]any
				var err error
				if campaign {
					var r map[string]any
					if r, err = f.app.VerifyCampaign(f.mount, VerifyB, noProg); err == nil {
						row = r["results"].([]map[string]any)[0]
					}
				} else if row, err = f.app.VerifyChunk(f.pkg().ID, ""); err == nil {
					row["ok"] = row["verify_ok"]
				}
				if err != nil {
					t.Fatal(err)
				}
				if row["ok"] != tc.ok || (f.pkg().VerifiedCopyCount() == 1) != tc.credited || (row["reason"] == "") != (tc.says == "") || !strings.Contains(fmt.Sprint(row["reason"]), tc.says) {
					t.Errorf("campaign=%v: %v", campaign, row)
				}
				// Where par2 can repair it, an older adoption still restores right.
				if res, right, err := f.restore(f.pkg().ID, frozenPlainDir); err != nil || !right {
					t.Errorf("restore: right=%v %v %v", right, res, err)
				}
			}
		})
	}
}

// Once proven, a copy verifies by its recorded hash, with its records gone too.
func TestAdoptCheck_ProofOutlivesTheRecords(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, nil)
	f.adopt()
	dropFiles(t, filepath.Dir(payload), dropRecords)
	wantVerifies(t, f.app, f.pkg().ID, "")
	if res, right, err := f.restore(f.pkg().ID, frozenPlainDir); err != nil || !right || unprovenWarning(res) {
		t.Errorf("restore: right=%v %v %v", right, res, err)
	}
	h := strings.Repeat("ab", 32)
	for note, want := range map[string]bool{
		"adopt · it matches · " + provenMark(h): true,
		"adopt · " + provenMark(h) + "00":       false,
		"adopt · it is un" + provenMark(h):      false,
	} {
		if got := adoptionProven(&Chunk{VerifyEvents: []VerifyEvent{{OK: true, Note: note}}}, h); got != want {
			t.Errorf("%q: %v", note, got)
		}
	}
}

// anotherBuildsPar2 replaces the par2 set with one made over content that differs at
// one byte.
func anotherBuildsPar2(t *testing.T, payload string, at int) {
	t.Helper()
	good := readText(t, payload)
	b := []byte(good)
	b[at] ^= 0xff
	writeText(t, payload, string(b))
	dropFiles(t, filepath.Dir(payload), isAdoptPar2)
	if err := runPar2Create(nativeTools(t)["par2"], "", 10, payload+".par2", payload); err != nil {
		t.Fatal(err)
	}
	writeText(t, payload, good)
}

// A par2 set made over damage passes, and proves nothing: the restore warns, before and
// after Verify has said that the records disagree.
func TestAdoptCheck_Par2MadeOverDamageWarns(t *testing.T) {
	for _, old := range []bool{false, true} {
		f := newAdoptFix(t, false)
		payload := f.put(frozenPlainDir, nil)
		anotherBuildsPar2(t, payload, 12000)
		b := []byte(readText(t, payload))
		b[12000] ^= 0xff
		writeText(t, payload, string(b))
		if old {
			f.oldAdoption(payload)
		} else {
			f.want(f.adopt(), "not_verified", true)
		}
		for i := 0; i < 2; i++ {
			if res, _, err := f.restore(f.pkg().ID, frozenPlainDir); err != nil || !unprovenWarning(res) {
				t.Errorf("old=%v: no warning: %v %v", old, res, err)
			}
			if _, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// For an older adoption the manifest or RESTORE.txt says whether the payload or what
// par2 makes of it is the right one. With neither, the restore warns.
func TestAdoptCheck_OlderAdoptionRestoresWhatItsRecordsName(t *testing.T) {
	both := anyOf(isManifest, isNote)
	for _, tc := range []struct {
		name            string
		drop            func(string) bool
		stale           bool // another build's par2 set, beside a good payload
		right, repaired bool
		warns           bool
	}{
		{"another build's par2", nil, true, true, false, false},
		{"another build's par2, manifest only", isNote, true, true, false, false},
		{"another build's par2, RESTORE.txt only", isManifest, true, true, false, false},
		{"another build's par2, no hash", both, true, false, true, true},
		{"damaged", nil, false, true, true, false},
		{"damaged, no hash", both, false, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdoptFix(t, false)
			payload := f.put(frozenPlainDir, tc.drop)
			if tc.stale {
				anotherBuildsPar2(t, payload, 12000)
			} else {
				flipByte(t, payload)
			}
			f.oldAdoption(payload)
			for i := 0; i < 2; i++ {
				res, right, err := f.restore(f.pkg().ID, frozenPlainDir)
				if err != nil || right != tc.right || res["repaired"] != tc.repaired || unprovenWarning(res) != tc.warns {
					t.Errorf("run %d: right=%v %v %v", i, right, res, err)
				}
				if _, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// rewriteManifest changes a package's plain manifest; nil removes an entry.
func rewriteManifest(t *testing.T, payload string, with map[string]any) {
	t.Helper()
	p := filepath.Join(filepath.Dir(payload), filepath.Base(filepath.Dir(payload))+".manifest.json")
	var m map[string]any
	if err := json.Unmarshal([]byte(readText(t, p)), &m); err != nil {
		t.Fatal(err)
	}
	for k, v := range with {
		if m[k] = v; v == nil {
			delete(m, k)
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	writeText(t, p, string(b))
}

// othersPackage turns the package in payload's folder into another one of the same name:
// its own content, par2 set, manifest and, if there is one, RESTORE.txt.
func othersPackage(t *testing.T, payload string) {
	t.Helper()
	ours, err := hashFileHex(payload)
	if err != nil {
		t.Fatal(err)
	}
	anotherBuildsPar2(t, payload, 9000)
	b := []byte(readText(t, payload))
	b[9000] ^= 0xff
	writeText(t, payload, string(b))
	theirs, err := hashFileHex(payload)
	if err != nil {
		t.Fatal(err)
	}
	if note := filepath.Join(filepath.Dir(payload), "RESTORE.txt"); fileExists(note) {
		writeText(t, note, strings.ReplaceAll(readText(t, note), ours, theirs))
	}
	rewriteManifest(t, payload, map[string]any{"ciphertext_hash": theirs, "tar_hash": theirs})
}

// Records that agree with the data beside them may be another package's. A restore from
// them is never a clean success.
func TestAdoptCheck_AnotherPackagesRecords(t *testing.T) {
	older := func(f *adoptFix, payload string, tarHash bool) *Chunk {
		c := f.oldAdoption(payload)
		c.Encrypted = false
		if tarHash {
			c.TarHash = c.EncHash
		}
		f.app.Store.UpdateChunk(c)
		return c
	}
	never := func(t *testing.T, f *adoptFix, id int) {
		t.Helper()
		res, err := f.app.RestoreChunk(id, f.mount, f.t.TempDir(), nil, noProg)
		if err == nil && !unprovenWarning(res) {
			t.Errorf("another package's data restored as a clean success: %v", res)
		}
	}
	for _, kind := range []string{"new", "older", "older, tar hash on record"} {
		for _, mode := range []string{"intact", "damaged", "another build's par2", "damaged, RESTORE.txt only", "no par2"} {
			t.Run("same name on another drive, "+kind+", "+mode, func(t *testing.T) {
				f := newAdoptFix(t, false)
				payload := f.put(frozenPlainDir, nil)
				if kind == "new" {
					f.adopt()
				} else {
					older(f, payload, kind != "older")
				}
				f.mount = t.TempDir()
				other := f.put(frozenPlainDir, nil)
				othersPackage(t, other)
				switch mode {
				case "damaged":
					flipByte(t, other)
				case "damaged, RESTORE.txt only":
					flipByte(t, other)
					dropFiles(t, filepath.Dir(other), isManifest)
				case "another build's par2":
					anotherBuildsPar2(t, other, 12000)
				case "no par2":
					dropFiles(t, filepath.Dir(other), isAdoptPar2)
				}
				never(t, f, f.pkg().ID)
			})
		}
		for _, file := range []any{nil, "ours", "OTHER-0007.tar"} {
			for _, damaged := range []bool{false, true} {
				t.Run(fmt.Sprintf("another's manifest under this name, %s, payload_file %v, damaged %v", kind, file, damaged), func(t *testing.T) {
					f := newAdoptFix(t, false)
					payload := f.put(frozenOldPlainDir, isNote) // early manifests name no file
					if kind == "new" {
						f.adopt()
					} else {
						older(f, payload, kind != "older")
					}
					othersPackage(t, payload)
					if file == "ours" {
						file = filepath.Base(payload)
					}
					rewriteManifest(t, payload, map[string]any{"name": "OTHER-0007", "payload_file": file})
					if damaged {
						flipByte(t, payload)
					}
					never(t, f, f.pkg().ID)
					if r, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil || r["verify_ok"] != false || f.pkg().VerifiedCopyCount() != 0 {
						t.Errorf("verify: %v %v", r, err)
					}
				})
			}
		}
	}
	t.Run("only the payload is ours", func(t *testing.T) {
		f := newAdoptFix(t, false)
		payload := f.put(frozenPlainDir, nil)
		good := readText(t, payload)
		c := older(f, payload, true)
		othersPackage(t, payload)
		writeText(t, payload, good)
		never(t, f, c.ID)
	})
	t.Run("a fresh adoption does not believe it", func(t *testing.T) {
		f := newAdoptFix(t, false)
		payload := f.put(frozenOldPlainDir, anyOf(isNote, isAdoptPar2))
		rewriteManifest(t, payload, map[string]any{"name": "OTHER-0007"})
		f.want(f.adopt(), "not_verified", true)
	})

	// What is this package's own stays a clean success, whether or not its tar hash is on
	// record, and also when it changed since it was adopted if that hash is.
	for _, from := range []string{frozenPlainDir, frozenOldPlainDir} {
		for _, mode := range []string{"good", "damaged when adopted", "another build's par2", "damaged since", "damaged when adopted, more since"} {
			for _, tarHash := range []bool{true, false} {
				if !tarHash && strings.Contains(mode, "more since") {
					continue // nothing ties the folder to the record
				}
				t.Run(fmt.Sprintf("%s, %s, tar hash %v", filepath.Base(from), mode, tarHash), func(t *testing.T) {
					f := newAdoptFix(t, false)
					payload := f.put(from, nil)
					good, err := hashFileHex(payload)
					if err != nil {
						t.Fatal(err)
					}
					if strings.HasPrefix(mode, "damaged when") {
						flipByte(t, payload)
					}
					c := older(f, payload, false)
					if tarHash {
						c.TarHash = good
						f.app.Store.UpdateChunk(c)
					}
					switch mode {
					case "damaged since":
						flipByte(t, payload)
					case "damaged when adopted, more since":
						b := []byte(readText(t, payload))
						b[3000] ^= 1
						writeText(t, payload, string(b))
					case "another build's par2":
						anotherBuildsPar2(t, payload, 12000)
					}
					res, right, err := f.restore(c.ID, from)
					if err != nil || !right || unprovenWarning(res) {
						t.Errorf("right=%v %v %v", right, res, err)
					}
				})
			}
		}
	}
}

// The key of another build's manifest is not recorded: the right manifest, put back,
// still gives the right one.
func TestAdoptCheck_KeyOfAnotherBuildsManifest(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenEncDir, dropRecords)
	f.oldAdoption(payload)
	f.keystore(1)
	man, pass := filepath.Join(filepath.Dir(payload), "FROZEN-SINGLE.manifest.json"), filepath.Join(t.TempDir(), "pass")
	writeText(t, pass, "wrong passphrase 0")
	writeText(t, man, `{"name":"FROZEN-SINGLE","encrypted":true,"payload_file":"FROZEN-SINGLE.tar.gpg","ciphertext_hash":"`+strings.Repeat("ab", 32)+`"}`)
	if err := run(nativeTools(t)["gpg"], "", "--batch", "--yes", "--pinentry-mode", "loopback", "--passphrase-file", pass, "-c", "-o", man+".gpg", man); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(man); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil || f.pkg().KeyRef != "" {
		t.Errorf("another build's key was recorded: %q %v", f.pkg().KeyRef, err)
	}
	copyFolderFiles(t, frozenEncDir, filepath.Dir(payload), isManifest)
	if _, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.restore(f.pkg().ID, frozenEncDir); err != nil || f.pkg().VerifiedCopyCount() != 1 {
		t.Errorf("with its own manifest: %v, %d verified", err, f.pkg().VerifiedCopyCount())
	}
}

// An early plain package that an older version recorded as encrypted cannot be restored
// in the app, so Verify does not say that it can.
func TestAdoptCheck_EarlyPlainRecordedAsEncrypted(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenOldPlainDir, nil)
	flipByte(t, payload)
	f.oldAdoption(payload)
	r, err := f.app.VerifyChunk(f.pkg().ID, "")
	if s := fmt.Sprint(r["reason"]); err != nil || strings.Contains(s, "Restoring it repairs") || !strings.Contains(s, "by hand") {
		t.Errorf("%s %v", s, err)
	}
}

// With no key on record a restore stops, so Verify does not offer one for damaged data.
func TestAdoptCheck_DamagedWithNoKeyOnRecord(t *testing.T) {
	f := newAdoptFix(t, true)
	payload := f.put(frozenEncDir, nil)
	flipByte(t, payload)
	f.oldAdoption(payload)
	r, err := f.app.VerifyChunk(f.pkg().ID, "")
	if s := fmt.Sprint(r["reason"]); err != nil || strings.Contains(s, "Restoring it repairs") || !strings.Contains(s, "No key is on record") || !strings.Contains(s, "by hand") {
		t.Errorf("%s %v", s, err)
	}
}

// With no par2 set, an older adoption that Verify found damaged restores what there is
// and says it is damaged.
func TestAdoptCheck_KnownDamageIsNamedOnRestore(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, isAdoptPar2)
	flipByte(t, payload)
	f.oldAdoption(payload)
	if _, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil {
		t.Fatal(err)
	}
	if res, _, err := f.restore(f.pkg().ID, frozenPlainDir); err != nil || !strings.Contains(fmt.Sprint(res["warnings"]), "found this copy damaged") {
		t.Errorf("restore: %v %v", res, err)
	}
	if s := fmt.Sprint(f.adopt()["skipped_duplicate"]); !strings.Contains(s, "last check found it damaged") {
		t.Errorf("adopting again: %s", s)
	}
}

// moved gives the drive another mount path.
func (f *adoptFix) moved(to string) {
	f.t.Helper()
	if err := os.Rename(f.mount, to); err != nil {
		f.t.Fatal(err)
	}
	f.mount = to
}

// A damaged copy loses its credit when the drive has another letter too. A drive that
// cannot be told to be the one on record changes nothing, and the steps given work.
func TestAdoptCheck_DamagedCopyOnAMovedDrive(t *testing.T) {
	wasP, wasS := partitionIDAt, driveSerialAt
	defer func() { partitionIDAt, driveSerialAt = wasP, wasS }()
	partitionIDAt = func(string) string { return "gpt:one" }
	driveSerialAt = func(string) string { return "SER1" }
	for _, known := range []bool{true, false} {
		for _, campaign := range []bool{true, false} {
			f := newAdoptFix(t, false)
			if known {
				f.vol = f.app.Store.AddVolume(Volume{Label: "FOUND-9", Kind: "HDD", Serial: "SER1", PartitionID: "gpt:one"})
			}
			payload := f.put(frozenPlainDir, nil)
			flipByte(t, payload)
			f.oldAdoption(payload)
			was := f.mount
			f.moved(filepath.Join(t.TempDir(), "new"))
			check := func() string {
				if campaign {
					r, err := f.app.VerifyCampaign(f.mount, VerifyB, noProg)
					if err != nil {
						t.Fatal(err)
					}
					return fmt.Sprint(r["results"].([]map[string]any)[0]["reason"])
				}
				r, err := f.app.VerifyChunk(f.pkg().ID, f.mount)
				if err != nil {
					t.Fatal(err)
				}
				return fmt.Sprint(r["reason"])
			}
			reason := check()
			if !strings.Contains(reason, "does not match the hash in its manifest") {
				t.Errorf("known=%v: %s", known, reason)
			}
			if !known {
				if !strings.Contains(reason, filepath.Join(was, "FROZEN-PLAIN")) || f.pkg().VerifiedCopyCount() != 1 {
					t.Errorf("no way on, or the record changed: %s", reason)
				}
				f.moved(was)
				check()
			}
			c := f.pkg()
			if c.VerifiedCopyCount() != 0 || c.Copies[0].VerifyOK == nil || *c.Copies[0].VerifyOK || !c.Copies[0].Repairable ||
				normPath(c.Copies[0].Path) != normPath(filepath.Join(f.mount, "FROZEN-PLAIN")) {
				t.Errorf("known=%v campaign=%v: the damaged copy kept its credit: %+v", known, campaign, c.Copies[0])
			}
		}
	}

	// A good one already proven, on a drive nothing identifies, is told the same.
	g := newAdoptFix(t, false)
	g.put(frozenPlainDir, nil)
	g.vol = g.app.Store.AddVolume(Volume{Label: "FOUND-3", Kind: "NETWORK"})
	partitionIDAt, driveSerialAt = func(string) string { return "" }, func(string) string { return "" }
	g.adopt()
	was := g.mount
	g.moved(filepath.Join(t.TempDir(), "new"))
	r, err := g.app.VerifyCampaign(g.mount, VerifyB, noProg)
	if err != nil || !strings.Contains(fmt.Sprint(r["results"]), "at "+filepath.Join(was, "FROZEN-PLAIN")+" again") {
		t.Errorf("a proven copy on a moved drive: %v %v", r, err)
	}

	// The same read of a package Obelisk wrote still changes no copy.
	f := newAdoptFix(t, false)
	v, ok, h := f.app.Store.AddVolume(Volume{Label: "OWN", Kind: "HDD", Serial: "SER1", PartitionID: "gpt:one"}), true, strings.Repeat("ab", 32)
	c, err := f.app.Store.AddChunkErr(Chunk{CollectionID: f.coll.ID, Name: "OWN-1", EncHash: h,
		Copies: []Copy{{VolumeID: v.ID, Path: filepath.Join(f.mount, "a", "OWN-1"), VerifyOK: &ok, PayloadHash: h}}})
	if err != nil {
		t.Fatal(err)
	}
	at := CopyAt{Path: filepath.Join(f.mount, "b", "OWN-1"), Serial: "SER1", Partition: "gpt:one", Hash: h}
	if n, why := f.app.Store.CreditPackageCheck(c, at, false, false); n != 0 || why != "no copy on record was read here" || c.VerifiedCopyCount() != 1 {
		t.Errorf("a package Obelisk wrote: %d %q, %d verified", n, why, c.VerifiedCopyCount())
	}
}

// A damaged copy on a second drive has no record to update, and is not told it has.
func TestAdoptCheck_DamagedCopyOnASecondDrive(t *testing.T) {
	f := newAdoptFix(t, false)
	f.put(frozenPlainDir, nil)
	f.want(f.adopt(), "verified", true)
	f.vol = f.app.Store.AddVolume(Volume{Label: "FOUND-2", Kind: "HDD"})
	f.mount = t.TempDir()
	flipByte(t, f.put(frozenPlainDir, nil))
	if s := fmt.Sprint(f.adopt()["skipped_duplicate"]); strings.Contains(s, "Verify the medium") || !strings.Contains(s, "has no copy on record on this drive") {
		t.Errorf("adopting the second drive: %s", s)
	}
	if f.pkg().VerifiedCopyCount() != 1 {
		t.Error("the first drive's copy lost its credit")
	}
}

// A package adopted without its key can be restored once the keystore is connected and
// the package verified.
func TestAdoptCheck_KeyFoundLater(t *testing.T) {
	for name, drop := range map[string]func(string) bool{
		"all": nil, "manifest only": anyOf(isAdoptPar2, isNote), "manifest and par2": isNote, "manifest and RESTORE.txt": isAdoptPar2,
	} {
		for _, old := range []bool{false, true} {
			f := newAdoptFix(t, false)
			payload := f.put(frozenEncDir, drop)
			if old {
				f.oldAdoption(payload)
			} else if res := f.adopt(); name == "manifest only" {
				f.want(res, "not_verified", true)
				if s := fmt.Sprint(res); !strings.Contains(s, "Connect the keystore that holds its key") || strings.Contains(s, "put them back") {
					t.Errorf("the next step: %s", s)
				}
			}
			f.keystore(0)
			if r, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil || f.pkg().VerifiedCopyCount() != 1 || f.pkg().KeyRef == "" || f.pkg().Copies[0].KeyRef != f.pkg().KeyRef {
				t.Errorf("%s, old=%v: key %q: %v %v", name, old, f.pkg().KeyRef, r, err)
			}
			if _, _, err := f.restore(f.pkg().ID, frozenEncDir); err != nil {
				t.Errorf("%s, old=%v: restore: %v", name, old, err)
			}
		}
	}
}

// ---- packages Obelisk wrote -------------------------------------------------------------

// nativePackageResults is what Verify, Verify a medium and Restore said of packages
// Obelisk wrote, before adoption checked anything. It was recorded by running this test on
// that code.
const nativePackageResults = "testdata/native-package-results.txt"

func TestAdoptCheck_NativeUnchanged(t *testing.T) {
	var out strings.Builder
	for _, src := range []string{frozenPlainDir, frozenEncDir} {
		for _, mode := range []string{"good", "flipped", "no par2", "no par2, flipped", "no manifest", "note changed", "cut short"} {
			f := newAdoptFix(t, true)
			p := f.put(src, nil)
			dir := filepath.Dir(p)
			h, err := hashFileHex(p)
			if err != nil {
				t.Fatal(err)
			}
			side := map[string]string{}
			for _, q := range filesNamed(dir, false, "", "") {
				if b := filepath.Base(q); isNote(b) || isManifest(b) {
					if side[b], err = hashFileHex(q); err != nil {
						t.Fatal(err)
					}
				}
			}
			ok := true
			c, err := f.app.Store.AddChunkErr(Chunk{CollectionID: f.coll.ID, Name: filepath.Base(dir), Status: "VERIFIED", MediaKind: "HDD", EncHash: h,
				Encrypted: src == frozenEncDir, KeyRef: "K-977128B4", HashAlg: "SHA256", Par2: 10, Sidecars: side, WrittenDest: dir, VerifyOK: &ok,
				Copies: []Copy{{VolumeID: f.vol.ID, Path: dir, VerifyOK: &ok, PayloadHash: h, KeyRef: "K-977128B4", Sidecars: side}}})
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(mode, "no par2") {
				dropFiles(t, dir, isAdoptPar2)
			}
			switch mode {
			case "flipped", "no par2, flipped":
				flipByte(t, p)
			case "no manifest":
				dropFiles(t, dir, isManifest)
			case "note changed":
				flipByte(t, filepath.Join(dir, "RESTORE.txt"))
			case "cut short":
				if err := os.Truncate(p, 100); err != nil {
					t.Fatal(err)
				}
			}
			v, verr := f.app.VerifyChunk(c.ID, "")
			camp, cerr := f.app.VerifyCampaign(f.mount, VerifyB, noProg)
			r, rerr := f.app.RestoreChunk(c.ID, "", t.TempDir(), nil, noProg)
			if v["reason"] != nil && v["reason"] != "" {
				t.Errorf("a package Obelisk wrote got an adoption reason: %v", v)
			}
			row := camp["results"].([]map[string]any)[0]
			short := func(err error) string {
				if err == nil {
					return "no error"
				}
				s, _, _ := strings.Cut(strings.ReplaceAll(err.Error(), dir, "DIR"), ": ")
				return s
			}
			fmt.Fprintf(&out, "%s, %s: verify %v repairable %v credited %v %q %s; medium ok %v passed %v repairable %v %s; restore repaired %v warnings %v %s; %s %d;",
				filepath.Base(dir), mode, v["verify_ok"], v["repairable"], v["credited"], v["not_credited"], short(verr),
				camp["ok"], camp["passed"], row["repairable"], short(cerr), r["repaired"], r["warnings"], short(rerr), c.Status, c.VerifiedCopyCount())
			for _, ev := range c.VerifyEvents {
				fmt.Fprintf(&out, " [%v %v %s]", ev.OK, ev.Advisory, ev.Note)
			}
			fmt.Fprintln(&out)
		}
	}
	if got, want := out.String(), strings.ReplaceAll(readText(t, nativePackageResults), "\r\n", "\n"); got != want {
		t.Errorf("packages Obelisk wrote behave differently:\n%s\nwant:\n%s", got, want)
	}
}

// ---- the page ---------------------------------------------------------------------------

const adoptCheckUI = `
const __fail=[];const ck=(c,m)=>{if(!c)__fail.push(m)};
const job=(kind,r)=>({id:1,status:'COMPLETED',kind,label:kind,result:r});
const bad=job('adopt',{verified:1,not_verified:1,damaged:1,adopted:[
  {id:1,name:'GOOD',state:'verified',reason:'it matches'},{id:2,name:'UNKNOWN',state:'not_verified',reason:'no records'}],
  not_added:[{name:'BROKEN',state:'damaged',reason:'par2 repair it'}],
  skipped_duplicate:[{name:'SAME',duplicate_of:'SAME'},{name:'CHANGED',state:'damaged',duplicate_of:'CHANGED',reason:'it differs from the copy on record'}]});
const row=jobArtifact(bad);
ck(row.includes('UNKNOWN')&&row.includes('BROKEN')&&row.includes('CHANGED')&&!row.includes('GOOD')&&!row.includes('SAME'),'what needs attention is named: '+row);
ck(row.includes('was not added'),'a package that was not added says so: '+row);
ck(jobStampText(bad)==='CHECK FAILED','damage must not read COMPLETED: '+jobStampText(bad));
const ver=jobArtifact(job('verify',{checked:2,ok:1,passed:2,results:[{chunk:'KEPT',ok:true,reason:''},{chunk:'LOST',ok:true,credited:0,reason:'nothing recorded. Package it again'}]}));
ck(ver.includes('LOST')&&ver.includes('Package it again')&&!ver.includes('KEPT'),'a check names what lost credit: '+ver);
const held=jobArtifact(job('verify',{checked:1,skipped:1,results:[{chunk:'BUSY',ok:false,skipped:'busy'},{chunk:'LOST',ok:true,credited:0,reason:'nothing recorded'}]}));
ck(held.includes('BUSY')&&held.includes('nothing recorded'),'a busy package does not hide what lost credit: '+held);
ck(jobArtifact(job('restore',{warnings:['Nothing has shown this copy to be intact']})).includes('Nothing has shown'),'a restore shows its warning');
ck(jobArtifact(job('restore',{}))===''&&jobArtifact(job('verify',{results:[{chunk:'A',ok:false}]}))==='','nothing to say');
ck(rail({status:'WRITTEN',verify_ok:false,copies:[{}]}).includes('NOT VERIFIED'),'an unproven copy is not a failed one');
ck(rail({status:'WRITTEN',verify_ok:false,copies:[{verify_ok:false}]}).includes('MEDIA CHECK FAILED'),'a damaged copy is a failed one');
verifyToast({verify_ok:true,credited:0,not_credited:'nothing recorded'});
ck(__toasts.some(t=>t.text.includes('nothing recorded')),'a verify without credit says why: '+JSON.stringify(__toasts));
if(__fail.length){console.error('FAIL: '+__fail.join(' | '));process.exit(1)}
console.log('PASS');process.exit(0);
`

func TestAdoptCheck_UI(t *testing.T) {
	runUIHarness(t, "adopt_check_ui.js", adoptCheckUI,
		"SKIPPED, NOT PASSED: node is not on PATH, so the page's adoption result was not run.")
}
