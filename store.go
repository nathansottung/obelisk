package main

// store.go — the catalog.
//
// v1 deliberately uses a single JSON file with atomic writes instead of
// SQLite: zero CGO, zero external services, trivially inspectable with
// any text editor 30 years from now. The Store interface surface is
// small; swapping in SQLite (modernc.org/sqlite, pure Go) later touches
// only this file.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// normPath canonicalises a filesystem path for comparison: cleaned, forward-
// slashed, and case-folded on case-insensitive platforms (Windows). This lets
// copy matching survive separator/case differences between how a copy's path
// was stored and how a verify destination is later typed (e.g. T:/ vs T:\).
func normPath(p string) string {
	if p == "" {
		return ""
	}
	p = filepath.ToSlash(filepath.Clean(p))
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// pathRelated reports whether a and b name the same location or one contains the
// other, comparing at path-segment boundaries (so /a/b never matches /a/bc).
func pathRelated(a, b string) bool {
	a, b = normPath(a), normPath(b)
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// underScopePrefix reports whether a file's full (folder-joined) path falls within a
// folder-scope prefix. An empty prefix means "whole archive" — everything matches.
// Matching is at path-segment boundaries via normPath, so a prefix ".../2019" never
// captures ".../2019-raw". This is the single membership test behind every
// folder-scoped action (back up, mirror, plan, rescan): a filter over the catalog,
// never a change to it.
func underScopePrefix(full, prefix string) bool {
	if strings.TrimSpace(prefix) == "" {
		return true
	}
	nf, np := normPath(full), normPath(prefix)
	return nf == np || strings.HasPrefix(nf, np+"/")
}

// scopeDisplay renders a folder-scope prefix as a short human path for job labels
// and history names: the owning scanned folder's leaf name plus the remainder
// beneath it (e.g. "Personal Photos/2019"). An empty prefix returns "". Must be
// called without s.mu held (it takes the lock via FoldersOf).
func (s *Store) scopeDisplay(collectionID int, prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return ""
	}
	P := strings.TrimRight(filepath.ToSlash(prefix), "/")
	nP := normPath(P)
	root := ""
	for _, fo := range s.FoldersOf(collectionID) {
		fp := filepath.ToSlash(fo.Path)
		nf := normPath(fp)
		if (nP == nf || strings.HasPrefix(nP, nf+"/")) && len(fp) > len(root) {
			root = fp
		}
	}
	if root == "" {
		return lastSeg(P)
	}
	if len(P) > len(root) {
		return lastSeg(root) + "/" + P[len(root)+1:]
	}
	return lastSeg(root)
}

// pathExt returns a file's lowercased extension (".nef"), for the search filter.
func pathExt(rel string) string { return strings.ToLower(filepath.Ext(rel)) }

// Archive kinds. SOURCED (default/legacy blank) archives have source folders on a
// main store (NAS) that scan/drift compare against. SOURCELESS archives have NO
// source folders — their file list is the deduped union (by hash) of everything
// found on the media adopted into them; the union IS the truth (see AdoptFolder).
const (
	ArchiveSourced    = "SOURCED"
	ArchiveSourceless = "SOURCELESS"
)

type Collection struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	// Kind is SOURCED (blank legacy = sourced) or SOURCELESS. Blank tolerated as
	// SOURCED so pre-Kind catalogs keep their current behavior.
	Kind string `json:"kind,omitempty"`
	// Integrity is an optional per-archive override of the global integrity preset
	// (nil = inherit the global setting). It sits beside the archive's protection
	// Profile: the Profile says how many copies, Integrity says how hard each copy
	// is proven.
	Integrity *Integrity `json:"integrity,omitempty"`
	// Retired hides the archive as an entity from Home, the Archives table, dashboards,
	// and search defaults — it stops asking for attention. RetireHidden is the firmer
	// tier that ALSO excludes it from the global Files/Data-known totals. Both are fully
	// reversible; in both tiers the dedup index still recognizes its files (so a drive
	// holding them never reads as mystery). Only Remove makes the app truly forget.
	Retired      bool       `json:"retired,omitempty"`
	RetireHidden bool       `json:"retire_hidden,omitempty"`
	RetiredAt    *time.Time `json:"retired_at,omitempty"`
}

// IsSourceless reports whether this archive is defined by adopted media alone (no
// source folders; scan/drift disabled).
func (c *Collection) IsSourceless() bool { return strings.EqualFold(c.Kind, ArchiveSourceless) }

// IsRetired reports whether this archive has been retired (either tier).
func (c *Collection) IsRetired() bool { return c.Retired }

type Folder struct {
	ID           int    `json:"id"`
	CollectionID int    `json:"collection_id"`
	Path         string `json:"path"`
	// VolumeID names the volume the folder was on when it was last seen (see
	// volumeIDOf). It lets a destination check tell a source whose drive is not
	// attached from one that was deleted. Empty when it could not be read.
	VolumeID string `json:"volume_id,omitempty"`
}

type File struct {
	ID           int    `json:"id"`
	CollectionID int    `json:"collection_id"`
	FolderID     int    `json:"folder_id"`
	RelPath      string `json:"rel_path"`
	SizeBytes    int64  `json:"size_bytes"`
	HashAlg      string `json:"hash_alg"`
	Hash         string `json:"hash"`
	// Blake3 is a fast, media-decoupled content-identity hash computed in the same
	// read pass as Hash during scans/drift/dock. It is CATALOG-ONLY — it accelerates
	// hot-loop comparisons and must NEVER be written to a medium (see hashing.go /
	// docs/ARCHITECTURE.md). SHA-256 (Hash) remains the sole on-media hash.
	Blake3 string `json:"blake3,omitempty"`
	// Archival version retention (prompt 50): the fields above describe the CURRENT
	// content; ModTime/FirstSeen timestamp it, and Versions is the append-only
	// history of superseded prior content. A rescan that finds new bytes moves the
	// outgoing {hash,size,mtime,first_seen} into Versions instead of discarding it —
	// old packages still hold those bytes, so the catalog stops pretending they are
	// gone. Empty/zero on legacy catalogs; backfilled lazily on next UpsertFile.
	ModTime   time.Time     `json:"mtime,omitempty"`
	FirstSeen time.Time     `json:"first_seen,omitempty"`
	Versions  []FileVersion `json:"versions,omitempty"` // superseded prior versions, oldest→newest
	// Media metadata (prompt: Templates + Events). ShotAt is the EXIF capture time,
	// Role the workflow classification (RAW/EDITED-EXPORT/…), CameraSerial the EXIF
	// body serial — all best-effort, filled during scan/adopt/dock when the file is
	// a still image the stdlib EXIF reader understands (see exif.go / classifyRole).
	// Empty/zero on non-images and legacy rows; they drive event clustering, the
	// routing tokens, and the date/role/event search filters.
	ShotAt       time.Time `json:"shot_at,omitempty"`
	Role         string    `json:"role,omitempty"`
	CameraSerial string    `json:"camera_serial,omitempty"`
	// EventID is the Event this file belongs to (0 = unassigned). Set by confirming a
	// clustered/harvested Event or accepting a magnet suggestion; the sole membership
	// record (Events don't store file lists). See events.go.
	EventID int `json:"event_id,omitempty"`
}

// FileVersion is a superseded prior state of a file, retained so the catalog
// remembers what earlier sealed packages still protect. Append-only; the current
// version lives on the File itself. Content is located by Hash — package and
// mirror membership is content-addressed (ChunkFileRef.Hash), so every retained
// version remains findable even after the file's current bytes moved on.
type FileVersion struct {
	Hash         string    `json:"hash"`
	HashAlg      string    `json:"hash_alg,omitempty"`
	SizeBytes    int64     `json:"size_bytes"`
	ModTime      time.Time `json:"mtime,omitempty"`
	FirstSeen    time.Time `json:"first_seen,omitempty"`
	SupersededAt time.Time `json:"superseded_at"`
}

type ChunkFileRef struct {
	FileID     int    `json:"file_id"`
	RelPath    string `json:"rel_path"`
	SizeBytes  int64  `json:"size_bytes"`
	Hash       string `json:"hash,omitempty"`        // full SHA-256 (level-B truth; for drift/reconcile)
	SampleHash string `json:"sample_hash,omitempty"` // SHA-256 of size + first & last 4 MiB (the level-C baseline)
}

type Chunk struct {
	ID              int            `json:"id"`
	CollectionID    int            `json:"collection_id"`
	Name            string         `json:"name"`
	Status          string         `json:"status"` // PLANNED BUILDING STAGED WRITING WRITTEN VERIFIED FAILED
	MediaKind       string         `json:"media_kind"`
	TargetBytes     int64          `json:"target_bytes"`
	DataBytes       int64          `json:"data_bytes"`
	EncBytes        int64          `json:"enc_bytes"`
	FileCount       int            `json:"file_count"`
	SrcRoot         string         `json:"src_root"`
	HashAlg         string         `json:"hash_alg"`
	TarHash         string         `json:"tar_hash"`
	EncHash         string         `json:"enc_hash"` // hash of the payload file as written to media (ciphertext when encrypted, tar when not)
	Encrypted       bool           `json:"encrypted"`
	KeyRef          string         `json:"key_ref"`
	PrivateManifest bool           `json:"private_manifest,omitempty"` // medium carries manifest.json.gpg, no plaintext listing
	Par2            int            `json:"par2_redundancy"`
	StagedDir       string         `json:"staged_dir"`
	WrittenDest     string         `json:"written_dest"`
	VerifyOK        *bool          `json:"verify_ok"`
	Error           string         `json:"error"`
	Files           []ChunkFileRef `json:"files"`
	// UnknownFiles (mirror packages): archive files an earlier dock scan found on
	// this drive that a later, partial scan could not read, or that a mirror which was
	// stopped had set out to replace (mirror_record.go). Not counted as copies or
	// verified until a scan or a mirror reads them again.
	UnknownFiles []ChunkFileRef `json:"unknown_files,omitempty"`
	// Sidecars: the SHA-256 of each sidecar the medium must carry (the manifest it
	// ships, RESTORE.txt and every par2 file), recorded when the package is built. A
	// write needs them in staging unchanged; a verify reads them back from the medium.
	// No par2 name here means the repair files are not recorded: the package was built
	// before they were, was adopted, or has none (Par2 is 0). See repair_files.go.
	Sidecars map[string]string `json:"sidecars,omitempty"`
	// MirrorRoot is the folder a mirror record covers when it is one adopted
	// folder on the drive (as adopted); empty for the whole drive or destination.
	MirrorRoot     string             `json:"mirror_root,omitempty"`
	BuildTimings   map[string]float64 `json:"build_timings,omitempty"`   // per-stage seconds: tar, hash, stage_verify, encrypt/stage, crypt_verify, par2
	BuildVerified  *BuildVerified     `json:"build_verified,omitempty"`  // build-time proof the payload faithfully contains the source
	VerifyEvents   []VerifyEvent      `json:"verify_events,omitempty"`   // append-only integrity-check log
	RingStats      *RingStats         `json:"ring_stats,omitempty"`      // last write's ring-buffer telemetry
	BuildWarnings  []string           `json:"build_warnings,omitempty"`  // non-fatal build issues the operator should see (e.g. BagIt tag files that failed to write)
	Spanned        bool               `json:"spanned"`                   // payload split across several media
	Segments       []Segment          `json:"segments,omitempty"`        // one per medium/tape when Spanned
	Copies         []Copy             `json:"copies,omitempty"`          // physical copies of this chunk on registered volumes
	Adopted        bool               `json:"adopted,omitempty"`         // cataloged from pre-existing media, not built here
	Mirror         bool               `json:"mirror,omitempty"`          // content-hash-matched loose files on a drive (dock mirror adoption), not a packaged payload
	ListingUnknown bool               `json:"listing_unknown,omitempty"` // adopted without a manifest/TOC — contents unenumerated
	CreatedAt      time.Time          `json:"created_at"`
	WrittenAt      *time.Time         `json:"written_at,omitempty"`
	VerifiedAt     *time.Time         `json:"verified_at,omitempty"`
}

// Statuses a chunk can hold. ADOPTED-VERIFIED marks a package cataloged from
// pre-existing media, its payload checked against its own manifest or par2 set,
// rather than built. One adopted before that check was only hashed (adopt_check.go).
const StatusAdoptedVerified = "ADOPTED-VERIFIED"

// Segment is one medium's worth of a spanned chunk: a byte range of the
// finished payload (or the par2 set on its own tape when Par2 is set). The
// per-segment Hash is the SHA-256 of exactly those bytes as written, so each
// tape's read-back proves it holds its verified share; concatenating the
// segments in order reproduces the payload (whose whole-file hash is EncHash).
type Segment struct {
	Index    int    `json:"index"`               // 1-based
	Bytes    int64  `json:"bytes"`               // length of this segment
	Hash     string `json:"hash"`                // SHA-256 of the bytes as written (filled at write time)
	Status   string `json:"status"`              // PENDING WRITING WRITTEN VERIFIED FAILED
	Dest     string `json:"dest"`                // base destination mount last used for this segment
	VolumeID int    `json:"volume_id,omitempty"` // registered volume this segment's tape belongs to
	Par2     bool   `json:"par2,omitempty"`      // this "segment" is the par2 set on its own tape
	// CopyID is the ID of the set write this tape belongs to (the same on every tape
	// of the set); Replaced is the ID the tape held before it was written.
	CopyID   string `json:"copy_id,omitempty"`
	Replaced string `json:"replaced,omitempty"`
}

// Volume is a physical medium the operator can hold and locate: a tape, a
// drive, a disc. Barcodes come straight off a USB scanner (which types like a
// keyboard). This is the "where do the Smiths' photos physically live?" record.
// Location is a first-class physical place a volume can live — e.g. "Shoe Box #1"
// (onsite) or "Grandma's house" (offsite). It is the single source of truth for
// the "1" in 3-2-1: a volume's offsite-ness derives from its Location's Offsite
// flag (see volumeOffsite). The legacy per-volume Offsite bool is kept working as
// a fallback for any volume not yet assigned a Location.
type Location struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Offsite   bool      `json:"offsite,omitempty"`
	Notes     string    `json:"notes,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Volume struct {
	ID       int    `json:"id"`
	Label    string `json:"label"`
	Barcode  string `json:"barcode"`
	Kind     string `json:"kind"` // TAPE HDD SSD OPTICAL OTHER
	Location string `json:"location"`
	// LocationID points at the Location this volume lives in (0 = unassigned). It is
	// the modern replacement for the free-text Location + Offsite bool below; when
	// set, offsite math reads the Location's Offsite flag. Zero on pre-Location
	// catalogs until the schema-v2 migration attaches one.
	LocationID int `json:"location_id,omitempty"`
	// Offsite is the LEGACY "1" flag, superseded by LocationID → Location.Offsite.
	// Kept and still read (as a fallback) so old catalogs and any unassigned volume
	// keep working; the schema-v2 migration mirrors it into a Location. Default false.
	Offsite   bool      `json:"offsite,omitempty"`
	Notes     string    `json:"notes"`
	CreatedAt time.Time `json:"created_at"`
	// Physical device identity, best-effort resolved from a mounted path at
	// register/adopt time (Get-Disk on Windows, lsblk/diskutil on unix). Empty
	// when it could not be resolved — external docks/USB bridges sometimes mask
	// the true serial; DeviceNote records that caveat when detected.
	Serial     string     `json:"serial,omitempty"`
	Model      string     `json:"model,omitempty"`
	DeviceSize int64      `json:"device_size,omitempty"` // total device capacity in bytes
	DeviceNote string     `json:"device_note,omitempty"` // e.g. "USB bridge — serial may be the bridge's, not the drive's"
	DeviceAt   *time.Time `json:"device_at,omitempty"`   // when identity was last resolved
	// PartitionID tells apart the partitions of one disk, which all share the
	// disk's Serial: the volume GUID on Windows, the partition UUID on Linux and
	// the volume UUID on macOS. Empty when it could not be read, or for a volume
	// recorded before it was kept.
	PartitionID string `json:"partition_id,omitempty"`
	// Drive-mortality (SMART) snapshots, append-only, newest last. A COMPLEMENT to
	// hash verification — SMART hints at failure risk, it never proves data intact.
	SmartHistory []SmartSnapshot `json:"smart_history,omitempty"`
	// Finalize / seal state — the "close the box and label it" ceremony. A SEALED
	// volume is declared DONE and ready to store away; further writes are refused until an
	// explicit, audit-logged unseal. Finalizations is the append-only ceremony
	// history (SEALED / UNSEALED events), newest last.
	Sealed        bool           `json:"sealed,omitempty"`
	SealedAt      *time.Time     `json:"sealed_at,omitempty"`
	Finalizations []Finalization `json:"finalizations,omitempty"`
	// Drive-level (hardware) AES — e.g. an LTO drive's built-in encryption set via
	// `stenc`. This sits ENTIRELY OUTSIDE Obelisk's par2→gpg→tar restore story:
	// the bytes on the tape are ciphertext only the drive+key can decrypt, so a lost
	// drive key means the tape is unreadable by ANYTHING — gpg included. Obelisk
	// does not set it; this flag records that it WAS set (so inventories and the
	// Recovery Kit can shout about it). DriveEncNote records where the drive key lives.
	DriveEncrypted bool   `json:"drive_encrypted,omitempty"`
	DriveEncNote   string `json:"drive_enc_note,omitempty"`
}

// Finalization is one entry in a volume's seal ceremony history: who did it,
// when, what the volume held, and — for a forced seal — which preconditions were
// overridden and why (audit trail). Action is SEALED or UNSEALED.
type Finalization struct {
	At          time.Time `json:"at"`
	By          string    `json:"by"`
	Action      string    `json:"action"` // SEALED | UNSEALED
	Packages    int       `json:"packages,omitempty"`
	Bytes       int64     `json:"bytes,omitempty"`
	FreeBytes   int64     `json:"free_bytes,omitempty"`
	TotalBytes  int64     `json:"total_bytes,omitempty"`
	Forced      bool      `json:"forced,omitempty"`
	ForceReason string    `json:"force_reason,omitempty"` // typed confirmation / unseal reason
	Overrides   []string  `json:"overrides,omitempty"`    // precondition failures overridden by a forced seal
	Sidecar     string    `json:"sidecar,omitempty"`      // sidecar folder written on the volume
}

// SmartSnapshot is one read of a drive's SMART self-report (smartctl -j). It is a
// mortality SIGNAL, never a data-integrity guarantee: a PASSED drive can still
// hold a bit-rotted file, and only the custody-chain hashes prove otherwise.
// Fields are best-effort across ATA and NVMe; zero/omitted where a device does
// not report them. Advisory=true means "migrate copies off this volume".
type SmartSnapshot struct {
	At           time.Time `json:"at"`
	Device       string    `json:"device,omitempty"` // smartctl device arg, e.g. /dev/pd0, /dev/sda
	Type         string    `json:"type,omitempty"`   // ata | nvme | scsi
	Passed       *bool     `json:"passed,omitempty"` // SMART overall-health self-assessment
	TempC        int       `json:"temp_c,omitempty"` // current temperature °C
	PowerOnHours int64     `json:"power_on_hours,omitempty"`
	Reallocated  int64     `json:"reallocated_sectors"`       // ATA attr 5
	Pending      int64     `json:"pending_sectors"`           // ATA attr 197
	MediaErrors  int64     `json:"media_errors,omitempty"`    // NVMe media/data-integrity errors
	PercentUsed  int       `json:"percent_used,omitempty"`    // NVMe endurance used
	SpareLeft    int       `json:"available_spare,omitempty"` // NVMe available spare %
	SpareThresh  int       `json:"spare_threshold,omitempty"` // NVMe spare threshold %
	Advisory     bool      `json:"advisory"`                  // migrate copies off this volume
	AdvisoryWhy  string    `json:"advisory_why,omitempty"`    // human reason for the advisory
	Note         string    `json:"note,omitempty"`            // parse/collection note
}

// Copy is one physical instance of a chunk on a registered volume. Two verified
// copies on volumes in different locations is the redundancy goal.
//
// Superseded marks a copy retained only for history: when a failed copy is
// re-written to the same volume, the old record is kept (superseded=true) so the
// verify trail is not lost, while a fresh Copy takes its place. Superseded copies
// never count toward redundancy or the "current" per-volume copy.
type Copy struct {
	VolumeID  int        `json:"volume_id"`
	Path      string     `json:"path"`
	WrittenAt *time.Time `json:"written_at,omitempty"`
	// LastVerifiedAt / VerifyOK reflect only LEVEL B (full-content) verification —
	// the qualifying bar for protection and the verify-due clock. Level A/C checks
	// are advisory and are recorded in LastCheck* WITHOUT touching these.
	LastVerifiedAt *time.Time `json:"last_verified_at,omitempty"`
	VerifyOK       *bool      `json:"verify_ok,omitempty"`
	// LastCheck* record the most recent verify at ANY level (A/B/C) for display
	// ("checked (C, sample) · 2026-07-08"). A/C never satisfy COMPLETE or refresh
	// verify-due; only B does.
	// LastCheckOK is about the content alone: a full check that finds the payload right
	// and the repair files missing or damaged sets it true and VerifyOK false.
	LastCheckAt    *time.Time `json:"last_check_at,omitempty"`
	LastCheckLevel string     `json:"last_check_level,omitempty"`
	LastCheckOK    *bool      `json:"last_check_ok,omitempty"`
	Superseded     bool       `json:"superseded,omitempty"`
	// What this copy was written with. A rebuild gives the package new values and
	// changes none of these. Absent on a copy from before schema v9 until the
	// migration fills it in; Chunk.valuesOf then reads the package's own values.
	KeyRef      string            `json:"key_ref,omitempty"`
	PayloadHash string            `json:"payload_hash,omitempty"`
	TarHash     string            `json:"tar_hash,omitempty"`
	Sidecars    map[string]string `json:"sidecars,omitempty"`
	// Segments is the tapes of a spanned copy; empty for any other copy.
	Segments []Segment `json:"segments,omitempty"`
	// Repairable: the last full check found damage that the par2 set on the medium
	// can repair. The copy earns no verified credit, but it is not lost. False by
	// default, and cleared by a check that passes.
	Repairable bool `json:"repairable,omitempty"`
	// CopyID is the ID in the copy's ID file on the medium (copy_id.go); empty for a
	// copy written before copy IDs, and for a mirror.
	CopyID string `json:"copy_id,omitempty"`
	// Unidentified says why the copy earns no credit until a check identifies it
	// (idNone, idMissing, ...). A copy marked so never has VerifyOK true.
	Unidentified string `json:"unidentified,omitempty"`
	// Conflict is where another medium holding this copy's ID was found, until the
	// user settles which one is the copy. SetAside is each medium so set aside.
	Conflict *CopyLocation  `json:"conflict,omitempty"`
	SetAside []CopyLocation `json:"set_aside,omitempty"`
	// ConflictRecorded is the medium at the copy's recorded place when the conflict was
	// found; Kept is the medium the user chose. Their drive serials tell the kept
	// medium from the one set aside wherever each is mounted later.
	ConflictRecorded *CopyLocation `json:"conflict_recorded,omitempty"`
	Kept             *CopyLocation `json:"kept,omitempty"`
	// DriveUnconfirmed: the copy was written to a drive that could not be told apart
	// from other drives (it reports no serial, or the volume had none on record), and
	// the person confirmed it. Credit counts as for any copy; screens add "drive not
	// confirmed". Cleared when a check reads the copy's ID on a drive that matches.
	DriveUnconfirmed bool `json:"drive_unconfirmed,omitempty"`
}

// BuildVerified is the build-time attestation that the package faithfully
// contains the source and (when encrypted) decrypts back to the verified tar —
// the two custody-chain links that used to be fingerprinted but never proven.
// It rides into the on-medium manifest.json so the media carry the proof.
//
//   - Contents (stage_verify): the staged tar was stream-read and every member
//     hashed and matched byte-exact against the catalog's source-file hashes.
//   - DecryptRoundtrip (crypt_verify): the ciphertext was decrypted to a hasher
//     (no plaintext to disk) and the result matched tar_hash. For a plaintext
//     package this is true by identity — the payload IS the verified tar.
//
// Mode is "full" (contents + decrypt round-trip), "contents" (contents only), or
// "none" (both skipped, Contents and DecryptRoundtrip false, Warning set) — the
// three build-verify tiers of the integrity presets.
//
// The remaining fields ATTEST the effective integrity settings this package was
// built with (preset, par2 %, routine verify level, verify-due window, and the
// always-on read-back), so the on-medium manifest self-documents how much
// assurance the media were created with.
type BuildVerified struct {
	Mode               string `json:"mode"`
	Contents           bool   `json:"contents"`
	DecryptRoundtrip   bool   `json:"decrypt_roundtrip"`
	Warning            string `json:"warning,omitempty"`
	Preset             string `json:"preset,omitempty"`               // ARCHIVAL | BALANCED | FAST | Custom
	Par2Percent        int    `json:"par2_percent,omitempty"`         // par2 redundancy the payload carries
	RoutineVerifyLevel string `json:"routine_verify_level,omitempty"` // routine re-verify level (B | C)
	VerifyDueMonths    int    `json:"verify_due_months,omitempty"`    // re-verify window
	ReadbackAfterWrite bool   `json:"readback_after_write,omitempty"` // always true — writing unverified media is refused
}

// DockDrive is one legacy drive processed in a dock session: which volume it
// resolved to, its physical serial, the mount it came up on, the content-match
// stats from mirror adoption, and when it finished. Mode records whether this
// pass adopted the drive fresh or re-verified an already-known one.
type DockDrive struct {
	VolumeID     int    `json:"volume_id"`
	Serial       string `json:"serial,omitempty"`
	Label        string `json:"label,omitempty"`
	Letter       string `json:"letter,omitempty"` // mount path / drive letter this drive came up on
	Mode         string `json:"mode"`             // "adopt" | "reverify"
	Matched      int    `json:"matched"`          // files whose content matches a current cataloged source file
	MatchedBytes int64  `json:"matched_bytes"`
	Historical   int    `json:"historical"` // files matching an older/packaged version, not the current source
	Other        int    `json:"other"`      // readable files matching nothing in the selected archives
	Unreadable   int    `json:"unreadable"`
	// Scan is the snapshot's completeness ("complete" / "partial"); Unknown counts
	// archive files an earlier scan found on the drive that this scan could not
	// read (Chunk.UnknownFiles).
	Scan              string     `json:"scan,omitempty"`
	UnreadableFolders int        `json:"unreadable_folders,omitempty"`
	Unknown           int        `json:"unknown,omitempty"`
	Sidecar           string     `json:"sidecar,omitempty"` // path of the inventory sidecar written onto the drive
	FinishedAt        *time.Time `json:"finished_at,omitempty"`
	Note              string     `json:"note,omitempty"`
}

// DockSession is a guided, resumable ingest of a stack of legacy backup drives
// through a dock, one at a time, reconciled against one or more Archives. It
// persists so the operator can close the app and resume across days; drives are
// matched by physical serial so a re-inserted drive is recognized, not
// re-adopted. Baseline holds the mounts present when the session started, so the
// watcher can diff for newly-appearing drives.
type DockSession struct {
	ID         int         `json:"id"`
	ArchiveIDs []int       `json:"archive_ids"`
	Baseline   []string    `json:"baseline_mounts,omitempty"`
	StartedAt  time.Time   `json:"started_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
	Drives     []DockDrive `json:"drives_processed"`
	Status     string      `json:"status"` // ACTIVE | CLOSED
}

// SnapFile is one file recorded in a drive's SNAPSHOT: everything known about it
// from the ingest read pass, so the catalog can describe the drive's whole tree
// with the drive unplugged. RelPath is drive-root-relative (forward-slashed).
// Hash is the on-media SHA-256; Blake3 is the catalog-internal fast hash. Role
// classifies the file's purpose (see classifyRole); ShotAt/CameraSerial are the
// best-effort EXIF capture stamp and camera body serial (empty when unparseable).
type SnapFile struct {
	RelPath      string    `json:"rel_path"`
	SizeBytes    int64     `json:"size_bytes"`
	ModTime      time.Time `json:"mtime,omitempty"`
	Hash         string    `json:"hash,omitempty"`   // SHA-256 (durable, on-media identity)
	Blake3       string    `json:"blake3,omitempty"` // fast content hash, catalog-only
	Role         string    `json:"role,omitempty"`   // RAW | EDITED-EXPORT | SIDECAR | CATALOG | VIDEO | OTHER
	Critical     bool      `json:"critical,omitempty"`
	ShotAt       time.Time `json:"shot_at,omitempty"`       // EXIF DateTimeOriginal, best-effort
	CameraSerial string    `json:"camera_serial,omitempty"` // EXIF BodySerialNumber, best-effort
}

// ScanGap is a folder or file a drive scan did not read, relative to the drive
// root, and why.
type ScanGap struct {
	RelPath string `json:"rel_path"`
	Reason  string `json:"reason"`
}

// Scan completeness values (VolumeSnapshot.Scan).
const (
	ScanComplete = "complete"
	ScanPartial  = "partial"
)

// VolumeSnapshot is the complete, offline-queryable record of what a drive holds,
// captured in one dock ingest read pass: every file (tree, size, mtime, both
// hashes, role, EXIF), the drive's SMART state at capture, and its physical
// identity. It is what lets the catalog answer "what is on DRIVE-04" — sizes,
// tree, hashes, dates, roles — with the drive unplugged and back in the box.
//
// Unlike a mirror Chunk (which records only files that content-match a cataloged
// source), a snapshot records EVERY file on the drive. One snapshot per volume;
// a re-ingest replaces it in place. Keyed by VolumeID.
type VolumeSnapshot struct {
	VolumeID   int            `json:"volume_id"`
	CapturedAt time.Time      `json:"captured_at"`
	SessionID  int            `json:"session_id,omitempty"`
	Label      string         `json:"label,omitempty"`
	Serial     string         `json:"serial,omitempty"`
	Model      string         `json:"model,omitempty"`
	DeviceSize int64          `json:"device_size,omitempty"`
	LocationID int            `json:"location_id,omitempty"` // where the volume lived at capture (for mirror-pair verdicts)
	Smart      *SmartSnapshot `json:"smart,omitempty"`       // drive-mortality state at capture
	Files      []SnapFile     `json:"files"`                 // EVERY file on the drive
	TotalFiles int            `json:"total_files"`
	TotalBytes int64          `json:"total_bytes"`
	Unreadable int            `json:"unreadable,omitempty"`
	// Root is the folder that was scanned when it was not the whole drive (a folder
	// adopt), as given; empty for a dock scan of the drive.
	Root string `json:"root,omitempty"`
	// Scan is "complete" when every folder and file of the drive was read, and
	// "partial" when any could not be; it is empty on snapshots taken before this
	// was recorded (completeness unknown). See Known.
	Scan              string    `json:"scan,omitempty"`
	UnreadableFolders []ScanGap `json:"unreadable_folders,omitempty"` // folders the scan could not list
	UnreadableFiles   []ScanGap `json:"unreadable_files,omitempty"`   // files the scan could not read
	SkippedFolders    []ScanGap `json:"skipped_folders,omitempty"`    // system folders not scanned by design
	// Role rollups (denormalized for the offline view — the per-file Role is the truth).
	RoleFiles map[string]int   `json:"role_files,omitempty"`
	RoleBytes map[string]int64 `json:"role_bytes,omitempty"`
}

// Event is a first-class named happening — a wedding, a baptism, a family shoot —
// that a set of files belong to. It is the unit people actually search for
// ("Smith"), the unit protection rolls up to ("this wedding: 1 copy — at
// risk"), and the {event}/{event_type} a routing template fills. Membership is
// recorded on the File (File.EventID), not here, so an event is a small record.
// CaptureStart/End is the EXIF date span of its members (or a harvested folder's),
// and doubles as the magnet range that pulls in unassigned files by capture date.
type Event struct {
	ID           int       `json:"id"`
	Name         string    `json:"name"`
	EventType    string    `json:"event_type,omitempty"`
	Year         int       `json:"year,omitempty"`
	CaptureStart time.Time `json:"capture_start,omitempty"`
	CaptureEnd   time.Time `json:"capture_end,omitempty"`
	Notes        string    `json:"notes,omitempty"`
	CollectionID int       `json:"collection_id,omitempty"` // archive this event's files live in (0 = any)
	FolderHint   string    `json:"folder_hint,omitempty"`   // leaf folder it was harvested/named from
	Source       string    `json:"source,omitempty"`        // HARVESTED | CLUSTERED | MANUAL
	CreatedAt    time.Time `json:"created_at"`
}

// Template is a small named document describing WHERE files should live: an
// editable event-type vocabulary plus one destination pattern per file role,
// using a fixed, tiny token set ({year} {date} {event_type} {event}
// {camera_serial} {orig_name}). It is intentionally NOT a wall of options —
// exceptions are handled by drag-in-tree, not more knobs. Routes maps a role
// (RAW/EDITED-EXPORT/SIDECAR/CATALOG/VIDEO/OTHER) to its destination pattern; a
// role with no route is "unrouted" in the preview.
type Template struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// EventTypes is the template's editable CATEGORY vocabulary (the guesser matches
	// folder names against it). Named "event_types" for schema back-compat; a
	// photographer's is wedding/portrait/…, a filmmaker's is short/feature/…, etc.
	EventTypes []string          `json:"event_types"`
	Routes     map[string]string `json:"routes"`
	// GroupNoun is what this template calls a grouping of files in the UI — "Event"
	// for photographers, "Session"/"Collection"/"Project" for other disciplines.
	// Blank = "Event" (the neutral default). Purely a display label; the underlying
	// model is always Event.
	GroupNoun string    `json:"group_noun,omitempty"`
	BuiltIn   bool      `json:"built_in,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Conflict statuses and classes. A conflict is two (or more) catalog files that
// are the SAME logical file but hold DIFFERENT bytes, with no source of truth to
// arbitrate — surfaced for a human decision, never auto-preferred.
const (
	ConflictOpen     = "OPEN"
	ConflictResolved = "RESOLVED"
	// ClassSameMeta (b): identical capture metadata AND camera serial, different hash.
	ClassSameMeta = "SAME-META"
	// ClassNoEXIF (c): same path/name, no EXIF to arbitrate, different hash.
	ClassNoEXIF = "NO-EXIF"
	// Resolutions.
	ResolveCanonical = "CANONICAL" // one version wins; the other(s) fold into its retained history
	ResolveKeepBoth  = "KEEP-BOTH" // both stay as independent files; the plan renames on placement
)

// Conflict is one true, human-arbitrated disagreement: N catalog files sharing a
// logical identity but differing in content hash. Signature (collection|key|sorted
// hashes) makes detection idempotent — a resolved conflict is never re-opened when
// the same bytes are re-scanned. Resolution feeds the per-file version-retention
// history (File.Versions); nothing is ever discarded.
type Conflict struct {
	ID           int        `json:"id"`
	CollectionID int        `json:"collection_id"`
	Class        string     `json:"class"` // SAME-META | NO-EXIF
	Key          string     `json:"key"`   // logical grouping key (display)
	RelPath      string     `json:"rel_path"`
	Role         string     `json:"role,omitempty"`
	RawAlert     bool       `json:"raw_alert,omitempty"` // any involved file is a RAW original
	Signature    string     `json:"signature"`
	FileIDs      []int      `json:"file_ids"`
	Status       string     `json:"status"`               // OPEN | RESOLVED
	Resolution   string     `json:"resolution,omitempty"` // CANONICAL | KEEP-BOTH
	Canonical    int        `json:"canonical_file_id,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	ResolvedAt   *time.Time `json:"resolved_at,omitempty"`
}

// Plan statuses. A plan is authored against snapshots (drives unplugged), gated by
// a dry-run compile, then executed serial-bound and in any order over weeks.
const (
	PlanDraft     = "DRAFT"     // being authored; mapping computed live
	PlanCompiled  = "COMPILED"  // dry-run passed; mapping frozen, ready to execute
	PlanExecuting = "EXECUTING" // at least one drive's work has run
	PlanClosed    = "CLOSED"    // finished (or abandoned); final report recorded
)

// Plan is the keystone: a persisted, future file structure authored against drive
// SNAPSHOTS while the drives sit unplugged, executed later in any order. It maps
// every in-scope file BY CONTENT HASH to a planned destination path (so a hash
// shared across drives is copied once), remembers manual drag overrides that
// survive template edits, and tracks which hashes are already satisfied so
// execution is resumable across restarts and weeks.
type Plan struct {
	ID              int    `json:"id"`
	Name            string `json:"name"`
	ArchiveIDs      []int  `json:"archive_ids,omitempty"`  // scope (empty = every snapshot)
	ScopePrefix     string `json:"scope_prefix,omitempty"` // folder-tree scope: restrict to files under this path prefix (empty = whole archive)
	TemplateID      int    `json:"template_id"`
	DestinationRoot string `json:"destination_root"` // may not exist yet — validated only at execution
	Status          string `json:"status"`
	DestVolumeID    int    `json:"dest_volume_id,omitempty"` // volume the reorganized copies are recorded on
	// Overrides are manual placements (hash → planned rel path) from dragging in the
	// virtual tree; they win over the template and PERSIST across template edits.
	Overrides map[string]string `json:"overrides,omitempty"`
	// Parked hashes are explicitly excluded from the "unrouted must be 0" compile gate
	// (the operator chose to leave them out of this move).
	Parked map[string]bool `json:"parked,omitempty"`
	// Mapping is the frozen hash → planned rel path, written at compile time so the
	// plan is stable even if the template later changes. Empty until compiled.
	Mapping map[string]string `json:"mapping,omitempty"`
	// Satisfied marks hashes whose bytes are now at the destination (first drive to
	// carry a shared hash satisfies it; later drives confirm). Drives execution
	// resumability and the coverage math.
	Satisfied  map[string]bool `json:"satisfied,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	CompiledAt *time.Time      `json:"compiled_at,omitempty"`
	ClosedAt   *time.Time      `json:"closed_at,omitempty"`
}

// TapeAlertFlag is one active TapeAlert bit reported by a tape drive, rendered
// in plain language. Severity is one of: clean, warn, error (info flags are
// dropped). TapeAlert is the drive's own self-report — a diagnostic SIGNAL, like
// SMART; it never proves the data on a cartridge is intact.
type TapeAlertFlag struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Severity string `json:"severity"` // clean | warn | error
	Text     string `json:"text"`
}

// TapeHealth is one read of a tape drive's diagnostics (TapeAlert + LOG SENSE),
// via an external tool (ITDT / tapeinfo / sg_logs / HPE L&TT). STRICTLY outside
// the write path and read-only toward the drive: never issues movement or write
// commands. A COMPLEMENT to hash verification, never a substitute.
type TapeHealth struct {
	At                  time.Time       `json:"at"`
	Tool                string          `json:"tool"`   // itdt | tapeinfo | sg_logs | hpe-ltt
	Device              string          `json:"device"` // e.g. \\.\Tape0, /dev/nst0
	Vendor              string          `json:"vendor,omitempty"`
	Product             string          `json:"product,omitempty"`
	Serial              string          `json:"serial,omitempty"`
	Alerts              []TapeAlertFlag `json:"alerts,omitempty"`
	CleaningRecommended bool            `json:"cleaning_recommended"`
	Severity            string          `json:"severity"` // ok | clean | warn | error
	Summary             string          `json:"summary"`  // plain-language one-liner
	PowerOnHours        int64           `json:"power_on_hours,omitempty"`
	BytesWritten        int64           `json:"bytes_written,omitempty"` // lifetime, from LOG SENSE when exposed
	BytesRead           int64           `json:"bytes_read,omitempty"`
	Note                string          `json:"note,omitempty"`
}

// VerifyEvent is one integrity check of a chunk's payload against its
// recorded enc_hash — logged by write read-back, media verify, burn verify,
// and verify campaigns. Append-only history; media is never modified.
type VerifyEvent struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Path  string    `json:"path"`
	Note  string    `json:"note"`            // e.g. "write read-back", "media verify", "burn verify", "campaign"
	Level string    `json:"level,omitempty"` // "A" census · "B" full · "C" sample; blank legacy events are level B
	// Advisory marks a level-A/C check: it records intact-so-far evidence but does
	// NOT satisfy COMPLETE or refresh verify-due — only a level-B pass does.
	Advisory bool `json:"advisory,omitempty"`
}

// UnmarshalJSON defaults Encrypted to true when the field is absent, so
// catalogs written before encryption became optional (every chunk was
// encrypted) load with the correct meaning.
func (c *Chunk) UnmarshalJSON(b []byte) error {
	type alias Chunk
	aux := &struct {
		Encrypted *bool `json:"encrypted"`
		*alias
	}{alias: (*alias)(c)}
	if err := json.Unmarshal(b, aux); err != nil {
		return err
	}
	c.Encrypted = aux.Encrypted == nil || *aux.Encrypted
	return nil
}

type KeyMeta struct { // secrets are NEVER here — keystore files only
	Ref         string    `json:"key_ref"`
	Fingerprint string    `json:"fingerprint"`
	Note        string    `json:"note"`
	CreatedAt   time.Time `json:"created_at"`
}

type Job struct {
	ID         int        `json:"id"`
	Kind       string     `json:"kind"`
	Label      string     `json:"label"`
	Status     string     `json:"status"` // RUNNING COMPLETED FAILED INTERRUPTED
	Progress   float64    `json:"progress"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"` // set when the job reaches a terminal state
	// Live telemetry for byte-moving jobs (copy/write/mirror): current throughput
	// and estimated time remaining, surfaced on the job row instead of a bare %.
	RateMBps   float64        `json:"rate_mbps,omitempty"`
	ETASeconds float64        `json:"eta_seconds,omitempty"`
	ETAScope   string         `json:"eta_scope,omitempty"` // what ETASeconds is for: "job" (the whole job) or "step" (the step it is on)
	BytesDone  int64          `json:"bytes_done,omitempty"`
	BytesTotal int64          `json:"bytes_total,omitempty"`
	FilesDone  int64          `json:"files_done,omitempty"`  // count-based progress (scan/drift/dock/mirror)
	FilesTotal int64          `json:"files_total,omitempty"` // total files this job will touch (0 = unknown)
	etaAt      time.Time      // when ETASeconds was last set
	etaFor     time.Duration  // how long a step's time stays without a new reading (0: no limit)
	Result     map[string]any `json:"result,omitempty"` // the finished job's artifact/summary (path, counts, …)
	// Artifacts is the structured list of concrete things the job produced —
	// packages staged, files copied, labels/kits generated, catalog records touched.
	// Each carries a Show action (a view + id the UI routes to). Recorded as the job
	// produces them and persisted alongside the job, so a finished job can always
	// answer "what did I make, and where can I see it?" (the show-the-artifact rule,
	// made structural). See Artifact.
	Artifacts []Artifact `json:"artifacts,omitempty"`
	// Unrecorded and PersistError are the OB-002 recording-state contract. They are
	// two DIFFERENT facts and must not be collapsed into one:
	//
	//   Unrecorded   — CURRENT state. True means THIS terminal snapshot (the status,
	//                  artifacts and result now in memory) has not been successfully
	//                  written to jobs.json. Status still describes what the WORK did;
	//                  Unrecorded says the bookkeeping did not land. It is cleared the
	//                  moment an ordinary jobs write successfully serialises this row —
	//                  see saveJobs, which clears it BEFORE marshalling so the bytes
	//                  and the in-memory row always agree.
	//   PersistError — HISTORY. The cause of the most recent recording failure. It is
	//                  retained after recovery, so "this completion was once at risk"
	//                  stays discoverable without claiming the record is still missing.
	//
	// So the three states a reader must be able to tell apart are:
	//
	//   unrecorded=true,  persist_error set   → not recorded right now (warn)
	//   unrecorded=false, persist_error set   → recorded, with an earlier failure (history)
	//   unrecorded=false, persist_error empty → ordinary recorded completion
	//
	// Both are additive and omitempty, so an ordinary job serialises exactly as
	// before. A record written by an older build has neither field, which decodes to
	// the third row above — correct, because a row that is IN the file is recorded.
	//
	// Unrecorded is never true in a successfully written file (saveJobs clears it
	// before the bytes are produced), and loadJobs clears it again on open for the
	// same reason. PersistError IS written and read back: it is history, and history
	// survives.
	Unrecorded   bool   `json:"unrecorded,omitempty"`
	PersistError string `json:"persist_error,omitempty"`
}

// Artifact is one concrete output a Job produced. The Show* fields locate it in
// the UI so a job's detail view can open the thing itself (the package's detail,
// the archive explorer scoped to what a scan covered, the volume, an export path).
type Artifact struct {
	Kind  string `json:"kind"`  // package | file | label | kit | catalog | export | volume | drift
	Label string `json:"label"` // human name ("NSP-C0003", "142 files cataloged")
	Path  string `json:"path,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Count int    `json:"count,omitempty"`
	// Show action target — the view + id the UI routes to. ShowView is a UI view
	// name ("packages"→chunk, "explore"→collection, "volumes"→volume, "drift"→
	// collection); ShowPath optionally scopes the explorer to a sub-path.
	ShowView string `json:"show_view,omitempty"`
	ShowID   int    `json:"show_id,omitempty"`
	ShowPath string `json:"show_path,omitempty"`
}

type Audit struct {
	At     time.Time `json:"at"`
	Action string    `json:"action"`
	Detail string    `json:"detail"`
}

// BackupSession records one incremental "back up changes" run: the delta that was
// landed onto one volume, when, and how. Stateless by design — nothing downstream
// depends on it to compute the NEXT delta (that's always recomputed from the catalog);
// it is history + recognition only. Name is the ready-to-show one-liner
// ("Incremental to ARCH-03 — 214 files, 8.1 GB, 2026-07-09").
type BackupSession struct {
	ID           int       `json:"id"`
	CollectionID int       `json:"collection_id"`
	VolumeID     int       `json:"volume_id"`
	VolumeLabel  string    `json:"volume_label"`
	Base         string    `json:"base"` // "volume" (not yet on this volume) | "protection" (below COMPLETE)
	Mode         string    `json:"mode"` // "mirror" | "package"
	Files        int       `json:"files"`
	Bytes        int64     `json:"bytes"`
	FolderIDs    []int     `json:"folder_ids,omitempty"` // folder scope (empty = whole archive)
	At           time.Time `json:"at"`
	Name         string    `json:"name"`
	Dest         string    `json:"dest,omitempty"` // mirror destination path (mirror mode)
	// A run that kept earlier versions instead of replacing them (Base "kept"):
	// the folder they went to, whether the run finished, and each one. Kept
	// versions never count as copies.
	KeptRun      string        `json:"kept_run,omitempty"`
	Status       string        `json:"status,omitempty"` // incomplete | complete
	KeptVersions []KeptVersion `json:"kept_versions,omitempty"`
}

// KeptVersion is an earlier version a mirror kept instead of replacing.
type KeptVersion struct {
	FileID  int    `json:"file_id,omitempty"`
	RelPath string `json:"rel_path"` // where it was, on the volume
	KeptRel string `json:"kept_rel"` // where it went: _obelisk-previous/<run>/<rel_path>
	Hash    string `json:"hash"`     // its SHA-256
	Size    int64  `json:"size_bytes"`
	OwnCopy bool   `json:"own_copy"` // Obelisk's own earlier copy of this file
}

// DriftItem is one file that differs between the source folders now and what
// the collection's chunks hold. MISSING/MODIFIED carry a restore pointer
// (which chunk + which volumes hold the backed-up version).
type DriftItem struct {
	State         string   `json:"state"` // NEW MODIFIED MISSING MOVED (UNCHANGED is counted, not listed). NEW renders as UNARCHIVED in the UI/docs; the stored value stays "NEW".
	Path          string   `json:"path"`
	Ext           string   `json:"ext"`
	Hash          string   `json:"hash,omitempty"`
	MovedFrom     string   `json:"moved_from,omitempty"`
	Chunk         string   `json:"chunk,omitempty"`   // backing chunk for MISSING/MODIFIED
	Volumes       []string `json:"volumes,omitempty"` // "LABEL (location)" restore-from pointers
	NeedsBackup   bool     `json:"needs_backup,omitempty"`
	Informational bool     `json:"informational,omitempty"`
	// Version retention (prompt 50): for a MODIFIED file the backed-up bytes are now
	// a RETAINED prior version. PriorVersion is its one-line restore-source locator
	// ("v2 · 2024-03-12 · in NSP-C0003 on tape LTO-0007"); FileID/PriorHash let the
	// UI open the full version history / restore that exact version.
	FileID       int    `json:"file_id,omitempty"`
	PriorHash    string `json:"prior_hash,omitempty"`
	PriorVersion string `json:"prior_version,omitempty"`
}

// ExtDrift is the per-file-type headline row (".NEF: 2 missing, 0 modified").
type ExtDrift struct {
	Ext           string `json:"ext"`
	Missing       int    `json:"missing"`
	Modified      int    `json:"modified"`
	New           int    `json:"new"`
	Moved         int    `json:"moved"`
	Unknown       int    `json:"unknown,omitempty"`
	Informational bool   `json:"informational"`
}

// DriftReport is the persisted result of a Rescan & compare for one collection.
type DriftReport struct {
	At           time.Time      `json:"at"`
	CollectionID int            `json:"collection_id"`
	Counts       map[string]int `json:"counts"`      // alarm totals: unchanged,new,modified,missing,moved
	InfoCounts   map[string]int `json:"info_counts"` // informational-extension totals (excluded from alarms)
	ByExt        []ExtDrift     `json:"by_ext"`
	Items        []DriftItem    `json:"items"` // only the changed files (not UNCHANGED)
	// Unread lists folders and files the rescan could not read (at most 200);
	// packaged files there are UNKNOWN.
	Unread []string `json:"unread,omitempty"`
}

// Unknown returns the number of packaged files the rescan could not check,
// because it could not read where they are. They are not changes, and an archive
// with any is not in sync.
func (r *DriftReport) Unknown() int {
	if r == nil {
		return 0
	}
	return r.Counts["unknown"]
}

// Changes returns the number of non-informational changes (the alarm total).
func (r *DriftReport) Changes() int {
	if r == nil {
		return 0
	}
	return r.Counts["new"] + r.Counts["modified"] + r.Counts["missing"] + r.Counts["moved"]
}

// currentSchemaVersion is THE catalog schema version this build understands. It is
// stamped into catalog.json on every save. The forward-compatibility contract:
//   - file version  == current → proceed normally
//   - file version  <  current → run ordered, idempotent migrations (backup first)
//   - file version  >  current → REFUSE TO WRITE (a newer app wrote it); reads only
//
// Evolving the schema is governed by hard rules in docs/CONTRIBUTING.md
// ("Schema versioning"): persisted fields are append-only, removal needs a
// migration + a major bump, and every field must tolerate being absent.
const currentSchemaVersion = 10

// schemaMigration transforms the in-memory catalog UP TO the version named by To.
// Each MUST be idempotent (safe to run twice) and is applied in ascending To order.
type schemaMigration struct {
	To int
	Fn func(c *catalog)
}

// schemaMigrations is the ordered registry. To evolve the schema: bump
// currentSchemaVersion, APPEND a migration whose To equals the new version, and
// NEVER edit or remove an existing entry (old catalogs still replay it).
var schemaMigrations = []schemaMigration{
	// 0 → 1: the first versioned schema. Catalogs written before schema versioning
	// have no schema_version field (reads as 0) but are STRUCTURALLY identical to v1
	// — every field was already append-only and absent-tolerant — so this only
	// stamps the version. Idempotent by construction (empty body).
	{To: 1, Fn: func(c *catalog) {}},
	// 1 → 2: Locations became first-class. Create a Location per distinct prior
	// (free-text label, offsite) pairing among volumes and attach each volume to it,
	// so 3-2-1 offsite math can read Location.Offsite. The legacy per-volume Offsite
	// bool is preserved (reads keep working); this only ADDS Locations + location_id.
	{To: 2, Fn: migrateLocations},
	// 2 → 3: drive SNAPSHOTS became a first-class catalog record (the full offline
	// inventory of every dock-ingested drive). Purely additive — pre-v3 catalogs
	// simply have no snapshots yet; the field is absent-tolerant. The bump exists so
	// an OLDER build refuses to write a snapshot-bearing catalog (it would silently
	// drop the snapshots on save). Empty body — nothing to transform.
	{To: 3, Fn: func(c *catalog) {}},
	// 3 → 4: Events + Templates became first-class, and File gained shot_at/role/
	// camera_serial/event_id. All additive and absent-tolerant; the bump makes older
	// builds refuse to write (they'd drop events/templates/media-metadata). Empty
	// body — nothing to transform.
	{To: 4, Fn: func(c *catalog) {}},
	// 4 → 5: Conflicts (same-logical-file/different-bytes review queue) became a
	// first-class record. Additive; the bump makes older builds refuse to write (they
	// would drop pending/resolved conflict decisions). Empty body.
	{To: 5, Fn: func(c *catalog) {}},
	// 5 → 6: Plans (template-driven cold-drive reorganization) became first-class.
	// Additive; the bump makes older builds refuse to write (they'd drop plans and
	// their execution progress). Empty body.
	{To: 6, Fn: func(c *catalog) {}},
	// 6 → 7: managed-territory Quarantine (staged, reversible, never-completable
	// isolation of files inside destinations Obelisk populated) became first-class.
	// Additive; the bump makes older builds refuse to write (they'd drop the
	// _deleted staging records and their restore/history state). Empty body.
	{To: 7, Fn: func(c *catalog) {}},
	// 7 → 8: the file-role taxonomy generalized from photography-specific
	// (RAW/EDITED-EXPORT/SIDECAR/CATALOG/VIDEO) to discipline-neutral
	// (ORIGINALS/DELIVERABLES/SIDECARS/PROJECT-FILES). This remaps stored role
	// strings on Files, snapshot files, and template route keys. Idempotent —
	// already-new values pass through unchanged. VIDEO maps to DELIVERABLES as the
	// common case (a rescan re-derives roles by extension).
	{To: 8, Fn: migrateRolesV8},
	// 8 → 9: each copy records the key, hashes and tapes it was written with, so a
	// rebuild no longer stops older copies from verifying. Each existing copy
	// inherits its package's current values. Idempotent: a copy that already holds
	// its own values is left alone. A copy written before copy IDs keeps its
	// last-verified date but loses its credit until a full check identifies it.
	{To: 9, Fn: migrateCopyValuesV9},
	// 9 → 10: a copy may carry the mark "drive not confirmed" (Copy.drive_unconfirmed): it
	// was written to a drive that could not be told apart from other drives. Additive and
	// absent-tolerant; the bump makes an older build refuse to write (it would drop the
	// mark). A current copy already on record on a drive volume with no identity cannot
	// be confirmed, so it takes the mark (catalog database: applyCatalogDBV3).
	{To: 10, Fn: migrateDriveMarkV10},
}

// migrateDriveMarkV10 marks each current copy recorded on a drive volume with no drive
// identity: nothing shows it is on that drive.
func migrateDriveMarkV10(c *catalog) {
	unsure := map[int]bool{}
	for _, v := range c.Volumes {
		unsure[v.ID] = cannotConfirm(v)
	}
	for _, ch := range c.Chunks {
		for i := range ch.Copies {
			if cp := &ch.Copies[i]; !cp.Superseded && copyOnAny(cp.VolumeID, cp.Segments, unsure) {
				cp.DriveUnconfirmed = true
			}
		}
	}
}

// copyOnAny reports whether a copy sits on one of the volumes in set: a spanned set on
// its tapes' volumes, any other copy on its own.
func copyOnAny(volumeID int, segs []Segment, set map[int]bool) bool {
	if len(segs) == 0 {
		return set[volumeID]
	}
	for _, sg := range segs {
		if set[sg.VolumeID] {
			return true
		}
	}
	return false
}

// migrateCopyValuesV9 gives each copy that has none its package's current key,
// hashes and sidecar hashes, and a current spanned copy its package's segments.
func migrateCopyValuesV9(c *catalog) {
	for _, ch := range c.Chunks {
		for i := range ch.Copies {
			cp := &ch.Copies[i]
			if cp.PayloadHash != "" || cp.KeyRef != "" {
				continue
			}
			ch.stampCopy(cp)
			if ch.Spanned && !cp.Superseded && len(cp.Segments) == 0 {
				cp.Segments = append([]Segment(nil), ch.Segments...)
			}
			markUnidentifiedOld(ch, cp)
		}
		settleOldStatus(ch)
	}
}

// markUnidentifiedOld takes the credit from a current package copy written before
// copy IDs. Its last-verified date stays; a failed copy stays failed.
func markUnidentifiedOld(ch *Chunk, cp *Copy) {
	if ch.Mirror || cp.Superseded || cp.CopyID != "" || (cp.VerifyOK != nil && !*cp.VerifyOK) {
		return
	}
	cp.VerifyOK, cp.Unidentified = nil, idNone
}

// settleOldStatus is the package's status once its copies lost that credit: written,
// not verified, until a check identifies a copy.
func settleOldStatus(ch *Chunk) {
	if ch.Mirror || (ch.Status != "VERIFIED" && ch.Status != StatusAdoptedVerified) ||
		ch.CurrentCopyCount() == 0 || ch.VerifiedCopyCount() > 0 {
		return
	}
	bad := false
	ch.Status, ch.VerifyOK = "WRITTEN", &bad
}

// remapLegacyRole maps a pre-v8 (photography-specific) role string to the neutral
// taxonomy. Already-migrated / OTHER / blank values pass through unchanged, so it
// is safe to run twice.
func remapLegacyRole(r string) string {
	switch strings.ToUpper(strings.TrimSpace(r)) {
	case "RAW":
		return RoleOriginals
	case "EDITED-EXPORT":
		return RoleDeliverables
	case "SIDECAR":
		return RoleSidecars
	case "CATALOG":
		return RoleProject
	case "VIDEO":
		return RoleDeliverables // best-effort; a rescan reclassifies by extension
	}
	return r
}

// migrateRolesV8 rewrites every stored legacy role: on File rows, on snapshot files
// and their per-role tallies, and on template route keys. Content-addressed history
// (File.Versions) carries no role, so nothing else needs touching.
func migrateRolesV8(c *catalog) {
	for _, f := range c.Files {
		f.Role = remapLegacyRole(f.Role)
	}
	for _, snap := range c.Snapshots {
		for i := range snap.Files {
			snap.Files[i].Role = remapLegacyRole(snap.Files[i].Role)
		}
		snap.RoleFiles = remapRoleMapInt(snap.RoleFiles)
		snap.RoleBytes = remapRoleMapInt64(snap.RoleBytes)
	}
	for _, t := range c.Templates {
		if len(t.Routes) == 0 {
			continue
		}
		// Iterate legacy keys in sorted order so a collision (e.g. both EDITED-EXPORT
		// and VIDEO map to DELIVERABLES) resolves DETERMINISTICALLY — the migration
		// must produce identical bytes on every run.
		keys := make([]string, 0, len(t.Routes))
		for k := range t.Routes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		nr := make(map[string]string, len(t.Routes))
		for _, k := range keys {
			nk := remapLegacyRole(k)
			if _, ok := nr[nk]; ok {
				continue // first (lowest-sorting) legacy key wins the merged route
			}
			nr[nk] = t.Routes[k]
		}
		t.Routes = nr
	}
}

func remapRoleMapInt(m map[string]int) map[string]int {
	if len(m) == 0 {
		return m
	}
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[remapLegacyRole(k)] += v
	}
	return out
}

func remapRoleMapInt64(m map[string]int64) map[string]int64 {
	if len(m) == 0 {
		return m
	}
	out := make(map[string]int64, len(m))
	for k, v := range m {
		out[remapLegacyRole(k)] += v
	}
	return out
}

// migrateLocations is the 1→2 step: fold every volume's free-text Location + Offsite
// bool into first-class Location rows. Idempotent — a volume that already has a
// location_id is left alone, and existing Location rows are reused by (name, offsite).
func migrateLocations(c *catalog) {
	if c.NextID == nil {
		c.NextID = map[string]int{}
	}
	type key struct {
		name    string
		offsite bool
	}
	idByKey := map[key]int{}
	for _, l := range c.Locations {
		idByKey[key{strings.ToLower(strings.TrimSpace(l.Name)), l.Offsite}] = l.ID
	}
	now := time.Now().UTC()
	for _, v := range c.Volumes {
		if v.LocationID != 0 {
			continue
		}
		name := strings.TrimSpace(v.Location)
		if name == "" {
			if v.Offsite {
				name = "Offsite"
			} else {
				name = "Onsite"
			}
		}
		k := key{strings.ToLower(name), v.Offsite}
		id, ok := idByKey[k]
		if !ok {
			c.NextID["location"]++
			id = c.NextID["location"]
			c.Locations = append(c.Locations, &Location{ID: id, Name: name, Offsite: v.Offsite,
				Notes: "migrated from the per-volume offsite flag", CreatedAt: now})
			idByKey[k] = id
		}
		v.LocationID = id
	}
}

type catalog struct {
	// SchemaVersion MUST stay the first field. Absent (0) on pre-versioning catalogs;
	// migrated up to currentSchemaVersion on load. See currentSchemaVersion.
	SchemaVersion int            `json:"schema_version"`
	NextID        map[string]int `json:"next_id"`
	Collections   []*Collection  `json:"collections"`
	Folders       []*Folder      `json:"folders"`
	Files         []*File        `json:"files"`
	Chunks        []*Chunk       `json:"chunks"`
	Keys          []*KeyMeta     `json:"keys"`
	BurnQueues    []*BurnQueue   `json:"burn_queues"`
	Volumes       []*Volume      `json:"volumes"`
	Locations     []*Location    `json:"locations"` // physical places volumes live (the "1" in 3-2-1)
	Drift         []*DriftReport `json:"drift"`     // latest reconcile report per collection
	DockSessions  []*DockSession `json:"dock_sessions"`
	// Snapshots is the complete offline inventory of every dock-ingested drive
	// (one per volume, keyed by VolumeID). It is what lets Volumes/Treemap describe
	// an unplugged drive. See VolumeSnapshot.
	Snapshots []*VolumeSnapshot `json:"volume_snapshots,omitempty"`
	// Scans: one record per drive scan, newest last, capped per drive. Each
	// record's file list is stored compressed in the scans folder, not here. See
	// ScanRecord and scanhistory.go.
	Scans []*ScanRecord `json:"volume_scans,omitempty"`
	// Reference: the drive or archive other scans are compared against by default;
	// CompareRuns: the saved comparisons, newest last, capped. Each run's per-file
	// results are in the compares folder. See compare.go.
	Reference   *ReferenceMark `json:"reference,omitempty"`
	CompareRuns []*CompareRun  `json:"compare_runs,omitempty"`
	// Events (named happenings files belong to) and Templates (role→destination
	// routing documents). Additive in schema v4. See Event / Template.
	Events    []*Event    `json:"events,omitempty"`
	Templates []*Template `json:"templates,omitempty"`
	// Conflicts: true same-logical-file/different-bytes disagreements awaiting (or
	// carrying) a human decision. Additive in schema v5. See Conflict.
	Conflicts []*Conflict `json:"conflicts_review,omitempty"`
	// Plans: template-driven cold-drive reorganizations authored against snapshots and
	// executed serial-bound in any order. Additive in schema v6. See Plan.
	Plans      []*Plan      `json:"plans,omitempty"`
	TapeChecks []TapeHealth `json:"tape_checks"` // append-only tape-drive diagnostic snapshots, newest last
	// Protection profiles (the 3-2-1 model), their per-archive/per-folder
	// assignments, and the latest recomputed status summary per collection.
	Profiles    []*Profile           `json:"profiles"`
	Assignments []*Assignment        `json:"assignments"`
	Protection  []*ProtectionSummary `json:"protection"`
	Audit       []Audit              `json:"audit"`
	// Quarantine: files/folders staged into <destination_root>/_deleted inside managed
	// territory — never deleted by the tool, reversible via un-quarantine. Additive in
	// schema v7. See QuarantineEntry / quarantine.go.
	Quarantine []*QuarantineEntry `json:"quarantine,omitempty"`
	// BackupSessions: the append-only history of incremental "back up changes" runs —
	// each a named, stateless snapshot of "what was new that day" onto one volume. They
	// carry no execution state (the delta is always recomputed from the catalog); they
	// exist to show a Backup History and to feed Home's periodic-backup recognition
	// natively. Additive; tolerated absent on older catalogs. See incremental.go.
	BackupSessions []*BackupSession `json:"backup_sessions,omitempty"`
	// DestinationChoices: the user's recorded "Use it anyway" decisions for mirror
	// and backup destinations that other accounts can change or whose filesystem
	// cannot record permissions. Each is tied to a folder's identity and a
	// fingerprint of its permissions; see destchoice.go. Additive.
	DestinationChoices []*DestinationChoice `json:"destination_choices,omitempty"`
}

// compactThreshold is the file count above which the catalog is saved as compact
// (non-indented) JSON — see save(). Below it, catalogs stay pretty-printed and
// text-editor-inspectable.
const compactThreshold = 50_000

type Store struct {
	mu sync.Mutex
	// srcGate makes "this folder is a source" and "this folder is being written"
	// exclusive (source_gate.go). When both are held, it is taken before mu.
	srcGate sourceGate
	path    string
	// ownerRelease gives up this store's hold on its data folder (dataowner.go);
	// closing the store calls it.
	ownerRelease func()
	c            catalog
	lastBak      string // YYYYMMDD of the most recent daily backup written
	// backups is the daily backup of the catalog database being made, if any: it
	// runs without the store's lock, and closing the database waits for it.
	backups sync.WaitGroup
	// readOnly latches when catalog.json was written by a NEWER schema than this
	// build understands. Every write is then refused (silently dropping fields the
	// newer app added would be data loss); reads/viewing still work. See OpenStore.
	readOnly       bool
	readOnlyReason string
	// fileIdx indexes Files by (collection|folder|relpath) so UpsertFile is O(1)
	// instead of a linear scan — the difference between an O(n) and an O(n²) scan
	// at a million files. Rebuilt from the catalog on open; kept in sync by
	// UpsertFile. Nil until first built.
	fileIdx map[string]*File
	// versionsRetained caps the per-file retained-version history (0 = unlimited,
	// the default). The App sets it from config before a scan/reconcile so UpsertFile
	// can prune under the lock. Capping only forgets the catalog's POINTER to old
	// bytes — the bytes stay sealed in their packages; it never deletes media.
	versionsRetained int
	// Batched persistence: during a long job (scan/adopt/mirror) the App brackets
	// the work in BeginBatch/EndBatch; while batchDepth>0, save() coalesces writes
	// (at most one every batchInterval) and marks the catalog dirty, then EndBatch
	// forces a final write. Crash-safety is preserved because those jobs are
	// idempotent re-runs (see BeginBatch).
	batchDepth    int
	dirty         bool
	lastSave      time.Time
	batchInterval time.Duration
	// saveGen counts saves asked for, so a job can tell whether it changed the
	// catalog (see SaveGen and ChangedSince).
	saveGen uint64
	// credits caches the index of copies credited to files, per archive (0 = all), for
	// the catalog as of saveGen and its number of packages (see creditsLocked).
	credits map[int]*creditEntry
	// creditBuilds counts the times an index was built, for tests of the cache.
	creditBuilds int
	// failSave is a test-only fault-injection seam: nil in production. When set, it is
	// consulted at the top of writeCatalog so a test can simulate a disk-write failure
	// and prove persistence errors propagate instead of being silently dropped.
	failSave func() error
	// failSaveJobs is the same seam for the JOBS sidecar: nil in production, consulted
	// at the top of saveJobs. It is a per-Store field rather than a package global on
	// purpose — OB-002's regressions run concurrent jobs, and a shared mutable hook
	// would let one test's injected fault reach another's store.
	failSaveJobs func() error
	// persistObserver is a test-only OBSERVATION seam: nil in production, installed
	// only through openStore. Every attempted authority write reports itself here via
	// notePersist BEFORE the gates that could turn it into an early return, so a test
	// can prove a refused startup attempted no write at all — an absent catalog.json.tmp
	// proves nothing, because a successful rename removes that name too. Covers
	// writeCatalog, dailyBackup (create and prune) and backupBeforeMigrate. Jobs-sidecar
	// writes are outside this observer's scope: loadJobs can call saveJobs during startup
	// reconciliation, but a rejected catalog read returns before loadJobs is reached. The
	// dataDir MkdirAll precedes the read and is also outside this observer's scope.
	persistObserver func(op, path string)
	// be is the catalog database when the store runs on the SQLite engine
	// (OBELISK_CATALOG_ENGINE=sqlite, catalogdb_store.go); nil for catalog.json.
	// Every record still lives in c; each save writes the records that changed.
	be     catalogBackend
	closed bool // Close was called; every later save is refused
	// held names the restore or data folder move that holds the catalog
	// (holdEdits): while it is set no job starts and nothing is written, except
	// by the holder itself (holderWriting, set by closeWithCopy). isHeld mirrors
	// it for the job board, which checks it without s.mu.
	held          string
	isHeld        atomic.Bool
	holderWriting atomic.Bool
	// lostErr is a change the catalog database dropped where no caller could be
	// told (a commit that failed holding file writes, a file write whose method
	// returns no error). FlushPending, EndBatch and Close return it, so no job that
	// changed the catalog reports success after it; a save that lands still
	// succeeds. It lasts until the store is reopened.
	lostErr error
	lostGen uint64 // saveGen when a change was last lost
	jobs    struct {
		mu      sync.Mutex
		next    int
		rows    []*Job
		loaded  bool   // a validated or successfully published sidecar has existed
		loadErr error  // refused reload: blocks every later jobs publication
		path    string // jobs.json sidecar (persists the board across restarts)
		// On the database engine (store_jobs.go): each job's row as last committed,
		// the next ID as last committed, and whether jobs.json's board has still to
		// be marked moved.
		inDB       bool // the board is in the catalog database, set on open
		stored     map[int]string
		storedNext int
		moving     bool
	}
}

// fileKey is the UpsertFile index key: a file is unique per (collection, folder,
// rel path).
func fileKey(collectionID, folderID int, rel string) string {
	return strconv.Itoa(collectionID) + "|" + strconv.Itoa(folderID) + "|" + rel
}

// buildFileIndexLocked (re)builds fileIdx from the catalog. Caller holds no lock
// during OpenStore (single-threaded); UpsertFile builds it lazily under the lock.
func (s *Store) buildFileIndexLocked() {
	idx := make(map[string]*File, len(s.c.Files))
	for _, f := range s.c.Files {
		idx[fileKey(f.CollectionID, f.FolderID, f.RelPath)] = f
	}
	s.fileIdx = idx
}

// openStoreFailSave, when non-nil, seeds the new Store's failSave seam at the top of
// OpenStore — the only way a test can inject a write failure into the recovery save
// OpenStore performs before returning. nil in production. See the failSave field.
var openStoreFailSave func() error

// decodeCatalogJSON is the shared pure native decoder. Startup policy stays in openStore.
func decodeCatalogJSON(raw []byte, c *catalog) error { return json.Unmarshal(raw, c) }

func OpenStore(dataDir string) (*Store, error) {
	return openStore(dataDir, readFileRetrying, nil)
}

// catalogEngineEnv chooses the catalog engine: unset or "sqlite" uses catalog.db
// (the default), moving an existing catalog.json into it first; "json" keeps the
// catalog in catalog.json, as every version before the database did.
const catalogEngineEnv = "OBELISK_CATALOG_ENGINE"

// catalogEngine returns the engine named by catalogEngineEnv, or an error for a
// name it does not know.
func catalogEngine() (string, error) {
	switch e := os.Getenv(catalogEngineEnv); e {
	case "json":
		return "json", nil
	case "":
		// A build without the database engine (the launcher-only build) keeps
		// catalog.json when no engine is named.
		if openCatalogBackend == nil {
			return "json", nil
		}
		return "sqlite", nil
	case "sqlite":
		return "sqlite", nil
	default:
		return "", fmt.Errorf("%s=%q is not a catalog engine; use json or sqlite", catalogEngineEnv, e)
	}
}

// catalogBackend is the catalog database behind a store on the SQLite engine. Its
// implementation (catalogdb_store.go) is linked into the full build only.
type catalogBackend interface {
	// flush writes every record of c that changed since the last commit, in one
	// transaction, and commits it. A record the database refuses is reported and
	// tried again by the next flush; the others commit. A failed commit returns a
	// *catalogChangesLost: memory is kept and written again next time, but the
	// transaction's file writes are gone.
	flush(c *catalog) error
	close() error
	// abandon closes the database without writing anything, for a startup that
	// was refused after the database was opened.
	abandon()

	// File records live in the database, never in memory (catalogdb_files.go).
	// Writes join the open transaction, which the next save commits.
	fileScan(q fileQuery, fn func(*File) error) error
	filePage(q fileQuery, cur fileCursor, n int) ([]*File, fileCursor, bool, error)
	fileGet(id int) (*File, error)
	fileByKey(collectionID, folderID int, relPath string) (*File, error)
	filePut(f *File, isNew bool) error
	fileDelete(q fileQuery) (int, error)
	fileSetEvent(ids []int, eventID int) (int, error)
	fileClearEvent(eventID int) error
	fileStats(collectionID int) (int, int64, error)

	// Package listings live in the database, never in memory (catalogdb_chunks.go).
	chunkFiles(chunkID, list int) ([]ChunkFileRef, error)
	chunkFilesPut(ch *Chunk, ord int, lists map[int][]ChunkFileRef) error
	listingScan(chunkIDs, fileIDs []int, idsOnly bool, fn func(chunkID int, ref ChunkFileRef) error) error
	listingHashScan(chunkIDs []int, fn func(chunkID, fileID int, hash string, size int64) error) error
	listingsOfHash(hash string, fn func(chunkID int, ref ChunkFileRef) error) error
	unlinkedListings(hashes []string, fn func(chunkID int, ref ChunkFileRef) error) error

	// Drive snapshots' files, plans' entries and drift reports' items live in the
	// database, never in memory (catalogdb_drives.go). Each write puts the
	// record's header too, all or nothing.
	snapshotPut(snap *VolumeSnapshot, ord int, files []SnapFile) error
	snapFilePage(volumeID, after, n int) ([]SnapFile, int, error)
	planEntries(planID int) (*PlanMaps, error)
	planHasSatisfied(planID int) (bool, error)
	planPut(p *Plan, ord int, ch PlanChange) error
	driftPut(r *DriftReport, ord int, items []DriftItem) error
	driftItems(collectionID int) ([]DriftItem, error)

	// commit is flush that also writes, in the same transaction, the job rows and
	// meta values jobs returns once it knows whether every record was written
	// (catalogdb_jobs.go). unitErr is the records the database refused; commitErr
	// means nothing was saved.
	commit(c *catalog, jobs func(unitErr error) ([]storedJob, map[string]string, error)) (unitErr, commitErr error)
	// jobsLoad reads the committed job board and its meta values.
	jobsLoad() ([]storedJob, map[string]string, error)
	// The audit log lives in the database, never in memory: auditAdd queues an
	// entry for the next commit, and lastAudit reads the newest.
	auditAdd(a Audit)
	lastAudit() (*Audit, error)

	// Copies of the database (catalogdb_backup.go). snapshot writes a checked copy
	// of the last commit to dest and returns its schema version; dailyBackup writes
	// the day's backup beside the database and prunes the older ones.
	snapshot(dest string) (int, error)
	dailyBackup(now time.Time) error
}

// openCatalogBackend opens (or creates, or moves catalog.json into) the catalog
// database in dataDir and returns it with its catalog and, for a database written
// by a newer schema, why it is read-only. nil in a build without the engine.
var openCatalogBackend func(dataDir string) (catalogBackend, *catalog, string, error)

// openStore is OpenStore with its two boundaries injected, so a test can drive the
// REAL decision logic below instead of standing in a mock that already behaves.
// readFile supplies the catalog and jobs read RESULTS — bytes and error together — that the
// classification switches on, so an injected failure and a genuine one travel the
// identical branch. persistObserver, when non-nil, records attempted authority
// writes (see the Store field). Production has exactly one caller, OpenStore, which
// passes readFileRetrying and nil. Keeping these as parameters rather than package-level
// hooks means no shared mutable test state, no cleanup, and no way for one test's
// injected fault to reach another.
func openStore(dataDir string, readFile func(string) ([]byte, error), persistObserver func(op, path string)) (*Store, error) {
	// This process owns the data folder before anything in it is read, migrated or
	// rotated, and for as long as the store is open (dataowner.go). Another process
	// that owns it refuses this open at once. An engine this build does not know is
	// refused first, before anything is created.
	engine, err := catalogEngine()
	if err != nil {
		return nil, err
	}
	return openStoreOn(engine, dataDir, readFile, persistObserver)
}

// openStoreOn is openStore on a named engine ("sqlite" or "json").
func openStoreOn(engine, dataDir string, readFile func(string) ([]byte, error), persistObserver func(op, path string)) (*Store, error) {
	release, err := acquireDataDir(dataDir)
	if err != nil {
		return nil, err
	}
	s, err := openOwnedStore(engine, dataDir, readFile, persistObserver)
	if err != nil {
		release()
		return nil, err
	}
	s.ownerRelease = release
	tightenTopFiles(dataDir) // the catalog database and its journal are made by the engine
	return s, nil
}

// openOwnedStore opens the catalog in a data folder this process owns.
func openOwnedStore(engine, dataDir string, readFile func(string) ([]byte, error), persistObserver func(op, path string)) (*Store, error) {
	if err := os.MkdirAll(dataDir, privateDirMode); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dataDir, "catalog.json")}
	s.failSave = openStoreFailSave
	s.persistObserver = persistObserver
	s.jobs.path = filepath.Join(dataDir, "jobs.json")
	s.c.NextID = map[string]int{}
	if engine == "sqlite" {
		if openCatalogBackend == nil {
			return nil, errors.New("this build of Obelisk has no catalog database engine")
		}
		be, c, readOnly, err := openCatalogBackend(dataDir)
		if err != nil {
			return nil, err
		}
		s.be, s.path, s.c = be, filepath.Join(dataDir, "catalog.db"), *c
		if s.c.NextID == nil {
			s.c.NextID = map[string]int{}
		}
		if readOnly != "" {
			s.readOnly, s.readOnlyReason = true, readOnly
		}
		// A database a newer version wrote is read-only, and its board stays in
		// jobs.json, which this version can still write.
		s.jobs.inDB = !s.readOnly
		opened, err := s.finishOpen(readFile)
		if err != nil {
			// A refused startup leaves the database closed, as it found it.
			s.waitBackups() // a commit of the open may have started the day's backup
			be.abandon()
			return nil, err
		}
		return opened, nil
	}
	existed := false
	var raw []byte
	// Catalog-read classification (OB-001). Three outcomes, deliberately distinct,
	// because only ONE of them may end in a new catalog:
	//
	//   read succeeded  -> this is the existing catalog; parse it.
	//   not-found       -> the only case that may initialize a new one.
	//   anything else   -> refuse to start.
	//
	// The last branch is the fix. Permission denial, an I/O error, a directory in the
	// way, a share held by a backup agent or antivirus, a data dir whose mount is not
	// up: every one of those used to fall through here with err != nil and leave an
	// EMPTY in-memory catalog. Seeding below then set recovered=true and saved, which
	// renames a three-profile empty catalog over the unread original — and dailyBackup
	// went on to spend a backup slot on those empty bytes. An unavailable authority
	// must not be replaced by an apparently new one.
	b, readErr := readFile(s.path)
	switch {
	case readErr == nil:
		// A zero-length catalog is the classic torn-write/power-loss artifact. Treating
		// it as "brand new" (the old len(b) > 0 test) skipped the schema gate and the
		// pre-migration backup and then overwrote it. It is damaged input, not consent.
		if len(b) == 0 {
			return nil, fmt.Errorf("%s is empty (0 bytes) — that is a damaged catalog, not a new one. "+
				"Recover it from a catalog.json.bak-YYYYMMDD sidecar in the same folder, or move the "+
				"empty file aside if you really do want to start a new catalog here. "+
				"Refusing to overwrite it", s.path)
		}
		existed = true
		raw = b
		if err := decodeCatalogJSON(b, &s.c); err != nil {
			return nil, damagedCatalogError(s.path, fmt.Errorf("catalog.json is damaged: %w", err))
		}
		if err := checkStartRecords(&s.c); err != nil { // before anything is written
			return nil, damagedCatalogError(s.path, err)
		}
	case errors.Is(readErr, fs.ErrNotExist):
		// Genuinely absent: initialize a new catalog, exactly as before. Note what this
		// does NOT establish — that the operator INTENDED a new catalog. A previously
		// initialized data directory whose drive is not mounted also reads as absent.
		// Telling those apart needs storage identity, which this change does not add;
		// the residual is recorded against OB-001.
	default:
		// Any bytes handed back alongside an error are discarded on purpose: a partial
		// read must never be parsed as if it were the whole catalog.
		return nil, fmt.Errorf("cannot read %s: %w — refusing to start so an unreadable "+
			"catalog is never replaced by a new empty one. Check the file's permissions, "+
			"and that the drive holding the data folder is connected", s.path, readErr)
	}
	if s.c.NextID == nil {
		s.c.NextID = map[string]int{}
	}
	// Schema-version gate — the forward-compatibility guarantee (see
	// currentSchemaVersion). A brand-new catalog is simply stamped at current on its
	// first save; only an EXISTING file gets migrated or read-only-latched.
	if existed {
		switch {
		case s.c.SchemaVersion > currentSchemaVersion:
			// A newer app wrote this. Refuse to save: we'd silently drop fields we
			// don't understand. Viewing is fine; every write is blocked in writeCatalog.
			s.readOnly = true
			s.readOnlyReason = fmt.Sprintf(
				"catalog.json was created by a newer version of Obelisk (catalog schema v%d; this build understands v%d). "+
					"Upgrade the app to write to it — refusing to save so newer fields aren't silently dropped. Read-only viewing is allowed.",
				s.c.SchemaVersion, currentSchemaVersion)
		case s.c.SchemaVersion < currentSchemaVersion:
			// Older schema: back up the exact on-disk bytes, then replay migrations.
			from := s.c.SchemaVersion
			s.backupBeforeMigrate(raw, from)
			s.runMigrations(from)
		}
	}
	return s.finishOpen(readFile)
}

// checkStartRecords refuses a catalog with an empty (null) record among those the
// start reads: the rest of the open would crash on it.
func checkStartRecords(c *catalog) error {
	empty := func(what string, n int) error {
		return &emptyRecordError{fmt.Sprintf("%s %d", what, n+1)}
	}
	for i, q := range c.BurnQueues {
		if q == nil {
			return empty("burn queue", i)
		}
		for j, d := range q.Discs {
			if d == nil {
				return empty(fmt.Sprintf("in burn queue %d (%s), disc", q.ID, q.Name), j)
			}
		}
	}
	for i, ch := range c.Chunks {
		if ch == nil {
			return empty("package", i)
		}
	}
	for i, v := range c.Volumes {
		if v == nil {
			return empty("volume", i)
		}
	}
	for i, p := range c.Profiles {
		if p == nil {
			return empty("protection profile", i)
		}
	}
	return nil
}

// finishOpen runs the open-time recovery and seeding both engines share, then
// loads the job board.
func (s *Store) finishOpen(readFile func(string) ([]byte, error)) (*Store, error) {
	if err := checkStartRecords(&s.c); err != nil {
		return nil, damagedCatalogError(s.path, err)
	}
	// Reboot recovery: a disc caught mid-burn/mid-verify when the process
	// died is unknowable — the physical disc may be a coaster. Send it back
	// to PENDING so the operator re-burns on a fresh blank.
	recovered := false
	for _, q := range s.c.BurnQueues {
		for _, d := range q.Discs {
			if unreadAfterRestart(d) { // burned; only the read-back was cut short
				recovered = true
			} else if d.Status == "BURNING" || d.Status == "VERIFYING" {
				d.Detail = "reset to PENDING after restart (was " + d.Status + ") — the disc may be a coaster; re-burn on a fresh blank"
				d.Status = "PENDING"
				recovered = true
			}
		}
	}
	// Interrupted-job recovery: jobs are in-memory, so a chunk left mid-flight
	// (BUILDING/WRITING) when the process died is the only trace of an orphaned
	// job. Reset each to its prior stable state with an explanatory error, the
	// same spirit as the burn-queue recovery above.
	for _, c := range s.c.Chunks {
		switch c.Status {
		case "BUILDING":
			c.Status, c.Error = "PLANNED", "interrupted by shutdown mid-build — re-run Build"
			if c.Adopted { // it has no source files to build from
				c.Status, c.Error = "FAILED", storedErrorText("interrupted by shutdown mid-build; "+restageStep(c))
			}
			recovered = true
		case "WRITING":
			c.Status, c.Error = "STAGED", "interrupted by shutdown mid-write — re-run Write"
			recovered = true
		}
		// A spanned segment caught mid-write is an unknown partial file on the
		// medium; send it back to PENDING so the operator re-writes that tape.
		for i := range c.Segments {
			if c.Segments[i].Status == "WRITING" || c.Segments[i].Status == "WRITTEN" {
				c.Segments[i].Status = "PENDING"
				recovered = true
			}
		}
	}
	// Migration: pre-Volumes catalogs recorded only written_dest. Attach that as
	// a Copy on an auto-created "(unregistered)" volume so old data keeps working
	// and shows up in the Volumes/redundancy views.
	for _, c := range s.c.Chunks {
		if c.WrittenDest != "" && len(c.Copies) == 0 {
			v := s.ensureUnregisteredLocked()
			c.Copies = append(c.Copies, Copy{VolumeID: v.ID, Path: c.WrittenDest,
				WrittenAt: c.WrittenAt, LastVerifiedAt: c.VerifiedAt, VerifyOK: c.VerifyOK})
			c.stampCopy(&c.Copies[len(c.Copies)-1])
			recovered = true
		}
	}
	// Built-in profiles: ensure the three shipped profiles exist and stay
	// canonical (they are immutable, so we overwrite any drifted copy). Custom
	// user profiles are never touched. New catalogs start with just these three.
	if s.seedBuiltinProfilesLocked() {
		recovered = true
	}
	// Built-in routing template: seed the starter template set on a catalog with no
	// templates (never re-added once the operator deletes all of them within a run —
	// but a fresh open with zero templates re-seeds, matching the profiles spirit).
	if len(s.c.Templates) == 0 {
		s.seedBuiltinTemplateLocked()
		recovered = true
	}
	if recovered {
		// Loud non-fatal: recovery/seeding already applied in memory, so a boot that can't
		// persist it still beats no boot — it re-applies on the next successful save. Warn
		// the operator rather than refuse to open over a transient write failure.
		if err := s.save(); err != nil {
			log.Printf("WARNING: startup recovery could not be persisted (%v) — recovered "+
				"state may not survive another restart until the next successful save", err)
		}
	}
	// Load the persisted job board (sidecar), reconciling any job left RUNNING —
	// its goroutine died with the previous process — to INTERRUPTED so it is picked
	// up and visible with its partial artifacts rather than silently lost. The work
	// itself isn't auto-resumed; resumable ops (burn, span) are re-triggered by the
	// operator, and the chunk-status recovery above already reset mid-flight builds.
	load := s.loadJobsFrom
	if s.jobsInDB() {
		load = s.loadJobsDB
	}
	if err := load(readFile); err != nil {
		return nil, fmt.Errorf("open job board: %w", err)
	}
	return s, nil
}

// seedBuiltinProfilesLocked inserts any missing built-in profiles and refreshes
// existing ones to their canonical definition (built-ins are immutable). Returns
// true if anything changed. Caller holds no lock — OpenStore runs single-threaded.
func (s *Store) seedBuiltinProfilesLocked() bool {
	changed := false
	for _, bp := range builtinProfiles() {
		found := false
		for i, p := range s.c.Profiles {
			if p.ID == bp.ID {
				found = true
				if !p.Builtin || p.Name != bp.Name || p.RequiredCopies != bp.RequiredCopies ||
					p.RequiredDistinctMediaKinds != bp.RequiredDistinctMediaKinds ||
					p.RequiredOffsiteCopies != bp.RequiredOffsiteCopies || p.VerifyDueMonths != bp.VerifyDueMonths {
					s.c.Profiles[i] = bp
					changed = true
				}
				break
			}
		}
		if !found {
			s.c.Profiles = append(s.c.Profiles, bp)
			changed = true
		}
	}
	return changed
}

// ReadOnly reports whether the store refuses writes because catalog.json was
// created by a newer schema, and why. Callers (startup banner, preflight, the UI)
// surface the reason so the operator knows to upgrade rather than lose data.
func (s *Store) ReadOnly() (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readOnly, s.readOnlyReason
}

// runMigrations replays every registered migration whose target version is above
// the file's version and at/below what this build supports, in ascending order,
// then stamps the catalog at the current version. Each migration is idempotent, so
// a re-run (e.g. after a crash mid-migration) reproduces the same result.
func (s *Store) runMigrations(from int) {
	for _, m := range schemaMigrations {
		if m.To > from && m.To <= currentSchemaVersion {
			m.Fn(&s.c)
		}
	}
	s.c.SchemaVersion = currentSchemaVersion
}

// backupBeforeMigrate writes the EXACT pre-migration bytes to a timestamped sidecar
// so a schema upgrade is always reversible. Best-effort: a failed backup logs but
// never blocks the migration (the daily .bak also exists), though a successful one
// is the safety net we want before rewriting the catalog in a new shape.
func (s *Store) backupBeforeMigrate(raw []byte, from int) {
	if len(raw) == 0 {
		return
	}
	name := fmt.Sprintf("%s.pre-schema-v%d-%s", s.path, from, time.Now().Format("20060102-150405"))
	s.notePersist("pre-schema-backup", name)
	_ = writeNewFile(name, raw, privateFileMode) // never over an earlier backup of the same second
}

// save persists the catalog. During a batched job it COALESCES writes: it marks
// the catalog dirty and skips the write if one happened within batchInterval,
// so a scan/adoption that mutates thousands of times pays a handful of full-file
// writes instead of thousands (each of which marshals the whole catalog — O(n)
// per write, O(n·writes) total). EndBatch forces the final write. Callers hold
// s.mu. Crash-safety is preserved: see BeginBatch.
// changedLocked records a catalog change that the next save writes, without
// saving now (a file written into the open transaction, say). It counts like a
// save asked for, so a job that made only such changes still sees that it changed
// the catalog (SaveGen, ChangedSince). Caller holds s.mu.
func (s *Store) changedLocked() {
	s.dirty = true
	s.saveGen++
}

// noteLostLocked keeps a change that was lost where no caller could be told (see
// lostErr), and when: a job that started before it may have lost its own changes.
// Caller holds s.mu.
func (s *Store) noteLostLocked(err error) {
	if s.lostErr == nil {
		s.lostErr = err
	}
	s.lostGen = s.saveGen
}

// lostSinceLocked is lostErr when a change was lost after gen. Caller holds s.mu.
func (s *Store) lostSinceLocked(gen uint64) error {
	if s.lostErr != nil && s.lostGen > gen {
		return s.lostErr
	}
	return nil
}

func (s *Store) save() error {
	// The catalog has an unsaved change until a write succeeds (writeCatalog
	// clears this), so a failed or put-off save is still known about at the end
	// of a job (see FlushPending).
	if err := s.heldLocked(); err != nil {
		return err // refused: nothing is marked to be written later either
	}
	s.dirty = true
	s.saveGen++
	if s.batchDepth > 0 {
		iv := s.batchInterval
		if iv <= 0 {
			iv = 3 * time.Second
		}
		if !s.lastSave.IsZero() && time.Since(s.lastSave) < iv {
			return nil // coalesced — a real write happened recently
		}
	}
	return s.writeCatalog()
}

// saveNowLocked is save that always writes, also while a batch is open (this job's or
// another's) and a write has just been made. It is for a change that must be on disk
// before the next step is taken. Caller holds s.mu.
func (s *Store) saveNowLocked() error {
	if err := s.heldLocked(); err != nil {
		return err
	}
	s.changedLocked()
	return s.writeCatalog()
}

// SaveNow is saveNowLocked.
func (s *Store) SaveNow() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveNowLocked()
}

func (s *Store) writeCatalog() error {
	if err := s.writeGateLocked(); err != nil {
		return err
	}
	if s.be != nil {
		unitErr, commitErr := s.commitDBLocked(nil)
		if commitErr != nil {
			return commitErr
		}
		return unitErr
	}
	return s.writeCatalogJSON()
}

// writeGateLocked is what every catalog write checks first, on either engine: it
// reports the attempt, then refuses a write a test fault, a read-only catalog or a
// closed store forbids. Caller holds s.mu.
func (s *Store) writeGateLocked() error {
	// Record the ATTEMPT first — ahead of the fault seam and the read-only gate below,
	// either of which would otherwise return early and hide it from an observer.
	s.notePersist("catalog-write", s.path)
	// A held catalog is written only by its holder (closeWithCopy's commit).
	if !s.holderWriting.Load() {
		if err := s.heldLocked(); err != nil {
			return err
		}
	}
	// Test-only fault-injection seam (nil in production): simulate a write failure so
	// tests can prove persistence errors propagate rather than being dropped.
	if s.failSave != nil {
		if err := s.failSave(); err != nil {
			return err
		}
	}
	// Forward-compatibility gate: never overwrite a catalog a newer app created.
	if s.readOnly {
		return fmt.Errorf("%s", s.readOnlyReason)
	}
	// Stamp the schema version on every write — this is what makes the file
	// self-describing and lets a future build know how to read it.
	s.c.SchemaVersion = currentSchemaVersion
	if s.closed {
		return errors.New("the catalog is closed")
	}
	return nil
}

// commitDBLocked commits the catalog database's pending changes, with the job rows
// jobs returns when it is not nil (see catalogBackend.commit). A commit that saved
// everything leaves the catalog clean. Caller holds s.mu and has passed
// writeGateLocked.
func (s *Store) commitDBLocked(jobs func(unitErr error) ([]storedJob, map[string]string, error)) (unitErr, commitErr error) {
	unitErr, commitErr = s.be.commit(&s.c, jobs)
	if lost := (*catalogChangesLost)(nil); errors.As(commitErr, &lost) {
		s.noteLostLocked(commitErr)
	}
	if commitErr == nil && unitErr == nil {
		s.lastSave, s.dirty = time.Now(), false
		s.dailyBackupDBLocked()
	}
	return unitErr, commitErr
}

// writeCatalogJSON writes catalog.json whole. Caller holds s.mu and has passed
// writeGateLocked.
func (s *Store) writeCatalogJSON() error {
	// Pretty-print small catalogs (human-inspectable with any text editor — the
	// whole point of the JSON store) but switch to COMPACT JSON once the catalog
	// gets large: at 1M files the indentation alone is ~90 MB of whitespace, and
	// compact form parses meaningfully faster on load. A big catalog isn't
	// text-editor-inspectable anyway; `go test`/tools can pretty-print on demand.
	var b []byte
	var err error
	if len(s.c.Files) > compactThreshold {
		b, err = json.Marshal(&s.c)
	} else {
		b, err = json.MarshalIndent(&s.c, "", " ")
	}
	if err != nil {
		return err
	}
	// Crash durability: os.Rename swaps the directory entry atomically, but the
	// rename does NOT guarantee the temp file's CONTENTS reached stable storage —
	// after a power loss the entry can point at a file whose data blocks were never
	// flushed (a zero-length or torn catalog). So fsync the temp file's bytes BEFORE
	// the rename, then fsync the parent directory AFTER so the rename itself is
	// durable. On Windows syncDir is a no-op (directory fsync is unsupported there).
	f, err := createStage(s.path, privateFileMode)
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(b); err != nil {
		f.Close()
		_ = removeStage(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		_ = removeStage(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = removeStage(tmp)
		return err
	}
	if err := renameReplacing(tmp, s.path); err != nil {
		// The catalog is untouched and the bytes are still in memory; drop the stage.
		_ = removeStage(tmp)
		return err
	}
	// Best-effort; gracefully skipped where the platform/filesystem does not support
	// a directory fsync (the file content is already durable via f.Sync above).
	_ = syncDir(filepath.Dir(s.path))
	s.lastSave, s.dirty = time.Now(), false
	s.dailyBackup(b)
	return nil
}

// UsesDatabase reports whether the store runs on the catalog database engine.
func (s *Store) UsesDatabase() bool { return s.be != nil }

// Close saves anything not yet written and closes the catalog database. Every
// later save is refused. A catalog.json store has nothing to close.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	var err error
	// A held store saves nothing more: its swap closed or replaced it, and what
	// it still holds are edits it refused.
	if s.be != nil && s.dirty && !s.readOnly && s.held == "" {
		err = s.writeCatalog()
	}
	s.closed = true
	if s.be != nil {
		s.backups.Wait()
		err = errors.Join(err, s.be.close())
	}
	s.releaseOwnerLocked()
	return errors.Join(err, s.lostErr)
}

// releaseOwnerLocked gives up the closed store's hold on its data folder, once.
func (s *Store) releaseOwnerLocked() {
	if s.ownerRelease != nil {
		s.ownerRelease()
		s.ownerRelease = nil
	}
}

// BeginBatch enters batched-save mode: while active, save() coalesces catalog
// writes (at most one per batchInterval) instead of writing on every mutation.
// The App brackets scan / adoption / mirror jobs with BeginBatch/EndBatch.
//
// Crash-safety reasoning: these jobs are IDEMPOTENT RE-RUNS. A scan re-hashes the
// same source tree and UpsertFile replaces entries by (collection, folder, path);
// an adoption re-hashes the same media and skips payloads whose hash is already
// cataloged; a mirror re-writes the same files copy-then-verified. So if the
// process dies mid-job before the final write, re-running the job reproduces the
// same catalog state — nothing is silently lost, unlike a half-finished build or
// write (which are NOT batched and still persist immediately). Batching trades a
// few seconds of not-yet-persisted progress on a crash for avoiding an O(n·m)
// write storm; the trade is safe precisely because the work is replayable.
func (s *Store) BeginBatch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batchDepth++
}

// SaveGen is the count of saves asked for so far.
func (s *Store) SaveGen() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveGen
}

// ChangedSince reports whether a save was asked for after gen and the catalog
// still holds a change that is not on disk.
func (s *Store) ChangedSince(gen uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveGen > gen && s.dirty
}

// FlushPending writes the catalog now if it holds a change that is not on disk
// yet: a save that failed (and whose error a caller did not see) or one put off
// while a batch was open. It returns the write's error. A job calls it before it
// may report success.
func (s *Store) FlushPending() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dirty {
		if err := s.writeCatalog(); err != nil {
			return err
		}
	}
	return s.lostErr
}

// EndBatch leaves batched-save mode and forces the final write if anything is
// pending, RETURNING the error so a caller cannot report success for work that was
// never persisted (OB-002).
//
// Two deliberate properties:
//
//   - The error is returned, not dropped. Coalesced progress is allowed to sit in
//     memory during a batch, but the moment a job claims completion its catalog
//     changes must have reached the disk. Every caller folds this into its own error
//     via endBatchInto.
//   - It flushes whenever the catalog is dirty, NOT only when the depth reaches
//     zero. batchDepth is shared by every concurrent job, so the old
//     `batchDepth == 0` condition meant a job finishing while ANOTHER job still held
//     a batch wrote nothing and simply hoped that other job would flush later —
//     someone else's unrelated work became the precondition for this job's
//     durability. A finishing job now always writes.
//
// The tradeoff: when two jobs overlap, the flush also persists the other job's
// partially-applied state. That is safe — the catalog is one document written under
// s.mu, so it is always internally consistent, and every batched job is an
// idempotent re-run (see BeginBatch), so persisting its progress early can only save
// work on a replay. The cost is one extra full-catalog write per overlapping job.
func (s *Store) EndBatch() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.batchDepth > 0 {
		s.batchDepth--
	}
	if s.dirty {
		if err := s.writeCatalog(); err != nil {
			return err
		}
	}
	return s.lostErr
}

// endBatchInto ends a batched job and folds a failed final catalog write into the
// caller's error return. Used as `defer endBatchInto(a.Store, &err)` from every
// batch owner, which is why those functions name their error result.
//
// Neither cause is allowed to mask the other (OB-002): if the operation already
// failed, the flush failure is joined onto it rather than replacing it, and the
// original error stays unwrapped-to so existing errors.Is/As checks keep working.
func endBatchInto(s *Store, err *error) {
	ferr := s.EndBatch()
	if ferr == nil {
		return
	}
	if *err != nil {
		*err = fmt.Errorf("%w; additionally, the catalog could not be saved: %v", *err, ferr)
		return
	}
	*err = fmt.Errorf("the work finished but the catalog could not be saved, so it is NOT recorded: %w", ferr)
}

// dailyBackup writes catalog.json.bak-YYYYMMDD once per calendar day (best
// effort — a backup must never fail a save) and prunes to the newest 14, under
// the retention rule (retention.go): never the newest, never one made in the
// last day. Only names this writes (an eight-digit date) are counted.
func (s *Store) dailyBackup(b []byte) {
	day := time.Now().Format("20060102")
	if s.lastBak == day {
		return
	}
	s.lastBak = day
	bak := s.path + ".bak-" + day
	if _, err := os.Stat(bak); err != nil {
		s.notePersist("backup-create", bak)
		_ = writeNewFile(bak, b, privateFileMode)
	}
	var matches []string
	all, _ := filepath.Glob(s.path + ".bak-*")
	for _, m := range all {
		if validDailyBackupName(filepath.Base(m), filepath.Base(s.path)) {
			matches = append(matches, m)
		}
	}
	sort.Strings(matches) // YYYYMMDD suffix sorts chronologically
	var drop []string
	for len(matches) > 14 {
		drop = append(drop, filepath.Base(matches[0]))
		matches = matches[1:]
	}
	// nil store: this runs inside a save, under the store's lock, and the
	// folder is the catalog's own (checked when it was opened).
	for _, name := range removeRetained(nil, filepath.Dir(s.path), drop, kindCatalogBackup, true) {
		s.notePersist("backup-prune", filepath.Join(filepath.Dir(s.path), name))
	}
}

// validDailyBackupName reports a daily backup name of base: base.bak-YYYYMMDD.
func validDailyBackupName(name, base string) bool {
	d := strings.TrimPrefix(name, base+".bak-")
	if d == name || len(d) != 8 {
		return false
	}
	for _, r := range d {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// notePersist reports an attempted authority write to the observer openStore
// installed. nil in production, so every call site pays one nil check. Callers report
// the attempt BEFORE performing it, and before any gate that could skip it, so "zero
// attempts" is a statement about what the code tried, not only about what survived.
func (s *Store) notePersist(op, path string) {
	if s.persistObserver != nil {
		s.persistObserver(op, path)
	}
}

func (s *Store) next(kind string) int {
	s.c.NextID[kind]++
	return s.c.NextID[kind]
}

func (s *Store) Log(action, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditLocked(action, detail)
	_ = s.save()
}

// auditLocked adds an audit entry, which the next save writes: on the database
// engine it is queued for the next commit and the log stays in its table. Caller
// holds s.mu and saves.
func (s *Store) auditLocked(action, detail string) {
	a := Audit{At: time.Now().UTC(), Action: action, Detail: detail}
	if s.be != nil {
		s.be.auditAdd(a)
		return
	}
	s.c.Audit = append(s.c.Audit, a)
}

// LastAudit returns the most recent audit-log entry (nil if the log is empty) —
// the "last activity" the Home overview shows.
func (s *Store) LastAudit() *Audit {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.be != nil {
		a, err := s.be.lastAudit()
		if err != nil {
			log.Printf("reading the last audit entry: %v", err)
		}
		return a
	}
	if len(s.c.Audit) == 0 {
		return nil
	}
	a := s.c.Audit[len(s.c.Audit)-1]
	return &a
}

// ---- collections / folders / files -----------------------------------

func (s *Store) AddCollection(name string) *Collection {
	return s.AddCollectionKind(name, ArchiveSourced)
}

// AddCollectionKind creates an archive of a given kind (SOURCED / SOURCELESS). Both
// get the canonical 3-2-1 rule by default — protection counts copies the same way
// for both; a sourceless archive's file list just comes from adopted media.
func (s *Store) AddCollectionKind(name, kind string) *Collection {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !strings.EqualFold(kind, ArchiveSourceless) {
		kind = ArchiveSourced
	} else {
		kind = ArchiveSourceless
	}
	c := &Collection{ID: s.next("collection"), Name: name, Kind: kind, CreatedAt: time.Now().UTC()}
	s.c.Collections = append(s.c.Collections, c)
	// New Archives default to the canonical 3-2-1 rule (archive-level assignment).
	if s.profileLocked(DefaultProfileID) != nil {
		s.c.Assignments = append(s.c.Assignments, &Assignment{CollectionID: c.ID, Path: "", ProfileID: DefaultProfileID})
	}
	_ = s.save()
	return c
}

func (s *Store) Collections() []*Collection {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*Collection{}, s.c.Collections...)
}

func (s *Store) Collection(id int) *Collection {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.c.Collections {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// SetCollectionIntegrity sets (or clears, with nil) an archive's integrity
// override.
func (s *Store) SetCollectionIntegrity(id int, iv *Integrity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.c.Collections {
		if c.ID == id {
			c.Integrity = iv
			return s.save()
		}
	}
	return fmt.Errorf("archive %d not found", id)
}

// SetCollectionRetired retires or unretires an archive. retired=false clears both
// tiers (unretire). retired=true with hidden=false is the soft tier ("keep counting
// it"); hidden=true also hides its numbers from the global totals. Reversible; the
// transition is audit-logged. Never touches files on disk — only what the app shows.
func (s *Store) SetCollectionRetired(id int, retired, hidden bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.c.Collections {
		if c.ID == id {
			was := c.Retired
			c.Retired = retired
			c.RetireHidden = retired && hidden
			if retired {
				if !was {
					now := time.Now().UTC()
					c.RetiredAt = &now
				}
			} else {
				c.RetiredAt = nil
			}
			action, tier := "retire", "keep counting it"
			if !retired {
				action, tier = "unretire", "active"
			} else if hidden {
				tier = "hide its numbers"
			}
			s.auditLocked(action, fmt.Sprintf("%s (id %d) — %s; files on disk untouched", c.Name, id, tier))
			return s.save()
		}
	}
	return fmt.Errorf("archive %d not found", id)
}

// RemoveCollection permanently forgets an archive: it deletes the Collection row and
// every catalog record keyed to it (files, folders, drift, events, conflicts, profile
// assignments, protection summaries, backup sessions) and prunes its id out of any
// plan/dock scope. It deliberately KEEPS volumes, snapshots, keys, and the package /
// copy rows — a medium still self-describes, so its packages remain on the volume view
// as "from a removed archive" (their now-dangling CollectionID is that marker). It
// never deletes anything on disk. Returns what was forgotten vs. kept. The App-layer
// RemoveArchive enforces the confirm-name / export guards before calling this.
func (s *Store) RemoveCollection(id int) (RemoveCounts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var counts RemoveCounts
	found := false
	for _, c := range s.c.Collections {
		if c.ID == id {
			found = true
			break
		}
	}
	if !found {
		return counts, fmt.Errorf("archive %d not found", id)
	}

	// Files / folders (the records being forgotten). Packages keep their listings of
	// these files (see the file_delete_keeps_listings trigger).
	n, err := s.deleteFilesLocked(fileQuery{CollectionID: id})
	if err != nil {
		return counts, err
	}
	counts.Files = n
	folders := s.c.Folders[:0]
	for _, fo := range s.c.Folders {
		if fo.CollectionID == id {
			counts.Folders++
		} else {
			folders = append(folders, fo)
		}
	}
	s.c.Folders = folders

	// Other collection-keyed records — dropped (never resurfaced; the media keeps its
	// own truth). Packages/copies (Chunks) are KEPT on purpose.
	drift := s.c.Drift[:0]
	for _, d := range s.c.Drift {
		if d.CollectionID != id {
			drift = append(drift, d)
		}
	}
	s.c.Drift = drift
	events := s.c.Events[:0]
	for _, e := range s.c.Events {
		if e.CollectionID != id {
			events = append(events, e)
		}
	}
	s.c.Events = events
	conflicts := s.c.Conflicts[:0]
	for _, cf := range s.c.Conflicts {
		if cf.CollectionID != id {
			conflicts = append(conflicts, cf)
		}
	}
	s.c.Conflicts = conflicts
	assigns := s.c.Assignments[:0]
	for _, as := range s.c.Assignments {
		if as.CollectionID != id {
			assigns = append(assigns, as)
		}
	}
	s.c.Assignments = assigns
	prot := s.c.Protection[:0]
	for _, p := range s.c.Protection {
		if p.CollectionID != id {
			prot = append(prot, p)
		}
	}
	s.c.Protection = prot
	sessions := s.c.BackupSessions[:0]
	for _, b := range s.c.BackupSessions {
		if b.CollectionID != id {
			sessions = append(sessions, b)
		}
	}
	s.c.BackupSessions = sessions

	// Prune the id out of multi-archive scopes (plans, dock sessions) without deleting
	// those entities.
	for _, p := range s.c.Plans {
		p.ArchiveIDs = pruneID(p.ArchiveIDs, id)
	}
	for _, ds := range s.c.DockSessions {
		ds.ArchiveIDs = pruneID(ds.ArchiveIDs, id)
	}

	// Count kept packages + the distinct volumes they sit on (for the audit line).
	vols := map[int]bool{}
	for _, ch := range s.c.Chunks {
		if ch.CollectionID != id {
			continue
		}
		counts.Packages++
		for _, cp := range ch.Copies {
			if !cp.Superseded {
				vols[cp.VolumeID] = true
			}
		}
		for _, sg := range ch.allTapes() {
			if sg.VolumeID != 0 {
				vols[sg.VolumeID] = true
			}
		}
	}
	counts.Volumes = len(vols)

	// Finally drop the Collection row and rebuild the file index (stale keys gone).
	colls := s.c.Collections[:0]
	for _, c := range s.c.Collections {
		if c.ID != id {
			colls = append(colls, c)
		}
	}
	s.c.Collections = colls
	if err := s.save(); err != nil {
		return counts, err
	}
	return counts, nil
}

// pruneID returns ids with every occurrence of drop removed (nil-safe, order-stable).
func pruneID(ids []int, drop int) []int {
	if len(ids) == 0 {
		return ids
	}
	out := ids[:0]
	for _, v := range ids {
		if v != drop {
			out = append(out, v)
		}
	}
	return out
}

func (s *Store) FoldersOf(collectionID int) []*Folder {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Folder
	for _, f := range s.c.Folders {
		if f.CollectionID == collectionID {
			out = append(out, f)
		}
	}
	return out
}

// sourceFolders returns a copy of every registered source folder with a path.
func (s *Store) sourceFolders() []Folder {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Folder, 0, len(s.c.Folders))
	for _, f := range s.c.Folders {
		if strings.TrimSpace(f.Path) != "" {
			out = append(out, *f)
		}
	}
	return out
}

// recordFolderVolume stores the volume a source folder was seen on, when none was
// recorded yet. A recorded identity is never overwritten here.
func (s *Store) recordFolderVolume(folderID int, volumeID string) {
	if volumeID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.c.Folders {
		if f.ID == folderID && f.VolumeID == "" {
			f.VolumeID = volumeID
			_ = s.save()
			return
		}
	}
}

// SourceRoots returns every registered Archive source folder (across all
// collections) — the directories Obelisk only ever OPENS FOR READING.
func (s *Store) SourceRoots() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.c.Folders))
	for _, f := range s.c.Folders {
		if strings.TrimSpace(f.Path) != "" {
			out = append(out, f.Path)
		}
	}
	return out
}

// AssertOutsideSources is a PREFLIGHT PATHNAME CHECK, not the write-authority
// boundary. It refuses a destination whose ABSOLUTE PATHNAME STRING is at or
// beneath a registered source root. Empty paths pass (callers do their own
// required-ness check); resolution is best-effort so a not-yet-created destination
// is still checked by its intended absolute path.
//
// WHAT IT CANNOT DECIDE:
//
//   - a destination that CONTAINS a registered source — it tests one direction only,
//     so mirroring two registered folders to their common parent is permitted and
//     republishes the originals over themselves;
//   - an ALIAS of a source (junction, 8.3 short name, extended-length `\\?\`
//     spelling) — it compares spellings, and filepath.Abs preserves them;
//   - a NESTED link below a correct destination root — the entry check is right and
//     the escape happens one level below it;
//   - a root SUBSTITUTED after the check — the answer was true when it was given.
//
// The boundary that does decide those is Store.AuthorizeDestination in destauth.go:
// it opens the destination, decides on the identity of the opened object, and
// returns the handle every subsequent write goes through. Every writer now uses it
// or its source check (see the SCOPE note in destauth.go); none relies on this
// check. Do not read a pass from it as authorization to write.
func (s *Store) AssertOutsideSources(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	np := normPath(abs)
	for _, root := range s.SourceRoots() {
		rabs, err := filepath.Abs(root)
		if err != nil {
			rabs = root
		}
		rp := normPath(rabs)
		if rp == "" {
			continue
		}
		if np == rp || strings.HasPrefix(np, rp+"/") {
			return fmt.Errorf("refusing: %s is inside source root %s; Obelisk never writes into source data", path, root)
		}
	}
	return nil
}

// unionFile is one loose file being folded into a SOURCELESS archive's union.
// ShotAt/Role/CameraSerial carry the best-effort EXIF/role captured during the
// adopt walk, so union files become event-clusterable and routable.
type unionFile struct {
	RelPath      string
	Hash         string
	Size         int64
	ShotAt       time.Time
	Role         string
	CameraSerial string
}

// UpsertUnionFiles folds a batch of loose files into a SOURCELESS archive's file
// list, deduped by CONTENT HASH: a file whose hash already exists in the archive
// reuses that File (so the same content on two drives is ONE union entry with two
// copies). Returns the File IDs aligned with items, plus how many were NEW to the
// union (the rest are duplicates already present). One lock, O(files).
func (s *Store) UpsertUnionFiles(collectionID int, items []unionFile) (ids []int, added int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	byHash := map[string]*File{}
	if err := s.eachFileLocked(fileQuery{CollectionID: collectionID, WithHash: true}, func(f *File) error {
		if _, ok := byHash[f.Hash]; !ok {
			byHash[f.Hash] = cloneFile(f)
		}
		return nil
	}); err != nil {
		return nil, 0, err
	}
	now := time.Now().UTC()
	ids = make([]int, len(items))
	for i, it := range items {
		if it.Hash != "" {
			if e := byHash[it.Hash]; e != nil {
				ids[i] = e.ID
				// Backfill EXIF/role onto the shared union entry if this drive's copy
				// carried metadata the first-seen copy lacked.
				changed := false
				if e.ShotAt.IsZero() && !it.ShotAt.IsZero() {
					e.ShotAt, changed = it.ShotAt, true
				}
				if e.Role == "" && it.Role != "" {
					e.Role, changed = it.Role, true
				}
				if e.CameraSerial == "" && it.CameraSerial != "" {
					e.CameraSerial, changed = it.CameraSerial, true
				}
				if changed {
					if err := s.putFileLocked(e, false); err != nil {
						return nil, 0, err
					}
				}
				continue
			}
		}
		nf := &File{ID: s.next("file"), CollectionID: collectionID, FolderID: 0,
			RelPath: it.RelPath, SizeBytes: it.Size, HashAlg: "SHA256", Hash: it.Hash, FirstSeen: now,
			ShotAt: it.ShotAt, Role: it.Role, CameraSerial: it.CameraSerial}
		if err := s.putFileLocked(nf, true); err != nil {
			return nil, 0, err
		}
		if it.Hash != "" {
			byHash[it.Hash] = nf
		}
		ids[i] = nf.ID
		added++
	}
	return ids, added, s.save()
}

// SetVersionsRetained sets the per-file retained-version cap (0 = unlimited).
// Called before a scan/reconcile from config so UpsertFile prunes consistently.
func (s *Store) SetVersionsRetained(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n < 0 {
		n = 0
	}
	s.versionsRetained = n
}

func (s *Store) Flush() { s.mu.Lock(); defer s.mu.Unlock(); _ = s.save() }

// SearchQuery bundles the search filters. Empty fields are ignored, so a bare
// path query behaves exactly as before.
type SearchQuery struct {
	Text         string    // substring of the file's rel path (case-insensitive)
	Hash         string    // exact or prefix match of the SHA-256 (case-insensitive)
	Ext          string    // file extension filter, e.g. ".nef" (leading dot optional)
	Status       string    // protection status filter (COMPLETE, PARTIAL, …)
	CollectionID int       // 0 = all archives; else scope to this archive
	Role         string    // media role filter (RAW / EDITED-EXPORT / VIDEO / …)
	EventID      int       // event membership filter (0 = ignore; -1 = only unassigned)
	From         time.Time // capture-date lower bound (inclusive) on EXIF ShotAt
	To           time.Time // capture-date upper bound (inclusive)
	Limit        int
}

// Search answers "which chunk / which medium holds this file?" and the inverse
// queries — is THIS hash backed up, show me every unprotected .NEF in an archive.
func (s *Store) Search(qr SearchQuery) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(qr.Text))
	hash := strings.ToLower(strings.TrimSpace(qr.Hash))
	ext := strings.ToLower(strings.TrimSpace(qr.Ext))
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	status := strings.ToUpper(strings.TrimSpace(qr.Status))
	role := strings.ToUpper(strings.TrimSpace(qr.Role))
	limit := qr.Limit
	if limit <= 0 {
		limit = 200
	}
	eventName := map[int]string{}
	for _, e := range s.c.Events {
		eventName[e.ID] = e.Name
	}
	loc := map[int]*Chunk{} // fileID -> the last package that lists it
	// content -> the last package (not FAILED) that lists those bytes under any name:
	// where a renamed file, or one with the same bytes as another, can be restored from.
	locContent := map[contentKey]*Chunk{}
	if err := s.eachListingHashLocked(func(*Chunk) bool { return true }, func(ch *Chunk, fileID int, hash string, size int64) error {
		loc[fileID] = ch
		if hash != "" && ch.Status != "FAILED" {
			locContent[contentKey{ch.CollectionID, hash, size}] = ch
		}
		return nil
	}); err != nil {
		return nil, err
	}
	vol := map[int]*Volume{}
	for _, v := range s.c.Volumes {
		vol[v.ID] = v
	}
	// Per-file protection status (the six-status model) so search speaks the same
	// language as the dashboard and protection tree.
	fileCopies, _, err := s.creditsLocked(0)
	if err != nil {
		return nil, err
	}
	folderPath := map[int]string{}
	for _, fo := range s.c.Folders {
		folderPath[fo.ID] = filepath.ToSlash(fo.Path)
	}
	// By default, retired archives are excluded from search (they've stepped back from
	// attention). Selecting a specific archive (CollectionID > 0) still searches it,
	// retired or not — the filter only applies to the "all archives" default.
	retiredColl := map[int]bool{}
	if qr.CollectionID <= 0 {
		for _, c := range s.c.Collections {
			if c.Retired {
				retiredColl[c.ID] = true
			}
		}
	}
	// The path, hash (a prefix match — a full 64-char hash is an exact match), role,
	// event and capture-date filters are the query's; on the database engine they
	// run as SQL. Retirement, extension and protection status are checked here.
	fq := fileQuery{Text: q, HashPrefix: hash, Role: role, ShotFrom: qr.From, ShotTo: qr.To, Versions: true}
	if qr.CollectionID > 0 {
		fq.CollectionID = qr.CollectionID
	}
	switch {
	case qr.EventID > 0:
		fq.EventID = qr.EventID
	case qr.EventID == -1: // -1 = only files with no event
		fq.NoEvent = true
	}
	var out []map[string]any
	err = s.eachFileLocked(fq, func(f *File) error {
		if retiredColl[f.CollectionID] {
			return nil
		}
		if ext != "" && !strings.EqualFold(pathExt(f.RelPath), ext) {
			return nil
		}
		pst, pdet, pprof := s.fileProtectionLocked(f, fileCopies, folderPath)
		if status != "" && pst != status {
			return nil
		}
		row := map[string]any{"file_id": f.ID, "rel_path": f.RelPath, "size_bytes": f.SizeBytes, "hash": f.Hash, "ext": pathExt(f.RelPath)}
		row["protection_status"], row["protection_detail"] = pst, pdet
		if f.Role != "" {
			row["role"] = f.Role
		}
		if !f.ShotAt.IsZero() {
			row["shot_at"] = f.ShotAt
		}
		if f.EventID != 0 {
			row["event_id"] = f.EventID
			if n := eventName[f.EventID]; n != "" {
				row["event"] = n
			}
		}
		if len(f.Versions) > 0 { // total known content versions (current + retained history)
			row["version_count"] = len(f.Versions) + 1
		}
		if pprof != nil {
			row["profile_name"] = pprof.Name
		}
		ch, ok := loc[f.ID]
		if !ok && f.Hash != "" {
			ch, ok = locContent[contentKey{f.CollectionID, f.Hash, f.SizeBytes}]
		}
		if ok {
			row["chunk"] = ch.Name
			row["chunk_status"] = ch.Status
			row["written_dest"] = ch.WrittenDest
			row["key_ref"] = ch.KeyRef
			// The on-medium payload filename to look for (<name>.tar / <name>.tar.gpg).
			row["payload"] = payloadName(ch)
			// "which volumes, verified when?" — the whole point of the feature.
			// Superseded copies are not app restore sources, so they are kept apart.
			// With no current copy they are still where the data is, by hand.
			copies := make([]map[string]any, 0, len(ch.Copies))
			retired := []map[string]any{}
			for _, cp := range ch.Copies {
				e := map[string]any{"path": cp.Path, "verify_ok": cp.VerifyOK, "last_verified_at": copyPassedAt(&cp),
					"last_check_level": cp.LastCheckLevel, "last_check_ok": cp.LastCheckOK, "last_check_at": cp.LastCheckAt,
					"repair_files": ch.repairFilesLabel(&cp)}
				if at, failed := copyFailedAt(&cp); failed {
					e["check_failed"], e["check_failed_at"] = true, timePtr(at)
				}
				if cp.DriveUnconfirmed {
					e["drive_unconfirmed"] = true
				}
				if v := vol[cp.VolumeID]; v != nil {
					e["volume_label"], e["location"], e["kind"], e["barcode"] = v.Label, v.Location, v.Kind, v.Barcode
				}
				if cp.Superseded {
					retired = append(retired, e)
					continue
				}
				copies = append(copies, e)
			}
			row["copies"] = copies
			if len(copies) == 0 && len(retired) > 0 {
				row["retired_copies"] = retired
			}
			row["verified_copies"] = ch.verifiedPlaces(vol)
		}
		out = append(out, row)
		if len(out) >= limit {
			return errStopFiles
		}
		return nil
	})
	return out, err
}

// ---- chunks -----------------------------------------------------------

// splitChunkIDsLocked is the packages split into parts. The caller holds s.mu.
func (s *Store) splitChunkIDsLocked() map[int]bool {
	split := map[int]bool{}
	for _, c := range s.c.Chunks {
		if c.Spanned {
			split[c.ID] = true
		}
	}
	return split
}

// AddChunkErr adds a package with its listings and saves. A failure to record
// the listings is returned; the package is not added.
func (s *Store) AddChunkErr(c Chunk) (*Chunk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	nc := c
	nc.ID = s.next("chunk")
	nc.CreatedAt = time.Now().UTC()
	nc.Files, nc.UnknownFiles = nil, nil
	s.c.Chunks = append(s.c.Chunks, &nc)
	lists := map[int][]ChunkFileRef{}
	for list, refs := range [][]ChunkFileRef{c.Files, c.UnknownFiles} {
		if len(refs) > 0 || (refs != nil && s.be == nil) { // JSON keeps an empty, non-nil list as given
			lists[list] = refs
		}
	}
	if len(lists) > 0 {
		if err := s.setChunkListsLocked(&nc, lists); err != nil {
			s.c.Chunks = s.c.Chunks[:len(s.c.Chunks)-1]
			return nil, err
		}
	}
	return &nc, s.save()
}

func (s *Store) Chunk(id int) *Chunk {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.c.Chunks {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (s *Store) Chunks(collectionID int) []*Chunk {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Chunk
	for _, c := range s.c.Chunks {
		if collectionID == 0 || c.CollectionID == collectionID {
			out = append(out, c)
		}
	}
	return out
}

// ChunkedFileHashes maps fileID -> the hash recorded when it was chunked (from
// ChunkFileRef). A file whose current hash still matches is genuinely backed up;
// a mismatch means the on-disk version changed and needs re-chunking.
func (s *Store) ChunkedFileHashes(collectionID int) (map[int]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[int]string{}
	err := s.eachListingLocked(func(c *Chunk) bool { return c.CollectionID == collectionID && c.Status != "FAILED" }, false,
		func(_ *Chunk, ref ChunkFileRef) error {
			m[ref.FileID] = ref.Hash // later (newer) chunk wins for a re-chunked file
			return nil
		})
	return m, err
}

func (s *Store) ChunkedFileIDs(collectionID int) (map[int]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[int]bool{}
	err := s.eachListingLocked(func(c *Chunk) bool { return c.CollectionID == collectionID && c.Status != "FAILED" }, true,
		func(_ *Chunk, ref ChunkFileRef) error {
			m[ref.FileID] = true
			return nil
		})
	return m, err
}

// UpdateChunkErr persists the caller's in-memory edits to c and returns any save
// error. UpdateChunk is the legacy void wrapper kept so existing call sites compile
// unchanged; error-aware callers use UpdateChunkErr.
func (s *Store) UpdateChunkErr(c *Chunk) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save()
}

func (s *Store) UpdateChunk(c *Chunk) { _ = s.UpdateChunkErr(c) }

// AppendVerifyEventErr records one integrity check and persists. Callers set any
// status/verified_at fields on c first; this single save captures them too. If the
// save fails the appended event is rolled back before the error is returned, so a
// verify result that never reached disk is never left looking recorded in memory.
func (s *Store) AppendVerifyEventErr(c *Chunk, ev VerifyEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.Level == "" {
		ev.Level = "B" // legacy/always-full checks record as level B
	}
	c.VerifyEvents = append(c.VerifyEvents, ev)
	if err := s.save(); err != nil {
		c.VerifyEvents = c.VerifyEvents[:len(c.VerifyEvents)-1]
		return err
	}
	return nil
}

// AppendVerifyEvent is the legacy void wrapper kept so existing call sites compile
// unchanged; error-aware callers use AppendVerifyEventErr.
func (s *Store) AppendVerifyEvent(c *Chunk, ev VerifyEvent) { _ = s.AppendVerifyEventErr(c, ev) }

// ---- volumes + copies --------------------------------------------------

func (s *Store) ensureUnregisteredLocked() *Volume {
	for _, v := range s.c.Volumes {
		if v.Label == "(unregistered)" {
			return v
		}
	}
	v := &Volume{ID: s.next("volume"), Label: "(unregistered)", Kind: "OTHER",
		Notes: "auto-created for media written before volumes were tracked", CreatedAt: time.Now().UTC()}
	s.c.Volumes = append(s.c.Volumes, v)
	return v
}

// VolumeLabelTaken says a volume already has this label, compared without regard to
// letter case or surrounding spaces; "(unregistered)" counts.
func (s *Store) VolumeLabelTaken(label string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.labelTakenLocked(label)
}

func (s *Store) labelTakenLocked(label string) bool {
	label = strings.TrimSpace(label)
	for _, v := range s.c.Volumes {
		if strings.EqualFold(strings.TrimSpace(v.Label), label) {
			return true
		}
	}
	return false
}

// AddVolumeNamed is AddVolume that refuses a label another volume has, checked under
// the same lock as the add, so two requests cannot both make it.
func (s *Store) AddVolumeNamed(v Volume) (*Volume, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.labelTakenLocked(v.Label) {
		return nil, fmt.Errorf("a volume named %q already exists: choose it from the list, or use another name", strings.TrimSpace(v.Label))
	}
	return s.addVolumeLocked(v), nil
}

func (s *Store) EnsureUnregistered() *Volume {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.ensureUnregisteredLocked()
	_ = s.save()
	return v
}

func (s *Store) AddVolume(v Volume) *Volume {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addVolumeLocked(v)
}

func (s *Store) addVolumeLocked(v Volume) *Volume {
	nv := v
	nv.ID = s.next("volume")
	nv.CreatedAt = time.Now().UTC()
	if nv.Kind == "" {
		nv.Kind = "OTHER"
	}
	s.c.Volumes = append(s.c.Volumes, &nv)
	_ = s.save()
	return &nv
}

func (s *Store) Volumes() []*Volume {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*Volume{}, s.c.Volumes...)
}

func (s *Store) Volume(id int) *Volume {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.c.Volumes {
		if v.ID == id {
			return v
		}
	}
	return nil
}

func (s *Store) VolumeByBarcode(barcode string) *Volume {
	barcode = strings.TrimSpace(barcode)
	if barcode == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.c.Volumes {
		if strings.EqualFold(v.Barcode, barcode) {
			return v
		}
	}
	return nil
}

// VolumeBySerial finds a volume by its physical serial when the partition is
// not known. See VolumeByIdentity.
func (s *Store) VolumeBySerial(serial string) *Volume { return s.VolumeByIdentity(serial, "") }

// VolumesWithSerial counts the volumes recorded with a disk serial.
func (s *Store) VolumesWithSerial(serial string) int {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, v := range s.c.Volumes {
		if strings.EqualFold(strings.TrimSpace(v.Serial), serial) {
			n++
		}
	}
	return n
}

// VolumeByIdentity finds the volume for a drive read: the key to recognizing a
// re-inserted drive across dock sessions. Every partition of a disk shares the
// disk's serial, so a partition is matched by its partition ID too:
//   - the volume with this serial and partition ID;
//   - with no serial (a dock that masks it), the one volume with this
//     partition ID;
//   - else the one volume with this serial whose partition is not known to
//     differ (none recorded, from before partitions were kept, or an ID of
//     another kind);
//   - with the partition unknown, the one volume with this serial.
//
// Anything else, including two volumes that could fit, matches none.
func (s *Store) VolumeByIdentity(serial, partition string) *Volume {
	serial, partition = usableSerial(serial), strings.TrimSpace(partition)
	if serial == "" && partition == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var sameSerial, samePart, unpartitioned []*Volume
	for _, v := range s.c.Volumes {
		vs := usableSerial(v.Serial)
		same, known := partitionCompare(v.PartitionID, partition)
		if known && same {
			if serial == "" || vs == "" || strings.EqualFold(vs, serial) {
				samePart = append(samePart, v)
			}
			continue
		}
		if serial != "" && strings.EqualFold(vs, serial) {
			sameSerial = append(sameSerial, v)
			if !known {
				unpartitioned = append(unpartitioned, v)
			}
		}
	}
	one := func(vs []*Volume) *Volume {
		if len(vs) == 1 {
			return vs[0]
		}
		return nil
	}
	switch {
	case partition != "" && len(samePart) > 0:
		return one(samePart)
	case partition != "" && serial != "":
		return one(unpartitioned)
	case partition == "":
		return one(sameSerial)
	}
	return nil
}

func (s *Store) UpdateVolume(v *Volume) { s.mu.Lock(); defer s.mu.Unlock(); _ = s.save() }

// SetVolumeIdentity writes the drive identity fields of from into v and nothing else,
// so a change made to v while the drive was read stays. It is on disk when it returns.
func (s *Store) SetVolumeIdentity(v *Volume, from Volume) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.heldLocked(); err != nil {
		return err
	}
	v.Serial, v.PartitionID, v.Model, v.DeviceSize, v.DeviceNote, v.DeviceAt = from.Serial, from.PartitionID, from.Model, from.DeviceSize, from.DeviceNote, from.DeviceAt
	return s.saveNowLocked()
}

// ---- locations ---------------------------------------------------------

// volumeOffsite is the single source of truth for whether a volume counts as the
// "1" in 3-2-1: its Location's Offsite flag when assigned, else the legacy
// per-volume Offsite bool (so unassigned/pre-migration volumes keep working).
func volumeOffsite(v *Volume, locs map[int]*Location) bool {
	if v == nil {
		return false
	}
	if v.LocationID != 0 {
		if l := locs[v.LocationID]; l != nil {
			return l.Offsite
		}
	}
	return v.Offsite
}

// locationsMapLocked indexes locations by ID for offsite resolution. Caller holds s.mu.
func (s *Store) locationsMapLocked() map[int]*Location {
	m := make(map[int]*Location, len(s.c.Locations))
	for _, l := range s.c.Locations {
		m[l.ID] = l
	}
	return m
}

func (s *Store) AddLocation(name string, offsite bool, notes string) *Location {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := &Location{ID: s.next("location"), Name: strings.TrimSpace(name), Offsite: offsite,
		Notes: strings.TrimSpace(notes), CreatedAt: time.Now().UTC()}
	s.c.Locations = append(s.c.Locations, l)
	_ = s.save()
	return l
}

func (s *Store) Locations() []*Location {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*Location{}, s.c.Locations...)
}

func (s *Store) Location(id int) *Location {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.c.Locations {
		if l.ID == id {
			return l
		}
	}
	return nil
}

// UpdateLocation edits a location's name/offsite/notes in place. Because offsite
// math reads through the Location, flipping Offsite here re-homes every volume in
// it at once — exactly the point of first-class locations.
func (s *Store) UpdateLocation(id int, name string, offsite bool, notes string) *Location {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.c.Locations {
		if l.ID == id {
			l.Name, l.Offsite, l.Notes = strings.TrimSpace(name), offsite, strings.TrimSpace(notes)
			_ = s.save()
			return l
		}
	}
	return nil
}

// SetVolumeLocation reassigns a volume to a location (0 = clear). It also mirrors
// the location's offsite/label back onto the legacy Volume fields so any code (or
// export) still reading them stays consistent.
func (s *Store) SetVolumeLocation(volumeID, locationID int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var vol *Volume
	for _, v := range s.c.Volumes {
		if v.ID == volumeID {
			vol = v
			break
		}
	}
	if vol == nil {
		return fmt.Errorf("volume %d not found", volumeID)
	}
	if locationID == 0 {
		vol.LocationID = 0
		return s.save()
	}
	var loc *Location
	for _, l := range s.c.Locations {
		if l.ID == locationID {
			loc = l
			break
		}
	}
	if loc == nil {
		return fmt.Errorf("location %d not found", locationID)
	}
	vol.LocationID = loc.ID
	vol.Offsite, vol.Location = loc.Offsite, loc.Name // keep legacy fields in sync
	return s.save()
}

// SetVolumeKind sets what kind of media a registered volume is (HDD, SSD, FLASH,
// TAPE, OPTICAL, OTHER). It is the only way to settle a drive whose kind was
// not known when it was found. It changes no catalog format: the kind is already
// a field of the volume.
func (s *Store) SetVolumeKind(volumeID int, kind string) (Volume, error) {
	k, ok := validVolumeKind(kind)
	if !ok {
		return Volume{}, fmt.Errorf("%q is not a kind of volume: choose hard drive, SSD, flash drive, tape, disc or other", kind)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.c.Volumes {
		if v.ID == volumeID {
			if v.Label == "(unregistered)" {
				return Volume{}, fmt.Errorf("the (unregistered) volume stands for media Obelisk could not place; its kind cannot be set")
			}
			old := v.Kind
			v.Kind = k
			if err := s.save(); err != nil {
				v.Kind = old // the change was not kept, so it is not shown either
				return Volume{}, err
			}
			return *v, nil
		}
	}
	return Volume{}, fmt.Errorf("volume %d not found", volumeID)
}

// LocationStats returns per-location volume counts + total device bytes, for the
// Locations view. Volumes with no location are grouped under id 0 ("Unassigned").
func (s *Store) LocationStats() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	type agg struct {
		volumes int
		bytes   int64
	}
	byLoc := map[int]*agg{}
	for _, v := range s.c.Volumes {
		if v.Label == "(unregistered)" { // skip the synthetic bucket for pre-volumes media
			continue
		}
		a := byLoc[v.LocationID]
		if a == nil {
			a = &agg{}
			byLoc[v.LocationID] = a
		}
		a.volumes++
		a.bytes += v.DeviceSize
	}
	out := []map[string]any{}
	for _, l := range s.c.Locations {
		a := byLoc[l.ID]
		if a == nil {
			a = &agg{}
		}
		out = append(out, map[string]any{"id": l.ID, "name": l.Name, "offsite": l.Offsite,
			"notes": l.Notes, "volumes": a.volumes, "bytes": a.bytes})
	}
	if a := byLoc[0]; a != nil && a.volumes > 0 {
		out = append(out, map[string]any{"id": 0, "name": "Unassigned", "offsite": false,
			"notes": "volumes not yet placed in a location", "volumes": a.volumes, "bytes": a.bytes})
	}
	return out
}

// AppendSmartSnapshot records a drive-health reading in the volume's history
// (newest last), capped to the most recent 50 so trends stay visible across dock
// sessions without unbounded growth. Persists.
func (s *Store) AppendSmartSnapshot(v *Volume, snap SmartSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v.SmartHistory = append(v.SmartHistory, snap)
	if len(v.SmartHistory) > 50 {
		v.SmartHistory = v.SmartHistory[len(v.SmartHistory)-50:]
	}
	_ = s.save()
}

// ---- events ------------------------------------------------------------

// AddEvent creates an event (stamping ID + CreatedAt) and persists.
func (s *Store) AddEvent(e *Event) *Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.ID = s.next("event")
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	s.c.Events = append(s.c.Events, e)
	_ = s.save()
	return e
}

// Events returns events scoped to a collection (0 = all), newest-created first.
func (s *Store) Events(collectionID int) []*Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*Event{}
	for _, e := range s.c.Events {
		if collectionID == 0 || e.CollectionID == collectionID {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// Event returns one event by ID (live record), or nil.
func (s *Store) Event(id int) *Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.c.Events {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// UpdateEvent persists in-place edits to an event record.
func (s *Store) UpdateEvent(e *Event) { s.mu.Lock(); defer s.mu.Unlock(); _ = s.save() }

func (s *Store) DeleteEvent(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.heldLocked(); err != nil {
		return err
	}
	events := s.c.Events
	rest := []*Event{} // a new slice: a failure puts the old one back
	for _, e := range events {
		if e.ID != id {
			rest = append(rest, e)
		}
	}
	if s.be != nil {
		return s.deleteEventDBLocked(id, rest)
	}
	s.c.Events = rest
	var cleared []*File
	for _, f := range s.c.Files {
		if f.EventID == id {
			f.EventID = 0
			cleared = append(cleared, f)
		}
	}
	err := s.save()
	if err != nil {
		s.c.Events = events
		for _, f := range cleared {
			f.EventID = id
		}
	}
	return err
}

// deleteEventDBLocked is DeleteEvent on the catalog database; rest is the events
// that stay. Changes already waiting are saved first, so the deletion has a
// transaction of its own, and a failure undoes the deletion and nothing else.
// It commits at once, also in a batch: a put-off commit that failed would undo the
// clearing on disk and still remove the event later. Caller holds s.mu.
func (s *Store) deleteEventDBLocked(id int, rest []*Event) error {
	if err := s.writeCatalog(); err != nil {
		return err
	}
	s.changedLocked()
	if err := s.be.fileClearEvent(id); err != nil {
		return err
	}
	events := s.c.Events
	s.c.Events = rest
	// A record the database refuses fails the whole commit. s.be.commit, not
	// commitDBLocked: this caller is told of the failure, so nothing was lost unseen.
	_, err := s.be.commit(&s.c, func(unitErr error) ([]storedJob, map[string]string, error) {
		return nil, nil, unitErr
	})
	if err != nil {
		s.c.Events = events
		if lost := (*catalogChangesLost)(nil); errors.As(err, &lost) {
			err = lost.err
		}
		return fmt.Errorf("the event was not deleted, and its files are still in it: %w", err)
	}
	s.lastSave, s.dirty = time.Now(), false
	return nil
}

// AssignFilesToEvent sets the EventID on the given files (0 to unassign). Returns
// how many rows changed. One lock; persists once.
func (s *Store) AssignFilesToEvent(fileIDs []int, eventID int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.heldLocked(); err != nil {
		return 0, err
	}
	n := 0
	if s.be != nil {
		var err error
		if n, err = s.be.fileSetEvent(fileIDs, eventID); err != nil {
			return n, err
		}
		s.dirty = s.dirty || n > 0
	} else {
		want := idSet(fileIDs)
		for _, f := range s.c.Files {
			if want[f.ID] && f.EventID != eventID {
				f.EventID = eventID
				n++
			}
		}
	}
	if n > 0 {
		return n, s.save()
	}
	return n, nil
}

// ---- templates ---------------------------------------------------------

// AddTemplate creates a routing template and persists.
func (s *Store) AddTemplate(t *Template) *Template {
	s.mu.Lock()
	defer s.mu.Unlock()
	t.ID = s.next("template")
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	s.c.Templates = append(s.c.Templates, t)
	_ = s.save()
	return t
}

// Templates returns all routing templates (built-in first, then by ID).
func (s *Store) Templates() []*Template {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Template, len(s.c.Templates))
	copy(out, s.c.Templates)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].BuiltIn != out[j].BuiltIn {
			return out[i].BuiltIn
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Template returns one template by ID (live record), or nil.
func (s *Store) Template(id int) *Template {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.c.Templates {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// UpdateTemplate persists in-place edits to a template.
func (s *Store) UpdateTemplate(t *Template) { s.mu.Lock(); defer s.mu.Unlock(); _ = s.save() }

// DeleteTemplate removes a template (built-ins included; a fresh open re-seeds the
// built-in only when NO templates exist).
func (s *Store) DeleteTemplate(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.c.Templates[:0]
	for _, t := range s.c.Templates {
		if t.ID != id {
			out = append(out, t)
		}
	}
	s.c.Templates = out
	_ = s.save()
}

// ---- backup sessions (incremental history) -----------------------------

// AddBackupSession appends an incremental-run record (newest last) and persists.
func (s *Store) AddBackupSession(b *BackupSession) *BackupSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	b.ID = s.next("backup")
	if b.At.IsZero() {
		b.At = time.Now().UTC()
	}
	s.c.BackupSessions = append(s.c.BackupSessions, b)
	_ = s.save()
	return b
}

// UpdateBackupSession saves a changed run record.
func (s *Store) UpdateBackupSession(b *BackupSession) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.c.BackupSessions {
		if x.ID == b.ID {
			c := *b
			s.c.BackupSessions[i] = &c
			return s.save()
		}
	}
	return fmt.Errorf("run record %d not found", b.ID)
}

// KeptVersionRuns returns the records of mirror runs that kept earlier versions
// (Base "kept") for a collection (0 = all), newest first.
func (s *Store) KeptVersionRuns(collectionID int) []*BackupSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*BackupSession
	for i := len(s.c.BackupSessions) - 1; i >= 0; i-- {
		b := s.c.BackupSessions[i]
		if b.Base == "kept" && (collectionID == 0 || b.CollectionID == collectionID) {
			c := *b
			out = append(out, &c)
		}
	}
	return out
}

// BackupSessions returns the run history for a collection (0 = all), newest
// first. Records of kept earlier versions are not runs (KeptVersionRuns).
func (s *Store) BackupSessions(collectionID int) []*BackupSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*BackupSession
	for _, b := range s.c.BackupSessions {
		if b.Base != "kept" && (collectionID == 0 || b.CollectionID == collectionID) {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// starterTemplates is the built-in template SET installed on a fresh catalog — one
// per creative discipline, so every user has a discipline-shaped starting point to
// clone and edit (photography is now one profile among peers, not the assumption).
// All route over the SAME discipline-neutral role taxonomy and Event model, using
// the aliased grouping tokens ({event}/{collection}/{session}/{project}).
// CreatedAt is deliberately left zero: built-ins are canonical, not operator-
// authored, so serialization stays deterministic across catalogs.
func starterTemplates() []*Template {
	return []*Template{
		{
			Name: "Photographer", BuiltIn: true, GroupNoun: "Event",
			EventTypes: append([]string(nil), photographerVocabulary...),
			Routes: map[string]string{
				RoleOriginals:    "photos/{year}/{event_type}/{event}/",
				RoleSidecars:     "photos/{year}/{event_type}/{event}/",
				RoleProject:      "photos/{year}/{event_type}/{event}/",
				RoleDeliverables: "Finalized Images/{year}/{event_type}/{event}/",
			},
		},
		{
			Name: "Musician", BuiltIn: true, GroupNoun: "Project",
			EventTypes: append([]string(nil), musicianVocabulary...),
			Routes: map[string]string{
				RoleOriginals:    "music/{year}/{project}/stems/",
				RoleDeliverables: "music/{year}/{project}/masters/",
				RoleSidecars:     "music/{year}/{project}/",
				RoleProject:      "music/{year}/{project}/project/",
			},
		},
		{
			Name: "Filmmaker", BuiltIn: true, GroupNoun: "Project",
			EventTypes: append([]string(nil), filmmakerVocabulary...),
			Routes: map[string]string{
				RoleOriginals:    "footage/{year}/{project}/",
				RoleProject:      "projects/{year}/{project}/",
				RoleDeliverables: "deliverables/{year}/{project}/",
				RoleSidecars:     "footage/{year}/{project}/",
			},
		},
		{
			Name: "General", BuiltIn: true, GroupNoun: "Collection",
			EventTypes: append([]string(nil), generalVocabulary...),
			Routes: map[string]string{
				RoleOriginals:    "{year}/{category}/{collection}/",
				RoleDeliverables: "{year}/{category}/{collection}/",
				RoleSidecars:     "{year}/{category}/{collection}/",
				RoleProject:      "{year}/{category}/{collection}/",
			},
		},
	}
}

// seedBuiltinTemplateLocked installs the starter template SET on a catalog that has
// none. Caller holds s.mu (OpenStore is single-threaded at call time).
func (s *Store) seedBuiltinTemplateLocked() {
	if len(s.c.Templates) > 0 {
		return
	}
	for _, t := range starterTemplates() {
		t.ID = s.next("template")
		s.c.Templates = append(s.c.Templates, t)
	}
}

// ---- tape diagnostics --------------------------------------------------

// AddTapeCheck records a tape-drive diagnostic snapshot (newest last), capped to
// the most recent 50. Persists.
func (s *Store) AddTapeCheck(t TapeHealth) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.c.TapeChecks = append(s.c.TapeChecks, t)
	if len(s.c.TapeChecks) > 50 {
		s.c.TapeChecks = s.c.TapeChecks[len(s.c.TapeChecks)-50:]
	}
	_ = s.save()
}

// LastTapeCheck returns the most recent tape-drive snapshot, or nil if none.
func (s *Store) LastTapeCheck() *TapeHealth {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.c.TapeChecks) == 0 {
		return nil
	}
	t := s.c.TapeChecks[len(s.c.TapeChecks)-1]
	return &t
}

// TapeChecks returns a copy of the snapshot history (newest last).
func (s *Store) TapeChecks() []TapeHealth {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]TapeHealth{}, s.c.TapeChecks...)
}

// ---- dock sessions -----------------------------------------------------

func (s *Store) AddDockSession(ds *DockSession) *DockSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	ds.ID = s.next("dock")
	now := time.Now().UTC()
	ds.StartedAt, ds.UpdatedAt = now, now
	if ds.Status == "" {
		ds.Status = "ACTIVE"
	}
	s.c.DockSessions = append(s.c.DockSessions, ds)
	_ = s.save()
	return ds
}

func (s *Store) DockSession(id int) *DockSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ds := range s.c.DockSessions {
		if ds.ID == id {
			return ds
		}
	}
	return nil
}

// ActiveDockSession returns the most recent ACTIVE session (the one a reopened
// app resumes), or nil when none is open.
func (s *Store) ActiveDockSession() *DockSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out *DockSession
	for _, ds := range s.c.DockSessions {
		if ds.Status == "ACTIVE" && (out == nil || ds.ID > out.ID) {
			out = ds
		}
	}
	return out
}

func (s *Store) DockSessions() []*DockSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*DockSession{}, s.c.DockSessions...)
}

func (s *Store) UpdateDockSession(ds *DockSession) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ds.UpdatedAt = time.Now().UTC()
	_ = s.save()
}

// RecordDockDrive appends (or, when the same volume is re-processed, replaces)
// a drive's result in the session and persists. Matching by volume keeps a
// re-verify from duplicating the row for a drive already in the session.
func (s *Store) RecordDockDrive(ds *DockSession, d DockDrive) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	d.FinishedAt = &now
	for i := range ds.Drives {
		if ds.Drives[i].VolumeID == d.VolumeID {
			ds.Drives[i] = d
			ds.UpdatedAt = now
			_ = s.save()
			return
		}
	}
	ds.Drives = append(ds.Drives, d)
	ds.UpdatedAt = now
	_ = s.save()
}

// barcodeSeq matches a "<PREFIX>-<digits>" barcode (dash optional) so the next
// number in a scheme is max(existing)+1 — no stored counter to drift out of sync.
var barcodeSeq = regexp.MustCompile(`^(.*?)-?(\d+)$`)

// NextBarcode returns the next unused barcode for prefix, formatted
// "<prefix>-NNNN" (4-digit, zero-padded, growing past 9999). It scans existing
// volume barcodes sharing that prefix, takes the highest trailing number, and
// adds one — so NSP-0001, NSP-0002, … stay gap-free and never collide.
func (s *Store) NextBarcode(prefix string) string {
	prefix = strings.TrimRight(strings.TrimSpace(prefix), "-")
	if prefix == "" {
		prefix = "NSP"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	max := 0
	for _, v := range s.c.Volumes {
		m := barcodeSeq.FindStringSubmatch(strings.TrimSpace(v.Barcode))
		if m == nil || !strings.EqualFold(strings.TrimRight(m[1], "-"), prefix) {
			continue
		}
		if n, err := strconv.Atoi(m[2]); err == nil && n > max {
			max = n
		}
	}
	return fmt.Sprintf("%s-%04d", prefix, max+1)
}

// RecordCopy records a write of chunk c's current build to path on the given
// volume and persists. verifiedOK reflects the read-back that just happened.
//   - A failed read-back published nothing, so a copy already at that path is
//     left exactly as it was.
//   - A current copy of the same bytes on the volume is refreshed.
//   - A current copy at that path holding other bytes has just been overwritten:
//     it is kept as history and a new copy is added.
//   - A copy elsewhere on the volume holding other bytes is untouched.
//
// A superseded copy is always left untouched as history.
func (s *Store) RecordCopy(c *Chunk, volumeID int, path string, verifiedOK bool) {
	s.RecordCopyMark(c, volumeID, path, verifiedOK, nil)
}

// RecordCopyMark is RecordCopy that also sets "drive not confirmed" on the copy it records,
// in the same save; nil leaves the mark as it is.
func (s *Store) RecordCopyMark(c *Chunk, volumeID int, path string, verifiedOK bool, unconfirmed *bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	ok := verifiedOK
	same := -1
	for i := range c.Copies {
		cp := &c.Copies[i]
		if cp.VolumeID != volumeID || cp.Superseded {
			continue
		}
		atPath := normPath(cp.Path) == normPath(path)
		if !verifiedOK {
			if atPath {
				_ = s.save()
				return
			}
			continue
		}
		if c.valuesOf(cp).PayloadHash == c.EncHash {
			if same < 0 || atPath {
				same = i
			}
		} else if atPath {
			c.stampIfBare(cp)
			cp.Superseded = true
		}
	}
	if same >= 0 {
		cp := &c.Copies[same]
		cp.Path, cp.LastVerifiedAt, cp.VerifyOK, cp.Repairable = path, &now, &ok, false
		if unconfirmed != nil {
			cp.DriveUnconfirmed = *unconfirmed
		}
		c.stampCopy(cp)
		_ = s.save()
		return
	}
	fresh := Copy{VolumeID: volumeID, Path: path, WrittenAt: &now, LastVerifiedAt: &now, VerifyOK: &ok}
	if unconfirmed != nil {
		fresh.DriveUnconfirmed = *unconfirmed
	}
	c.stampCopy(&fresh)
	c.Copies = append(c.Copies, fresh)
	_ = s.save()
}

// CopyAt says which copy a check read: the folder it read (Path; empty means
// any folder, for a check addressed to one volume), the volume when the caller
// knows it (0 when not), and the serial and partition ID of the drive actually
// read when they could be found ("" when not).
type CopyAt struct {
	overlapped func(cp *Copy, ok bool) bool // burn_disc.go; asked under the store's lock
	Path       string
	VolumeID   int
	Serial     string
	Partition  string
	// Hash is the payload hash the check read, when it read one. It tells apart two
	// builds that both fit a remounted drive.
	Hash string
	// Note is the hash of the RESTORE.txt beside what was read. It names the build
	// when the payload is too damaged to.
	Note string
	// CopyID and IDState are what the copy ID file in the folder read holds ("ok",
	// idMissing or idUnreadable); a package check sets them. RecordedHolds says the
	// recorded folder of the copy with that ID, somewhere else, holds the ID too.
	CopyID  string
	IDState string
	// IDErr is the error that stopped the copy ID file being read, when it exists and could
	// not be read: the copy is then not identified by a check, and not marked either.
	IDErr         error
	RecordedHolds bool
	// RecordedSerial and RecordedPartition are of the drive at that recorded folder.
	RecordedSerial, RecordedPartition string
	// RepairLost says the payload read was right and its repair files were missing or
	// damaged.
	RepairLost bool
	// Unproven is why a payload that matches the catalog still earns no credit: an
	// adopted one that nothing recorded when it was made can prove.
	Unproven string
	// SystemDisk says the drive read is the system disk or a source disk. LearnVolume is
	// the volume with no drive identity whose every current copy was found, by copy ID,
	// on the drive read: the check may record that drive on it (checkFacts).
	SystemDisk  bool
	LearnVolume int
}

// CreditCopyCheck records a check's result on the copy it read, and only that
// copy: a current copy recorded at exactly that folder (by normPath), on that
// volume when one is given, and not on a drive whose recorded serial or
// partition differs from the one read. When copies on more than one volume still fit, the check
// cannot say which drive it read, and none is credited. Level B also sets the
// copy's verified state, and a failed check at any level clears it. It returns
// how many copies were credited.
func (s *Store) CreditCopyCheck(c *Chunk, at CopyAt, ok bool, level string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	fit, moved, unsure := s.copiesReadLocked(c, at)
	if len(fit) == 0 {
		// A failed check of one of several builds, with nothing to say which: none
		// keeps a credit it may not deserve, and none is called failed.
		if !ok && len(unsure) > 0 {
			clearCopyCredit(c, unsure)
			_ = s.save()
		}
		return 0
	}
	if moved {
		c.Copies[fit[0]].Path = at.Path
	}
	now := time.Now().UTC()
	for _, i := range fit {
		v, lvl := ok, level
		s.judgeCheckedCopyLocked(&c.Copies[i], at, ok && level == "B")
		c.Copies[i].LastCheckAt, c.Copies[i].LastCheckLevel, c.Copies[i].LastCheckOK = &now, lvl, &v
		switch {
		case level == "B":
			c.Copies[i].LastVerifiedAt, c.Copies[i].VerifyOK = &now, &v
			if ok {
				c.Copies[i].Repairable = false
			}
		case !ok:
			// A copy found damaged loses its credit at once, whatever level of
			// check found it. Only a full check can give the credit back.
			c.Copies[i].VerifyOK = &v
		}
	}
	_ = s.save()
	return len(fit)
}

// copiesReadLocked finds the copies a check at at read (see CreditCopyCheck). It
// returns nothing when no copy fits or copies on more than one volume do. moved
// says the one copy found is on a drive now mounted somewhere else. unsure is the
// copies of several builds that fit when nothing says which one was read.
func (s *Store) copiesReadLocked(c *Chunk, at CopyAt) (fit []int, moved bool, unsure []int) {
	serialOf, partOf := map[int]string{}, map[int]string{}
	for _, v := range s.c.Volumes {
		serialOf[v.ID], partOf[v.ID] = v.Serial, v.PartitionID
	}
	// Credits never cross drives: a copy on a volume whose drive differs from the one
	// read (compareIdentity) is never credited.
	vols := map[int]bool{}
	for i := range c.Copies {
		cp := c.Copies[i]
		if cp.Superseded {
			continue
		}
		if at.Path != "" && normPath(cp.Path) != normPath(at.Path) {
			continue
		}
		if at.VolumeID > 0 && cp.VolumeID != at.VolumeID {
			continue
		}
		if d, _ := compareIdentity(serialOf[cp.VolumeID], partOf[cp.VolumeID], at.Serial, at.Partition); d == driveDiffers {
			continue
		}
		fit = append(fit, i)
		vols[cp.VolumeID] = true
	}
	// A drive now mounted somewhere else: no copy is recorded at the folder read,
	// but the partition read is known by its disk serial and partition ID to be
	// exactly one volume with a current copy. That copy is credited, and its path
	// updated to where it was read. The serial alone is not enough: every
	// partition of a disk shares it. Only a package copy read in a folder of the
	// package's own name.
	if len(fit) == 0 && at.Path != "" && at.Serial != "" && at.Partition != "" && !c.Mirror && filepath.Base(at.Path) == c.Name {
		for i := range c.Copies {
			cp := c.Copies[i]
			if cp.Superseded || (at.VolumeID > 0 && cp.VolumeID != at.VolumeID) {
				continue
			}
			vs := serialOf[cp.VolumeID]
			if same, known := partitionCompare(partOf[cp.VolumeID], at.Partition); vs != "" && strings.EqualFold(vs, at.Serial) && known && same {
				fit = append(fit, i)
				vols[cp.VolumeID] = true
			}
		}
		moved = true
	}
	if len(fit) == 0 || len(vols) > 1 {
		return nil, false, nil
	}
	// Several builds can fit one remounted drive. The check belongs to the one whose
	// bytes it read, or failing that the one its RESTORE.txt names.
	if len(fit) > 1 {
		builds := map[string]bool{}
		for _, i := range fit {
			builds[c.valuesOf(&c.Copies[i]).PayloadHash] = true
		}
		if len(builds) > 1 {
			var same []int
			for _, i := range fit {
				if at.Hash != "" && c.valuesOf(&c.Copies[i]).PayloadHash == at.Hash {
					same = append(same, i)
				}
			}
			if len(same) == 0 && at.Note != "" {
				for _, i := range fit {
					if c.valuesOf(&c.Copies[i]).Sidecars["RESTORE.txt"] == at.Note {
						same = append(same, i)
					}
				}
			}
			if len(same) == 0 {
				return nil, false, fit
			}
			fit = same
		}
	}
	return fit, moved && len(fit) == 1, nil
}

// SupersedeCopy marks the current (non-superseded) copy of c on volumeID as
// superseded — retained in history — and returns its destination folder so a
// re-write can target the same medium. Returns "" if there is no current copy.
func (s *Store) SupersedeCopy(c *Chunk, volumeID int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range c.Copies {
		if c.Copies[i].VolumeID == volumeID && !c.Copies[i].Superseded {
			c.Copies[i].Superseded = true
			p := c.Copies[i].Path
			_ = s.save()
			return p
		}
	}
	return ""
}

// VerifiedCopyCount returns how many separate places hold a current copy that last
// verified OK. Protection means surviving the loss of a drive, so two copies on
// one volume count once; a spanned set counts once however many tapes it spans,
// and a set counts only if it shares no volume with one already counted. The
// result does not depend on the order of the copies, and when in doubt it counts
// fewer. Superseded copies — history of failed-then-rewritten media — are
// excluded. Use CurrentCopyCount for "how many copies are listed".
func (c *Chunk) VerifiedCopyCount() int {
	var in []placeSet
	for _, cp := range c.Copies {
		if !cp.Superseded && cp.VerifyOK != nil && *cp.VerifyOK && cp.Unidentified == "" {
			in = append(in, copyPlace(cp))
		}
	}
	return len(disjointPlaces(in))
}

// placeSet is the volumes one copy sits on: its own for a plain copy, its tapes'
// for a spanned set. Vols is sorted and has no repeats.
type placeSet struct {
	Key  string
	Vols []int
}

func newPlaceSet(vols []int, spanned bool) placeSet {
	seen := map[int]bool{}
	var u []int
	for _, v := range vols {
		if !seen[v] {
			seen[v] = true
			u = append(u, v)
		}
	}
	sort.Ints(u)
	parts := make([]string, len(u))
	for i, v := range u {
		parts[i] = strconv.Itoa(v)
	}
	if !spanned {
		return placeSet{Key: "v" + strings.Join(parts, "-"), Vols: u}
	}
	return placeSet{Key: "span:" + strings.Join(parts, "-"), Vols: u}
}

func copyPlace(cp Copy) placeSet {
	if len(cp.Segments) == 0 {
		return newPlaceSet([]int{cp.VolumeID}, false)
	}
	ids := make([]int, 0, len(cp.Segments))
	for _, sg := range cp.Segments {
		ids = append(ids, sg.VolumeID)
	}
	return newPlaceSet(ids, true)
}

// disjointPlaces keeps the sets that share no volume with one already kept,
// smallest first and by key within a size, so the answer is the same in whatever
// order the copies come. The same rule runs in the page (copyPlace in
// ui/index.html) and in the protection status (chunkPhysCopies).
func disjointPlaces(in []placeSet) []placeSet {
	sorted := append([]placeSet(nil), in...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if len(sorted[i].Vols) != len(sorted[j].Vols) {
			return len(sorted[i].Vols) < len(sorted[j].Vols)
		}
		return sorted[i].Key < sorted[j].Key
	})
	used := map[int]bool{}
	var out []placeSet
next:
	for _, p := range sorted {
		for _, v := range p.Vols {
			if used[v] {
				continue next
			}
		}
		for _, v := range p.Vols {
			used[v] = true
		}
		out = append(out, p)
	}
	return out
}

// CurrentCopyCount returns how many non-superseded copies exist (verified or
// not) — the number of live physical instances the catalog tracks.
func (c *Chunk) CurrentCopyCount() int {
	n := 0
	for _, cp := range c.Copies {
		if !cp.Superseded {
			n++
		}
	}
	return n
}

// ---- protection profiles + assignments ---------------------------------

func (s *Store) Profiles() []*Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]*Profile{}, s.c.Profiles...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Builtin != out[j].Builtin {
			return out[i].Builtin // built-ins first
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (s *Store) Profile(id string) *Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profileLocked(id)
}

func (s *Store) profileLocked(id string) *Profile {
	for _, p := range s.c.Profiles {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// AddProfile persists a new custom profile. builtin is always forced false; the
// id is slugified from the name (uniqued with a numeric suffix) unless provided.
func (s *Store) AddProfile(p Profile) *Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.Builtin = false
	if strings.TrimSpace(p.ID) == "" {
		p.ID = s.uniqueProfileIDLocked(slugify(p.Name))
	} else if s.profileLocked(p.ID) != nil {
		p.ID = s.uniqueProfileIDLocked(p.ID)
	}
	np := p
	s.c.Profiles = append(s.c.Profiles, &np)
	_ = s.save()
	return &np
}

func (s *Store) uniqueProfileIDLocked(base string) string {
	if base == "" {
		base = "profile"
	}
	id := base
	for n := 2; s.profileLocked(id) != nil; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

// UpdateProfile replaces a custom profile's editable fields. Built-in profiles
// are immutable and refused.
func (s *Store) UpdateProfile(p Profile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.profileLocked(p.ID)
	if cur == nil {
		return fmt.Errorf("profile %q not found", p.ID)
	}
	if cur.Builtin {
		return fmt.Errorf("%q is a built-in profile and cannot be edited — duplicate it to make a custom copy", cur.Name)
	}
	cur.Name = p.Name
	cur.Description = p.Description
	cur.RequiredCopies = p.RequiredCopies
	cur.RequiredDistinctMediaKinds = p.RequiredDistinctMediaKinds
	cur.RequiredOffsiteCopies = p.RequiredOffsiteCopies
	cur.MediaKindsAllowed = p.MediaKindsAllowed
	cur.VerifyDueMonths = p.VerifyDueMonths
	return s.save()
}

// DeleteProfile removes a custom profile. Built-in profiles are refused, and a
// profile still assigned to any archive/folder is refused with the list of what
// uses it so the operator can reassign first.
func (s *Store) DeleteProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.profileLocked(id)
	if cur == nil {
		return fmt.Errorf("profile not found")
	}
	if cur.Builtin {
		return fmt.Errorf("%q is a built-in profile and cannot be deleted", cur.Name)
	}
	if users := s.profileUsersLocked(id); len(users) > 0 {
		return fmt.Errorf("%q is still assigned to %d place(s): %s — reassign them first", cur.Name, len(users), strings.Join(users, "; "))
	}
	out := s.c.Profiles[:0]
	for _, p := range s.c.Profiles {
		if p.ID != id {
			out = append(out, p)
		}
	}
	s.c.Profiles = out
	return s.save()
}

// profileUsersLocked returns human-readable descriptions of every assignment
// that references profile id ("Photography" / "Photography › To-Delete-2020").
func (s *Store) profileUsersLocked(id string) []string {
	name := map[int]string{}
	for _, c := range s.c.Collections {
		name[c.ID] = c.Name
	}
	var out []string
	for _, a := range s.c.Assignments {
		if a.ProfileID != id {
			continue
		}
		desc := name[a.CollectionID]
		if desc == "" {
			desc = fmt.Sprintf("archive#%d", a.CollectionID)
		}
		if a.Path != "" {
			desc += " › " + a.Path
		}
		out = append(out, desc)
	}
	return out
}

func (s *Store) Assignments() []*Assignment {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*Assignment{}, s.c.Assignments...)
}

func (s *Store) AssignmentsOf(collectionID int) []*Assignment {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Assignment
	for _, a := range s.c.Assignments {
		if a.CollectionID == collectionID {
			out = append(out, a)
		}
	}
	return out
}

// SetAssignment upserts the profile for (collection, path); an empty profileID
// removes the assignment (so the node falls back to inheriting an ancestor's).
// path "" is the archive-level assignment. Comparison is path-normalised so a
// re-typed drive letter/case does not create a duplicate node assignment.
func (s *Store) SetAssignment(collectionID int, path, profileID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if profileID != "" && s.profileLocked(profileID) == nil {
		return fmt.Errorf("profile %q not found", profileID)
	}
	np := normPath(path)
	for i, a := range s.c.Assignments {
		if a.CollectionID == collectionID && normPath(a.Path) == np {
			if profileID == "" {
				s.c.Assignments = append(s.c.Assignments[:i], s.c.Assignments[i+1:]...)
			} else {
				s.c.Assignments[i].ProfileID = profileID
			}
			return s.save()
		}
	}
	if profileID != "" {
		s.c.Assignments = append(s.c.Assignments, &Assignment{CollectionID: collectionID, Path: path, ProfileID: profileID})
	}
	return s.save()
}

// resolveProfileLocked returns the nearest-ancestor-wins profile for a logical
// path in a collection: the assignment whose path is the longest ancestor of
// fullPath (an empty path is the archive-level root, ancestor of everything),
// ultimately the archive's assignment. Returns nil when nothing resolves
// (UNASSIGNED). Caller holds s.mu.
func (s *Store) resolveProfileLocked(collectionID int, fullPath string) *Profile {
	bestLen := -1
	var best *Assignment
	for _, a := range s.c.Assignments {
		if a.CollectionID != collectionID {
			continue
		}
		if !pathIsAncestor(a.Path, fullPath) {
			continue
		}
		if l := len(normPath(a.Path)); l > bestLen {
			bestLen, best = l, a
		}
	}
	if best == nil {
		return nil
	}
	return s.profileLocked(best.ProfileID)
}

// ---- keys (metadata only) ----------------------------------------------

func (s *Store) AddKeyMeta(k KeyMeta) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.c.Keys = append(s.c.Keys, &k)
	_ = s.save()
}
func (s *Store) KeyMetas() []*KeyMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*KeyMeta{}, s.c.Keys...)
}

// ---- jobs (persisted to a jobs.json sidecar; in-progress ones are picked up as
// INTERRUPTED on the next open — see loadJobs) --------------------------------

// saveJobs persists the job board to the sidecar (atomic temp-swap, same shape as
// writeCatalog). Called ONLY on meaningful transitions — create, artifact change,
// and terminal status — never on progress/telemetry ticks (those fire many times a
// second and stay in-memory; they carry nothing worth surviving a restart). Caller
// holds s.jobs.mu.
//
// OB-002: this RETURNS its error and actually checks every step. It previously
// swallowed all three failure modes — a marshal error returned silently, a failed
// temp write skipped the rename without a word, and the rename's own error was
// discarded — so "the job is COMPLETED" could be a purely in-memory claim while
// jobs.json still said RUNNING. It now also fsyncs the bytes before the rename, the
// same durability writeCatalog already had: a rename publishes a directory entry,
// not the data blocks behind it.
//
// A failed publication leaves the PREVIOUS good jobs.json untouched: the file is
// only ever replaced by a completed, synced temp file.
//
// It is also where an earlier recording failure is FORGIVEN. This write serialises
// every row, so a write that succeeds records the current terminal snapshot of every
// job on the board — including one whose own terminal write failed earlier. That row
// is therefore recorded now, and must stop saying otherwise. See writeJobsRows for
// why the flags are cleared before the bytes are produced rather than after.
func (s *Store) saveJobs() error {
	if s.isHeld.Load() && !s.holderWriting.Load() {
		return errCatalogHeld
	}
	if s.jobs.loadErr != nil {
		return fmt.Errorf("job board unavailable after refused load: %w", s.jobs.loadErr)
	}
	if s.jobsInDB() {
		_, err := s.commitJobsLocked(nil)
		return err
	}
	if s.jobs.path == "" {
		return nil
	}
	// Test-only fault-injection seam (nil in production), consulted before any work
	// so a test can prove the error reaches the caller rather than being dropped.
	// Checked first, before any flag is touched: a seam failure must leave the board
	// exactly as it found it.
	if s.failSaveJobs != nil {
		if err := s.failSaveJobs(); err != nil {
			return err
		}
	}
	// Clear the not-recorded qualification on every flagged row BEFORE marshalling,
	// and put it back if the write fails.
	//
	// Clearing first is what keeps the serialised bytes and the published in-memory
	// state in agreement: if the write lands, the file says "recorded" and so does
	// memory; if it does not, both say "not recorded". Clearing AFTER a successful
	// write would leave `unrecorded: true` in the very file that proves otherwise,
	// and a restart would read that stale claim back.
	//
	// This is not optimistic publication. The caller holds s.jobs.mu for the whole
	// window, and every reader (Job, Jobs) takes the same mutex, so the cleared-but-
	// unwritten state is not observable outside this function: a reader either blocks
	// or sees the state from before the attempt. PersistError is deliberately NOT
	// cleared — that is history, and it is written out with the row.
	var forgiven []*Job
	for _, j := range s.jobs.rows {
		if j.Unrecorded {
			j.Unrecorded = false
			forgiven = append(forgiven, j)
		}
	}
	if err := s.writeJobsRows(); err != nil {
		for _, j := range forgiven {
			j.Unrecorded = true
		}
		return err
	}
	return nil
}

// writeJobsRows is saveJobs' actual file publication: marshal, write to a temp file,
// fsync, rename. Split out so saveJobs' recording-state bookkeeping wraps exactly the
// bytes it is responsible for. Caller holds s.jobs.mu.
//
// Every error it can return is PRE-publication: the only step that runs after the
// rename is the parent-directory sync, whose error is deliberately discarded. That is
// what makes NewJob's row/ID rollback safe — a returned error means nothing landed.
func (s *Store) writeJobsRows() error {
	b, err := json.MarshalIndent(struct {
		Next int    `json:"next"`
		Rows []*Job `json:"rows"`
	}{s.jobs.next, s.jobs.rows}, "", " ")
	if err != nil {
		return err
	}
	tmp, err := writeStage(s.jobs.path, b, privateFileMode)
	if err != nil {
		return err
	}
	if err := renameReplacing(tmp, s.jobs.path); err != nil {
		_ = removeStage(tmp)
		return err
	}
	// Best-effort, and a no-op on Windows: the bytes are already durable via Sync
	// above, this only makes the rename itself survive a power loss where supported.
	_ = syncDir(filepath.Dir(s.jobs.path))
	s.jobs.loaded = true
	return nil
}

// NewJob creates a job row and PERSISTS it before returning (OB-002). If the board
// cannot be written the row is rolled back — including the ID counter, so the failed
// attempt does not burn an ID — and the error is returned, because work must not be
// launched under an ID the system would then describe as recorded. runJob turns this
// into a truthful 503 and starts nothing.
func (s *Store) NewJob(kind, label string) (*Job, error) {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	if s.jobs.loadErr != nil {
		return nil, fmt.Errorf("job board unavailable after refused load: %w", s.jobs.loadErr)
	}
	if s.jobs.next == int(^uint(0)>>1) {
		return nil, fmt.Errorf("job identity counter exhausted; no work was started")
	}
	s.mu.Lock()
	herr := s.heldLocked()
	s.mu.Unlock()
	if herr != nil {
		return nil, fmt.Errorf("no work was started: %w", herr)
	}
	s.jobs.next++
	j := &Job{ID: s.jobs.next, Kind: kind, Label: label, Status: "RUNNING", CreatedAt: time.Now().UTC()}
	s.jobs.rows = append(s.jobs.rows, j)
	if err := s.saveJobs(); err != nil {
		s.jobs.rows = s.jobs.rows[:len(s.jobs.rows)-1]
		s.jobs.next--
		return nil, fmt.Errorf("the job board could not be written, so no work was started: %w", err)
	}
	return j, nil
}

// SetJob updates a job row, persisting only on a terminal transition. It returns
// that write's error (OB-002): a caller that publishes COMPLETED must know whether
// the completion was actually recorded. Progress-only calls stay in memory and
// return nil.
func (s *Store) SetJob(id int, progress float64, label, status string) error {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	var row *Job
	terminal := false
	for _, j := range s.jobs.rows {
		if j.ID == id {
			row = j
			if progress >= 0 {
				j.Progress = progress
			}
			if label != "" {
				j.Label = label
			}
			if status != "" {
				j.Status = status
				if status == "COMPLETED" || status == "FAILED" || status == "INTERRUPTED" {
					terminal = true
					now := time.Now().UTC()
					j.FinishedAt = &now
				}
			}
		}
	}
	// Persist only when a job reaches a terminal state — progress-only updates stay
	// in-memory (the sidecar carries outcomes, not live progress).
	if terminal {
		err := s.saveJobs()
		// Same rule as FinishJob: the qualification is published in the SAME lock hold
		// as the terminal status it qualifies, never by a later call.
		markJobUnrecordedLocked(row, err)
		return err
	}
	return nil
}

// markJobUnrecordedLocked records that a job's CURRENT terminal snapshot could not be
// written, in the same critical section that published that snapshot. Caller holds
// s.jobs.mu.
//
// This is the whole of Blocker 1's fix: the status and the qualification of the
// status become visible together or not at all. It used to be a separate exported
// call made after the lock was released, which left a window in which GET /api/jobs
// handed out a plain, unqualified COMPLETED for a job whose record on disk still said
// RUNNING — exactly the falsehood OB-002 exists to remove.
//
// It sets both halves of the contract: Unrecorded (current state) and PersistError
// (history). It does NOT touch the label — a mutated label cannot be un-mutated when
// a later write records the row, and appending to it twice would double the prefix.
// Deliberately does nothing when cause is nil, so the ordinary success path costs a
// nil check and clears nothing it should not.
//
// It never saves and never logs: the sidecar is the thing that just failed, and
// process logging and the catalog audit fallback belong outside this mutex (see
// App.noteUnrecordedJob).
func markJobUnrecordedLocked(j *Job, cause error) {
	if j == nil || cause == nil {
		return
	}
	j.Unrecorded = true
	j.PersistError = cause.Error()
}

// FinishJob publishes a job's terminal state together with the artifacts and result
// that describe it, in ONE checked sidecar write (OB-002).
//
// Ordering matters and is the reason this exists. runJob used to set COMPLETED
// first and then attach the artifacts and result in two further writes, so a reader
// could see a completed job whose outputs were not yet recorded, and the terminal
// write was not the last word about the job. Here the descriptive fields are filled
// in memory and the status is published with them in a single write, so the record
// that reaches jobs.json is complete or is not there at all.
//
// The error is still the caller's to handle — runJob logs it and attempts the audit
// fallback — but the row's own truthfulness no longer depends on the caller doing so:
// when the write fails, this marks the row not-recorded BEFORE releasing the mutex, so
// no reader can ever observe an unqualified COMPLETED for a job whose record did not
// land. Everything a reader needs — execution outcome, artifacts, result, current
// recording state, and any recording-failure qualification — is established inside
// this one critical section.
func (s *Store) FinishJob(id int, progress float64, label, status string, arts []Artifact, result map[string]any) error {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	var row *Job
	found := false
	for _, j := range s.jobs.rows {
		if j.ID != id {
			continue
		}
		found = true
		row = j
		if progress >= 0 {
			j.Progress = progress
		}
		if label != "" {
			j.Label = label
		}
		if len(arts) > 0 {
			j.Artifacts = arts
		}
		if result != nil {
			j.Result = result
		}
		j.RateMBps, j.ETASeconds, j.ETAScope = 0, 0, ""
		if status != "" {
			j.Status = status
			now := time.Now().UTC()
			j.FinishedAt = &now
		}
	}
	if !found {
		return nil
	}
	err := s.saveJobs()
	// Still inside the same s.jobs.mu hold that published the status above: the
	// terminal snapshot and its qualification become visible together.
	markJobUnrecordedLocked(row, err)
	return err
}

// There is deliberately no exported "note this job unrecorded" call. It existed, and
// it was the bug: setting the qualification from outside meant re-taking s.jobs.mu
// after FinishJob had already published and released, leaving a window in which
// GET /api/jobs served an unqualified COMPLETED. The qualification is now set by
// markJobUnrecordedLocked inside the write's own lock hold, and a late external call
// would be worse than useless — by then an ordinary save may legitimately have
// recorded the row, and re-flagging it would report a missing record that is present.
//
// It is also why nothing retries here. The sidecar is the thing that just failed;
// writing the failure into it would either fail again or loop. Recovery is ordinary,
// not scheduled: the next successful jobs write — a new job, another job finishing —
// serialises the whole board including this row, and saveJobs clears the flag as part
// of producing those bytes. Until that happens the durable record stays whatever was
// last written (RUNNING), which loadJobs reports as INTERRUPTED on the next start.

// AppendJobArtifact records one artifact on a running job and persists it, so a
// job's detail view fills in as the work produces outputs. The write error is
// returned; a running job's artifact list is progress, so callers may reasonably
// ignore it, but no caller is forced to.
func (s *Store) AppendJobArtifact(id int, a Artifact) error {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	for _, j := range s.jobs.rows {
		if j.ID == id {
			j.Artifacts = append(j.Artifacts, a)
			return s.saveJobs()
		}
	}
	return nil
}

// SetJobArtifacts replaces a job's artifact list (used when a job reports all its
// artifacts at once on completion) and persists.
func (s *Store) SetJobArtifacts(id int, arts []Artifact) error {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	for _, j := range s.jobs.rows {
		if j.ID == id {
			j.Artifacts = arts
			return s.saveJobs()
		}
	}
	return nil
}

// snapshot returns a job row a caller can keep and read after s.jobs.mu is released.
//
// It is a DEEP copy of the parts that are not plain values. A bare `cp := *j` shares
// the Result map and the Artifacts backing array with the live row, so the returned
// "copy" would still be aliasing mutable state the store owns — and the /api/jobs
// encoder walks exactly those fields after the mutex is gone. No production path
// mutates a result map or an artifact slice after publication today (FinishJob
// assigns both wholesale under the lock), so this fixes no live bug; it removes the
// dependence on that staying true, which is not a property a reader can check.
//
// The map's VALUES are not deep-copied: they are the `map[string]any` a job returned
// once, and no code mutates their interiors after FinishJob publishes them. That is
// the limit of the isolation this provides, stated rather than implied.
func (j *Job) snapshot() *Job {
	cp := *j
	if cp.ETAScope == "step" && cp.ETASeconds > 0 && j.etaFor > 0 && time.Since(j.etaAt) > j.etaFor {
		cp.ETASeconds, cp.ETAScope, cp.RateMBps = 0, "", 0 // a stalled step: unknown, not stale
	}
	if j.Artifacts != nil {
		cp.Artifacts = append([]Artifact(nil), j.Artifacts...)
	}
	if j.Result != nil {
		cp.Result = make(map[string]any, len(j.Result))
		for k, v := range j.Result {
			cp.Result[k] = v
		}
	}
	return &cp
}

// Job returns a single job by ID (nil if unknown).
func (s *Store) Job(id int) *Job {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	for _, j := range s.jobs.rows {
		if j.ID == id {
			return j.snapshot()
		}
	}
	return nil
}

// SetJobTelemetry updates a running job's live throughput/ETA (0s clear it).
func (s *Store) SetJobTelemetry(id int, rateMBps, etaSeconds float64, etaScope string, etaFor time.Duration, bytesDone, bytesTotal, filesDone, filesTotal int64) {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	for _, j := range s.jobs.rows {
		if j.ID == id {
			j.RateMBps, j.ETASeconds, j.ETAScope, j.BytesDone, j.BytesTotal = rateMBps, etaSeconds, etaScope, bytesDone, bytesTotal
			j.etaAt, j.etaFor = time.Now(), etaFor
			j.FilesDone, j.FilesTotal = filesDone, filesTotal
		}
	}
}

// SetJobResult attaches a finished job's artifact/summary so the UI can show it
// (the "show the artifact" rule) — clearing any live telemetry.
func (s *Store) SetJobResult(id int, result map[string]any) error {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	for _, j := range s.jobs.rows {
		if j.ID == id {
			j.Result = result
			j.RateMBps, j.ETASeconds, j.ETAScope = 0, 0, ""
		}
	}
	return s.saveJobs()
}

// LastScanTimes is when the newest completed scan of each archive ended, read from every
// job row (not only the newest hundred that Jobs returns), without copying any row's
// Result. The Archives page uses it to tell a compare older than the catalog.
func (s *Store) LastScanTimes() map[int]time.Time {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	out := map[int]time.Time{}
	for _, j := range s.jobs.rows {
		if j.Kind != "scan" || j.Status != "COMPLETED" || j.FinishedAt == nil {
			continue
		}
		id := 0
		switch v := j.Result["collection_id"].(type) {
		case int:
			id = v
		case float64:
			id = int(v)
		}
		if id > 0 && j.FinishedAt.After(out[id]) {
			out[id] = *j.FinishedAt
		}
	}
	return out
}

func (s *Store) Jobs() []*Job {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	// Hand out copies, not the live rows: a running job's progress/telemetry is
	// updated under this lock while a reader (the /api/jobs encoder) is still
	// walking the result. snapshot copies the Result map and Artifacts slice too, so
	// what escapes this mutex is genuinely the caller's — including the recording
	// state, which every row carries with the status it qualifies.
	out := make([]*Job, 0, len(s.jobs.rows))
	for _, j := range s.jobs.rows {
		out = append(out, j.snapshot())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if len(out) > 100 {
		out = out[:100]
	}
	return out
}
