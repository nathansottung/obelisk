# Database audit — the catalog, its copies, its privacy and its growth

Scope: `main` at `dd271ca`, plus the open PR heads `pr/45`…`pr/70`. This is a
read-only review. No code, test or fixture was changed, and no test was run.
Every claim cites `file:line` or a test name. Line numbers are on `main` unless a
PR is named. Where a point is an inference and not a proven fact, it says so.

PRs that touch the catalog's shape or its copies:

| PR | What it changes for the catalog | Schema bump? |
|---|---|---|
| #45 | Adds `name`, `purpose`, `package_id`, `proven_at`, `proofs` to `KeyMeta` (`git show pr/45:store.go`, the `KeyMeta` struct) | No. `currentSchemaVersion` stays 9 and `catalogDBSchemaVersion` stays 2. See §6. |
| #64 | Plan only: "full catalog on each synced drive" (`pr/64:docs/scope/product-plan.md:33-45`) | — |
| #67 | Order of an event delete vs. its file clear (`pr/67` diff of `store.go`) | No |
| #69, #70 | `obelisk recover-catalog`: installs a portable export into a new data folder (`pr/70:catalog_recover.go:17-83`) | No |

No other PR in 45–70 touches `catalogdb*`, `store*`, `schema*`, `migrate.go`,
`appbackup.go` or `testdata/frozen` (checked with `git diff --name-only origin/main...pr/N`).

---

## 1. Engines and files

### Which engine runs

- Two engines. The SQLite catalog (`catalog.db`) is the default. `catalog.json` is the older engine.
- The choice is `OBELISK_CATALOG_ENGINE` (`store.go:1377`). Unset or `sqlite` gives the database; `json` keeps `catalog.json`; any other value is refused before anything is created (`store.go:1381-1397`, `store.go:1471-1474`).
- The launcher-only build (`-tags guionly`) has no database engine, so unset means `json` there (`store.go:1386-1390`).
- Test: `TestCatalogEngine_TheDatabaseIsTheDefault` (`catalog_upgrade_test.go:276`).
- First start on the database engine with only a `catalog.json` moves it in as a visible job (`catalog_upgrade.go:5-20`, `catalogdb_store.go:64-76`).
- Stale comment: `catalogdb.go:6-7` still says "Nothing in the app uses it yet: catalog.json stays the live catalog". That has been false since the S9 cutover (`docs/STATUS.md:28`).

### Driver, pragmas and connections

- Driver: `modernc.org/sqlite`, pure Go, no CGO (`catalogdb.go:9-10`, `catalogdb.go:45`).
- Journal: WAL, checked after it is set; a filesystem that cannot hold WAL is refused (`catalogdb.go:332-341`).
- Writer pragmas: `cache_size(-65536)` (64 MB), `foreign_keys(1)`, `recursive_triggers(1)`, `synchronous(FULL)` (`catalogdb.go:67`). Every connection gets `busy_timeout(10000)` (`catalogdb.go:96`).
- One writer connection, every write an immediate transaction (`catalogdb.go:173-181`, `catalogdb.go:380-393`).
- A read pool of 4 (`catalogdb.go:70`) opened with `mode=ro` and `query_only(1)` (`catalogdb.go:107-118`).
- Close folds the WAL in with `wal_checkpoint(TRUNCATE)` (`catalogdb.go:409-424`).
- All tables are `STRICT` (`catalogdb_schema.go:8`).
- A data folder on a network filesystem is refused (Windows: `catalogdb_fs_windows.go:17-48`; Linux: `catalogdb_fs_linux.go`; test `TestCatalogDB_NetworkFilesystemDecision`, `catalogdb_open_test.go:417`).
- A path containing `?` is refused, as the driver splits the DSN there (`catalogdb.go:124-126`).

### Locking

- `obelisk.owner`: an OS lock on its first byte marks the one process that owns the data folder. The owner's PID and start time are written at byte 64 (`dataowner.go:39-44`, `dataowner.go:137-160`). Mode `0o600` (`dataowner.go:140`).
- `catalog.db.move-lock`: held while `catalog.json` moves into the database (`catalogdb_migrate.go:69`, `catalogdb_migrate.go:316-334`). Mode `0o644`.
- Lock calls: `flock(LOCK_EX|LOCK_NB)` on Linux and macOS (`catalogdb_lock_unix.go:18-20`); `LockFileEx` exclusive, fail-immediately on Windows (`catalogdb_lock_windows.go:20-23`); no lock on other platforms (`catalogdb_lock_other.go:9`).

### Files in the data folder

Default folder: `~/.obelisk`, or `~/.mnemo` in one fallback case (`main.go:323-341`, see §6).
The data folder itself is made `0o755` (`store.go:1498`).

| File | Engine | What it is | Mode as written | Cited |
|---|---|---|---|---|
| `catalog.db` | SQLite | The catalog | Not set by Obelisk. SQLite creates it (`createCatalogDBFile` opens it through the driver and sets no mode). SQLite's default is `0644` less the umask; on Windows it inherits the folder's ACL. | `catalogdb.go:212-245` |
| `catalog.db-wal`, `catalog.db-shm` | SQLite | WAL and shared memory, while open | As above | `catalogdb.go:406-408` |
| `catalog.db.bak-YYYYMMDD` | SQLite | Daily backup | `0o644` | `catalogdb_backup.go:32`, `catalogdb_backup.go:76` |
| `catalog.db.bak-YYYYMMDD.stage-*` | SQLite | A daily backup being written; shown as a leftover if a crash leaves it | `0o644` | `catalogdb_backup.go:35`, `catalogdb_backup.go:341-345` |
| `catalog.db.pre-schema-v1-<time>` | SQLite | Copy made before the v1→v2 upgrade | SQLite default | `catalogdb_copy_values.go:211-237` |
| `catalog.db.creating-*`, `catalog.db.migrating-*`, `catalog.db.restore-*`, `catalog.db.export-*` | SQLite | Short-lived staging copies | `0o644` or SQLite default | `catalogdb.go:213`, `catalogdb_migrate.go:67`, `catalogdb_backup.go:358-361`, `catalog_export.go:86` |
| `catalog.json` | both | JSON engine: the catalog. SQLite engine after the move: a stub with `schema_version` 1000 and a note | `0o644` | `store.go:1899`, `catalogdb_migrate.go:52-63`, `catalogdb_migrate.go:839-856` |
| `catalog.json.pre-sqlite-v<N>-<time>` | SQLite | The exact `catalog.json` bytes the move replaced. Never pruned (no reference in `retention.go`, `scratch.go`, `leftovers.go`) | `0o644` | `catalogdb_migrate.go:68`, `catalogdb_migrate.go:815-835` |
| `catalog.json.bak-YYYYMMDD` | JSON | Daily backup, newest 14 kept | `0o644` | `store.go:2069-2100` |
| `catalog.json.pre-schema-v<N>-<time>` | JSON | Exact bytes before a schema migration. Never pruned | `0o644` | `store.go:1749-1756` |
| `jobs.json` | JSON (and read once by SQLite) | The job board. On the SQLite engine it is moved into the `job` table once and never changed | `0o644` | `store.go:4130`, `docs/ARCHITECTURE.md:531-536` |
| `config.json` | both | Settings, including `auth_token` | Owner-only (ACL on Windows) | `config.go:350-353`, `pipeline.go:65`, test `TestSecretFiles_AreOwnerOnly` |
| `formats.json` | both | Format-registry overrides | — | `appbackup.go:173-175` |
| `scans/scan-*.json.gz` | both | Each drive scan's full file list | `0o600`, folder `0o700` | `scanhistory.go:107-111` |
| `compares/compare-*.json.gz` | both | Each comparison's per-file results | `0o600`, folder `0o700` | `compare.go:246-250` |
| `pre-restore-<stamp>/` | both | Copy of catalog, settings, jobs and every keystore before a restore. Never pruned | Folder `0o700`, files `0o600` | `appbackup.go:700-712`, `appbackup.go:976-1045` |
| `keystores/` | both | Keystore files (secrets) | Owner-only | `appbackup.go:786` |
| `obelisk.owner`, `catalog.db.move-lock` | both / SQLite | Locks (above) | `0o600` / `0o644` | above |

---

## 2. Every table and field

The SQLite schema has **37 tables**. That is `meta`, 24 tables in `catalogDBSchemaV1`
(`catalogdb_schema.go:51-274`) and 12 "doc" tables (`catalogdb_schema.go:28-41`,
DDL `catalogdb_schema.go:277`). SQLite adds `sqlite_sequence` for the 10
AUTOINCREMENT tables (`catalogdb_schema.go:45-49`). Schema v2 adds 14 columns
(`catalogdb_copy_values.go:21-36`).

Conventions (`catalogdb_schema.go:7-24`):

- Times are `ANY`: Unix nanoseconds in UTC, or RFC 3339 text when out of range. A zero time is NULL.
- Hashes the catalog looks files up by are 32-byte BLOBs. Other hashes are hex TEXT.
- Booleans are INTEGER 0/1 (`catalogdb_rows.go:65-79`).
- "JSON" below means a TEXT column holding a JSON-encoded Go value (`catalogdb_rows.go:80-96`, read by `jget` `catalogdb_rows.go:192-198`).
- Records keep their catalog ID as the primary key, plus `ord` for their place in the catalog.
- Cross-record references are indexed but not foreign keys. A parent's own rows are foreign keys with `ON DELETE CASCADE`.

The generic row writer is `rowWriter.exec` (`catalogdb_rows.go:306-324`). The insert
statement for each table is at `catalogdb_rows.go:211-233`. The whole-catalog
reader is `exportCatalogTables` (`catalogdb_rows.go:893-1471`). The store writes
only records that changed, by unit hash (`catalogdb_store.go:6-15`,
`catalogdb_rows.go:720-820`).

### meta

`key TEXT PRIMARY KEY, value TEXT` (`catalogdb.go:346`).

| key | Stores | Written | Read |
|---|---|---|---|
| `format` | `obelisk-catalog` | `catalogdb.go:360-369` | `catalogdb.go:298-316` |
| `schema_version` | `2` today | `catalogdb.go:362`, `catalogdb_copy_values.go:101` | `catalogdb.go:317-326`, `catalogdb_copy_values.go:47` |
| `created_at`, `created_by` | Creation time and app version | `catalogdb.go:363-364` | — |
| `source_sha256`, `source_schema_version`, `source_bytes`, `imported_at` | Where an imported catalog came from | `catalogdb_migrate.go:408-417` | — |
| `next_id` | JSON `map[string]int` ID counters | `catalogdb_rows.go:638-651`, `catalogdb_rows.go:815-820` | `catalogdb_rows.go:915-919` |
| `reference` | JSON `ReferenceMark` (`compare.go:29-32`) | same | `catalogdb_rows.go:920-924` |
| `job_next`, `jobs_moved` | Job board counter; when `jobs.json` was moved in | `catalogdb_jobs.go:70`, `store_jobs.go:34-37` | `catalogdb_jobs.go:99-108` |

### collection — an Archive (`Collection`, `store.go:108-128`)

| Column | Type | Stores |
|---|---|---|
| id | INTEGER PK AUTOINCREMENT | Archive ID |
| ord | INTEGER | Place in catalog |
| name | TEXT | Archive name (user text) |
| created_at | ANY | Created |
| kind | TEXT | SOURCED or SOURCELESS |
| integrity | TEXT, JSON | `*Integrity` (`integrity.go:21`) |
| retired, retire_hidden | INTEGER | Retire tiers |
| retired_at | ANY | When retired |

Written `catalogdb_rows.go:326-330`. Read `catalogdb_rows.go:937`.

### folder — a source folder (`Folder`, `store.go:137-145`)

Columns: `id`, `ord`, `collection_id`, `path` (the **full absolute source path**), `volume_id` (TEXT: the OS volume ID the folder was on). Index `folder_collection`.
Written `catalogdb_rows.go:332-334`. Read `catalogdb_rows.go:950`.

### file — one source file (`File`, `store.go:147-182`)

| Column | Type | Stores |
|---|---|---|
| id | INTEGER PK AUTOINCREMENT | File ID |
| ord | INTEGER | Place in catalog |
| collection_id, folder_id | INTEGER | Archive and source folder |
| rel_path | TEXT | **Path under the source folder, including the file name** |
| size_bytes | INTEGER | Size |
| hash_alg | TEXT | `SHA256` |
| sha256 | BLOB(32) | SHA-256 of the content |
| blake3 | BLOB(32) | BLAKE3 (catalog-only) |
| mtime, first_seen, shot_at | ANY | Modified time, first seen, EXIF capture time |
| role | TEXT | ORIGINALS, DELIVERABLES, … |
| camera_serial | TEXT | **EXIF camera body serial** |
| event_id | INTEGER | Event membership |

Eight indexes (`catalogdb_schema.go:73-82`): `file_path`, `file_collection_path`,
`file_ord`, `file_collection_ord`, `file_sha256`, `file_blake3`, `file_event`
(partial), `file_collection_size`.
Written: insert `catalogdb_rows.go:337-344`; update `catalogdb_files.go:384-410`; event set/clear `catalogdb_files.go:454`, `catalogdb_files.go:469`.
Read: `catalogdb_files.go:205` (pages), `catalogdb_files.go:345`, `catalogdb_files.go:439`, `catalogdb_files.go:481`; export `catalogdb_rows.go:960`.
On this engine files live only in the table, never in memory (`store.go:1416-1426`).

### file_version — a superseded version (`FileVersion`, `store.go:189-196`)

Columns: `file_id` (FK cascade), `seq`, `sha256` BLOB, `hash_alg`, `size_bytes`, `mtime`, `first_seen`, `superseded_at`. PK `(file_id, seq)`, WITHOUT ROWID. Index `file_version_sha256`.
Written `catalogdb_rows.go:345-350`, `catalogdb_files.go:411-425` (delete-and-rewrite on every file update). Read `catalogdb_files.go:61`, `:144`, `:288`, `:415`; export `catalogdb_rows.go:976`.

### chunk — a Package (`Chunk`, `store.go:206-253`)

| Column | Type | Stores |
|---|---|---|
| id, ord, collection_id | INTEGER | IDs |
| name | TEXT | Package name |
| status, media_kind | TEXT | State; medium kind |
| target_bytes, data_bytes, enc_bytes, file_count | INTEGER | Sizes and count |
| src_root | TEXT | **Source root path** |
| hash_alg, tar_hash, enc_hash | TEXT | Hashes (hex) |
| encrypted | INTEGER | Encrypted or not |
| key_ref | TEXT | Key reference (not the key) |
| private_manifest | INTEGER | Private media: no plaintext listing on the medium |
| par2 | INTEGER | par2 redundancy % |
| staged_dir | TEXT | **Staging folder path** (holds the plaintext manifest, see §3) |
| written_dest | TEXT | **Last write destination path** |
| verify_ok | INTEGER | Last verify |
| error | TEXT | Last error text |
| sidecars | TEXT, JSON | `map[string]string` sidecar → SHA-256 |
| mirror_root | TEXT | Folder a mirror covers |
| build_timings | TEXT, JSON | `map[string]float64` seconds per stage |
| build_verified | TEXT, JSON | `*BuildVerified` (`store.go:458-468`) |
| ring_stats | TEXT, JSON | `*RingStats` (`writer.go:23-32`), last write only |
| build_warnings | TEXT, JSON | `[]string` |
| spanned, adopted, mirror, listing_unknown | INTEGER | Flags |
| created_at, written_at, verified_at | ANY | Times |

Indexes `chunk_collection`, `chunk_status`.
Written: `catalogdb_rows.go:356-366` (columns), header update or insert `catalogdb_rows.go:370-398`, full insert `catalogdb_rows.go:400-431`. Read `catalogdb_rows.go:1001`.
Each header write deletes and rewrites all of the package's `copy`, `segment` and `verify_event` rows (`catalogdb_rows.go:392-397`).

### chunk_file — a package's file list (`ChunkFileRef`, `store.go:198-204`)

Columns: `chunk_id` (FK cascade), `list` (0 = listing, 1 = files a later scan could not read), `ord`, `file_id`, `rel_path`, `size_bytes`, `sha256` (NULL when equal to the file's own value; zero-length BLOB for an empty hash), `sample_sha256` (level-C baseline). PK `(chunk_id, list, ord)`, WITHOUT ROWID. Indexes `chunk_file_file`, partial `chunk_file_sha256`.
Two triggers copy the file's path, size and hash into the listing before the file row changes or is deleted, so a listing keeps what the package was built from (`catalogdb_schema.go:120-138`; tests `TestCatalogDB_ListingsKeepTheirValuesWhenTheFileChanges`, `…WhenTheFileIsReplaced`, `catalogdb_migrate_test.go:742`, `:786`).
Written `catalogdb_rows.go:407-428`, `catalogdb_chunks.go:80-128`. Read `catalogdb_chunks.go:21`, `:114`, `:187`; export `catalogdb_rows.go:1039`.

### copy — one physical copy of a package (`Copy`, `store.go:393-456`)

| Column | Type | Stores |
|---|---|---|
| chunk_id (FK), ord | INTEGER | PK |
| volume_id | INTEGER | Volume |
| path | TEXT | **Path on the medium** |
| written_at, last_verified_at, last_check_at | ANY | Times |
| verify_ok, last_check_ok | INTEGER | Results |
| last_check_level | TEXT | A, B or C |
| superseded | INTEGER | Kept for history only |
| key_ref, payload_hash, tar_hash | TEXT | v2: what this copy was written with |
| sidecars | TEXT, JSON | v2: `map[string]string` |
| segments | TEXT, JSON | v2: `[]Segment` (tapes of a spanned copy) |
| repairable | INTEGER | v2: par2 can repair it |
| copy_id | TEXT | v2: ID in the copy's ID file on the medium |
| unidentified | TEXT | v2: why it has no credit yet |
| conflict, conflict_recorded, kept | TEXT, JSON | v2: `*CopyLocation` (`copy_id.go:46-51`: volume, **path, drive serial, partition**) |
| set_aside | TEXT, JSON | v2: `[]CopyLocation` |

Index `copy_volume`. Written `catalogdb_rows.go:434-441`. Read `catalogdb_rows.go:1085`.

### segment — one tape of a spanned package (`Segment`, `store.go:265-279`)

Columns: `chunk_id` (FK), `ord`, `idx`, `bytes`, `hash`, `status`, `dest` (**mount path**), `volume_id`, `par2`; v2 adds `copy_id`, `replaced`. Index `segment_volume`.
Written `catalogdb_rows.go:443-447`. Read `catalogdb_rows.go:1124`.

### verify_event — append-only check log (`VerifyEvent`, `store.go:740-750`)

Columns: `chunk_id` (FK), `seq`, `at`, `ok`, `path` (**path checked**), `note`, `level`, `advisory`. Index `verify_event_at`.
There is no `volume_id` or `copy_id` column; the copy is known only by `path`.
Written `catalogdb_rows.go:449-453`. Read `catalogdb_rows.go:1140`.

### volume — a drive, tape or disc (`Volume`, `store.go:295-347`)

| Column | Type | Stores |
|---|---|---|
| id, ord | INTEGER | IDs |
| label, barcode | TEXT | **Label; barcode** |
| kind | TEXT | TAPE, HDD, … |
| location | TEXT | **Legacy free-text location** |
| location_id, offsite | INTEGER | Location link; legacy flag |
| notes | TEXT | **User notes** |
| created_at | ANY | Created |
| serial, model | TEXT | **Drive serial and model** |
| device_size | INTEGER | Capacity |
| device_note | TEXT | e.g. a USB bridge caveat |
| device_at | ANY | When identity was read |
| partition_id | TEXT | **Volume GUID / partition UUID** |
| sealed, sealed_at | INTEGER, ANY | Seal state |
| drive_encrypted | INTEGER | Hardware encryption was set |
| drive_enc_note | TEXT | **Where the drive key lives** (user text) |

Indexes `volume_identity`, `volume_barcode`. Written `catalogdb_rows.go:458-476`. Read `catalogdb_rows.go:1162`.

### smart_snapshot and finalization (JSON child tables of volume)

- `smart_snapshot(volume_id FK, seq, doc)`: `doc` is JSON `SmartSnapshot` (`store.go:368-386`), including the OS device path. Written `catalogdb_rows.go:466-470`. Read `catalogdb_rows.go:1183`.
- `finalization(volume_id FK, seq, doc)`: `doc` is JSON `Finalization` (`store.go:349-362`): who sealed, a typed force reason, overrides. Written `catalogdb_rows.go:471-475`. Read `catalogdb_rows.go:1202`.

### location — a physical place (`Location`, `store.go:287-293`)

Columns: `id`, `ord`, `name` (**e.g. a relative's house**), `offsite`, `notes`, `created_at`.
Written `catalogdb_rows.go:479-481`. Read `catalogdb_rows.go:1221`.

### volume_snapshot — what a drive held at its last scan (`VolumeSnapshot`, `store.go:552-581`)

Columns: `volume_id` PK, `ord`, `captured_at`, `session_id`, `label`, `serial`, `model`, `device_size`, `location_id`, `smart` (JSON `*SmartSnapshot`), `total_files`, `total_bytes`, `unreadable`, `root` (**folder scanned**), `scan`, `unreadable_folders`, `unreadable_files`, `skipped_folders` (each JSON `[]ScanGap`, `store.go:532-535`: **path and reason**), `role_files`, `role_bytes` (JSON maps).
Written `catalogdb_rows.go:484-504`, `catalogdb_drives.go:27-41`. Read `catalogdb_rows.go:1237`.

### snap_file — every file on a scanned drive (`SnapFile`, `store.go:518-528`)

Columns: `volume_id` (FK), `ord`, `rel_path` (**every path on the drive**, not just archived ones), `size_bytes`, `mtime`, `sha256`, `blake3`, `role`, `critical`, `shot_at`, `camera_serial`. Indexes `snap_file_path`, `snap_file_sha256`.
Written `catalogdb_rows.go:506-516`. Read `catalogdb_drives.go:37`, `:48`; export `catalogdb_rows.go:1264`.

### scan — one drive scan (`ScanRecord`, `scanhistory.go:27-42`)

Columns: `id`, `ord`, `volume_id`, `at`, `session_id`, `root`, `label`, `serial`, `scan`, `total_files`, `total_bytes`, `unreadable_folders`, `unreadable_files`, `skipped_folders` (counts), `file_list` (file name in `scans/`), `file_list_sha256`. Index `scan_volume`.
The file list itself is a gzip JSON file outside the database (`scanhistory.go:1-7`).
Written `catalogdb_rows.go:518-522`. Read `catalogdb_rows.go:1283`.

### compare_run — a saved comparison (`CompareRun`, `compare.go:44-63`)

Columns: `id`, `ord`, `at`, `ref_scan_id`, `ref_volume_id`, `ref_archive_id`, `ref_label`, `ref_complete`, `ref_root`, `other_scan_id`, `other_volume_id`, `other_label`, `other_complete`, `other_root`, `counts` (JSON `map[string]int`), `total`, `result_file`, `result_sha256`. Index `compare_run_at`.
Written `catalogdb_rows.go:524-529`. Read `catalogdb_rows.go:1300`.

### event — a named happening (`Event`, `store.go:588-600`)

Columns: `id`, `ord`, `name` (**e.g. "Smith wedding"**), `event_type`, `year`, `capture_start`, `capture_end`, `notes`, `collection_id`, `folder_hint` (**folder name it came from**), `source`, `created_at`. Index `event_capture`.
Written `catalogdb_rows.go:531-537`. Read `catalogdb_rows.go:1316`.

### audit — the audit log (`Audit`, `store.go:847-851`)

Columns: `id` PK, `at`, `action`, `detail` (free text). Index `audit_at`.
On this engine the log lives only here (`store.go:2140-2150`). Entries are queued and inserted at commit (`catalogdb_jobs.go:39-58`). Import path `catalogdb_rows.go:539-541`.
Read: newest `catalogdb_jobs.go:122`; export `catalogdb_rows.go:1332`.
There are 105 `Log(`/`auditLocked(` call sites outside tests. Many put paths in `detail`, e.g. `adopt.go:376` (mount path), `appbackup.go:949` (backup folder).

### job — the job board (`Job`, `store.go:774-831`)

`job(id INTEGER PK, doc TEXT)`: `doc` is the whole `Job` as JSON (`catalogdb_schema.go:242-243`, `store_jobs.go:24-49`). The JSON holds `label`, `result` (free-form map), `artifacts` (`Artifact`, `store.go:836-845`, with paths), `persist_error`, and live rate fields.
Job labels carry paths: e.g. `"Scan "+root` (`main.go:1192`), `"Write "+c.Name+" → "+dest` (`main.go:2366`), `"Recovery Kit → "+out` (`main.go:2633`).
Written `catalogdb_jobs.go:60-73`. Read `catalogdb_jobs.go:84`.

### plan and plan_entry (`Plan`, `store.go:678-706`)

- `plan`: `id`, `ord`, `name`, `archive_ids` (JSON `[]int`), `scope_prefix` (**path**), `template_id`, `destination_root` (**path**), `status`, `dest_volume_id`, `created_at`, `compiled_at`, `closed_at`. Written `catalogdb_rows.go:544-560`. Read `catalogdb_rows.go:1347`.
- `plan_entry(plan_id FK, sha256 BLOB, override TEXT, parked INTEGER, mapped TEXT, satisfied INTEGER)`: one row per hash. `override` and `mapped` are **planned paths**. Written `catalogdb_rows.go:562-578`, `catalogdb_drives.go:121-196`. Read `catalogdb_drives.go:74`, `:110`; export `catalogdb_rows.go:1364`.

### drift_report and drift_item (`DriftReport`, `store.go:923-933`; `DriftItem`, `store.go:892-908`)

- `drift_report`: `collection_id` PK, `ord`, `at`, `counts`, `info_counts` (JSON maps), `by_ext` (JSON `[]ExtDrift`), `unread` (JSON `[]string`, **paths**, at most 200: `drift.go:154-157`). Written `catalogdb_rows.go:583-600`. Read `catalogdb_rows.go:1407`.
- `drift_item`: `collection_id` (FK), `seq`, `state`, `path`, `ext`, `hash`, `moved_from`, `chunk`, `volumes` (JSON `[]string` "LABEL (location)"), `needs_backup`, `informational`, `file_id`, `prior_hash`, `prior_version`. Written `catalogdb_rows.go:602-612`, `catalogdb_drives.go:200-215`. Read `catalogdb_drives.go:220`; export `catalogdb_rows.go:1433`.

### The 12 doc tables

Each is `(ord INTEGER PRIMARY KEY, doc TEXT)`; `doc` is one record as JSON
(`catalogdb_schema.go:277`). Written `catalogdb_rows.go:616-635` via
`catalogdb_rows.go:805-812`. Read `catalogdb_rows.go:1454-1468`.

| Table | catalog field | Struct |
|---|---|---|
| key_meta | Keys | `KeyMeta` (`store.go:767-772`): `key_ref`, `fingerprint`, `note`, `created_at`. PR #45 adds `name`, `purpose`, `package_id`, `proven_at`, `proofs` |
| burn_queue | BurnQueues | `BurnQueue` (`burner.go:28-34`) |
| dock_session | DockSessions | `DockSession` (`store.go:502-510`), drives with serial, label, mount letter, sidecar path |
| template | Templates | `Template` (`store.go:609-630`) |
| tape_check | TapeChecks | `TapeHealth` (`store.go:720-735`), drive serial, device path |
| profile | Profiles | `Profile` (`profiles.go:30-40`) |
| assignment | Assignments | `Assignment` (`profiles.go:45-49`), folder path |
| protection_summary | Protection | `ProtectionSummary` (`profiles.go:356-360`) |
| conflict | Conflicts | `Conflict` (`store.go:646-661`), rel path |
| quarantine_entry | Quarantine | `QuarantineEntry` (`quarantine.go:67-81`), root and original path |
| backup_session | BackupSessions | `BackupSession` (`store.go:858-877`), dest path, kept versions with paths |
| destination_choice | DestinationChoices | `DestinationChoice` (`destchoice.go:40-50`): volume serial, folder file ID, path, ACL fingerprint, findings |

### The catalog.json document

`catalog` struct, `store.go:1183-1243`. Top-level keys and their Go types:

| JSON key | Go field / type | SQLite home |
|---|---|---|
| `schema_version` | `int` (must stay first) | `meta.schema_version` is the *database* schema; the JSON version is stamped back on export (`catalogdb_rows.go:894`) |
| `next_id` | `map[string]int` | `meta.next_id` and `sqlite_sequence` (`catalogdb_rows.go:679-692`) |
| `collections` | `[]*Collection` | collection |
| `folders` | `[]*Folder` | folder |
| `files` | `[]*File` (with `versions`) | file, file_version |
| `chunks` | `[]*Chunk` (with `files`, `unknown_files`, `copies`, `segments`, `verify_events`) | chunk, chunk_file (list 0/1), copy, segment, verify_event |
| `keys` | `[]*KeyMeta` | key_meta |
| `burn_queues` | `[]*BurnQueue` | burn_queue |
| `volumes` | `[]*Volume` (with `smart_history`, `finalizations`) | volume, smart_snapshot, finalization |
| `locations` | `[]*Location` | location |
| `drift` | `[]*DriftReport` (with `items`) | drift_report, drift_item |
| `dock_sessions` | `[]*DockSession` | dock_session |
| `volume_snapshots` | `[]*VolumeSnapshot` (with `files`) | volume_snapshot, snap_file |
| `volume_scans` | `[]*ScanRecord` | scan |
| `reference` | `*ReferenceMark` | `meta.reference` |
| `compare_runs` | `[]*CompareRun` | compare_run |
| `events` | `[]*Event` | event |
| `templates` | `[]*Template` | template |
| `conflicts_review` | `[]*Conflict` | conflict |
| `plans` | `[]*Plan` (`overrides`, `parked`, `mapping`, `satisfied` maps) | plan, plan_entry |
| `tape_checks` | `[]TapeHealth` | tape_check |
| `profiles`, `assignments`, `protection` | `[]*Profile`, `[]*Assignment`, `[]*ProtectionSummary` | profile, assignment, protection_summary |
| `audit` | `[]Audit` | audit |
| `quarantine` | `[]*QuarantineEntry` | quarantine_entry |
| `backup_sessions` | `[]*BackupSession` | backup_session |
| `destination_choices` | `[]*DestinationChoice` | destination_choice |

`jobs.json` is a separate `jobBoard{next, rows []*Job}` (`job_load.go:13-16`), which maps to the `job` table and `meta.job_next`.

Where the engines map to each other:

- JSON → SQLite: `importCatalogRows` (`catalogdb_rows.go:655-674`) through `catalogUnits` (`catalogdb_rows.go:720-820`). The doc-table map is `catalogDBDocTables` (`catalogdb_schema.go:28-41`).
- SQLite → JSON: `exportCatalogTables` (`catalogdb_rows.go:893-1471`) and the portable export (`catalog_export.go:70-97`).
- The move proves equality section by section before it publishes (`catalogdb_migrate.go:12-24`). Test: `TestCatalogMove_RoundTripsEveryField` (`catalogdb_migrate_test.go:199`).
- Above 50,000 files `catalog.json` is written compact, not indented (`store.go:1245-1248`, `store.go:1885-1889`).

---

## 3. Private data held

### What a stolen `catalog.db` (or `catalog.json`) reveals

Anyone who copies the file can read all of this with any SQLite or JSON tool:

- **Every file name and path** of every archive: `folder.path` (absolute source root) plus `file.rel_path`. Also `chunk_file.rel_path` where it differs, and the old paths kept by the listing triggers.
- **Every file on every scanned drive**, archived or not: `snap_file.rel_path`. The `scans/` lists hold the same for the last 10 scans per drive.
- Content hashes (SHA-256, BLAKE3) of every file. A hash lets someone confirm that a known file is in the archive.
- File sizes, modified times, EXIF capture times and **camera body serials** (`file.camera_serial`, `snap_file.camera_serial`).
- Event names and notes (e.g. client names), folder hints.
- Drive serials, models, partition IDs, labels, barcodes, notes; location names and notes (where drives are kept, which are offsite); where a hardware drive key is kept (`volume.drive_enc_note`).
- Every copy's path on its medium, segment mount paths, staging and destination paths.
- Key refs, key notes, and key fingerprints (`key_meta`). In PR #45 also key names and when each was proven.
- The audit log and job history, both with paths in free text; error text.
- Destination ACL fingerprints and the findings the user accepted (`destination_choice`).

### Private packages hide names on the medium, not in the catalog

- Private media: an encrypted package ships `NAME.manifest.json.gpg` and no plaintext listing (`pipeline.go:1580-1595`, `burn_manifest.go:20-33`).
- The medium's inventory sidecars leave the names out for a private package (`mirror.go:633-637`, `finalize.go:361-364`). The staged-only files exclude the plaintext manifest from the medium (`burn_manifest.go:102-107`).
- The catalog still holds every name of a private package:
  - `file.rel_path` and `folder.path` are written for every file, private or not (`catalogdb_rows.go:337-344`). Nothing in the write path checks `PrivateManifest`; the only reads of it in the row code are the `private_manifest` column itself (`catalogdb_rows.go:360`, `:1007`).
  - `chunk_file` rows are written for a private package as for any other (`catalogdb_rows.go:407-428`).
  - The staged plaintext manifest stays in `chunk.staged_dir` on local disk "for local use" (`pipeline.go:1581-1582`).
- So the catalog, its daily backups, app backups, portable exports, pre-restore copies and the kept `catalog.json.pre-sqlite-*` all hold the names that private media hide.
- The Recovery Kit's structure companion also writes every path in plain text, private packages included (`recoverykit.go:114-140`, built from `StructureExport`, `exports.go:105-135`, which has no private check). Kit files other than `keys/` are `0o644` (`recoverykit.go:73-140`).

### Plain metadata written onto media

- `OBELISK_DOCK/catalog_snapshot.json` on a mirror target holds the whole `Volume` record (`"volume": vol`, `mirror.go:656-659`): serial, model, notes, location, the drive-key note, SMART history. It also names each archive, private ones included (`mirror.go:629-637`).
- `OBELISK_SEAL/catalog_snapshot.json` and `FINALIZATION.json` do the same for a sealed medium (`finalize.go:386`, `finalize.go:393`, `finalize.go:388-395`). `INVENTORY.md` prints serial and location (`finalize.go:403-410`, the lines that write `Serial` and `Location`).
- This is by design ("self-documenting"), but it means a lost private medium still shows the owner's notes, location names and archive names.

### Is any secret stored in the catalog?

No passphrase or token is stored in the catalog on `main`. Evidence:

- `KeyMeta` holds no secret; its comment says so (`store.go:767`). The only writer of a key record is `AddKeyMeta` with ref, fingerprint, note and time (`pipeline.go:472`, `store.go:4025`).
- The passphrase goes only to the keystore record (`pipeline.go:459`) and to gpg on file descriptor 0 (`gpgpin.go:53`).
- No `passphrase` or `Passphrase` appears in `store.go`, `store_*.go` or `catalogdb_*.go` (grep, non-test files).
- The access token lives in `config.json` (`pipeline.go:65`), which is owner-only (`config.go:350-353`). It is scrubbed from app backups (`appbackup.go:155-162`). It is never in the catalog.
- The Recovery Kit's own runbook states passphrases are "Never in the catalog database" (`recoverykit.go:633`).

One caution. `key_meta.fingerprint` is the **unsalted SHA-256 of the passphrase** (`paperkey.go:63-68`, `pipeline.go:457-458`). Today every passphrase is 288 random bits (`pipeline.go:442-446`), so the hash cannot be reversed. If a later feature lets a user type their own passphrase, this column becomes an offline guessing oracle. It should then be salted or stretched.

---

## 4. Encryption at rest and copies

### The catalog is not encrypted at rest

- `catalog.db` is opened with plain DSNs: only `busy_timeout`, the writer pragmas, and `mode=ro`/`query_only` for readers (`catalogdb.go:95-118`, `catalogdb.go:67`). There is no key pragma, and `modernc.org/sqlite` has no SQLCipher or SEE support.
- `catalog.json` is `json.Marshal` bytes written straight to a stage file (`store.go:1885-1899`).
- Neither file gets an owner-only mode. `catalog.json` is `0o644` (`store.go:1899`). The data folder is `0o755` (`store.go:1498`). `catalog.db` takes SQLite's default.
- Compare: the files Obelisk treats as secret are owner-only through `createOwnerOnlyTemp` when the mode has no group/other bits (`rename_retry.go:38-44`, `ownerfile_windows.go:17-52`). The catalog is not on that list (`secretfiles_test.go:12-41`). Scan and compare lists are owner-only (`scanhistory.go:111`, `compare.go:250`), so the catalog is less protected than its own side files.
- On Windows, files under the user profile usually inherit an ACL that only the user, SYSTEM and Administrators can read. On Linux and macOS, `0o644` in a `0o755` folder is readable by every local account (inference from the modes; not tested here).

### Every copy of catalog data

| Copy | Where | How often / retention | Encrypted? | Permissions | Cited |
|---|---|---|---|---|---|
| Daily SQLite backup | `catalog.db.bak-YYYYMMDD` beside the database | First commit of each day, in the background. Keeps newest 7 days, then newest of 4 earlier ISO weeks (11 at most), all under 16 GiB; never the newest, never one from the last day | No | `0o644` | `store_backup.go:27-49`, `catalogdb_backup.go:37-45`, `catalogdb_backup.go:246-279`, `catalogdb_backup.go:312-356`; tests `TestDBBackup_KeepsSevenDailyAndFourWeekly`, `TestDBBackup_TheSizeCapDropsTheOldestFirst` |
| Daily JSON backup | `catalog.json.bak-YYYYMMDD` | Once a day, newest 14 | No | `0o644` | `store.go:2069-2100` |
| Pre-migration copies | `catalog.json.pre-schema-v*`, `catalog.db.pre-schema-v1-*`, `catalog.json.pre-sqlite-v*` | Once per upgrade; **never pruned** | No | `0o644` / SQLite default | `store.go:1749-1756`, `catalogdb_copy_values.go:211-237`, `catalogdb_migrate.go:815-835` |
| App backup (manual) | A tar in a folder the user picks | On demand; each a new dated name | No. Plain tar | `0o644`, or `0o600` when keys are included | `appbackup.go:126-197`, `appbackup.go:283-286` |
| App backup (automatic) | `auto_export_dir` | `daily` or `weekly` (`pipeline.go:100-104`); one per period name; **no pruning** found; keys never included | No | `0o644` | `appbackup.go:888-966` |
| App backup contents | — | `catalog.db` snapshot (or `catalog.json` + `jobs.json`), `config.json` without the token, `formats.json`, all `scans/` and `compares/` lists, keystores only with `include_keys` | — | — | `appbackup.go:128-197`, `appbackup.go:208-247` |
| Pre-restore copy | `pre-restore-<stamp>/` in the data folder | Before each restore; **never pruned**; holds every keystore too | No | Folder `0o700`, files `0o600` (DB copy via `VACUUM INTO` at `0o644` inside the `0o700` folder) | `appbackup.go:700-735`, `appbackup.go:976-1045`, `catalogdb_backup.go:76` |
| Portable catalog export | `obelisk-catalog-<time>.json` in a folder the user picks | On demand; never pruned | No | `0o644` | `catalog_export.go:29-56` |
| Structure export (and in the Recovery Kit) | `.md`, `.json`, `.csv` per archive | On demand / per kit | No | `0o644` | `recoverykit.go:114-140`, `exports.go:75-88` |
| Recovery Kit | New time-stamped folder | On demand; earlier kits left alone | No. Holds `MEDIA_INVENTORY.md` (packages, copies, drive serials) and key QR cards with **passphrases in the clear** | Docs `0o644`; `keys/` files `0o600` | `recoverykit.go:24-27`, `recoverykit.go:52-73`, `recoverykit.go:170-205`, `recoverykit.go:262-275` |
| Medium inventory sidecars | `OBELISK_DOCK/`, `OBELISK_SEAL/` on media Obelisk writes | Each mirror run / seal | No | `0o644` | `mirror.go:656-697`, `finalize.go:386-441` |
| Medium manifest | `NAME.manifest.json` or `.json.gpg` | Every package | Only for private media | — | `pipeline.go:1586-1595` |
| BagIt export | New folder | On demand | No; payload files are written as plain files with names | `0o644` | `bagit.go:234-340` |
| Escrow bundle | New folder | On demand | Holds tools, source and docs; no catalog records found | `0o644` | `escrow.go:166-262`, `escrow.go:342-449` |
| Data-folder move (`~/.mnemo` → `~/.obelisk`) | New data folder | Once, on request | No | `0o755` folders | `migrate.go:1-8`, `migrate.go:150`, `migrate.go:190` |
| PR #69/#70 `recover-catalog` | New data folder from a portable export | On request | No | Folder `0o700`, `catalog.json` `0o600` (stricter than a normal data folder) | `pr/70:catalog_recover.go:60-72` |
| PR #64 plan: full catalog on each synced drive | Every eligible synced drive | Each sync, with the previous snapshot kept | "Format, encryption, and access details to be designed"; the plan's privacy item says to "Encrypt private names, paths and copy locations before publication" | — | `pr/64:docs/scope/product-plan.md:33-37`, `:71` |

Notes on the table:

- A key-bearing app backup is a plain tar holding keystores, which hold passphrases (`appbackup.go:177-194`). Its only protection is the `0o600` mode.
- No "puzzle" or array-wide map exists on `main`. PR #64 only plans "a portable inventory on each eligible writable drive" (`pr/64:docs/scope/product-plan.md:28`).
- The data-map page shown to users is stale on the default engine. It names `catalog.json` and "the newest 14" backups (`datamap.go:49-57`), but the default engine keeps `catalog.db` with 7 + 4 backups. It also says "Nothing here is your file content", which is true, but the catalog holds every file name (§3).
- A daily backup that fails is only written to the process log (`store_backup.go:45-47`). It does not reach the audit log or the UI.

---

## 5. Size, growth and retention

### Measured in this audit (lead auditor, 2026-12-11)

Command: `$env:OBELISK_SCALE='1'; go test -count=1 -v -run '^TestCatalogDBRoundTrip1M$' .` on the laptop in STEP2_RESULTS.md, temp folder in `obelisk-test-tmp2`. The test (`TestCatalogDBRoundTrip1M`, catalogdb_migrate_test.go, size report at line 647) builds one million file rows with paths like `Clients/0042/RAW/DSC_00000042.NEF` (about 37 characters), SHA-256 and BLAKE3 hashes, and lists each file in one of ten mirror packages; then it moves the catalog into the database and checks every record.

- `catalog.json`: **646.8 MB** per million files.
- `catalog.db`: **450.7 MB** per million files (about 450 bytes per file with one package listing).
- Move from JSON to the database, with the record check: 2 min 11 s. Opening the finished database: 11 ms.
- `--- PASS: TestCatalogDBRoundTrip1M (136.56s)`.

This matches the estimate below and the 382 MB in docs/ARCHITECTURE.md:617 (shorter paths). Real NAS paths are longer: each extra character of path adds about two bytes per file (the path is stored in `file` and again in `chunk_file`), so 100-character paths would be about 575 MB per million. Second copies, versions, drive snapshots (`snap_file`) and the rotating backups (up to 11, capped at 16 GiB) come on top. **Not measured:** a catalog with drive snapshots, versions and several copies per package; the JSON-engine run's memory use.


### Bytes per file — an estimate

This is an estimate from the schema. It is not a measurement.

Per file, on the database engine:

- `file` row: about 200 bytes with an 80-character path. Two 32-byte hashes, three or four 8-byte times, a few small integers, `SHA256`, the role, a record header.
- Eight `file` indexes: the path appears in two of them (`file_path`, `file_collection_path`); the two hashes each have one; four small ones. About 250 bytes with an 80-character path.
- One `chunk_file` listing per package that holds the file: about 50–70 bytes (keys, a 32-byte sample hash, NULLs for shared values) plus the `chunk_file_file` index.
- Each retained version: about 100–120 bytes (`file_version` row plus `file_version_sha256`).
- B-tree page slack adds roughly 10–30 %.

So one file in one package is about **450–600 bytes**, or **0.45–0.6 GB per million files**.
Each path character costs about 3 bytes (row plus two indexes).
Each drive file in a snapshot (`snap_file` row plus two indexes) is about 250–350 bytes more.

The one real number: a million files, each in one package, with 33-character paths,
moved from a 647 MB `catalog.json` to a **382 MB `catalog.db`** (`docs/ARCHITECTURE.md:616-621`).
That is about 380 bytes per file plus listing. It fits the estimate once the short path is allowed for.

Daily backups multiply this. Up to 11 full copies are kept, capped at 16 GiB
(`catalogdb_backup.go:37-45`). At a million files that is about 4–6 GB beside the database.

### Tests that measure size

All skip unless `OBELISK_SCALE=1`. `OBELISK_FILES` sets the file count.

| Test | What it records | Use |
|---|---|---|
| `TestCatalogDBRoundTrip1M` (`catalogdb_migrate_test.go:584`) | `catalog.json` MB, `catalog.db` MB, move time, open time (`catalogdb_migrate_test.go:648-654`) | **The one to run.** It uses the real schema. `OBELISK_SCALE=1 go test -run TestCatalogDBRoundTrip1M -v -timeout 30m` |
| `TestCatalogDBEngineScale` (`catalogdb_scale_test.go:26`) | Insert rate, DB size, lookups, `VACUUM INTO`, `quick_check`, commit cost | Uses a **reduced** two-table schema with three indexes (`catalogdb_scale_test.go:46-50`, `:83-85`). Its size is lower than the real schema's. |
| `TestCatalogScale` (`catalog_scale_test.go:20`) | `catalog.json` size, save, load, heap, search | JSON engine. `OBELISK_MIRROR` sets mirror records. |
| `TestDriveCompareScale1M` (`store_drives_scale_test.go:98`) | Snapshot store time, memory, compare times | `OBELISK_SCALE_ENGINE=sqlite|json`. It does **not** record database size. |

The lead auditor should run `TestCatalogDBRoundTrip1M`. For a realistic figure,
paths in that test would need to be longer than 33 characters
(`catalogdb_migrate_test.go:596`) and files would need versions; that needs a code change, which this audit did not make.

### What grows and what is pruned

| Record | Limit | Cited |
|---|---|---|
| File versions | **Unlimited by default** (`versions_retained` 0) | `pipeline.go:68`, `store.go:2577-2580` |
| Drive scans and their lists | 10 per drive by default (`scan_history_retained`) | `scanhistory.go:58-74` |
| Compare runs and result files | 50 | `compare.go:72`, `compare.go:273-285` |
| SMART snapshots | 50 per volume | `store.go:3139-3148` |
| Tape checks | 50 | `store.go:3441-3449` |
| Daily SQLite backups | 7 daily + 4 weekly, 16 GiB | `catalogdb_backup.go:37-45` |
| Daily JSON backups | 14 | `store.go:2069-2071` |
| Drift report | One per archive, replaced each rescan | `catalogdb_drives.go:200-215` |
| Volume snapshot | One per volume, replaced each scan | `store.go:552-560` |
| **Jobs** | **Never pruned.** Only appended (`store.go:4167`); the only other assignment is the load (`job_load.go:142`) | — |
| **Audit log** | **Never pruned** on either engine | `store.go:2143-2150`, `catalogdb_jobs.go:39-58` |
| **Verify events** | **Never pruned**, per package | `store.go:2834-2845` |
| Finalizations, backup sessions, dock sessions, conflicts, quarantine entries, destination choices | Never pruned (append-only records; no cap found) | `store.go:349-362`, `store.go:858-877` |
| Pre-schema, pre-sqlite and pre-restore copies; portable exports; automatic app backups | Never pruned | §4 |

Two growth costs worth noting:

- Each change to a package rewrites all its copies, segments and verify events (`catalogdb_rows.go:392-397`). A package checked every month for 30 years has 360+ verify events rewritten on each save of that package.
- Each file update deletes and rewrites all its versions (`catalogdb_files.go:411-425`). With unlimited versions this cost grows per file.

---

## 6. Schema versions, migrations and frozen fixtures

### Two version numbers

- `currentSchemaVersion = 9` is the catalog *record* schema (`store.go:962`). It is stamped into `catalog.json` and onto a portable export (`catalogdb_rows.go:894`).
- `catalogDBSchemaVersion = 2` is the *database* schema (`catalogdb.go:58`).
- Database v1 holds a JSON-v8 catalog; database v2 adds the per-copy values of JSON v9 (`catalogdb_copy_values.go:1-36`).

### catalog.json history (`store.go:974-1032`)

| To | Change |
|---|---|
| 1 | Stamp only |
| 2 | Locations become records (`migrateLocations`, `store.go:1142-1181`) |
| 3 | Drive snapshots (empty body) |
| 4 | Events, templates, file media fields (empty body) |
| 5 | Conflicts (empty body) |
| 6 | Plans (empty body) |
| 7 | Quarantine (empty body) |
| 8 | Roles generalized (`migrateRolesV8`, `store.go:1078-1113`) |
| 9 | Each copy keeps its own key, hashes and tapes (`migrateCopyValuesV9`, `store.go:1036-1052`) |

### The migration registry (D58)

D58: "Make exact-byte backups before replaying ordered idempotent migrations from the central registry" (`pr/46:docs/DECISIONS.md:64`).

- JSON engine: the exact bytes are written to `catalog.json.pre-schema-v<N>-<time>` (`store.go:1749-1756`), then each migration with `To` above the file's version runs in order (`store.go:1736-1743`, `store.go:1600-1604`). Tests: `TestCatalogLegacyMigratesAndBacksUp` (`schema_test.go:129`), `TestCatalogMigrateV1ToV2` (`schema_test.go:88`).
- The JSON backup is **best effort**: a failed write is ignored and the migration proceeds (`store.go:1745-1748`, `store.go:1755`).
- Database engine: v1 → v2 runs in one transaction after a checked copy (`catalogdb_copy_values.go:40-63`). The copy is `VACUUM INTO`, a logical copy, **not exact bytes** (`catalogdb_copy_values.go:226`). Unlike the JSON engine, a failed copy stops the upgrade with nothing changed (`catalogdb_copy_values.go:56-58`). Tests: `TestFrozenCatalogs_DatabaseUpgradeKeepsABackup` (`frozen_fixture_test.go:493`), `TestFrozenCatalogs_InterruptedDatabaseUpgradeRestartsCleanly` (`frozen_fixture_test.go:518`).
- The database engine has no registry yet. `migrateIfOlder` hard-codes `from >= 2` and one step (`catalogdb_copy_values.go:53-62`). A v3 will need a registry like the JSON one.

### JSON → SQLite move (D08)

D08: "Migrate by proving record equality" (`pr/46:docs/DECISIONS.md:14`).

- The move checks every key, imports into staging, runs `integrity_check`, compares row counts and a section-by-section hash, and only then publishes (`catalogdb_migrate.go:5-31`).
- Tests: `TestCatalogMove_RoundTripsEveryField`, `TestCatalogMove_RefusesFaults`, `TestCatalogMove_ResumesAfterStop`, `TestCatalogMove_RefusesWhenCatalogJSONChangesDuringMove` (`catalogdb_migrate_test.go:199`, `:317`, `:403`, `:678`); end to end `TestCatalogUpgrade_EndToEndOnARealV8DataFolder` (`catalog_upgrade_e2e_test.go:143`).
- Stale comments: `catalogdb_migrate.go:336-337` and `catalog_export.go:5` say "v8"; the code accepts and writes v9 (`catalogdb_migrate.go:353-364`, `catalogdb_rows.go:894`).

### Newer schema opens read-only (D57)

- JSON: a newer `schema_version` latches read-only (`store.go:1591-1598`). Test `TestCatalogNewerSchemaIsReadOnly` (`schema_test.go:162`).
- Database: a newer `meta.schema_version` opens with `mode=ro` writers and refuses every write (`catalogdb.go:321-326`, `catalogdb.go:170-171`). Test `TestCatalogDB_NewerVersionIsReadOnly` (`catalogdb_open_test.go:314`).
- After the move, `catalog.json` is a stub at schema 1000, so any older build opens the folder read-only (`catalogdb_migrate.go:52-56`). Test `TestCatalogMove_StubOpensReadOnlyInTheJSONStore` (`catalogdb_migrate_test.go:507`).

PR #45 risk (inference, not tested). PR #45 adds five `KeyMeta` fields with no schema bump.
A `main` build opening a PR #45 catalog on the JSON engine would decode without them and drop
them on its next save, and `proven_at` would be lost. The earlier record additions bumped the
version for this reason (`store.go:985-1008`, "the bump makes older builds refuse to write").
A `main` build would refuse a PR #45 portable export outright, since the move refuses unknown keys
(`catalogdb_migrate.go:345`).

### Frozen fixtures (`testdata/frozen`)

All synthetic. They were made by the code at commit `c9e5cfa` (`testdata/frozen/README.md:19-20`).

| Fixture | Format | Version |
|---|---|---|
| `catalog-v8-original.json` | `catalog.json` | schema 8 |
| `catalog-v8-packages/` | `catalog.json` + media | schema 8 |
| `catalog-v1-db/` | `catalog.db` + media | database v1 |
| `catalog-v1-appbackup/` | app backup holding `catalog.db` | database v1 |
| `catalog-v8-appbackup/` | app backup holding `catalog.json` | schema 8 |
| `catalog-v8-upgrade-folder/` | `catalog.json` + `jobs.json` | schema 8 |
| `medium-v8-before-copy-id/` | `catalog.json` + a medium with no copy ID file | schema 8 |

`CHECKSUMS.sha256` also lists `testdata/catalog_schema1.json`, a schema-1 catalog.
Several fixtures contain a `keystore.json`. The README says it holds passphrases generated for the fixtures that protect nothing else (`testdata/frozen/README.md:22-24`). This audit did not open those files.

Guards:

- `TestFrozenFixtures_BytesUnchanged` (`frozen_fixture_test.go:77`): every file matches `CHECKSUMS.sha256`; none missing or unlisted.
- `TestFrozenFixtures_ChecksumCatchesEachChange` (`frozen_fixture_test.go:89`).
- `TestFrozenCatalogs_MigrateAndOldCopiesKeepWorking`, `TestFrozenCatalogs_OriginalV8Migrates`, `TestFrozenCatalogs_DatabaseOnTheJSONEngine` (`frozen_fixture_test.go:413`, `:461`, `:540`).
- `TestCatalogMove_Fixtures` (`catalogdb_migrate_test.go:281`).

Gaps: there is no frozen **database v2** fixture and no frozen **catalog.json v9** fixture yet. That is correct by the rule ("a schema change adds a new frozen fixture made by the old code"). But the next schema change must add both, made by the code of today.

### Mnemosyne-era compatibility

- Default data folder falls back to `~/.mnemo` when `~/.obelisk` has no catalog (`main.go:317-341`). Test `TestRenameCompat_DataDirFallback` (`rename_compat_test.go:29`).
- **Likely bug.** `resolveDataDir` checks only for `catalog.json` (`main.go:336`). A fresh install on the database engine makes `catalog.db` and no `catalog.json` (`catalogdb_store.go:64-81`). So a user with a fresh `~/.obelisk/catalog.db` and an old `~/.mnemo/catalog.json` would open `~/.mnemo` on the next start. `targetHoldsCatalog` already checks both names (`migrate.go:52-55`); `resolveDataDir` does not use it. The test covers only `catalog.json` (`rename_compat_test.go:37-46`).
- Markers still read: `mnemosyne-appbackup` (`appbackup.go:43-46`), `mnemosyne-structure`/`mnemosyne-plan` (`exports.go:90-99`), `mnemosyne_keystore` (`keystore_validation.go:46`), `MNEMOSYNE_DOCK` and `MNEMOSYNE_SEAL` (`dock.go:42`, `finalize.go:28`), `MNEMO_AUTH_TOKEN` (`main.go:156-161`), `MNEMOVOL:` in label QR codes (`label.go:89`).

---

## 7. What is missing for full diagnostics (vision §5)

See also `docs/audit/DIAGNOSTICS.md`. Each gap below is tied to a table or the lack of one.

| §5 item | What the schema has | What is missing |
|---|---|---|
| Per job: throughput over time | `Job.rate_mbps`, `eta_seconds` are the current value only (`store.go:784-785`), inside the `job.doc` JSON | No throughput samples table. History is lost when the job ends. |
| Per job: ring-buffer stats | `chunk.ring_stats`, the **last write of the package** only (`store.go:243`, `writer.go:23-32`) | Not per job, not per copy, not per segment. The next write overwrites it. |
| Per job: every error with the file it hit | `Job.result` free-form map; `chunk.error` (one string); `drift_report.unread` capped at 200 (`drift.go:154-157`) | No per-file error table keyed by job, file and path. |
| Per job: did the commit land | `Job.unrecorded`, `persist_error` (`store.go:788-829`) | Covered. But a failed daily backup goes only to the process log (`store_backup.go:45-47`). |
| Per job: start and end | `created_at`, `finished_at` in JSON (`store.go:780-781`) | Not queryable columns; `job` is one JSON blob per row. |
| Per file: what proved each copy | `copy.last_verified_at`, `last_check_*`; `verify_event` per package | `verify_event` has no `volume_id` or `copy_id`; the copy is matched by `path` only (`catalogdb_schema.go:157-163`). No per-file verify record (verifies are per package). |
| Per medium: verify per segment | `segment.status` | No per-segment verify time, level or result history. |
| Per drive: free space | `volume.device_size`; `Finalization.free_bytes` at seal only (`store.go:355`) | No free-space history. |
| Per drive: last scanned / last verified | `scan.at`, `copy.last_verified_at` | Covered, by query. |
| Per drive: hardware truth (bridge hides serial) | `volume.device_note` free text (`store.go:319`) | No structured "identity is weak" flag. |
| Per key: when last proven | Nothing on `main` (`store.go:767-772`) | PR #45 adds `proven_at` and `proofs` in `key_meta.doc`. Still no record of **which keystores hold each key**. |
| Per key: which packages need it | `chunk.key_ref`, `copy.key_ref` | Covered by query (PR #45 adds `KeyPackageCounts`). |
| Support bundle | None. No support-bundle code found (grep `support.bundle`, `SupportBundle`) | Needs an export that redacts paths, names, serials and notes (§3 lists what to redact). |
| Whole archive | Profiles, protection summary, copies, locations | Covered by query; not reviewed here. |

---

## 8. Questions for Nathan

Each is a decision. A recommendation follows the options.

1. **Encrypt the catalog at rest?**
   (a) No; make every catalog file owner-only (`0o600`, owner-only ACL), like `config.json`.
   (b) Encrypt only the copies that leave the data folder (app backups, exports, drive snapshots).
   (c) Encrypt `catalog.db` itself (needs a different SQLite build or app-level encryption).
   *Recommend (a) now and (b) before PR #64 ships.* (c) costs speed and breaks "open with any tool".

2. **Keep private packages' file names in the catalog?**
   (a) Keep them, as now. The catalog needs them to restore and compare.
   (b) Keep them, but warn on the Private media setting that the catalog and its copies still hold them.
   (c) Encrypt the path columns for private packages.
   *Recommend (b)*, plus (1)(a). (c) breaks search, dedup and drift.

3. **Retention defaults.** Versions are unlimited; jobs, audit and verify events are never pruned.
   (a) Keep all forever.
   (b) Keep versions unlimited (they are restore pointers); cap job rows (e.g. 5 years or 10,000) and keep audit forever.
   (c) Cap everything by age.
   *Recommend (b).* Versions and audit are evidence. Old job rows are not.

4. **Prune the kept copies?** `pre-restore-*`, `catalog.json.pre-sqlite-*`, `pre-schema-*` and automatic app backups are never pruned.
   (a) Keep forever.
   (b) List them in the Leftovers view and let the user remove them with the typed confirmation.
   (c) Auto-prune automatic app backups by count.
   *Recommend (b) for the kept copies and (c) for automatic app backups.* Pre-restore folders hold keystores, so they need the user's eye.

5. **Catalog snapshots on synced drives (PR #64).**
   (a) Plain portable export.
   (b) Encrypted with an existing archive key.
   (c) Encrypted with a separate catalog key held in the keystores.
   *Recommend (c).* It follows the PR #64 privacy line (`pr/64:docs/scope/product-plan.md:71`) and keeps one lost drive from exposing every other drive's contents.

6. **What goes in plain on media sidecars?** `catalog_snapshot.json` carries the whole `Volume` record, including notes, location and the drive-key note.
   (a) Keep as is.
   (b) Write only identity fields (label, serial, kind) and leave notes, location and key notes out.
   (c) Leave out archive names too for private packages.
   *Recommend (b) and (c).*

7. **Support bundle redaction.**
   (a) No bundle.
   (b) Bundle with versions, settings (no token), job and audit history, with every path, file name, serial, barcode, label, event name and note replaced by a stable hash.
   (c) As (b), with a per-item opt-in to show real values.
   *Recommend (b).*

8. **Schema bump rule for new fields in existing records** (PR #45's `KeyMeta` fields).
   (a) Bump only for new record types, as now.
   (b) Bump for any field an older build would drop on save.
   *Recommend (b)*, and add the frozen fixtures that bump requires.

---

## Summary of findings

- 37 tables in `catalog.db` (meta + 24 + 12 JSON doc tables), schema v2; `catalog.json` at schema 9.
- Nothing secret is stored in the catalog. The key fingerprint is an unsalted SHA-256 of a 288-bit random passphrase: safe today, unsafe if user-chosen passphrases are ever allowed.
- The catalog is not encrypted and not owner-only (`0o644` files in a `0o755` folder on Unix).
- The catalog, every backup and every export hold all file names and paths, including those private media hide.
- Jobs, audit, verify events, versions and several kept copies grow without limit.
- Likely bug: `resolveDataDir` ignores `catalog.db` and can fall back to `~/.mnemo`.
- Stale text: `catalogdb.go:6-7`, `datamap.go:49-57`, "v8" comments.
