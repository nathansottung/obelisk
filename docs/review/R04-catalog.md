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

## Store engine and transaction boundaries

| Surface | JSON | SQLite | Checks and limits |
| --- | --- | --- | --- |
| Shared in-memory records (collections, folders, volumes, locations, events, templates, backup and dock sessions, profiles, assignments, key metadata, saved scan and comparison records) | Common Store mutators feed one catalog snapshot. JSON encoding must succeed before scratch publication. | Common Store mutators feed hashed per-record units. Changed units save under independent savepoints; successful siblings can commit when a unit fails. | store.go:1791–1925, catalogdb_rows.go:720–821, catalogdb_store.go:197–305. TestCatalogEngine_DifferentialExport exercises a normal-flow scenario, while TestCatalogEngine_WriteErrorsPropagate proves errors are reported and retried. The latter does not prove a multi-unit operation rolls back. |
| File records and versions (file iteration/lookup, search/stats, UpsertFileErr, backfill, bulk event reassignment, removal) | In-memory catalog/search index. The serialized snapshot carries file and version records. | Direct file and version SQL inside open Store write transaction. Each operation uses a savepoint. SQL readers share the open transaction when needed. Triggers preserve payload-listing identity when properties are changed or a file row is removed. | store_files.go:124–266, 416–525; catalogdb_files.go:434–515; catalogdb_schema.go:124–141. TestCatalogEngine_FailedFileUpdateLeavesNothingHalfDone, TestCatalogEngine_FileWritesCommitWithTheBatch and TestCatalogEngine_SearchMatchesAcrossEngines. File savepoints protect the individual operation, not subsequent related header operations. |
| Package listings, header and verification records | Package and embedded lists, copies, segments and events are part of the catalog. | Header, copies, segments and verification events are one catalog unit; large listing operations write direct rows inside an open transaction under a savepoint. | store_chunks.go:31–72, 224–293; catalogdb_chunks.go:91–134; catalogdb_rows.go:738–749. TestPackages_FailedAddLeavesNoRows, TestPackages_HeaderSavesKeepListingsAndSetReplaces and TestPackages_ProtectionAgreesAcrossEngines. |
| Plan maps, drive snapshots and drift items | Store keeps the corresponding lists with the parent header. | Specialized writer applies each changed header and its own child rows in a single savepoint; query methods page or read the underlying rows. | store_plans.go:142–315; store_drives.go:115–231,478–573; catalogdb_drives.go:27–71,128–216. TestPlans_MapsAgreeAcrossEngines, TestDrives_ResultsUnchangedBetweenEngines and TestDrift_FailedReplaceKeepsTheOldReport. A later unrelated record refusal still produces the per-unit partial-commit behavior described above. |
| Audit and job board | Audit is part of catalog.json. CompleteJob flushes pending catalog changes first, then publishes the jobs.json result separately, so process death between those publications can leave a completed mutation and an unfinished board state. | Audit is queued for flush. Job rows join the same transaction as pending catalog changes. Hard commit or job-row write failure rolls back that transaction. A rejected ordinary catalog unit sets the job FAILED while successful units may still land. Earlier batch commits are outside this transaction. | store.go:2143,4062; store_jobs.go:73–98,99–222; catalogdb_store.go:261–305. TestJobs_CompletionCommitsWithThePendingChanges, TestJobs_FailedFinalCommitRecordsNeitherTheJobNorItsChanges, TestJobs_AnUnwritableJobRowFailsTheWholeCommit and TestAudit_SameOnBothEnginesAfterReopen. |
| Batch and lifecycle | Time-based checkpoint writes and final flush. Save failures can leave changed live state waiting for a later flush. | Catalog snapshot units may be retried after failed commit, but SQL-only data in a rolled-back transaction cannot be reconstructed from memory and loss is reported. The job end path tracks lost generations. | store.go:1768–1810, 1863–1875, 1978–2052; catalogdb_store.go:291–304; store_backup.go:94–145. TestCatalogEngine_FailedCommitIsReportedAndMemoryKept, TestCatalogEngine_FailedCommitWithoutFileWritesLosesNothing and TestJobs_LostFileWritesFailTheJob. |
| Move, platform and version compatibility | JSON schema migrations mutate a copy with a pre-migration backup. A migrated directory exposes the high-schema legacy stub so old app versions refuse writes. | SQLite import stages a DB and validates it before publication; the importer verifies row counts and section compare. DB schema checks and writer locking are separate from JSON schema. Jobs can import from the legacy sidecar once. | store.go:1611–1755; catalogdb_migrate.go:149 and following; catalogdb_store.go:46 and following; store_jobs.go:234 and following. Import/move and round-trip tests support normal behavior, not every possible process-death point. |
| External artifacts | Catalog references to scan and comparison JSON files are written separately from their bytes. | Same file-plus-catalog division. SQL can commit a reference change separately from the producer's publication or cleanup of that artifact. | scanhistory.go:85–142, compare.go:239–287, store_drives.go:235–275,400–429. Distinguish harmless retained leftovers from invalid referenced/missing artifacts. |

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

## Store method index (317 methods)

AST-derived production pointer-receiver methods from the reviewed commit. Backend signals follow statically visible calls on the same Store receiver, stopping at persistence anchors. They identify review paths and do not substitute for transaction analysis. A dash means no recognized persistence signal in those calls. Callbacks, runtime aliases and external functions may add behavior.


### burner.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `AddBurnQueue` | 49 | coalesced save |
| `BurnQueues` | 60 | — |
| `BurnQueue` | 66 | — |
| `UpdateBurnQueue` | 77 | coalesced save |
| `ChunksInOpenBurnQueues` | 80 | — |

### catalog_export.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `writePortableCatalog` | 73 | DB snapshot, dispatch |

### conflicts.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `ReconcileConflicts` | 165 | coalesced save |
| `OpenConflictCount` | 211 | — |
| `Conflict` | 224 | — |
| `ResolveConflict` | 240 | be.fileDelete, be.fileGet, be.filePut, coalesced save, mark dirty |
| `ConflictViews` | 331 | be.fileScan, be.listingScan |

### destauth.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `CheckOutsideSources` | 333 | coalesced save |
| `CheckFileOutsideSources` | 381 | coalesced save |
| `AuthorizeDestination` | 572 | coalesced save |
| `inspectDestination` | 763 | coalesced save |

### destchoice.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `CheckDestination` | 124 | coalesced save |
| `checkFromInspection` | 135 | — |
| `coveringChoice` | 175 | — |
| `ChooseUseAnyway` | 207 | be.auditAdd, coalesced save, dispatch |
| `PreviewMakePrivate` | 307 | coalesced save |
| `ApplyMakePrivate` | 357 | be.auditAdd, coalesced save |
| `CreateDestination` | 549 | be.auditAdd, coalesced save |

### events.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `EventRollups` | 274 | be.fileScan, be.listingScan |

### job_load.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `loadJobs` | 103 | job save |
| `checkJobsAfterFailedReopen` | 108 | — |
| `loadJobsFrom` | 126 | job save |

### profiles.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `Protection` | 386 | be.fileScan, be.listingScan |
| `fileDimsForCollection` | 530 | be.listingScan |
| `FileStatuses` | 554 | be.fileScan, be.listingScan |
| `fileProtectionLocked` | 589 | — |
| `hasExplicitAssignmentLocked` | 598 | — |
| `ProtectionSummaries` | 658 | — |
| `ProtectionSummaryOf` | 664 | — |
| `replaceProtectionSummary` | 675 | coalesced save |
| `RecomputeProtection` | 691 | be.fileScan, be.listingScan, coalesced save |

### quarantine.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `ManagedRoots` | 106 | be.planHasSatisfied |
| `resolveQuarantine` | 163 | be.planHasSatisfied, coalesced save |
| `QuarantineTerritory` | 332 | be.planHasSatisfied, coalesced save |
| `QuarantineEligible` | 343 | be.planHasSatisfied, coalesced save |
| `hashVolumesLocked` | 379 | be.listingScan |
| `quarantineRefsLocked` | 414 | be.chunkFiles |
| `removeRefsLocked` | 760 | be.chunkFiles, be.chunkFilesPut, mark dirty |
| `restoreRefsLocked` | 800 | be.chunkFiles, be.chunkFilesPut, mark dirty |
| `QuarantineEntry` | 840 | — |
| `Quarantined` | 852 | — |
| `checkUnquarantineTarget` | 961 | coalesced save |

### restore_guard.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `checkNewRestoreFolder` | 332 | coalesced save |
| `outsideSourcesByIdentity` | 363 | coalesced save |

### source_gate.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `RegisterSource` | 183 | coalesced save |
| `refreshLiveOutputs` | 238 | — |
| `folderRecorded` | 269 | — |
| `refuseDataFolder` | 282 | — |
| `insertSource` | 299 | coalesced save |
| `sourceGeneration` | 327 | — |
| `decideOutput` | 339 | coalesced save |
| `reserveOutput` | 371 | coalesced save |
| `recordLive` | 387 | — |
| `claimWork` | 413 | — |
| `shareWork` | 435 | — |
| `reserveOutputPath` | 463 | coalesced save |
| `reserveOutputPathSnap` | 469 | coalesced save |
| `reserveOutputPaths` | 488 | coalesced save |
| `reserveOutputFiles` | 513 | coalesced save |
| `liveOutputCount` | 567 | — |

### source_lookup.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `sourceSnapshot` | 53 | coalesced save |
| `startSourceLookup` | 82 | coalesced save |
| `stalledSourceRefs` | 117 | — |
| `resolveSource` | 128 | coalesced save |

### store.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `scopeDisplay` | 72 | — |
| `buildFileIndexLocked` | 1354 | — |
| `finishOpen` | 1611 | coalesced save |
| `seedBuiltinProfilesLocked` | 1699 | — |
| `ReadOnly` | 1726 | — |
| `runMigrations` | 1736 | — |
| `backupBeforeMigrate` | 1749 | — |
| `changedLocked` | 1768 | mark dirty |
| `noteLostLocked` | 1776 | — |
| `lostSinceLocked` | 1784 | — |
| `save` | 1791 | coalesced save, dispatch |
| `writeCatalog` | 1812 | JSON whole-file, SQLite transaction, dispatch |
| `writeGateLocked` | 1829 | — |
| `commitDBLocked` | 1863 | SQLite transaction, be.commit |
| `writeCatalogJSON` | 1877 | JSON whole-file |
| `UsesDatabase` | 1932 | — |
| `Close` | 1936 | be.close, dispatch |
| `releaseOwnerLocked` | 1958 | — |
| `BeginBatch` | 1978 | — |
| `SaveGen` | 1985 | — |
| `ChangedSince` | 1993 | — |
| `FlushPending` | 2003 | dispatch |
| `EndBatch` | 2036 | dispatch |
| `dailyBackup` | 2073 | — |
| `notePersist` | 2122 | — |
| `next` | 2128 | — |
| `Log` | 2133 | be.auditAdd, coalesced save |
| `auditLocked` | 2143 | be.auditAdd |
| `LastAudit` | 2154 | be.lastAudit |
| `AddCollection` | 2173 | coalesced save |
| `AddCollectionKind` | 2180 | coalesced save |
| `Collections` | 2198 | — |
| `Collection` | 2204 | — |
| `SetCollectionIntegrity` | 2217 | coalesced save |
| `SetCollectionRetired` | 2233 | be.auditAdd, coalesced save |
| `RemoveCollection` | 2270 | be.fileDelete, coalesced save, mark dirty |
| `FoldersOf` | 2404 | — |
| `sourceFolders` | 2417 | — |
| `recordFolderVolume` | 2431 | coalesced save |
| `SourceRoots` | 2448 | — |
| `AssertOutsideSources` | 2482 | — |
| `UpsertUnionFiles` | 2524 | be.filePut, be.fileScan, coalesced save, mark dirty |
| `SetVersionsRetained` | 2579 | — |
| `Flush` | 2588 | coalesced save |
| `Search` | 2607 | be.fileScan, be.listingScan |
| `AddChunkErr` | 2747 | be.chunkFilesPut, coalesced save, mark dirty |
| `Chunk` | 2770 | — |
| `Chunks` | 2781 | — |
| `ChunkedFileHashes` | 2796 | be.listingScan |
| `ChunkedFileIDs` | 2808 | be.listingScan |
| `UpdateChunkErr` | 2823 | coalesced save |
| `UpdateChunk` | 2829 | coalesced save |
| `AppendVerifyEventErr` | 2835 | coalesced save |
| `AppendVerifyEvent` | 2851 | coalesced save |
| `ensureUnregisteredLocked` | 2855 | — |
| `EnsureUnregistered` | 2867 | coalesced save |
| `AddVolume` | 2875 | coalesced save |
| `Volumes` | 2889 | — |
| `Volume` | 2895 | — |
| `VolumeByBarcode` | 2906 | — |
| `VolumeBySerial` | 2923 | — |
| `VolumesWithSerial` | 2926 | — |
| `VolumeByIdentity` | 2954 | — |
| `UpdateVolume` | 2995 | coalesced save |
| `locationsMapLocked` | 3015 | — |
| `AddLocation` | 3023 | coalesced save |
| `Locations` | 3033 | — |
| `Location` | 3039 | — |
| `UpdateLocation` | 3053 | coalesced save |
| `SetVolumeLocation` | 3069 | coalesced save |
| `LocationStats` | 3103 | — |
| `AppendSmartSnapshot` | 3142 | coalesced save |
| `AddEvent` | 3155 | coalesced save |
| `Events` | 3168 | — |
| `Event` | 3182 | — |
| `UpdateEvent` | 3194 | coalesced save |
| `DeleteEvent` | 3196 | be.fileClearEvent, coalesced save, mark dirty |
| `AssignFilesToEvent` | 3226 | be.fileSetEvent, coalesced save |
| `AddTemplate` | 3257 | coalesced save |
| `Templates` | 3270 | — |
| `Template` | 3285 | — |
| `UpdateTemplate` | 3297 | coalesced save |
| `DeleteTemplate` | 3301 | coalesced save |
| `AddBackupSession` | 3317 | coalesced save |
| `UpdateBackupSession` | 3330 | coalesced save |
| `KeptVersionRuns` | 3345 | — |
| `BackupSessions` | 3361 | — |
| `seedBuiltinTemplateLocked` | 3428 | — |
| `AddTapeCheck` | 3442 | coalesced save |
| `LastTapeCheck` | 3453 | — |
| `TapeChecks` | 3464 | — |
| `AddDockSession` | 3472 | coalesced save |
| `DockSession` | 3486 | — |
| `ActiveDockSession` | 3499 | — |
| `DockSessions` | 3511 | — |
| `UpdateDockSession` | 3517 | coalesced save |
| `RecordDockDrive` | 3527 | coalesced save |
| `NextBarcode` | 3553 | — |
| `RecordCopy` | 3583 | coalesced save |
| `CreditCopyCheck` | 3656 | coalesced save |
| `copiesReadLocked` | 3696 | — |
| `SupersedeCopy` | 3784 | coalesced save |
| `Profiles` | 3825 | — |
| `Profile` | 3838 | — |
| `profileLocked` | 3844 | — |
| `AddProfile` | 3855 | coalesced save |
| `uniqueProfileIDLocked` | 3870 | — |
| `UpdateProfile` | 3883 | coalesced save |
| `DeleteProfile` | 3906 | coalesced save |
| `profileUsersLocked` | 3931 | — |
| `Assignments` | 3953 | — |
| `AssignmentsOf` | 3959 | — |
| `SetAssignment` | 3975 | coalesced save |
| `resolveProfileLocked` | 4003 | — |
| `AddKeyMeta` | 4025 | coalesced save |
| `KeyMetas` | 4031 | — |
| `saveJobs` | 4062 | SQLite transaction, job save |
| `writeJobsRows` | 4122 | — |
| `NewJob` | 4150 | job save |
| `SetJob` | 4180 | job save |
| `FinishJob` | 4260 | job save |
| `AppendJobArtifact` | 4319 | job save |
| `SetJobArtifacts` | 4333 | job save |
| `Job` | 4373 | — |
| `SetJobTelemetry` | 4385 | — |
| `SetJobResult` | 4398 | job save |
| `Jobs` | 4410 | — |

### store_backup.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `dailyBackupDBLocked` | 27 | — |
| `waitBackups` | 52 | — |
| `runningJobsLocked` | 55 | — |
| `RunningJobs` | 66 | — |
| `snapshotDB` | 85 | DB all pending, DB snapshot, be.snapshot |
| `commitAllLocked` | 96 | DB all pending, dispatch |
| `closeWithCopy` | 118 | DB all pending, be.close, be.snapshot |
| `heldLocked` | 160 | — |
| `holdEdits` | 173 | dispatch |
| `savePending` | 204 | dispatch |
| `setHeld` | 221 | — |
| `isClosed` | 229 | — |
| `snapshotDBBytes` | 237 | DB snapshot |

### store_chunks.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `chunkListLocked` | 31 | be.chunkFiles |
| `setChunkListLocked` | 42 | be.chunkFilesPut, mark dirty |
| `setChunkListsLocked` | 48 | be.chunkFilesPut, mark dirty |
| `chunksLocked` | 75 | — |
| `chunkOrdLocked` | 78 | — |
| `eachListingLocked` | 96 | be.listingScan |
| `listingsOfFilesLocked` | 128 | be.listingScan |
| `unlinkedListingsLocked` | 160 | be.unlinkedListings |
| `ChunkFiles` | 193 | be.chunkFiles |
| `ChunkUnknownFiles` | 199 | be.chunkFiles |
| `chunkList` | 203 | be.chunkFiles |
| `chunkLocked` | 214 | — |
| `SetChunkFiles` | 224 | be.chunkFilesPut, coalesced save, mark dirty |
| `SetChunkUnknownFiles` | 229 | be.chunkFilesPut, coalesced save, mark dirty |
| `SetChunkLists` | 236 | be.chunkFilesPut, coalesced save, mark dirty |
| `setChunkList` | 244 | be.chunkFilesPut, coalesced save, mark dirty |
| `setChunkLists` | 248 | be.chunkFilesPut, coalesced save, mark dirty |
| `SetChunkSegments` | 261 | coalesced save |
| `UpdateSegment` | 269 | coalesced save |
| `CopyKeyRefs` | 417 | — |
| `pinCopyValues` | 438 | coalesced save |
| `copyValuesAt` | 454 | — |
| `isUnregisteredLocked` | 484 | — |
| `verifiedCopyOn` | 494 | — |
| `RefilledFrom` | 511 | coalesced save |
| `dropNotedTapes` | 534 | — |
| `noteOldTapes` | 544 | — |
| `fileCopiesLocked` | 570 | be.listingScan |
| `PackageRecord` | 597 | be.chunkFiles |
| `PackageHeaders` | 621 | — |

### store_copies.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `copyFolders` | 58 | — |
| `replacedByWriteLocked` | 78 | — |
| `RetireOverwrittenCopy` | 131 | coalesced save |
| `RecordWrittenCopy` | 154 | coalesced save |
| `RecordAdoptedCopy` | 186 | coalesced save |
| `RetireOverwrittenSpan` | 202 | coalesced save |
| `RecordSpanCopy` | 277 | coalesced save |
| `spanSetID` | 326 | — |
| `copyPathWithID` | 338 | — |
| `CreditPackageCheck` | 392 | coalesced save |
| `SettleCopyConflict` | 595 | coalesced save |

### store_drives.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `snapshotLocked` | 101 | — |
| `PutVolumeSnapshot` | 115 | be.snapshotPut, coalesced save, mark dirty |
| `VolumeSnapshot` | 145 | — |
| `VolumeSnapshots` | 155 | — |
| `SnapshotFiles` | 170 | be.snapFilePage |
| `SnapshotFileList` | 217 | be.snapFilePage |
| `AddScanRecord` | 235 | dispatch |
| `ScanFileListsInUse` | 278 | — |
| `scanFileLists` | 289 | — |
| `ScanRecords` | 312 | — |
| `AllScanRecords` | 326 | — |
| `scanByID` | 338 | — |
| `latestCompleteScan` | 352 | — |
| `SetReference` | 364 | coalesced save |
| `Reference` | 376 | — |
| `AddCompareRun` | 400 | dispatch |
| `CompareRuns` | 432 | — |
| `CompareRun` | 443 | — |
| `ReplaceDriftReport` | 478 | be.driftPut, coalesced save, mark dirty |
| `driftLocked` | 505 | — |
| `DriftReport` | 516 | — |
| `DriftReports` | 526 | — |
| `DriftItems` | 538 | be.driftItems |
| `driftItemsLocked` | 544 | be.driftItems |
| `DriftReportWithItems` | 557 | be.driftItems |
| `compareFileLists` | 575 | — |

### store_files.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `eachFileLocked` | 124 | be.fileScan |
| `fileLocked` | 158 | be.fileGet |
| `putFileLocked` | 172 | be.filePut, mark dirty |
| `deleteFilesLocked` | 201 | be.fileDelete, mark dirty |
| `fileIter` | 231 | be.filePage, be.fileScan |
| `FilesOf` | 283 | be.filePage, be.fileScan |
| `AllFiles` | 289 | be.filePage, be.fileScan |
| `FileByID` | 307 | be.fileGet |
| `FilesOfEvent` | 318 | be.filePage, be.fileScan |
| `FilesWithVersions` | 325 | be.filePage, be.fileScan |
| `FileStats` | 330 | be.fileStats |
| `ExtTally` | 346 | be.fileScan |
| `UpsertFile` | 403 | be.fileByKey, be.filePut, mark dirty |
| `UpsertFileErr` | 416 | be.fileByKey, be.filePut, mark dirty |
| `BackfillFileMedia` | 476 | be.fileGet, be.filePut, coalesced save, mark dirty |
| `handOut` | 530 | — |
| `releaseFile` | 539 | — |

### store_jobs.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `jobsInDB` | 36 | — |
| `CompleteJob` | 73 | SQLite transaction, dispatch, job save |
| `completeJobDB` | 99 | SQLite transaction |
| `commitJobsLocked` | 165 | SQLite transaction |
| `commitBoardLocked` | 178 | SQLite transaction |
| `loadJobsDB` | 234 | SQLite transaction, be.jobsLoad |
| `recordFinishedJob` | 302 | job save |

### store_plans.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `planLocked` | 131 | — |
| `AddPlanErr` | 142 | be.planPut, coalesced save, mark dirty |
| `Plans` | 176 | — |
| `Plan` | 188 | — |
| `PlanMaps` | 198 | be.planEntries |
| `planMapsLocked` | 208 | be.planEntries |
| `EditPlan` | 244 | be.planPut, coalesced save, mark dirty |
| `UpdatePlan` | 265 | be.planPut, coalesced save, mark dirty |
| `ChangePlan` | 268 | be.planPut, coalesced save, mark dirty |
| `changePlanLocked` | 277 | be.planPut, coalesced save, mark dirty |
| `DeletePlan` | 305 | coalesced save |
| `planHasSatisfiedLocked` | 320 | be.planHasSatisfied |
| `plansLocked` | 330 | — |

### treemap.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `levelAggregate` | 129 | be.driftItems, be.fileScan, be.listingScan |
| `Treemap` | 399 | be.driftItems, be.fileScan, be.listingScan |
| `FolderTree` | 476 | be.driftItems, be.fileScan, be.listingScan |
| `ExploreStats` | 595 | be.fileScan |

### versions.go

| Store method | Line | Backend or persistence signals |
| --- | --- | --- |
| `FileVersions` | 68 | be.fileGet, be.listingScan, be.unlinkedListings |
