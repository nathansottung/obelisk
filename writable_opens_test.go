//go:build !guionly

package main

// writable_opens_test.go: every place the program opens a file or folder for
// writing is listed, with a reason. A new writable open that is not listed
// fails this test, so it gets looked at: is the target ever a source folder,
// or anywhere Obelisk is not meant to write?
//
// It reads the source for the current platform (run it on Windows, Linux and
// macOS; CI covers Linux and Windows). Opens it cannot prove read-only (a flag
// or access mask that is not a constant) count as writable.

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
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
	"gui_inventory.go:produceGUIInventory": "stages the inventory file in the output folder's parent, under a new temporary name",
	// Staging that is renamed into place by a gated publish.
	"rename_retry.go:createStage":              "a new, uniquely named staging file (os.CreateTemp, O_EXCL) beside its final name; renamed into place by renameReplacing",
	"ownerfile_other.go:createOwnerOnlyTemp":   "a new owner-only (0600) temporary file in the folder given; os.CreateTemp is O_EXCL",
	"ownerfile_windows.go:createOwnerOnlyTemp": "a new owner-only temporary file, CREATE_NEW with a private ACL set at creation",
	"deststage_unix.go:createDestStage":        "the destination's staging file, created O_EXCL inside a private (0700) staging folder held by handle",
	"deststage_windows.go:createDestStage":     "the destination's staging file, FILE_CREATE inside a private staging folder held by handle",
	// Opens that write nothing.
	"durable_publish.go:flushFileIn":               "Windows only: FlushFileBuffers needs write access; opens a file already there and writes no bytes",
	"destprivate_windows.go:openFolderForSecurity": "opens a folder for WRITE_DAC only when asked to set its permissions; no file data is written",
	// The write check: it creates a throwaway file in the folder it is testing.
	"writecheck.go:pathProbe.OpenFile": "the write check's own probe file, in the folder being tested; removed after",
	"writecheck.go:rootProbe.OpenFile": "the write check's own probe file, through a held folder handle; removed after",
}

// writableOpenOnSomePlatforms are listed entries that write only where the
// platform's constants make them so (the same file is read-only on others), so
// the "no longer writes" check skips them.
var writableOpenOnSomePlatforms = map[string]bool{"durable_publish.go:flushFileIn": true}

// openFlagArg and openAccessArg give the position of the flag or access
// argument of each open function the test watches. -1 means the call is always
// a writable open (it creates or truncates).
var writableOpenFuncs = map[string]int{
	"os.OpenFile": 1, "(*os.Root).OpenFile": 1, "syscall.Open": 1, "golang.org/x/sys/unix.Open": 1,
	"golang.org/x/sys/unix.Openat": 2, "golang.org/x/sys/unix.Openat2": -2,
	"os.Create": -1, "(*os.Root).Create": -1, "os.CreateTemp": -1, "os.WriteFile": -1, "(*os.Root).WriteFile": -1,
	"syscall.Creat": -1, "golang.org/x/sys/unix.Creat": -1,
	"syscall.CreateFile": 1, "golang.org/x/sys/windows.CreateFile": 1,
	"golang.org/x/sys/windows.NtCreateFile": 1,
}

// writeFlagBits are the open(2) flags that make an open writable (as Go
// defines them on the platform being scanned) and the Windows access bits that
// are not plain reading.
const (
	winGenericRead    = 0x80000000
	winFileReadData   = 0x1
	winFileReadEA     = 0x8
	winFileReadAttrib = 0x80
	winReadControl    = 0x20000
	winSynchronize    = 0x100000
	winReadOnlyMask   = winGenericRead | winFileReadData | winFileReadEA | winFileReadAttrib | winReadControl | winSynchronize | 0x2 /* FILE_LIST_DIRECTORY shares bit 1 */ | 0x20 /* FILE_EXECUTE */
)

// writable decides whether an open call with this flag or access argument can
// write. Unknown values count as writable.
func writableOpenCall(info *types.Info, key string, call *ast.CallExpr) bool {
	pos := writableOpenFuncs[key]
	if pos == -1 {
		return true
	}
	if pos == -2 { // openat2: flags are in a struct; treat as writable
		return true
	}
	if pos >= len(call.Args) {
		return true
	}
	tv, ok := info.Types[call.Args[pos]]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.Int {
		return true
	}
	v, ok := constant.Uint64Val(tv.Value)
	if !ok {
		return true
	}
	if strings.Contains(key, "windows.") || key == "syscall.CreateFile" {
		return v&^uint64(winReadOnlyMask) != 0
	}
	// O_RDONLY is 0; O_WRONLY, O_RDWR, O_APPEND, O_CREAT and O_TRUNC all write
	// or create. Go gives them platform values: use the package's own.
	return v&uint64(openWriteBits()) != 0
}

func TestWritableOpens_AreAllListed(t *testing.T) {
	fset, files, info := typeCheckPackage(t)
	var bad, seenSites []string
	used := map[string]bool{}
	for _, f := range files {
		name := fset.Position(f.Pos()).Filename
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
				if call != nil && !writableOpenCall(info, key, call) {
					return true
				}
				how := ""
				if call == nil {
					how = " (used as a value)"
				}
				where := name + ":" + fn
				at := fmt.Sprintf("%s:%d (%s): %s%s", name, fset.Position(id.Pos()).Line, fn, key, how)
				seenSites = append(seenSites, at)
				if _, ok := writableOpenAllowed[where]; ok {
					used[where] = true
					return true
				}
				bad = append(bad, at+": opens for writing and is not listed in writableOpenAllowed; say why it may write there")
				return true
			})
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
	if len(seenSites) < 5 {
		t.Errorf("the scan found only %d writable opens; it is not seeing the code", len(seenSites))
	}
	parsed := map[string]bool{}
	for _, f := range files {
		parsed[fset.Position(f.Pos()).Filename] = true
	}
	for k, why := range writableOpenAllowed {
		file, _, _ := strings.Cut(k, ":")
		if strings.TrimSpace(why) == "" {
			t.Errorf("writableOpenAllowed lists %s without a reason", k)
		}
		if parsed[file] && !used[k] && !writableOpenOnSomePlatforms[k] { // another platform's file is checked on that platform
			t.Errorf("writableOpenAllowed lists %s, which no longer opens for writing; remove it", k)
		}
	}
}
