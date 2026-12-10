Status: IN PROGRESS

# Tests and documentation review


Product checkout at main `dd271ca66b47b0b0284de2241aa24b193dcd2274`. Shared task rules and decision IDs were read from branch `obk-p001-ledger` at `009deeb`. Go 1.27.0, PAR2 0.8.1 and GnuPG 2.4.7. All test instrumentation and outputs are confined to scratch copies. The report is the only branch diff.

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D38 | partly | Running three uncached coverage attempts on both engines | Both engine CI jobs documented | Cloud overlay blocks valid destination-write results. | Medium | .github/workflows/ci.yml:67, .github/workflows/ci.yml:163, .github/workflows/ci.yml:327 |
| D61 | partly | Current JSON round-trip and frozen compatibility cases tracked | Fixture policy in AGENTS and CONTRIBUTING | Release-specific fixture completeness needs a format-by-format inventory. | Medium | schema_test.go:18, frozen_fixture_test.go:1 |
| D118 | partly | Comparing handbook claims against current code | User-facing docs | Some broad safety/privacy claims need narrower wording. | Medium | docs/handbook/00-what-is-this.md:49 |

## Step 1. Coverage and outcomes

In progress. Results are recorded from terminal JSON events only. Coverage from a failed run is incomplete and is unsuitable as a CI floor.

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
