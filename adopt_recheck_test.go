//go:build !guionly

package main

// adopt_recheck_test.go — what happens to an adopted package after adoption: a restore
// never hands back damaged data as good, adopting a medium again updates the copy it
// holds, and Verify says what lost its credit and what to do.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const oldPlainDir = "testdata/old-plain-tar-gpg/OLDPLAIN-C0001"

func isNote(n string) bool  { return n == "RESTORE.txt" }
func isIndex(n string) bool { return isPar2(n) && !strings.Contains(n, ".vol") }
func dropAll(n string) bool { return isPar2(n) || isManifest(n) || isNote(n) }
func notPar2(n string) bool { return isManifest(n) || isNote(n) }
func textOf(v any) string   { b, _ := json.Marshal(v); return string(b) }
func wantSays(t *testing.T, what string, v any, words ...string) {
	t.Helper()
	for _, w := range words {
		if s := textOf(v); !strings.Contains(s, w) {
			t.Errorf("%s does not say %q: %s", what, w, s)
		}
	}
}

func removeFiles(t *testing.T, dir string, which func(string) bool) {
	t.Helper()
	for _, p := range filesNamed(dir, false, "", "") {
		if which(filepath.Base(p)) {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func rewriteFile(t *testing.T, path string, change func(string) string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(change(string(b))), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hashOf(t *testing.T, path string) string {
	t.Helper()
	h, err := hashFileHex(path)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// restore restores the package and says whether every file the fixture's own manifest
// lists came back with its hash. The medium must not change.
func (f *adoptFix) restore(c *Chunk, fixture string) (res map[string]any, right bool, err error) {
	f.t.Helper()
	out, before := f.t.TempDir(), treeHashes(f.t, f.mount)
	res, err = f.app.RestoreChunk(c.ID, "", out, nil, noProg)
	if a, b := textOf(before), textOf(treeHashes(f.t, f.mount)); a != b {
		f.t.Errorf("restoring changed the medium")
	}
	b, rerr := os.ReadFile(filepath.Join(fixture, filepath.Base(fixture)+".manifest.json"))
	if rerr != nil {
		f.t.Fatal(rerr)
	}
	var m map[string]any
	if rerr := json.Unmarshal(b, &m); rerr != nil {
		f.t.Fatal(rerr)
	}
	right = true
	for _, want := range filesFromManifest(m) {
		h, herr := hashFileHex(filepath.Join(out, filepath.FromSlash(want.RelPath)))
		right = right && herr == nil && h == want.Hash
	}
	return res, right, err
}

func restoreNotes(res map[string]any) []string {
	w, _ := res["warnings"].([]string)
	return w
}

func (f *adoptFix) handMadeSet(payload string) {
	f.t.Helper()
	set := strings.TrimSuffix(payload, ".tar") + ".par2"
	if err := runPar2Create(nativeTools(f.t)["par2"], "", 10, set, payload); err != nil {
		f.t.Fatal(err)
	}
}

// ---- restore ----------------------------------------------------------------------

// Whatever the par2 set is called, a damaged adopted package restores repaired or not
// at all.
func TestAdoptRestore_DamagedIsNeverClean(t *testing.T) {
	for _, tc := range []struct {
		name     string
		spoil    func(f *adoptFix, payload string)
		repaired bool // otherwise it must be refused
	}{
		{"set made by hand as NAME.par2", func(f *adoptFix, p string) {
			removeFiles(f.t, filepath.Dir(p), dropAll)
			f.handMadeSet(p)
			flipByte(f.t, p)
		}, true},
		{"index file lost", func(f *adoptFix, p string) {
			removeFiles(f.t, filepath.Dir(p), func(n string) bool { return notPar2(n) || isIndex(n) })
			flipByte(f.t, p)
		}, true},
		{"index file lost, manifest here", func(f *adoptFix, p string) {
			removeFiles(f.t, filepath.Dir(p), isIndex)
			flipByte(f.t, p)
		}, true},
		{"usual set", func(f *adoptFix, p string) { flipByte(f.t, p) }, true},
		{"manifest only", func(f *adoptFix, p string) {
			removeFiles(f.t, filepath.Dir(p), func(n string) bool { return isPar2(n) || isNote(n) })
			flipByte(f.t, p)
		}, false},
		{"damage past repair", func(f *adoptFix, p string) {
			removeFiles(f.t, filepath.Dir(p), func(n string) bool { return notPar2(n) || (isPar2(n) && !isIndex(n)) })
			flipByte(f.t, p)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdoptFix(t, false)
			tc.spoil(f, f.put(frozenPlainDir, nil))
			f.want(f.adopt(), "damaged")
			res, right, err := f.restore(f.pkg(), frozenPlainDir)
			if tc.repaired && (err != nil || !right || res["repaired"] != true) {
				t.Fatalf("want a repaired restore: right=%v %v %v", right, res, err)
			}
			if !tc.repaired && err == nil {
				t.Fatalf("damaged data was restored: right=%v %v", right, res)
			}
		})
	}
}

// The par2 set that showed the damage is gone, and a later Verify can prove nothing.
// The hash is still one known to be of damaged bytes.
func TestAdoptRestore_KnownDamageIsRemembered(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, notPar2)
	flipByte(t, payload)
	f.want(f.adopt(), "damaged")
	removeFiles(t, filepath.Dir(payload), isPar2)
	if _, _, err := f.restore(f.pkg(), frozenPlainDir); err == nil {
		t.Error("restored known damage with the set gone")
	}
	r, err := f.app.VerifyChunk(f.pkg().ID, "")
	if err != nil || r["verify_ok"] != false {
		t.Errorf("Verify passed bytes known to be damaged: %v %v", r, err)
	}
	if _, _, err := f.restore(f.pkg(), frozenPlainDir); err == nil {
		t.Error("restored known damage after a Verify")
	} else {
		wantSays(t, "the refusal", err.Error(), "damaged", "another copy")
	}
}

// An adoption from before the check recorded the damaged hash as verified.
func TestAdoptRestore_OlderAdoption(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, func(n string) bool { return notPar2(n) || isIndex(n) })
	flipByte(t, payload)
	res, right, err := f.restore(f.oldAdoption(payload), frozenPlainDir)
	if err != nil || !right || res["repaired"] != true {
		t.Fatalf("right=%v %v %v", right, res, err)
	}
}

func TestAdoptRestore_GoodAndUnproven(t *testing.T) {
	f := newAdoptFix(t, false)
	f.put(frozenPlainDir, nil)
	f.adopt()
	res, right, err := f.restore(f.pkg(), frozenPlainDir)
	if err != nil || !right || res["repaired"] != false || len(restoreNotes(res)) != 0 {
		t.Errorf("a proven package: right=%v %v %v", right, res, err)
	}
	f = newAdoptFix(t, false)
	f.put(frozenPlainDir, dropAll)
	f.adopt()
	res, right, err = f.restore(f.pkg(), frozenPlainDir)
	if err != nil || !right {
		t.Fatalf("an unproven package must still restore: right=%v %v %v", right, res, err)
	}
	wantSays(t, "the restore of an unproven package", restoreNotes(res), "not verified")
}

// The same files in a package Obelisk wrote itself: nothing about its restore changes.
func TestAdoptRestore_NativePackagesUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name           string
		drop           func(string) bool
		flip, ok, mend bool
		says           string
	}{
		{"good", nil, false, true, false, ""},
		{"damaged, repaired", nil, true, true, true, ""},
		{"no par2, good", isPar2, false, true, false, ""},
		{"no par2, damaged", isPar2, true, false, false, "no par2 present and ciphertext hash mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdoptFix(t, false)
			payload := f.put(frozenPlainDir, nil)
			f.adopt()
			c := f.pkg()
			c.Adopted = false
			if err := f.app.Store.UpdateChunkErr(c); err != nil {
				t.Fatal(err)
			}
			if tc.drop != nil {
				removeFiles(t, filepath.Dir(payload), tc.drop)
			}
			if tc.flip {
				flipByte(t, payload)
			}
			res, right, err := f.restore(f.pkg(), frozenPlainDir)
			if !tc.ok {
				if err == nil || !strings.Contains(err.Error(), tc.says) {
					t.Fatalf("%v %v", res, err)
				}
				return
			}
			if err != nil || !right || res["repaired"] != tc.mend || len(restoreNotes(res)) != 0 {
				t.Fatalf("right=%v %v %v", right, res, err)
			}
		})
	}
}

// A real package of the builds that named plain payloads .tar.gpg.
func TestAdoptCheck_OldPlainPackageNamedGpg(t *testing.T) {
	f := newAdoptFix(t, false)
	f.put(oldPlainDir, nil)
	f.want(f.adopt(), "verified")
	if c := f.pkg(); c.Encrypted || c.KeyRef != "" {
		t.Errorf("recorded as encrypted: %v %q", c.Encrypted, c.KeyRef)
	}
	if res, right, err := f.restore(f.pkg(), oldPlainDir); err != nil || !right {
		t.Errorf("restore: right=%v %v %v", right, res, err)
	}
	wantVerifies(t, f.app, f.pkg().ID, "")
}

// ---- adopting again ---------------------------------------------------------------

// A copy that rots loses its credit when its own folder is adopted again.
func TestAdoptAgain_DamageIsRecordedOnTheCopy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		drop   func(string) bool
		native bool
	}{
		{"manifest and par2", nil, false},
		{"par2 only", notPar2, false},
		{"nothing left beside it", dropAll, false},
		{"a package Obelisk wrote", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdoptFix(t, false)
			payload := f.put(frozenPlainDir, nil)
			f.want(f.adopt(), "verified")
			if tc.native {
				f.pkg().Adopted = false
			}
			if tc.drop != nil {
				removeFiles(t, filepath.Dir(payload), tc.drop)
			}
			flipByte(t, payload)
			res := f.adopt()
			c := f.pkg() // still one package with one copy
			if cp := c.Copies[0]; c.VerifiedCopyCount() != 0 || cp.VerifyOK == nil || *cp.VerifyOK || c.Status == StatusAdoptedVerified {
				t.Errorf("the copy kept its credit: %s %+v", c.Status, cp)
			}
			if res["damaged"] != 1 || len(adoptedList(t, res, "adopted")) != 0 {
				t.Errorf("result: %v", res)
			}
			flipByte(t, payload) // repaired by hand
			if f.adopt(); f.pkg().VerifiedCopyCount() != 1 {
				t.Errorf("the repaired copy was not credited again: %+v", f.pkg().Copies)
			}
		})
	}
}

// A medium mounted somewhere else is the same copy.
func TestAdoptAgain_RemountedMediumIsTheSameCopy(t *testing.T) {
	for _, tc := range []struct {
		name       string
		id, damage bool
	}{{"copy ID, not verified first", true, false}, {"copy ID, damaged first", true, true}, {"no copy ID", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdoptFix(t, false)
			payload := f.put(frozenPlainDir, nil)
			dir, hidden := filepath.Dir(payload), t.TempDir()
			if tc.id {
				id, err := newCopyID()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, copyIDFile), copyIDContent(id), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			state := "not_verified"
			if tc.damage {
				flipByte(t, payload)
				state = "damaged"
			} else {
				copyFolderFiles(t, dir, hidden, dropAll)
				removeFiles(t, dir, dropAll)
			}
			f.want(f.adopt(), state)

			moved := filepath.Join(t.TempDir(), "elsewhere")
			if err := os.Rename(f.mount, moved); err != nil {
				t.Fatal(err)
			}
			f.mount, dir = moved, filepath.Join(moved, "FROZEN-PLAIN")
			if tc.damage {
				flipByte(t, filepath.Join(dir, "FROZEN-PLAIN.tar"))
			} else {
				copyFolderFiles(t, hidden, dir, func(string) bool { return true })
			}
			res := f.adopt()
			c := f.pkg() // one copy
			if c.VerifiedCopyCount() != 1 || normPath(c.Copies[0].Path) != normPath(dir) {
				t.Errorf("copy: %+v; %v", c.Copies[0], res)
			}
			wantVerifies(t, f.app, c.ID, dir)
			if f.pkg().VerifiedCopyCount() != 1 {
				t.Errorf("verify after the move: %+v", f.pkg().Copies)
			}
		})
	}
}

// A duplicate of a medium, with the same copy ID, found while the first is still in its
// place: it takes nothing from a verified copy, and with an unverified one the user
// chooses, which can be settled.
func TestAdoptAgain_DuplicateOfAMediumStillInPlace(t *testing.T) {
	for _, tc := range []struct{ verified, flip bool }{{true, false}, {true, true}, {false, false}} {
		f := newAdoptFix(t, false)
		dir := filepath.Dir(f.put(frozenPlainDir, nil))
		id, err := newCopyID()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, copyIDFile), copyIDContent(id), 0o644); err != nil {
			t.Fatal(err)
		}
		twin := t.TempDir()
		copyFolderFiles(t, dir, filepath.Join(twin, "FROZEN-PLAIN"), func(string) bool { return true })
		if !tc.verified {
			removeFiles(t, dir, dropAll)
		}
		f.adopt()
		if tc.flip {
			flipByte(t, filepath.Join(twin, "FROZEN-PLAIN", "FROZEN-PLAIN.tar"))
		}
		f.mount = twin
		res := f.adopt()
		c := f.pkg()
		if tc.verified {
			if c.VerifiedCopyCount() != 1 || normPath(c.Copies[0].Path) != normPath(dir) {
				t.Errorf("flip=%v: the good copy changed: %+v %v", tc.flip, c.Copies, res)
			}
			continue
		}
		if err := f.app.SettleCopyConflict(c.ID, id, "found"); err != nil {
			t.Fatalf("no way to settle it: %v", err)
		}
		wantVerifies(t, f.app, c.ID, filepath.Join(twin, "FROZEN-PLAIN"))
	}
}

// ---- what is proof ------------------------------------------------------------------

// Records that disagree settle nothing, whichever one the payload matches.
func TestAdoptCheck_RecordsThatDisagree(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, isNote)
	was := hashOf(t, payload)
	flipByte(t, payload)
	now := hashOf(t, payload)
	rewriteFile(t, strings.TrimSuffix(payload, ".tar")+".manifest.json", func(s string) string { return strings.ReplaceAll(s, was, now) })
	f.want(f.adopt(), "not_verified")
	r, err := f.app.VerifyChunk(f.pkg().ID, "")
	if err != nil || f.pkg().VerifiedCopyCount() != 0 {
		t.Errorf("Verify credited it: %v %v", r, err)
	}

	// The same for a private list, which Verify must open again with its key.
	f = newAdoptFix(t, true)
	payload = f.put(frozenEncDir, func(n string) bool { return isNote(n) || isPar2(n) })
	flipByte(t, payload)
	if err := runPar2Create(nativeTools(t)["par2"], "", 5, payload+".par2", payload); err != nil {
		t.Fatal(err)
	}
	f.want(f.adopt(), "not_verified")
	if r, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil || f.pkg().VerifiedCopyCount() != 0 {
		t.Errorf("Verify credited it: %v %v", r, err)
	}
}

// RESTORE.txt holds the payload's hash in plain text, even on a private medium.
func TestAdoptCheck_RestoreNoteIsProof(t *testing.T) {
	for _, from := range []string{frozenPlainDir, frozenEncDir, oldPlainDir} {
		for _, flip := range []bool{false, true} {
			f := newAdoptFix(t, false)
			payload := f.put(from, func(n string) bool { return isPar2(n) || isManifest(n) })
			state := "verified"
			if flip {
				flipByte(t, payload)
				state = "damaged"
			}
			f.want(f.adopt(), state)
		}
	}
	// A note of another package is not about this one.
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, func(n string) bool { return isPar2(n) || isManifest(n) })
	rewriteFile(t, filepath.Join(filepath.Dir(payload), "RESTORE.txt"), func(s string) string { return strings.Replace(s, "RESTORE FROZEN-PLAIN", "RESTORE OTHER", 1) })
	f.want(f.adopt(), "not_verified")
}

// One stale par2 file beside the good ones does not make a payload damaged, and one
// with every header broken is not "no par2 set".
func TestAdoptCheck_MixedAndBrokenPar2Files(t *testing.T) {
	f := newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, notPar2)
	old := filepath.Join(t.TempDir(), filepath.Base(payload))
	if err := copyFile(payload, old); err != nil {
		t.Fatal(err)
	}
	flipByte(t, old)
	if err := runPar2Create(nativeTools(t)["par2"], "", 5, old+".par2", old); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(payload + ".par2"); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(old+".par2", payload+".par2"); err != nil {
		t.Fatal(err)
	}
	f.want(f.adopt(), "verified")
	if res, right, err := f.restore(f.pkg(), frozenPlainDir); err != nil || !right {
		t.Errorf("restore beside a stale par2 file: right=%v %v %v", right, res, err)
	}

	// The first header is broken; the next packet is still found.
	f = newAdoptFix(t, false)
	payload = f.put(frozenPlainDir, func(n string) bool { return notPar2(n) || (isPar2(n) && !isIndex(n)) })
	rewriteFile(t, payload+".par2", func(s string) string { return "XXXX" + s[4:] })
	f.want(f.adopt(), "verified")

	f = newAdoptFix(t, false)
	payload = f.put(frozenPlainDir, notPar2)
	for _, p := range filesNamed(filepath.Dir(payload), false, "", ".par2") {
		rewriteFile(t, p, func(s string) string { return strings.ReplaceAll(s, "PAR2\x00PKT", "XXXX\x00XXX") })
	}
	item := f.want(f.adopt(), "not_verified")
	wantSays(t, "the reason", item["reason"], "par2", "could not be read")
}

// A file on someone else's medium is read only up to a limit.
func TestAdoptCheck_ReadsAreBounded(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "RESTORE.txt")
	body := "HOW TO RESTORE X\nIntegrity (SHA256): payload " + strings.Repeat("ab", 32) + "\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := readAdoptNote(dir, "X"); n.hash == "" {
		t.Error("the hash was not read")
	}
	if err := os.WriteFile(p, []byte(body+strings.Repeat(" ", maxAdoptNote)), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := readAdoptNote(dir, "X"); n.hash != "" {
		t.Error("a file past the limit was used")
	}
	if b, err := readCapped(p, 100); err == nil || len(b) != 0 {
		t.Errorf("read %d bytes of a limit of 100: %v", len(b), err)
	}
}

// The mark that an adoption was proven is matched whole.
func TestAdoptCheck_ProvenMarkIsExact(t *testing.T) {
	h := strings.Repeat("ab", 32)
	for note, want := range map[string]bool{
		"adopt · it matches · " + provenMark(h):                      true,
		"adopt · " + provenMark(h) + " · more":                       true,
		"adopt · " + provenMark(h) + "00":                            false,
		"adopt · it says un" + provenMark(h):                         false,
		"adopt · its file name is " + provenMark(h) + ".tar, thanks": false,
	} {
		if got := adoptionProven(&Chunk{VerifyEvents: []VerifyEvent{{OK: true, Note: note}}}, h); got != want {
			t.Errorf("%q: %v", note, got)
		}
	}
}

// ---- keys ---------------------------------------------------------------------------

// wrongKeys fills every keystore with n keys that open nothing here.
func (f *adoptFix) wrongKeys(n int) {
	f.t.Helper()
	b, err := os.ReadFile(frozenKeys)
	if err != nil {
		f.t.Fatal(err)
	}
	var ks map[string]any
	if err := json.Unmarshal(b, &ks); err != nil {
		f.t.Fatal(err)
	}
	var keys []any
	for i := 0; i < n; i++ {
		pass := fmt.Sprintf("wrong passphrase %d", i)
		keys = append(keys, map[string]any{"key_ref": fmt.Sprintf("K-%08X", i), "algorithm": "GPG-AES256",
			"passphrase": pass, "created_at": "2026-01-01T00:00:00Z"})
	}
	ks["keys"] = keys
	out, err := json.Marshal(ks)
	if err != nil {
		f.t.Fatal(err)
	}
	cfg, err := f.app.LoadConfig()
	if err != nil {
		f.t.Fatal(err)
	}
	for _, p := range cfg.KeystorePaths {
		if err := os.WriteFile(p, out, 0o600); err != nil {
			f.t.Fatal(err)
		}
	}
	if _, err := f.app.Passphrase("K-00000000"); err != nil {
		f.t.Fatalf("the test keystore cannot be used: %v", err)
	}
}

// countKeys runs an adoption and counts the keys it says it tries.
func (f *adoptFix) countKeys() (map[string]any, int) {
	f.t.Helper()
	tried := 0
	res, err := f.app.AdoptMedia(f.mount, f.coll.ID, f.vol.ID, false, func(_ float64, m string) {
		if strings.Contains(m, "trying key") {
			tried++
		}
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return res, tried
}

func TestAdoptCheck_KeysAreNotAllTried(t *testing.T) {
	f := newAdoptFix(t, false)
	f.wrongKeys(14)
	// RESTORE.txt names a key that is not here: it is named, and no other is tried.
	f.put(frozenEncDir, isPar2)
	note, err := os.ReadFile(filepath.Join(f.mount, "FROZEN-SINGLE", "RESTORE.txt"))
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(note), "passphrase for key ")
	ref := strings.Fields(after)[0]
	rewriteFile(t, filepath.Join(f.mount, "FROZEN-SINGLE", "RESTORE.txt"), func(s string) string { return strings.Replace(s, "Integrity", "Checks", 1) })
	res, tried := f.countKeys()
	if tried != 0 {
		t.Errorf("tried %d keys though RESTORE.txt names another", tried)
	}
	wantSays(t, "the adoption", res, ref)
	if f.pkg().KeyRef != ref {
		t.Errorf("the package does not record the key it needs: %q", f.pkg().KeyRef)
	}

	// Nothing names a key: some are tried, with progress, and not all.
	f = newAdoptFix(t, false)
	f.wrongKeys(14)
	f.put(frozenEncDir, isNote)
	if _, tried = f.countKeys(); tried == 0 || tried > 10 {
		t.Errorf("tried %d of 14 keys", tried)
	}

	// Verify settles it by par2 and opens nothing.
	f = newAdoptFix(t, false)
	f.wrongKeys(14)
	f.put(frozenEncDir, isNote)
	f.oldAdoption(filepath.Join(f.mount, "FROZEN-SINGLE", "FROZEN-SINGLE.tar.gpg"))
	tried = 0
	if _, err := f.app.VerifyCampaign(f.mount, VerifyB, func(_ float64, m string) {
		if strings.Contains(m, "trying key") {
			tried++
		}
	}); err != nil || tried != 0 {
		t.Errorf("Verify tried %d keys: %v", tried, err)
	}
}

// ---- telling the user ------------------------------------------------------------------

func TestAdoptCheck_CampaignSaysWhatLostCredit(t *testing.T) {
	f := newAdoptFix(t, false)
	f.oldAdoption(f.put(frozenPlainDir, dropAll))
	msgs := []string{}
	r, err := f.app.VerifyCampaign(f.mount, VerifyB, func(_ float64, m string) { msgs = append(msgs, m) })
	if err != nil {
		t.Fatal(err)
	}
	row := r["results"].([]map[string]any)[0]
	if row["credited"] != 0 || row["reason"] == nil || row["reason"] == "" {
		t.Errorf("the row does not say it lost credit: %v", row)
	}
	wantSays(t, "the row", row, "recorded when", "Package its files again")
	wantSays(t, "progress", msgs, "reading")

	f = newAdoptFix(t, false)
	payload := f.put(frozenPlainDir, nil)
	f.oldAdoption(payload)
	flipByte(t, payload)
	if r, err = f.app.VerifyCampaign(f.mount, VerifyB, noProg); err != nil {
		t.Fatal(err)
	}
	wantSays(t, "the damaged row", r["results"], "does not match", "Restor")
}

// The Recovery Kit does not print "not yet verified" with a date.
func TestAdoptCheck_KitLabelAfterAnUnprovenCheck(t *testing.T) {
	f := newAdoptFix(t, false)
	f.oldAdoption(f.put(frozenPlainDir, dropAll))
	if _, err := f.app.VerifyChunk(f.pkg().ID, ""); err != nil {
		t.Fatal(err)
	}
	if s := copyResult(f.pkg().Copies[0]); strings.Contains(s, "not yet") || !strings.Contains(s, "not verified") || !strings.Contains(s, "read in full") {
		t.Errorf("label: %q", s)
	}
}

const adoptRecheckUI = `
const __fail=[];const ck=(c,m)=>{if(!c)__fail.push(m)};
const l=copyVerifyLabel({last_check_level:'B',last_check_ok:true,last_check_at:'2026-01-02T00:00:00Z'});
ck(l.includes('not verified')&&l.includes('read in full')&&!l.includes('advisory'),'a full read that proved nothing: '+l);
ck(copyVerifyLabel({last_check_level:'C',last_check_ok:true}).includes('advisory'),'a sample check stays advisory');
const j={id:2,status:'COMPLETED',kind:'verify',label:'Verify',result:{checked:3,ok:1,passed:2,results:[
  {chunk:'GOOD',ok:true,credited:1},
  {chunk:'LOST',ok:true,credited:0,reason:'nothing recorded when it was made. Package its files again'},
  {chunk:'ROTTEN',ok:false,credited:1,reason:'it does not match its manifest'}]}};
const a=jobArtifact(j);
ck(a.includes('LOST')&&a.includes('Package its files again')&&a.includes('ROTTEN')&&!a.includes('GOOD'),'the packages that lost credit are named: '+a);
const k=adoptResult({damaged:1,adopted:[],damaged_known:[{name:'A',state:'damaged',reason:'r',duplicate_of:'A',recorded:true}]});
ck(!k.includes('was not added')&&k.includes('no longer counts'),'damage on the recorded copy: '+k);
if(__fail.length){console.error('FAIL: '+__fail.join(' | '));process.exit(1)}
console.log('PASS');process.exit(0);
`

func TestAdoptCheck_UINamesWhatLostCredit(t *testing.T) {
	runUIHarness(t, "adopt_recheck_ui.js", adoptRecheckUI,
		"SKIPPED, NOT PASSED: node is not on PATH, so the page's verify result was not run.")
}
