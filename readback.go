package main

// readback.go — reading a file back off a drive after it was written, and saying
// how it was read.
//
// A read right after a write can be answered from the operating system's file
// cache, which proves the bytes reached memory, not the drive. Where the platform
// can read past the cache the read-back does (readback_*.go); where it cannot, or
// the file system refuses, it reads normally and says so. What counts as verified
// is the same either way; only the record of how it was read differs.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"sync"
)

// errNoUncachedRead marks "this system or file system cannot read past the cache
// here". Only an error wrapping it makes a read-back fall back to a normal read.
var errNoUncachedRead = errors.New("cannot read past the system's cache here")

// readBackKind says how a read-back was done.
type readBackKind string

const (
	// readBackUncached: opened to bypass the system's cache (Windows
	// FILE_FLAG_NO_BUFFERING).
	readBackUncached readBackKind = "uncached"
	// readBackDropped: the system was asked to drop its cached pages for the file
	// first (Linux posix_fadvise). A request the kernel may decline.
	readBackDropped readBackKind = "dropped"
	// readBackCacheOff: the cache was turned off for the file (macOS F_NOCACHE),
	// which does not drop pages that were already cached.
	readBackCacheOff readBackKind = "cacheoff"
	// readBackCached: a normal read, which the system's cache may have answered.
	readBackCached readBackKind = "cached"
)

// Words is the kind in plain words, for a job note.
func (k readBackKind) Words() string {
	switch k {
	case readBackUncached:
		return "read from the drive, past the system's cache"
	case readBackDropped:
		return "read back after asking the system to drop its cache (the system may not have)"
	case readBackCacheOff:
		return "read with the system's cache turned off (pages already cached may still have answered)"
	default:
		return "read back, possibly from the system's cache"
	}
}

// readBackBlock is the unit of read size. Reads that skip the cache need a
// multiple of the volume's sector size; 4096 covers 512-byte and 4K-sector drives.
// readBackAlign is the buffer address alignment, a multiple of any sector size.
const (
	readBackBlock = 4096
	readBackAlign = 64 << 10
)

// openUncachedRead gives a reader for the whole of f, from its start, that
// does not take its bytes from the system's cache, or an error when this platform
// or file system cannot. The caller closes it. A variable so tests can make it fail.
var openUncachedRead = func(f *os.File) (*uncachedReader, error) { return openUncachedReadOS(f) }

// uncachedReader is what openUncachedRead gives.
type uncachedReader struct {
	io.Reader
	Close func() error
	Kind  readBackKind
}

// alignedBuf returns n bytes whose address is a multiple of readBackAlign.
func alignedBuf(n int) []byte {
	b := make([]byte, n+readBackAlign)
	off := 0
	if r := int(addrOf(b) % readBackAlign); r != 0 {
		off = readBackAlign - r
	}
	return b[off : off+n]
}

// readBackStats counts the reads of one folder's writes, by kind, so the write can
// say how its files were read. It is per folder, not per file: a note built from it
// can only be weaker than the strongest read, never stronger than the weakest one
// done. Safe for concurrent use.
type readBackStats struct {
	mu     sync.Mutex
	counts map[readBackKind]int
}

// readBackRank orders the kinds, weakest first.
var readBackRank = []readBackKind{readBackCached, readBackDropped, readBackCacheOff, readBackUncached}

func (s *readBackStats) add(k readBackKind) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.counts == nil {
		s.counts = map[readBackKind]int{}
	}
	s.counts[k]++
}

// kind is the weakest kind of any read counted; "" when nothing was read.
func (s *readBackStats) kind() readBackKind {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range readBackRank {
		if s.counts[k] > 0 {
			return k
		}
	}
	return ""
}

// hashReadBack is the SHA-256 of the whole of f, read from its start past the
// system's cache where it can, with the kind of read done. f must have been
// synced. Only an open that says it cannot be done here (errNoUncachedRead) falls
// back to a normal read of f. Any other error, a failed sync or a drive that is not
// ready included, and any failed bypassing read, is returned: a drive that cannot be
// read is not credited from memory.
func hashReadBack(f *os.File) (string, readBackKind, error) {
	u, oerr := openUncachedRead(f)
	if oerr != nil && !errors.Is(oerr, errNoUncachedRead) {
		return "", readBackCached, oerr
	}
	if oerr == nil {
		h, herr := hashAligned(u.Reader)
		cerr := u.Close()
		if herr != nil {
			return "", u.Kind, herr
		}
		return h, u.Kind, cerr
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", readBackCached, err
	}
	h, err := hashAligned(f)
	return h, readBackCached, err
}

// hashAligned hashes r through a buffer a cache-bypassing read accepts.
func hashAligned(r io.Reader) (string, error) {
	h := sha256.New()
	buf := alignedBuf(1 << 20)
	for {
		n, err := r.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			return hex.EncodeToString(h.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}
