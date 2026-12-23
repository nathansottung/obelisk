//go:build !guionly

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The listing read behind Protection, file statuses and the folder tree, at about
// 150,000 files with their packages, on the database engine: the pass that reads
// each listing's file, hash and size, against the pass that read the file ID only,
// and against a correlated subquery in place of the key join. Skipped with -short
// and unless OBELISK_PERF is set, as the tree budget test is.
func TestCopyCreditScanBudget(t *testing.T) {
	if testing.Short() || os.Getenv("OBELISK_PERF") == "" {
		t.Skip("set OBELISK_PERF=1 to time the listing read at 150,000 files")
	}
	n := envInt("OBELISK_FILES", 150_000)
	prev := fileCopyGuard
	fileCopyGuard = nil
	defer func() { fileCopyGuard = prev }()
	s := openEngineStore(t, "sqlite", t.TempDir())
	coll := s.AddCollection("Scale")
	fo := s.AddFolder(coll.ID, "/srv/scale")
	s.BeginBatch()
	refs := make([]ChunkFileRef, 0, n)
	for i := 0; i < n; i++ {
		f, err := s.UpsertFileErr(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: fmt.Sprintf("Clients/%04d/RAW/DSC_%08d.NEF", i%2000, i),
			SizeBytes: 38_000_000 + int64(i%1000), HashAlg: "SHA256", Hash: fakeHash(i), Role: RoleOriginals})
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, ChunkFileRef{FileID: f.ID, RelPath: f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
	}
	if err := s.EndBatch(); err != nil {
		t.Fatal(err)
	}
	vol := s.AddVolume(Volume{Label: "SCALE-01", Kind: "HDD", Serial: "SCALE1"})
	s.BeginBatch()
	for k := 0; k*10_000 < n; k++ {
		part := refs[k*10_000 : min((k+1)*10_000, n)]
		ch, err := s.AddChunkErr(Chunk{CollectionID: coll.ID, Name: fmt.Sprintf("NSP-C%05d", k+1), Status: "VERIFIED", HashAlg: "SHA256", FileCount: len(part), Files: part})
		if err != nil {
			t.Fatal(err)
		}
		s.RecordCopy(ch, vol.ID, "D:/"+ch.Name, true)
	}
	if err := s.EndBatch(); err != nil {
		t.Fatal(err)
	}
	var ids []int
	s.mu.Lock()
	for _, ch := range s.c.Chunks {
		ids = append(ids, ch.ID)
	}
	b := s.be.(*dbBackend)
	s.mu.Unlock()
	best := func(name string, fn func() (int, error)) time.Duration {
		d := time.Hour
		for i := 0; i < 3; i++ {
			t0 := time.Now()
			got, err := fn()
			if err != nil || got != n {
				t.Fatalf("%s read %d rows (%v), want %d", name, got, err, n)
			}
			d = min(d, time.Since(t0))
		}
		return d
	}
	idsOnly := best("ids only", func() (int, error) {
		c := 0
		err := b.listingScan(ids, nil, true, func(int, ChunkFileRef) error { c++; return nil })
		return c, err
	})
	join := best("key join", func() (int, error) {
		c := 0
		err := b.listingHashScan(ids, func(int, int, string, int64) error { c++; return nil })
		return c, err
	})
	sub := best("correlated subquery", func() (int, error) {
		conn, err := b.conn()
		if err != nil {
			return 0, err
		}
		rows, err := conn.Query(`SELECT cf.chunk_id, cf.file_id, cf.sha256, cf.sha256 IS NULL,
			(SELECT f.sha256 FROM file f WHERE f.id = cf.file_id), cf.size_bytes, (SELECT f.size_bytes FROM file f WHERE f.id = cf.file_id)
			FROM chunk_file cf WHERE cf.list = 0 AND cf.chunk_id IN (SELECT value FROM json_each(?)) ORDER BY cf.chunk_id, cf.ord`, idsJSON(ids))
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		c := 0
		for rows.Next() {
			var chunk, file int
			var sha, fsha []byte
			var isNull bool
			var size, fsize *int64
			if err := rows.Scan(&chunk, &file, &sha, &isNull, &fsha, &size, &fsize); err != nil {
				return 0, err
			}
			c++
		}
		return c, rows.Err()
	})
	t0 := time.Now()
	prot, err := s.Protection(coll.ID)
	if err != nil || prot.TotalFiles != n || prot.Summary[StatusNotBackedUp] != 0 { // every file has a credited copy
		t.Fatalf("protection: %v %v", prot.Summary, err)
	}
	protection := time.Since(t0)
	t0 = time.Now()
	if _, err := s.FileStatuses(coll.ID); err != nil {
		t.Fatal(err)
	}
	statuses := time.Since(t0)
	t.Logf("\n=== listing read, %d files in %d packages, sqlite ===\nfile ID only (before)    %v\nid+hash+size, key join   %v\nid+hash+size, subquery   %v\nProtection               %v\nFileStatuses             %v",
		n, len(ids), idsOnly, join, sub, protection, statuses)
	if join > 2*time.Second || protection > 10*time.Second || statuses > 10*time.Second {
		t.Errorf("over budget: listing read %v (2s), Protection %v and FileStatuses %v (10s)", join, protection, statuses)
	}
}

// The cost of telling a file that has gone from its source (one stat of its folder,
// one of its parent folder, kept; one lstat of the file) at about 150,000 delta
// candidates whose bytes the volume holds under other paths. Skipped with -short and
// unless OBELISK_PERF is set.
func TestCopyCreditGoneFromSourceCost(t *testing.T) {
	if testing.Short() || os.Getenv("OBELISK_PERF") == "" {
		t.Skip("set OBELISK_PERF=1 to time the gone-from-source check at 150,000 files")
	}
	n := envInt("OBELISK_FILES", 150_000)
	prev := fileCopyGuard
	fileCopyGuard = nil
	defer func() { fileCopyGuard = prev }()
	s := openEngineStore(t, "sqlite", t.TempDir())
	app := &App{Store: s}
	coll := s.AddCollection("Scale")
	root := t.TempDir()
	fo := s.AddFolder(coll.ID, root)
	const dirs = 150
	for d := 0; d < dirs; d++ { // the folders are there, the files are not: they have gone
		if err := os.MkdirAll(filepath.Join(root, fmt.Sprintf("d%03d", d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.BeginBatch()
	refs := make([]ChunkFileRef, 0, n)
	for i := 0; i < n; i++ {
		f, err := s.UpsertFileErr(File{CollectionID: coll.ID, FolderID: fo.ID, RelPath: fmt.Sprintf("d%03d/f%08d.nef", i%dirs, i),
			SizeBytes: 38_000_000 + int64(i%1000), HashAlg: "SHA256", Hash: fakeHash(i)})
		if err != nil {
			t.Fatal(err)
		}
		// Held by a listing of no file, at another path: the bytes are on the volume.
		refs = append(refs, ChunkFileRef{RelPath: "elsewhere/" + f.RelPath, SizeBytes: f.SizeBytes, Hash: f.Hash})
	}
	if err := s.EndBatch(); err != nil {
		t.Fatal(err)
	}
	vol := s.AddVolume(Volume{Label: "SCALE-01", Kind: "HDD", Serial: "SCALE1"})
	s.BeginBatch()
	for k := 0; k*10_000 < n; k++ {
		part := refs[k*10_000 : min((k+1)*10_000, n)]
		ch, err := s.AddChunkErr(Chunk{CollectionID: coll.ID, Name: fmt.Sprintf("NSP-C%05d", k+1), Status: "VERIFIED", HashAlg: "SHA256", FileCount: len(part), Files: part})
		if err != nil {
			t.Fatal(err)
		}
		s.RecordCopy(ch, vol.ID, "D:/"+ch.Name, true)
	}
	if err := s.EndBatch(); err != nil {
		t.Fatal(err)
	}
	best := time.Hour
	var got int
	for i := 0; i < 3; i++ {
		t0 := time.Now()
		files, err := app.incrementalDelta(coll.ID, nil, vol.ID, BaseVolume, "")
		if err != nil {
			t.Fatal(err)
		}
		got = len(files)
		best = min(best, time.Since(t0))
	}
	t.Logf("incrementalDelta, volume base, %d files gone from a present source, bytes held elsewhere: %v (best of 3), %d offered", n, best, got)
	if got != 0 {
		t.Errorf("%d files offered, want 0", got)
	}
	if best > 5*time.Second {
		t.Errorf("over budget: %v (5s)", best)
	}
}
