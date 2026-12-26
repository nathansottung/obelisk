# Obelisk features audit

Read-only audit of `origin/main` at `dd271ca`, plus open PRs #45–#70.
Every line below cites code, a test or a PR. "Not found" means the audit looked and found no evidence.

## How state is judged

| State | Meaning |
|---|---|
| working | A test drives the feature through its real path (HTTP route or the full App method), and no open item in `docs/KNOWN_ISSUES.md` touches it. |
| partly | Some paths are tested, or `docs/KNOWN_ISSUES.md` lists a limit, or only helpers/parsers are tested (hardware). |
| broken | A test or a doc says it does not work today. |
| untested | No test calls the entry function or its route. |

Notes that apply everywhere:

- Every route needs a session. `TestRoutes_EveryRegisteredRouteNeedsASession` (session_auth_test.go:258) checks all of them at once. That test proves the gate, not the feature. It is not counted as a feature test below.
- The project itself says it is pre-release and not to be trusted with an only copy (docs/KNOWN_ISSUES.md:5-7).
- Binaries are tested on Windows x64 only; other builds compile but are not tested on their systems (README.md:142-143).
- Hardware features (tape, optical, SMART) have no test against a real device. Their parsers are tested on captured output (tape.go:13-14).

## 1. Scan and catalog

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Archives (collections) | Create, list, retire, unretire an archive. | routes main.go:1037, 1061, 1089, 1102 | `TestRetireRoundTrip` (removal_test.go); `POST /api/collections` in `TestIntegration_VersionRetentionRoundTrip` (integration_test.go:194) | handbook/03-your-first-backup.md "Step 1" | working |
| Scan a folder | Walks a folder, hashes each file (SHA-256, plus BLAKE3 inside the catalog), records it. | `App.ScanFolder` pipeline.go:692; route main.go:1176 | `TestIntegration_VersionRetentionRoundTrip`, `TestFastArchiveAttestsReducedIntegrity` (integrity_test.go); `TestScanFolder_CollectsProblemsAndExcludesFromCount` (scan_problems_test.go) | handbook/03 "Step 2" | working |
| Scan history per drive | Keeps each drive scan, with what could not be read. | scanhistory.go:169 `LoadScanFiles`; store_drives.go:235 `AddScanRecord` | `TestScanHistory_RecordsEachScanWithRetention` and 2 more (scan_history_test.go) | ARCHITECTURE.md; STATUS.md:18 (PR #13) | working |
| Search | Finds files by name in an archive. | route `GET /api/search` main.go:1492 | `TestIntegration_VersionRetentionRoundTrip` (integration_test.go) | README.md:774 "Find & track" | working |
| File detail and versions | Shows a file and its kept versions. | route main.go:2494; `Store.FileVersions` versions.go:68 | `TestFileVersionsLocate`, `TestUpsertFileRetainsVersions` (versions_test.go) | README.md:912 "Version retention" | working |
| SQLite catalog | Default catalog engine; `OBELISK_CATALOG_ENGINE=json` keeps catalog.json. | store.go:1382; catalogdb_*.go | catalogdb_open_test.go (15), catalogdb_migrate_test.go (17), store_engine_test.go (13); CI runs both engines (STATUS.md:23) | ARCHITECTURE.md:427 | working |
| First-start upgrade from catalog.json | Moves catalog.json into catalog.db as a visible job. | `App.beginCatalogUpgrade` (main.go:127); catalog_upgrade.go | `TestCatalogUpgrade_EndToEndOnARealV8DataFolder` (catalog_upgrade_e2e_test.go); `TestCatalogUpgrade_RunsAsAVisibleJobAndKeepsEveryRecord` | ARCHITECTURE.md:427; STATUS.md:28 | partly (KNOWN_ISSUES.md:107 "Interrupted ... upgrades" being fixed) |
| Daily catalog backups | `VACUUM INTO` copies of catalog.db, 7 daily and 4 weekly. | catalogdb_backup.go:342-354 | catalogdb_backup_test.go (9 tests) | STATUS.md:27 | working |
| One process owns a data folder | Second Obelisk on the same folder exits with code 3. | `acquireDataDir` (main.go:105); dataowner.go | `TestOwner_TwoInstancesOneDataFolder`, `TestOwner_KilledOwnerRestarts` (owner_e2e_test.go); dataowner_test.go (9) | README.md:195 | working |
| Home dashboard | Health summary of everything kept. | `App.HomeOverview` home.go:110; route main.go:718 | `TestHome_NASOnly`, `TestHome_ShoeboxOnly`, `TestHome_Mixed` (home_test.go) | handbook/01 "Step 5" | working |
| Format census | Rates file formats by how open they are. | `App.FormatCensus` formats.go:208; routes main.go:2113, 2122 | `TestFormatCensusTiers`, `TestFormatRegistryUserOverride` (format_census_test.go). No test calls the routes. | README.md:693 | partly |
| Events, templates, structure inference | Group files into events; route rules; guess structure. | `App.ClusterEvents` events.go:63; `App.InferStructure` inference.go:77; `App.RoutePreview` templates.go:136 | `TestClusterEvents_ChaoticDrive`, `TestInferStructure_OrganizedTree`, `TestMagnet_SuggestsStrayIntoHarvestedEvent` (events_test.go) | README.md:738; ARCHITECTURE.md:747 | partly (routes main.go:1515-1764 not called by a test, except the delete routes) |
| Conflicts | Two versions of one file; user picks one. | `App.DetectConflicts` conflicts.go:47; routes main.go:1783-1813 | `TestConflictClasses_DetectResolveAndPlanGate`, `TestConflictResolution_NotReopened` (conflicts_test.go) | ARCHITECTURE.md:800 | working |
| Plans (cold-drive reorganisation) | Plan a new folder layout from a snapshot and run it drive by drive. | `App.CompilePlan` plans.go:542; `App.ExecutePlanFromDrive` plans.go:687 | `TestPlan_ExecuteReverseAcrossRestart`, `TestPlan_DriveDiffersFromSnapshot` (plans_test.go); plan_confine_test.go (5) | ARCHITECTURE.md:833 | partly (`MoveFolder` plans.go:347 and `AdoptDestination` plans.go:609: no test found) |
| Adopt existing media | Records a hand-made tar or an old folder as a copy. | `App.AdoptMedia` adopt.go:226; `App.AdoptFolder` adopt.go:391 | `TestIntegration_AdoptHandMadeTar`, `TestIntegration_DeepAdoptEnumeratesContents` (adopt_test.go); `TestAdoptFolder_RecordsAScan` (scan_only_test.go) | README.md:1004 | partly (step 9: on main an adopted package can be rebuilt and encrypted, `pipeline.go:1230`, BuildChunk; PR #45 adds the guard) |

## 2. Packages and build

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Plan packages | Groups files into media-sized packages. | `App.Plan` pipeline.go:879; route `POST /api/plan` main.go:2231 | `TestIntegration_*` (integration_test.go); `TestAPIGuard_SameOriginPostPasses` uses the route | handbook/03 "Step 3" | partly (step 9: no case-clash or reserved-name check, HAZARDS High 4) |
| Build a package | tar (Go pax writer), optional gpg, par2, manifest, RESTORE.txt, BagIt tags. | `App.BuildChunk` pipeline.go:1240; route main.go:2295 | `TestIntegration_FullChainCorruptRepairRestore`, `TestIntegration_PlaintextPackage` (integration_test.go); build_verify_test.go; tar_writer_test.go | handbook/03 "Step 4"; ARCHITECTURE.md:176 | partly (step 9: HAZARDS High 4; a symlink in the source makes the build fail, `tarpkg.go:80`) |
| Build verification tiers | full / contents / none; FAST marks the package unproven. | `normBuildVerify` integrity.go:50; `fastBuildWarning` pipeline.go:128 | `TestFastArchiveAttestsReducedIntegrity` (integrity_test.go) | README.md:519 | working |
| Integrity presets | ARCHIVAL / BALANCED / FAST, global or per archive. | routes main.go:984-1028; `integrityPresets` integrity.go:40 | `TestFastArchiveAttestsReducedIntegrity` | README.md:519 | partly (`GET/PUT /api/integrity` main.go:984, 989: no test found) |
| Write a package to a drive or mount | Copies the package and COPY-ID.txt, reads it back. | `App.WriteChunk` writer.go:300; route main.go:2333 | 13 tests call the route, for example `TestIntegration_AdoptOwnChunkIsDuplicate`, `TestDestructive_RewriteCopy` | handbook/03 "Step 5" | partly (step 9: the read-back reads the cache, HAZARDS High 1; KNOWN_ISSUES.md:109) |
| Write over an existing copy | Stops, says what is there, offers Verify or Overwrite. | `App.WriteChunkOver` writer.go:1117; gate op `write-over` destructive_ops.go:339 | `TestWriteOver_SaysWhatIsThereFirst` (write_over_test.go); `TestWriteOver_ListSaysWhichFilesStay` (delete_gate_review_test.go) | KNOWN_ISSUES.md:36 | working |
| Re-write a copy | Replaces a failed copy. | `App.RewriteCopy` writer.go:559; gate op `rewrite-copy` destructive_ops.go:16 | `TestDestructive_RewriteCopy` (destructive_paths_test.go); `TestPerCopy_FailedRewriteKeepsTheGoodCopy` (per_copy_test.go) | KNOWN_ISSUES.md:86 | working |
| Refill staging from a copy | Rebuilds staging from a verified copy. | `App.RefillStaging` per_copy.go:201; route main.go:2262 | `TestPerCopy_RefillAPI` (per_copy_test.go); `TestKeyPlacement_RefillStagingOnKeystoreDrive` | KNOWN_ISSUES.md:92 | working |
| Copy IDs | Each new write puts a random ID in COPY-ID.txt; duplicate IDs are a conflict the user settles. | copy_id.go:90 `writeCopyIDFile`; `App.SettleCopyConflict` copy_id.go:101 | copy_id_test.go (16), e.g. `TestCopyID_DuplicatedIDIsAConflictTheUserSettles`, `TestCopyID_SettleRoute` | KNOWN_ISSUES.md:94-102 | partly (old copies show "not identified" until verified, KNOWN_ISSUES.md:98) |
| Backup changes (incremental) | Copies only changed files to a drive. | `App.BackupChanges` incremental.go:279; `App.BackupDeltaPreview` incremental.go:218 | `TestIncremental_VolumeBaseOnlyDelta` (incremental_test.go); `TestBackupChanges_CollisionWithEarlierRun` (collision_test.go) | handbook/11-keeping-a-backup-current.md | partly (route `backup-delta` main.go:1422: no test found) |
| Space advice | Says if staging is big enough. | `App.SpaceAdvice` space.go:75; route main.go:1028 | not found | not found in handbook | untested |
| Destination guard | Checks the real folder before any write; create / use anyway / make private. | `Store.CheckDestination` (main.go:384); routes main.go:1375-1409 | destauth_test.go (15), destauth_decision_windows_test.go (17), `TestDestChoiceAPI_*` (destchoice_api_windows_test.go, Windows only) | ARCHITECTURE.md:948 | working |
| Source safety | Refuses any write into a registered source. | `AssertOutsideSources` / `CheckOutsideSources` (store.go:2482, destauth.go:333; called at config.go:273); source_gate.go | `TestIntegration_SourceSafetyRefusals`; source_gate_*_test.go (about 67 tests) | README.md:84 | working |

## 3. Encryption and keys

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Generate a key | Makes a random passphrase and writes it to every keystore. | `App.GenerateKey` pipeline.go:401; route `POST /api/keys` main.go:2558 | `TestIntegration_KeystoreEnforcement`; keystore_lock_test.go; `TestKeyPaths_NoPassphraseInLogsJobsOrErrors` | handbook/02-set-up-safely.md "Part 2" | partly (the Keys page has no button to create keystores, KNOWN_ISSUES.md:26; the reply carries the passphrase, main.go:2564) |
| Keystore sync | Keeps the union of keys, names what each lacked. | `App.SyncKeystores` pipeline.go:591; route main.go:2566 | `TestKeystoreLock_NormalPathAndSyncReport` (keystore_lock_more_test.go); `TestKeystoreValidation_PublicationFailureAPI` | KNOWN_ISSUES.md:30 | working |
| Key writes under an OS lock, with `keys.json.prev` | One lock across processes; read back; previous generation kept. | keystore_lock.go | `TestKeystoreLock_CrashAtEveryKillPoint`, keystore_lock_more_test.go (11) | KNOWN_ISSUES.md:29; STATUS.md:40 | working |
| Key placement | No encrypted package on a drive that holds a keystore. | key_placement.go | key_placement_test.go (4), key_placement_paths_test.go (6) | KNOWN_ISSUES.md:28 | partly (a put-away keystore drive is not recognised, issue #43, KNOWN_ISSUES.md:27) |
| gpg encryption, pinned | Encrypts the payload and private manifest. | `gpgEncrypt` gpgpin.go:88 | gpg_pin_test.go (3); `TestIntegration_FullChainCorruptRepairRestore` | README.md:1263 | working |
| Private media | Hides file names on media (encrypted manifest only). | pipeline.go:1586-1595; `App.ReadMediumManifest` privacy.go:21 | `TestIntegration_PrivacyMode`; `TestPrivateMedium_WrittenPackageRestoresByHand` and 3 more (private_restore_test.go) | KNOWN_ISSUES.md:41-84 | partly (media written before PR #31 may leak names, KNOWN_ISSUES.md:43) |
| Key sheets and QR cards | Paper key with CRC-16 per line; QR card per key. | `keySheet` paperkey.go:106; `parseKeySheet` paperkey.go:154; QR route main.go:2574 | `TestKeySheetRoundTrip`, `TestKeySheetCatchesTypo` (paperkey_test.go). QR route: no test found. | handbook/02 "Part 3" | partly |
| Key sheet check | Checks a retyped sheet; never returns the secret. | route `POST /api/keysheet/verify` main.go:2648 | not found by route; parser tests above | handbook/02 "Part 3" | partly |
| Tape drive encryption (stenc) | Sets or clears a hardware drive key; outside the gpg restore story. | `App.SetDriveKey` stenc.go:264; route main.go:3172 | `TestParseStenc_*`, `TestSetDriveKey_RequiresTool` (stenc_test.go) | README.md:1263-1300 | partly (no live drive test) |

## 4. Mirror

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Mirror to a drive | Browsable file-for-file copy, read back and hashed. Writes an `OBELISK_DOCK` inventory on the target (mirror.go:592-695). | `App.MirrorToVolume` mirror.go:154; route `POST /api/mirror` main.go:1302 | `TestMirror_CopyVerifyTreeAndCoverage`, `TestMirror_IdempotentAndMultiFolderTree` (mirror_test.go); NTFS and exFAT tests (mirror_exfat_windows_test.go) | handbook/06 "Part B"; README.md:445 | partly (step 9: HAZARDS High 1; KNOWN_ISSUES.md:109) |
| Kept previous versions | A replaced file is kept under `_obelisk-previous/<run>/`. | mirror_previous.go; `App.MirrorKeptRuns` mirror_previous_gate.go:28 | `TestMirrorKeep_RemovedOnlyThroughTheGate` (mirror_previous_test.go) | KNOWN_ISSUES.md:35 | working |

## 5. Verify

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Verify a package copy | Reads the copy, checks hashes and par2; credits only the copy read. | `App.VerifyChunk` writer.go:596; route main.go:2408 | `TestIntegration_FullChainCorruptRepairRestore`; `TestVerify_CreditsOnlyTheCopyItRead` (verify_credit_test.go) | handbook/07 "Part 1" | partly (KNOWN_ISSUES.md:109 "Copy-verification credit and what the screens claim" being fixed) |
| Verify campaign | Checks many copies at a level (A census, B full, C sample). | `App.VerifyCampaign` writer.go:669; route main.go:2427 | `TestPerCopy_CampaignChecksEachCopyAgainstItsOwnHash`, `TestVerifyCampaign_AdvisoryFailureRefreshesState` | README.md:556 | partly (route not called by a test) |
| Verify a mirror | Level B/C check of a mirror volume. | `App.VerifyMirrorVolume` verify_levels.go:187; route main.go:3067 | `TestLevelBSatisfiesFullVerify`, `TestSampleLevelMissesMiddleCorruption` (verify_levels_test.go); `TestMirrorVerify_*` | README.md:556 | partly (route not called by a test) |
| Drift (rescan and compare to source) | Classifies moved, missing, changed, unknown. | `App.ReconcileCollection` drift.go:66; route main.go:1229 | `TestDrift_MovedAndMissing`, `TestDrift_UnreadSourceIsNeverInSync` (drift_classify_test.go) | handbook/07 "Part 2" | partly (route not called by a test) |
| Protection profiles (3-2-1) | Copies, media kinds, offsite per file. | `Store.Protection` profiles.go:386; `Store.RecomputeProtection` profiles.go:691 | `TestCanonicalPhotographyExample`, `TestProfileResolutionNearestAncestor` (protection_test.go). `RecomputeProtection`: no test found. | handbook/04-the-3-2-1-setup.md | partly |
| Finalize (seal) a volume | Writes `OBELISK_SEAL` with FINALIZATION.json, catalog_snapshot.json, INVENTORY.md, escrow. | `App.FinalizeVolume` finalize.go:167; `App.UnsealVolume` finalize.go:233 | `TestFinalizeSealsAndWritesSidecar`, `TestFinalizeBlockedUnlessForced` (finalize_test.go) | README.md:654 | working |

## 6. Restore

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Restore a package | Repairs with par2, decrypts, extracts into a new folder. | `App.RestoreChunk` writer.go:847; route main.go:2463 | `TestIntegration_FullChainCorruptRepairRestore`, `TestIntegration_Spanning`; restore_guard_test.go (4); restore_newfolder_test.go (5) | handbook/08 "Scenario B" | partly (KNOWN_ISSUES.md:107-108 "Interrupted ... restores", "Restore checks" being fixed) |
| Restore one file or version | Gets one file back, optionally an older version. | `App.RestoreFileVersion` versions.go:351; route main.go:2519 | `TestIntegration_VersionRetentionRoundTrip` calls the route 3 times (integration_test.go:673-686) | handbook/08 "Scenario A" | partly (same items as above) |
| Hand restore from RESTORE.txt | A stranger restores with tar, gpg, par2 only. | `writeRestoreTxt` pipeline.go:1906; `spannedRestoreTxt` pipeline.go:2009 | `TestHandRestore_FromRESTORE_txt`, `TestHandRestore_SpannedFromRESTORE_txt` (hand_restore_test.go), run in CI (STATUS.md:21) | docs/RESTORE_RUNBOOK.md; handbook/08 "by-hand way" | partly (step 9: KNOWN_ISSUES.md:110; an encrypted span and a par2 repair are never restored by hand in a test) |

## 7. Tape (LTO / LTFS)

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Write to an LTFS mount | Tape is a mounted folder; the normal write path is used. | `App.WriteChunk` writer.go:300; LTFS detection `detectLTFSMounts` ltfs_unix.go:14 / ltfs_windows.go | Write path tests above. `detectLTFSMounts`: no test found. No real tape test. | handbook/05-tape.md | partly |
| Spanning across tapes | Splits a big payload into segments, one per tape. | `App.SpanWriteNext` span.go:112 | `TestIntegration_Spanning`; `TestSpanWrite_WholeSetIsChecked` (span_set_test.go); `TestHandRestore_SpannedFromRESTORE_txt` | handbook/05 "Step 5" | partly (old spanned sets cannot regain credit, issue #38, KNOWN_ISSUES.md:100) (step 9: no capacity check on main, PR #65 adds one; the par2 set is on one medium only) |
| Tape diagnostics | TapeAlert flags and log pages via an outside tool; never moves the tape. | `App.TapeCheck` tape.go:214 | Parsers only: `TestParseTapeinfo`, `TestParseSgLogs`, `TestParseITDT`, `TestParseHpLtt` (tape_test.go). `TapeCheck` itself: not found. | README.md:817 | partly |
| Raw tape (no LTFS) | Not built. writer.go:5 says a raw-tape backend may come "later". | not found | not found | not found | not built |

## 8. Optical

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Burn queue | Burns discs one at a time; survives reboots. | `App.CreateBurnQueue` burner.go:99; `App.BurnNext` burner.go:137; `App.ResetBurnQueue` burner.go:326 | `BurnNext`: burncmd_test.go (10), `TestBurn_EncryptedPackageLeavesItsTarBehind`, `TestPrivateMedium_BurnedPackageRestoresByHand`. Queue routes main.go:2591-2614 and `CreateBurnQueue`/`ResetBurnQueue`: no test found. No real burner test. | handbook/06 "Part A"; README.md:1372 | partly |
| Burn command safety | No shell; only known options; must burn the package. | burnargs.go; burncmd.go | `TestBurnCommand_RunsNoShell` and 9 more (burncmd_test.go) | handbook/06 "Step 1" | working |
| dvdisaster ECC | Optional disc-level ECC after a burn. | `App.generateDiscEcc` dvdisaster.go:110 | `TestGenerateDiscEcc_MissingToolIsNonFatal` and 5 helper tests (dvdisaster_test.go) | handbook/06 "Optional: ... dvdisaster ECC" | partly (only the missing-tool path is tested) |

## 9. Drives, dock and SMART

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Volumes and labels | Register media, barcodes, printable labels. | routes main.go:2716-2890; `volumeLabelHTML` label.go:75 | `TestVolumeLabelHTML`, `TestDeviceIdentityAndLabel_SystemDisk`; `GET /api/volumes/{id}` in `TestPerCopy_OldSetStaysInVolumeViewsAndTheKit` | handbook/03 "Step 5" | partly (most volume routes not called by a test) |
| Locations and offsite | Places; offsite status comes from the location. | routes main.go:3315-3341 | `POST/GET /api/locations` in `TestCatalogUpgrade_*` (catalog_upgrade_test.go) | handbook/04 "Step 4" | partly |
| Dock (inventory a stack of drives) | Guided, resumable ingest of drives one at a time. | `App.StartDockSession` dock.go:72; `App.IngestDrive` dock.go:160 | `TestDockIngest_TwoDrivesSequentialAndReinsert` (dock_test.go); dock_scan_test.go (3). Dock routes main.go:3235-3286: no test found. | handbook/06 "Part C"; ARCHITECTURE.md:676 | partly |
| Device identity | Volume and partition identity from the OS. | deviceid*.go; physdisk_*.go | partition_identity_test.go (12), deviceid_volume_windows_test.go (10) | ARCHITECTURE.md:623 | partly (stable disk ID is issue #43, STATUS.md:41) |
| SMART health | Reads `smartctl` output; amber/red advice. | `App.VolumeHealth` smart.go:167 | `TestParseSmart_*` (4), `TestVolumeHealth_SystemDisk` (smart_test.go) | README.md:797 | partly (no failing-drive test on hardware) |

## 10. Card check

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Check a card | Lists each file's verified copies on other devices and their dates. Never says "safe to format". | `App.CardCheck` cardcheck.go:384; route `POST /api/card-check` main.go:788 | cardcheck_copies_test.go (17, e.g. `TestCardCheck_ReportsCopiesAndTheirOldestDate`, `TestCardCheck_TwoPartitionsOneDiskCountOnce`); cardcheck_test.go (5); `TestCardCheckUI_ReportsCopiesNotAVerdict` | Not in the handbook or README. Only KNOWN_ISSUES.md:17 and STATUS.md:29. | working (route itself not called by a test; the App method is) |

## 11. Compare and drift across drives

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Compare a scan to a reference | Saves a comparison run; filter and export CSV/JSON. | `App.CompareScans` compare.go:124; routes compare_routes.go:21-136 | `TestCompare_Routes`, `TestCompare_Export`, `TestCompare_ReferenceAndSavedRuns`, `TestCompare_FolderScansStayApart` (compare_test.go); `TestDriveCompareScale1M` | Not in the handbook. README mentions only source drift (README.md:847). | working |
| Cross-drive lists | Files on one drive only, on two or more, and so on. | `App.CrossDriveLists` xdrive_lists.go:56 | `TestCrossDriveLists` (xdrive_lists_test.go); `TestCompare_Export` hits the export route | not found in handbook | working |

## 12. Space map and treemap

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Treemap of an archive | Sizes and worst status per folder. | `Store.Treemap` treemap.go:399; route main.go:2139 | `TestTreemapLevelsAndSizes`, `TestTreemapWorstStatusRollupAndDrift`, `TestTreemapFoldsSmallChildren` (treemap_test.go) | README.md:852 | partly (route not called by a test) |
| Treemap of a drive snapshot | Same, for an offline drive. | `snapshotTreemap` snapshot.go:419; route main.go:3038 | `TestDriveSnapshot_OfflineBrowseMirrorAndLocationVerdict` | README.md:852 | partly |
| Folder tree / Explore | Paged folder tree with protection colours. | `Store.FolderTree` treemap.go:476; `Store.ExploreStats` treemap.go:595 | `TestFolderTreeLevels`, `TestFolderTreePaginationWindow`, `TestTreeExpansionBudget` (tree_test.go). `ExploreStats`: not found. | handbook/07 | partly |
| Where your data lives | Map of every place Obelisk writes and never writes. | `App.DataMap` datamap.go:43 | `TestDataMap_WritesAndNever`, `TestDataMap_MissingFlags`, `TestDataMap_VerifyPointersAreReal`, `TestWhereScreenWiredInUI` | handbook/10-where-your-data-lives.md | working |
| Layered space map from vision §7 (copy count, drives seen, offsite layers, WizTree speed) | Not built. Vision §7 lists it as a wish. | not found | not found | PR #52 scopes it (docs/scope/space-map.md) | not built |

## 13. Exports, recovery kit, escrow, BagIt

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Recovery Kit | Folder with runbook, media inventory, key pages and QR codes. | `App.BuildRecoveryKit` recoverykit.go:31; route main.go:2624 | `TestRecoveryKitWritesKeyPages` (paperkey_test.go); `TestRecoveryKitCarriesEscrow` (escrow_test.go) | handbook/09-the-recovery-kit.md | partly (route not called by a test; KNOWN_ISSUES.md:110 "Recovery instructions" being fixed) |
| Escrow bundle | Tool binaries and source kept with the archive; fetch is the only network call. | `App.WriteEscrowBundle` escrow.go:342; `App.FetchEscrowCache` escrow.go:459 | `TestWriteBundleAssemblesAndVerifies`, `TestWriteBundleOffIsSkipped` (escrow_test.go); escrow_sources_test.go | handbook/10 | partly (old cache files, KNOWN_ISSUES.md:38) |
| BagIt export | RFC 8493 bag of an archive or a package. | `App.ExportBag` bagit.go:209; `App.ExportPackageBag` bagit.go:221 | `TestExportBagConformant`, `TestExportPackageBag`, `TestBagEncodePath_EncodesOnlyWhatRFC8493Requires` (bagit_test.go) | README.md:1045 | working |
| Structure and plan export/import | Hash-keyed JSON/CSV/MD of an archive layout or a plan. | `App.StructureExport` exports.go:105; `App.ImportPlan` exports.go:542 | `TestExportImport_StructureAndPlanRoundTrip` (exports_test.go); `TestPlan_ImportRefusesUnconfinedPaths` | README.md:1081 | working |
| Portable catalog export | catalog.json export with a SHA-256. | `App.ExportPortableCatalog` catalog_export.go:31; route main.go:899 | `TestPortableCatalog_HoldsEveryRecordOnBothEngines` (catalog_upgrade_test.go). Route: not found. | STATUS.md:28 | partly |
| Export naming | Each export in a new time-named folder with EXPORT-INFO.txt. | export_names.go:26 | `TestExports_OrderedByWhenMade`, `TestExports_BagNames` (delete_gate_review_test.go) | KNOWN_ISSUES.md:37 | working |

## 14. Retention, removal and the delete gate

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Delete gate | Prepare lists exact targets; execute needs the typed word and the same page session. 10 ops. | `App.PrepareDestructive` destructive.go:145; `App.ExecuteDestructive` destructive.go:187; ops destructive_ops.go:16-406, export_gate.go:16, leftovers.go:80, mirror_previous_gate.go:69 | `TestDestructive_PrepareThenExecute`, `TestDestructive_Refusals`, `TestDestructive_OldRoutesNeedConfirmation` (destructive_test.go); destructive_paths_test.go (5); `TestDestructiveUI_InFlightConfirmation` | README.md:945; handbook/10 | working |
| Remove an archive | Retire or remove; removal only via the gate. | `App.RemoveArchive` removal.go:79 | `TestRemoveEmptyArchive`, `TestRemoveGuardedKeepsVolumes` (removal_test.go); `TestDestructive_ArchiveRemoval` | handbook/10 "Removing an archive" | working |
| Quarantine | Move files aside, never delete; restore or reconcile. | `App.Quarantine` quarantine.go:615; `App.UnQuarantine` quarantine.go:693; `App.ReconcileQuarantine` quarantine.go:863 | `TestQuarantine_ManagedTerritoryRoundTrip`, `TestQuarantine_ReconcileHumanRemoved` (quarantine_test.go); `TestDestructive_Quarantine` | README.md:978 | working |
| Retention of scans, comparisons, catalog backups | Never removes the newest good one or one made in the last day. | `removeRetained` retention.go:40 | `TestRetention_ScansKeepTheLastDayAndTheNewestComplete`, `TestRetention_FilesKeepTheNewestAndTheLastDay`, `TestRetention_RuleIsStatedInTheUIAndDocs` (retention_test.go) | STATUS.md:39; not in handbook | working |
| Leftovers | Lists files earlier runs left behind; removal through the gate. | `App.Leftovers` leftovers.go:47 | `TestLeftovers_ListedAndRemovedOnlyThroughTheGate` (leftovers_test.go) | KNOWN_ISSUES.md:34 | partly (a running job's files can be listed, KNOWN_ISSUES.md:39) |
| Scratch helper | The only code that removes Obelisk's own scratch. | scratch.go | scratch_test.go (7); `TestRemovals_OnlyTheHelperAndTheGateRemoveFiles` (removal_rule_test.go) | STATUS.md:39 | working |

## 15. App backup and migrate

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| App backup export | Bundle of catalog.db, config, scan history; keys optional. | `App.ExportAppBackup` appbackup.go:346; route main.go:919 | `TestAppBackup_ExportRestoreRoundTrip`, `TestAppBackup_IncludeKeys` (appbackup_test.go); appbackup_db_test.go (23) | handbook/12-moving-to-a-new-computer.md | working |
| App backup restore | Checks the bundle, keeps a pre-restore copy, swaps; only through the gate. | `App.RestoreAppBackup` appbackup.go:539; gate op `appbackup-restore` destructive_ops.go:84 | appbackup_db_test.go, appbackup_prerestore_test.go, appbackup_heldsettings_test.go; `TestDestructive_OldRoutesNeedConfirmation` | handbook/12 "Step 3" | partly (KNOWN_ISSUES.md:107 interrupted restores) |
| Inspect a backup | Lists members before restore. | `App.InspectAppBackup` appbackup.go:511 | `TestJobRestoreMembers_RefusalBeforePublication` | handbook/12 | partly (route main.go:948 not called by a test) |
| Held settings | Settings from a restore wait for "Confirm". | `App.HeldSettings` heldsettings.go:77; `App.ApplyHeldSettings` heldsettings.go:94 | `TestRestoreAppBackup_HoldsProgramSettings`, `TestRestoreAppBackup_HeldSettingsAreChecked` | not found in handbook | partly (routes main.go:857-869 not called by a test) |
| Automatic app backup | One bundle per day or week, keys never included. | `App.maybeAutoExport` (called at main.go:145, 149) | `TestAutoExport_DoneForThePeriodTouchesNothing`, `TestAppBackupExport_FolderDecidedByRealLocation` | pipeline.go:103-108 comments | working |
| Legacy ~/.mnemo data move | One-time copy into ~/.obelisk, hash-checked. | `App.MigrateLegacyDataDir` migrate.go:81 | `TestRenameCompat_MigrateCopiesVerifiesAndSwitches` (rename_compat_test.go) | ARCHITECTURE.md:1023 | working |

## 16. GUI-only build (Windows alpha)

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Launcher-only binary | Built with `-tags guionly`; only two modes; any other argument exits 2. No HTTP server. | main_gui.go:23-46 | `TestGUIOnlyBinary` (gui_only_build_test.go:90) | scripts/windows-alpha/SUPPORTED.md; ARCHITECTURE.md:940 | working (for its narrow scope) |
| Disposable inventory | Inventories a small generated source into a new catalog. | `runGUIInventory` gui_inventory.go:445 | `TestGUIInventoryEmptyAndCLI`; gui_inventory_test.go (7), gui_inventory_correction_test.go (6) | scripts/windows-alpha/SUPPORTED.md | working (bounded: 64 files, SUPPORTED.md "Producer limits") |
| Read-only catalog viewer | Reads one catalog file; answers search lines on stdin. | `runGUICatalog` gui_catalog.go:304 | `TestGUICatalogReadLifecycle`, `TestGUIExactNameProtocol`, `TestGUIComparisonEnumeration` | scripts/gui-preview/README.md | working (bounded) |
| Node launcher and preview server | `Launch.cmd` and a loopback Node server outside Go. | scripts/windows-alpha/launcher.mjs; scripts/gui-preview/server.mjs | scripts/windows-alpha/*.test.mjs; scripts/gui-preview/*.test.mjs | scripts/windows-alpha/QUICKSTART.md | partly (SUPPORTED.md lists "Still unqualified": clean machine, scale, ACLs, power loss and more) |

## 17. Settings and config

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Read and save config | Validated config.json; token redacted in replies. | `App.LoadConfig` config.go:134; `App.SaveConfig` config.go:167; `configResponse` main.go:372 | config_boundary_test.go (12); `TestConfigAPI_NeverReturnsToken` (hardening_test.go); 14 tests call `GET/PUT /api/config` | handbook/02 | working |
| First-use init | `-init-config` creates settings once; never overwrites damaged ones. | `App.InitializeConfig` config.go:142; `loadStartupConfig` (main.go:114) | `TestConfigInitCLI_Lifecycle` (config_init_cli_test.go); config_init_safety_test.go; config_init_fault_test.go | README.md:245; handbook/01 | working |
| Setup interview | Asks data kind, location, targets; sets defaults. | `App.ApplySetup` setup.go:239 | setup_test.go (9), incl. `TestApplySetup_MatrixCoherent` (3,456 cases, STATUS.md:38) | handbook/01 "Step 5" | working |
| Tools and preflight | Finds tar, gpg, par2 and optional tools. | `App.Preflight` pipeline.go:235; `App.ToolsView` tools.go:40 | `TestToolsCatalog`, `TestToolBrowseToBinary` (settings_test.go); toolconfig_test.go | handbook/01 "Step 4" | partly (routes `/api/preflight`, `/api/tools` not called by a test) |
| Remove stored token | Takes auth_token out of config.json. | `App.RemoveAuthToken` config.go:428 | `TestSettings_RemoveToken` (removetoken_test.go) | ui/index.html:3910 help text | working |
| UI mode | Guided / Standard / Everything; presentation only. | `Config.UIMode` pipeline.go:79-85 | `TestUIMode_DefaultAndMergePersist` (uimode_test.go) | README | working |

## 18. Sign-in and sessions

| Feature | What it does | Entry point | Tests | Docs | State |
|---|---|---|---|---|---|
| Session gate | Deny by default; cookie + page key, or Bearer token, or a one-use ticket. | `sessionAuth.middleware` session_auth.go:244; `serverHandler` session_auth.go:581 | `TestRoutes_EveryRegisteredRouteNeedsASession`, `TestRoutes_ValidSessionIsAcceptedOnEveryRoute`, `TestUIShell_LoadsWithoutSessionAndHoldsNoUserData` (session_auth_test.go) | README.md:204-243 | working |
| Owner sign-in at start | Opens the browser with a one-time link (60 s). | `startOwnerSignIn` session_signin.go:257; `handleSignIn` session_auth.go:321 | `TestSignIn_LinkWorksOnceThenIsRefused`, `TestSignIn_ExpiredLinkIsRefused`, `TestSignIn_BrowserCommandLineHoldsNoLink` | README.md:214; handbook/01 | working |
| `obelisk -signin` | Gets a new link from the running server via an owner-only file. | `runSignIn` session_signin.go:291; `handleReenter` session_auth.go:486 | `TestSignIn_CommandGivesTheSameAccountAWayBackIn`, `TestSignInCommand_RefusesAnImpostorOnThePort`, `TestReenter_WrongProofAndReplayAreRefused` | README.md:220-235 | working |
| Token sign-in | UI swaps a token for a one-time link; token never in a URL. | `handleExchange` session_auth.go:362 | `TestToken_ExchangeGivesAOneTimeLinkAndURLTokenIsRefused`, `TestUI_TokenSignInDoesNotRepromptAndSendsThePageKey` | README.md:204 | working |
| Download tickets | One-use, 30 s, bound to one URL and one session. | `handleTicket` session_auth.go:382; `redeemTicket` session_auth.go:219 | `TestDownloadTicket_WorksOnceForOneURLAndOneSession` (session_review_test.go); `TestDownloadLink_*` (session_lows_test.go) | KNOWN_ISSUES.md:12 | partly ("Save link as" does not work, KNOWN_ISSUES.md:12-13) |
| CSRF and Host guard | Host must be loopback on the bound port; `X-Requested-By`; no CORS. | `apiGuard` main.go:251 | apiguard_test.go (8 tests) | ARCHITECTURE.md | working |
| No framing | CSP `frame-ancestors 'none'`. | `denyFraming` session_auth.go:589 | `TestServer_NoResponseCanBeFramed` (session_review_test.go) | — | working |
| Limit stated by the project | Does not keep out programs under the same OS account or an admin. | — | `TestDocs_StateWhatSignInDoesNotCover` (session_lows_test.go) | KNOWN_ISSUES.md:9-10; README.md:237 | as documented |

## 19. Open PRs #45–#70

`git diff --stat origin/main...pr/N` was run for each.
PRs #46–#64 change only Markdown files.
PRs #45 and #65–#70 change code.

### Code PRs

| PR | Title (last commit) | Files | What it adds | Tests it adds | State on its branch |
|---|---|---|---|---|---|
| #45 | Make, copy and prove a key before anything is encrypted with it (5 commits) | 35 files, +2685/-117. New: keys_ready.go, adopted_guard.go. Changes main.go, pipeline.go, writer.go, store.go, ui/index.html, ci.yml, KNOWN_ISSUES.md, handbook 02 and troubleshooting. | A key is "not ready" until it is in both keystores and an offline copy is proven. Encrypted builds refuse with `key_not_ready` (pr/45 main.go build route). One shared current key replaces a key per package; "Separate key…" for one package. New routes `POST /api/keys/{ref}/reveal`, `/save-file`, `/prove`. **Removes `GET /api/keys/{ref}/qr.png`.** `POST /api/keys` no longer returns the passphrase. Adopted backups are never encrypted or re-written (adopted_guard.go). Key sheets number lines as `L02/03`. | 24 new tests, e.g. `TestKeyReady_CreateCopyProveBuild`, `TestKeyReady_NoGetRouteServesTheKey`, `TestKeyReady_SentinelPassphraseNeverLeaks`, `TestUI_FirstStartToEncryptedBuildThroughThePage`, `TestAdopted_NeverEncryptedOrRewritten`, `TestKeySheet_MissingLastLineFailsAndNamesIt` | Unmerged. Not run by this audit. Changes key doctrine (shared key); needs the owner's ruling. |
| #65 | Check space before writing a spanned volume | pipeline.go, span.go, span_set_test.go (+77/-3) | Checks free space for the segment plus parity and sidecars before a span write (span.go:203 hunk). RESTORE.txt counts a separate parity medium. | `TestSpanFreeSpaceIncludesParityAndSidecars`, `TestSpannedRestoreNoteCountsDedicatedParityMedium` | Unmerged |
| #66 | Reject incomplete Go test results in CI | .github/workflows/ci.yml, scripts/ci/go-known-failures.mjs, its test (+93/-7) | CI fails when the Go test JSON is incomplete. CI only; no product change. | scripts/ci/go-known-failures.test.mjs (new, 64 lines) | Unmerged |
| #67 | Preserve events when assignment clearing fails | store.go (`Store.DeleteEvent` store.go:3199 hunk), event_delete_test.go | An event is kept if clearing its file assignments fails. | `TestDeleteEventPreservesEventWhenClearingAssignmentsFails` | Unmerged |
| #68 | Distinguish a byte match from verified copy credit | ui/index.html (~line 2382-2402), verify_copy_ui_test.go | The UI no longer calls a byte match "verified credit". | `TestVerifyCopyUIReportsAnUncreditedMatch` | Unmerged |
| #69 | Recover a portable catalog into a fresh data folder | catalog_recover.go (new), catalog_recover_test.go, main.go (+7), docs/RESTORE_RUNBOOK.md | New subcommand `obelisk recover-catalog -from -sha256 -data`. Checks the digest, makes a new folder (refuses an existing one), takes the data-folder lock, publishes catalog.json. See SURFACES.md CLI. | `TestRecoverPortableCatalogAcrossEngines`, `TestRecoverPortableCatalogRejectsBeforeCreatingFolder` | Unmerged |
| #70 | Automate the clean-machine catalog recovery drill | Same as #69 plus config_init_cli_test.go | Stacked on #69 (contains commit 279dd0a). Extends `TestConfigInitCLI_Lifecycle` with a "recovered-catalog" run through the real binary. | extends `TestConfigInitCLI_Lifecycle` (pr/70 config_init_cli_test.go:24) | Unmerged; merge after or instead of #69 |

### Docs-only PRs

| PR | File(s) | Kind |
|---|---|---|
| #46 | AGENTS.md, CLAUDE.md, docs/DECISIONS.md, docs/RUNLOG.md, docs/STATUS.md, docs/development/CODEX_HANDOFF.md, docs/handoff/OBK-P001.md, docs/handoff/TEMPLATE.md (+304/-505) | Workflow and decision ledger. It edits CLAUDE.md and STATUS.md. |
| #47 | docs/scope/beta-finish.md | Scope |
| #48 | docs/scope/platforms.md | Scope |
| #49 | docs/scope/shakedown.md | Scope |
| #50 | docs/scope/drive-intelligence.md | Scope |
| #51 | docs/scope/keys-roadmap.md | Scope |
| #52 | docs/scope/space-map.md | Scope |
| #53 | docs/scope/restore-keystore.md | Scope |
| #54 | docs/scope/resilience.md | Scope |
| #55 | docs/review/R01-restore.md | Review / drill evidence |
| #56 | docs/review/R04-catalog.md | Review / drill evidence |
| #57 | docs/scope/product-launch.md | Scope |
| #58 | docs/review/R05-security.md | Review |
| #59 | docs/review/R02-safety.md | Review |
| #60 | docs/review/R03-keys.md | Review |
| #61 | docs/review/R07-build.md | Review |
| #62 | docs/review/R08-tests.md | Review |
| #63 | docs/review/R06-wording.md | Review |
| #64 | docs/scope/product-plan.md | Scope (vision §9 flags two items in it as needing the owner's confirmation) |

## Gaps in brief

- Card Check and Compare drives have no handbook page (grep of docs/handbook for both: no match).
- 130 of 189 route patterns are not called, by method and path, in any test (see SURFACES.md). The features behind many of them are tested through App methods instead.
- Untested: `App.SpaceAdvice` (space.go:75), `Store.ExploreStats` (treemap.go:595), `Store.RecomputeProtection` (profiles.go:691), `App.CreateBurnQueue` / `ResetBurnQueue` (burner.go:99, 326), `App.TapeCheck` (tape.go:214), `detectLTFSMounts`, `App.MoveFolder` (plans.go:347), `App.AdoptDestination` (plans.go:609), dock session routes.
- No live hardware test for tape, optical or SMART.
- Raw tape and the layered space map are not built.

## Second review (step 9)

**Raised by: independent Claude subagent (step 9)**, a fresh general-purpose agent that had not seen the audit work, given the instruction "Check this report against the repository. List anything wrong, missing or overstated, with file:line. Do not change files." Each point below is the reviewer's, followed by the lead auditor's response. The lead auditor re-read the cited code for every point marked agreed.

1. **Raised:** Six rows are marked working against the file's own rule (Write, Mirror, Hand restore, Build, Plan, Adopt).
   **Response:** Agreed and fixed: all six are now partly, each with its reason.
2. **Raised:** PR #67's Windows CI fails; #66 has a failed Linux run.
   **Response:** Agreed; PRS.md reports CI per PR. The "State on its branch" column is about the feature, not CI, so it is left as is.
3. **Raised:** The #45 file list omits six files and the new `/reveal` route.
   **Response:** Agreed; PRS.md carries the full #45 diff and the route.
4. **Raised:** Missing rows: the jobs board, stalled jobs, the live performance strip, the activity log, and `/api/mounts`, `/api/pathinfo`, `/api/media`, `/api/slow-edit`.
   **Response:** Agreed in part. The routes are all in SURFACES.md (189 patterns). FEATURES lists user-facing features. Added as one row for the jobs board and performance strip below; the helper routes stay in SURFACES.md only.
5. **Raised:** `AssertOutsideSources`/`CheckOutsideSources` are defined at store.go:2482 and destauth.go:333, not config.go:273.
   **Response:** Agreed and fixed.
6. **Raised:** Spanning under-reports the missing capacity check and the single-medium par2 set.
   **Response:** Agreed and fixed.

### Rows added in step 9

| Feature | What it does | Entry point | State |
|---|---|---|---|
| Jobs board and job detail | Lists jobs, their state, and whether the final state was saved (`Unrecorded`, `PersistError`). | `GET /api/jobs`, `GET /api/jobs/{id}`, `GET /api/stalled` (SURFACES.md) | partly (no per-file errors, no throughput history; DIAGNOSTICS.md) |
| Live performance strip | Current read and write rates and system information. | perf.go; `GET /api/perf`, `GET /api/sysinfo` | working (DIAGNOSTICS.md, Met) |
