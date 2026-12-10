Status: IN PROGRESS

# Tests and documentation review

Product checkout at main `dd271ca66b47b0b0284de2241aa24b193dcd2274`. Shared task rules and decision IDs were read from branch `obk-p001-ledger` at `009deeb`. Go 1.27.0, PAR2 0.8.1 and GnuPG 2.4.7. All test instrumentation and outputs are confined to scratch copies. The report is the only branch diff.

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D38 | partly | Three uncached coverage attempts per engine stopped at the same test panic | Both engine CI jobs documented | Cloud overlay blocks valid destination-write results. | Medium | .github/workflows/ci.yml:67, .github/workflows/ci.yml:163, .github/workflows/ci.yml:327 |
| D61 | partly | Current JSON round-trip and frozen compatibility cases tracked | Fixture policy in AGENTS and CONTRIBUTING | Release-specific fixture completeness needs a format-by-format inventory. | Medium | schema_test.go:18, frozen_fixture_test.go:1 |
| D118 | partly | Reviewed handbook, README, Roadmap, Status and Known Issues | User-facing docs | Some broad safety/privacy claims need narrower wording. | Medium | docs/handbook/00-what-is-this.md:49 |

## Step 1. Coverage and outcomes

Three uncached full-suite commands ran per engine. All six stopped at the same destination test panic. Destination-write tests hit the overlay refusal and cannot be counted as valid on this host. An earlier unpinned attempt for each engine was stopped before completion when PAR2 contention impeded progress. The measured repeats use a single allowed CPU per engine. Results come from terminal JSON events only. The matching first failures were an overlay-root refusal followed by a nil dereference in `TestDestAuth_SidecarAndCleanupObeyAuthority`; neither engine flushed a complete coverage profile. See [destauth_test.go](../../destauth_test.go). The five scratch mutation baselines and the read-only sample ran independently. Go vet passed. The known-failure gate exited 1 after each attempt, reporting 72 failures with SQLite, 73 with JSON and seven must-pass tests that did not run after each abort.

<!-- coverage-start -->
### Outcome counts through the last completed run

| Engine | Attempt | Exit | Top-level pass | Top-level fail | Top-level skip | Coverage blocks |
| --- | --- | --- | --- | --- | --- | --- |
| sqlite | 1 | 1 | 198 | 72 | 15 | 0 files |
| sqlite | 2 | 1 | 198 | 72 | 15 | 0 files |
| sqlite | 3 | 1 | 198 | 72 | 15 | 0 files |
| json | 1 | 1 | 206 | 73 | 6 | 0 files |
| json | 2 | 1 | 206 | 73 | 6 | 0 files |
| json | 3 | 1 | 206 | 73 | 6 | 0 files |

### Skip reasons (union of completed attempts)

| Engine | Test | Reason |
| --- | --- | --- |
| sqlite | `TestCatalogDBEngineScale` | catalogdb_scale_test.go:28: set OBELISK_SCALE=1 to run the SQLite engine benchmark |
| sqlite | `TestCatalogDBRoundTrip1M` | catalogdb_migrate_test.go:586: set OBELISK_SCALE=1 to run the million-file move |
| sqlite | `TestCatalogScale` | catalog_scale_test.go:22: set OBELISK_SCALE=1 to run the large-catalog benchmark |
| sqlite | `TestDestVolume_AuthorizeWithOfflineRecordedSource` | destauth_decision_test.go:118: this filesystem has no readable volume identity |
| sqlite | `TestDestVolume_RecordsSourceVolume` | destauth_decision_test.go:150: this filesystem has no readable volume identity |
| sqlite | `TestOpenStore_ExistingCatalogReopensIntact` | catalog_open_test.go:759: catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| sqlite | `TestOpenStore_FreshDirectoryStillInitializes` | catalog_open_test.go:708: catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| sqlite | `TestOpenStore_NewerSchemaStillOpensReadOnly` | catalog_open_test.go:674: catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| sqlite | `TestOpenStore_NotExistShapesAllInitialize` | catalog_open_test.go:734: catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| sqlite | `TestOpenStore_UnreadableCatalogFailsClosed` | catalog_open_test.go:521: catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| sqlite | `TestOpenStore_ZeroLengthCatalogIsDamagedNotNew` | catalog_open_test.go:601: catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| sqlite | `TestPathAtOrUnder_BareDriveLetter` | cardcheck_copies_test.go:509: drive letters are a Windows path form |
| sqlite | `TestPersistObserver_SeesBackupPrune` | catalog_open_test.go:431: catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| sqlite | `TestPersistObserver_SeesRealMutations` | catalog_open_test.go:330: catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| sqlite | `TestRestoreAppBackup_FailedPublishPreservesExistingFile` | atomic_replace_test.go:245: catalog.json behaviour; on the database engine: the catalog database is swapped in by one rename; the TestAppBackupDB_ tests cover a refused swap |
| json | `TestCatalogDBEngineScale` | catalogdb_scale_test.go:28: set OBELISK_SCALE=1 to run the SQLite engine benchmark |
| json | `TestCatalogDBRoundTrip1M` | catalogdb_migrate_test.go:586: set OBELISK_SCALE=1 to run the million-file move |
| json | `TestCatalogScale` | catalog_scale_test.go:22: set OBELISK_SCALE=1 to run the large-catalog benchmark |
| json | `TestDestVolume_AuthorizeWithOfflineRecordedSource` | destauth_decision_test.go:118: this filesystem has no readable volume identity |
| json | `TestDestVolume_RecordsSourceVolume` | destauth_decision_test.go:150: this filesystem has no readable volume identity |
| json | `TestPathAtOrUnder_BareDriveLetter` | cardcheck_copies_test.go:509: drive letters are a Windows path form |

### Sampled statement coverage

Full coverage is unavailable if the test binary panics before writing its profile. The sampled profile below covers only the explicitly selected read-only, catalog, tree, card, SMART and tape parsing cases. The figures are useful for evidence about those cases and should not serve as a repository-wide CI floor.

<details><summary>Per-file sampled percentages</summary>

| File | SQLite | JSON |
| --- | --- | --- |
| [adopt.go](../../adopt.go) | 0.0% (0/318) | 0.0% (0/318) |
| [app_helpers.go](../../app_helpers.go) | 19.2% (5/26) | 19.2% (5/26) |
| [app_shutdown.go](../../app_shutdown.go) | 0.0% (0/6) | 0.0% (0/6) |
| [appbackup.go](../../appbackup.go) | 0.0% (0/554) | 0.0% (0/554) |
| [bagit.go](../../bagit.go) | 1.1% (2/185) | 1.1% (2/185) |
| [browse.go](../../browse.go) | 4.7% (3/64) | 4.7% (3/64) |
| [burn_manifest.go](../../burn_manifest.go) | 0.0% (0/69) | 0.0% (0/69) |
| [burnargs.go](../../burnargs.go) | 0.7% (1/144) | 0.7% (1/144) |
| [burncmd.go](../../burncmd.go) | 0.0% (0/48) | 0.0% (0/48) |
| [burner.go](../../burner.go) | 0.0% (0/230) | 0.0% (0/230) |
| [cardcheck.go](../../cardcheck.go) | 89.1% (294/330) | 89.1% (294/330) |
| [catalog_export.go](../../catalog_export.go) | 0.0% (0/41) | 0.0% (0/41) |
| [catalog_lost.go](../../catalog_lost.go) | 0.0% (0/2) | 0.0% (0/2) |
| [catalog_upgrade.go](../../catalog_upgrade.go) | 0.0% (0/60) | 0.0% (0/60) |
| [catalogdb.go](../../catalogdb.go) | 68.7% (134/195) | 68.7% (134/195) |
| [catalogdb_backup.go](../../catalogdb_backup.go) | 42.7% (122/286) | 42.7% (122/286) |
| [catalogdb_chunks.go](../../catalogdb_chunks.go) | 39.3% (46/117) | 17.1% (20/117) |
| [catalogdb_copy_values.go](../../catalogdb_copy_values.go) | 11.5% (14/122) | 11.5% (14/122) |
| [catalogdb_drives.go](../../catalogdb_drives.go) | 17.9% (24/134) | 7.5% (10/134) |
| [catalogdb_files.go](../../catalogdb_files.go) | 70.3% (211/300) | 56.7% (170/300) |
| [catalogdb_fs_linux.go](../../catalogdb_fs_linux.go) | 75.0% (6/8) | 75.0% (6/8) |
| [catalogdb_jobs.go](../../catalogdb_jobs.go) | 49.2% (31/63) | 49.2% (31/63) |
| [catalogdb_lock_unix.go](../../catalogdb_lock_unix.go) | 66.7% (2/3) | 66.7% (2/3) |
| [catalogdb_migrate.go](../../catalogdb_migrate.go) | 9.8% (44/448) | 9.8% (44/448) |
| [catalogdb_rows.go](../../catalogdb_rows.go) | 56.6% (443/782) | 55.9% (437/782) |
| [catalogdb_store.go](../../catalogdb_store.go) | 66.3% (110/166) | 66.3% (110/166) |
| [classify.go](../../classify.go) | 77.0% (87/113) | 77.0% (87/113) |
| [compare.go](../../compare.go) | 72.2% (104/144) | 72.2% (104/144) |
| [compare_routes.go](../../compare_routes.go) | 70.9% (90/127) | 70.9% (90/127) |
| [config.go](../../config.go) | 35.6% (89/250) | 35.6% (89/250) |
| [conflicts.go](../../conflicts.go) | 0.0% (0/229) | 0.0% (0/229) |
| [copy_id.go](../../copy_id.go) | 0.0% (0/24) | 0.0% (0/24) |
| [datamap.go](../../datamap.go) | 0.0% (0/121) | 0.0% (0/121) |
| [dataowner.go](../../dataowner.go) | 58.5% (38/65) | 58.5% (38/65) |
| [destauth.go](../../destauth.go) | 12.1% (59/487) | 12.1% (59/487) |
| [destauth_linux.go](../../destauth_linux.go) | 52.0% (13/25) | 52.0% (13/25) |
| [destchoice.go](../../destchoice.go) | 0.0% (0/276) | 0.0% (0/276) |
| [destpolicy_linux.go](../../destpolicy_linux.go) | 0.0% (0/79) | 0.0% (0/79) |
| [destprivate_other.go](../../destprivate_other.go) | 0.0% (0/2) | 0.0% (0/2) |
| [destroot_stage.go](../../destroot_stage.go) | 0.0% (0/122) | 0.0% (0/122) |
| [destructive.go](../../destructive.go) | 1.2% (2/171) | 1.2% (2/171) |
| [destructive_ops.go](../../destructive_ops.go) | 3.3% (7/209) | 3.3% (7/209) |
| [deststage_noreplace_linux.go](../../deststage_noreplace_linux.go) | 0.0% (0/4) | 0.0% (0/4) |
| [deststage_noreplace_unix.go](../../deststage_noreplace_unix.go) | 0.0% (0/4) | 0.0% (0/4) |
| [deststage_unix.go](../../deststage_unix.go) | 0.0% (0/93) | 0.0% (0/93) |
| [deviceid.go](../../deviceid.go) | 0.0% (0/35) | 0.0% (0/35) |
| [deviceid_parse.go](../../deviceid_parse.go) | 4.4% (6/136) | 4.4% (6/136) |
| [deviceid_unix.go](../../deviceid_unix.go) | 0.0% (0/74) | 0.0% (0/74) |
| [dirsync_unix.go](../../dirsync_unix.go) | 80.0% (4/5) | 80.0% (4/5) |
| [diskfree_unix.go](../../diskfree_unix.go) | 0.0% (0/6) | 0.0% (0/6) |
| [dock.go](../../dock.go) | 32.9% (183/556) | 32.9% (183/556) |
| [dock_mounts_unix.go](../../dock_mounts_unix.go) | 55.6% (15/27) | 55.6% (15/27) |
| [drift.go](../../drift.go) | 0.0% (0/206) | 0.0% (0/206) |
| [dvdisaster.go](../../dvdisaster.go) | 0.0% (0/71) | 0.0% (0/71) |
| [escrow.go](../../escrow.go) | 0.0% (0/322) | 0.0% (0/322) |
| [escrow_docs.go](../../escrow_docs.go) | 0.0% (0/254) | 0.0% (0/254) |
| [events.go](../../events.go) | 0.0% (0/172) | 0.0% (0/172) |
| [exif.go](../../exif.go) | 18.0% (20/111) | 18.0% (20/111) |
| [export_gate.go](../../export_gate.go) | 5.0% (2/40) | 5.0% (2/40) |
| [export_names.go](../../export_names.go) | 0.0% (0/130) | 0.0% (0/130) |
| [exports.go](../../exports.go) | 0.0% (0/324) | 0.0% (0/324) |
| [finalize.go](../../finalize.go) | 0.0% (0/317) | 0.0% (0/317) |
| [formats.go](../../formats.go) | 20.8% (20/96) | 20.8% (20/96) |
| [gpgpin.go](../../gpgpin.go) | 0.0% (0/25) | 0.0% (0/25) |
| [gui_catalog.go](../../gui_catalog.go) | 0.0% (0/240) | 0.0% (0/240) |
| [gui_encoding.go](../../gui_encoding.go) | 0.0% (0/24) | 0.0% (0/24) |
| [gui_inventory.go](../../gui_inventory.go) | 0.0% (0/289) | 0.0% (0/289) |
| [gui_inventory_other.go](../../gui_inventory_other.go) | 0.0% (0/3) | 0.0% (0/3) |
| [gui_inventory_scope.go](../../gui_inventory_scope.go) | 0.0% (0/79) | 0.0% (0/79) |
| [hardening.go](../../hardening.go) | 0.0% (0/90) | 0.0% (0/90) |
| [hashing.go](../../hashing.go) | 61.1% (11/18) | 61.1% (11/18) |
| [heldsettings.go](../../heldsettings.go) | 0.0% (0/54) | 0.0% (0/54) |
| [home.go](../../home.go) | 0.0% (0/309) | 0.0% (0/309) |
| [incremental.go](../../incremental.go) | 0.0% (0/394) | 0.0% (0/394) |
| [inference.go](../../inference.go) | 0.0% (0/159) | 0.0% (0/159) |
| [integrity.go](../../integrity.go) | 0.0% (0/75) | 0.0% (0/75) |
| [job_load.go](../../job_load.go) | 18.1% (15/83) | 18.1% (15/83) |
| [key_placement.go](../../key_placement.go) | 0.0% (0/63) | 0.0% (0/63) |
| [keystore_lock.go](../../keystore_lock.go) | 0.0% (0/186) | 0.0% (0/186) |
| [keystore_rules.go](../../keystore_rules.go) | 0.0% (0/77) | 0.0% (0/77) |
| [keystore_validation.go](../../keystore_validation.go) | 18.8% (25/133) | 18.8% (25/133) |
| [label.go](../../label.go) | 2.2% (2/91) | 2.2% (2/91) |
| [leftovers.go](../../leftovers.go) | 3.6% (2/56) | 3.6% (2/56) |
| [ltfs_unix.go](../../ltfs_unix.go) | 0.0% (0/38) | 0.0% (0/38) |
| [main.go](../../main.go) | 9.1% (198/2180) | 9.1% (198/2180) |
| [meminfo.go](../../meminfo.go) | 0.0% (0/1) | 0.0% (0/1) |
| [meminfo_linux.go](../../meminfo_linux.go) | 0.0% (0/17) | 0.0% (0/17) |
| [metadata.go](../../metadata.go) | 16.3% (7/43) | 16.3% (7/43) |
| [migrate.go](../../migrate.go) | 0.0% (0/118) | 0.0% (0/118) |
| [mirror.go](../../mirror.go) | 0.0% (0/375) | 0.0% (0/375) |
| [mirror_previous.go](../../mirror_previous.go) | 0.0% (0/170) | 0.0% (0/170) |
| [mirror_previous_gate.go](../../mirror_previous_gate.go) | 3.5% (2/57) | 3.5% (2/57) |
| [optical.go](../../optical.go) | 0.0% (0/6) | 0.0% (0/6) |
| [outfolder.go](../../outfolder.go) | 0.0% (0/254) | 0.0% (0/254) |
| [ownerfile_other.go](../../ownerfile_other.go) | 55.6% (5/9) | 55.6% (5/9) |
| [paperkey.go](../../paperkey.go) | 0.0% (0/110) | 0.0% (0/110) |
| [per_copy.go](../../per_copy.go) | 0.0% (0/270) | 0.0% (0/270) |
| [perf.go](../../perf.go) | 0.0% (0/101) | 0.0% (0/101) |
| [physdisk_leaves.go](../../physdisk_leaves.go) | 0.0% (0/61) | 0.0% (0/61) |
| [physdisk_linux.go](../../physdisk_linux.go) | 0.0% (0/69) | 0.0% (0/69) |
| [pipeline.go](../../pipeline.go) | 7.1% (71/1004) | 7.1% (71/1004) |
| [plans.go](../../plans.go) | 0.0% (0/633) | 0.0% (0/633) |
| [privacy.go](../../privacy.go) | 0.0% (0/52) | 0.0% (0/52) |
| [proccpu_linux.go](../../proccpu_linux.go) | 0.0% (0/15) | 0.0% (0/15) |
| [profiles.go](../../profiles.go) | 7.5% (27/361) | 7.5% (27/361) |
| [progpath.go](../../progpath.go) | 0.0% (0/6) | 0.0% (0/6) |
| [publish_absent_other.go](../../publish_absent_other.go) | 100.0% (1/1) | 100.0% (1/1) |
| [quarantine.go](../../quarantine.go) | 3.1% (15/485) | 3.1% (15/485) |
| [recoverykit.go](../../recoverykit.go) | 0.0% (0/296) | 0.0% (0/296) |
| [removal.go](../../removal.go) | 0.0% (0/42) | 0.0% (0/42) |
| [rename_retry.go](../../rename_retry.go) | 52.5% (31/59) | 52.5% (31/59) |
| [rename_retry_other.go](../../rename_retry_other.go) | 100.0% (1/1) | 100.0% (1/1) |
| [restore_guard.go](../../restore_guard.go) | 0.0% (0/227) | 0.0% (0/227) |
| [retention.go](../../retention.go) | 7.4% (2/27) | 7.4% (2/27) |
| [scanhistory.go](../../scanhistory.go) | 58.8% (80/136) | 58.8% (80/136) |
| [scratch.go](../../scratch.go) | 31.9% (110/345) | 31.9% (110/345) |
| [scratch_unix.go](../../scratch_unix.go) | 0.0% (0/1) | 0.0% (0/1) |
| [session_auth.go](../../session_auth.go) | 0.0% (0/272) | 0.0% (0/272) |
| [session_private_unix.go](../../session_private_unix.go) | 0.0% (0/25) | 0.0% (0/25) |
| [session_signin.go](../../session_signin.go) | 0.0% (0/196) | 0.0% (0/196) |
| [setup.go](../../setup.go) | 0.0% (0/82) | 0.0% (0/82) |
| [smart.go](../../smart.go) | 60.2% (59/98) | 60.2% (59/98) |
| [smart_unix.go](../../smart_unix.go) | 0.0% (0/32) | 0.0% (0/32) |
| [snapshot.go](../../snapshot.go) | 44.1% (128/290) | 44.1% (128/290) |
| [source_gate.go](../../source_gate.go) | 30.7% (84/274) | 30.7% (84/274) |
| [source_lookup.go](../../source_lookup.go) | 7.1% (7/99) | 7.1% (7/99) |
| [source_unavailable_other.go](../../source_unavailable_other.go) | 0.0% (0/2) | 0.0% (0/2) |
| [space.go](../../space.go) | 0.0% (0/81) | 0.0% (0/81) |
| [span.go](../../span.go) | 0.0% (0/356) | 0.0% (0/356) |
| [staged_swap.go](../../staged_swap.go) | 3.7% (3/81) | 3.7% (3/81) |
| [stenc.go](../../stenc.go) | 0.0% (0/159) | 0.0% (0/159) |
| [store.go](../../store.go) | 38.5% (625/1625) | 38.4% (624/1625) |
| [store_backup.go](../../store_backup.go) | 16.7% (19/114) | 16.7% (19/114) |
| [store_chunks.go](../../store_chunks.go) | 18.0% (55/306) | 18.3% (56/306) |
| [store_copies.go](../../store_copies.go) | 0.0% (0/348) | 0.0% (0/348) |
| [store_drives.go](../../store_drives.go) | 55.9% (176/315) | 57.1% (180/315) |
| [store_files.go](../../store_files.go) | 57.6% (152/264) | 58.7% (155/264) |
| [store_jobs.go](../../store_jobs.go) | 27.1% (45/166) | 27.1% (45/166) |
| [store_plans.go](../../store_plans.go) | 0.0% (0/163) | 0.0% (0/163) |
| [swapgate.go](../../swapgate.go) | 0.0% (0/85) | 0.0% (0/85) |
| [swapgate_http.go](../../swapgate_http.go) | 0.0% (0/18) | 0.0% (0/18) |
| [tape.go](../../tape.go) | 14.4% (15/104) | 14.4% (15/104) |
| [tape_parsers.go](../../tape_parsers.go) | 21.0% (35/167) | 21.0% (35/167) |
| [tarpkg.go](../../tarpkg.go) | 0.0% (0/133) | 0.0% (0/133) |
| [templates.go](../../templates.go) | 0.0% (0/123) | 0.0% (0/123) |
| [toolconfig.go](../../toolconfig.go) | 0.0% (0/47) | 0.0% (0/47) |
| [tools.go](../../tools.go) | 0.0% (0/44) | 0.0% (0/44) |
| [treemap.go](../../treemap.go) | 49.9% (185/371) | 48.5% (180/371) |
| [verify_levels.go](../../verify_levels.go) | 0.0% (0/132) | 0.0% (0/132) |
| [versions.go](../../versions.go) | 0.0% (0/196) | 0.0% (0/196) |
| [write_over.go](../../write_over.go) | 0.0% (0/69) | 0.0% (0/69) |
| [writecheck.go](../../writecheck.go) | 46.2% (79/171) | 46.2% (79/171) |
| [writecheck_unix.go](../../writecheck_unix.go) | 42.9% (3/7) | 42.9% (3/7) |
| [writer.go](../../writer.go) | 0.2% (1/652) | 0.2% (1/652) |
| [xdrive_lists.go](../../xdrive_lists.go) | 81.4% (35/43) | 81.4% (35/43) |

</details>

#### Lowest covered files with direct filesystem calls

Ranking uses the mean SQLite/JSON statement percentage from the sampled commands. A source scan selects files with direct filesystem calls, so helpers that touch user data only through a wrapper are outside this screen. T01 needs a broader production complete-suite inventory.

| File | SQLite | JSON |
| --- | --- | --- |
| [adopt.go](../../adopt.go) | 0.0% (0/318) | 0.0% (0/318) |
| [appbackup.go](../../appbackup.go) | 0.0% (0/554) | 0.0% (0/554) |
| [burn_manifest.go](../../burn_manifest.go) | 0.0% (0/69) | 0.0% (0/69) |
| [burner.go](../../burner.go) | 0.0% (0/230) | 0.0% (0/230) |
| [catalog_export.go](../../catalog_export.go) | 0.0% (0/41) | 0.0% (0/41) |
| [catalog_upgrade.go](../../catalog_upgrade.go) | 0.0% (0/60) | 0.0% (0/60) |
| [copy_id.go](../../copy_id.go) | 0.0% (0/24) | 0.0% (0/24) |
| [destpolicy_linux.go](../../destpolicy_linux.go) | 0.0% (0/79) | 0.0% (0/79) |
| [deviceid.go](../../deviceid.go) | 0.0% (0/35) | 0.0% (0/35) |
| [escrow.go](../../escrow.go) | 0.0% (0/322) | 0.0% (0/322) |
| [gpgpin.go](../../gpgpin.go) | 0.0% (0/25) | 0.0% (0/25) |
| [gui_catalog.go](../../gui_catalog.go) | 0.0% (0/240) | 0.0% (0/240) |
| [gui_inventory.go](../../gui_inventory.go) | 0.0% (0/289) | 0.0% (0/289) |
| [heldsettings.go](../../heldsettings.go) | 0.0% (0/54) | 0.0% (0/54) |
| [inference.go](../../inference.go) | 0.0% (0/159) | 0.0% (0/159) |
| [key_placement.go](../../key_placement.go) | 0.0% (0/63) | 0.0% (0/63) |
| [keystore_lock.go](../../keystore_lock.go) | 0.0% (0/186) | 0.0% (0/186) |
| [keystore_rules.go](../../keystore_rules.go) | 0.0% (0/77) | 0.0% (0/77) |
| [ltfs_unix.go](../../ltfs_unix.go) | 0.0% (0/38) | 0.0% (0/38) |
| [meminfo_linux.go](../../meminfo_linux.go) | 0.0% (0/17) | 0.0% (0/17) |
| [migrate.go](../../migrate.go) | 0.0% (0/118) | 0.0% (0/118) |
| [mirror.go](../../mirror.go) | 0.0% (0/375) | 0.0% (0/375) |
| [outfolder.go](../../outfolder.go) | 0.0% (0/254) | 0.0% (0/254) |
| [per_copy.go](../../per_copy.go) | 0.0% (0/270) | 0.0% (0/270) |
| [physdisk_leaves.go](../../physdisk_leaves.go) | 0.0% (0/61) | 0.0% (0/61) |
| [physdisk_linux.go](../../physdisk_linux.go) | 0.0% (0/69) | 0.0% (0/69) |
| [plans.go](../../plans.go) | 0.0% (0/633) | 0.0% (0/633) |
| [privacy.go](../../privacy.go) | 0.0% (0/52) | 0.0% (0/52) |
| [proccpu_linux.go](../../proccpu_linux.go) | 0.0% (0/15) | 0.0% (0/15) |
| [restore_guard.go](../../restore_guard.go) | 0.0% (0/227) | 0.0% (0/227) |
<!-- coverage-end -->

## Step 2. Decision-to-evidence map

An entry identifies an existing test in the sampled checkout. A nearby test may cover only part of a ruling, and a CI, human or policy check is labeled when no equivalent unit test was found. Test discovery is separate from execution.

| Ruling | Test or control | Coverage and gaps |
| --- | --- | --- |
| D01 | [TestRestore_RefusesOutputThatIsASource](../../restore_guard_test.go#L66) | Partial: one writer and one source boundary, see destination guard suite for more. |
| D02 | [TestVerify_CreditsOnlyTheCopyItRead](../../verify_credit_test.go#L21) | Direct for credit identity, partial for durability. |
| D03 | [TestBuildChunk_UnicodeFilenames_ExactMembers](../../tar_unicode_names_test.go#L238), [TestBuildRestore_UnicodeRoundTrip](../../tar_unicode_names_test.go#L329) | Direct for fixtures; no macOS runtime CI. |
| D04 | [TestBuildChunk_GpgOutputIsPinned](../../gpg_pin_test.go#L93) | Pinning only; other OpenPGP implementations remain a gap. |
| D05 | [TestHandRestore_FromRESTORE_txt](../../hand_restore_test.go#L245), [TestHandRestore_SpannedFromRESTORE_txt](../../hand_restore_test.go#L290) | Direct for generated instructions; human runbook drill is separate. |
| D06 | [TestCatalogEngineScale1M](../../store_engine_test.go#L550) | Partial scale proxy; no 3M/115 TB end-to-end proof. |
| D07 | [TestCatalogEngine_DifferentialExport](../../store_engine_test.go#L296) | Direct for portable export; workflow checks both engines. |
| D08 | [TestAppBackupDB_AnOldWALNeverMeetsTheRestoredDatabase](../../appbackup_db_test.go#L401), [TestCatalogEngine_DifferentialExport](../../store_engine_test.go#L296) | Partial; importer parity and swap boundaries span several tests. |
| D09 | See note | No restart-without-rehash test identified. |
| D10 | [TestVerify_CreditsOnlyTheCopyItRead](../../verify_credit_test.go#L21) | Credit attribution only; schedule unproved. |
| D11 | See note | No single version parity test across CLI, UI and medium. |
| D12 | [TestRestore_WithoutGuardOnlyIntoANewFolder](../../restore_newfolder_test.go#L25) | Fallback only; no macOS qualification. |
| D13 | See note | Workflow builds images; no read-only mount integration in CI. |
| D14 | See note | No TrueNAS runtime proof located. |
| D15 | [TestTreemapWorstStatusRollupAndDrift](../../treemap_test.go#L80) | Partial; no all-layer workflow. |
| D16 | See note | No measurement and byte-for-byte NTFS versus normal traversal proof located. |
| D17 | [TestIntegration_AdoptHandMadeTar](../../adopt_test.go#L50), [TestAdoptFolder_UnreadableReadoptChangesNothing](../../scan_only_test.go#L63) | Partial; representative adoption and failure behavior. |
| D18 | [TestCopyLevelVerifyAndRewrite](../../copy_health_test.go#L20) | Partial media coverage. |
| D19 | [TestMirrorCopyFile_NeverWritesThroughAnExistingFile](../../copy_exclusive_test.go#L63) | Nearby overwrite boundary; not end-to-end copy-missing. |
| D20 | [TestMirror_CopyVerifyTreeAndCoverage](../../mirror_test.go#L35) | Partial; coverage only. |
| D21 | See note | No replicated encrypted NAS map proof located. |
| D22 | [TestCrossDriveLists](../../xdrive_lists_test.go#L29) | Partial; inventory list only. |
| D23 | [TestCrossDriveLists](../../xdrive_lists_test.go#L29) | Partial; reporting is not adopt-time classification. |
| D24 | [TestDrift_MovedAndMissing](../../drift_classify_test.go#L47) | Partial; detects change, no configured alert channel proof. |
| D25 | [TestCompare_ReferenceAndSavedRuns](../../compare_test.go#L35) | Direct. |
| D26 | [TestCompare_Export](../../compare_test.go#L151) | One export surface only. |
| D27 | [TestParseSmart_AtaBadSectorsAdvises](../../smart_test.go#L15), [TestParseTapeinfo](../../tape_test.go#L36) | Partial; separate parsers, no combined health view proof. |
| D28 | See note | No identified end-to-end three/two/offsite report. |
| D29 | [TestCrossDriveLists](../../xdrive_lists_test.go#L29) | Partial; not proof for all duplicate views or space totals. |
| D30 | See note | No identified format-risk rule test. |
| D31 | See note | No identified Lightroom/XMP favorite ingest proof. |
| D32 | See note | Physical commissioning and signoff. |
| D33 | [TestIntegration_KeystoreEnforcement](../../integration_test.go#L270) | Current passphrase workflow only. |
| D34 | See note | Roadmap timing, not a product assertion. |
| D35 | [TestMirrorCopyFile_NeverWritesThroughAnExistingFile](../../copy_exclusive_test.go#L63) | Partial; bounded mirror destination case. |
| D36 | See note | Roadmap exclusion, not a product assertion. |
| D37 | See note | Workflow checks pinned Go and build commands. |
| D38 | See note | CI engine matrix and failure gate, see R07. |
| D39 | [TestCatalogEngine_SearchMatchesAcrossEngines](../../store_engine_test.go#L500) | Behavioral evidence only; direct mutation contract separate. |
| D40 | [TestHandRestore_FromRESTORE_txt](../../hand_restore_test.go#L245), [TestBuildChunk_GpgOutputIsPinned](../../gpg_pin_test.go#L93) | Direct on representative artifacts. |
| D41 | [TestHandRestore_SpannedFromRESTORE_txt](../../hand_restore_test.go#L290), [TestRecoveryGuides_DescribeThePrivateManifest](../../private_restore_test.go#L317) | Direct for selected notes and commands. |
| D42 | [TestRewriteCopy_RefusedLeavesTheCopyCurrent](../../rewrite_order_test.go#L14), [TestRemovals_OnlyTheHelperAndTheGateRemoveFiles](../../removal_rule_test.go#L140) | Partial; gate coverage extends beyond these. |
| D43 | [TestScratch_OwnedFolderComparedByIdentity](../../scratch_test.go#L130), [TestRestoreCleanup_RemovesOnlyWhatItMade](../../leftovers_test.go#L148) | Direct on representative scratch ownership cases. |
| D44 | [TestScanHistory_OrphanedFileListsAreListedNotSwept](../../scan_history_test.go#L147) | Direct for scan-history leftovers. |
| D45 | [TestCatalogCurrentRoundTrip](../../schema_test.go#L18), [TestRenameCompat_ManifestMarkers](../../rename_compat_test.go#L140) | Partial for catalog and manifest compatibility, API route aliases need explicit checks. |
| D46 | See note | Build layout and source review. |
| D47 | See note | No exhaustive artifact surfacing contract located. |
| D48 | See note | No exhaustive path-picker contract located. |
| D49 | See note | Visual rule, no exhaustive status badge coverage located. |
| D50 | See note | Prose/policy check, no exhaustive pictograph check located. |
| D51 | See note | Git attributes establish text normalization, not a product test. |
| D52 | [TestFolderTreePaginationWindow](../../tree_test.go#L70), [TestTreeExpansionBudget](../../tree_test.go#L114) | Direct for folder tree; check other surfaces separately. |
| D53 | See note | Prose lint and review, not behavior coverage. |
| D54 | See note | Prose review needed. |
| D55 | See note | No exhaustive labels/help assertion located. |
| D56 | See note | No exhaustive navigation help assertion located. |
| D57 | [TestCatalogNewerSchemaIsReadOnly](../../schema_test.go#L162), [TestOpenStore_NewerSchemaStillOpensReadOnly](../../catalog_open_test.go#L673) | Direct for catalog formats, not every persisted file. |
| D58 | [TestCatalogLegacyMigratesAndBacksUp](../../schema_test.go#L129) | Direct exact-byte backup for JSON case. |
| D59 | [TestCatalogMigrateV1ToV2](../../schema_test.go#L88) | Partial representative fixture. |
| D60 | [TestCatalogMigrateV1ToV2](../../schema_test.go#L88) | Partial example, semantic changes require review. |
| D61 | [TestCatalogCurrentRoundTrip](../../schema_test.go#L18), [TestCatalogMigrateV1ToV2](../../schema_test.go#L88) | Partial; historical coverage needs fixture inventory. |
| D62 | See note | Documentation/PR workflow. |
| D63 | See note | Documentation/PR workflow. |
| D64 | See note | Documentation/PR workflow. |
| D65 | See note | Documentation/PR workflow. |
| D66 | [TestIntegration_FullChainCorruptRepairRestore](../../integration_test.go#L292), [TestHandRestore_SpannedFromRESTORE_txt](../../hand_restore_test.go#L290) | Representative, with physical media drill separate. |
| D67 | See note | Release workflow, see R07. |
| D68 | See note | Human PR review. |
| D69 | See note | Human PR review, with selected restore-doc tests. |
| D70 | See note | Release policy, not a product test. |
| D71 | See note | Session test suite covers access behavior, trust model is policy. |
| D72 | See note | No browser click/download contract identified in this review. |
| D73 | [TestCardCheck_ReportsCopiesAndTheirOldestDate](../../cardcheck_copies_test.go#L101), [TestCardCheckUI_ReportsCopiesNotAVerdict](../../cardcheck_ui_test.go#L97) | Direct. |
| D74 | [TestOwner_TwoInstancesOneDataFolder](../../owner_e2e_test.go#L163) | Direct representative owner check. |
| D75 | [TestBurn_TrailingSeparatorStillMovesTheManifestOut](../../burn_manifest_test.go#L105) | Partial optical filtering; check direct and spanned writes too. |
| D76 | [TestRebuild_SpannedPackageStaysPrivateWithNoCopyRecorded](../../private_sidecar_test.go#L131), [TestRecoveryGuides_DescribeThePrivateManifest](../../private_restore_test.go#L317) | Partial privacy and notes tests. |
| D77 | [TestKeystoreLock_KeyInOneKeystoreIsNotIssued](../../keystore_lock_more_test.go#L465) | Direct for publication. |
| D78 | [TestKeyPlacement_DisconnectedKeystoreRefusesAndSaysReconnect](../../key_placement_paths_test.go#L144) | Direct refusal; stable identity pending. |
| D79 | [TestKeyPlacement_EncryptedWriteToKeystoreDrive](../../key_placement_test.go#L142), [TestKeystores_UnknownDiskIsNotProofOfSeparation](../../source_gate_skeptic_test.go#L335) | Partial; override logging and partitions also require evidence. |
| D80 | [TestKeystoreLock_RecoverFromEarlierCopyAlone](../../keystore_lock_more_test.go#L392) | Direct recoverability. |
| D81 | [TestKeystoreLock_NormalPathAndSyncReport](../../keystore_lock_more_test.go#L483) | Direct representative. |
| D82 | [TestMirrorKeep_OnExFAT](../../mirror_exfat_windows_test.go#L16) | Partial; explicit exFAT runner, separately inspect credit behavior. |
| D83 | [TestRewriteCopy_RefusedLeavesTheCopyCurrent](../../rewrite_order_test.go#L14) | Partial no-change proof; UI offer and typed flow separate. |
| D84 | [TestExportAppBackup_FailedPublishPreservesPreviousBundle](../../atomic_replace_test.go#L200) | Partial failure boundary, check naming separately. |
| D85 | [TestScanHistory_OrphanedFileListsAreListedNotSwept](../../scan_history_test.go#L147) | Leftovers only; escrow cache cleanup separate. |
| D86 | See note | Human handling of older physical media. |
| D87 | [TestHandRestore_FromRESTORE_txt](../../hand_restore_test.go#L245) | Restore command proof only; user sequence separate. |
| D88 | [TestRebuild_OldCopyStillRestoresByHand](../../private_sidecar_test.go#L54) | Direct regressions for an older copy. |
| D89 | [TestRebuild_OldCopyStillRestoresByHand](../../private_sidecar_test.go#L54) | Partial; manually labeled key is also documented. |
| D90 | [TestKeyPlacement_RefillStagingOnKeystoreDrive](../../key_placement_paths_test.go#L59) | Refill placement only; hashes and repairable state need separate checks. |
| D91 | [TestCopyID_FlatBurnIsIdentified](../../copy_id_review_test.go#L42) | Partial optical identity coverage; no migration write-back asserted here. |
| D92 | [TestCopyID_MissingIDAtASharedMountMarksNoOtherDisc](../../copy_id_review_test.go#L69) | Partial non-credit call path. |
| D93 | [TestCopyID_UnidentifiedSpannedSetSaysToWriteItAgain](../../copy_id_review_test.go#L176) | Direct user-facing advice. |
| D94 | [TestCopyID_RewriteAtTheSetAsidePlaceNeverCountsOneMediumTwice](../../copy_id_review_test.go#L232) | Partial; two distinct media with duplicate IDs need their own fixture. |
| D95 | See note | Acceptance gates pending, tracked in issues #38 and #43. |
| D96 | [TestGate_OutputMadeAfterItsReservationIsComparedByIdentity](../../source_gate_skeptic_test.go#L165) | Direct for a revised output identity. |
| D97 | [TestRemovals_OnlyTheHelperAndTheGateRemoveFiles](../../removal_rule_test.go#L140) | Partial static guard; prepare/confirm/recount covers API tests separately. |
| D98 | [TestKeystoreValidation_ExactSecretsAndLocalDuplicates](../../keystore_validation_boundary_test.go#L164), [TestIntegration_KeystoreEnforcement](../../integration_test.go#L270) | Partial. Burn argv and owner-only file mode require separate checks. |
| D99 | [TestScanHistory_RecordsEachScanWithRetention](../../scan_history_test.go#L17), [TestScanFolder_CollectsProblemsAndExcludesFromCount](../../scan_problems_test.go#L18) | Direct scan history and errors; report-only comparison separate. |
| D100 | [TestVerify_CreditsOnlyTheCopyItRead](../../verify_credit_test.go#L21), [TestSidecars_RequiredAndChecked](../../build_staging_test.go#L54), [TestWriteChunk_FailedFinalFlushRecordsNoCopy](../../writer_flush_test.go#L88) | Direct partials for identity, sidecars and durable write. |
| D101 | [TestCreditCopyCheck_NeverCrossesPartitions](../../partition_identity_test.go#L51), [TestHandRestore_FromRESTORE_txt](../../hand_restore_test.go#L245) | Direct for partition credit and hand-restore fixture. |
| D102 | [TestDurableCompletion_A_FailedFlushJobIsNotCompleted](../../durable_completion_test.go#L161) | Direct failure-to-complete proof. |
| D103 | [TestDBBackup_ACopyThatFailsItsCheckIsNotPublished](../../catalogdb_backup_test.go#L142), [TestAppBackupDB_AnOldWALNeverMeetsTheRestoredDatabase](../../appbackup_db_test.go#L401) | Partial two boundaries; rotation and swap exclusion have separate cases. |
| D104 | [TestCardCheck_UnhashableFileMakesItIncomplete](../../cardcheck_test.go#L108), [TestCardCheck_CopyOnTheCardCountsZero](../../cardcheck_copies_test.go#L229) | Direct. |
| D105 | See note | Owner end-to-end tests, see owner_e2e_test.go. |
| D106 | [TestReenter_RelayToAnotherAddressFails](../../session_review_test.go#L146) | Partial session reentry. |
| D107 | [TestRecoveryGuides_DescribeThePrivateManifest](../../private_restore_test.go#L317), [TestRebuild_SpannedPackageStaysPrivateWithNoCopyRecorded](../../private_sidecar_test.go#L131) | Partial documentation and preserve-privacy checks. |
| D108 | [TestAtomicRename_InjectedFailuresPreserveDestination](../../atomic_replace_test.go#L134), [TestConfigInit_LateArrivalPreserved](../../config_init_safety_test.go#L14) | Failure and late-file cases; Windows CI needed. |
| D109 | See note | CI branch, timeouts and required status config, see R07. |
| D110 | [TestRebuild_OldCopyStillRestoresByHand](../../private_sidecar_test.go#L54) | Direct older-copy restore, spanning separate. |
| D111 | [TestRetention_FilesKeepTheNewestAndTheLastDay](../../retention_test.go#L66) | Direct. |
| D112 | [TestRebuild_SuccessReplacesTheEarlierBuild](../../build_staging_test.go#L183) | Partial success case; failure and crashes need separate probes. |
| D113 | [TestKeystoreLock_CrashAtEveryKillPoint](../../keystore_lock_more_test.go#L329), [TestKeystoreLock_TwoProcessesTwoCatalogs](../../keystore_lock_more_test.go#L254) | Direct representative synchronization and recovery. |
| D114 | See note | Stable disk identity acceptance pending, issue #43. |
| D115 | See note | CI cross-builds with CGO off, dependency choices reviewed. |
| D116 | See note | Code review convention. |
| D117 | See note | Toolchain and dependency policy, see R07. |
| D118 | [TestCompareScreenWiredInUI](../../compare_test.go#L202) | Partial UI presence only, handbook/code audit still needed. |
| D119 | [TestHandRestore_FromRESTORE_txt](../../hand_restore_test.go#L245), [TestRecoveryGuides_DescribeThePrivateManifest](../../private_restore_test.go#L317) | Direct representative restore and notes. |

## Step 3. Test sensitivity and timing

A scratch Go overlay replaced five isolated behaviors together. The selected baseline used the unmodified source and JSON engine, then the same command ran against the overlay. All five baseline tests passed. All five overlay tests failed with the expected assertions. No source change or fixture was committed.

| Test | Scratch change | Failure observed |
| --- | --- | --- |
| `TestCardCheck_UnhashableFileMakesItIncomplete` | Force the incomplete flag false. | The unreadable file must make the result incomplete. |
| `TestCatalogLegacyMigratesAndBacksUp` | Place the migration copy under an unexpected scratch prefix. | The test finds no required pre-schema backup. |
| `TestParseSmart_AtaBadSectorsAdvises` | Clear the SMART advisory flag. | Reallocated or pending sectors must raise the advisory. |
| `TestParseTapeinfo` | Clear the cleaning recommendation. | Clean Now flag must set the cleaning recommendation. |
| `TestFolderTreePaginationWindow` | Remove the upper page-size clamp. | An oversized request returns 450 rows instead of 200. |

- [Compare UI wiring](../../compare_test.go#L202) tests source substring presence. It can pass when the live event-handler path is broken. Exercise the view and verify a rendered difference row and export result under a browser harness.
- [Batch commit interval](../../store_engine_test.go#L108) sleeps 400 ms to cross a 300 ms threshold. An injected clock would make the timing boundary deterministic and faster.
- [Windows database-open hold tests](../../catalogdb_open_windows_test.go#L43) release their lock after a fixed 400 ms delay. Add an explicit signal that the opener entered the blocked state before allowing release.
- [Seeing what happened wait helper](../../seeing_what_happened_test.go#L70) uses bounded polling with explicit job states. Its sleep is a polling interval and is not evidence of a weak assertion.

## Step 4. Repeated-run comparison

<!-- repeats-start -->
- sqlite: No terminal status changes for 415 cases with a result in every available attempt. Cases absent after a suite abort are unobserved.
- json: No terminal status changes for 421 cases with a result in every available attempt. Cases absent after a suite abort are unobserved.
<!-- repeats-end -->
## Step 5. Documentation findings

The following statements conflict with the reviewed code or need a narrower description. Roadmap items explicitly framed as goals, including 3M/115 TB, are future checks rather than claims of completed proof.

| Severity | Claim | What the reviewed code shows | Test to add or extend |
| --- | --- | --- | --- |
| High | [Handbook restore guidance](../handbook/08-getting-files-back.md#L145) treats the adoption hash as proof of integrity. | Adoption can establish the copy’s first baseline from bytes now present and mark it adopted-verified. With no independent earlier digest, matching a newly computed hash proves later consistency only. See [adopt.go:283](../../adopt.go#L283) and [adopt.go:328](../../adopt.go#L328). | Compare import of one artifact with a trusted expected digest to one with no baseline. The result and wording should distinguish independent match, mismatch and newly established baseline. |
| High | [README tape campaign](../../README.md#L497) says the job checks everything on one tape. [STATUS](../STATUS.md#L20) refers to whole-set span checks without the write-time qualifier. | Campaign discovery selects whole payload files, not individual segment files. The span writer verifies initial writes and reconciles segment hashes at completion. Post-write whole-set verification remains tracked in issue #38. See [writer.go:686](../../writer.go#L686) and [span.go:326](../../span.go#L326). | Campaign with a whole package alongside a spanned segment must show precisely what received credit. Add separate remount/reassemble coverage for a whole set. |
| Medium | [README introduction](../../README.md#L22) describes stock-tool restore as pending, then promises encryption and read-back for each copy. | Single and spanned hand restore run in CI. Build supports a nonencrypted payload and burn verification requires a configured mount. See [hand_restore_test.go:245](../../hand_restore_test.go#L245), [pipeline.go:1484](../../pipeline.go#L1484) and [burner.go:269](../../burner.go#L269). | Update the intro and assert burn without a read-back mount never receives verified-copy credit. |
| Medium | [README quarantine section](../../README.md#L980) says there is no delete action. The [handbook introduction](../handbook/00-what-is-this.md#L52) says the app never deletes user data. | Kept-version and other output removal can permanently remove user-selected files after confirmation. See [ui/index.html:3153](../../ui/index.html#L3153). Originals, removable outputs and app-owned temporary files need separate descriptions. | Confirmed output deletion changes exactly the authorized target, while canceled deletion preserves it. |
| Medium | [Handbook setup](../handbook/02-set-up-safely.md#L48) presents two physical devices as a recommendation and implies selected paths are ready. | Validation rejects same physical disk and requires readable keystores before encrypted build. Setup currently cannot create the initial files. See [keystore_rules.go:105](../../keystore_rules.go#L105), [pipeline.go:1292](../../pipeline.go#L1292) and [KNOWN_ISSUES](../KNOWN_ISSUES.md#L26). | Fresh-install walkthrough exercises same-disk refusal, missing first keystore and readiness after creation. |
| Medium | [Handbook old drives](../handbook/06-discs-and-drives.md#L116) promises an inventory file on each adopted drive. | Catalog remembers adoption snapshots without writing a sidecar to the old drive. Mirrors have a separate write path. See [dock.go:553](../../dock.go#L553) and [dock.go:989](../../dock.go#L989). | Read-only adoption must leave a before/after medium hash unchanged and show the catalog-backed inventory. |
| Medium | [Handbook restore guidance](../handbook/08-getting-files-back.md#L151) says each medium carries a catalog snapshot. | Finalization writes this snapshot as an optional seal sidecar. Adoption does not add it. See [finalize.go:388](../../finalize.go#L388) and [dock.go:553](../../dock.go#L553). | Recover on fresh installation from a medium with only its package artifacts, then from a sealed medium. |
| Medium | [Handbook new-computer guide](../handbook/12-moving-to-a-new-computer.md#L80) says settings return automatically. | Restore can hold program settings until subsequent confirmation and preserve current key path selections. See [appbackup.go:633](../../appbackup.go#L633). | New-machine app backup import with unavailable saved paths shows the staged settings and preserves current settings until confirmed. |
| Medium | [Known issues](../KNOWN_ISSUES.md#L73) says a written package cannot be rebuilt and places spanned parity on the last tape only. | Rebuild can publish a new staged generation while old copies remain unchanged. Spanning can place parity alongside final data or on its own final medium. See [pipeline.go:1230](../../pipeline.go#L1230) and [span.go:81](../../span.go#L81). | Rebuild with an earlier readable copy, plus a restore drill with a dedicated parity tape. |
| High | [Handbook incremental retry](../handbook/11-keeping-a-backup-current.md#L32) promises checking what reached the drive. | Hash selection comes from non-superseded copy records for the volume, without re-reading the bytes or checking the copy verification status. See [incremental.go:90](../../incremental.go#L90). | A cataloged failed copy and a later-deleted file each need a retry fixture that checks the promised behavior. |
| Medium | [Handbook restore guidance](../handbook/08-getting-files-back.md#L17) requires an empty output folder in all cases. | Guarded systems allow existing output with noncolliding paths, while unguarded systems require a new folder. See [restore_guard.go:227](../../restore_guard.go#L227). | Check empty, existing noncolliding and existing colliding outputs on both path types. |
| Medium | [Handbook new-computer guide](../handbook/12-moving-to-a-new-computer.md#L76) says backups from a newer app build are always refused. | The refusal checks a newer backup schema number. See [appbackup.go:457](../../appbackup.go#L457). | Future app version with current schema and future schema with current version should exercise both sides. |
| Low | [Data locations guide](../handbook/10-where-your-data-lives.md#L72) names a single guard for every write path. | That helper is pathname preflight. Restore uses descriptor-based authorization through the destination guard. See [store.go:2460](../../store.go#L2460) and [restore_guard.go:227](../../restore_guard.go#L227). | Document both stages with existing real-location regression evidence. |
| Low | [README build guide](../../README.md#L1369) specifies Go 1.25+. | Module minimum is Go 1.26.0 and pinned toolchain is 1.27.0. See [go.mod:3](../../go.mod#L3) and [go.mod:9](../../go.mod#L9). | A doc check compares the build guide with the module minimum and toolchain. |
| Low | Handbook setup and troubleshooting describe the app as never sending anything over the internet. | User-triggered escrow fetch opens outbound requests for tool downloads. This is distinct from uploading archive contents. See [main.go:2705](../../main.go#L2705) and [escrow.go:454](../../escrow.go#L454). | Test the ordinary offline path and verify that fetch asks for a user action and requests only the documented artifacts. |


## Remaining work

- **NOT DONE:** Complete both engine coverage suites on a compatible CI filesystem, then capture full per-file coverage and the true lowest thirty user-data files. The sampled percentages are not coverage floors.
- **NOT DONE:** Compare results for tests after the destination test panic across three compatible-runner repetitions. The six cloud attempts were consistent only up to the abort.
