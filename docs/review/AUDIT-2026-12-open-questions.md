# December 2026 audit: open questions and smaller notes

Taken from [PR #71](https://github.com/nathansottung/obelisk/pull/71), written 2026-12-11 on main at `dd271ca`. Not re-checked unless a line says so. Checked 2026-12-21 against main at `21338fd` where noted. Rulings are in [DECISIONS.md](../DECISIONS.md). Other audit notes are in [AUDIT-2026-12-hazards.md](AUDIT-2026-12-hazards.md).

## The catalog lists everything

The catalog holds paths, hashes, drive serials, places and names, including those of private packages. So do its backups and exports. D123 puts the full catalog on each eligible drive, so how that copy is protected has to be settled before it is built: encrypted with the archive key, with a separate key, or plain. The audit leaned to a separate catalog key held with the keystores. That is not ruled.

## Size at one million files

Measured once in the audit, on one laptop, with short paths (about 37 characters): `catalog.json` 646.8 MB, `catalog.db` 450.7 MB, the move from JSON to the database 2 min 11 s with the record check, opening the database 11 ms. Longer paths add about two bytes per file for each extra character. Not measured: a catalog with drive snapshots, versions and several copies per package. Not re-measured. The beta publishes a measured limit (D06).

## What is never pruned

Not pruned: jobs, the audit log, verify events, and the copies Obelisk keeps before a schema change, a move to the database or a restore (`pre-restore`, `pre-sqlite`, `pre-schema`). Versions are unlimited by default. Pruned: scans (10 per drive), compare runs (50), drive health snapshots (50 per drive), tape checks (50), database backups (7 daily, 4 weekly, 16 GiB cap) and JSON backups (14). Each change to a package rewrites all its copies and verify events, so a package checked monthly for 30 years pays more on every save. Not re-checked.

## The data map page is out of date

`datamap.go:49-58` names `catalog.json` as the catalog and its daily backups, but the default engine is the catalog database. Checked on main.

## Raise the schema number when an older build would drop a field

The rule today is to bump only for new record types. A new field in an existing record (as [#45](https://github.com/nathansottung/obelisk/pull/45) adds to key records) is dropped by an older build on save. The audit's advice was to bump for any such field and add the frozen fixture that a bump requires. Not ruled.

## Reporting gaps

Obelisk keeps these, but only as the current value or in one place: job speed over time (only the current rate), ring-buffer figures (last write of a package only), a per-file error list for a job, a verify time per spanned segment, free space history for a drive, a flag for a weak drive identity, and when a key was last proven. There is no support bundle. A bundle would need paths, names, serials, notes and barcodes replaced before it leaves the machine. Not re-checked.

## Questions still to rule

- Whether pasting a key back counts as proof it is backed up (the key test replaces this for M5; D122).
- One key for every package, or one key per package.
- What to call a copy that was read back only from the operating system's cache (see the hazards file).
- What to do about names that clash on Windows: refuse, rename, or split the package.
- Whether the repair files of a spanned set should also go on the last data medium.
- Which 7-Zip version RESTORE.txt should name. Older versions (18.05, 19.00) are reported to ignore pax headers.

## Smaller hazards

- A write skips its free-space check when free space cannot be read (`writer.go:418`). Checked.
- The contents check passes a file that has no recorded hash (`pipeline.go:1244`, `exp != ""`). Checked.
- Retention goes by file time and name, so a clock set wrong could age every backup at once. The newest is still kept (`retention.go`). Not re-checked.

## Tool versions

On 2026-12-11 Windows CI pinned par2 1.4.0 and GnuPG 2.5.22 with checksums. Linux CI installed `gnupg` and `par2` from the distribution with no pin (`.github/workflows/ci.yml:40`, `:160`; checked). The audit listed the restore tools, the SQLite driver and the QR library as the dependencies most worth watching. The QR library has had no release since 2020. Not re-checked.

## Docs and test gaps

- `docs/RESTORE_RUNBOOK.md` has no Windows section, no warning that a PowerShell 5.1 pipe corrupts binary data, and a pipe example without `-f -`.
- Real exFAT: only two tests run there in CI (the mirror keep test and the durable publish test).
- The real-binary upgrade test skips under `-short`.
- Only two one-million-file tests run in CI; the other scale tests need a manual run.
