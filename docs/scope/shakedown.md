# Scope: shakedown

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #49](https://github.com/nathansottung/obelisk/pull/49).
> - **State today (checked 2026-12-21, main at `21338fd`):** not started. It needs a spare Blu-ray writer, blank discs, an LTO drive and a second PC. The check for a whole spanned set is open as [#38](https://github.com/nathansottung/obelisk/issues/38).
> - **Overruled:** none. Milestone order (D120) puts tape (M4) before encryption (M5).

## 1. What it does

The pilot lets an operator use scratch data to prove that a write-once Blu-ray disc can be read and restored with stock tools, and then commission an LTO drive and restore a verified tape set on another machine. The pilot records what worked, what failed and what remains unqualified. Originals and production media are outside the pilot.

## 2. Rulings

- D32 requires proof on copies, then Blu-ray, then LTO, before originals.
- D02 and D100 require actual read-back and durable verification records. D95 requires whole-set verification before tape qualifies. D91–D94 and D101 guard copy and partition identity and prevent duplicate credit.
- D03–D05, D40, D41, D66 and D119 require portable hand restore with current instructions, including verification of the restored bytes and names.
- D75, D76, D79 and D107 cover private media and key separation. D01, D42, D96 and D97 guard the chosen scratch and write destinations.

## 3. User flow and screen copy

1. **Prepare pilot**. Show “Choose a scratch copy of your files.” Record tool versions, fixture manifest, drive model, available space and blank-media IDs. Leave device selection explicit. Confirm that the restore target is separate from the sources.
2. **Blu-ray pilot**. Plan, build and verify a package with the production configuration. In **Burn**, select the approved device and a blank scratch disc. Eject and remount the disc read-only, confirm the physical label and read-back the package. Show “Disc read-back matched” only after the verifier has run.
3. **Restore by hand** on another machine from the Blu-ray. Start from the exact on-media `RESTORE.txt` and the pilot’s recovery key. Use the printed verify/repair command, decrypt if needed, then extract to an empty scratch folder. Compare names and SHA-256 to the source fixture. If testing repair, damage a working copy of the payload only. Record stdout and exit status with key material removed. Show “Hand restore matched the source” only after all intended files match.
4. **Commission LTO**. Record the exact drive, firmware, LTFS version, cleaning status, drive-level encryption status and approved writable scratch tapes. Start with read-only drive health. Refuse the run if the drive is ambiguous, the write media cannot be distinguished from production media, or the whole-set verifier is unavailable. Show “Tape qualification pending” while any proof is missing.
5. **Verify tape set and restore**. Exercise the largest practical pilot fixture and a deliberately spanned fixture. On a second machine, mount each tape read-only, gather every identified segment and the parity set, and check the rejoined payload and restore bytes. Record wrong-media, missing-segment and duplicate-ID checks. Keep a single-medium restore result distinct from set-level qualification.

## 4. Catalog and schema

The pilot uses existing Volume, Copy, Segment and verification results. Record tool versions, cleanup notes and hashes in a pilot evidence report outside the catalog. No migration is needed for the pilot runbook. A future whole-set verification feature may need append-only evidence associated with the exact ordered set and per-segment copy identity. Keep the historical absence of whole-set evidence as “not qualified” and preserve legacy fields.

## 5. Existing code

| Area | Current entry point |
| --- | --- |
| Optical device queue and next operation | `burner.go:99`, `burner.go:137`, `main.go:2591` |
| User-visible burn queue | `ui/index.html:2419`, `ui/index.html:2471` |
| Generated hand-restore notes and runbook | `pipeline.go:1906`, `docs/RESTORE_RUNBOOK.md:44` |
| LTFS discovery and drive diagnostics | `ltfs_windows.go:14`, `ltfs_unix.go:14`, `tape.go:214`, `main.go:3137` |
| Segment planning, writes and reconstruction | `span.go:84`, `span.go:112`, `span.go:374`, `span.go:514` |
| Per-copy and per-volume model | `store.go:265`, `store.go:295`, `store.go:393` |
| Current proof sequence | `docs/ROADMAP.md:229` |

## 6. Acceptance tests

| Proposed test | Failing-first case |
| --- | --- |
| `TestPilotRequiresReadableDiscAndHandRestore` | Give the milestone evaluator a successful burner exit with missing read-back or failed hash comparison. It must leave the disc unqualified. |
| `TestPilotMediaMismatchStopsBeforeWrite` | Offer a device/media record that differs from the confirmed scratch target. No writes may begin. |
| `TestTapeQualificationRequiresAllSegmentsOnSecondHost` | Provide all but one segment, or a duplicate ID with matching file names. The set earns no verification credit. |
| `TestPilotRepairDoesNotMutateOriginalMedium` | Supply a damaged scratch payload and read-only media. The only changed bytes are in the working copy, and the clean repair matches its expected hash. |
| `TestPilotEvidenceRedactsKeysAndReflectsToolVersion` | Include recovery material in a synthetic subprocess event. The recorded evidence shows tool version and exit status without that material. |

Real hardware was not used for this plan. Record a manual test case, result, and hardware identity for each approved pilot, and use CI for automated regressions.

## 7. User-data risks

Writing to the wrong device, restoring on top of a source, recording a secret in the transcript and treating partial scans as qualified are the main risks. Keep the source media read-only, allocate dedicated scratch blanks, confirm the selected physical device immediately before writes, restore into new scratch directories and record only redacted evidence. Record the difference between tape drive encryption and application encryption, and prove access to the actual key material on a second machine.

## 8. Questions for the owner

| Question | Options and recommendation |
| --- | --- |
| Which fixtures qualify the pilot? | Small public only, or public and private with Unicode names. Recommend the second set with an offline recovery path and a separate repair exercise. |
| Which drives and hosts may be used? | Reuse the daily setup or reserve approved drive, blank media and an independent restore host. Recommend explicit approval of the reserved hardware. |
| Which tape check permits release? | One tape, every segment, or both single and spanned sets. Recommend both before advertising an LTO span capability. |
| What should be published? | Raw transcripts or a sanitized evidence summary with selected logs. Recommend sanitized evidence, tool and hardware versions, and hashes of the test artifacts. |

## 9. Size and order of work

L, split into four steps. Draft the scratch-media runbook and evidence fixture, execute the Blu-ray pilot, close the whole-set verification gate, then commission and run the second-host LTO drill. The final two steps depend on approved hardware and the required verification capability.
