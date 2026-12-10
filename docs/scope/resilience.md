Status: COMPLETE

# Scope: resilience

Started: 2026-12-09T22:06:47-05:00

Based on main at `dd271ca`. Decision IDs refer to the [ledger on the open workflow branch](https://github.com/nathansottung/obelisk/blob/009deebed96f1a9f41658b48855a622a0320230e/docs/DECISIONS.md). Proposed behavior and tests require a later implementation prompt.

## 1. What it does

Obelisk warns when a scan sees unusual changes, such as many files suddenly becoming unreadable, renamed or replaced. The warning points to the scan and the earlier evidence you can compare. A separate succession tool prepares a recovery bundle someone else can check and use without the original installation. It explains which media and separately held keys they need, which restores have been tested, and where protection is still missing.

## 2. Rulings and tensions

- **D01, D24, D35, D42–D44, D82, D96–D97, D111–D112.** Observe first. The tripwire must not modify sources, delete suspicious files, refresh mirror copies or replace a known-good baseline. An alert reports observed changes without certifying their cause.
- **D02, D22, D32, D40–D41, D70, D88–D95, D100–D101, D119.** Keep copy-level proof, use copies in rehearsals, and qualify succession by recovering through the package's own instructions. Record what was verified and when. Missing media or inaccessible keys block a restore claim.
- **D21, D33, D75–D81, D98, D107, D113–D114.** Keep inventory privacy and key separation. A media-adjacent bundle contains key references and custodian instructions. Verification does not ask to store a key or passphrase in the bundle.
- **D07–D09, D39, D45, D57–D61, D84.** Use a portable snapshot and a newly named bundle. Preserve schema and migration contracts. Use the catalog for workflow state and a versioned manifest for standalone reading.
- **D36.** Succession is parked. Keep it as a design for discussion. The tripwire can proceed independently under D24.

## 3. User flow and screen text

| Step | Copy and behavior |
| --- | --- |
| Archive → Change alerts | “Watch for unexpected changes.” Start off. Show the last completed scan, what the trigger measures and the chosen known-good baseline. |
| Review warning | “More files changed than expected.” Give counts, both scan dates and “See scan results.” Give unreadable files a separate count and explain that the check cannot identify the cause. |
| Protect a baseline | “Keep previous scan for comparison.” Acknowledge the warning without replacing evidence. “Use this scan as the new baseline” is a separate action, unavailable during an incomplete scan. |
| Succession → Start | “Choose an archive to hand over.” Choose a guarded output folder and review needed space, format, versions and volumes. List what will go into the bundle before writing. |
| Succession → Verify | “Check the handover.” Present bundle checksums, missing media and a sample restore with separately held keys. Report “Bundle checks passed,” “Restore sample passed,” and “Still missing” independently. |
| Succession → Finish | “Open handover bundle.” Show the path, date and format, and offer the separately delivered digest. If a key or the last good copy changes, show that the handover needs review. |

## 4. Catalog and schema

Tripwire state needs a baseline per archive and an event journal. Keep baseline and current scan IDs, rule version, counts, state, timestamp and acknowledgement in the event. Item details stay in the referenced scan record. Pin explicit baselines and disclose expiry. Commit the event and reference together. SQLite can add an indexed unique key on archive, baseline, observed scan and rule version. Portable JSON can add optional records. Existing catalogs start disabled. Prove migration and matching results on both engines.

A succession init plan can start as a versioned file outside the catalog with archive IDs, output, selected copy IDs, key references and pending evidence. Verify checks plan, evidence and capacity. Bundle records a manifest, portable catalog export or safe selection, encrypted inventory when needed, named checksums, restore steps and proof reports. Exclude raw settings, key files, credentials and local home paths. Version the standalone format before any catalog schema bump.

## 5. Code touchpoints

| Capability | Current entry points | Proposed seam |
| --- | --- | --- |
| Baseline and drift | [drift.go:66](../../drift.go#L66), [scanhistory.go:85](../../scanhistory.go#L85), [compare.go:124](../../compare.go#L124) | Attach a read-only classifier to a completed observation and retain pinned evidence. |
| Persistence and UI | [store.go:953](../../store.go#L953), [main.go:596](../../main.go#L596), [main.go:700](../../main.go#L700) | Use durable job completion and the existing signed-in router. Add evidence views through current UI. |
| Copy evidence | [writer.go:669](../../writer.go#L669), [writer.go:847](../../writer.go#L847), [finalize.go:84](../../finalize.go#L84) | Reuse copy-specific proof and guarded restore targets without updating seal state on a bundle-only check. |
| Portable artifacts | [catalog_export.go:31](../../catalog_export.go#L31), [recoverykit.go:31](../../recoverykit.go#L31), [escrow.go:375](../../escrow.go#L375) | Reuse safe export helpers. Recovery kit key output has a different custody policy from a media-adjacent bundle. |
| Independent drill | [docs/RESTORE_RUNBOOK.md:44](../RESTORE_RUNBOOK.md#L44), [tarpkg.go:153](../../tarpkg.go#L153) | Verify known file hashes in a fresh output directory with the documented tools. |

## 6. Acceptance tests

Write each test to fail first against its proposed invariant.

- **TestTripwireDetectsBulkChangeWithoutWritingSource** uses a scratch archive and an expected changed subset. Expect one warning with matching counts, no source write, no change to copy credit and no mirror action.
- **TestTripwireIncompleteScanCannotReplaceBaseline** simulates disconnect and interrupted scan. Retain the last complete baseline over restart, distinguish skipped from changed data, and run on both engines.
- **TestTripwireDedupAndDismissKeepsEvidence** repeats a scan and dismisses its alert. Expect one event, explicit acknowledgement and intact evidence.
- **TestSuccessionInitVerifyBundleRejectsSourceDestination** exercises a safe destination, a source alias and inadequate capacity. Unsafe options produce no bundle or source write.
- **TestSuccessionBundleContainsNoKeyOrPrivatePlaintext** uses sentinel secrets and paths. The bundle excludes them, reports missing keys and verifies checksums without leaking secrets.
- **TestSuccessionVerificationDistinguishesDigestAndRestore** provides a validly checksummed bundle with missing media, then a complete fixture. Only a real independent sample restore clears sample status.
- **TestSuccessionVerifyRejectsUnknownVersionAndChangedBundle** tampers with an artifact and uses an unsupported manifest version. Verification stops without overwriting or adopting media.

## 7. Data risks and controls

- Local malware can suppress alerts or falsify local evidence. Report observed change, use independently held media and evidence, and keep alarms advisory.
- Partial scans and legitimate imports can resemble an incident. Require complete evidence for baseline changes, show raw counts and retain earlier evidence when acknowledging.
- Retention can remove baselines or restore evidence. Add explicit pinning and capacity visibility, preserve existing known-good copy rules, and require operator approval for deletion.
- A bundle can expose paths or usable keys. Encrypt private inventory and keep secrets separate from media. An independent digest or trusted signature establishes different evidence from checksums stored inside the bundle.
- A destination may alias a source. Apply the existing guard, stage privately, and publish a new name only after verifying the manifest. Leave interrupted output visible as a leftover.

## 8. Questions for Nathan

| Question | Options | Recommendation |
| --- | --- | --- |
| Trigger thresholds | Fixed, learned or operator-defined | Named conservative defaults and visible counts first. Tune after local rehearsal. |
| Notice behavior | Advisory, or optional job pause | Advisory first. Treat any pause as a separate ruling. |
| Succession status | Park under D36, or approve a pilot | Keep production parked. Run an explicitly authorized copies-only drill for design evidence. |
| Proof scope | Sample restore, or full-media rehearsal | Label a sample as such and require full coverage for whole-handover claims. |
| Trust transfer | Independent digest or signature | Start with an independent digest. Settle signing authority before adding signatures. |

## 9. Size and prompt sequence

**L.** Proposed prompts: P-R1 baseline and read-only signals; P-R2 event persistence and alert UI; P-R3 standalone succession plan and validation; P-R4 guarded bundle and privacy; P-R5 independent copies-only rehearsal. P-R3 through P-R5 need Nathan's ruling on D36 and the required proof threshold.

Completed: 2026-12-09T22:08:48-05:00
