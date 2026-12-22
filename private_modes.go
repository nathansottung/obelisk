package main

import "os"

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
const (
	privateFileMode os.FileMode = 0o600
	privateDirMode  os.FileMode = 0o700
)
