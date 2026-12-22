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
	"appbackup.go:App.ExportAppBackup":                "exportAppBackupInto: a new app-backup file in the folder the user chose (checked against the sources)",
	"appbackup.go:App.autoExportInto":                 "exportAppBackupInto: a new app-backup file in the automatic export folder (checked against the sources)",
	"appbackup.go:App.exportAppBackupTo":              "exportAppBackupInto: a new app-backup file at the path given (checked against the sources)",
	"appbackup.go:App.maybeAutoExport":                "autoExportInto: the automatic export folder (checked against the sources)",
	"appbackup.go:finishAutoExport":                   "outFolder.WriteFile/CopyIn: into a held output folder, checked against the sources when it was opened",
	"appbackup.go:App.copyPreRestore":                 "preRestoreWriteFile: a safety copy of a file in the data folder before a restore",
	"bagit.go:App.exportBagForChunks":                 "outFolder.WriteFile/CopyIn: into a held output folder, checked against the sources when it was opened",
	"burner.go:App.carryEccToNextDisc":                "copyFileOver: replaces a staged .ecc file Obelisk made (copyFileOverCallers)",
	"catalog_recover.go:runCatalogRecovery":           "installRecoveredCatalog: a new data folder the user named, claimed with its owner file",
	"catalog_upgrade.go:App.runCatalogUpgrade":        "migrateCatalogToDB: moves the data folder's own catalog into catalog.db",
	"catalogdb_backup.go:checkDBCopy":                 "checkOlderDBCopy: a private temporary copy beside the file checked",
	"catalogdb_backup.go:dbBackend.dailyBackup":       "snapshot: a new copy of the catalog database in the data folder",
	"catalogdb_backup.go:dbBackend.snapshot":          "vacuumCopy and checkDBCopy: a new catalog database copy in the data folder",
	"catalogdb_backup.go:init":                        "stageRestoreImport is stored as a value for the app-backup restore (gate-only)",
	"catalogdb_migrate.go:finishCatalogMove":          "keepCatalogJSON, replaceWithStub: the data folder's own catalog files",
	"catalogdb_migrate.go:migrateCatalogToDB":         "moveCatalog, finishCatalogMove: the data folder's own catalog files",
	"catalogdb_migrate.go:moveCatalog":                "keepCatalogJSON, replaceWithStub: the data folder's own catalog files",
	"catalogdb_migrate.go:replaceWithStub":            "writeCatalogStub: the catalog.json pointer in the data folder",
	"catalogdb_store.go:init":                         "openDBBackend is stored as the opener of the catalog database in the data folder",
	"catalogdb_store.go:openDBBackend":                "migrateCatalogToDB: the data folder's own catalog files",
	"copy_id.go:writeCopyIDFile":                      "outFolder.WriteFile/CopyIn: into a held output folder, checked against the sources when it was opened",
	"escrow.go:App.FetchEscrowCache":                  "fetchEscrowArtifact: downloads into the escrow cache folder",
	"escrow.go:App.WriteEscrowBundle":                 "writeEscrowBundleIn, outFolder.WriteFile: a new bundle folder in the output folder (checked against the sources)",
	"escrow.go:App.placeEscrowFile":                   "outFolder.WriteFile/CopyIn: into a held output folder, checked against the sources when it was opened",
	"escrow.go:App.writeEscrowBundleIn":               "placeEscrowFile and outFolder.WriteFile: into the new bundle folder in a held output folder",
	"escrow.go:App.writeEscrowBundleTo":               "writeEscrowBundleIn: a new bundle in the output folder given (checked against the sources)",
	"escrow.go:publishEscrowDownload":                 "writeEscrowDownloads: the cache's record of its downloads",
	"finalize.go:App.writeFinalizeSidecar":            "outFolder.WriteFile/CopyIn: into a held output folder, checked against the sources when it was opened; and writeSidecarEscrow",
	"finalize.go:App.writeSidecarEscrow":              "writeEscrowBundleTo: the seal sidecar's folder on the medium (checked against the sources)",
	"keystore_lock.go:App.recoverKeystore":            "publishKeystore: a keystore at a path the user set (checked against the sources when saved)",
	"migrate.go:App.MigrateLegacyDataDir":             "migrateDataDir: copies Obelisk's own files into the new data folder",
	"pipeline.go:App.GenerateKey":                     "publishKeystore, recoverKeystore: the keystores at the paths the user set (checked against the sources when saved)",
	"pipeline.go:App.syncKeystores":                   "publishKeystore, recoverKeystore: the keystores at the paths the user set (checked against the sources when saved)",
	"pipeline.go:writeStore":                          "writeStoreObserved: a keystore at the given path (only the keystore paths the user set)",
	"recoverykit.go:App.BuildRecoveryKit":             "outFolder.WriteFile/CopyIn: into a held output folder, checked against the sources when it was opened; and writeEscrowBundleTo",
	"removal.go:App.writeStructureExportTo":           "outFolder.WriteFile/CopyIn: into a held output folder, checked against the sources when it was opened",
	"repair_make.go:App.makeRepairFiles":              "makeRepairSet: a work folder inside the staged package",
	"span.go:copyPar2Set":                             "outFolder.WriteFile/CopyIn: into a held output folder, checked against the sources when it was opened",
	"span.go:copySidecars":                            "outFolder.WriteFile/CopyIn: into a held output folder, checked against the sources when it was opened",
	"tarpkg.go:extractTarRecording":                   "extractTarFile: members restored into the held restore root",
	"appbackup.go:App.reopenAfterRefusal":             "OpenStore: reopens the app's own data folder",
	"bagit.go:App.ExportBag":                          "exportBagForChunks: a new bag in a held output folder, checked against the sources",
	"bagit.go:App.ExportPackageBag":                   "exportBagForChunks: a new bag in a held output folder, checked against the sources",
	"catalog_recover.go:trialCatalogOpen":             "trialCatalogOpenOn: a scratch folder made for the check (the system temp folder, or inside the new data folder being recovered)",
	"dataowner.go:acquireDataDir":                     "lockDataDir: the owner and lock file of the data folder",
	"gui_inventory.go:runGUIInventory":                "produceGUIInventory: the inventory file at the absolute output path given on the command line; checked for shape and same-folder, not against registered sources (a disposable run with no catalog)",
	"main.go:main":                                    "OpenStore, acquireDataDir: the app's own data folder; runGUIInventory: the command-line inventory",
	"main.go:api":                                     "API handlers: RestoreChunk and RestoreFileVersion (restore guard), ExportBag, ExportPackageBag, ExportAppBackup and BuildRecoveryKit (outFolderGate); each user-chosen folder is checked against the sources before the call. One entry covers the whole handler, so review any new write call added there",
	"store.go:OpenStore":                              "openStore: the app's own data folder",
	"store.go:openStore":                              "openStoreOn: the app's own data folder",
	"store.go:openStoreOn":                            "acquireDataDir: the app's own data folder",
	"versions.go:App.RestoreFileVersion":              "RestoreChunk: restores into a folder checked by the restore guard (openRestoreTarget)",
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

// Not followed: a path held in a struct field, reached through a method
// receiver, or passed as a non-string parameter (a struct, a handle, an
// interface). That is acceptable here because every write the program makes
// ends in one of the seeds or helpers below, each listed by its own function,
// so such a path is caught at the function that finally writes; the rule only
// adds the string-parameter wrappers so that new callers of them are reviewed.
//
// pathParam gives, for each seed, the position of the argument that names where
// it writes. A function that passes one of its own string (or []string)
// parameters there, directly or through a local variable, filepath.Join,
// path.Join, +, Dir, Clean, FromSlash, ToSlash or Sprintf, is watched too, and
// so on until nothing new is added (derivedWritableFuncs). Its callers must then
// be listed like the seeds' callers.
var pathParam = map[string]int{
	"os.OpenFile": 0, "(*os.Root).OpenFile": 0, "os.Create": 0, "(*os.Root).Create": 0, "os.CreateTemp": 0,
	"os.WriteFile": 0, "(*os.Root).WriteFile": 0, "os.CopyFS": 0, "io/ioutil.WriteFile": 0, "io/ioutil.TempFile": 0,
	"syscall.Open": 0, "golang.org/x/sys/unix.Open": 0, "syscall.Openat": 1, "golang.org/x/sys/unix.Openat": 1,
	"golang.org/x/sys/windows.Open": 0, "syscall.Creat": 0, "golang.org/x/sys/unix.Creat": 0,
	"syscall.CreateFile": 0, "golang.org/x/sys/windows.CreateFile": 0,
	"main.createOwnerOnlyTemp": 0, "main.createStage": 0, "main.writeNewFile": 0, "(*main.outFolder).Create": 0,
	"main.writeStage": 0, "main.writeSecretFile": 0, "main.copyFileAs": 1, "main.copyFile": 1, "main.ringCopy": 1,
	"main.rejoinSegments": 1, "main.mirrorCopyFile": 1,
	"(main.pathProbe).OpenFile": 0, "(main.rootProbe).OpenFile": 0, "(main.probeFS).OpenFile": 0,
}

// flowStops are listed functions that open a file only to flush it. The path flow does not continue
// through them, and they are not watched as wrappers (they are listed on their
// own).
var flowStops = map[string]bool{
	"main.flushFileIn": true, "main.syncFile": true, "main.flushFile": true,
}

// flowEnds are calls whose string result does not carry a path on, even when a
// path is passed in (a base name, an extension, a number, a hash, a message).
var flowEnds = map[string]bool{
	"path/filepath.Base": true, "path.Base": true, "path/filepath.Ext": true, "path.Ext": true,
	"encoding/hex.EncodeToString": true, "fmt.Errorf": true, "fmt.Sprint": true, "fmt.Sprintln": true,
	"main.sha256Hex": true, "main.randomHex": true,
}

// pathFuncs build a path from their arguments; the flow runs through them.
var pathFuncs = map[string]bool{
	"path/filepath.Join": true, "path/filepath.Dir": true, "path/filepath.Clean": true,
	"path/filepath.FromSlash": true, "path/filepath.ToSlash": true,
	"path.Join": true, "path.Dir": true, "path.Clean": true, "fmt.Sprintf": true,
}

// pathCarrier reports whether a parameter of this type can carry a path.
func pathCarrier(t types.Type) bool {
	// A held output folder or destination root stands for the path it was opened on.
	if ptr, ok := t.(*types.Pointer); ok {
		if n, ok := ptr.Elem().(*types.Named); ok {
			switch n.Obj().Name() {
			case "outFolder", "DestRoot":
				return true
			}
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Kind() == types.String
	case *types.Slice:
		b, ok := u.Elem().Underlying().(*types.Basic)
		return ok && b.Kind() == types.String
	}
	return false
}

// derivedWritableFuncs returns the functions (and package-level func variables
// holding a function literal) that pass a path parameter into a watched call,
// by key, with the positions of those parameters. It repeats until no function
// is added.
func derivedWritableFuncs(files []*ast.File, info *types.Info) map[string][]int {
	type fnInfo struct {
		key    string
		params []*types.Var
		body   ast.Node
	}
	paramsOf := func(ft *ast.FuncType) []*types.Var {
		var out []*types.Var
		if ft.Params == nil {
			return out
		}
		for _, f := range ft.Params.List {
			if len(f.Names) == 0 {
				out = append(out, nil)
			}
			for _, n := range f.Names {
				v, _ := info.Defs[n].(*types.Var)
				out = append(out, v)
			}
		}
		return out
	}
	var fns []fnInfo
	for _, f := range files {
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Body == nil {
					continue
				}
				if o := info.Defs[d.Name]; o != nil {
					fns = append(fns, fnInfo{objKey(o), paramsOf(d.Type), d.Body})
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					vs, ok := sp.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, name := range vs.Names {
						if i >= len(vs.Values) {
							continue
						}
						if lit, ok := vs.Values[i].(*ast.FuncLit); ok {
							if o := info.Defs[name]; o != nil {
								fns = append(fns, fnInfo{objKey(o), paramsOf(lit.Type), lit.Body})
							}
						}
					}
				}
			}
		}
	}
	pos := map[string][]int{}
	for k, v := range pathParam {
		pos[k] = []int{v}
	}
	for changed := true; changed; {
		changed = false
		for _, fn := range fns {
			// Which parameters reach which local variables.
			env := map[*types.Var]uint64{}
			for i, p := range fn.params {
				if p != nil && i < 64 && pathCarrier(p.Type()) {
					env[p] |= 1 << uint(i)
				}
			}
			var derive func(e ast.Expr) uint64
			derive = func(e ast.Expr) uint64 {
				switch e := e.(type) {
				case *ast.Ident:
					if v, ok := info.Uses[e].(*types.Var); ok {
						return env[v]
					}
					if v, ok := info.Defs[e].(*types.Var); ok {
						return env[v]
					}
				case *ast.ParenExpr:
					return derive(e.X)
				case *ast.BinaryExpr:
					if e.Op == token.ADD {
						return derive(e.X) | derive(e.Y)
					}
				case *ast.IndexExpr:
					return derive(e.X)
				case *ast.CallExpr:
					var id *ast.Ident
					switch fun := e.Fun.(type) {
					case *ast.SelectorExpr:
						id = fun.Sel
					case *ast.Ident:
						id = fun
					}
					isConv := info.Types[e.Fun].IsType()
					if id != nil && !isConv {
						o := info.Uses[id]
						if o == nil {
							return 0
						}
						k := objKey(o)
						if flowEnds[k] || strings.HasPrefix(k, "strconv.") {
							return 0
						}
						// The path flows through the path functions, and through any
						// other call (the program's own helpers included) whose
						// first result is a string or a list of strings.
						if !pathFuncs[k] {
							rt := info.Types[e].Type
							if tup, ok := rt.(*types.Tuple); ok {
								if tup.Len() == 0 {
									return 0
								}
								rt = tup.At(0).Type()
							}
							if rt == nil || !pathCarrier(rt) {
								return 0
							}
						}
					}
					var m uint64
					for _, a := range e.Args {
						m |= derive(a)
					}
					return m
				}
				return 0
			}
			envChanged := false
			assign := func(lhs ast.Expr, m uint64) {
				if id, ok := lhs.(*ast.Ident); ok && m != 0 {
					v, _ := info.Defs[id].(*types.Var)
					if v == nil {
						v, _ = info.Uses[id].(*types.Var)
					}
					if v != nil && env[v]|m != env[v] {
						env[v] |= m
						envChanged = true
					}
				}
			}
			for again := true; again; {
				envChanged = false
				ast.Inspect(fn.body, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.AssignStmt:
						if len(n.Lhs) == len(n.Rhs) {
							for i := range n.Lhs {
								assign(n.Lhs[i], derive(n.Rhs[i]))
							}
						} else if len(n.Rhs) == 1 {
							for _, l := range n.Lhs {
								assign(l, derive(n.Rhs[0]))
							}
						}
					case *ast.RangeStmt:
						m := derive(n.X)
						if n.Key != nil {
							assign(n.Key, m)
						}
						if n.Value != nil {
							assign(n.Value, m)
						}
					case *ast.ValueSpec:
						for i, name := range n.Names {
							if i < len(n.Values) {
								assign(name, derive(n.Values[i]))
							}
						}
					}
					return true
				})
				again = envChanged
			}
			// Calls to watched functions whose path argument comes from a parameter.
			var reach uint64
			ast.Inspect(fn.body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				var id *ast.Ident
				switch fun := call.Fun.(type) {
				case *ast.SelectorExpr:
					id = fun.Sel
				case *ast.Ident:
					id = fun
				}
				if id == nil {
					return true
				}
				o := info.Uses[id]
				if o == nil {
					return true
				}
				if flowStops[objKey(o)] {
					return true
				}
				for _, p := range pos[objKey(o)] {
					if p < len(call.Args) {
						reach |= derive(call.Args[p])
					}
				}
				return true
			})
			for i := 0; i < 64; i++ {
				if reach&(1<<uint(i)) == 0 {
					continue
				}
				have := false
				for _, p := range pos[fn.key] {
					have = have || p == i
				}
				if !have {
					pos[fn.key] = append(pos[fn.key], i)
					changed = true
				}
			}
		}
	}
	out := map[string][]int{}
	for k, v := range pos {
		if _, isSeed := pathParam[k]; !isSeed && !flowStops[k] {
			out[k] = v
		}
	}
	return out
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
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}}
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
	derivedAll := map[string]bool{}
	for _, goos := range []string{"linux", "windows", "darwin"} {
		fset, files, info := typeCheckFor(t, goos)
		sites := 0
		derived := derivedWritableFuncs(files, info)
		for k := range derived {
			derivedAll[k] = true
		}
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
					_, watched := writableOpenFuncs[key]
					if _, isDerived := derived[key]; !watched && !isDerived {
						return true
					}
					if watched && call != nil && !writableOpenCall(info, goos, key, call) {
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
	var names []string
	for k := range derivedAll {
		names = append(names, k)
	}
	sort.Strings(names)
	t.Logf("%d functions are watched because they pass a path parameter into a watched call: %s", len(names), strings.Join(names, " "))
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
