# Hazards — December 2026 audit (step 4)

Main at `dd271ca`, open PRs #45–#70. Citations are `file:line` on main unless marked `pr/N:`. "Inferred" means read from code with no test behind it. A hazard that can only be proven on a real drive is marked **deferred** and listed in DEFERRED.md.

How this file was made: a helper agent gathered the evidence for every hazard (sections 1–16 below). The lead auditor then checked each High against the code and added what the restore drill and the live app check found. A High marked "checked" was re-read by the lead auditor at the lines cited; the others rest on the helper's reading. Step 9 puts the whole file through an independent second review.

## Summary, Highs first

| Hazard | Handled? | Severity | Deferred? |
| --- | --- | --- | --- |
| 6. Corruption and false "verified" | Partly | **High** | Yes: fake-capacity stick, drive with bad sectors |
| 3. Crash, power loss, sleep, USB pull | Partly | **High** | Yes: exFAT and NTFS USB pulled mid-write; laptop sleep |
| 8. Keys | Partly (PR #45 unmerged) | **High** | Yes for issue #43 |
| 10. Windows (case and reserved names in packages) | Partly | **High** for package names; Medium for the rest | Yes: NTFS USB, OneDrive, Defender |
| 14. Supply chain and signing | Partly | **High** | No |
| 16. Agent risks | Partly | **High** | No |
| 13. Local server and Docker | Partly | **High** in Docker or on a LAN; Medium native | Yes: a real Docker or TrueNAS run |
| 15. Wording that promises more than the code | Partly | **High** where a doc says "verified" falsely; Low otherwise; prose lint scope conflicts with the Dec 11 ruling | No |
| 1. Source data never modified | Yes, mostly | High if it failed; no open High found | Partly: SMB source, 8.3 names |
| 2. Delete and overwrite | Yes, mostly | High if it failed; no open High found | No |
| 7. Hand restore on Windows and Linux | Partly | Medium | Yes: Blu-ray pilot, LTO drill, Linux, Mac |
| 4. Drive identity | Partly | Medium (High for keystores until #43) | Yes: bridges, docks, clones |
| 5. Media size and spanning | Partly | Medium | Yes: USB near full, BD-R, LTFS |
| 9. Catalog | Yes, mostly | Medium (3M not proven) | NAS-scale data |
| 11. exFAT | Partly | Medium | Yes: exFAT USB with a power pull |
| 12. Time | Mostly | Low | Yes: FAT32/exFAT from another OS |

## The Highs

1. **"Verified" right after a write reads the cache, not the medium** (hazard 6). Checked. `outFolder.Commit` calls `st.file.Sync()` and then the publish path reads the staged bytes back through the same open handle (`outfolder.go:277-299`; `VerifyStage` seeks the same `stage.file` to 0 and hashes it, `destroot_stage.go:159-172`). A sync writes the cache out; it does not drop it, so the read is served from memory. `WriteChunk` then sets `c.VerifiedAt = &now` (`writer.go:519-521`). The comment at `mirror.go:66-67` says the sync makes the read-back "see the medium, not cache"; that is not so. README.md:484 promises a re-hash of "what actually landed on the medium". A drive that drops writes or a fake-capacity stick can be credited as a verified copy until the next routine verify. D02 says credit only when Obelisk "reads matching bytes from the medium".
2. **A copy can be recorded whose file name never reached the disk** (hazard 3). Checked. On Unix the publish rename (`deststage_unix.go:111-115`) is not followed by a sync of the folder; no `syncDir` call exists in `deststage_unix.go`, `destroot_stage.go` or `outfolder.go`. On Windows `syncDir` does nothing (`dirsync_windows.go`). Meanwhile the catalog commits durably. After a power cut the catalog can claim a copy that is not there until the next verify. exFAT has no journal, and nothing keeps the machine awake during a long write.
3. **On main, every encrypted build makes a new key and uses it at once, with no offline copy and no typed-back proof** (hazard 8). Checked: `pipeline.go:1500-1508` calls `GenerateKey` inside the build. Doctrine §4: "A key is ready only when it is in both keystores and the user has typed it back from an offline copy", and the first key needs several copies (Nov 25). PR #45 adds the proof (`pr/45:keys_ready.go:180-183`), but one proven copy makes a key ready, and its handbook says "make at least one" (`pr/45:docs/handbook/02-set-up-safely.md:62`).
4. **Package names that clash on Windows are not checked** (hazard 10). Checked: extraction refuses only `:` and `\` (`tarpkg.go:196`) and stops at the second of two names that differ only by case (`O_EXCL`, `tarpkg.go:233-238`), so an in-app restore stops partway. A hand restore with Windows `tar.exe` has no such check and can overwrite one file with the other. A TrueNAS (case-sensitive) source can hold both `IMG_1.CR3` and `img_1.cr3`. Mirrors and plans check (`classify.go:259-278`); packages do not.
5. **Releases are not signed** (hazard 14). Checked: `.github/workflows/release.yml` has no signing step, and the v0.9.1 release assets are six zips, a source tarball and `SHA-256SUMS.txt` with no signature (`gh release view v0.9.1`). Doctrine §4 says releases are signed by the workflow.
6. **Agents are told to merge; nothing is reviewed** (hazard 16). Checked: main's `CLAUDE.md` step 4 says "When CI is green, merge with a merge commit"; branch protection requires 0 approving reviews (`gh api …/branches/main/protection`: `required_approving_review_count` 0). None of the 26 open PRs has a review or comment (PRS.md). PR #64 states rulings as "Nathan confirmed on 2026-12-10" (`pr/64:docs/scope/product-plan.md:35`).
7. **The Docker container runs as root, over plain HTTP, on every interface** (hazard 13). Checked that the Dockerfile has no `USER` line. The token gets no strength check or rate limit (helper's reading of `main.go:159-171`, `session_auth.go:362`); the example source mounts are `:ro` (`docker-compose.yml:40-41`), but the app neither requires nor detects a read-only mount. The `:latest` tag the compose file pulls (`docker-compose.yml:15`) is probably frozen at v0.9.1, before the session sign-in, delete gate and key fixes: `release.yml:155-156` moves `latest` only for a plain release, both releases are pre-releases, and the September workflow tagged `latest` on every release (`git show 3282c9c:.github/workflows/release.yml:92`). Not confirmed against GHCR (needs the read:packages scope). [Corrected and extended in step 9.] The container was not run here (Docker is not installed; DEFERRED.md).
8. **The docs promise more than the code on "verified"** (hazard 15). Follows from High 1: README.md:484 and :545 and the `mirror.go:66` comment state something the code does not do. Under Nathan's ruling (no blanket wording rules; docs may quote phrases) this is an accuracy problem, not a wording-rule one.

## Added by the lead auditor

- **A passphrase is served on a GET, without `no-store`** (hazard 8, Medium). `GET /api/keys/{ref}/qr.png` (`main.go:2574-2588`) returns a QR image of `MNEMO1|ref|passphrase`. Only `session_auth.go` sets `Cache-Control: no-store`; this route does not, and no test names it. `POST /api/keys` also returns the new passphrase in JSON (`main.go:2558-2565`). Vision §3: "no secret ever in a response or URL". PR #45 removes both routes but adds `POST /api/keys/{ref}/reveal` (`pr/45:main.go:2589-2596`), which returns the passphrase in JSON with `no-store`, so the rule still needs Nathan's ruling (QUESTIONS.md A7). PR #45's `prove` route takes the proof text and its kind from the request (`pr/45:main.go:2618-2625`): pasting back the key just revealed counts as proof of an offline copy that may not exist. [Corrected in step 9.]
- **Windows hand restore can need 7-Zip** (hazard 7, Medium). Every RESTORE.txt says Windows' built-in tar refuses names outside the system code page and points to 7-Zip. On this laptop bsdtar restored every name, and 7-Zip 26.06 did too (RESTORE_DRILL.md). Where the refusal happens, doctrine promise 2 ("stock par2, gpg and tar") does not hold on Windows; RESTORE.txt names no minimum 7-Zip version.
- **The spanned par2 set lives on one medium alone** (hazard 5, Medium). In the drill the par2 files were only on medium 4 of 4. Lose that one and no segment can be repaired. The segments still restore if undamaged.
- **The app can't make a private package on a one-disk machine** (hazard 8, a product decision, not a defect). `keystore_rules.go:151` refuses two keystores on one physical disk, with no override.
- **The health check proves only that the server answers** (hazard 13, Low): `/api/health` returns `ok`, version and schema (live check in SURFACES.md); the Docker `HEALTHCHECK` loads `/`.
- **The activity log can drop a line** (hazard 3, Low): `Store.Log` ignores the save error (`store.go:2133-2138`), but the entry stays queued for the next save (`store.go:2140-2150`); it is lost only if no later save succeeds before the app exits. [Narrowed in step 9.]

---

## 1. Source data never modified

- **(a)** Yes, mostly.
- **(b) Code:**
  - Gate by identity, not spelling: `locateForGate`/`gateFolder.overlaps` (source_gate.go:92, 160), `decideOutput`/`reserveOutput` (source_gate.go:339, 371). Live outputs are held against sources registered mid-run (source_gate.go:387-560).
  - `AuthorizeDestination` (destauth.go:572), `inspectDestination` (destauth.go:763), `sameFolderOtherLetter` (destauth.go:299) and `CheckFileOutsideSources` (destauth.go:381).
  - Every folder below the root is checked again when used: `DestRoot.MkdirAll`/`checkParent` (destauth.go:1086-1161). This covers policy, the same volume and mount points below.
  - Writes go into a private stage and are published by rename on a handle (destroot_stage.go:104-154, deststage_windows.go:60-100, deststage_unix.go:95-118). A hard-linked or junctioned name at the destination is replaced, never written through.
  - Restore uses `checkNewRestoreFolder`/`outsideSourcesByIdentity` (restore_guard.go:332, 363). Quarantine works only inside managed territory, decided by real location (quarantine.go:163).
  - Raw `os.OpenFile` writers outside the guarded helpers are limited to the data folder, lock files, scratch and the staging tar (grep: catalogdb_backup.go:76, dataowner.go:140, keystore_lock.go:106, scratch.go:721, tarpkg.go:32).
- **(c) Tests:**
  - destauth_test.go: `TestDestAuth_HardLinkedDestinationLeaf`, `_SymlinkAliasOfSourceRefused`, `_NestedSymlinkLeafRefused`, `_AncestorDestinationRefused`, `_EqualAndInsideSourceStillRefused`.
  - destauth_windows_test.go: `TestDestAuth_JunctionAliasOfSourceRefused`, `_NestedJunctionLeafRefused`, `_SidecarThroughNestedJunctionRefused`, `_RootSubstitutedAfterAuthorization`, `_ExtendedLengthPrefixRefused`, `_ShortNameSpellingRefused`.
  - source_gate_skeptic_test.go: `TestGate_NewOutputInsideASourceByAnotherNameIsRefused`.
  - source_gate_test.go: `TestSourcePaths_EveryAdditionGoesThroughTheGate`.
  - outfolder_writers_test.go: `TestNoWriterUsesSpellingOnlySourceCheck`, plus the `*_DecidedByRealLocation` set.
  - restore_guard_test.go: `TestRestore_RefusesOutputThatIsASource`.
  - removal_rule_test.go: `TestRemovals_OnlyTheHelperAndTheGateRemoveFiles`.
  - exec_guard_test.go: `TestProcessStartsOnlyThroughHardeningHelpers`.
- **(d) What is left:**
  - The 8.3 test skips when the volume makes no short names (destauth_windows_test.go:314), so CI coverage depends on the runner. The junction tests skip without mklink (:65).
  - The doctrine says "checked file by file". The code checks each folder by identity when it is used, and each leaf publish replaces the name. No test shows that a source registered while a single long file is being written is refused before publish. `TestAuthorize_SeesASourceRegisteredSinceItsCheck` covers the authorization step.
  - Reading a source changes its atime. That is not a data change, but on a NAS with atime on it causes writes. Not documented.
  - No test holds a source on an SMB share (TrueNAS), where file IDs can be unstable. `TestSourceOnUnreachableShare_NoVolumeStillRefuses` covers only the unreachable case.
- **(e) Severity:** High.
- **(f) Deferred:** an SMB source from TrueNAS on Windows, and an NTFS volume with 8.3 names on.

## 2. Delete and overwrite

- **(a)** Yes, mostly.
- **(b) Code:**
  - `PrepareDestructive`/`ExecuteDestructive` (destructive.go:145-238). The words are `"Delete"`/`"Overwrite"` (destructive.go:48-49), compared exactly at :222.
  - The token is one-time (deleted at :191) and lasts 5 minutes (:46). It is bound to the session (:203) and to a digest of its targets, which is worked out again before running (:225-234).
  - Older direct routes answer `needsConfirmation` (:240). Gated removal uses `removeGatedEntryIn` (:323).
  - Scratch helper `removeOwned`/scratch.go: by identity, following no links.
  - Retention: `removeRetained` keeps the newest by both time and name, and anything under a day old (retention.go:39-80).
  - Mirror previous versions: mirror_previous.go and mirror_previous_gate.go. Write-over goes through write_over.go.
- **(c) Tests:**
  - destructive_test.go: `TestDestructive_PrepareThenExecute`, `_Refusals`, `_OldRoutesNeedConfirmation`.
  - destructive_paths_test.go: `TestDestructive_*`.
  - scratch_test.go: `TestScratch_LinkInsideIsNotFollowed`, `_PathUnderASourceRootIsRefused`, `_CrashPartWayLeavesNothingHalfRemovedUnderItsName`.
  - retention_test.go: `TestRetention_*`.
  - mirror_previous_test.go: `TestMirrorKeep_*`, including `_CrashAtEachStep`, `_RemovedOnlyThroughTheGate`, `_SpaceForKeptVersionsIsCheckedFirst`.
  - write_over_test.go: `TestWriteOver_SaysWhatIsThereFirst`, `TestFinalize_ReplacesOnlyItsOwnSeal`.
  - leftovers_test.go: `TestLeftovers_ListedAndRemovedOnlyThroughTheGate`, `TestOutFolder_NeverReplacesAnExistingFile`.
  - removal_rule_test.go: `TestRemovals_OnlyTheHelperAndTheGateRemoveFiles`.
  - readme_claims_test.go: `TestREADME_DeleteGateClaimIsAccurate`.
- **(d) What is left:**
  - **A leftover can be offered while a job uses it.** There is no age floor or job lock on the list (KNOWN_ISSUES.md:39, admitted). Typing Delete can remove a running build's staging. Medium.
  - Retention works by mtime and name. A clock set wrong could age every backup at once. The newest is still kept (retention.go:69-71). Low.
  - Quarantine moves files under `_deleted/` and is reversible; `pruneEmptyStaging` (quarantine.go:979) removes empty folders. Fine, but check that the removal rule test lists it.
  - The typed word is checked on the server. Any script running in the page with the session can send it; that is the stated sign-in limit (KNOWN_ISSUES.md:9-10).
- **(e) Severity:** High.
- **(f) Deferred:** no.

## 3. Crash, power loss, sleep, USB pull mid-write

- **(a)** Partly.
- **(b) Code:**
  - File data is synced before publish: outfolder.go:279 and :317, destroot_stage.go:251, writer.go:225, mirror.go:122, tarpkg.go:61.
  - The catalog is SQLite WAL with synchronous FULL (catalogdb.go:14, :67). The JSON engine syncs the file and then the folder (store.go:1898-1925).
  - The job end commits in the same transaction as the catalog changes (STATUS.md, S7 row). A job left RUNNING becomes INTERRUPTED on open (store_jobs.go:287, job_load.go:149).
  - Keystores sync the file and the folder (keystore_lock.go:228, 251, 309). Config syncs too (config.go:367, 403).
  - Windows publish without replace uses `MoveFileEx(...WRITE_THROUGH)` (publish_absent_windows.go:40). The handle rename (deststage_windows.go:100) has no write-through.
- **(c) Tests:**
  - durable_completion_test.go: `TestDurableCompletion_A` to `_G`. durable_completion_followup_test.go: `_H` to `_K`.
  - durability_gate_test.go: `TestBuildChunk_TerminalStageWriteIsDurabilityGate`.
  - writer_flush_test.go: `TestRingCopy_FailedFinalFlushIsNotSuccess`, `TestWriteChunk_FailedFinalFlushRecordsNoCopy`.
  - keystore_lock_more_test.go: `TestKeystoreLock_CrashAtEveryKillPoint`. mirror_previous_test.go: `TestMirrorKeep_CrashAtEachStep`.
  - catalogdb_migrate_test.go: `TestCatalogMove_ResumesAfterStop`. persistence_test.go: `TestWriteCatalog_SaveFailurePropagates`.
  - Every kill-point test is simulated in the process. None pulls power or a cable.
- **(d) What is left:**
  - **High: no folder sync after a destination publish on Unix** (deststage_unix.go:111-118). The parent handle `to` is open but never synced. The payload's name can be lost after the catalog has committed the copy.
  - **Windows has no folder or volume flush** (dirsync_windows.go:9). On exFAT, and on USB drives set to "better performance" write caching, the publish can be lost after the catalog commit.
  - **Sleep is not blocked.** grep finds no SetThreadExecutionState, caffeinate or systemd-inhibit. A many-hour write can be cut by sleep; the only mention is handbook 03:166, after the fact. Medium.
  - **Writes do not resume.** An INTERRUPTED write starts over; nothing resumes a partial LTO or span write. Low to Medium (time, not data).
  - KNOWN_ISSUES.md:107 still lists "Interrupted moves, restores, and upgrades" under "Being fixed".
- **(e) Severity:** High (a copy recorded but gone counts as a false copy until the next verify).
- **(f) Deferred:** yes. Pull an exFAT USB drive and an NTFS USB drive mid-publish and just after "COMPLETED", with Windows write caching in both modes. Also put a laptop to sleep during a long write.

## 4. Drive identity

- **(a)** Partly.
- **(b) Code:**
  - `DeviceIdentity` keeps serial, model, size, bus, a note and the partition (deviceid.go:20-28). `busCaveat` marks a USB or 1394 bridge serial as possibly the enclosure's (deviceid.go:98-103). The UI shows "serial via bridge" (ui/index.html:2776).
  - Partition identity is used in credit (store_copies.go:398-406, 536-560).
  - Copy IDs: copy_id.go, `CreditPackageCheck` (store_copies.go:388-575). Two media with one ID are a conflict the user settles.
- **(c) Tests:**
  - partition_identity_test.go: `TestCreditCopyCheck_NeverCrossesPartitions`, `_MovedDriveNeedsItsPartition`, `_OtherKindOfPartitionIDIsUnknown`, `TestIngestDrive_TwoPartitionsAreTwoVolumes`.
  - copy_id_test.go: `TestCopyID_DuplicatedIDIsAConflictTheUserSettles`, `_MovedCopyIsFoundByItsID`, `_MissingOrUnreadableIDEarnsNoCredit`.
  - deviceid_volume_windows_test.go: `TestDeviceIdentity_UnknownDiskIsNotGuessed`, `_SpanningVolumeRecordsNoPartition`.
  - source_gate_skeptic_test.go: `TestKeystores_UnknownDiskIsNotProofOfSeparation`.
- **(d) What is left:**
  - A bridge serial is only a note in the UI. Nothing in credit, Card Check or keystore separation treats such an identity as weaker, against vision section 5 ("treat that drive's identity as weaker").
  - Nothing detects two physical drives that report the same serial (some multi-bay docks do this); grep finds no such check.
  - When the partition ID is unknown, `contradicts` does not rule out another partition (store_copies.go:398-406; from the lows15 re-check).
  - **Issue #43 is open:** a put-away keystore drive is not recognised, which the doctrine requires before the beta.
  - Cloned drives: a duplicate COPY-ID is caught only if both clones are seen. A cloned partition GUID with a hidden serial looks like the same drive. Not tested.
  - Spanned sets written before copy IDs cannot regain credit (KNOWN_ISSUES.md:100, #38).
- **(e) Severity:** Medium; High for keystore placement until #43.
- **(f) Deferred:** yes. A JMicron/ASMedia bridge that hides or repeats serials, a multi-bay dock, and a sector-cloned drive.

## 5. Media size and spanning

- **(a)** Partly. Spans are not checked on main.
- **(b) Code:**
  - Single write: the sum of staged files is checked against `destFree` (writer.go:395-410). If free space cannot be read, the check is skipped without a word (writer.go:408, `err == nil &&`).
  - Plan packing allows for par2 and 1.5% overhead: `payload := target/(1+par2/100)*0.985` (pipeline.go:894). Disc presets are 23/46/92 GB (pipeline.go:32).
  - FAT's 4 GB file limit: `CheckFileSizes` (destauth.go:1051). Space for kept mirror versions is checked first (mirror_previous_test.go `TestMirrorKeep_SpaceForKeptVersionsIsCheckedFirst`). Staging peak: `packageStagingPeak` (space.go:25, pipeline.go:1380).
- **(c) Tests:** `TestMirrorKeep_SpaceForKeptVersionsIsCheckedFirst`. On pr/65 only: `TestSpanFreeSpaceIncludesParityAndSidecars` and `TestSpannedRestoreNoteCountsDedicatedParityMedium` (span_set_test.go). I found no main test for the single-write "destination too small" refusal.
- **(d) What is left:**
  - On main a spanned segment write has no free-space check. pr/65 adds it at span.go:206. It still passes when free space cannot be read, has no margin for cluster rounding, and does not count space a write-over would free.
  - The 1.5% tar allowance can be too small for many small files (512-byte header plus up to 511 bytes of padding each, and pax records). Inferred.
  - No check of real disc or LTFS free space before a burn or tape write.
  - The par2 margin is per archive (pipeline.go:885). The runbook calls it "~10%" (RESTORE_RUNBOOK.md:27).
- **(e) Severity:** Medium (a write fails late; a full medium is caught by the read-back, not silent).
- **(f) Deferred:** yes. exFAT and NTFS USB near full, BD-R (UDF free-space reporting), LTFS tape.

## 6. Corruption and false "verified"

- **(a)** Partly.
- **(b) Code:**
  - Levels: only B (full hash) credits; A and C are advisory; an unknown level becomes B (verify_levels.go:1-66).
  - Writes: stream hash, then a read-back before publish (writer.go:455-470). Per-copy credit by copy ID (store_copies.go:388-575). A damaged copy loses credit at once (damaged_copy_test.go).
  - Stage verify: `verifyTarContents` (pipeline.go:1128-1175).
- **(c) Tests:**
  - verify_credit_test.go, per_copy_test.go, per_copy_recheck_test.go, damaged_copy_test.go.
  - review_fixes_test.go: `TestVerifyCampaign_AdvisoryMirrorIsNotCounted`, `TestCreditCopyCheck_SerialNeedsThePackageFolder`.
  - build_verify_test.go. writer_flush_test.go: `TestWriteChunk_FailedFinalFlushRecordsNoCopy`.
- **(d) What is left:**
  - **High: the read-back reads cache.** See Highs item 1. Nothing uses FILE_FLAG_NO_BUFFERING, O_DIRECT or a remount (grep finds none), so the first true read from the medium is the next level-B verify. A package larger than RAM is partly read from the medium.
  - **Stage verify skips the first tar member** `manifest-sha256.txt` without hashing it (pipeline.go:1152-1154). The test avoids corrupting it (build_verify_test.go:64-65). lows15 item 9 is still true.
  - Side finding, inferred: a source file named `manifest-sha256.txt` at the package root is written as a second member with that name (tarpkg.go:43-52). Stage verify then reports it "missing" (pipeline.go:1171-1174), so archiving a BagIt bag at a folder root fails the build. A hand `tar -x` would overwrite one with the other.
  - `exp != ""` skips the hash check for a file with no recorded hash (pipeline.go:1166). A legacy record is unchecked without a word.
  - Back up changes skips a damaged own copy and keeps its credit until the next verify (incremental.go:418-427; lows15 item 1).
- **(e) Severity:** High.
- **(f) Deferred:** yes. A fake-capacity USB stick and a drive with bad sectors, to show whether a write reads back VERIFIED.

## 7. Hand restore on Windows and Linux

- **(a)** Partly.
- **(b) Code:**
  - `writeRestoreTxt` (pipeline.go:1905-1964) and `spannedRestoreTxt` (pipeline.go:2016-2053).
  - The gpg pin (gpgpin.go:51-63): AES256, S2K mode 3 with SHA512 and count 65011712, no compression, its own home folder, `--no-options`, `--no-symkey-cache`.
  - Hashes on media are SHA256 (pipeline.go:752, 971, 1004).
- **(c) Tests:**
  - hand_restore_test.go: `TestHandRestore_FromRESTORE_txt`, `TestHandRestore_SpannedFromRESTORE_txt`.
  - gpg_pin_test.go: `TestBuildChunk_GpgOutputIsPinned` (v4 SKESK, SEIPD v1, not AEAD) and `TestGpgSession_IsolatedAndUncached`.
  - The scripts/ci/hand-restore.mjs gate fails if those tests skip. It runs with GNU tar on Linux and System32 bsdtar on Windows (ci.yml:83-84, 269-276).
  - tar_unicode_names_test.go and tar_names_test.go.
- **(d) What is left:**
  - The spanned hand restore builds a plain package only (hand_restore_test.go:295-299), so an encrypted span is never restored by hand.
  - No hand decrypt of a private manifest. No hand `par2 repair` (skipped on purpose, hand_restore_test.go:57).
  - The test adds `--batch --passphrase-fd 0` (hand_restore_test.go:84-87), so the real pinentry prompt is never exercised.
  - Non-AEAD output is not forced by any gpg option; a newer gpg's defaults are unchecked.
  - No macOS bsdtar run. Linux par2 and gpg come from apt with no version pin (ci.yml:40, 136).
  - RESTORE.txt does not say the `copy /b` line must run in cmd.exe; only KNOWN_ISSUES.md:78 says so.
  - RESTORE.txt says nothing about long paths. The 7-Zip advice (pipeline.go:1978) names a tool outside the stock three.
  - **Runbook drift (docs only):**
    - It names `keystore.json` (RESTORE_RUNBOOK.md:66); the code uses `keys.json` (keystore_lock.go:8).
    - "SHA-256 (or BLAKE3)" (:78) is wrong; media get SHA-256 only.
    - The API route at :69 is wrong (the real one is `/api/keys/{ref}/qr.png`, main.go:2574), and a runbook for strangers should not name a route at all.
    - The pipe example has no `-f -`. There is no Windows section and no warning that a PowerShell 5.1 pipe corrupts binary data.
- **(e) Severity:** Medium.
- **(f) Deferred:** yes. The Blu-ray pilot and the LTO drill restored by hand, and a Mac.

## 8. Keys

- **(a)** Partly on main. PR #45 builds most of the rest but is unmerged and unreviewed.
- **(b) Code:**
  - The passphrase goes to gpg on stdin, `--pinentry-mode loopback --passphrase-fd 0` (gpgpin.go:51-54, pipeline.go:1723-1727), never on the command line.
  - Keystores: owner-only (rename_retry.go:38-55); `publishKeystore` (keystore_lock.go:188-271) keeps `.prev`, syncs, renames and reads back; `lockKeystores` (keystore_lock.go:71).
  - Two on different devices: `checkKeystoreSet` (keystore_rules.go:105-162) and `MinKeystores=2` (pipeline.go:28).
  - Placement: `checkKeyPlacement` (key_placement.go:91-136).
- **(c) Tests:**
  - key_placement_test.go: `TestKeyPaths_NoPassphraseInLogsJobsOrErrors`, plus `TestKeyPlacement_*` there and in key_placement_paths_test.go.
  - keystore_lock_more_test.go: `TestKeystoreLock_CrashAtEveryKillPoint`, `_SecondProcessHoldsLock`, `_TwoProcessesTwoCatalogs`, `_KeyInOneKeystoreIsNotIssued`, `_RecoverFromEarlierCopyAlone`.
  - keystore_rules_test.go: `TestKeystores_RefuseDuplicatesAliasesAndOneDevice`.
  - keystore_validation_test.go: `TestKeystoreValidation_*`.
  - secretfiles_test.go: `TestSecretFiles_AreOwnerOnly`.
  - session_auth_test.go: `TestSecret_AppearsInNoLogJobRecordOrBackup`.
  - paperkey_test.go.
- **(d) What is left:**
  - **High:** no offline copy and no typed-back proof before encrypting (pipeline.go:1503-1508, store.go:767-772). `/api/keysheet/verify` gives advice only (main.go:2648-2668).
  - pr/45 sets `ProvenAt` on the first proof (pr/45 keys_ready.go:580), against "several copies are required (Nov 25)".
  - pr/45 moves to one shared key for every build (pr/45 keys_ready.go:11-16), which widens what one key exposes. Nathan has not ruled on it.
  - Secrets in responses: `POST /api/keys` returns the passphrase (main.go:2558-2564). The QR PNG holds it (main.go:2574-2586) with no `Cache-Control: no-store`. pr/45 removes both.
  - A plain tar can be left in staging after a failed build (pipeline.go:1398-1406, 1541). Staging is not owner-only.
  - The Recovery Kit and app backups that carry keystores have no placement check (recoverykit.go:31-60, appbackup.go:180-190).
  - No way to add a replacement keystore after losing one (KNOWN_ISSUES.md:26). Encrypted builds stay blocked: lock-out.
  - Keystores on exFAT get no owner-only protection and no warning (ownerfile_windows.go:22-41).
  - No test checks the secret is absent from process arguments (gpg_pin_test.go:124 checks options only).
  - #43 is open.
- **(e) Severity:** High.
- **(f) Deferred:** #43 needs real USB drives, ideally behind a bridge that hides the serial.

## 9. Catalog

- **(a)** Yes, mostly.
- **(b) Code:**
  - `migrateCatalogToDB`/`moveCatalog` (catalogdb_migrate.go:111, 150), proven by `checkCatalogDB` (:425) and `catalogSectionDigests` (:783). `errTwoCatalogs` (:271).
  - Data-folder lock: `lockDataDir` (dataowner.go:138), with no wait (catalogdb_lock_windows.go:20, catalogdb_lock_unix.go:18).
- **(c) Tests:**
  - catalogdb_migrate_test.go: `TestCatalogMove_RoundTripsEveryField`, `_RefusesFaults`, `_ResumesAfterStop`, `_RefusesWhenCatalogJSONChangesDuringMove`.
  - frozen_fixture_test.go: `TestFrozenFixtures_BytesUnchanged`, `_ChecksumCatchesEachChange` (105 files in testdata/frozen/CHECKSUMS.sha256).
  - store_engine_test.go: `TestCatalogEngine_SearchMatchesAcrossEngines`.
  - owner_e2e_test.go: `TestOwner_TwoInstancesOneDataFolder`, `_KilledOwnerRestarts`.
  - CI runs both engines (ci.yml:74, 170, 335).
- **(d) What is left:**
  - No 3M test (ROADMAP.md:51, 87 call it the S10 proof) and no published size limit, which the beta decision requires.
  - Only two 1M tests run in CI (ci.yml:98). `TestCatalogScale`, `TestCatalogDBEngineScale` and `TestDriveCompareScale1M` never run there.
  - No frozen fixture of today's schema (catalog 9, database 2), and nothing makes the next change add one.
  - catalogdb_lock_other.go:9 takes no lock on targets outside the release set.
  - `lockCatalogMove` removes its own lock file (catalogdb_migrate.go:333).
  - The real-binary upgrade test skips under `-short` (catalog_upgrade_e2e_test.go:144).
- **(e) Severity:** Medium.
- **(f) Deferred:** NAS-scale data for 3M.

## 10. Windows

- **(a)** Partly.
- **(b) Code:**
  - Long paths: `\\?\` is handled in the guard (destauth_windows.go:53-60); kept versions allow up to 32000 (mirror_previous.go:169).
  - 8.3 names: the real path is read from the handle (destauth.go:204, 297).
  - Case and Unicode: `strictPathRules`/`collidingPaths` (classify.go:259-278) for mirror, back up changes and plans.
  - Rename retry: errors 5, 32 and 33 for up to 2 s (rename_retry_windows.go:23-38, rename_retry.go:12).
  - ACLs: `checkDestNamespace`/`classifyDestGrant` (destpolicy_windows.go:378, 160). Network drives and ReFS are refused (:341-371).
- **(c) Tests:**
  - destauth_windows_test.go: `TestDestAuth_ExtendedLengthPrefixRefused`, `_ShortNameSpellingRefused`.
  - collision_test.go: `TestPlan_TwoFilesOnePathIsRefused`, `TestMirror_TwoFilesOnePathNeitherCredited`.
  - rename_retry_windows_test.go: `TestRenameReplacing_*` (injected locks only).
  - destauth_decision_windows_test.go: `TestDestPolicy_GrantsWarnOrRefuse`, `_NetworkAndReFSRefused`, `TestDestChoice_UseAnywayNeedsTypedWord`.
- **(d) What is left:**
  - **High:** package case and reserved-name collisions (Highs item 4).
  - Mark-of-the-Web is not handled anywhere (grep finds no Zone.Identifier). Alternate data streams are not archived and no document says so. The release exe has no Authenticode (RELEASE_CHECKLIST.md:99).
  - Long paths:
    - The only test over 260 characters is excluded on Windows (tar_names_test.go:48-51).
    - `createOwnerOnlyTemp` calls CreateFile directly with no `\\?\` prefix (ownerfile_windows.go:39).
    - Nothing in RESTORE.txt or the docs covers long paths.
  - Locks:
    - `renameNew` has no retry (staged_swap.go:35).
    - Whether 2 s is enough for a real Defender or OneDrive lock is unproven.
    - OneDrive cloud-only placeholders are not detected, so a scan downloads them.
  - Case folding with `strings.ToLower` (classify.go:97) is not NTFS's folding.
- **(e) Severity:** High for package collisions; Medium for the rest.
- **(f) Deferred:** an NTFS USB drive with another PC's ACLs, a OneDrive folder, a busy Defender scan.

## 11. exFAT

- **(a)** Partly.
- **(b) Code:** exFAT and FAT are accepted with permissions, hard links and file IDs marked not checked, and need a choice (destpolicy_windows.go:362-367, destpolicy_linux.go:41-67). Scans hash every file in full, so time resolution cannot hide a change (incremental.go:470).
- **(c) Tests:** destauth_decision_windows_test.go: `TestDestChoice_FATNeedsChoice`. mirror_exfat_windows_test.go: `TestMirrorKeep_OnExFAT`, on a real exFAT virtual disk in CI (ci.yml:282-310).
- **(d) What is left:**
  - Only the mirror-keep test runs on exFAT. Package write, verify, restore, the catalog database and keystores are never run there.
  - The replacing rename is not safe against power loss on exFAT.
  - `setFileMtime` is untested on exFAT and FAT32. FAT32 stores local time.
  - Keystores on exFAT are exposed (see hazard 8).
- **(e) Severity:** Medium.
- **(f) Deferred:** a real exFAT USB drive with a power pull.

## 12. Time

- **(a)** Mostly.
- **(b) Code:**
  - Tar is pax with times cut to whole seconds (tarpkg.go:94-101).
  - The catalog stores UTC nanoseconds, or text outside that range; years 0 to 9999 are accepted (catalogdb_rows.go:40-51).
  - Card Check shows local time (cardcheck.go:663).
- **(c) Tests:**
  - store_engine_review_test.go: `TestCatalogEngine_OutOfRangeTimesAreKept` (1601, 2300) and `TestCatalogEngine_YearsBeyondRFC3339AreRefused`.
  - restore_meta_test.go: `TestRestore_KeepsTimesAndModes` (one date in 2001).
  - catalogdb_migrate_test.go: `TestCatalogMove_KeepsTimesOutsideNanoseconds`.
- **(d) What is left:**
  - A failure to set a restored file's time is ignored without a word (`_ = root.Chtimes`, tarpkg.go:264-266). A pre-1980 date on FAT, for example, is lost silently.
  - Sub-second times are dropped without notice.
  - `t.UnixNano()` in `setFileMtime` overflows outside 1678 to 2262 (deststage_windows.go:116).
  - No restore test before 1970 or 1980, or after 2038. No scan test of a file dated after 9999. Escrow zips can't hold dates before 1980 (not traced).
- **(e) Severity:** Low.
- **(f) Deferred:** a FAT32 or exFAT USB drive written by another OS.

## 13. Local server and Docker

- **(a)** Partly.
- **(b) Code:**
  - Binds 127.0.0.1:7821 by default (main.go:75). A non-loopback bind without OBELISK_AUTH_TOKEN is refused (main.go:159-171).
  - Host checked on loopback (hardening.go:29-54). Origin and Referer checked, `null` counts as foreign (main.go:261, 288-301). X-Requested-By required (main.go:51, 268).
  - Cookie HttpOnly and SameSite=Strict (session_auth.go:346-354). Sign-in link one-time, 60 s (:52). Download tickets one-time, 30 s, bound to a URL and a cookie (:219-240, 382-430). Constant-time token check (:204). Framing denied (:589-595).
- **(c) Tests:**
  - apiguard_test.go: `TestAPIGuard_*`.
  - session_auth_test.go: `TestRoutes_EveryRegisteredRouteNeedsASession`, `TestSession_CookieFlags`, `TestToken_ExchangeGivesAOneTimeLinkAndURLTokenIsRefused`, `TestSignIn_LinkWorksOnceThenIsRefused`.
  - session_review_test.go: `TestDownloadTicket_WorksOnceForOneURLAndOneSession`, `TestServer_NoResponseCanBeFramed`.
  - auth_test.go: `TestIsLocalhostAddr`.
- **(d) What is left:**
  - Root in the container, no cap_drop, no read_only (Dockerfile:23-41). The example mounts are `:ro` (docker-compose.yml:40-41), but the app does not require or detect it.
  - No TLS, with the port on every interface (main.go:208, docker-compose.yml:21).
  - No token strength check, no rate limit (session_auth.go:362), no logout. The Host check is off for non-loopback (hardening.go:38-40).
  - No CSP script rule and no `nosniff`. 138 `innerHTML` uses, and `esc()` does not escape `'` (ui/index.html:521).
  - The startup refusal names the old `MNEMO_AUTH_TOKEN` (main.go:169).
  - The health check only fetches the page (Dockerfile:46-47). Compose pins `:latest` (docker-compose.yml:15), probably a pre-fix image (High 7). The /data comment still says catalog.json (Dockerfile:31).
  - The image is never built or run in CI (release.yml:158-170 only).
- **(e) Severity:** High in Docker or on a LAN; Medium native.
- **(f) Deferred:** a real TrueNAS or Docker run.

## 14. Supply chain and signing

- **(a)** Partly.
- **(b) Code:**
  - Actions are pinned by SHA (ci.yml and release.yml throughout). Permissions are read-only by default (ci.yml:11, release.yml:20).
  - A release needs CI to pass on the tag (release.yml:27-29, 54).
  - `toolchain go1.27.0` (go.mod:9) is checked against the Dockerfile (scripts/ci/go-version.sh:8-10).
  - Windows CI checks par2 by SHA-512 and GnuPG by SHA-256 (ci.yml:171-217, 336-382). go.sum is present.
- **(c) Tests:** CI steps only. No test checks signing.
- **(d) What is left:**
  - **High:** nothing is signed (release.yml:71-112). No SBOM and no digest output for the image (release.yml:159-170).
  - Docker bases are pinned by tag, not digest (Dockerfile:15, 24). Alpine packages are not pinned (Dockerfile:27). Alpine 3.20 is past its end of life (2026-04-01) and carries gnupg 2.4 and par2 0.8.1 onto the restore path (DEPENDENCIES.md, High). [Added in step 9.]
  - Floating versions: apt packages on Linux, `*-latest` runners, Node '24'.
  - No `go mod verify` and no govulncheck. pr/58 reports Go 1.27.0 vulnerability hits (not re-run here).
  - The image ships the placeholder escrow source (the image job never runs `git archive`; escrow.go:75).
  - README Go badge says 1.25 (README.md:12).
- **(e) Severity:** High (a locked doctrine broken).
- **(f) Deferred:** no.

## 15. Wording that promises more than code

**Ruling (Nathan, 2026-12-11, during this audit):** no blanket rules. Wording rules apply only where the words can mislead a user — the UI, CLI output and job messages — never as a repo-wide ban. Docs may quote a phrase to explain the rule. This hazard is judged against that ruling: a phrase in a doc is a problem only when the doc states something false about what the code does (an accuracy problem, not a wording-rule problem).

- **(a)** Partly.
- **(b) Code and tests:**
  - cardcheck_ui_test.go:21-35 bans format, erase, reuse and wipe verdicts on the Card Check screen (a node test; skips without node).
  - readme_claims_test.go: `TestREADME_DeleteGateClaimIsAccurate`.
  - docs_claims_test.go: `TestStatus_SliceCIsMerged`, `TestDockHeader_SaysNothingIsWrittenToTheDrive`.
- **(d) What is left:**
  - README.md:484 ("re-hashes what actually landed on the medium"), README.md:545 ("immediately re-read") and mirror.go:66 ("sees the medium, not cache") overstate the read-back (see hazard 6).
  - **Accuracy, not wording:** the three overstatements above are false statements about behaviour. They need fixing because they are untrue, which the ruling does not exempt.
  - **Rule checks whose scope does not match the ruling (flagged, not changed):**
    - `scripts/prose-lint` with `scripts/banned-phrases.txt` (27 patterns) scans `ui/index.html`, **`README.md` and every file under `docs/handbook/`** (scripts/prose-lint:28-30). Under the ruling, README and the handbook are docs and should not be scanned for banned phrases. It does **not** scan CLI output or job messages, which live in Go strings (main.go flag help and startup lines, job labels and errors), so it misses two of the three places the ruling covers. It is advisory: it exits 1 on findings (scripts/prose-lint:54) and CI ignores that (`continue-on-error: true`, ci.yml:104-106).
    - `TestREADME_DeleteGateClaimIsAccurate` (readme_claims_test.go:12-35) fails if the README's delete-gate section contains "every action", "all actions", "every destructive" or "all destructive". It is scoped to one section and guards an accuracy claim, but it is a phrase ban in a doc, so it is in tension with "docs may quote a phrase". A test that the section lists the actions outside the gate (it already checks "not behind the gate") would guard the same thing without banning words.
    - In scope and consistent with the ruling: `cardcheck_ui_test.go:21-35` (Card Check screen gives no format, erase, reuse or wipe verdict) and `TestDestChoice_NoticeWording` (destauth_decision_windows_test.go:538, UI notice lines start with ✓ or ✗). `integration_test.go:355` forbids gpg steps in a plain package's RESTORE.txt: that checks the instructions are correct, not wording.
    - No Go test bans a phrase across the whole repository.
  - The vision says Orwell's rules are "enforced by the CI prose lint". Under the ruling, enforcement belongs on UI, CLI and job text only; today the lint covers the UI plus docs and blocks nothing.
  - "Safe to format" is guarded on the Card Check screen only. Other UI, CLI and job text is not checked for it.
  - RESTORE_RUNBOOK.md drift (hazard 7). Dockerfile:31 says catalog.json. README badge says 1.25.
  - The words "Unarchived" (ui/index.html:831, 2031) are the noun form, not the banned verb; fine.
  - No test looks at handbook claims.
- **(e) Severity:** High where a claim is about "verified"; Low otherwise.
- **(f) Deferred:** no.

## 16. Agent risks

- **(a)** Partly.
- **(b) Evidence:**
  - CLAUDE.md:36 tells agents to merge. There is no AGENTS.md on main. pr/46 adds AGENTS.md but keeps the merge step at line 36 and only overrides it at 72-73.
  - Merged PRs #2 to #44 have 0 GitHub reviews. Branch protection requires 0 approvals. The written review records stop in September 2026 (docs/development/reviews).
  - All 26 open PRs branch from dd271ca. #45 and #66 conflict (both edit the same ci.yml step and both add `scripts/ci/go-known-failures.test.mjs`). #70 holds #69's commit 279dd0a.
  - Shared files: main.go (#45, #69, #70), ui/index.html (#45, #68), store.go (#45, #67), pipeline.go (#45, #65).
  - No PR diff names Cue or Plumb. But #64's product plan has a "Year in review" report, which the vision assigns to Cue.
  - #64 records two rulings as "confirmed by Nathan on 2026-12-10" (a full catalog on every synced drive, reconcile on reconnect). Nathan must confirm them, and a full catalog on every drive may clash with "once private, always private".
  - pr/69 `recover-catalog` (catalog_recover.go:17-80) applies no folder-permission or source-root check to the new data folder. Medium.
- **(e) Severity:** High.
- **(f) Deferred:** no.

---

## Saved probe work (obelisk-inputs/saved-2026-12-11)

- probe-uncommitted.patch is a diff from base 9c73902 that **takes out** the PR #15 "truthful verified" fixes. It was a tree used to reproduce the review findings, not a fix. **Do not apply it.**
- zz_probe_test.go holds five probes (P1 to P5) that only log and never assert:
  - P1: adopt-folder and mirror records merging.
  - P2: mirror verify at an override mount.
  - P3: a moved drive credited by serial.
  - P4: a read-only catalog failing jobs.
  - P5: a later run overwriting an earlier run's file.
- Main holds every fix they probe, mostly reworked further:
  - burner.go:183, 388 (`burnStagedCheck`).
  - incremental.go:394-427, with `TestBackupChanges_CollisionWithEarlierRun` and `_LabelShiftNeverOverwrites` (collision_test.go).
  - store.go:1984-1997 and store_jobs.go:85-90, with `TestJob_FailsOnlyForItsOwnUnsavedChange`.
  - verify_levels.go:217, with `TestMirrorVerify_OverrideLeavesFolderRecords`.
  - store_copies.go:388-575, with `TestCreditCopyCheck_*` (partition_identity_test.go, review_fixes_test.go).
  - writer.go:728-831, with `TestVerifyCampaign_AdvisoryMirrorIsNotCounted`.
  - dock.go:857-874, with `TestAdoptFolder_SeparateRecordsPerFolder`.
- They are history only.

## lows15 on main

| # | Low | Still true? | Evidence |
|---|---|---|---|
| 1 | Back up changes skips a damaged copy | Yes | incremental.go:418-427; there is no "existing copy differs" outcome |
| 2 | Re-hashes large files | Yes | incremental.go:422 |
| 3 | Same-content edge case | Yes | incremental.go:419-424 |
| 4 | Serial fallback and partitions | Fixed, except when the partition ID is unknown | store_copies.go:398-406, 536-548; partition_identity_test.go |
| 5 | A concurrent job's change fails a job | Yes, by design | store.go:1784-1799; `TestJobs_LostFileWritesFailTheJob` |
| 6 | No rebuild advice | Mostly moot (the earlier build is kept) | pipeline.go:1340-1411; `TestBuildUI_RebuildsWithoutAsking` |
| 7 | Mirror refs carry no folder label | Yes | store.go:198-204 |
| 8 | Burned disc recorded at "optical disc NAME" | Partly (fixed when a verify mount is set) | burner.go:255-265; `TestCopyID_FlatBurnIsIdentified` |
| 9 | Stage verify misses the first tar member | Yes | pipeline.go:1152-1154; build_verify_test.go:64-65 |
| 10 | First backup into a non-empty folder | Yes; collisions may never reach the UI (no "collision" string in ui/index.html; not in the log line, incremental.go:509) | incremental.go:394-427 |
| 11 | Mirror override with only folder records | Yes, and the message misleads | verify_levels.go:217, 230-231 |
| 12 | Older folder-adopt records | Yes | dock.go:815, 865 |

No open PR from #45 to #70 fixes any of these.

## Second review (step 9)

**Raised by: independent Claude subagent (step 9)**, a fresh general-purpose agent that had not seen the audit work, given the instruction "Check this report against the repository. List anything wrong, missing or overstated, with file:line. Do not change files." Each point below is the reviewer's, followed by the lead auditor's response. The lead auditor re-read the cited code for every point marked agreed.

1. **Raised:** High 7 said `:ro` mounts were only in comments; hazard 13 said `:ro` was not enforced.
   **Response:** Agreed and fixed. `docker-compose.yml:40-41` holds two live `:ro` mounts; the app does not require or detect them. High 7 still stands on root, plain HTTP and the unchecked token strength.
2. **Raised:** Compose `:latest` is probably a stale pre-fix image.
   **Response:** Agreed and added to High 7, marked as inferred. `release.yml:155-156` and `git show 3282c9c:.github/workflows/release.yml:92` checked; GHCR tags not checked.
3. **Raised:** The escrow fetch downloads Obelisk's binaries and SHA-256SUMS with no pin (`escrow.go:496-498`), and `escrow_manifest.json` has five blank `sha256` values (toolchain and reader sources).
   **Response:** Agreed. Re-read both (5 blanks counted). This is a supply-chain hazard on the media itself: added to hazard 14 below as a **Medium**, since releases are unsigned and nothing ties the escrowed reader to its publisher.
4. **Raised:** On main an adopted package can be rebuilt and encrypted: `chunkCanBuild` (`pipeline.go:1230`) allows FAILED with no `Adopted` check; PR #45 adds the guard.
   **Response:** Agreed. Re-read main `pipeline.go:1230` and `pr/45:pipeline.go:1231,1257`. Added to hazard 8 as **Medium**: the Nov 25 ruling says an adopted backup cannot be encrypted.
5. **Raised:** "PR #45 removes both routes" understates: #45 adds `POST /api/keys/{ref}/reveal`, which returns the passphrase, and `prove` accepts any pasted text.
   **Response:** Agreed and fixed in the summary. Re-read `pr/45:main.go:2589-2596` and `:2618-2625`. The proof weakness is added to QUESTIONS.md A1.
6. **Raised:** The prose-lint citation `exit 0, scripts/prose-lint:57` is wrong.
   **Response:** Agreed; already fixed when Nathan's wording ruling was applied (it exits 1 at line 54; CI ignores it).
7. **Raised:** Off-by-one citations for the Dockerfile, compose file and runbook.
   **Response:** Agreed and fixed (Dockerfile:15, 24, 27, 46-47; docker-compose.yml:15; RESTORE_RUNBOOK.md:27).
8. **Raised:** "The activity log can drop a line silently" overstates.
   **Response:** Agreed and narrowed: the entry is queued for the next save (`store.go:2140-2150`).
9. **Raised:** No Alpine end-of-life finding; 7-Zip is Medium here and Low in DEPENDENCIES.
   **Response:** Alpine: agreed and added to hazard 14. 7-Zip: disagreed. The two rate different things. DEPENDENCIES rates 7-Zip as a dependency (tested, correct, Low). HAZARDS rates the hazard that a Windows hand restore of non-Latin names needs a tool outside the stock three (Medium, until Nathan rules on QUESTIONS.md D1).
10. **Raised:** Package fidelity: empty folders are never archived (`tarpkg.go:74-102`), and a source symlink makes every package holding it fail to build (scan keeps non-directories, `pipeline.go:725-733`; `addTarFile` refuses non-regular files, `tarpkg.go:80`).
   **Response:** Agreed, inferred from code; no test. Re-read both. Added to hazard 10 as **Medium** (a build that always fails on a symlink blocks the archive; lost empty folders are Low).
11. **Raised:** The default burn command writes ISO 9660 with Rock Ridge (`optical.go:29`), but RESTORE_RUNBOOK.md:94 says UDF.
   **Response:** Agreed as an open question, not a finding: needs the Blu-ray pilot. Added to DEFERRED.md section B.
12. **Raised:** PR #45 adds key fields with no schema bump (`currentSchemaVersion` stays 9), so an older binary could drop key proofs.
   **Response:** Agreed, inferred. Added to PRS.md under #45 and to QUESTIONS.md.
13. **Raised:** "Untracked files are appearing in docs/audit/" is about the audit, not Obelisk.
   **Response:** Agreed and removed.

### Hazards added in step 9

- **Hazard 14, Medium:** unpinned escrow downloads. Obelisk's release binaries and SHA-256SUMS are fetched with an empty expected hash (`escrow.go:496-498`); `escrow_manifest.json` holds five blank `sha256` values for the toolchain and reader sources. With unsigned releases, escrowed media can carry a reader nobody can tie to its publisher.
- **Hazard 8, Medium:** on main, an adopted package can be rebuilt and encrypted (`pipeline.go:1230`, BuildChunk, RewriteCopy), against the Nov 25 ruling. PR #45 adds the guard (`pr/45:pipeline.go:1257`, adopted_guard.go).
- **Hazard 10, Medium (inferred, no test):** a symlink in a source makes every package holding it fail to build (`pipeline.go:725-733` keeps it, `tarpkg.go:80` refuses it). Empty folders are not archived (Low).
- **Hazard 14, High (from DEPENDENCIES.md):** Alpine 3.20 is past end of life and carries gnupg 2.4 and par2 0.8.1 onto the restore path.

### Added from DATABASE.md (after step 9)

- **Hazard 8 and privacy, Medium:** the catalog is not encrypted and not owner-only on Unix (`store.go:1498`, `:1899`, `catalogdb_backup.go:76`), and it holds every file name that private media hide (`catalogdb_rows.go:337-344`), as do its backups and exports. Media sidecars carry drive notes and the drive-key note in plain text (`mirror.go:656`). Decisions in QUESTIONS.md K1, K2 and K6.
- **Hazard 3, Low (inferred, no test):** `resolveDataDir` looks only for `catalog.json` (`main.go:336`). A `~/.obelisk` holding only `catalog.db`, next to an old `~/.mnemo/catalog.json`, opens the old folder on the next start. `targetHoldsCatalog` (`migrate.go:52-55`) already checks both names.
- **Hazard 2, Low:** the database engine's pre-upgrade copy is made with `VACUUM INTO` (`catalogdb_backup.go:86`), which is a consistent copy but not the exact bytes D58 asks for.

