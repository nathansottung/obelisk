//go:build !guionly

package main

// catalogdb_journal.go — a start after a crash in the middle of a change of the
// catalog database's journal mode.
//
// The catalog runs in WAL mode. It leaves it only when a restore closes it to replace
// it (releaseCatalogDB), and enters it when a catalog that came in another mode is
// first opened (enableWAL): one a restore put in place, one made by a data folder move,
// or a backup copied in by hand. Each change rewrites the mode in the first page, under
// a rollback journal, catalog.db-journal. A process that stops before SQLite removes
// the journal leaves it live: SQLite must roll it back before anything is read, and the
// read-only look every open starts with (classifyExisting) may not.

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
)

// sqliteJournalMagic starts a live rollback journal, and ends one that names a
// super-journal.
var sqliteJournalMagic = []byte{0xd9, 0xd5, 0x05, 0xf9, 0x20, 0xa1, 0x63, 0xd7}

// rollBackModeChange lets SQLite roll back the journal a crash left beside path, the
// live catalog of a data folder this process owns. It does so only for the journal of a
// change of path's own journal mode, beside a catalog this version can change. In every
// other case, and when SQLite cannot, it changes nothing, and the open that follows
// gives its usual refusal.
func rollBackModeChange(path string) {
	path, err := filepath.Abs(path)
	if err != nil || strings.ContainsRune(path, '?') || checkCatalogDBLocal(filepath.Dir(path)) != nil || !modeChangeJournal(path) {
		return
	}
	// What is on disk now, read as if the journal were not there: the mode is all that
	// differs.
	d := &catalogDB{path: path}
	if d.classify(catalogDBReadOnlyDSN(path)+"&immutable=1") != nil || d.readOnly {
		return
	}
	db, err := sql.Open(catalogDBDriver, catalogDBDSN(path))
	if err != nil {
		return
	}
	defer db.Close()
	var n int
	_ = db.QueryRow(`SELECT count(*) FROM sqlite_schema`).Scan(&n) // SQLite rolls back before it reads
}

// modeChangeJournal reports whether the journal beside the database at path was
// written by a change of that database's journal mode: it holds one page, the first,
// and that page is the database's own but for the mode and the change counters. Rolling
// it back can then change nothing else, so the journal of another database, left or
// copied here, never reaches the catalog.
func modeChangeJournal(path string) bool {
	const head, maxPage = 28, 65536
	for _, p := range []string{path, path + "-journal"} {
		if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() || p != path && fi.Size() > 3*maxPage {
			return false
		}
	}
	if fi, err := os.Lstat(path + "-wal"); err == nil && fi.Size() > 0 {
		return false
	}
	j, err := readFileRetrying(path + "-journal")
	if err != nil || len(j) < head || !bytes.HasPrefix(j, sqliteJournalMagic) {
		return false
	}
	field := func(i int) int { return int(binary.BigEndian.Uint32(j[8+4*i:])) }
	records, pages, sector, size := field(0), field(2), field(3), field(4)
	if records != 1 || sector < head || size < 512 || size > maxPage || len(j) != sector+4+size+4 ||
		binary.BigEndian.Uint32(j[sector:]) != 1 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	page := make([]byte, size)
	if fi, err := f.Stat(); err != nil || fi.Size() != int64(pages)*int64(size) {
		return false
	}
	if _, err := f.ReadAt(page, 0); err != nil {
		return false
	}
	was := j[sector+4 : sector+4+size]
	for _, b := range [][]byte{page, was} {
		if b[18] != b[19] || b[18] != 1 && b[18] != 2 { // 1 is a rollback journal, 2 is WAL
			return false
		}
		clear(b[18:20])  // the read and write mode
		clear(b[24:28])  // the change counter
		clear(b[92:100]) // the change counter again, and the SQLite version
	}
	return bytes.Equal(page, was)
}
