# Scope: drive-intelligence

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #50](https://github.com/nathansottung/obelisk/pull/50).
> - **State today (checked 2026-12-21, main at `21338fd`):** compare, adopt and drive snapshots are built (see STATUS). Orphan sorting, copy-missing and the recovery map are not.
> - **Overruled:** the "recovery map" is now the ruling that each eligible drive carries the full catalog as of its last sync (see [product-plan.md](product-plan.md)). Adopting never changes the drive.

## 1. What it does

Select a reference archive and compare a drive scan against it. Obelisk shows files that match, files that differ, files that appear only on the drive, and files it could not check. It keeps a recoverable map of the reference set on eligible backup drives so you can tell what is missing after a loss. You can adopt an existing copy without changing it, or preview and fill a backup drive with verified copies of missing files.

## 2. Rulings

D17 makes adoption read-only and credits content verified by hash. D25 and D99 keep comparison reference-based and report-only. D21 and D22 require an encrypted whole-NAS map and accurate missing-file reporting. D23 sorts orphans. D19, D35, D01 and D96 govern one-way copy-missing and destination approval. D02, D18 and D100 govern credit. D40 forbids compression in package payloads. The roadmap proposes compression for the auxiliary NAS map, so use a separate named artifact and leave the exact portable encoding to the owner's ruling.

## 3. User flow

1. Open **Compare drives**, choose **Reference archive** and **Drive scan**, and review each scan's date, covered folder, and unreadable count. Select **Compare**. Results show **Matches**, **Different contents**, **Only on this drive**, **Missing from drive**, and **Could not check**. CSV and JSON export preserve these distinctions.
2. From an **Only on this drive** result, select **Review for adoption**. Preview **Unique file**, **Older version**, **Duplicate**, and **Unknown**. Show **Obelisk reads this drive without changing it**. Select **Verify and adopt** to record only eligible copies.
3. Open **Copy missing files** and select the destination. Preview queued bytes, free space, conflicts, and exclusions. Choose **Leave this file alone** or **Copy under a new name** for a conflict. Select **Copy and verify**. Keep successes visible and offer **Retry remaining** on failure or disconnect.
4. Open **Recovery map**. On eligible connected backup drives show **Map current**, **Map is older than the scan**, or **Map could not be refreshed**. Allow **View recovery coverage** from gathered drives and distinguish **Missing** from **Could not check**.

## 4. Catalog

Reuse reference selection, scan IDs, scope, and existing comparison records where possible. Extend comparison result metadata with evidence for orphan classifications. Match duplicates by verified digest and size. Classify an older version only with known version history for the same catalog file. Use unknown for incomplete evidence.

Add map generation records keyed by reference identity, catalog generation, and target volume. Keep artifact version, digest, publish time and error state. Store a small copy-missing plan and per-item status keyed by source identity, digest and destination path. Revalidate the plan on apply. Schema additions should be additive and migrate in both SQLite and portable JSON. Export and backup metadata must preserve records without exposing keys.

## 5. Code entry points

- `compare.go:124` creates a comparison from a reference and scan. `classify.go:104` classifies results and `scanhistory.go:187` streams scan files.
- `adopt.go:226` and `adopt.go:391` cover packaged media and ordinary folders.
- `datamap.go:43` builds the existing catalog view. `xdrive_lists.go:56` builds cross-drive lists and `mirror.go:591` writes a drive inventory.
- `mirror.go:425` is the existing no-replace verified copy primitive. Copy-missing needs its own no-replace plan and must never call mirror overwrite behavior.
- `ui/index.html:4766` loads compare inputs and `ui/index.html:4802` saves a comparison.

## 6. Acceptance tests

Introduce each test with a failing fixture before implementing its behavior.

| Test | Expected result |
| --- | --- |
| TestDriveCompareScopesUnknown | Unreadable and out-of-scope paths appear as unknown and never count as missing. |
| TestAdoptOrphanEvidence | Exact digest matches are duplicates, known historical versions are older, and ambiguous files stay unknown. Drive bytes and metadata are unchanged. |
| TestRecoveryMapPortableSubset | A fresh reader with three of five drives opens the current map and distinguishes absent files from unobserved drives. |
| TestRecoveryMapUsesLastGoodGeneration | Interrupted refresh leaves the last verified generation readable. |
| TestCopyMissingCollisionAndSwap | A live destination collision or device swap stops publication or leaves a conflict. Existing bytes and source remain unchanged. |
| TestCopyMissingCreditAfterReadBack | Injected corruption receives zero copy credit, and retry only considers still-missing items. |

## 7. Risks

An incomplete scan can look like loss. Scope and read failures travel with every result and map. A matching name or timestamp can misclassify a live file, so use proven content plus version lineage. A device can be remounted after preview, so recheck source and destination identities before publication. Map refresh writes only to eligible backup targets after validation, never to a read-only adopted disk without explicit opt-in. Keep previous valid map generations if a refresh fails. Avoid pathname exposure with encrypted map contents and omit recovery secrets from the artifact.

## 8. Questions for the owner

- Should the map refresh on every completed reference scan or only when connected targets are selected? Recommend schedule on scan, publish only to eligible, explicitly enrolled targets, and show stale offline drives.
- Should NAS map use an independently documented compressed format or uncompressed encrypted JSON? Recommend encrypted JSON first, then measure whether a separate compression profile is needed. Preserve D40 for all package payloads.
- Should adoption credit a unique orphan immediately or after review? Recommend a separate review choice for adding it to the archive, with verified adoption credit tied to the actual hash.
- Should same-name different-content clashes default to a renamed copy or leave alone? Recommend leave alone until explicitly selected.

## 9. Size and order of work

**L.** Deliver in four steps. First finish read-only comparison and uncertainty. Then add orphan evidence and the adopt preview. Third define and prove recoverable map generations. Finally add copy-missing preview, guarded publication, recovery from interrupted copies, and credit after read-back. Validate SQLite and JSON, plus supported real filesystems for write paths.
