Status: COMPLETE

# Scope: space-map

Prompt OBK-S05. Based on main at `dd271ca66b47b0b0284de2241aa24b193dcd2274`. Decision IDs refer to the proposed ledger on `obk-p001-ledger` at `009deeb`. Started 2026-12-09T22:05:09-05:00 Eastern.

## 1. What it does

Open one map to see where archive space goes and which files need another verified copy. Switch between file type, copy count, drives, offsite coverage, and files seen in an earlier scan. Save favorites and open a dashboard for repeated checks. Export the same filtered view as CSV or JSON for a spreadsheet or another tool.

## 2. Rulings

D15 defines one catalog-backed map and its five layers. D16 calls for fast NTFS and parallel file walks that agree. D06 sets the archive-scale proof target, while D52 limits display work to one level and paginates wide folders. D02, D18, D28, D94 and D100 define verified-copy and offsite counts. D26 requires CSV and JSON exports. D31 defines favorites from Lightroom/XMP ratings and flags. D46, D49, D53 and D65 govern UI implementation, visual states, plain wording and current controls. A catalog snapshot can be fast without claiming a fresh drive has been read.

## 3. User flow

1. Open **Space map** and choose **All archives** or one archive. Show the map's catalog generation and **Scanned at** time. Provide a folder list with the same filter for keyboard and screen-reader users.
2. Choose **File type**, **Verified copies**, **Drives**, **Offsite copies**, or **Seen before**. Provide a legend in text and shape, and a small **Unknown** total where evidence is incomplete. Selecting a rectangle opens the next folder level and preserves layer, scope and breadcrumb history.
3. Open **Favorites** and choose **Show ratings** or **Show flags**. Show provenance and values, allow a saved filter, and display **No rating recorded** when unknown.
4. Open **Dashboards**, choose a saved view, and see **Export CSV** and **Export JSON**. Show **Export reflects catalog state at ...**. Use an authorized export download and preserve filter, ordering, totals and timestamps.

## 4. Catalog

Reuse archive paths, copy verification and scan observations. Derive map totals at a read generation and cache keyed by generation, scope and layer. A filter snapshot must use one consistent read transaction. Reuse paged immediate-child aggregation, with a cap and deterministic sort at every level. Do not persist a full duplicate file tree.

Add optional per-file ratings/flag data with provenance and observed date, and versioned saved view definitions with layer, scope and filters. Schema work should preserve older archives and portable JSON. A separate derived index over common grouping and scan membership is optional after measured query plans. Keep path and rating fields out of aggregate export unless detail export is explicitly selected.

## 5. Code entry points

- `treemap.go:129` groups one folder level. `treemap.go:399` emits map data and `treemap.go:476` serves the paged folder tree.
- `snapshot.go:419` builds a snapshot map. `scanhistory.go:187` streams earlier scans, and `main.go:715` routes Home overview.
- `home.go:114` assembles health and coverage. `datamap.go:43` builds the location view. Share verified coverage facts with map layers rather than duplicating policy calculations.
- `exports.go:105` creates a structure export, and `exports.go:263` shapes CSV. Existing export authorization remains in use.
- `catalogdb.go:397` offers transactional reads. `catalogdb_migrate.go:150` is relevant for schema and engine parity.

## 6. Acceptance tests

Introduce each failing assertion before implementation.

| Test | Expected result |
| --- | --- |
| TestSpaceMapLayersAgreeWithCoverage | All layers equal expected fixture totals and distinguish a failed copy, disconnected volume, and unknown history. |
| TestSpaceMapNoDoubleCountOfCopies | Duplicate copy IDs and repeated paths on one physical drive do not inflate evidence. |
| TestSpaceMapWideFolderBudget | A real-scale wide root pages within the existing payload cap and meets a measured response budget. |
| TestSpaceMapStableSnapshotDuringScan | A concurrent catalog update does not mix page or layer generations. |
| TestSpaceMapFavoritesKeepProvenance | Imported ratings and flags preserve source and timestamp, and absent metadata stays unknown. |
| TestSpaceMapDashboardExportMatchesView | JSON and CSV totals and timestamps match the selected generation and filter. |
| TestSpaceMapFastWalkParity | Windows test on a supported NTFS device compares fast scan with a parallel walk of the same files. |

## 7. Risks

Duplicate IDs, stale evidence, and excluded files can inflate protection. Aggregate via the same copy-credit rules as Home and report incomplete evidence. Metadata import reads files and sidecars only. Export can disclose locations or favorites, so default to scoped authorized aggregate data. Corrupt or slow metadata affects only optional annotations and surfaces per-file exclusions. Keep jobs cancellable and avoid retaining a full tree in memory.

## 8. Questions for Nathan

- What does “WizTree-fast” promise? Recommend measuring first paint, folder navigation and scan throughput separately and naming the supported reference hardware before promising a number.
- How should favorites from Lightroom/XMP conflict? Recommend preserve both source values and give an explicit selection to choose display priority. Explain that the source remains unchanged.
- What does **Seen before** mean across renamed paths? Recommend same content identity when it is known, with path-only history labeled separately.
- Does an export contain raw file paths by default? Recommend aggregate only, with an explicit detail option carrying a privacy label.

## 9. Size and prompts

**L.** Four prompts. First benchmark and share deterministic verified-coverage aggregation. Second build paged map layers and accessible controls. Third add read-only favorites ingestion and provenance. Fourth add saved dashboard views and matching exports. Prove existing and new aggregations on both catalog engines, with fast-scan parity measured on Windows.

Scope-only review. Tests above are proposed acceptance tests. Destination-write integration tests: not run here; proven by CI. Completed 2026-12-09T22:07:33-05:00 Eastern.
