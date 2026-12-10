Status: IN PROGRESS

# Catalog, scale and compatibility

Reviewed main at `dd271ca66b47b0b0284de2241aa24b193dcd2274`. Read AGENTS.md and the decision ledger at workflow branch commit `009deebed96f1a9f41658b48855a622a0320230e`. Started 2026-12-09T22:05:02-05:00 Eastern.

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

`TestCatalogMove_RoundTripsEveryField`, `TestCatalogMove_Fixtures`, and the migration's row/section guard cases passed in the focused run. Migration writes a candidate database and compares record equality before replacing the original JSON with a forwarding stub. The matching end-to-end export test did not finish in this cloud environment because its export target is on overlayfs. SQLite-to-JSON losslessness is partial evidence here and requires the guarded end-to-end path on Linux and Windows CI. See `catalogdb_migrate.go:150–226` and `catalog_upgrade_test.go:301`.

## 5. Crash persistence

The real-binary v8 upgrade test passed after exporting `GOFLAGS=-buildvcs=false` to build from the immutable source archive. Two live-process ownership tests passed. That establishes that the upgraded catalog reopens once and that competing processes cannot acquire the live data directory. The existing `TestOwner_KilledOwnerRestarts` passed an actual kill/restart. The move fault tests and database backup refusal, quick-check and retention tests passed in the focused run. Restore's guard refused the cloud overlay before a usable restore could exercise a crash boundary.

**NOT DONE — kill at every open, upgrade, backup and restore transition.** Existing before-stub and pre-publish failure seams are useful evidence but are not an exhaustive process-kill matrix. The suggested runner should snapshot a scratch directory, arm a deterministic named hook, stop the child process at the hook, then reopen and assert ownership, catalog bytes, backup integrity and job status. Run on both engines and a destination filesystem accepted by Obelisk.

**NOT DONE — method-by-method patch verification.** This review traced the central Store entry points, transaction commits, job durability, schema migrations, and tested benchmarks. It did not individually verify all Store methods. Confirm the operation-level transaction contract on both backends before choosing whether a legacy partial commit is an acknowledged consequence or an error to fix.
