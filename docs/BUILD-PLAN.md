# Build plan

What is left to build, in order. It follows the milestone order in D120, changed by D124 ([DECISIONS.md](DECISIONS.md)) and the items in [ROADMAP.md](ROADMAP.md). It does not replace either. Where a row has no ruling, it says "no ruling yet" and does not guess.

- Scope documents (what each feature does, before it is built): [scope/README.md](scope/README.md).
- Reviews of the code, with what is still open: [review/README.md](review/README.md).
- What is done: [STATUS.md](STATUS.md). What users can meet today: [KNOWN_ISSUES.md](KNOWN_ISSUES.md).
- Never in any milestone: removing source files (D35, D121), and merging by an agent.

Which milestone ships as the beta is not decided (D120). A public announcement waits for a real restore drill (D32).

## How to read a row

`Item` is one line. `Ref` is its issue or pull request, if any. `Rulings` are rows of [DECISIONS.md](DECISIONS.md) the item rests on. The order inside a milestone is the order to build in.

## M1 Catalog

Survives crashes, restores on a clean machine, never overstates a copy.

| # | Item | Ref | Rulings |
|---|---|---|---|
| 1.1 | One outcome for every check; a failed check is not hidden by an old VERIFIED; an unreadable drive is not called damaged (in the v0.9.2 release) | [#109](https://github.com/nathansottung/obelisk/pull/109) | D02, D100 |
| 1.2 | A package whose data file is gone keeps its old VERIFIED: record "data file missing" against the copy instead of recording nothing | none yet | D02, D100 |
| 1.3 | Whole-set check for a spanned set, so older spanned sets can regain credit | [#38](https://github.com/nathansottung/obelisk/issues/38) | D93, D95 |
| 1.4 | Read-back after a write that skips the operating system's cache, and README claims that match the code (the read-back is in the v0.9.2 release, where the system allows it: Windows reads past the cache; macOS and Linux may still be answered from it. The README wording is on main, after the tag) | [#116](https://github.com/nathansottung/obelisk/pull/116), [#127](https://github.com/nathansottung/obelisk/pull/127) | D02, D100 |
| 1.5 | Catalog findings still open: commit boundary, retention, fixtures, the kill-test matrix ([R04-catalog.md](review/R04-catalog.md)) | none yet | D102, D111, D61 |
| 1.6 | Resumable first scan | none yet | D09 |
| 1.7 | Proof at scale (S10): publish the size actually tested; 3 million files and 115 TB is for v1.0 | none yet | D06, D07 |

**Exit test (ROADMAP "Truthful verified", "Catalog in SQLite", "Resumable first scan"):**
- Every status that says "verified" names the check behind it and when it ran. A failed flush, a failed read-back or a missing record leaves the item unverified, shown by tests.
- An existing data folder upgrades on open with every record proven equal; the whole suite passes on both engines; app backup and restore carry the database.
- A scan killed at a random point and restarted gives the same catalog as an uninterrupted one, without re-hashing finished files.
- A test archive at the published size is cataloged, packaged and verified with memory and time recorded.

## M2 Core loop, unencrypted

Inventory, archive (tar and par2), hash check, find, full restore. Every screen reads the same copy record.

| # | Item | Ref | Rulings |
|---|---|---|---|
| 2.1 | Security and warnings round, below | see its own section | see its own section |
| 2.2 | Second UI wave: every screen reads the one copy record; wording pass over what a damaged or unchecked copy shows | none yet | D120, D53, D54, D55 |
| 2.3 | Restore space estimate: see before a restore starts whether it fits (the repair check is built) | [#102](https://github.com/nathansottung/obelisk/pull/102), [beta-finish.md](scope/beta-finish.md) | D119; no ruling yet for the screen |
| 2.4 | Pick a tested destination (exFAT) and see which checks the file system cannot support | [beta-finish.md](scope/beta-finish.md) | D01, D42, D96, D97 |
| 2.5 | Count planned packages apart from usable copies | [beta-finish.md](scope/beta-finish.md) | D18, D20 |
| 2.6 | Restore to a smaller array | [restore-keystore.md](scope/restore-keystore.md) | no ruling yet |
| 2.7 | `obelisk version`: version, commit and date in the CLI, UI and package metadata | none yet | D11 |

**Exit test (ROADMAP "Portability", "Truthful verified", "Guard the remaining writers"):**
- A package restores byte for byte by hand, with only `par2`, `gpg` and `tar`, by someone who has not seen the code, following [RESTORE_RUNBOOK.md](RESTORE_RUNBOOK.md) alone. Unicode names pass on Windows, Linux and macOS with no known-failure exceptions.
- Keep: no writer uses the spelling-only source check (done in [#12](https://github.com/nathansottung/obelisk/pull/12); its test stays). Each has a test that writes through a link, short name or other spelling of a source and is refused.
- A restore that does not fit says so before it starts.

## Security and warnings round

Slotted before M3, so the dogfood runs on a build that has been through it. Placement in M2 is a proposal for the owner to confirm. Some security findings are held by the owner until fixed and are not described here.

| # | Item | Ref | Rulings |
|---|---|---|---|
| S.0 | A file edited and scanned again must not keep COMPLETE from the copy of its older content (done: credit goes by content) | [#128](https://github.com/nathansottung/obelisk/pull/128) | D02, D100 |
| S.1 | Re-check the findings of the security and safety reviews against main ([R05-security.md](review/R05-security.md), [R02-safety.md](review/R02-safety.md)); add a second-account CI job for the owner re-entry file | [#58](https://github.com/nathansottung/obelisk/pull/58), [#59](https://github.com/nathansottung/obelisk/pull/59) | D71, D96, D98, D106 |
| S.2 | Windows: two names that differ only by case, or a name Windows cannot create, must be refused when a package is built and when it is restored, not stop a restore part way | none yet | D03, D40 |
| S.3 | Read-back that skips the operating system's cache (same work as 1.4; done there) | [#116](https://github.com/nathansottung/obelisk/pull/116) | D02 |
| S.4 | One finding held by the owner until it is fixed | none yet | no ruling yet |
| S.5 | Docker hardening: pinned base images, a supported Alpine and a readiness check are in the v0.9.2 release; running as a non-root user is still open and needs a ruling | [#117](https://github.com/nathansottung/obelisk/pull/117) | D13 |
| S.6 | Signed release files; a signature check for the zips and the image | [R07-build.md](review/R07-build.md) | D67; build attestations for the zips, the source archive and the image; a GPG signature on `SHA-256SUMS.txt` waits for a release key |
| S.7 | Warnings rewrite: every warning says what happened, what it means and one step that works, and never claims more than was checked | none yet | D53, D54 |
| S.8 | Remove local user folder names from old files in `docs/development` | none yet | no ruling yet |

**Exit test:** each code item has a test that failed first; S.8 is checked by a search that finds no local folder names; the re-check lists every finding as fixed, open with a reason, or changed; a release is published with signatures and the notes say how to check them.

## M3 Dogfood on several machines

One drive written on one machine, read and restored on the others, including a Mac and Docker.

| # | Item | Ref | Rulings |
|---|---|---|---|
| 3.1 | Finish the laptop steps: hand restore from the drive, adopt on the desktop, par2 steps S3 to S6, then the Mac and the NAS in Docker | [DOGFOOD.md](DOGFOOD.md) | D32, D70 |
| 3.2 | Replace the copy on the flash drive that the damage test left damaged (it is not a proven copy) | none yet | D119 |
| 3.3 | A drive that carries the full catalog and reconciles on reconnect | [product-plan.md](scope/product-plan.md) | D123 (replaces D21) |
| 3.4 | macOS destination guard and a full test run on macOS; a Mac as the writing machine | none yet | D12 |
| 3.5 | Docker: a versioned image, tested; read-only source mounts shown to stay unchanged; a restore into a mounted folder | none yet | D13 |

**Exit test (DOGFOOD.md pass/fail table; ROADMAP "Mac milestone", "Docker"):** every cell of the table is filled for every device that applies, with the source and date; the full suite passes on macOS in CI and backup, verify and restore work on a real Mac; a release publishes a versioned image, CI tests it, and `:ro` sources are shown unchanged.

## Release candidate (D124)

Hard drives, flash drives and discs, unencrypted, on Windows. The full plan is in [handoff/RC1.md](handoff/RC1.md).

| # | Item | Ref | Rulings |
|---|---|---|---|
| R.1 | Blockers B1 to B5, then the must-fix items M1 to M19 | [handoff/RC1.md](handoff/RC1.md) sections 5 and 6 | D124, D125 |
| R.2 | Discs: BD-R written, verified and restored on Windows (was 4.1) | [handoff/RC1.md](handoff/RC1.md) section 10 | D32, D95, D124 |
| R.3 | Real-media checks on hard drives, flash drives and discs: USB pull, sleep, drive identity, media near full (was part of 4.6) | [handoff/RC1.md](handoff/RC1.md) section 10, [AUDIT-2026-12-deferred-checks.md](review/AUDIT-2026-12-deferred-checks.md) | D95, D124 |

**Exit test:** the "Ready to tag when" list in [handoff/RC1.md](handoff/RC1.md) section 10.

## M4 Tape

The user sets the RAM buffer size; writing pauses to refill at each wrap if LTFS allows it, otherwise at a low-buffer mark; stops and speed are measured.

Discs, and the real-media checks on drives, moved to the release candidate (D124).

| # | Item | Ref | Rulings |
|---|---|---|---|
| 4.1 | Moved to R.2 (D124) | [shakedown.md](scope/shakedown.md) | D32, D95 |
| 4.2 | Whole-set check for spans qualifies tape (1.3 first) | [#38](https://github.com/nathansottung/obelisk/issues/38) | D95 |
| 4.3 | Capacity check before writing spanned media | [#65](https://github.com/nathansottung/obelisk/pull/65) (open) | no ruling yet |
| 4.4 | LTO: buffer size setting, refill at wrap, stops and speed measured | none yet | D120 |
| 4.5 | LTO restore drill on a different machine | [shakedown.md](scope/shakedown.md) | D32 |
| 4.6 | Real-media checks listed in [AUDIT-2026-12-deferred-checks.md](review/AUDIT-2026-12-deferred-checks.md) that R.3 does not cover: tape media, and the fake-capacity stick | none yet | D95 |

**Exit test (ROADMAP "Proof" steps 2 and 3):** each step is written up with what was restored and checked; the whole-set check passes on a spanned set; the tape run records stops and speed.

## M5 Encryption

Last. The first key backup, then the key test, then the put-away keystore drive.

| # | Item | Ref | Rulings |
|---|---|---|---|
| 5.1 | Make, copy and prove a key before anything is encrypted with it; a Keys page button that creates the first keystores | [#45](https://github.com/nathansottung/obelisk/pull/45) (open) | D77, D80, D81, D113, D120 |
| 5.2 | Key test, once per key: a small encrypted package and a 6-digit code, opened by hand with the user's own key | none yet (after [#45](https://github.com/nathansottung/obelisk/pull/45)) | D122 |
| 5.3 | Password-manager copy as part of backing up the first key | [keys-roadmap.md](scope/keys-roadmap.md) | D34 |
| 5.4 | Recognise a put-away keystore drive by a stable disk ID | [#43](https://github.com/nathansottung/obelisk/issues/43) | D78, D114 |
| 5.5 | Key findings of [R03-keys.md](review/R03-keys.md): two Highs open | none yet | D77 |
| 5.6 | Encrypted copies count once checked | none yet | D18 |

**Exit test (ROADMAP "Encrypted copies count"; D122):** no encrypted build runs until the key test matches; a package encrypted to the key is restored by hand from the user's backup of the key; an encrypted copy drops out of the count when its check fails; a keystore drive put away and plugged in under another letter is recognised.

## Not placed in a milestone

Listed in [ROADMAP.md](ROADMAP.md) and the scope documents; none is scheduled.

- Rule files in source folders that line up protection jobs: after M3 by the owner's ruling of 2026-12-21 ([rule-files.md](scope/rule-files.md), [#99](https://github.com/nathansottung/obelisk/pull/99)).
- Offload, after the beta: show which files have two verified copies on separate media; never remove files ([product-plan.md](scope/product-plan.md); D121, D35).
- After the beta: hardware keys, a command-line link to a password manager, a recovery key on paper ([keys-roadmap.md](scope/keys-roadmap.md); D34).
- Adopt any backup (D17), reference sets (D25), media health (D27).
- Rolling re-checks on a schedule (D10); 3-2-1 check, duplicate report, format watch, favorites, dashboards and exports (D15, D26 to D31); copy missing and fill gaps (D19, D20); orphans sorted, drives found and what is missing (D22, D23); change and loss alerts (D24); fast NTFS scan (D16); TrueNAS app (D14); space map and resilience ([space-map.md](scope/space-map.md), [resilience.md](scope/resilience.md)).
- Parked (D36): cloud destinations, tape library support, succession tools.
