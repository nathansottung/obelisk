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

NOT DONE. Benchmarks running on both engine selections.

## 3. Frozen fixture integrity and schema coverage

NOT DONE.

## 4. Import and portable export round trip

NOT DONE.

## 5. Crash persistence

NOT DONE.
