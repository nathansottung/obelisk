# Obelisk product plan

> **About this document**
> - **Written:** 2026-12-09 to 2026-12-10, on main at `dd271ca`.
> - **From:** [PR #64](https://github.com/nathansottung/obelisk/pull/64). That PR stays open on purpose.
> - **State today (checked 2026-12-21, main at `21338fd`):** a plan; the rulings in it are the owner's, the work is not built.
> - **Overruled or dropped:** removing source files to free array space (Obelisk never deletes or modifies source files; see the offload ruling below); the year-in-review report (it belongs to another project); a beta that proves 3 million files (the beta publishes its measured limit). Encryption now comes last (D120), so the encryption section is M5 work.

Scope against main `dd271ca` and the open review and scope branches. It records decisions for review and does not change the [decision ledger](../DECISIONS.md).

## Release promise

Write verified archive copies to HDD, SSD and supported tape drives. Show where each verified copy lives, what rule it satisfies and what it takes to restore. Keep sources read-only and preserve independent, hand-restorable packages.

## Coverage of the handwritten plan

| Request | Starting point | Proposed scope and proof |
| --- | --- | --- |
| Search on metadata and rapid search across files and backups | Search already supports capture dates. Obelisk reads some media metadata. | First index existing capture time, file kind, extension, size and modification time. Return current and historical matches with verified copy locations and availability. Add camera and XMP or EXIF filters only after measuring coverage and indexing cost. Keep unknown metadata distinct from empty values. |
| Settings and ease of use | Settings and profiles exist. Several workflows span different screens. | Group settings by Sources, Protection, Devices, Keys, Restore and Advanced. Add search, effective-value explanations, and change previews. Keep configuration compatibility. Test new-user setup, existing settings migration and recovery from invalid settings. |
| WizTree-style storage view | Tree and treemap exist with lazy paging. | Expand the existing map with type, protection, copy count, location and last-seen filters. Measure cold scan separately from cached navigation at target scale. See [space map](space-map.md). |
| FreeFileSync-style drive workflows | Compare and mirror exist. | Preview one-way differences and offer verified copy-missing. Show conflicts and retain earlier versions. Test nested sources, offline drives, case differences and interrupted copies. See [drive intelligence](drive-intelligence.md). |
| Canister-style tape UX and HDD/SSD output | Folder writer, tape/LTFS workflows, ring copy and spanned packages exist. | Qualify each device class with the release criteria below. Add a tape operator view for expected volume, barcode, write progress and resume. |
| Backup asset management and barcodes | Registered volumes, Code128 label printing and catalog copy locations exist. | Add barcode-driven locate, mount, verify and restore flows. A label is a lookup key. Verify media identity independently before granting copy credit. Test reprints, duplicates and a swapped drive. |
| Hashing, orchestration, validation and hashes on the device | Packages carry SHA-256 and restore material. Jobs coordinate build and write. | Keep three separate results for source hash validation, package verification and medium read-back. Offer format validation separately with format-specific evidence. Tie each result to the exact source snapshot and copy. |
| Encryption and decryption | Encrypted and private packages completed a stock-tool restore in the review. | Keep a verified offline recovery path and prove hand restore across supported targets. Assess key readiness and privacy in [PR #45](https://github.com/nathansottung/obelisk/pull/45) and the [keys review](../review/R03-keys.md). |
| YubiKeys | Hardware-key design is scoped. | After beta, pilot multiple OpenPGP recipients and an independently tested offline recovery key. Test device loss and restore without the original hardware. See [keys roadmap](keys-roadmap.md). |
| Deduplication | File hashes and portable packages exist. | Start with duplicate reports and avoiding redundant work where policy allows. Preserve independently restorable copies. Storage-level deduplication needs a separate design before introducing cross-package dependencies. |
| Digital legacy | Recovery Kits and escrow provide building blocks. | Add a succession drill with an inventory, locations, instructions and separately held credentials. Have a second person locate and restore a sample without Obelisk. See [resilience](resilience.md). |
| Enforce 3-2-1 and custom rules | Protection profiles already evaluate copy counts, media kinds and offsite coverage. | Show partial, stale and unknown proof separately. Identity rules count distinct physical devices. Initially enforce rules by withholding coverage credit and proposing remedies. Preserve explicit control over write and overwrite actions. |
| Flag rules by file type | Existing profiles and file kind classification provide a foundation. | Add file-kind overrides with an explanation of the effective rule for a file. Define precedence among file, folder, file kind and archive defaults before implementation. Test conflicting rules and older catalogs. |
| Per-drive free-space rules | Space advice and a free-space buffer exist. A review found an oversized parity-only plan. | Set reserved bytes or percentage per volume and estimate peak scratch for restore. Show the smallest acceptable target and recheck before writing. Test full, unknown and changing capacity. See [restore and keystore](restore-keystore.md) and [restore review](../review/R01-restore.md). |
| All backups rebuild the whole array | Package manifests, version locators and recovery kits provide local evidence. A refreshed array-wide map is scoped. | Put a portable inventory on each eligible writable drive. Any one inventory can reconstruct the catalog view. Recover file bytes from the available media set where verified copies cover them. To make any one disk recover the entire payload, budget a full replica on each such disk. Test recovery from a partial set and list exact gaps. |
| Old drives resync full array details and a full database sync each time | Drive inventories and catalog backup exist. | Compare inventory generations on reconnect and scan old drives read-only. Publish a new full portable snapshot only to an approved writable destination. Use a consistent export and disclose its date, including on write-once media. Avoid copying live SQLite files or keys to backup media. Test interrupted publication and stale drives. |
| File versioning | Version locators and selected-version restore exist. | Show current and prior versions with copy availability, hash and date. Generate an as-of restore plan for a tree and explain missing versions before writing. Prove output for changed, renamed and deleted files. |
| Journaled file formats | The catalog uses SQLite WAL. Packages use uncompressed tar and optional GnuPG with PAR2. | Treat database journaling, crash-safe publication and media filesystem choice as distinct requirements. Qualify each supported filesystem and LTFS through crash and reconnect drills. Preserve tar interoperability. |

## Confirmed — full catalog on each synced drive

The owner confirmed on 2026-12-10 that each eligible drive carries the complete archive catalog as of that drive's last successful sync. The full catalog includes the files, versions, packages, hashes and copy locations known at that time, including records for other drives. File contents remain on their recorded media. A recovered catalog must show its snapshot date and which media are needed to restore the selected files.

Publish a consistent, versioned snapshot with its generation, timestamp and checksum. Read it back before marking the sync successful. Retain the previous valid snapshot until the new one is complete. Use a portable export or a consistent SQLite backup, with format, encryption, and access details to be designed. Keep credentials and raw keys outside the shipped catalog.

Acceptance: sync drive A, change the catalog, then sync drive B. Import each snapshot on a clean system and compare the complete recovered inventory against its expected generation, including copies on absent drives. Interrupt sync between publication steps and confirm the last valid snapshot still imports. Reconnect drive A and confirm an approved sync brings it forward without treating the older snapshot as live catalog state.

## Confirmed — reconcile changes when a drive reconnects

Use the drive's last successful full snapshot as the baseline. Compare it with the current live catalog and a fresh read-only inventory of the reconnected drive. Match the archive and drive identities before planning changes. The live catalog remains authoritative for archive-wide records. A drive's inventory contributes evidence about the copies it actually holds.

- Apply non-conflicting catalog changes and transfer only payload changes that the user-approved one-way policy requires. The resulting snapshot is still a full catalog.
- If both sides changed to identical content, record the match once. If both changed differently, preserve both versions and show the conflict for resolution. Unexpected drive-only files or changes can be reviewed for adoption. Keep deletion and overwrite subject to the existing confirmation rules.
- Mark missing and changed copies accurately. Renew verification credit only after the required media check.
- Show what will change before writing. Recheck the catalog generation and drive identity before applying the plan. Publish and read back the new snapshot after resolving or explicitly deferring conflicts and recording the completed changes. An interruption leaves the last valid baseline recoverable. Retrying must converge without duplicating versions, copies or conflict records.

Acceptance: disconnect a drive, change the archive and the drive independently, then reconnect. Cover archive-only additions, drive-only files, identical edits, divergent edits, renames, missing copies, and a second sync with no changes. Verify that an interrupted sync resumes without losing previous versions or granting unearned copy credit.

## Confirmed — find, retrieve and offload files across drives

**Search and file history.** Keep a searchable logical file record with original and previous paths, version timestamps, hashes, and separate physical copy records. Show current versions by default and let users include older versions, renamed files and offline-only files. For each match, show the exact version and where it can be retrieved, with online, offline, missing and last-verified state. Identical hashes can identify duplicate bytes without merging distinct logical files. Test search with the original volume disconnected and across rename, replacement and path reuse.

**Multi-file retrieval.** Select files and versions across search results and create one persistent restore plan. Pick available verified copies where possible and group remaining requests by drive or tape barcode. Use plain files or package members as available. Show needed media, keys, peak workspace and name conflicts before writing. Resume as the requested media arrive in any order, verify the mounted identity and each restored file hash, and record waiting, failed and completed items separately. Test mixed direct and packaged copies, wrong media, no usable copy, duplicate filenames, one disconnected volume, and restart mid-job.

**Offload (after the beta; ruled 2026-12-19).** Obelisk never deletes or modifies source files, so this plan’s earlier “Free up array space” workflow, which removed sources, is overruled. For a folder the user chooses, Obelisk re-checks and shows which files are backed up, how many verified copies each has, where they are, and as of when, and it lists every file that is not. **Open folder** (Explorer, Finder or the Linux file manager) unlocks only when every file there has two verified copies on separate media. It never says “safe to delete”. The user deletes by hand. On the next scan Obelisk asks whether missing files were removed on purpose; if so it marks them “offline only” and keeps them searchable.

**Inventory and sync across drives.** Reuse the compare and adoption paths. Start by inventorying each drive read-only, retain provenance and last-seen timestamps, and report unreadable or only partially scanned areas. Preview matches, changed versions, missing files, duplicates and conflicts. Let the user adopt verified existing copies or choose a direction for copying missing files. Leave divergent copies available for review. Treat a disconnected drive as offline and distinguish it from an observed missing file. Test multiple drives with overlapping names, multiple mount paths, conflicting versions and interruptions.

### Recommended additions and delivery order

- Add saved searches and a “Where is my file?” view with shelf location, media barcode, copy health and last proof. Make stale or inaccessible copies easy to spot.
- Add a clean-machine recovery drill with an encrypted full-catalog snapshot and independently held credentials. Show the gaps when only part of the media set is available.
- Add an audit trail for why a copy was adopted, moved, superseded or removed. Support a preview and export of the offload check so bulk operations are reviewable.
- Implement in separate loops: offline search and version history, multi-file retrieval, read-only inventory and adoption, then the offload check above.

## Confirmed — encryption, YubiKey support and post-quantum protection

**Protect archive contents and private metadata.** Define the coverage for payloads, manifests, removable full-catalog snapshots, staging, exports and recovery bundles. Encrypt private names, paths and copy locations before publication. Keep raw keys out of the catalog, logs, media and escrow artifacts. Document the small set of public fields needed to identify a medium and start recovery.

**Support YubiKeys with offline recovery.** Qualify named YubiKey models, firmware and interfaces for key enrollment and recovery. Support a spare and a separately held offline recovery path. Test loss of the primary key, enrollment replacement, PIN lockout and recovery on a clean machine. A classical-only token credential may unlock access to a post-quantum workflow. Its presence alone does not protect a recipient envelope against a quantum adversary.

**Design a dated, versioned cryptographic profile.** Evaluate a reviewed format and implementation using authenticated symmetric encryption with a 256-bit key and a standardized post-quantum key encapsulation mechanism such as ML-KEM (FIPS 203), with a reviewed hybrid construction where appropriate. Confirm platform and recovery-tool support before selecting the format. Each recipient and emergency recovery path must meet the claimed profile. A classical-only alternative that directly unwraps the same payload key defeats the post-quantum confidentiality claim. Track payload confidentiality, key establishment and signed inventory authenticity separately. Use standardized post-quantum signatures if the signed format claims post-quantum authenticity.

**Keep archives restorable.** Retain readers for existing packages and publish the exact format version and algorithms alongside offline recovery instructions. Test both standard-tool interoperability and recovery without the original Obelisk install before changing the default. A new package or independently verified migration is needed to upgrade old media. Preserve the earlier copy until the replacement restores. Demonstrate offline, byte-for-byte recovery with the primary token available, with only the spare, and with only the offline recovery method. Test modified ciphertext, wrong credentials, unsupported format versions, and an interrupted encryption or migration.

**Passkeys and password managers.** Use WebAuthn for app sign-in, with both platform and password-manager passkeys and compatible external security keys. Define the supported origins and enrollment, revocation, spare credential and account recovery flows. Preserve an offline restore path after loss of the original account, browser or vault. Separately support exporting a versioned archive recovery record for a password manager, with explicit handling of what is secret and a restore drill from the saved record. Keep recovery secrets out of ordinary exports and logs. A passkey is an app authentication credential. Archive decryption and post-quantum format guarantees must hold independently.

Delivery recommendation: deliver and prove the YubiKey recovery flow against the existing format while evaluating a separate post-quantum profile. Avoid claiming post-quantum security for existing media or untested hardware and tools. Release the new profile only after an independent review and a complete offline recovery drill. See [keys roadmap](keys-roadmap.md).

## First delivery slice — write and verify across tape, HDD and SSD

Reuse `ringCopyTo` in `writer.go` and the span writer in `span.go`. Stage on a source-safe fast disk, then keep a bounded RAM ring ahead of the tape writer. Measure goodput, ring occupancy, low-water events, read and write stalls, and peak memory. Use the actual drive model, interface, filesystem and package size to choose a sustained-throughput threshold. Report build, write and verification speeds separately. A RAM buffer can smooth short stalls. Sustained speed still depends on the slower side.

Require two proofs for the release label **Verified against source**:

1. Bind the package to the scanned source file set and compare every staged tar member's SHA-256 against its source record. If an encrypted package is used, validate that ciphertext decrypts to that tar. Flag a source that changes after the scan and require a fresh scan for current coverage. Existing optional build verification modes in `pipeline.go:1446–1557` need clear labels.
2. Flush and independently read back the destination, compare payload and required recovery artifacts, and bind the result to the physical copy. For spans, require every correctly identified segment and the recombined payload hash before awarding whole-set credit. An unverifiable medium stays pending and gets no verified-copy credit. See `outfolder.go:260`, `writer.go:596` and `span.go:265`.

| Acceptance gate | Evidence |
| --- | --- |
| HDD and SSD | Run a large write and independent read-back on named physical drives. Record filesystem, capacity, SHA-256, throughput, errors and restored-file comparison. Cover disconnect, full destination and altered source. |
| Tape sustained throughput | Use an actual supported LTO drive and a package substantially larger than the ring. Calibrate transfer against the measured drive baseline. Capture ring stats, verify underruns and confirm no unbounded memory growth. Repeat with induced reader stalls and a multi-tape package. |
| Tape protection credit | Swap a barcode or medium, omit a segment or damage a recovery artifact. Whole-set verification refuses credit. Rejoin a valid complete set and hand-restore using verified parity and the offline key. |
| Restore and sizing | Predict peak space for normal, repaired and spanned restores. Exercise a smaller destination with split placement or an explicit space refusal. Confirm all restored source hashes match and an aborted run leaves existing files intact. |

Physical HDD, SSD and tape qualification requires a supported host and devices. See [shakedown](shakedown.md).

## Implementation order and decisions

1. **Beta recovery baseline.** Resolve the open catalog durability and test-gate findings, finish key readiness (now M5; D120), implement restore and parity capacity preflight, then execute the physical-media release gates above. See [catalog review](../review/R04-catalog.md), [build review](../review/R07-build.md) and [beta finish](beta-finish.md).
2. **Operator workflow.** Add barcode-guided media verification, per-volume reserves, a clearer settings layout and reports that explain file protection. Decide whether warnings alone or a user-selected policy can block a job once Obelisk knows coverage will fall short.
3. **Browse and recovery discovery.** Expand metadata search, version restore and the coverage map. Specify the first supported metadata fields and validate queries on both catalog engines. Measure 3 million file scale before promising interactive performance.
4. **Portability and succession.** Validate the portable inventory, old-drive refresh and partial-array recovery. Implement the confirmed full-catalog snapshot on each eligible synced drive. Keep key custody separate.
5. **Post-beta.** Pilot hardware keys and digital legacy. Decide whether the selected tape scope is LTFS first or includes raw tape formats and autoloaders. An LTFS-first beta uses code that already exists and makes the first physical media proof smaller.
