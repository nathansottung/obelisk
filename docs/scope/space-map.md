Status: IN PROGRESS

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


Steps 4 through 9: NOT DONE.
