//go:build !guionly

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// recoverCLI runs recover-catalog and returns everything it printed.
func recoverCLI(args ...string) (string, error) {
	var out bytes.Buffer
	err := runCatalogRecovery(context.Background(), args, &out, &out)
	return out.String(), err
}

// emptyTempFolder points the system temp folder at a new, empty one, so a test can
// see what a command leaves there.
func emptyTempFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, k := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(k, dir)
	}
	return dir
}

// saveExport writes c as an export and returns its path and digest.
func saveExport(t *testing.T, c *catalog) (string, string) {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return saveExportBytes(t, raw)
}

func saveExportBytes(t *testing.T, raw []byte) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "obelisk-catalog.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, sha256Hex(raw)
}

func mustBeEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("left behind in %s: %s", dir, e.Name())
	}
}

// A check that passes means the catalog opens: anything the database engine would
// refuse at startup is refused by the check and by the recovery, with nothing left.
func TestRecoverCatalog_RefusesWhatWillNotOpen(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"two archives with one ID", `{"schema_version":9,"collections":[{"id":1,"name":"A"},{"id":1,"name":"B"}]}`, "UNIQUE"},
		{"an empty package", `{"schema_version":9,"chunks":[null]}`, "damaged"},
		{"an empty folder record", `{"schema_version":9,"folders":[null]}`, "damaged"},
		{"an empty archive", `{"schema_version":9,"collections":[null]}`, "damaged"},
		{"an empty disc in a burn queue", `{"schema_version":9,"burn_queues":[{"id":1,"name":"q","discs":[null]}]}`, "disc"},
		{"an empty burn queue", `{"schema_version":9,"burn_queues":[null]}`, ""},
		{"an empty profile", `{"schema_version":9,"profiles":[null]}`, ""},
		{"a hash that is not one", `{"schema_version":9,"files":[{"id":1,"hash":"xyz"}]}`, "64 lowercase"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from, sum := saveExportBytes(t, []byte(tc.raw))
			temp := emptyTempFolder(t)
			dest := filepath.Join(t.TempDir(), "data")
			for _, mode := range [][]string{{"-check"}, {"-data", dest}} {
				out, err := recoverCLI(append([]string{"-from", from, "-sha256", sum}, mode...)...)
				if err == nil {
					t.Errorf("%s accepted a catalog that will not open: %s", mode[0], out)
				} else if !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "still the catalog") {
					t.Errorf("%s refusal = %v, want it to mention %q", mode[0], err, tc.want)
				}
			}
			mustNotExist(t, dest)
			mustBeEmpty(t, temp)
		})
	}
}

// The way out the runbook gives for an export the database refuses: placed by hand
// as catalog.json, the catalog.json engine opens it.
func TestRecoverCatalog_HandPlacedCatalogOpensOnJSONEngine(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{"schema_version":9,"collections":[{"id":1,"name":"A"},{"id":1,"name":"B"}]}`)
	if err := os.WriteFile(filepath.Join(dir, "catalog.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(collectionNames(openEngineStore(t, "json", dir)), ","); got != "A,B" {
		t.Fatalf("archives = %q", got)
	}
}

// The new data folder is compared, by where things really are, with the source
// folders in the recovered catalog.
func TestRecoverCatalog_RefusesDataFolderInASource(t *testing.T) {
	root := t.TempDir()
	photos := filepath.Join(root, "Photos")
	if err := os.Mkdir(photos, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		source, dest string
		volume       string
		refuse       bool
	}{
		{"inside an attached source", photos, filepath.Join(photos, "obelisk"), "", true},
		{"inside, recorded on the old machine's drive", photos, filepath.Join(photos, "obelisk"), "old-machine-volume", true},
		{"where a missing source was", filepath.Join(root, "gone"), filepath.Join(root, "gone"), "old-machine-volume", true},
		{"around a missing source", filepath.Join(root, "gone", "2024"), filepath.Join(root, "gone"), "", true},
		{"beside an attached source", photos, filepath.Join(root, "data-1"), "", false},
		{"missing source recorded on another drive", filepath.Join(root, "away", "Photos"), filepath.Join(root, "data-2"), "old-machine-volume", false},
		{"missing source with no recorded drive", filepath.Join(root, "away", "Photos"), filepath.Join(root, "data-3"), "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion,
				Collections: []*Collection{{ID: 1, Name: "Photos"}},
				Folders:     []*Folder{{ID: 1, CollectionID: 1, Path: tc.source, VolumeID: tc.volume}}})
			out, err := recoverCLI("-from", from, "-sha256", sum, "-data", tc.dest)
			if !tc.refuse {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "source") {
				t.Fatalf("recovery made its data folder in a source: %v %s", err, out)
			}
			mustNotExist(t, tc.dest)
		})
	}
	mustBeEmpty(t, photos)
}

// Another spelling of a source (a link to it) is the same source.
func TestRecoverCatalog_RefusesDataFolderInALinkedSource(t *testing.T) {
	root := t.TempDir()
	photos, link := filepath.Join(root, "Photos"), filepath.Join(root, "other-name")
	if err := os.Mkdir(photos, 0o755); err != nil {
		t.Fatal(err)
	}
	linkFolder(t, link, photos)
	from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion,
		Collections: []*Collection{{ID: 1, Name: "Photos"}},
		Folders:     []*Folder{{ID: 1, CollectionID: 1, Path: photos}}})
	if _, err := recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(link, "data")); err == nil {
		t.Fatal("recovery made its data folder in a source reached by a link")
	}
	mustBeEmpty(t, photos)
}

// saveSources writes an export whose one archive has these source folders.
func saveSources(t *testing.T, folders ...Folder) (from, sum string) {
	t.Helper()
	c := &catalog{SchemaVersion: currentSchemaVersion, Collections: []*Collection{{ID: 1, Name: "Photos"}}}
	for i := range folders {
		folders[i].ID, folders[i].CollectionID = i+1, 1
		c.Folders = append(c.Folders, &folders[i])
	}
	return saveExport(t, c)
}

// denyFolder makes the source at path unreadable, as another account's folder is.
func denyFolder(t *testing.T, path string) {
	t.Helper()
	old := openSourceRoot
	openSourceRoot = func(p string) (*os.File, error) {
		if normPath(p) == normPath(path) {
			return nil, &fs.PathError{Op: "open", Path: p, Err: fs.ErrPermission}
		}
		return old(p)
	}
	t.Cleanup(func() { openSourceRoot = old })
}

// A source this account cannot read is compared by where its parent folder really is.
// It blocks a folder in it, under any name, and no other; when where it is cannot be
// established, it blocks unless it was on another drive. The reason given is true.
func TestRecoverCatalog_UnreadableSource(t *testing.T) {
	for _, volume := range []string{"same", "not recorded", "different"} {
		for _, spelled := range []string{"real", "linked parent", "link itself"} {
			t.Run(volume+" volume "+spelled, func(t *testing.T) {
				root := t.TempDir()
				photos := filepath.Join(root, "real", "Photos")
				if err := os.MkdirAll(photos, 0o755); err != nil {
					t.Fatal(err)
				}
				source := photos
				switch spelled {
				case "linked parent":
					linkFolder(t, filepath.Join(root, "link"), filepath.Join(root, "real"))
					source = filepath.Join(root, "link", "Photos")
				case "link itself":
					source = filepath.Join(root, "link")
					linkFolder(t, source, photos)
				}
				f := Folder{Path: source}
				switch volume {
				case "same":
					if f.VolumeID = pathVolumeID(root); f.VolumeID == "" {
						t.Skip("no volume identity here")
					}
				case "different":
					f.VolumeID = "old-machine-volume"
				}
				denyFolder(t, source)
				from, sum := saveSources(t, f)

				// Where a link leads cannot be known when it cannot be read. Only a
				// source known to have been on another drive is then not in the way.
				unknown := spelled == "link itself"
				if !unknown {
					for _, dest := range []string{filepath.Join(photos, "data"), filepath.Join(source, "data")} {
						_, err := recoverCLI("-from", from, "-sha256", sum, "-data", dest)
						if err == nil || !strings.Contains(err.Error(), "source") {
							t.Errorf("a data folder in the source, as %s: %v", dest, err)
						} else if strings.Contains(err.Error(), "attached at a different location") {
							t.Errorf("an untrue reason: %v", err)
						}
					}
					mustBeEmpty(t, photos)
				}
				out, err := recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(root, "data"))
				if unknown && volume != "different" {
					if err == nil || !strings.Contains(err.Error(), "where it really is") || !strings.Contains(err.Error(), source) {
						t.Errorf("a source that could be anywhere: %v", err)
					}
					// A drive other than this one helps only when the source's was recorded.
					if err != nil && strings.Contains(err.Error(), "on another drive") != (volume == "same") {
						t.Errorf("volume %s: the next step would not work: %v", volume, err)
					}
					return
				}
				if err != nil {
					t.Errorf("a folder outside the source was refused: %v", err)
				} else if !strings.Contains(out, source) {
					t.Errorf("the user was not told: %s", out)
				}
				if sure := !strings.Contains(out, "could not confirm"); sure == unknown {
					t.Errorf("the note is sure = %v, but its place is unknown = %v: %s", sure, unknown, out)
				}
			})
		}
	}
}

// A source whose parent folder cannot be located either.
func TestRecoverCatalog_UnreadableSourceAndParent(t *testing.T) {
	for _, tc := range []struct {
		volume string
		refuse bool
	}{{"same", true}, {"", true}, {"old-machine-volume", false}} {
		root := t.TempDir()
		source := filepath.Join(root, "away", "Photos")
		if err := os.MkdirAll(source, 0o755); err != nil {
			t.Fatal(err)
		}
		f := Folder{Path: source, VolumeID: tc.volume}
		if tc.volume == "same" {
			f.VolumeID = pathVolumeID(root)
		}
		denyFolder(t, source)
		old := sourceCanonicalOfMissing
		sourceCanonicalOfMissing = func(p string) string {
			if pathAtOrUnder(p, filepath.Dir(source)) {
				return ""
			}
			return old(p)
		}
		from, sum := saveSources(t, f)
		_, err := recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(root, "data"))
		sourceCanonicalOfMissing = old
		if tc.refuse && (err == nil || !strings.Contains(err.Error(), "where it really is")) || !tc.refuse && err != nil {
			t.Errorf("volume %q: %v", tc.volume, err)
		}
	}
}

// A source path that is not a full path on this computer cannot be checked; the user
// is told which.
func TestRecoverCatalog_ForeignSourcePathIsNamed(t *testing.T) {
	foreign := `D:Photos`
	from, sum := saveSources(t, Folder{Path: foreign})
	out, err := recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(t.TempDir(), "data"))
	if err != nil || !strings.Contains(out, foreign) {
		t.Fatalf("err = %v, output %s", err, out)
	}
}

// A failure after the folder is made leaves nothing, so the same command can be run
// again, at whichever step it failed.
func TestRecoverCatalog_FailureLeavesNothingAndRetryWorks(t *testing.T) {
	from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion, Collections: []*Collection{{ID: 1, Name: "A"}}})
	boom := errors.New("disk trouble")
	for _, tc := range []struct {
		name string
		set  func()
	}{
		{"write check", func() { writeProbeStep = func(string) error { return boom } }},
		{"lock", func() { takeDataDirLock = func(*os.File) error { return boom } }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe, lock := writeProbeStep, takeDataDirLock
			restore := func() { writeProbeStep, takeDataDirLock = probe, lock }
			t.Cleanup(restore)
			parent := t.TempDir()
			dest := filepath.Join(parent, "data")
			tc.set()
			_, err := recoverCLI("-from", from, "-sha256", sum, "-data", dest)
			restore()
			if err == nil {
				t.Fatal("recovery succeeded")
			}
			mustBeEmpty(t, parent)
			if _, err := recoverCLI("-from", from, "-sha256", sum, "-data", dest); err != nil {
				t.Fatalf("the retry failed: %v", err)
			}
		})
	}
}

// stopAfter is a context that reports an interrupt once it has been asked n times.
type stopAfter struct {
	context.Context
	n int
}

func (c *stopAfter) Err() error {
	if c.n--; c.n < 0 {
		return context.Canceled
	}
	return nil
}

// An interrupt at any step leaves nothing, for a check and for a recovery.
func TestRecoverCatalog_InterruptLeavesNothing(t *testing.T) {
	from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion, Collections: []*Collection{{ID: 1, Name: "A"}}})
	temp := emptyTempFolder(t)
	parent := t.TempDir()
	for _, mode := range [][]string{{"-check"}, {"-data", filepath.Join(parent, "data")}} {
		stopped := 0
		for ; ; stopped++ {
			if stopped > 50 {
				t.Fatalf("%s never finished", mode[0])
			}
			err := runCatalogRecovery(&stopAfter{context.Background(), stopped},
				append([]string{"-from", from, "-sha256", sum}, mode...), io.Discard, io.Discard)
			if err == nil {
				break
			}
			if !errors.Is(err, errRecoveryStopped) {
				t.Fatalf("%s stopped at %d: %v", mode[0], stopped, err)
			}
			mustBeEmpty(t, parent)
			mustBeEmpty(t, temp)
		}
		if stopped < 3 {
			t.Errorf("%s asked only %d time(s) whether to stop", mode[0], stopped)
		}
	}
	mustBeEmpty(t, temp)
}

// Something the user put in the new folder while a recovery was failing stays.
func TestRecoverCatalog_FailureKeepsWhatItDidNotMake(t *testing.T) {
	from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion})
	dest := filepath.Join(t.TempDir(), "data")
	mine := filepath.Join(dest, "mine.txt")
	lock := takeDataDirLock
	t.Cleanup(func() { takeDataDirLock = lock })
	takeDataDirLock = func(*os.File) error {
		if err := os.WriteFile(mine, []byte("mine"), 0o600); err != nil {
			t.Error(err)
		}
		return errors.New("disk trouble")
	}
	_, err := recoverCLI("-from", from, "-sha256", sum, "-data", dest)
	if err == nil || !strings.Contains(err.Error(), "was left") {
		t.Fatalf("err = %v", err)
	}
	if b, err := os.ReadFile(mine); err != nil || string(b) != "mine" {
		t.Fatalf("the user's file: %q, %v", b, err)
	}
	entries, _ := os.ReadDir(dest)
	if len(entries) != 1 {
		t.Errorf("the recovery left files of its own: %v", entries)
	}
}

// The exit codes the runbook lists.
func TestRecoverCatalog_ExitCodes(t *testing.T) {
	from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion})
	for _, tc := range []struct {
		want int
		args []string
	}{
		{0, []string{"-h"}},
		{0, []string{"-from", from, "-sha256", sum, "-check"}},
		{1, []string{"-from", from, "-sha256", strings.Repeat("0", 64), "-check"}},
		{1, []string{"-from", from, "-sha256", sum, "-data", t.TempDir()}},
		{2, []string{"-from", from, "-sha256", sum}},
		{2, []string{"-from", from, "-sha256", sum, "-check", "extra"}},
		{2, []string{"-nonsense"}},
	} {
		var out, errs bytes.Buffer
		if got := recoverCatalogMain(tc.args, &out, &errs); got != tc.want {
			t.Errorf("%v: exit code %d, want %d\n%s", tc.args, got, tc.want, &errs)
		}
	}
}

// A folder that is already there is never touched, whatever is in it.
func TestRecoverCatalog_ExistingFolderUntouched(t *testing.T) {
	from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := recoverCLI("-from", from, "-sha256", sum, "-data", dir); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v", err)
	}
	// A folder another Obelisk is using is refused the same way.
	f, err := lockDataDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := recoverCLI("-from", from, "-sha256", sum, "-data", dir); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "mine.txt")); err != nil || string(b) != "mine" {
		t.Fatalf("the user's file changed: %q %v", b, err)
	}
}

// What the user is told, in words that say what to do.
func TestRecoverCatalog_Messages(t *testing.T) {
	good := []byte(`{"schema_version":9,"collections":[]}`)
	from, sum := saveExportBytes(t, good)
	short, _ := saveExportBytes(t, good[:20])
	newer, newerSum := saveExportBytes(t, []byte(`{"schema_version":99,"new_thing":{"a":1}}`))
	stub, stubSum := saveExportBytes(t, []byte(`{"schema_version":1000,"moved_to":"catalog.db","note":"x"}`))
	other, otherSum := saveExportBytes(t, []byte(`{"hello":1}`))
	parent := t.TempDir()
	dest := filepath.Join(parent, "data")
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"no digest", []string{"-from", from, "-data", dest}, []string{"-sha256", "64"}},
		{"bad digest", []string{"-from", from, "-sha256", "abc", "-data", dest}, []string{"64"}},
		{"truncated", []string{"-from", short, "-sha256", sum, "-data", dest}, []string{"does not match", sum, sha256Hex(good[:20]), "Nothing was"}},
		{"newer", []string{"-from", newer, "-sha256", newerSum, "-data", dest}, []string{"newer version", "v99"}},
		{"stub", []string{"-from", stub, "-sha256", stubSum, "-data", dest}, []string{"catalog.db", "not an export"}},
		{"not a catalog", []string{"-from", other, "-sha256", otherSum, "-data", dest}, []string{"not a portable catalog"}},
		{"no parent", []string{"-from", from, "-sha256", sum, "-data", filepath.Join(parent, "a", "b")}, []string{filepath.Join(parent, "a"), "does not exist"}},
		{"a folder as the file", []string{"-from", parent, "-sha256", sum, "-data", dest}, []string{"regular file"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := recoverCLI(tc.args...)
			if err == nil {
				t.Fatal("accepted")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%q does not say %q", err, w)
				}
			}
		})
	}
	mustBeEmpty(t, parent)
}

// The next steps name what a catalog does not hold, and the folder can have any name.
func TestRecoverCatalog_NextStepsAndNonASCIIFolder(t *testing.T) {
	from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion, Collections: []*Collection{{ID: 1, Name: "Å"}}})
	dest := filepath.Join(t.TempDir(), "Gjenoppretting æøå 写真")
	out, err := recoverCLI("-from", from, "-sha256", sum, "-data", dest)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`"` + dest + `" -init-config`, "Settings", "keystore", "staging"} {
		if !strings.Contains(out, w) {
			t.Errorf("the output does not mention %q:\n%s", w, out)
		}
	}
	entries, err := os.ReadDir(dest)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "catalog.json" && e.Name() != dataOwnerFile {
			t.Errorf("extra file in the recovered folder: %s", e.Name())
		}
	}
	for _, engine := range []string{"json", "sqlite"} {
		dir := dest
		if engine == "json" { // the database engine would move this one
			dir = filepath.Join(t.TempDir(), "копия")
			if _, err := recoverCLI("-from", from, "-sha256", sum, "-data", dir); err != nil {
				t.Fatal(err)
			}
		}
		if got := strings.Join(collectionNames(openEngineStore(t, engine, dir)), ","); got != "Å" {
			t.Errorf("%s: archives = %q", engine, got)
		}
	}
}

// The export keeps its SHA-256 beside it, as an app backup does: recovery asks for
// it, and the job that recorded it is gone with the computer.
func TestPortableCatalogExport_KeepsItsDigestBesideIt(t *testing.T) {
	app := abTestApp(t)
	res, err := app.ExportPortableCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(res.Path + ".sha256")
	if err != nil {
		t.Fatal(err)
	}
	if want := res.SHA256 + "  " + filepath.Base(res.Path) + "\n"; string(b) != want {
		t.Fatalf("digest file = %q, want %q", b, want)
	}
}

// A failure after the catalog is staged, or after it has its name, leaves nothing.
func TestRecoverCatalog_LateFailureLeavesNothing(t *testing.T) {
	from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion, Collections: []*Collection{{ID: 1, Name: "A"}}})
	for _, step := range []string{"publish", "read back"} {
		t.Run(step, func(t *testing.T) {
			parent := t.TempDir()
			dest := filepath.Join(parent, "data")
			t.Cleanup(func() { recoveryStepHook = nil })
			recoveryStepHook = func(at string) {
				if at != step {
					return
				}
				// The same file, changed in place: as a failing drive would.
				name := filepath.Join(dest, "catalog.json")
				if step == "publish" { // the stage is gone, so it cannot get its name
					stages, _ := filepath.Glob(filepath.Join(dest, ".catalog.json.*.tmp"))
					if len(stages) != 1 {
						t.Errorf("stages = %v", stages)
						return
					}
					if err := os.Mkdir(name, 0o700); err != nil {
						t.Error(err)
					}
					return
				}
				f, err := os.OpenFile(name, os.O_WRONLY, 0)
				if err != nil {
					t.Error(err)
					return
				}
				defer f.Close()
				if _, err := f.WriteAt([]byte("x"), 3); err != nil {
					t.Error(err)
				}
			}
			_, err := recoverCLI("-from", from, "-sha256", sum, "-data", dest)
			recoveryStepHook = nil
			if err == nil {
				t.Fatal("recovery succeeded")
			}
			if step == "publish" {
				// Something else took the name: it stays, and nothing of ours does.
				entries, _ := os.ReadDir(dest)
				if len(entries) != 1 || entries[0].Name() != "catalog.json" || !entries[0].IsDir() {
					t.Fatalf("left in the folder: %v", entries)
				}
				if strings.Contains(err.Error(), "has no recovered catalog") || !strings.Contains(err.Error(), "catalog.json") {
					t.Errorf("the message does not name what is there: %v", err)
				}
				return
			}
			mustBeEmpty(t, parent)
			if _, err := recoverCLI("-from", from, "-sha256", sum, "-data", dest); err != nil {
				t.Fatalf("the retry failed: %v", err)
			}
		})
	}
}

// An interrupt after the test import still stops the recovery.
func TestRecoverCatalog_InterruptJustBeforePublishing(t *testing.T) {
	from, sum := saveExport(t, &catalog{SchemaVersion: currentSchemaVersion})
	parent := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Cleanup(func() { recoveryStepHook = nil })
	recoveryStepHook = func(step string) {
		if step == "publish" {
			cancel()
		}
	}
	err := runCatalogRecovery(ctx, []string{"-from", from, "-sha256", sum, "-data", filepath.Join(parent, "data")}, io.Discard, io.Discard)
	if !errors.Is(err, errRecoveryStopped) {
		t.Fatalf("err = %v", err)
	}
	mustBeEmpty(t, parent)
}

// The test start runs the whole open on each engine, not only the checks before it.
func TestTrialCatalogOpen_RunsTheWholeStartOnEachEngine(t *testing.T) {
	raw := []byte(`{"schema_version":9,"burn_queues":[{"id":1,"discs":[null]}]}`)
	for _, engine := range []string{"json", "sqlite"} {
		parent := t.TempDir()
		_, err := trialCatalogOpenOn(context.Background(), engine, parent, "trial-*", raw, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "disc") {
			t.Errorf("%s: %v", engine, err)
		}
		mustBeEmpty(t, parent)
	}
}

// The way out the runbook gives for the only export there is, when a record in it is
// empty: take the null out of a copy and recover that.
func TestRecoverCatalog_RepairedCopyRecovers(t *testing.T) {
	from, sum := saveExportBytes(t, []byte(damagedDisc))
	_, err := recoverCLI("-from", from, "-sha256", sum, "-check")
	if err == nil || !strings.Contains(err.Error(), "disc 1 is empty") || !strings.Contains(err.Error(), "RESTORE_RUNBOOK.md") {
		t.Fatalf("err = %v", err)
	}
	from, sum = saveExportBytes(t, []byte(repairedDisc))
	if _, err := recoverCLI("-from", from, "-sha256", sum, "-data", filepath.Join(t.TempDir(), "data")); err != nil {
		t.Fatal(err)
	}
}

// Sources that all stop answering are waited for together, not one after another.
func TestRecoverCatalog_StalledSourcesWaitTogether(t *testing.T) {
	open, missing, limit := openSourceRoot, sourceCanonicalOfMissing, sourceLookupLimit
	stall := make(chan struct{})
	t.Cleanup(func() {
		close(stall)
		openSourceRoot, sourceCanonicalOfMissing, sourceLookupLimit = open, missing, limit
	})
	openSourceRoot = func(p string) (*os.File, error) { <-stall; return nil, fs.ErrPermission }
	sourceCanonicalOfMissing = func(string) string { <-stall; return "" }
	sourceLookupLimit = 300 * time.Millisecond
	root := t.TempDir()
	var folders []Folder
	for i := range 8 {
		folders = append(folders, Folder{Path: filepath.Join(root, "stalled", string(rune('a'+i))), VolumeID: "old-machine-volume"})
	}
	from, sum := saveSources(t, folders...)
	raw, list, err := readPortableCatalog(context.Background(), from, sum)
	if err != nil || len(raw) == 0 {
		t.Fatal(err)
	}
	start := time.Now()
	notes, err := checkRecoveryOutsideSources(context.Background(), filepath.Join(root, "data"), list)
	if took := time.Since(start); took > 4*sourceLookupLimit {
		t.Errorf("eight stalled sources took %v", took)
	}
	if err != nil || len(notes) != 8 {
		t.Fatalf("notes = %q, err = %v", notes, err)
	}
	for _, n := range notes {
		if !strings.Contains(n, "could not confirm") {
			t.Errorf("the note says more than is known: %s", n)
		}
	}
}

// A source that has stopped answering does not hide what is known about another.
func TestRecoverCatalog_StalledSourceHidesNoOther(t *testing.T) {
	root := t.TempDir()
	photos := filepath.Join(root, "real", "Photos")
	if err := os.MkdirAll(photos, 0o755); err != nil {
		t.Fatal(err)
	}
	linkFolder(t, filepath.Join(root, "link"), filepath.Join(root, "real"))
	stalled, denied := filepath.Join(root, "nas", "x"), filepath.Join(root, "link", "Photos")
	open, missing, limit := openSourceRoot, sourceCanonicalOfMissing, sourceLookupLimit
	stall := make(chan struct{})
	t.Cleanup(func() {
		close(stall)
		openSourceRoot, sourceCanonicalOfMissing, sourceLookupLimit = open, missing, limit
	})
	openSourceRoot = func(p string) (*os.File, error) {
		if normPath(p) == normPath(stalled) {
			<-stall
		}
		return nil, fs.ErrPermission
	}
	sourceCanonicalOfMissing = func(p string) string {
		if normPath(p) == normPath(filepath.Dir(stalled)) {
			<-stall
		}
		return missing(p)
	}
	sourceLookupLimit = 500 * time.Millisecond
	for _, volume := range []string{pathVolumeID(root), "old-machine-volume"} {
		nas := &Folder{ID: 1, Path: stalled, VolumeID: "nas-volume"}
		unreadable := &Folder{ID: 2, Path: denied, VolumeID: volume}
		for order, list := range map[string][]*Folder{"stalled first": {nas, unreadable}, "stalled second": {unreadable, nas}} {
			if _, err := checkRecoveryOutsideSources(context.Background(), filepath.Join(photos, "data"), list); err == nil {
				t.Errorf("%s, volume %s: a folder inside a source was accepted", order, volume)
			}
			if volume != "old-machine-volume" {
				if _, err := checkRecoveryOutsideSources(context.Background(), filepath.Join(root, "elsewhere"), list); err != nil {
					t.Errorf("%s, volume %s: a folder outside the sources was refused: %v", order, volume, err)
				}
			}
		}
	}
}
