# Catalog, scale and compatibility

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #56](https://github.com/nathansottung/obelisk/pull/56).
> - **State today (checked 2026-12-21, main at `21338fd`):** the durable-write, catalog-recovery and event-delete findings are merged ([#72](https://github.com/nathansottung/obelisk/pull/72), [#74](https://github.com/nathansottung/obelisk/pull/74), [#67](https://github.com/nathansottung/obelisk/pull/67)). The commit-boundary, retention and fixture findings are still open. The review was marked in progress when it was written.
> - **Overruled or superseded:** D06: the beta publishes a measured size limit; 3 million files waits for v1.0. The 317-method Store index and the per-surface transaction table were left out.

**Marks (added 2026-12-21; the review below is unchanged).** Open = still true on main. Fixed = fixed on main. Changed = the code or text changed so the finding no longer reads as written. Not checked = not re-checked.

| Finding | Mark | Where |
|---|---|---|
| Medium: SQLite saves can commit sibling units when one unit fails | Open | `catalogdb_store.go:234-257`: each unit is its own savepoint and the others commit |
| Medium: JSON job board is written after the catalog (crash window) | Open (JSON engine only) | `CompleteJob` writes the catalog, then the job board |
| Medium: a refused compare-run save loses the old run on SQLite | Open (for runs older than one day) | `AddCompareRun` and `AddScanRecord` in `store_drives.go`; retention now keeps runs made in the last day |
| Medium: a refused event delete could publish later without clearing assignments | Fixed | [#67](https://github.com/nathansottung/obelisk/pull/67) |
| Medium: 3 million files and 115 TB not proven | Changed | The goal moved to v1.0 (D06). The beta publishes what was measured. |
| Medium: not every older catalog format has its own frozen fixture | Open | `testdata/frozen` holds JSON schema 8 and database schema 1 only |
| NOT DONE: kill at every open, upgrade, backup and restore step | Open | KNOWN_ISSUES.md lists only “Interrupted moves and upgrades” |

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D07 | Yes | Catalog engine defaults and portable export | ROADMAP.md | Scale measured separately | — | catalogdb_store.go:65 |
| D08, D102 | Partly | Store job durability and migration tests | ROADMAP.md | SQLite metadata saves deliberately continue across a failed unit. JSON job and catalog writes are not one transaction. | Medium | catalogdb_store.go:241, store_jobs.go:73 |
| D103 | Partly | Backup, upgrade and swap integration tests | STATUS.md | Crash coverage is tracked below | — | store_backup.go:96 |
| D06 | Partly | 1M workloads | ROADMAP.md | 3M and a real 115 TB workflow need measured proof | Medium | catalog_scale_test.go:20 |
| D105 | Yes | Data-directory ownership tests | STATUS.md | Crash testing is tracked below | — | dataowner_test.go:108 |

## 1. Store and transaction boundaries

The default opens the SQLite backend and loads metadata without materializing the file table. File mutations live in a shared write transaction, while changed metadata units and audit rows get individual savepoints. The job callback can record a failed job in that same transaction. An outer commit error rolls back all rows from the transaction. The JSON backend separately publishes its catalog and job board, in that order.

**Medium — SQLite's successful-save boundary is narrower than a logical operation.** `catalogdb_store.go:241–297` deliberately retains old hashes for a failed metadata unit, continues through the remaining units, and commits their changes. A returned save error can coexist with persisted sibling changes. This does not show that a job falsely reports success: the unit error is passed into job completion. It does show that detecting an error is not equivalent to restoring all of an operation's original state. Proposed test: inject a benign failure in one metadata unit during a two-unit mutation and reopen the catalog. Assert the durable pair and the reported status under both engines.

**Medium — JSON job publication has a crash window.** `store_jobs.go:73–96` writes the catalog first and later publishes the job board. A process exit between them can leave new data with the earlier job status. Existing tests establish ordering and failed-save handling. A process-level test should stop immediately after catalog publication and check the reopened board as well as the catalog. Whether an interrupted job with complete data is acceptable is a compatibility policy decision for the legacy engine.

**Medium — confirmed retention loss after a refused SQLite save.** A scratch test saved a comparison record aged 48 hours and then tried to replace it using `keep=1` and a replacement time outside the documented representable range. Both backends refused the replacement and kept the prior comparison in memory. A durable read before flush found zero comparisons on SQLite and one on JSON. SQLite committed the prior-record deletion before reporting that the replacement could not be encoded. Closing or saving can mask the mismatch by replaying memory. The analogous scan-record path needs its own test. The eventual regression should assert an all-old state in memory and on disk after the rejected replacement. See `store_drives.go:235–275,400–428` and `catalogdb_store.go:240–305`.

**Medium — refused event deletion can publish later without clearing assignments.** A scratch test seeded one event and one assigned file. The existing SQLite file-write failure seam refused the assignment update during `DeleteEvent`, and the method returned the error, but its in-memory event header had already been removed. After clearing the seam and flushing pending state, a durable read found no event and one file reference to that event. The regression should require the original header and file assignment to survive both error and subsequent flush. See `store.go:3196–3221` and `catalogdb_files.go:467–472`.

## 2. Million-file scale

Both named benchmarks completed under each engine selection with 1,000,000 files and `GOMAXPROCS=2`. `TestCatalogScale` hand-seeds memory and exercises the selected backend. On SQLite its direct seed does not insert the million rows through the database file API. Its 0.3 MB JSON, 3 ms open and 411.6 MB heap figures therefore cannot characterize a million-file SQLite Store. `TestCatalogDBEngineScale` always opens its own raw SQL database, regardless of the selected Store engine.

| Measurement | 1M result | Conditional 3M estimate |
| --- | --- | --- |
| JSON Store with 500k mirror references | 415.3 MB JSON, 841.2 MB heap after load, 4.677 s load, 5.253 s save, 411 ms path search | About 1.25 GB JSON, 2.52 GB loaded heap, 14 s load and 16 s save at a proportional record mix |
| Raw SQLite with 1M copy rows | 329.1 MB database, 25.85–59.39 s suite, 312 ms–1.141 s substring scan, 4.086–12.414 s backup, 1.261–6.991 s quick check | About 0.99 GB database, 0.9–3.4 s substring scan, 12–37 s backup assuming linear work |
| SQLite heap | Raw SQL test does not report process RSS or heap, so no memory estimate | Unmeasured |

These are arithmetic projections from one file count, not a fitted curve. The SQLite run configurations saw substantial contention variance. The JSON full-file reserialization and heap pressure would likely bind first, while SQLite's broad substring scans and backup maintenance need direct 3M timing. Physical 115 TB throughput was not measured.

## 3. Frozen fixture integrity and schema coverage

Both engine runs passed `TestFrozenFixtures_BytesUnchanged` and all three checksum sensitivity cases. The list verifies missing, changed and unlisted files. The README records the actual legacy DB, package, backup and upgrade fixtures. The ordered JSON registry runs versions 0 through 9, with steps 3–7 additive. Individual prior releases are not all represented by independent historical JSON fixtures. The stored v1 SQLite fixture upgrades with a retained backup, and its JSON-engine read behavior is covered. Mnemosyne-era key, manifest, destination-sidecar, plan/structure and encrypted-payload compatibility tests passed. App-backup and older-medium restore cases did not reach the destination assertions because the cloud overlay refuses guarded writes.

**Medium — individual historical JSON fixture coverage is incomplete.** Add historical on-disk inputs for materially different schemas, then compare reopened records and restored bytes on compatible runners. Never rebuild an existing golden artifact.

## 4. Import and portable export round trip

`TestCatalogMove_RoundTripsEveryField`, `TestCatalogMove_Fixtures`, and the migration's row/section guard cases passed in the focused run. Migration writes a candidate database and compares record equality before replacing the original JSON with a forwarding stub. The matching end-to-end export test did not finish in this cloud environment because its export target is on overlayfs. `TestCatalogDB_ExportJSONIsPortable` subsequently passed when exercised separately. It checks the portable JSON representation without requiring the destination guarded app export. The double-engine guarded application path still needs Linux and Windows CI. See `catalogdb_migrate.go:150–226` and `catalog_upgrade_test.go:301`.

## 5. Crash persistence

The real-binary v8 upgrade test passed after exporting `GOFLAGS=-buildvcs=false` to build from the immutable source archive. Two live-process ownership tests passed. That establishes that the upgraded catalog reopens once and that competing processes cannot acquire the live data directory. The existing `TestOwner_KilledOwnerRestarts` passed an actual kill/restart. The move fault tests and database backup refusal, quick-check and retention tests passed in the focused run. The old-media restore guard refused the cloud overlay before media extraction. An app-state restore also has a separate atomicity boundary in both engines: the SQLite database is replaced before external keystore, scan, comparison and config members are published, while the JSON engine publishes those members separately as well. The code explicitly preserves the copied pre-restore directory and reports late failure instead of reverting all members (`appbackup.go:704–832`). The kill matrix should compare the reopened catalog and every provider file after each individual publish to identify mixed generations and verify the recoverable pre-restore copy.

A scratch-only Linux process harness sent SIGKILL before database creation and at five migration rendezvous points: reading the original JSON, importing rows, checking the staged database, before publishing, and after database publication but before writing the forwarding stub. All six passed. A fresh store reopened after the first; for each migration case, a restart reconciled the database and JSON state, retained the original bytes, and passed the existing record-equality check. A seventh checkpoint passed after a daily backup was published. Restart reopened the live catalog and an independent copy of the backup, and each contained the saved collection. The fixture needed to arm the backup clock before the intended first save, since subsequent saves keep the existing daily snapshot.

Using the historical v8 app-backup tar directly, two further actual SQLite kills passed: before pre-restore copies and after the original Store closed but before the restored database swap. In both cases the original collection reopened, and at the latter boundary the retained pre-restore database also held the original collection. A third app-state restore checkpoint passed immediately after the restored database rename and before publishing the external members. Restart found the two packages from the historical backup and the separate pre-restore database still held the old collection. This check confirms the catalogue transition and retained old database, while the coordinated external-member state remains unverified.

**NOT DONE — kill at every open, upgrade, backup and restore transition.** Existing before-stub and pre-publish failure seams are useful evidence but are not an exhaustive process-kill matrix. The suggested runner should snapshot a scratch directory, arm a deterministic named hook, stop the child process at the hook, then reopen and assert ownership, catalog bytes, backup integrity and job status. Run on both engines and a destination filesystem accepted by Obelisk.

**NOT DONE — method-by-method patch verification.** This review traced the central paths and indexed all 317 production Store pointer-receiver methods. The index is a static inventory of backend signals. It does not prove the runtime contract of every call. Confirm the operation-level transaction contract on both backends before choosing whether a legacy partial commit is an acknowledged consequence or an error to fix.

### Confirmed by inspection: compare-record memory rollback crosses a partial SQLite commit

AddCompareRun computes the retention deletes and replacement, then calls writeCatalog. On a returned error it restores the old in-memory compare run slice and next ID (store_drives.go:400–428). SQLite commit removes retired units first and proceeds through independently saved units before returning the joined unit error (catalogdb_store.go:240–305). Thus, if the replacement record cannot serialize, unrelated successful units such as the retired row deletion and next-ID write may already be durable, while memory has been reverted. The same structural issue exists for AddScanRecord (store_drives.go:235–275), though confirm that separately before claiming an empirical reproduction. A high-value regression test should refuse the new record after retention selects an old one and assert persisted last-good IDs on both engines, using a database read before a later save or close can mask the result.

### Additional review lead: event header and file references

DeleteEvent removes the event from the in-memory list before calling the SQLite-only fileClearEvent (store.go:3196–3221; catalogdb_files.go:467–472). If the SQL write fails, the method returns an error but leaves the removed header dirty in memory; a later unrelated save can persist it. The file.event_id column is not a foreign key into event (catalogdb_schema.go:63–83). A targeted fault seam should leave the event and assignments intact after a subsequent FlushPending. JSON updates both in-memory sets before its whole-document publication, so it has no equivalent early-return branch for the direct SQL error.

### Migration inventory

- JSON 0→1 stamps version on the identical pre-versioned structure. 1→2 constructs Location rows from former label/offsite pairs and preserves the legacy volume offsite flag. 2→3 introduces optional snapshots. 3→4 introduces optional events/templates and file-role metadata. 4→5 introduces conflict rows. 5→6 introduces plans. 6→7 introduces quarantine history. 7→8 remaps legacy file roles, snapshot roles and template route keys. 8→9 stamps previously missing per-copy keys, hashes and active tape metadata, retaining verification time while removing credit for copies missing identity. See store.go:972–1035 and the migration functions that follow. Missing additive fields are safe defaults and newer JSON opens read-only.
- SQLite 1→2 adds per-copy provenance columns with defaults and backfills copies in one migration transaction, updating db schema_version in that transaction. This is separate from catalog JSON schema 8→9. See catalogdb_copy_values.go:20–104. Newer SQLite schema opens read-only (catalogdb.go:321–325).
- JSON→SQLite import has its own migration registry replay, source hash/row/section checks, staged database publication, pre-SQLite exact-byte backup and legacy stub transition. It is not equivalent to reopening an already-migrated SQLite file. See catalogdb_migrate.go:149 onward. TestCatalogMove_RoundTripsEveryField, TestCatalogMove_IDSequencesContinue, TestCatalogMove_Fixtures, TestCatalogMove_RefusesFaults, TestCatalogMove_ResumesAfterStop and TestFrozenFixtures_BytesUnchanged cover distinct aspects.

### Scratch probe outcomes

Using a test overlay from /tmp on otherwise unchanged production source, TestR04ScratchCompareRetentionFault seeded an old comparison (48 hours), then tried to replace it with keep=1 and an unencodable year 10000. Both engines returned the intended timestamp error and exposed one live comparison. SQLite's durable comparison count was zero, while JSON's was one. The SQLite case failed the preservation invariant and the JSON case passed. Inspect durable state before close since later re-saving can replay the live state.

TestR04ScratchEventDeleteFault seeded a file assigned to one event, used the existing failFileWrite seam only around DeleteEvent, then removed the seam and called FlushPending. The refusal was reported. After flush SQLite had zero durable events and one durable file reference to the deleted event. The expected invariant is one event and one file assignment both before and after the later flush.
