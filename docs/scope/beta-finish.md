Status: COMPLETE

# Scope: beta-finish

Baseline: `dd271ca` (main). Decision ledger: `009deeb` (PR #46).

## 1. What it does

The beta should help someone pick a tested copy destination, bring back an existing encryption key, see whether a restore will fit, and tell how many packages are plans rather than usable copies. The release shows the largest archive size actually tested and the work and hardware used to measure it. Features outside that evidence stay visible as unqualified.

## 2. Rulings

- D01, D42, D96 and D97 apply to exFAT. Users must see which checks the filesystem cannot support. Source overlap and replacement remain guarded, typed confirmation stays required, and a successful copy still needs read-back evidence under D02 and D100.
- D06 requires proof at 3 million files and 115 TB. Publish a lower beta ceiling only as the measured limit for the tested configuration. D32 keeps the qualification run on copies.
- D77–D81 and D113 govern guided key import. A conflict or incomplete publication blocks use of that key. Retain D75 and D76 privacy guarantees and keep known keystore placement limits visible under D114.
- D05, D40, D41 and D119 require restore guidance grounded in evidence. D18 and D20 allow credit only for verified copies. D45, D48 and D53–D55 apply to the interface.

## 3. User flow and screen copy

1. **Choose a destination** → **Browse…**. On exFAT show “This drive cannot store folder permissions or hard links. Obelisk will still check where files go and read the copy back.” Keep the destination decision unselected and use the existing acknowledgement.
2. **Import an existing key** → **Choose a key file or enter a recovery key**. Show only the key reference and fingerprint for confirmation. If paths or existing key records conflict, show “These keystores disagree. No keys were changed.” At completion show “Saved and read back from both keystores,” only after both reads succeed.
3. **Restore** → **Choose a folder**. Show free bytes, output bytes and temporary bytes. Label any unknown figure. Show “Choose a folder with more space” when the conservative estimate exceeds the available space. See the smaller-array scope for resumable placement.
4. **Packages** shows “Planned packages” separately. Each planned card says “This package is a plan. Its files do not have another copy yet.” Existing verified counts remain tied to actual verifications.
5. **About / Release notes** lists the tested release, platform, workload, largest completed run and result. Use “Tested with …” and link the benchmark report. The current numeric beta limit stays open until measured.

## 4. Catalog and schema

Keep exFAT compatibility and space advice transient. Count “planned” from the existing package lifecycle with a read-only aggregate. Eligible protection continues to come from per-copy verification records. Persist no restore path guesses or raw recovery key input. Store import results in existing keystore records with the same locking and read-back behavior, and record operation outcome without keys. Store measurement traces as versioned release evidence outside the catalog. No catalog migration is anticipated. Any new optional API fields must default safely for older clients.

## 5. Existing code

| Area | Current entry point |
| --- | --- |
| exFAT classification and skipped checks | `destpolicy_windows.go:333`, `destpolicy_windows.go:362`, `destpolicy_linux.go:42` |
| Existing real exFAT CI scope | `.github/workflows/ci.yml:279`, `mirror_exfat_windows_test.go:16` |
| Keystore validation and durable write | `keystore_validation.go:18`, `keystore_lock.go:71`, `keystore_lock.go:188` |
| Keys UI and endpoints | `ui/index.html:2987`, `main.go:2555`, `main.go:2648` |
| Space and guarded restore | `space.go:75`, `writer.go:847`, `restore_guard.go:227` |
| Packages and protection navigation | `home.go:110`, `home.go:253`, `ui/index.html:2213` |
| Scale qualification goal | `docs/ROADMAP.md:51`, `docs/ROADMAP.md:87` |

## 6. Acceptance tests

| Proposed test | Failing-first case |
| --- | --- |
| `TestBetaExFATWriteRestoreEvidence` | Real Windows exFAT writes must honor source guards and warnings, preserve prior files on failure and restore byte-for-byte after read-back. Exercise an output file greater than 4 GiB to distinguish FAT32 behavior. |
| `TestBetaReleaseOnlyClaimsMeasuredScale` | Feed an interrupted 3-million-file fixture and a completed smaller run. Only the completed run may supply the reported ceiling. |
| `TestGuidedKeyImportConflictOrPartialCommit` | A conflicting fingerprint or failure during the second write cannot make the key usable. The previous generations survive, and submitted key bytes never appear in output or logs. |
| `TestRestoreSizingCountsPeakScratchSpace` | A destination that fits final files but cannot fit the selected restore path’s peak temporary bytes is refused before mutation. Include missing input size and a post-confirmation free-space drop. |
| `TestPlannedPackageNeverCreditsProtection` | A newly saved plan changes the planned count and no verified counts. Failed writes and staged-only packages earn no copy credit. Verify against both catalog engines. |
 
Real exFAT destination-write integration tests were not run here. Qualification requires the matching Windows CI or approved hardware evidence.

## 7. User-data risks

exFAT may lack permissions and hard-link support, so skip only the checks the filesystem cannot prove and never fall back to overwriting an unowned path. Recheck space and destination identity immediately before restore and retain sources as read-only. Keep submitted keys out of UI history, logs, catalog exports and error payloads. Detect incomplete keystore publication and keep previous recoverable records. Avoid false protection from planned work or extrapolated benchmarks by exposing those states separately.

## 8. Questions for Nathan

| Question | Options and recommendation |
| --- | --- |
| What capability qualifies exFAT for beta? | Mark mirror-only as qualified now, or require native package/restore proof. Recommend requiring package and restore proof before advertising them. |
| How much scale to claim? | Target the roadmap maximum or ship with a measured ceiling. Recommend reporting the completed ceiling and keeping the roadmap target open. |
| Which import inputs ship first? | Existing supported keystore files, printed recovery entries, or both. Recommend file/entry preview with exact matches, and keep additional import formats out of the first slice. |
| What to do when restore space is unknown? | Allow an explicit reviewed trial or require trustworthy bounds. Recommend require bounds for the guided beta flow and preserve the separate hand-restore path. |

## 9. Size and prompts

L, split into five prompts. Prove exFAT on real Windows first, collect a signed release measurement report, then implement guided import, read-only restore sizing, and planned-only status separately. The sizing API is shared with the smaller-array scope. Each implementation prompt starts with the named failing test and a current baseline from main. The PR adds this spec only. All acceptance tests above are proposed.


Started 2026-12-09T22:05:02-05:00. Completed 2026-12-09T22:06:34-05:00.
