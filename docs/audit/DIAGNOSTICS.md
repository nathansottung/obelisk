# Diagnostics — graded against vision §5 (step 5)

Main at `dd271ca`. The bar is the vision file's §5: "Nathan wants every piece of diagnostic information possible." Grades: **Met** (the data is recorded and shown), **Partly** (some of it is recorded, or it is recorded but not shown, or shown only in one place), **Missing**.

## Summary

| Area | Grade | Biggest gap |
| --- | --- | --- |
| Per file | Partly | No single view of every copy of one file with what proved it; copies are per package, not per file |
| Per drive | Partly | SMART history is stored, but there is no "what it could not read" history per drive beyond scan problems, and weak identity is a note, not a level |
| Per job | Partly | Only the current rate is kept; no throughput over time; ring stats are stored per package, not per job; errors are a single string |
| Per medium | Partly | No capacity check before spanned writes on main (PR #65 adds it); par2 margin is not shown; each segment's write read-back is recorded (`store.go:265-276`, `span.go:311`), but a set or segment cannot be re-verified later (issue #38) |
| Per key | Partly | Which keystores hold each key is reported; "last proven" is not recorded; no view of which packages need a key |
| Whole archive | Partly | Totals, under-protected count, offsite, format risk tiers exist; no "what is lost if this one drive dies" report |
| Support bundle | **Missing** | No code for it |
| Live performance | Met | Polls only while a job runs |
| Hardware truth | Partly | Bridge caveat text exists; identity is not weighted weaker in decisions |

## Per file

Asked for: every copy, where it is, its hash, when each copy was last read and verified, and what proved it.

- `GET /api/files/{id}` (`main.go:2494`) returns the file record, its retained versions and "locator" lines (`v.LocatorLine()`), which name the package and medium for each version.
- Copy records carry `written_at`, `last_verified_at`, `verify_ok`, `last_check_at`, `last_check_level`, `last_check_ok` (`store.go:394-407`). That is per **package copy**, not per file: a file's proof is its package copy's proof.
- Card Check (`cardcheck.go:57`, `LastVerifiedAt`) reports, for files on a card, the copies found and the date of the newest proof, and marks itself incomplete when items cannot be read (D104). Tests: `cardcheck_test.go`, `cardcheck_copies_test.go`, `cardcheck_ui_test.go`.
- **Gap:** no per-file view lists every copy with its own last-verified date and the check level that proved it (B full read, C sample). The data to build it exists in copy records; the view does not.
- **Gap:** the on-media hash (SHA-256) is in the record; the internal BLAKE3 is also kept. The UI does not say which hash a check compared.

## Per drive

Asked for: stable identity, SMART health and history, free space, contents, last scanned, last verified, what it could not read.

- Identity: `resolveDeviceIdentity` and `deviceid.go` record serial, model, bus and partition; `busCaveat` (`deviceid.go:98-105`) adds "the serial may be the bridge/enclosure's, not the drive's" for USB, 1394, SD and MMC.
- SMART: `SmartSnapshot` (`store.go:368`) appended to `v.SmartHistory` (`store.go:3145`), stored in the catalog database table `smart_snapshot` (`catalogdb_rows.go:466`). `POST /api/volumes/{id}/health` (`main.go:2961`) records a reading. Tests: `smart_test.go`.
- Scans: `GET /api/volumes/{id}/scans` (`main.go:3024`) and scan history (`scanhistory.go`) keep each scan with what it could not read (D99; test `scan_problems_test.go`, `scan_history_test.go`).
- Contents: `GET /api/volumes/{id}/snapshot` (`main.go:2993`) and `/treemap` (`main.go:3038`).
- **Gap:** "last verified" per drive is derived from copies; there is no drive-level "every copy on this drive last fully read on" line.
- **Gap:** free space is read live when mounted and not recorded per scan. A sealed volume does record free and total bytes at each seal (`store.go:355`, `finalize.go:127`, `:206`), so only a drive that was never sealed has no "free space as of" value. [Narrowed in step 9.]
- **Gap (hardware truth):** see below.

## Per job

Asked for: start and end times, throughput over time, ring-buffer stats (underruns), every error with the file it hit, and whether the catalog commit landed.

- `Job` (`store.go:775-797`) has `created_at`, `finished_at`, `status` (RUNNING, COMPLETED, FAILED, INTERRUPTED), `progress`, `rate_mbps`, `eta_seconds`, byte and file counters, `result` and `artifacts`.
- Ring buffer: `RingStats` (`writer.go:23-32`) has `min_fill`, `starved_events` (underruns), read and write MB/s. It is stored on the **package** (`catalogdb_rows.go:361`, column `ring_stats`), not on the job, so a second write of the same package overwrites the first one's stats.
- Durable completion: job completion and its catalog changes commit in one transaction (D102; tests `durable_completion_test.go`, `durable_completion_followup_test.go`).
- **Gap:** throughput is the current value only; no samples over time are kept, so a slow patch in the middle of a tape write cannot be seen afterwards.
- **Gap:** errors: a job carries one error string; a scan carries a `problems` list. There is no uniform per-file error list for build, write and verify jobs.
- **Met for jobs (corrected in step 9):** `Job.Unrecorded` and `Job.PersistError` (`store.go:799-827`) state that a job's final state was not saved, and the UI shows both (`ui/index.html:3029`, `:3217-3221`). **Gap:** the activity log: `Store.Log` ignores the save error (`store.go:2133-2138`, `_ = s.save()`), so an activity line is lost if no later save succeeds before exit (the entry stays queued, `store.go:2140-2150`).

## Per medium

Asked for: capacity check before writing, volumes in a set, par2 margin, verify results per segment.

- Capacity: on main, the spanned write has no capacity check before it starts; PR #65 ("Check capacity before writing spanned media") adds one. Single-medium writes check free space (`space.go`, `diskfree_*.go`).
- Volumes in a set: the spanned RESTORE.txt names the segment count and the par2 medium (drill, RESTORE_DRILL.md).
- par2 margin: the redundancy percent is a setting (`par2_redundancy`, `pipeline.go:44`) and goes into the par2 command. No screen states the resulting margin in blocks or bytes ("this disc can lose up to N MB and still repair"). No code matches "par2 margin" (search of non-test Go files).
- **Gap:** re-verifying a spanned set or one segment later. Each segment's write read-back is recorded with its own hash and status (`store.go:265-276`, `span.go:311`, shown at `versions.go:174-176`); whole-set re-verification is not available yet (issue #38, KNOWN_ISSUES.md:100). [Corrected in step 9.]

## Per key

Asked for: which keystores hold it, when it was last proven, which packages need it. Never the key itself.

- `GET /api/keys` (`main.go:2555`) returns `KeystoreStatus()` (per-keystore presence and missing keys, D81) and key metadata (`key_ref`, `fingerprint`, `note`, `created_at`; `store.go:768-771`).
- `POST /api/keysheet/verify` (`main.go:2648`) checks a retyped key sheet and never returns the secret.
- **Gap:** no "last proven" date is stored when a key sheet verifies.
- **Gap:** no view lists the packages and media that need a given key, though each package records its `KeyRef`.
- **Concern:** two routes return the secret by design: `POST /api/keys` returns the new passphrase in JSON (`main.go:2558-2565`), and `GET /api/keys/{ref}/qr.png` (`main.go:2574-2588`) encodes `MNEMO1|ref|passphrase` as a QR image. The second is a GET with no `Cache-Control: no-store` (only `session_auth.go` sets it), and no test names the route. Vision §3 says "no secret ever in a response or URL". Showing a new key once is needed for the key card; the rule and the design need a ruling (QUESTIONS.md).

## Whole archive

Asked for: totals, unprotected files, copies by location, offsite count, staleness, at-risk file formats, and what would be lost if any one drive died.

- Home overview (`home.go`, `HomeTotals` line 39, `under_protected` lines 59 and 89) gives totals and the under-protected count; planned-only packages are shown apart (beta decision, Nov 23).
- Offsite: volumes and locations carry an offsite flag (`catalogdb_rows.go:461,480`, `offsiteWord` in `app_helpers.go:106`). Same-place copies are flagged as redundancy at risk (`snapshot.go:66`).
- Format risk: `formats.go:34` defines tiers including `AT-RISK`; `GET /api/census` (`main.go:2113`).
- Staleness: verify-due months (`verify_due_months`, `pipeline.go:55`) drive "due" states.
- Cross-drive lists: `xdrive_lists.go:49` (`OnlyOn`) lists what is only on one drive, per drive.
- **Gap:** no report answers "if drive X died today, these N files would have no verified copy left". `OnlyOn` is close but is per comparison, not a whole-archive single-point-of-failure list.

## Support bundle

Asked for: one export with versions, settings, logs and recent job history, paths and secrets redacted.

- **Missing.** No code matches support bundle or diagnostic bundle (search of non-test Go files). The app backup (`appbackup.go`) carries catalog and config but is a restore artifact, not a redacted bug report.

## Live performance

- `perf.go` keeps app-level rates behind its own mutex; the UI polls only while a job runs (`ui/index.html:3056`, `window._perfHasJob=running.length>0;perfKick()`). Tests: `perf_test.go`. **Met.**

## Hardware truth

Asked for: report when a USB bridge hides the serial or SMART data, and treat that drive's identity as weaker.

- The caveat text exists (`deviceid.go:98-105`) and fields may be empty when a bridge hides them (`deviceid.go:19`).
- **Gap:** identity is not weighted. Code paths that match a drive by serial (`VolumeByIdentity`, `dock.go`, `home.go:570`) treat a bridge-reported serial like any other. Issue #43 (stable disk ID) and D114 (put-away keystore drives need stable identity before beta) are still open.
- **Gap:** no record says "SMART not available through this bridge" as a fact about the drive; it shows as no data.

## What it would take

Every gap above is reporting over data Obelisk already has, except: throughput samples over time (new data), last-proven date for keys (new field), the support bundle (new export), and weighted identity (issue #43). These are listed as decisions in QUESTIONS.md, not as fixes.

## Second review (step 9)

**Raised by: independent Claude subagent (step 9)**, a fresh general-purpose agent that had not seen the audit work, given the instruction "Check this report against the repository. List anything wrong, missing or overstated, with file:line. Do not change files." Each point below is the reviewer's, followed by the lead auditor's response. The lead auditor re-read the cited code for every point marked agreed.

1. **Raised:** "Whether the catalog commit landed is implied, not stated" is wrong: `Job.Unrecorded` and `Job.PersistError` state it, and the UI shows them.
   **Response:** Agreed and fixed: met for jobs; the gap is only the activity log.
2. **Raised:** "No per-segment verify result for spanned sets" understates what is recorded.
   **Response:** Agreed and fixed: each segment's read-back is recorded; re-verification later is what is missing (issue #38).
3. **Raised:** PR #45 closes part of the per-key gaps (package count, `ProvenAt`, `Proofs`).
   **Response:** Agreed. The grades stay for main; added here as a note.
4. **Raised:** "A put-away drive has no free-space-as-of value" overstates: sealed volumes record it.
   **Response:** Agreed and narrowed.
5. **Raised:** SMART history is capped at 50 readings; per-stage build timings exist; the single-write free-space check skips when free space cannot be read; a manual bug-report template exists.
   **Response:** Agreed; all four noted below.

### Notes added in step 9

- SMART history keeps the last 50 readings (`store.go:3145-3147`).
- Per-stage `BuildTimings` are kept per package (`catalogdb_rows.go:361`): a partial throughput history.
- The single-write free-space check is skipped when free space cannot be read (`writer.go:408`).
- A manual bug-report template exists (`scripts/windows-alpha/BUG-REPORT.md`); the support bundle is still Missing.
- PR #45 adds a per-key package count, `ProvenAt` and `Proofs` (`pr/45:keys_ready.go:67,140`).
