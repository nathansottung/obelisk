package main

import (
	"os"
	"path/filepath"
	"strings"
)

// private_modes.go — what Obelisk keeps for itself is private to its owner.
//
// The catalog, the settings, the job board, the backups and exports Obelisk makes,
// the escrow cache and the data folder itself hold paths, hashes, drive serials and
// names. On a shared Linux or macOS computer they are made 0600 in a 0700 folder.
// An existing folder with wider modes is tightened when Obelisk starts.
//
// This is only for paths Obelisk makes for itself. Packages written to a
// destination, the folders around them, source folders and restore output keep
// their normal modes, so a hand restore by another account still works.
// Windows is unchanged: folder rights there are ACLs, a separate matter.
//
// privateFileMode (private_modes_unix.go, private_modes_windows.go) is 0600 on Unix
// and the old 0644 on Windows, where a mode below 0077 would give a file a locked
// ACL that the catalog files never had.
const privateDirMode os.FileMode = 0o700

// dirModeUnder is the mode for a folder made at path: owner-only inside the data
// folder, the usual 0755 anywhere else (a user-chosen folder).
func dirModeUnder(dataDir, path string) os.FileMode {
	if dataDir != "" {
		if rel, err := filepath.Rel(dataDir, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return privateDirMode
		}
	}
	return 0o755
}
