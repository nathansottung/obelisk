Status: IN PROGRESS

# Scope: drive-intelligence

Prompt OBK-S04. Based on main at `dd271ca66b47b0b0284de2241aa24b193dcd2274`. Decision IDs refer to the proposed ledger on `obk-p001-ledger` at `009deeb`. Started 2026-12-09T22:05:09-05:00 Eastern.

## 1. What it does

Select a reference archive and compare a drive scan against it. Obelisk shows files that match, files that differ, files that appear only on the drive, and files it could not check. It keeps a recoverable map of the reference set on eligible backup drives so you can tell what is missing after a loss. You can adopt an existing copy without changing it, or preview and fill a backup drive with verified copies of missing files.

## 2. Rulings

D17 makes adoption read-only and credits content verified by hash. D25 and D99 keep comparison reference-based and report-only. D21 and D22 require an encrypted whole-NAS map and accurate missing-file reporting. D23 sorts orphans. D19, D35, D01 and D96 govern one-way copy-missing and destination approval. D02, D18 and D100 govern credit. D40 forbids compression in package payloads. The roadmap proposes compression for the auxiliary NAS map, so use a separate named artifact and leave the exact portable encoding to Nathan's ruling.


Steps 3 through 9: NOT DONE.
