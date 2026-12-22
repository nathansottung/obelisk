//go:build !guionly

package main

// writable_opens_test.go: every place the program opens a file or folder for
// writing is listed, with a reason. A new writable open that is not listed
// fails this test, so it gets looked at: is the target ever a source folder,
// or anywhere Obelisk is not meant to write?
//
// It reads the source for Linux, Windows and macOS (CGO off), whatever the
// platform it runs on, so a file for one platform is checked on all. Opens it
// cannot prove read-only (a flag, access mask or creation mode that is not a
// constant) count as writable.

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"
)

// writableOpenAllowed lists "file:Function" -> why that function opens for
// writing. One entry covers every writable open in the function.
var writableOpenAllowed = map[string]string{
	// Obelisk's own data folder (catalog, locks, new data folder).
	"catalog_recover.go:installRecoveredCatalog": "claims a new data folder with its owner file (O_EXCL) during catalog recovery",
	"catalogdb_backup.go:stageRestoreDB":         "stages a backup's catalog.db beside the catalog in the data folder (O_EXCL, a new stage name)",
	"catalogdb_backup.go:vacuumCopy":             "writes a new copy of the catalog database to a destination that must not exist (O_EXCL)",
	"catalogdb_backup.go:syncFile":               "opens a file just written, to flush it to disk; writes no bytes",
	"catalogdb_copy_values.go:checkOlderDBCopy":  "makes a private temporary copy of a database copy so the original is not changed",
	"catalogdb_migrate.go:lockCatalogMove":       "creates the data folder's move lock file (no bytes written)",
	"dataowner.go:lockDataDir":                   "creates the data folder's owner and lock file (no bytes written to a source)",
	"keystore_lock.go:lockKeystores":             "creates the lock file beside each keystore the user set (no bytes written)",
	"keystore_lock.go:flushFile":                 "opens a keystore just written, to flush it to disk; writes no bytes",
	// Files written for the user, always a new name and never over an existing file.
	"tarpkg.go:writePackageTar":            "writes the package tar to a new name (O_EXCL) in the staging folder; the source is only read",
	"tarpkg.go:extractTarFile":             "restores a tar member into the restore folder's held root, a new name only (O_EXCL), never outside the root",
	"outfolder.go:outFolder.Create":        "a new staged file (O_EXCL) in a held output folder; the folder was checked against the sources when it was opened",
	"scratch.go:writeNewFile":              "writes a new file (O_EXCL) in a folder the same operation just made",
	"gui_inventory.go:produceGUIInventory": "stages the inventory file under a new temporary name (os.CreateTemp) in the output's parent folder, after the output path was checked",
	// Staging that is renamed into place by a gated publish.
	"rename_retry.go:createStage":              "a new, uniquely named staging file (os.CreateTemp, O_EXCL) beside its final name; renamed into place by renameReplacing",
	"ownerfile_other.go:createOwnerOnlyTemp":   "a new owner-only (0600) temporary file in the folder given; os.CreateTemp is O_EXCL",
	"ownerfile_windows.go:createOwnerOnlyTemp": "a new owner-only temporary file, CREATE_NEW with a private ACL set at creation",
	"deststage_unix.go:createDestStage":        "the destination's staging file, created O_EXCL inside a private (0700) staging folder held by handle",
	"deststage_windows.go:createDestStage":     "the destination's staging file, FILE_CREATE inside a private staging folder held by handle",
	// Opens that write nothing.
	"durable_publish.go:flushFileIn":               "Windows only: FlushFileBuffers needs write access; opens a file already there and writes no bytes",
	"deststage_windows.go:flushFolder":             "reopens a folder already there with FILE_WRITE_DATA only so FlushFileBuffers is allowed; writes no bytes",
	"destprivate_windows.go:openFolderForSecurity": "opens a folder for WRITE_DAC only when asked to set its permissions; no file data is written",
	// Callers of the program's own file-creating helpers (createStage,
	// createOwnerOnlyTemp, createDestStage, writeNewFile, outFolder.Create): each
	// one writes a new name only, in a folder it was given or has just made.
	"appbackup.go:App.exportAppBackupInto":            "outFolder.Create: the app backup's files, in an output folder checked against the sources",
	"catalog_export.go:App.ExportPortableCatalog":     "outFolder.Create: the portable catalog export, in an output folder checked against the sources",
	"outfolder.go:outFolder.WriteFile":                "outFolder.Create: a new file in the held output folder",
	"outfolder.go:outFolder.CopyIn":                   "outFolder.Create: a copy of a file into the held output folder",
	"span.go:App.spanWriteNext":                       "outFolder.Create: the next span segment, in the destination folder held and checked against the sources",
	"writer.go:App.writeChunk":                        "outFolder.Create: a package's files, in the destination folder held and checked against the sources",
	"bagit.go:writeBagItTags":                         "writeNewFile: the bag's tag files, in the new bag folder the export just made",
	"catalog_recover.go:trialCatalogOpenOn":           "writeNewFile: a trial copy of the catalog in a scratch folder made for the check",
	"catalogdb_backup.go:stageRestoreImport":          "writeNewFile: a copy of the backup's catalog in the work folder this operation made",
	"pipeline.go:App.BuildChunk":                      "writeNewFile: build files, in the build's own new staging folder",
	"pipeline.go:writeManifest":                       "writeNewFile: the manifest, in the build's own new staging folder",
	"pipeline.go:writeRestoreTxt":                     "writeNewFile: RESTORE.txt and its sidecars, in the build's own new staging folder",
	"store.go:Store.backupBeforeMigrate":              "writeNewFile: a copy of the catalog beside it before a migration, a new name",
	"store.go:Store.dailyBackup":                      "writeNewFile: the day's copy of the catalog beside it, a new name",
	"compare.go:App.saveCompareRun":                   "createStage: the saved comparison run, in the data folder's compare folder",
	"escrow.go:fetchEscrowArtifact":                   "createStage: a download into the escrow cache folder",
	"mirror.go:mirrorCopyFile":                        "createStage: a mirror copy on the destination, whose folder is checked against the sources first",
	"rename_retry.go:writeStage":                      "createStage: stages bytes beside their final name; renamed into place by renameReplacing",
	"session_signin.go:sessionAuth.publishSigninFile": "createStage: this run's sign-in file in Obelisk's private sign-in folder",
	"span.go:rejoinSegments":                          "createStage: the rejoined file, in the output folder the caller gave",
	"store.go:Store.writeCatalogJSON":                 "createStage: the catalog (catalog.json) in the data folder",
	"writer.go:copyFileAs":                            "createStage: a file copy on the destination, folder checked against the sources first",
	"writer.go:ringCopy":                              "createStage: a copy through the ring buffer to its destination, folder checked against the sources first",
	"config.go:App.publishConfig":                     "createOwnerOnlyTemp: the settings file, in the data folder",
	"session_signin.go:openSignInLink":                "createOwnerOnlyTemp: the sign-in page, in Obelisk's private sign-in folder",
	"destroot_stage.go:DestRoot.stagingFor":           "createDestStage: the staging file of a destination root that was checked against the sources",
	"writecheck.go:runWriteProbe":                     "probeFS.OpenFile: the write check's own probe file, removed after",
	"appbackup.go:preRestoreWriteFile":                "writeSecretFile: the safety copy of a file taken before an app-backup restore, in the data folder",
	"appbackup.go:App.RestoreAppBackup":               "writeStage: restored members staged beside the live files in the data folder (gate-only)",
	"burner.go:App.BurnNextOn":                        "writeStage: COPY-ID.txt in a staged package Obelisk built",
	"catalogdb_migrate.go:keepCatalogJSON":            "writeStage: keeps catalog.json's bytes beside it in the data folder",
	"catalogdb_migrate.go:writeCatalogStub":           "writeStage: the catalog.json pointer in the data folder",
	"escrow.go:writeEscrowDownloads":                  "writeStage: the escrow cache's record of its downloads",
	"heldsettings.go:App.saveHeldSettings":            "writeStage: settings held from a restore, in the data folder",
	"keystore_lock.go:App.publishKeystore":            "writeStage: a keystore and its previous generation, at the paths the user set (checked against the sources when saved)",
	"migrate.go:App.migrateDataDir":                   "copyFile: copies Obelisk's own files into the new data folder",
	"per_copy.go:App.refillFrom":                      "rejoinSegments: the rejoined payload in the staging folder being refilled",
	"per_copy.go:copyFolderInto":                      "copyFile: files from a copy into the staging folder being refilled",
	"per_copy.go:copyOwnFiles":                        "copyFile: Obelisk's own files from a copy into the staging folder being refilled",
	"per_copy.go:copyNamedFrom":                       "copyFile: named sidecars from a copy into the staging folder being refilled",
	"pipeline.go:writeStoreObserved":                  "writeStage: a keystore, at the path the user set (checked against the sources when saved)",
	"repair_make.go:App.makeRepairSet":                "copyFile: a second name for the payload in the repair work folder made inside the staged package",
	"restore_guard.go:copyForRepair":                  "copyFile: the payload and its par2 files into a work folder the restore made; the copy's folder is only read",
	"restore_notice.go:App.saveRestoreNote":           "writeSecretFile: the restore note, in the data folder",
	"scanhistory.go:App.recordScan":                   "writeStage: the scan history, in the data folder",
	"store.go:Store.writeJobsRows":                    "writeStage: the job board, in the data folder",
	"writer.go:App.RestoreChunk":                      "rejoinSegments: the rejoined payload in the restore's own work folder",
	"writer.go:copyFile":                              "copyFileAs: a copy to a destination path the caller gives (no replace)",
	"writer.go:copyFileOver":                          "copyFileAs: replaces only through the delete gate (copyFileOverCallers)",
	"rename_retry.go:writeSecretFile":                 "writeStage: owner-only (0600) file; callers are listed",
	// The write check: it creates a throwaway file in the folder it is testing.
	"writecheck.go:pathProbe.OpenFile": "the write check's own probe file, in the folder being tested; removed after",
	"writecheck.go:rootProbe.OpenFile": "the write check's own probe file, through a held folder handle; removed after",
}

// writableOpenFuncs gives, for each open function the test watches, the
// position of its flag (or access) argument. -1 means the call always writes or
// creates, so every caller must be listed. The program's own helpers that create
// files are watched too, so each caller of them is listed as well.
var writableOpenFuncs = map[string]int{
	"os.OpenFile": 1, "(*os.Root).OpenFile": 1, "syscall.Open": 1, "golang.org/x/sys/unix.Open": 1,
	"syscall.Openat": 2, "golang.org/x/sys/unix.Openat": 2, "golang.org/x/sys/unix.Openat2": -1,
	"golang.org/x/sys/windows.Open": 1,
	"os.Create":                     -1, "(*os.Root).Create": -1, "os.CreateTemp": -1, "os.WriteFile": -1, "(*os.Root).WriteFile": -1,
	"os.CopyFS": -1, "io/ioutil.WriteFile": -1, "io/ioutil.TempFile": -1,
	"syscall.Creat": -1, "golang.org/x/sys/unix.Creat": -1,
	"syscall.CreateFile": 1, "golang.org/x/sys/windows.CreateFile": 1,
	"golang.org/x/sys/windows.NtCreateFile": 1,
	// The program's own helpers that create files.
	"main.createOwnerOnlyTemp": -1, "main.createStage": -1, "main.writeNewFile": -1,
	"(*main.outFolder).Create": -1, "main.createDestStage": -1,
	// Functions built on those helpers: their callers are listed too.
	"main.writeStage": -1, "main.writeSecretFile": -1, "main.copyFileAs": -1, "main.copyFile": -1,
	// ringCopy and mirrorCopyFile have callers only in tests today, so no caller is listed for them.
	"main.ringCopy": -1, "main.rejoinSegments": -1, "main.mirrorCopyFile": -1,
	"(main.pathProbe).OpenFile": 1, "(main.rootProbe).OpenFile": 1, "(main.probeFS).OpenFile": 1,
}

// The Windows access bits that are plain reading.
const (
	winGenericRead    = 0x80000000
	winFileReadData   = 0x1 // also FILE_LIST_DIRECTORY
	winFileReadEA     = 0x8
	winFileExecute    = 0x20
	winFileReadAttrib = 0x80
	winReadControl    = 0x20000
	winSynchronize    = 0x100000
	winReadOnlyMask   = winGenericRead | winFileReadData | winFileReadEA | winFileExecute | winFileReadAttrib | winReadControl | winSynchronize

	winOpenExisting = 3 // CreateFile creation mode
	ntFileOpen      = 1 // NtCreateFile disposition
)

// openWriteBits are the open flags that write or create, by the values each
// platform's os package gives them.
var openWriteBits = map[string]uint64{
	"linux":   0x1 | 0x2 | 0x40 | 0x80 | 0x200 | 0x400,
	"darwin":  0x1 | 0x2 | 0x8 | 0x200 | 0x400 | 0x800,
	"windows": 0x1 | 0x2 | 0x40 | 0x80 | 0x200 | 0x400,
}

func constArg(info *types.Info, call *ast.CallExpr, pos int) (uint64, bool) {
	if pos >= len(call.Args) {
		return 0, false
	}
	tv, ok := info.Types[call.Args[pos]]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.Int {
		return 0, false
	}
	return constant.Uint64Val(tv.Value)
}

// writableOpenCall decides whether an open call can write. Unknown values count
// as writable.
func writableOpenCall(info *types.Info, goos, key string, call *ast.CallExpr) bool {
	pos := writableOpenFuncs[key]
	if pos < 0 {
		return true
	}
	v, ok := constArg(info, call, pos)
	if !ok {
		return true
	}
	switch key {
	case "syscall.CreateFile", "golang.org/x/sys/windows.CreateFile":
		if mode, ok := constArg(info, call, 4); !ok || mode != winOpenExisting {
			return true // creates or truncates, whatever the access
		}
		return v&^uint64(winReadOnlyMask) != 0
	case "golang.org/x/sys/windows.NtCreateFile":
		if disp, ok := constArg(info, call, 7); !ok || disp != ntFileOpen {
			return true
		}
		return v&^uint64(winReadOnlyMask) != 0
	}
	return v&openWriteBits[goos] != 0
}

// typeCheckFor parses this package's non-test Go files for goos (CGO off) and
// type-checks them against the compiled export data of their imports.
func typeCheckFor(t *testing.T, goos string) (*token.FileSet, []*ast.File, *types.Info) {
	t.Helper()
	run := func(args ...string) []byte {
		cmd := exec.Command(goTool(), args...)
		cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED=0")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go %s (GOOS=%s): %v", strings.Join(args, " "), goos, err)
		}
		return out
	}
	names := strings.Fields(string(run("list", "-f", `{{join .GoFiles "\n"}}`, ".")))
	exports := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(run("list", "-export", "-deps", "-f", "{{.ImportPath}}={{.Export}}", "."))), "\n") {
		if path, file, ok := strings.Cut(strings.TrimSpace(line), "="); ok && file != "" {
			exports[path] = file
		}
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		file, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		return io.NopCloser(bytes.NewReader(b)), nil
	})}
	if _, err := conf.Check("main", fset, files, info); err != nil {
		t.Fatalf("type-check (GOOS=%s): %v", goos, err)
	}
	return fset, files, info
}

func TestWritableOpens_AreAllListed(t *testing.T) {
	bad := map[string][]string{} // site -> platforms
	used := map[string]bool{}
	parsed := map[string]bool{}
	for _, goos := range []string{"linux", "windows", "darwin"} {
		fset, files, info := typeCheckFor(t, goos)
		sites := 0
		for _, f := range files {
			name := fset.Position(f.Pos()).Filename
			parsed[name] = true
			for _, decl := range f.Decls {
				fn := declName(decl)
				callee := map[*ast.Ident]bool{}
				ast.Inspect(decl, func(n ast.Node) bool {
					var id *ast.Ident
					var call *ast.CallExpr
					switch n := n.(type) {
					case *ast.CallExpr:
						call = n
						switch fun := n.Fun.(type) {
						case *ast.SelectorExpr:
							id = fun.Sel
						case *ast.Ident:
							id = fun
						}
						if id != nil {
							callee[id] = true
						}
					case *ast.Ident:
						// A watched function used as a value (stored, passed on)
						// cannot be judged by its arguments: it counts as writable.
						if callee[n] {
							return true
						}
						id = n
					default:
						return true
					}
					if id == nil {
						return true
					}
					o := info.Uses[id]
					if o == nil {
						return true
					}
					key := objKey(o)
					if _, watched := writableOpenFuncs[key]; !watched {
						return true
					}
					if call != nil && !writableOpenCall(info, goos, key, call) {
						return true
					}
					how := ""
					if call == nil {
						how = " (used as a value)"
					}
					where := name + ":" + fn
					sites++
					if _, ok := writableOpenAllowed[where]; ok {
						used[where] = true
						return true
					}
					at := fmt.Sprintf("%s:%d (%s): %s%s", name, fset.Position(id.Pos()).Line, fn, key, how)
					bad[at] = append(bad[at], goos)
					return true
				})
			}
		}
		if sites < 5 {
			t.Errorf("GOOS=%s: the scan found only %d writable opens; it is not seeing the code", goos, sites)
		}
	}
	var msgs []string
	for at, platforms := range bad {
		msgs = append(msgs, fmt.Sprintf("%s [%s]: opens for writing and is not listed in writableOpenAllowed; say why it may write there", at, strings.Join(platforms, ",")))
	}
	sort.Strings(msgs)
	for _, m := range msgs {
		t.Error(m)
	}
	for k, why := range writableOpenAllowed {
		file, _, _ := strings.Cut(k, ":")
		if strings.TrimSpace(why) == "" {
			t.Errorf("writableOpenAllowed lists %s without a reason", k)
		}
		if _, err := os.Stat(file); err != nil {
			t.Errorf("writableOpenAllowed lists %s, but %s is not on disk; remove it", k, file)
			continue
		}
		if parsed[file] && !used[k] { // used on at least one of the three platforms
			t.Errorf("writableOpenAllowed lists %s, which no longer opens for writing on any platform; remove it", k)
		}
	}
}
