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
	"io"
	"os"
	"sync"
)

// readBackKind says how a read-back was done.
type readBackKind string

const (
	// readBackUncached: opened to bypass the system's cache (Windows
	// FILE_FLAG_NO_BUFFERING, macOS F_NOCACHE).
	readBackUncached readBackKind = "uncached"
	// readBackDropped: the system was asked to drop its cached pages for the file
	// first (Linux posix_fadvise). A request the kernel may decline.
	readBackDropped readBackKind = "dropped"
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
	default:
		return "read back, possibly from the system's cache"
	}
}

// readBackBlock is the read size and buffer alignment. Reads that skip the cache
// need both a multiple of the volume's sector size; 4096 covers 512-byte and
// 4K-sector drives.
const readBackBlock = 4096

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

// alignedBuf returns n bytes whose address is a multiple of readBackBlock.
func alignedBuf(n int) []byte {
	b := make([]byte, n+readBackBlock)
	off := 0
	if r := int(addrOf(b) % readBackBlock); r != 0 {
		off = readBackBlock - r
	}
	return b[off : off+n]
}

// readBackStats counts the reads a write did, by kind, so the write can say how
// its files were read. Safe for concurrent use.
type readBackStats struct {
	mu                            sync.Mutex
	uncached, dropped, cachedRead int
}

func (s *readBackStats) add(k readBackKind) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch k {
	case readBackUncached:
		s.uncached++
	case readBackDropped:
		s.dropped++
	default:
		s.cachedRead++
	}
}

// kind is the weakest kind of any read counted: cached if any read was, else
// dropped if any was, else uncached. "" when nothing was read.
func (s *readBackStats) kind() readBackKind {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.cachedRead > 0:
		return readBackCached
	case s.dropped > 0:
		return readBackDropped
	case s.uncached > 0:
		return readBackUncached
	}
	return ""
}

// hashReadBack is the SHA-256 of the whole of f, read from its start past the
// system's cache where it can, with the kind of read done. f must have been
// synced. A cache-bypassing open that fails falls back to a normal read of f; a
// bypassing read that fails after it opened is an error, never a fall back, so a
// drive that cannot be read is not credited from memory.
func hashReadBack(f *os.File) (string, readBackKind, error) {
	if u, err := openUncachedRead(f); err == nil {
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
