# Architecture

Obelisk is deliberately small and boring: one Go binary, the standard
library plus a few focused pure-Go dependencies, and a **flat-file catalog**
you can read with a text editor in 30 years. There is no database service, no
CGO, no background daemon. The whole thing is ~4k lines of Go plus one HTML
file.

## The flat-file map

Each source file owns one concern. The dependency arrow points from callers to
callees; everything is `package main`.

```
main.go        HTTP server + REST API + embedded UI (//go:embed ui).
               Wires routes to App methods via runJob() (background jobs),
               registers OAIS aliases (/api/archives, /api/packages). -listen
               binds localhost by default; a non-localhost bind (containers)
               REFUSES to start without a bearer token. session_auth.go requires
               a signed-in session for everything except the embedded UI files.
                 |
                 v
pipeline.go    App + Config. Keystores, parallel Scan, Plan (group files into
               media-sized packages), BuildChunk (tar → gpg → par2 → manifest
               → RESTORE.txt). The "policy" layer.
writer.go      RAM ring buffer (goroutines + bounded channel), write-throttle,
               WriteChunk (stream + read-back verify), VerifyChunk,
               VerifyCampaign, RestoreChunk (par2 → gpg → tar, + rejoin).
span.go        Spanning: segment plan, SpanWriteNext (one tape at a time),
               rejoinSegments for restore.
repair_files.go  A package's par2 set: recorded at build beside the other sidecar
               hashes, required in staging, checked on every full verify.
repair_make.go Makes that set again in staging from a payload that still
               matches its record.
burner.go      Optical burn queue: persistent per-disc queue, shell-out to a
               burn command template, read-back verify.
drift.go       Inventory reconciliation: rescan source vs. packaged state,
               classify NEW/MODIFIED/MISSING/MOVED, per-extension report.
privacy.go     ReadMediumManifest: decrypt a private manifest.json.gpg off a
               found medium using the keystore (catalog-loss fallback).
adopt.go       AdoptMedia: catalog pre-existing *.tar/*.tar.gpg media in place —
               hash payloads, import manifests, "deep adopt" via tar -tvf,
               idempotent by payload hash. Never rewrites the medium.
adopt_check.go What an adopted payload is checked against: the hashes
               in its manifest and RESTORE.txt and the checksum in its par2
               set. Used by adoption and by Verify.
dock.go        DockSession ingest: watch for a docked drive, SMART-gate a failing
               one, then in one read pass SNAPSHOT every file (role + EXIF) AND
               mirror-adopt it by CONTENT hash against selected archives. Writes
               NOTHING to the drive (inventory lives in the catalog snapshot).
               Tracks coverage; exports a session report. Mounts enumerated in
               dock_mounts_windows.go / dock_mounts_unix.go.
snapshot.go    Reads a drive's stored VolumeSnapshot back: driveReport (role
               breakdown, duplicates vs. other drives, folder-overlap, MIRROR
               detection with the location-aware verdict) and snapshotTreemap (the
               offline, role-colored tree — never touches the disk).
exif.go        extractShotMeta: stdlib-only EXIF reader (JPEG APP1 + TIFF-based
               raws) pulling capture time + camera body serial for the snapshot.
               Best-effort and totally non-fatal — unparseable = empty fields.
events.go      Events (named happenings files belong to): ClusterEvents (group a
               chaotic archive's dated files into capture-date bursts), SuggestForEvent
               (magnet — pull unassigned strays in by date), EventRollups (per-event
               protection, a grouping axis parallel to the folder tree).
templates.go   Routing templates: token expansion ({year} {date} {event_type}
               {event} {camera_serial} {orig_name}) and RoutePreview — the editor's
               live "places N · no route · conflicts" consequence preview. Plans
               placements; moves nothing.
inference.go   InferStructure: point at an organized {year}/{event_type}/{event}
               tree, detect the pattern, propose a template, and HARVEST an Event per
               leaf folder (capture range from member EXIF). Read-only walk.
conflicts.go   Same-logical-file/different-bytes review queue: DetectConflicts
               classifies collisions (second-shooter auto-pass vs true conflict),
               ReconcileConflicts keeps the queue idempotent, ResolveConflict folds a
               decision into File.Versions. Nothing auto-preferred; nothing discarded.
plans.go       The keystone: a Plan maps every in-scope file BY HASH to a planned
               destination path (from snapshots, drives unplugged), gated by a
               dry-run compile, then executed serial-bound and any-order —
               copy-then-verify into the planned tree, source re-checked against its
               snapshot hash, deduped (first drive satisfies), resumable across
               restarts. Sources read-only; only the destination is written.
exports.go     Hash-keyed PORTABLE documents. StructureExport (per archive: every
               file's hash/size/role/event/capture/locations/planned-path as JSON +
               CSV + printable Markdown) and PlanExport (a compiled plan per source
               serial). ImportStructure rebuilds the KNOWLEDGE in a fresh catalog;
               ImportPlan lets another machine execute the move. Paths + hashes only,
               never file content.
mirror.go      MirrorToVolume: native mirror backup — copy an archive's files to a
               volume as PLAIN FILES (copy-then-verify via .mnemo_tmp → atomic
               rename), recorded as verified file-level copies (same Chunk.Mirror
               record dock adoption makes, so drift/coverage count them), plus the
               reusable writeVolumeInventory sidecar. One job per volume; peers
               with packages.
deviceid.go    resolveVolumeIdentity: best-effort physical device identity
               (serial/model/capacity) behind a mounted path. Platform resolvers
               in deviceid_windows.go / deviceid_unix.go. Non-fatal everywhere.
smart.go       VolumeHealth: drive-mortality signals via smartctl (-j), parsed
               for ATA + NVMe into a SmartSnapshot with a "migrate copies off"
               advisory. Device mapping in smart_windows.go / smart_unix.go. A
               COMPLEMENT to hash verification — never in the write path.
tape.go        TapeCheck: optional tape-drive diagnostics (TapeAlert + LOG SENSE)
               via ITDT / tapeinfo / sg_logs / HPE L&TT. Flag catalogue + tool
               registry here; one parser per tool in tape_parsers.go (tested
               against testdata/). Read-only toward the drive; never a write/move
               command; strictly outside the write path.
label.go       volumeLabelHTML: a self-contained printable volume label —
               Code128 of the barcode + QR of the volume ID + human identity.
recoverykit.go Recovery Kit export (README + inventory + QR cards + runbook).
integrity.go   Named integrity presets (ARCHIVAL/BALANCED/FAST) unifying the
               build-verify tier, par2 %, routine verify level, verify-due window
               and (always-on) read-back into one choice — global or per-archive
               (Collection.Integrity), with the effective settings attested into
               each package's build_verified block.
formats.go     Format-sustainability registry (embedded formats.json, override in
               the data dir) + per-archive census: tiers OPEN / DOCUMENTED-
               PROPRIETARY / AT-RISK / UNKNOWN by documentation + independent
               readers (not vendor health), reader projects, migrations. Feeds
               the dashboard, Recovery Kit (FORMATS.md), and volume inventories.
browse.go      Read-only server-side folder browser (GET /api/browse) powering
               the path picker: lists a directory's immediate subfolders only,
               never file contents, and only where the operator navigates.
syspicker*.go  The operating system's own folder/file dialog for the Browse…
               buttons; see "System folder dialog" below.
verify_levels.go Tiered verification (A census · B full · C sample): level
               helpers, the first/last-4-MiB sample fingerprint, per-file checks,
               and mirror re-verify. Only level B satisfies protection or refreshes
               verify-due; A/C are advisory. Package payloads + write read-back are
               always B (in writer.go); campaigns/dock thread the level through.
finalize.go    The "close the box and label it" ceremony: enforced finalize
               preconditions (recent verify, free-space buffer, SMART), forced
               override with typed confirmation + audit, seal sidecar (record +
               inventory + catalog snapshot) onto the medium, SEALED/unseal state
               and the write-refusal guard.
profiles.go    Protection Profiles + the six-status 3-2-1 model. Built-in
               profiles, nearest-ancestor assignment resolution, per-file status
               derivation across copies × distinct media kinds × offsite, folder
               worst-of aggregation, and the recompute job. Reads the catalog via
               Store methods; the persisted structs live in store.go.
                 |
                 v
store.go       The catalog. ALL persisted structs (Archive/Collection, File,
               Chunk/Package, Segment, Volume, Copy, VerifyEvent, DriftReport,
               BurnQueue, Profile, Assignment, ProtectionSummary …) and the
               Store: atomic JSON writes, daily backups,
               migrations, and reboot recovery. The only file that touches
               catalog.json.

ltfs_windows.go / ltfs_unix.go       build-tagged: detect a mounted LTFS volume.
diskfree_windows.go / diskfree_unix.go  build-tagged: free-space per platform.
deviceid_windows.go / deviceid_unix.go  build-tagged: physical device identity.
smart_windows.go / smart_unix.go     build-tagged: mount → smartctl device node.
dock_mounts_windows.go / dock_mounts_unix.go  build-tagged: enumerate mounts.
ui/index.html  single-file SPA (vanilla JS, no build step); embedded at compile.
```

**Layering rule of thumb:** `store.go` knows nothing about tar/gpg/par2 or
HTTP; `pipeline.go`/`writer.go`/… know nothing about routing; `main.go` knows
nothing about JSON-on-disk. Swapping any layer (e.g. the storage backend, or
the UI) touches one file's surface.

## Hashing: SHA-256 on media, BLAKE3 in the hot loops

Two hashes, one read pass, strict roles — and one rule that never bends:

> **BLAKE3 never appears on media.**

**SHA-256 is the only hash that ever touches a medium.** It is the anchor of the
custody chain and appears in every manifest, sidecar, BagIt file, per-line key
sheet, and Recovery-Kit inventory — because it is the hash a stranger in 2050 can
recompute *anywhere* (`sha256sum`, `certutil -hashfile`, `Get-FileHash`) with no
Obelisk and no exotic tooling. Coupling the archive's legibility to a younger,
less-ubiquitous hash would be a bet against the future; we don't make it.

**BLAKE3 lives purely in the hot loops** — scans, drift/scrub comparisons, and
dock first-passes — as a fast, media-decoupled content-identity hash. It is
computed in the *same read pass* as SHA-256 (`hashFileBoth`: one `os.Open`, an
`io.MultiWriter` into both hashers), so it costs only marginal CPU on top of the
SHA-256 we must compute anyway, and it gives the internals a modern
throughput-headroom hash for content matching (the dock matches BLAKE3-first, with
a SHA-256 fallback for files scanned before BLAKE3 was recorded). It is stored
only in the catalog (`File.Blake3`, `omitempty`) and is **deliberately absent from
`ChunkFileRef`**, which is the struct serialized into on-medium manifests — so
there is no code path that can leak it onto a disc or tape. If you add a new media
writer, it emits SHA-256; BLAKE3 stays home.

## Custody chain

Integrity is a chain of hashes, each link independently checkable. Nothing is
trusted transitively — every arrow is a hash you can recompute by hand. Two
links used to be *fingerprinted but never proven* — the tar was hashed but its
contents unproven, the ciphertext was hashed but its decryptability unproven.
Both are now **proven at build time**, before a package can ever reach media:

```
  source → [contents-verified] tar → [roundtrip-verified] ciphertext
         → [stream-verified] write → [read-back-verified] medium
```

```
  source files on disk
        |  SHA-256 each (parallel scan)              ← File.Hash / ChunkFileRef.Hash
        v
  tar (POSIX, no compression)
        |  SHA-256 of the tar                        ← Chunk.TarHash
        |  -- stage_verify: stream-read the tar with Go's archive/tar (no
        |     extraction, no external tool), hash every member, compare each to
        |     the catalog's source hash. Proves the package CONTAINS the source,
        |     byte-exact.                             ← BuildVerified.Contents
        v
  payload  =  tar            (plaintext package)
          or  gpg(tar)       (encrypted package, AES-256)
        |  SHA-256 of the payload as written to media ← Chunk.EncHash  ("enc_hash")
        |  -- crypt_verify (encrypted only): gpg -d piped straight into a SHA-256
        |     hasher (no plaintext to disk), result compared to tar_hash. Proves
        |     the ciphertext DECRYPTS back to the verified tar.
        |                                            ← BuildVerified.DecryptRoundtrip
        v
  par2 parity  (computed OVER the payload)
        |  SHA-256 of each par2 file   ← Chunk.Sidecars, then each Copy.Sidecars
        v
  [spanning only] payload byte-split into segments
        |  SHA-256 of each segment's bytes            ← Segment.Hash
        v
  bytes on a Volume
        |  read-back SHA-256 after write / on verify  ← Copy.VerifyOK + VerifyEvent
        v
  a verified Copy  (package × volume, with location)
```

- **Payload filename mirrors encryption:** the payload is written to the medium
  as `<name>.tar` (plaintext — the payload *is* the POSIX tar) or `<name>.tar.gpg`
  (encrypted); the `.par2` set follows that name. `payloadName(c)` in `pipeline.go`
  is the single source of truth, used everywhere a payload name is built or
  searched (build, write, verify, burn, span rejoin/sidecars, restore, manifest
  `payload_file`, RESTORE.txt). **Legacy fallback:** plaintext packages built by
  earlier versions wrote `<name>.tar.gpg` for code-path uniformity, so every read
  path (verify, verify-campaign, restore, burn-verify, span rejoin, and the
  `par2SetFiles` lookup) also accepts that legacy name — previously staged/written
  media keep verifying and restoring unchanged.
- **Build-time verification fixes both proofs at the source:** `stage_verify`
  and `crypt_verify` run inside `BuildChunk` *before* par2/manifest, so a package
  that does not faithfully contain the source, or whose ciphertext will not
  decrypt, **fails the build** and never reaches media — a bad artifact can never
  be faithfully preserved. Both record their result + duration in
  `Chunk.BuildTimings` (`stage_verify`, `crypt_verify`) and the append-only
  `VerifyEvent` log, and the attestation `{"contents":…,"decrypt_roundtrip":…}`
  rides into the on-medium `manifest.json` (`BuildVerified`). Spanned packages run
  both checks on the staged payload *before* segmentation, unchanged. Config
  `build_verify` is `"full"` by default; `"fast"` skips both with an explicit
  amber warning in the UI and manifest (`mode:"fast"`, both false) — archival
  correctness is the default, speed is the opt-out. Cost of full: roughly one
  extra read pass + one decrypt pass per package build.
- **Repair is key-independent:** par2 sits *over the ciphertext*, so a rotted
  tape is repaired with no passphrase — custody of secrets and repair of media
  are separate problems.
- **Spanning preserves the chain:** concatenating segments in order reproduces
  the payload whose whole-file hash is `enc_hash`; each tape's read-back proves
  it holds exactly its verified slice.
- **The literal proof** is a restore drill: rejoin → par2 verify → decrypt →
  `tar -xf` → compare extracted files against the catalog's source hashes.
- **Verification is per-copy, status is derived:** every check writes its result
  to the specific `Copy` it read (`verify_ok`, `last_verified_at`) plus the
  chunk's append-only `VerifyEvent` log. `refreshChunkStatus` (writer.go) then
  derives the package's lifecycle status from the best evidence — a verified
  copy → `VERIFIED`, else any copy → `WRITTEN`, else a present staged payload →
  `STAGED`. A bad medium marks only *that* copy failed; `FAILED` is reserved for
  a corrupt **staged artifact** (write stream-hash mismatch) or a failed
  **build**. Re-writing a failed copy supersedes the old `Copy` (kept as
  history, `superseded=true`) and records a fresh one; superseded copies are
  excluded from `VerifiedCopyCount`/`CurrentCopyCount` and from restore sources.

### The copy ID file (media format change)

Every write of a package puts one more file in its folder on the medium:
`COPY-ID.txt`. It holds two lines and nothing else: the format version
(`obelisk-copy-id 1`) and a random 128-bit ID in hex. The ID is new for each write,
never shared by two writes of one build, and the catalog records it on that `Copy`
(`copy_id`). A spanned set is one write: every tape of the set holds the same ID.
An optical disc gets its own ID while it burns. `RESTORE.txt` says in one line that
the file exists, is not needed for a restore and holds no private data. `par2`, `gpg`
and `tar` never read it, so the restore doctrine is unchanged.

The ID is how Obelisk knows which copy a medium holds, wherever the drive is
mounted (`store_copies.go`):

- **A write** retires the copy whose ID the folder held before it, and no other.
  Different bytes retire it once the payload is on the medium; the same bytes keep it
  current until the new copy and its ID are in place, so a failed rewrite never
  marks a good copy as replaced.
- **A full check** credits the copy whose ID the folder holds. A retired copy's ID
  credits nothing and blames nothing. A drive mounted somewhere else keeps its one
  record, which moves to where it was read. A missing, unreadable or unknown ID earns
  no credit, and the copy shows as not identified.
- **Two media holding one ID** (a cloned drive, say) are a conflict. Neither earns
  credit until the user chooses which one is the copy
  (`POST /api/chunks/{id}/copies/settle`); the other is set aside, and a full check
  confirms the one kept.

A medium written before copy IDs is never given one: checks only read. When a catalog
is upgraded, each such copy keeps its last-verified date but loses its credit
(`unidentified: "no_id"`) until a full check at the folder it was recorded at. Such a
copy is found only at exactly that folder and volume, or, on a moved drive, where the
drive's serial and partition and the bytes read all point to it. A write that may
have replaced one takes its credit but never retires it on a guess. Mirrors (loose
files on a drive) carry no ID and keep their own rules.

## Adoption — entering the chain partway

`adopt.go` catalogs media that Obelisk did **not** build, so it joins the
custody chain at whatever link the medium can prove — no more, no less:

```
  adopted medium
        |  SHA-256 of the payload as it exists now
        |  compared with the hash in its manifest and RESTORE.txt, and (MD5)
        |  its par2 set: each names this file, and all that are there must agree
        v
  matches   → ADOPTED-VERIFIED package + a verified Copy on the operator's volume
  nothing   → WRITTEN package + a Copy with no verify result (no credit)
  differs   → WRITTEN package under its true hash + a failed Copy; not added at
              all when only par2 shows it, so no hash known to be bad is recorded
```

- **Payload hash is the anchor, once proven.** `EncHash` is the payload's SHA-256, or
  for a damaged payload the true one from its records. The passing
  verify event that proved it says so (`proven sha256 …`), and later verifies then
  compare with `EncHash` alone, as for native packages. Without that event (a package
  adopted before this check, or one nothing could prove) `EncHash` is only what was on
  the medium that day, so Verify makes the adoption check again and gives no credit
  for a match nothing proves.
- **Upward links are imported only if present.** A `manifest.json` (or a
  `.gpg` one, decrypted by trying keystore passphrases) supplies the *source-file
  hashes*, `tar_hash`, `key_ref`, and par2 percentage. Without it those links are
  simply absent — `ListingUnknown` is set and the package is flagged "restore to
  enumerate contents." **Deep adopt** (`tar -tvf`, streamed, never extracted)
  recovers the *path list* but not source hashes, so it does not forge chain
  links it cannot prove.
- **Idempotent by payload hash.** `AdoptMedia` indexes every existing chunk's
  `EncHash`; a match is reported as skipped-duplicate. This makes adoption safe to
  re-run and makes re-discovering an Obelisk-written chunk a no-op.
- **Everything downstream is unchanged.** An adopted chunk is an ordinary
  `Chunk` with a `Copy`, so volumes, search, redundancy accounting, verify, and
  restore treat it identically. Drift skips adopted file listings that have no
  source-folder linkage (they describe bytes on media, not files on disk).

## The reboot-recovery pattern

Long operations run as in-memory **Jobs** (they vanish on restart — the catalog
is the truth). So the only trace of an operation interrupted by a crash or power
loss is a **transient status persisted on a catalog object**. On `OpenStore`,
Obelisk heals every transient state back to its last stable value, mirroring
the same idea across subsystems:

| Object | Transient (mid-op) | Reset on open → | Note |
|--------|--------------------|-----------------|------|
| Package | `BUILDING` | `PLANNED` | "interrupted by shutdown — re-run Build" |
| Package | `WRITING` | `STAGED` | "interrupted mid-write — re-run Write" |
| Span segment | `WRITING` / `WRITTEN` | `PENDING` | unknown partial file on the tape; re-write |
| Burn disc | `BURNING` / `VERIFYING` | `PENDING` | the physical disc may be a coaster; re-burn |

The same open-time pass also runs **migrations** (e.g. an old `written_dest`
becomes a `Copy` on an auto-created "(unregistered)" volume) and, once per
calendar day, writes `catalog.json.bak-YYYYMMDD` (keeping the newest 14, under the
retention rule in `retention.go`: never the newest, never one made in the last day). All of
this lives in `store.go`'s `OpenStore` / `save`, so recovery is one code path.

## Why a JSON catalog (and where SQLite would slot in)

`catalog.json` is a single human-readable file written atomically
(`write tmp → rename`). The trade is deliberate:

- **Pro:** zero CGO, zero services, trivially inspectable and diff-able, and
  restorable by hand decades from now with any text editor. For a
  single-operator archive of thousands (not billions) of files, an in-memory
  map with a mutex is plenty.
- **Con:** the whole catalog is marshaled on each save, and it's single-writer.
  That's fine at this scale; it would not be at 10⁷ files.

If/when scale demands it, **SQLite (`modernc.org/sqlite`, pure Go — still no
CGO) slots into `store.go` alone.** Every other file talks to the `Store`
methods (`AddChunk`, `Chunks`, `RecordCopy`, `AppendVerifyEvent`, …), not to the
JSON — so the storage engine can change without touching pipeline, writer,
burner, or the API. The `Store` method surface *is* the seam.

### Measured: the catalog at 1M files (the scalability pass)

`catalog_scale_test.go` is a synthetic benchmark — skipped by default; run with
`OBELISK_SCALE=1 go test -run TestCatalogScale -v -timeout 20m` (override sizes with
`OBELISK_FILES` / `OBELISK_MIRROR`). It builds **1,000,000 file records + 500,000
mirror-copy records** (~315 MB catalog) and measures load, save, insert
throughput, memory, and search. Numbers on a Windows dev box (SSD):

| Metric | Baseline (per-mutation, pretty JSON) | After this pass | Gate (≤ ~3s) |
|---|---|---|---|
| SAVE (marshal + atomic write) | 2.65 s | **0.83 s** | ✓ pass |
| LOAD (`OpenStore`) | 5.11 s | **4.36 s** | ✗ over |
| Insert 100k via `UpsertFile` | O(n²) — minutes | **0.27 s (~375k/s)** | — |
| Adoption write cost (1000 mutations) | ~14 min if unbatched | **~2 writes total** | — |
| Search (path / hash-prefix / ext) | — | **0.2–0.4 s** | — |
| Heap in use after load | — | ~304 MB | — |

What this pass hardened (all in `store.go` behind the same `Store` surface):

- **`UpsertFile` dedup is O(1)**, via a `(collection\|folder\|relpath) → *File`
  index (`fileIdx`) rebuilt on open. It was a linear scan → **O(n²) per scan**,
  the real 1M-file killer (independent of persistence).
- **Compact JSON above `compactThreshold` (50k files).** At 1M the indentation
  alone was ~90 MB of whitespace; compact form cut the file 378→315 MB and SAVE
  2.65→0.83 s. Small catalogs stay pretty-printed and text-editor-inspectable.
- **Batched, coalesced persistence during jobs.** Scan / adoption / mirror / dock
  bracket their work in `Store.BeginBatch()`/`EndBatch()`; while batched, `save()`
  writes at most once per `batchInterval` (default 3 s) and forces a final write
  at `EndBatch`. This collapses a per-mutation write storm (each `save()` marshals
  the *whole* catalog — O(n·m)) to a handful of writes. **Crash-safety is
  preserved because those jobs are idempotent re-runs** — a scan re-hashes the
  same tree and `UpsertFile` replaces by key; adoption skips payloads already
  cataloged by hash; a mirror re-copies-then-verifies. A crash mid-job before the
  final write is recovered by simply re-running it. (Builds and writes are **not**
  batched — they persist immediately, since a half-finished write is not
  replayable.)

**Decision gate:** SAVE now passes (0.83 s). **LOAD (4.36 s) still exceeds ~3 s,
and JSON cannot get under it at 1M** — unmarshaling ~1.5M objects whose 64-char
SHA-256 hashes are irreducible high-entropy text is inherently multi-second.
Per the gate, the remedy is the **pure-Go SQLite swap** above. It is *viable*
(`modernc.org/sqlite` fetches and is CGO-free) but it is intentionally **NOT
bundled into this pass**: it bumps the Go toolchain to 1.25 and adds ~9
transitive modules (incl. the large `modernc.org/libc`), and a correct
implementation reworks the "return an in-memory pointer, mutate it, call
`UpdateX`" pattern every `Store` method relies on — a large, higher-risk change
that belongs in its own reviewed PR with:

1. a one-time automatic migration on open (if `catalog.json` exists and the DB
   does not): load JSON → bulk-insert into SQLite → **back up the JSON, never
   delete it**;
2. the JSON retained as a **"portable catalog" export** (hand-inspectable,
   diffable, engine-independent) — the 30-year-restorable promise stays;
3. a normalized schema that also removes the mirror-copy duplication (per-volume
   file lists keyed by file ID) for free.

This pass ships the operationally critical wins — SAVE under the gate, scan
de-quadratic-ized, the adoption write-storm eliminated, search and memory
healthy — which make 1M-file ingest *feasible today*; the ~4.4 s one-time
startup load is the remaining item the SQLite PR closes.

### The SQLite engine, in slices

The swap lands in slices, each with its tests. Since the cutover (S9) the catalog
database is the default engine: a store runs on `catalog.db`, moving an existing
`catalog.json` in first. `OBELISK_CATALOG_ENGINE=json` keeps the catalog in
`catalog.json`, as every version before it did, and CI runs the whole suite on
both engines.

- **S0 — driver.** `modernc.org/sqlite`, pinned, full build only (see
  "Dependencies"). CI cross-builds every release target with CGO off.
- **S1 — open layer** (`catalogdb.go`). WAL with `synchronous=FULL`; one writer
  connection running immediate transactions; a read pool opened in SQLite's
  read-only mode. The open is classified like `catalog.json`'s (OB-001): only a
  missing file becomes a new catalog, built under a temporary name and published
  without replacing anything, and an empty, foreign, unreadable or blocked file
  is refused unchanged. A newer schema opens in SQLite's read-only mode, so even a
  commit waiting in its `-wal` is left as found. A data folder on a network
  filesystem (NFS, SMB/CIFS, 9P, AFS, Ceph; a UNC path or mapped network drive on
  Windows) is refused, because WAL needs shared memory and locks those cannot
  give. On Windows, SQLite's own I/O layer waits out a scanner holding the
  database or its `-wal` for a moment; a lasting hold is refused with nothing
  changed. A crash while SQLite changes the journal mode (a restore closing the old
  catalog, or the first open of one that came in another mode) leaves a live
  `catalog.db-journal`. A start, and nothing else, then lets SQLite roll it back
  (`catalogdb_journal.go`), but only when the journal's one page is this catalog's
  own first page and this version can change the catalog; any other is refused
  unchanged.
- **S2 — move, check, export** (`catalogdb_schema.go`, `catalogdb_rows.go`,
  `catalogdb_migrate.go`). Schema v1: the high-volume records (files and their
  versions, package listings, copies, segments, verify events, drive snapshots,
  plans' per-hash entries, drift items, the audit log) are normalized tables with
  32-byte hash BLOBs and times as UTC nanoseconds (or exact RFC 3339 text for a
  time outside what nanoseconds hold, such as the 1601 a Windows file with no
  date reports); small records are kept whole as
  JSON, one row each. A package listing stores its path, size and hash only when
  they differ from its file's; triggers write the file's values into the listing
  before the file changes or is removed, so a package keeps naming the bytes it
  holds. A file's path is indexed but not unique: a sourceless archive keeps two
  files at one path when their bytes differ. The one-way move refuses an unknown, duplicate or
  differently-cased key and a non-canonical hash;
  imports into a staging database; and publishes only when SQLite's integrity
  check, the row count of every table and a section-by-section hash of the
  catalog read back all match. It then keeps the exact `catalog.json` bytes as
  `catalog.json.pre-sqlite-v<N>-<time>` and replaces `catalog.json` with a stub
  whose `schema_version` (1000) makes any older build open the folder read-only
  instead of starting an empty catalog. One move runs at a time (an OS lock on
  `catalog.db.move-lock`), and `catalog.json` is re-read before publishing and
  again before the stub: if another copy of Obelisk saved meanwhile, the move is
  abandoned, or after publishing it refuses to choose, so that save is never
  lost. Each step is resumable. The portable export writes the catalog back as
  v8 JSON.
- **S3 — write-through** (`catalogdb_store.go`). On the database engine the
  store keeps its records in memory as before, and a save writes only the records
  that changed since the last commit, in one transaction: each record is a unit
  with a key, a hash of its content and place, and its write. Saves inside a
  batch are coalesced as for `catalog.json`, so a batch commits about every 3 s.
  Each record and each file write is its own savepoint: one the database refuses
  is reported and tried again by the next save, and the rest commit. A failed
  commit keeps every record in memory to be written again; when it held file
  writes, those are lost, and from then on `FlushPending`, `EndBatch` and `Close`
  report it until the store is reopened, so no job that changed the catalog
  reports success. A time is refused only when RFC 3339 cannot write its year
  (past 9999 or before 0), as `catalog.json` refuses it. The server closes the store on an interrupt
  or termination signal.
- **S4 — files** (`store_files.go`, `catalogdb_files.go`). File records live
  only in the `file` and `file_version` tables on the database engine. `FilesOf`
  and `AllFiles` are iterators that read a page at a time; search, counts,
  upserts, event membership, conflict resolution and removal are SQL. Every
  `*File` a `Store` method returns, on either engine, is the caller's own copy:
  a change reaches the catalog only through a method, which the test run's copy
  guard enforces.
- **S5 — packages** (`store_chunks.go`, `catalogdb_chunks.go`). A package's
  header, copies, segments and verify events stay in memory on both engines and
  are written through in the `chunk`, `copy`, `segment` and `verify_event`
  tables; the header row is rewritten in place, so saving it never touches the
  listings. The listings (`Files`, and `UnknownFiles` for a mirror a partial scan
  could not fully read) live only in `chunk_file` on the database engine and are
  read when asked for: `ChunkFiles` for one package, and scans that read only the
  file IDs for protection, coverage and search. A listing names its file by ID
  and stores its path, size and hash only where they differ from the file's.
  Outside the store, nothing reads the package list or a listing as a field, or
  changes copies, segments or verify events except through a method; a test
  type-checks the package and fails on any such access. Protection reads only
  each file's ID, folder and path and works out each directory's profile and
  ancestors once: with a million files in 100 packages of 10,000, each with a
  verified copy, it takes 3.8 s on the database engine and 1.2 s on
  `catalog.json` (8.4 s and 3.9 s, without listings, before S5).
- **S6 — drives, scans and plans** (`store_drives.go`, `store_plans.go`,
  `catalogdb_drives.go`). The header of each drive snapshot, plan and drift
  report stays in memory on both engines and is rewritten in place; their lists
  (a snapshot's files, a plan's per-hash entries, a report's items) live only in
  `snap_file`, `plan_entry` and `drift_item` on the database engine. A snapshot's
  files are read a page at a time (`SnapshotFiles`), and a snapshot replaced
  while it is being read ends the read with an error rather than mixing two
  scans. A plan change names only the entries it touches (`PlanChange`), so
  marking a file satisfied writes one row. Every snapshot, plan and drift report
  a method returns is a copy without its list. Scan and comparison records are
  small and capped; they stay in memory and are written through, comparisons in
  their own `compare_run` table. Scan file lists and comparison results stay as
  compressed files: a comparison and the cross-drive lists read each scan's list
  file by file, checking its SHA-256 as it streams, keep only each file's path,
  hash and size, and write results straight to the compressed file. Snapshot and
  plan hashes must be canonical on both engines. The access test also covers
  these records and lists. With two drives of a million files each and an archive
  of the same million (`TestDriveCompareScale1M`), comparing one scan with the
  other takes 19.2 s with at most 1.4 GB more heap on the database engine
  (27.2 s and 2.4 GB before S6), and 28.3 s with 4.6 GB on `catalog.json`
  (28.8 s and 5.5 GB), where the snapshots themselves keep 1.3 GB in memory that
  the database engine no longer holds (610 MB before S6). Comparing with the
  archive takes 20.1 s and 1.4 GB (32.9 s and 2.1 GB), and the cross-drive lists
  12.5 s and 0.9 GB (12.5 s and 2.2 GB).
- **S7 — audit log and jobs** (`store_jobs.go`, `catalogdb_jobs.go`). On the
  database engine the audit log is only in its table: an entry waits in memory
  until the next commit writes it (a commit that fails keeps it for the next), and
  the newest is read back from there. The job board moves from `jobs.json` into the
  `job` table on the first open on this engine; the file is read that once, a
  damaged or unreadable one stops the open, and it is never changed. A database
  a newer version wrote opens read-only and keeps its board in `jobs.json`. Every
  write of the board is a commit of the catalog too: the job rows that changed go
  in the same transaction as every catalog change not yet committed. A job that
  succeeded is COMPLETED only in a commit that also saves all of its changes; when
  one of them is refused, or a change was lost while it ran (maybe its own, such
  as file writes another commit's failure took with it), the job is recorded
  FAILED instead. Every change counts, including a file written straight into the
  open transaction, on both engines. When the commit itself fails nothing of it is saved: the job says FAILED
  (COMPLETED when it changed nothing) and not recorded, and the changes stay in
  memory for the next commit. A batch's `EndBatch` still commits on its own, as a
  batch does every few seconds, so a crash before the job's end leaves the changes
  saved and the job INTERRUPTED, never a COMPLETED job without its changes.
- **S8 — backups** (`catalogdb_backup.go`, `store_backup.go`, `appbackup.go`).
  Every copy of the database is made with `VACUUM INTO` on a read-only connection
  of its own: one consistent picture of the last commit, written as a single file
  (no `-wal`) that opens on its own, synced and checked before it is used. The
  first commit of each day writes `catalog.db.bak-YYYYMMDD` beside the database:
  the database must pass `quick_check` first (a damaged one is not copied, and no
  backup is pruned for it); the copy is made under a stage name, passes
  `quick_check` itself, and is renamed to the day's name without replacing
  anything. The newest 7 days are kept, then the newest of each of the 4 ISO weeks
  before them, within a size cap (16 GiB; past it the oldest go first, and the
  newest always stays, and none made in the last day is removed; see `retention.go`).
  A backup never fails a save. An app backup on this engine
  carries `catalog.db`, a snapshot that includes every change not yet committed,
  with the job board inside it, instead of `catalog.json` and `jobs.json`; on both
  engines it also carries each comparison's results file (`compares/`), on the
  same terms as the scan file lists. A restore checks the backup's database whole
  (`integrity_check`, and a newer schema is refused) under a stage name beside the
  catalog before anything changes; an older backup's `catalog.json` and job board
  go through the S2 importer in a folder of their own instead, and the data
  folder's `catalog.json` stays the stub. Then the store saves every pending
  change (one that cannot be saved stops the restore), and, with no change let in
  between, copies the database into `pre-restore-…/catalog.db` and closes. The
  old database is taken out of WAL mode, which SQLite allows only with every other
  connection gone and which folds in and removes its `-wal` and `-shm`; any side
  file still there is removed, and one held open (on Windows) refuses the swap, so
  an old log never meets the restored database. The stage replaces `catalog.db` in
  one rename. A refusal before the rename opens the catalog again, unchanged. The
  `catalog.json` engine refuses a backup that carries `catalog.db`, and a backup
  with both catalogs, or `jobs.json` beside `catalog.db`, is refused. A data folder
  move copies the database as a snapshot, not file by file, and closes the
  original. Each restore makes a `pre-restore-…` folder of its own.
  While a restore runs, `restore-unfinished.json` in the data folder says so
  (`restore_notice.go`). On either engine the catalog is replaced by one rename, so
  a start after a crash opens the whole old or the whole restored catalog; settings,
  keys, `jobs.json` and file lists go in one at a time after it. A start that finds
  the note works out, before the catalog is opened, which catalog is in place (by the
  restored database's file identity, or `catalog.json`'s SHA-256), and the log and
  the page say it until the user dismisses the notice or a restore finishes. When
  the files changed before the note was first read, the notice says it cannot tell;
  when the note is damaged, it says that instead.
- **S9 — cutover** (`swapgate.go`, `catalog_upgrade.go`, `catalog_export.go`).
  First, no catalog edit lands during a restore's or a data folder move's swap,
  job or not, on either engine. The app's swap gate waits for every API request in
  progress, then answers each new one 409 until the swap ends; each destructive
  action and the automatic app backup enter the same gate. The store's hold, taken
  with it, is refused while a job runs, saves every pending change, and then
  refuses every job start, edit and write of the catalog or the job board except
  the holder's own copy and close. A swap that still finds a request in progress
  after 30 s is refused, so a stalled request cannot hold the app off; reads that
  never touch the catalog (the folder browser) stay outside the gate. A store a swap closed or replaced is
  never released, nor is a `catalog.json` store whose restore stopped partway, so
  it can never save over the files the restore wrote. Then the catalog database
  became the default engine. The first start on a folder with a `catalog.json`
  and no `catalog.db` runs the S2 move as a job: the server is up, `GET /api/jobs`
  shows the job and its progress through each step, `GET /api/health` says the
  catalog is being upgraded, and every other request is answered 503 with nothing
  changed (the UI shows the job alone and reloads when it ends). Only when the move
  has proved every record does the store open on the database; the job is then
  recorded on the board, with the rows moved and where the old `catalog.json`
  bytes were kept. A move refused before it publishes the database changes no
  record: `catalog.json` stays the catalog (`OBELISK_CATALOG_ENGINE=json` opens
  it), though a copy of its bytes may already be kept beside it. The job says
  FAILED with the reason, and every request is answered with it. One refused
  after publishing is finished by the next start, or refused there as two
  catalogs. A `catalog.json` from a newer version is refused too (the JSON engine
  opens it read-only). Stopping during the move is safe, as each step is
  resumable. The importer stays for good, as the way an older
  catalog (a folder, or an app backup) comes in, and so does the exporter:
  `POST /api/catalog/export` writes the whole catalog, every pending change
  included, as a portable v8 `catalog.json` document that either engine opens.
  An end-to-end test runs the real binary on a v8 data folder made with real
  operations and proves every record and job unchanged, the old bytes kept, and
  one upgrade only.

Measured on the Windows dev box (SSD): a million files each listed in one
package move from a 647 MB `catalog.json` to a 382 MB `catalog.db` in under two
minutes including the full check, and the database opens in 14 ms. The engine
benchmark (`TestCatalogDBEngineScale`) inserts about 100k file rows a second,
answers key and hash lookups in under a millisecond, and writes a `VACUUM INTO`
backup of a million-row database in about 2.6 s.

## Volume identity & labels

A `Volume` is a physical medium the operator can hold. Beyond the human label,
barcode, kind, and location, it carries the **drive's own identity** — serial,
model, and capacity — resolved best-effort from a mounted path:

- **Windows** (`deviceid_windows.go`): one PowerShell/CIM shot,
  `Get-Partition -DriveLetter → Get-Disk`, emitted as JSON via `ConvertTo-Json`
  and parsed. No WMI COM, no CGO.
- **Linux** (`deviceid_unix.go`): `lsblk -J -b …`, walking the tree to the disk
  whose subtree owns the path's mountpoint.
- **macOS** (`deviceid_unix.go`): `diskutil info`, following *Part of Whole* to
  the physical disk for media name and capacity.

Resolution is **non-fatal by construction** (`resolveVolumeIdentity` never
returns an error the caller must handle) and it **never overwrites a good serial
with a blank one** — a later resolve through a dock that masks the serial cannot
erase a real serial captured earlier. External USB/1394 bridges frequently
report the *enclosure's* identity rather than the drive's; when the bus type
says so, `DeviceNote` records the caveat and the UI/inventory/label flag it with
an asterisk. Identity is captured on **register** (`POST /api/volumes` with a
`mount_path`), on **adopt** (from the medium being adopted), and on demand
(`POST /api/volumes/{id}/identify`). It surfaces on the volume cards, the
Recovery Kit's `MEDIA_INVENTORY.md` "Physical volumes" table, and the label.

**Media health** (`smart.go`) reads a drive's SMART self-report via `smartctl`
on the volume view and dock ingest — mapping the mount to a device node with the
same identity plumbing (drive letter → disk number → `/dev/pdN`), parsing ATA and
NVMe into a `SmartSnapshot`, and appending it to `Volume.SmartHistory` so trends
are visible across sessions. It raises a "migrate copies off" advisory on
reallocated/pending sectors or a FAILING self-assessment. It is deliberately a
**complement** to the custody chain, never a substitute: a mortality *signal*
(will this drive die?) carries no claim about data *integrity* (are the bytes
intact?) — only the hashes prove that. Never in the write path; timeouts, and
failures are silent-but-logged; absent `smartctl` hides the feature.

The **tape** analogue is `tape.go` (TapeAlert + LOG SENSE via ITDT / `tapeinfo` /
`sg_logs` / HPE L&TT). Same doctrine, same guardrails: read-only toward the drive
(it never issues a movement or write command — no rewind/space/load/erase),
strictly outside the write path, one defensive parser per tool tested against
`testdata/` sample outputs, hidden behind an install hint when no tool is present.
It renders cleaning/error advisories in plain language and feeds the write
dialog's "check before a big write" nudge. Live validation requires the drive
attached; the parsers are the tested unit.

**Labels** (`label.go`, `GET /api/volumes/{id}/label`) are a self-contained,
print-ready HTML page: a **Code128** of the volume barcode (so a printed label
scans straight back into the barcode lookup), a **QR** of the volume ID, and the
human-readable identity. A volume with no barcode is offered the **next barcode
from the configured scheme** (`barcode_scheme` prefix + gap-free counter, e.g.
`NSP-0001`) at label time — `Store.NextBarcode` derives the number from the max
existing barcode, so there is no stored counter to drift out of sync.

## Dock — guided legacy-drive ingest

`dock.go` is a resumable mode for ingesting a stack of old backup drives through
a dock, one at a time, hands-off after insertion. A `DockSession` (persisted in
`store.go`, so it survives closing the app and resumes across days) reconciles
against one or more Archives and remembers every drive it processed.

- **Watch:** at start the session snapshots the mounts present (`Baseline`);
  `DockCandidates` diffs the live mounts (`enumerateMounts`, platform-tagged)
  against it, so only *newly-inserted* drives are offered, each annotated with
  its resolved serial/model/size and whether it's been seen before.
- **The ingest chain** (`IngestDrive`) runs hands-off after insertion: resolve
  serial/model → **SMART snapshot** (`VolumeHealth`) → *pre-flight failure gate*
  → full walk + hash of every file → **snapshot** the drive → content-match →
  record mirror packages. The goal is that **one dock session captures EVERYTHING
  about a drive** so it can go back in the box *forever knowable*.
- **Pre-flight failure gate:** the SMART read happens **before** the long
  full-drive read. If it raises a failure advisory (reallocated/pending sectors,
  FAILING self-test, NVMe wear-out), `IngestDrive` returns early with
  `needs_confirmation` — *"this drive may be failing — copy critical data off it
  first? Continue inventory anyway?"* — so the operator can rescue data before a
  dying disk is asked to stream every byte. The read is non-destructive, so
  `confirm=true` proceeds. A drive with no SMART (USB bridge, smartctl absent) is
  never gated.
- **The drive SNAPSHOT** (`VolumeSnapshot`, one per volume, keyed by `VolumeID`)
  is the record that makes an *unplugged* drive knowable. In one read pass
  `mirrorAdopt` records **every** file — not just matches — with size, mtime,
  SHA-256 + BLAKE3, a workflow **role**, and best-effort capture/created metadata.
  Roles come from the format registry's discipline-neutral `role` dimension
  (`classifyRole`): `ORIGINALS` (camera RAWs, audio stems, camera video, layered
  masters) / `DELIVERABLES` (exports, mastered audio, delivery video) / `SIDECARS`
  (`.xmp`, `.cue`, subtitles) / `PROJECT-FILES` (`.lrcat`, `.als`, `.prproj` &c.,
  flagged **CRITICAL** — edit/arrangement state, not the masters) / `OTHER`.
  Metadata is read by kind (`metadata.go`): images via a stdlib-only EXIF parser
  (`exif.go`, JPEG APP1 + TIFF-based raws), audio/video via optional `ffprobe`;
  anything unparseable (or ffprobe-absent) is simply empty, never an error. The
  catalog then answers *"what is on DRIVE-04"* — sizes, tree, hashes, dates, roles,
  SMART state, serial — with
  the drive in a shoebox. The Volumes view browses that tree, and `snapshotTreemap`
  draws it (colored by role) with **no disk access**, exactly like the archive
  treemap.
- **Mirror adoption** still runs alongside the snapshot: the same hash pass matches
  files **by content** against the selected archives and records matches as an
  `ADOPTED-VERIFIED` **mirror** package (`Chunk.Mirror`) per archive, with a
  verified `Copy` on the `Volume` — so the *existing* coverage/redundancy machinery
  counts them with zero special-casing.
- **Per-drive report** (`driveReport`, `snapshot.go`): role breakdown, how much of
  the drive already lives on other cataloged drives (*"6,212 of 8,431 files already
  exist on DRIVE-02"* — by comparing snapshot hash sets), folders ≥90% hash-shared
  with a peer (**overlap**), and drives ≥98% content-identical (**MIRROR**, Jaccard
  over deduped hashes). The mirror verdict is **location-aware**: two mirrors in the
  *same* `Location` are *"redundancy at risk — both copies in Shoe Box #1"*; in
  *different* locations they're a *"healthy offsite pair."*
- **Identity & idempotency:** the drive's `Volume` is matched by physical
  **serial** (`VolumeBySerial`), so re-inserting a drive already ingested — even
  on a different mount letter — is recognized and run as a **re-verify** instead of
  a duplicate adopt. Idempotent across sessions.
- **Read-only, both ways — the sidecar asymmetry.** The NAS archive folders are
  only ever *hashed*. And unlike everywhere else, the dock writes **nothing onto
  the drive**: adopted media are treated as read-only originals, so a drive's
  inventory lives in the **catalog snapshot alone** — there is no `OBELISK_DOCK/`
  sidecar. This is deliberately *asymmetric* with **tool-written** media (packages
  and sealed volumes), which still carry their `manifest.json` / `OBELISK_SEAL/`
  sidecar at write/seal time so the medium self-documents. The rule of thumb:
  *median Obelisk wrote get a sidecar; median Obelisk merely adopted do not —
  we don't modify someone's existing drive to describe it.*
- **Coverage & report:** `archiveCoverage` computes, across all chunks with a
  verified copy, how many of the selected archives' files now have ≥1 copy.
  `SessionReportMarkdown` is the exportable documentation trail — every drive's
  serial/label/contents summary plus running coverage.

## Templates & Events — organizing what was adopted

Files are the substrate; **Events** are the unit people actually think in ("the
Smith wedding," not "these 8,000 files"). This layer turns dated files into
events, and defines **Templates** that say where files *should* live.

- **Media metadata on the File.** For any of this to work the archive `File` must
  know its capture date and role, so `File` gained `ShotAt` / `Role` /
  `CameraSerial` / `EventID` (schema v4, additive). They're filled best-effort in
  the *same read pass* that already hashes each file — during **scan**
  (`pipeline.go`), **sourceless adopt** (`adopt.go` → `unionFile`), and **dock
  content-match** (backfilled from the snapshot). EXIF comes from the stdlib reader
  (`exif.go`); role from `classifyRole`. Non-images and legacy rows just leave them
  empty.

- **Events are small records; membership lives on the File.** An `Event`
  (`{name, event_type, year, capture_start/end, …}`) stores no file list — a file
  points at its event via `File.EventID`. That keeps events tiny and makes both
  search and the protection rollup a single pass over files grouped by `EventID`.

- **Three ways to make events** (`events.go` / `inference.go`):
  - *Structure inference* — point `InferStructure` at an organized
    `{year}/{event_type}/{event}` tree; it detects the pattern (per-position year/
    type scoring, the deepest segment always the event), proposes a routing
    template, and **harvests** one Event per leaf folder with a capture-date range
    read from member EXIF.
  - *Clustering* — `ClusterEvents` groups a chaotic archive's dated files into
    capture-date **bursts** (≥N files spanning ≤3 days), pre-naming each from its
    most common folder and guessing the type from folder keywords.
  - *Magnets* — a saved Event's date range pulls in still-unassigned files whose
    shot dates fall inside it (`SuggestForEvent`), grouped for accept/reject. This
    is how harvested date-range events (no members yet) adopt matching strays.

- **Events are first-class.** Search gained `role` / `event_id` / capture-date
  (`from`/`to`) filters ("RAWs from October 2019"); `EventRollups` aggregates the
  same six-status protection model by event ("this wedding: 1 copy — at risk") — a
  grouping axis parallel to the folder tree.

- **Templates plan, they don't move.** A `Template` is a deliberately tiny
  document: one destination pattern per role, from a small discipline-neutral token
  set (`{year} {date} {event_type}/{category} {event}/{collection}/{session}/{project}
  {camera_serial} {orig_name}` — the grouping tokens are aliases resolving to the
  same Event fields, so every persona's routes read naturally). `RoutePreview`
  (`templates.go`) expands those tokens against the real catalog and returns the
  editor's **live consequence preview** — *places N · match no route · auto-
  disambiguated K* (a file is unrouted when its role has no route or a token can't
  be filled; a destination collision is auto-disambiguated so two legitimate files
  compile to two placements). Nothing is ever moved — exceptions are a future
  drag-in-tree, not more knobs. A **starter template set** — Photographer, Musician,
  Filmmaker, General — is seeded like the built-in profiles (present in a fresh
  catalog; re-seeded only when none exist), each carrying its own category
  vocabulary and its own `GroupNoun` (the word it uses for a grouping of files).

## Conflicts — same logical file, different bytes, no source of truth

A sourceless archive's union is the deduped-by-hash union of everything adopted
into it. When two adopted drives carry *the same logical file with different
bytes*, there is no "newer" to prefer — so the disagreement goes to a human.

- **Classification** (`DetectConflicts`, run automatically at `AdoptFolder`) groups
  the union by logical identity — EXIF files by *filename + capture-time*
  (partitioned by camera body serial), the rest by *path/name* — and labels each
  collision:
  - *(a) second shooter* — same name+timestamp, **different** camera body → NOT a
    conflict. Both are legitimate; they're kept and the plan disambiguates their
    destination names. Counted in the ingest report, never queued.
  - *(b) same-meta* — same capture metadata **and** the same body, different hash →
    a **true conflict**.
  - *(c) no-EXIF* — same path/name, nothing to arbitrate, different hash → a **true
    conflict**.
  A RAW original among the disagreeing files raises the alert *"RAW files should
  never legitimately differ — one of these may be corrupted."*

- **The review queue** (`Conflict`, schema v5) lists each true conflict with both
  versions side by side (drive/location, size, mtime, hash prefix, EXIF). Three
  decisions, all of which **retain** the loser (nothing is discarded):
  *mark A canonical* / *mark B canonical* fold the other version into the winner's
  `File.Versions` history; *keep both* leaves them as independent files. A
  `Signature` (collection|key|sorted hashes) makes detection **idempotent** — a
  resolved conflict is never re-opened when the same bytes are re-scanned.

- **The plan is gated on it.** `RoutePreview` sets `Blocked` while any unresolved
  conflict sits in scope (count + one click to the queue). A *keep-both* resolution
  leaves two files that compile to **two** disambiguated placements. Search and the
  Event view badge files that carry retained alternate versions.

## Plans — cold-drive reorganization, authored against snapshots

The keystone (`plans.go`). Everything before it makes drives *knowable while
unplugged* (snapshots), *routable* (templates/events/EXIF), and *trustworthy*
(conflicts). A **Plan** uses all three to author a future file structure against
the snapshots — drives in the shoebox — and then execute it later, one drive at a
time, in any order, over weeks.

- **Content-addressed mapping.** A plan maps every in-scope file **by content
  hash** to a planned destination path (`planFiles` unions the drive snapshots by
  hash; the template routes supply the path, Events/EXIF supply the tokens). Because
  the unit is the hash, a file that lives on several drives is **one** mapping
  entry — copied once, from whichever drive shows up first. Manual **drag
  overrides** (`SetOverride`/`MoveFolder`) win over the template and persist across
  template edits; any edit reverts a compiled plan to draft.

- **The virtual tree** (`planTree`) is browsable entirely from the mapping — no
  disk — so the operator sees the destination structure before a byte moves.
  Files the template can't place land in the **Unrouted** bucket, cleared by
  editing routes, assigning an Event, dragging, or **parking** them.

- **The dry-run compile gate** (`CompilePlan`) refuses unless unrouted = 0 (parked
  excepted) **and** no unresolved conflicts sit in scope. It freezes the hash→path
  `Mapping` (stable against later template edits) and reports totals, per-source-
  drive workload (*"DRIVE-04 owes 5,112 files / 1.9 TB"*), and dedupe savings
  (*"3,100 satisfied by overlap with DRIVE-02"*).

- **Serial-bound, any-order, resumable execution** (`ExecutePlanFromDrive`). Work
  is keyed by the source drive's snapshot; when a known serial with pending work is
  docked, the dock offers *"Execute plan work from this drive."* Each pending file
  the drive holds is copied into its planned path via **copy-then-hash-verify**
  through the destination guard (`AuthorizeDestination`, `copyVerifyNewToRoot`),
  and the source is **re-checked against its snapshot hash as it reads** — a
  mismatch loudly flags *"drive differs from its snapshot"* and skips the file to
  review, never guessed. Every planned path (and source path) must stay inside its
  root, so one with `..`, a leading slash or a drive letter is refused, imported
  plans included; and a file already at a planned path is **never replaced** (the
  no-replace publish refuses it). If it has exactly the planned content (a run
  that placed it and stopped before recording it), it is read and credited, so
  execution still resumes; any other file there is refused. The **first** drive to
  carry a shared hash satisfies it; later drives just **confirm**. Progress lives in
  the persisted `Satisfied` set, so execution resumes mid-drive and across process
  restarts and weeks. `PlanCoverage` reports *"71% · remaining files live on:
  DRIVE-06, DRIVE-09."*

- **Destinations may be partial.** `AdoptDestination` scans an already-populated
  destination root and marks any plan hash already present (by content) as
  satisfied, so a hand-started or interrupted move isn't redone.

- **Completion.** Destination files are recorded as verified copies on the plan's
  destination volume (`recordPlanDestCopies`); the **source drives keep their
  historical copies — never wiped, never modified** (they're only ever `os.Open`ed
  for reading). At 100% the plan closes with a final report.

## Portable exports — the knowledge, hash-keyed

`exports.go` makes the catalog's *knowledge* travel independently of its data.
Everything is keyed by **content hash**, so a copy found anywhere can be matched
back, and an import reconstructs the graph rather than the bytes.

- **Structure Export** (per archive) lists every file's SHA-256, size, role, event,
  capture date, every known physical location (volume serial + path + location name
  + last verified), and its planned path if a plan maps it — as JSON, a CSV twin,
  and a printable Markdown companion ("what should exist and where"). The kit
  generator writes `STRUCTURE-<archive>.{md,json,csv}` into every Recovery Kit.
  `ImportStructure` rebuilds the archive, its events, the volumes/locations, the
  files (hash/role/event/capture), and content-addressed copies — so **search,
  locations, and events answer the same** on a fresh machine.

- **Plan Export** serializes a compiled plan per source-drive **serial** (the
  pending/satisfied work with hashes + destinations, plus the per-serial source file
  list). `ImportPlan` recreates the plan *and the snapshots it needs*, so a
  **different machine can execute the move** — the serial binding makes it safe: a
  drive only advances the plan when its real serial matches.

- **Zero file content.** Exports carry paths and hashes, never bytes. They do list
  file names, folder names, hashes and where copies are, so share them only with people
  who may see those; they can reconstruct the *map*, never the images. The round-trip is
  covered end-to-end (`exports_test.go`): export from one data dir, import into a
  fresh one, and search / locations / plan answers match.

## Dependencies

Small, pure-Go, CGO-free libraries — each earns its place against the
"one static binary, hand-restorable, no service" bargain:

- **`github.com/skip2/go-qrcode`** — QR images for key recovery cards and
  volume-ID labels.
- **`github.com/boombuler/barcode`** — Code128 for volume labels. Pure Go, no
  transitive dependencies, renders to the standard-library `image.Image` we PNG
  ourselves. A printed label that scans back into the catalog is worth one small
  dependency; rolling our own Code128 encoder would be more code and more risk
  than importing a focused, widely-used one.
- **`github.com/zeebo/blake3`** — the catalog-internal content hash (see Hashing).
- **`golang.org/x/sys`** — the native calls behind the destination guard
  (`destauth.go`): on Windows, creating, renaming and discarding a staged file by
  its handle, reading folder ACLs and volume information; on Linux, `renameat`,
  `fstatfs` and `flock`. The standard library has no handle-relative rename or ACL
  reader, and doing these by pathname is exactly what the guard exists to avoid.
- **`golang.org/x/text`** — Unicode normalization (NFC) for comparing file names
  across drives and platforms (`classify.go`). The same accented name can be
  stored as one code point or as a letter plus an accent (macOS writes the second),
  and the standard library has no normalization tables.
- **`modernc.org/sqlite`** — the SQLite catalog engine (`catalogdb*.go`), for
  catalogs of millions of files where one JSON file is too slow to load and too
  costly to rewrite on every change. It is SQLite's C source transpiled to Go,
  so the binary stays static with no CGO; it brings its own C runtime
  (`modernc.org/libc`) and a few small helpers. It is linked into the full build
  only: the launcher-only (`guionly`) build never contains it, which
  `TestGUIOnlyBinary` checks. Since the cutover it holds the live catalog
  (`catalog.db`); `OBELISK_CATALOG_ENGINE=json` keeps a catalog in `catalog.json`.

Everything else — tar, gpg, par2 — is an **external tool** shelled out to, on
purpose (see the custody chain and Recovery Kit): the restore story must not
depend on Obelisk's Go code existing.

## Destination guard

Mirrors, mirror-mode "back up changes", plan execution and restores write through
`Store.AuthorizeDestination` (`destauth.go`) rather than the older pathname check,
`AssertOutsideSources`. Package and span writes, seal sidecars, BagIt and
structure exports, the Recovery Kit, escrow bundles and app-backup exports use it
through an output folder (`outfolder.go`):

1. **Decide on the folder actually opened.** The destination is opened (missing
   folders are created one component at a time), its real location is read back
   from the open handle, and it is refused when it is, is inside, or contains a
   registered source. Aliases resolve to the same answer as the real path.
2. **Write only through that handle.** Every file is created as an exclusively
   owned staging object in its final folder, verified through the same handle,
   then renamed into place relative to the authorized folder. A failed rename
   never deletes the existing file. Before every write the destination is
   re-read: if it is no longer the same folder (volume and file ID at its path)
   or its real permissions, or those of a folder above it, changed, the write is
   refused with `DestinationChangedError`, and the mirror or back-up-changes job
   stops at once with that reason: nothing more is written and nothing more is
   recorded. Copies made before the change are not recorded (if it is found only
   while writing the two inventory files at the end, the copies, and for a
   back-up-changes run its history entry, are already recorded together, and the
   inventory files may be missing or only partly updated). The next check asks
   again.
   Each parent folder is re-checked too.
3. **Platform policy.** The folder and its ancestors must be on an accepted
   filesystem and, where it keeps permissions, changeable only by this user and
   the system. The check is read-only. A missing destination comes back as
   "create": nothing is made until the user confirms Create for that exact
   folder (`CreateDestination`), and then its real permissions, not a prediction
   of them, are what the user is asked about. Creating a folder that would be a
   registered source's own path, or one beneath it, is refused before anything
   is made. Three cases need the user's choice before anything is written
   (`destchoice.go`): a folder Authenticated Users or Users can change through
   an inherited grant, a drive root with Windows' default "create folders"
   grant, and an exFAT or FAT drive. The choices are Make this folder private (removes those groups from
   that one folder's permissions, by handle, after showing the exact change),
   Use it anyway (typed `Continue`, recorded against the destination folder's
   own volume and file ID with a digest of its real owner and permissions and
   those of every folder up to the drive root, and asked again when the folder
   is replaced or any of that changes; a choice covers no other folder,
   including new folders made inside it), or Pick another folder. Grants to Everyone,
   Guests, Anonymous Logon or any other account, or set explicitly on the folder,
   refuse. A Docker overlay is refused; macOS and BSD are refused for now.
4. **Offline sources.** Source folders record the volume they were seen on. A
   source whose drive is not attached blocks only a destination on that volume, or,
   with no recorded volume, only a destination whose path could be its path.

The guard does not establish *which medium* a folder is on and does not confine
the external helpers (tar, gpg, par2). Folders those helpers or other path-based
writers use (staging, the escrow cache, keystores, the auto-export folder), and
docked drives, are held to its source check by real location
(`CheckOutsideSources`; `CheckFileOutsideSources` for keystore files). Where the
guard is not available (macOS, the BSDs), an output folder is checked by real
location and by identity, then written through a handle. No writer uses
`AssertOutsideSources`.

## Request/job lifecycle

```
browser --HTTP--> main.go handler --> runJob(app, kind, label, fn)
                                          |  spawns a goroutine, returns a Job id
                                          v
                                    App method (BuildChunk / WriteChunk / …)
                                          |  progress(f, msg) updates the Job
                                          v
                                    Store methods --> atomic save to catalog.json
browser <--poll GET /api/jobs-- Job status (RUNNING/COMPLETED/FAILED)
```

Read-only calls (config, search, volume/drift reads) return synchronously;
anything long (scan, build, write, span-write, verify campaign, reconcile,
recovery kit) is a Job so the UI stays responsive and survives navigation.

## System folder dialog

`syspicker*.go` opens the operating system's folder (or file) dialog on the computer
that runs Obelisk, for the Browse… buttons. `GET /api/system-picker` says whether it
is available; `POST /api/system-picker/folder` and `/file` open it and return
`chosen` with a path, or `cancelled`. Both use one rule (`pickerVerdict`). When it
says no, or a dialog cannot be shown (503, "unavailable"), the page keeps the list
(`GET /api/browse`), so Docker and a browser on another computer are unchanged.

Available only when all of these hold: the request comes over loopback with no proxy
header; Obelisk listens on loopback only; it is not in a container; it is not WSL or
an SSH login; a desktop session can show a window (on Windows, the process's window
station is the visible one, which a service is not); and a dialog program exists.

Limits. An SSH port-forward (`ssh -L`) or a local reverse proxy that adds no header
reaches Obelisk from 127.0.0.1, so the request looks local although the person is not
at this machine; the dialog then opens on the machine running Obelisk, and Obelisk
cannot tell. The dialog only chooses a path and changes nothing. If Obelisk is killed hard (no chance to close the dialog), the dialog stays open until someone closes it. A browser may drop a
request that stays silent for some minutes, which closes the dialog (it counts as
cancelled). macOS has no cheap test for a window session; an SSH login is refused.

Rules. It is a POST, so it has the same sign-in, `X-Requested-By` and Origin checks as
every other POST route. One dialog at a time: a second request gets 409. The dialog
closes when the request goes away or Obelisk stops. No text from a request reaches a
shell or script: the start folder is passed only as data, only after it is checked
to be an existing absolute folder, and the title is fixed. The page blocks itself with
a small "Choose a folder in the window that opened" modal (Cancel drops the request)
and gives the answer only to the form that asked.

Helper programs (the only ones started for this, always through
`helperCommandContext`: the minimal environment, a bounded read of their output, and
`WaitDelay` 2 s after a kill; they get the display variables and nothing else extra):

- Windows: a child copy of Obelisk, `obelisk.exe --system-dialog-child`, with no
  console window. The dialog (`IFileOpenDialog` through COM, no cgo) runs there, so a
  crash in a shell extension cannot end the server. The request (kind and start
  folder) goes in on stdin as one JSON object; one JSON line comes back on stdout.
  `main` handles this argument before it touches a data folder, lock, config,
  listener or log; it refuses any other command line, is not a flag and is not in
  the help text. Cancel kills the child and waits for it. A child that crashes,
  prints rubbish or ends without an answer means "not available".
- macOS: `/usr/bin/osascript` with a fixed script; the start folder is a script
  argument, never script text.
- Linux: `zenity`, else `kdialog`, with fixed options and the start folder as one
  argument (always an absolute path). Exit 1 is "cancelled" unless stderr names a
  display or start-up error, or the program ended within 300 ms with text on stderr.

## Name compatibility (Mnemosyne → Obelisk)

The project was renamed from **Mnemosyne** to **Obelisk**. The core promise is that
Obelisk reads every byte Mnemosyne ever wrote, forever. New writes use the Obelisk
name; the pre-rename markers below are **accepted on read permanently**. They are
load-bearing compatibility, not dead code — **do not "clean them up."** Each has an
integration test in `rename_compat_test.go` that pins the behavior.

| What | New (written now) | Legacy (accepted on read forever) | Where |
|---|---|---|---|
| Data directory | `~/.obelisk` | `~/.mnemo` (silent read fallback; one-time verified **copy** offered, never a move) | `defaultDataDir`, `migrate.go` |
| Keystore marker | `"obelisk_keystore": 1` | `"mnemosyne_keystore": 1` | `keystoreFile` (pipeline.go) |
| Package manifest marker | `"obelisk_package": 1` | `"mnemosyne_chunk": 1` (never validated on read — extra keys ignored) | `writeManifest` (pipeline.go) |
| Media sidecar folders | `OBELISK_DOCK/`, `OBELISK_SEAL/` | `MNEMOSYNE_DOCK/`, `MNEMOSYNE_SEAL/` (regenerated under the new name only when the tool next WRITES that medium; adopted/read-only media keep theirs, valid forever) | `dockSidecarDir(Legacy)`, `sealSidecarDir(Legacy)` |
| App-backup format | `"obelisk-appbackup"` | `"mnemosyne-appbackup"` | `verifyAppBackup` (appbackup.go) |
| Structure export format | `"obelisk-structure"` | `"mnemosyne-structure"` | `importStructure` (exports.go) |
| Plan export format | `"obelisk-plan"` | `"mnemosyne-plan"` | `importPlan` (exports.go) |
| Export version field | `"mnemosyne_version"` JSON tag kept as-is (a persisted contract field; renaming it would break round-trips) | same | `StructureExport` / `PlanExport` |
| UI CSRF handshake header | `X-Requested-By: obelisk-ui` | `X-Requested-By: mnemosyne-ui` (so a stale cached UI can't lock itself out) | `apiGuard` (main.go) |
| Auth-token env var | `OBELISK_AUTH_TOKEN` | `MNEMO_AUTH_TOKEN` | `main()` |

Historical documents are never rewritten and never required to change: already-written
`RESTORE.txt` files, escrow bundles, and typable key sheets carry whatever name was
current when they were made, and remain valid forever. Legacy plaintext `*.tar.gpg`
payloads keep verifying and restoring through the existing fallback. Persisted
**catalog** JSON field names were **not** renamed at all; `schema_version` and the
migration registry are untouched by the rename.
