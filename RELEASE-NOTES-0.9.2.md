# Obelisk v0.9.2 release notes

Tag: `v0.9.2-beta.1`, a pre-release.

**v0.9.0 and v0.9.1 are superseded by this release.** Do not use them.

## What this build is

An internal, Windows-first **pre-release** with zip downloads. Use it without encryption, on copies of
data, with the originals kept elsewhere. It is not for a public announcement: the restore drill on
real media (Blu-ray, tape) has not been done ([ROADMAP.md](docs/ROADMAP.md), "Proof").

Read [KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md) before you rely on any copy it makes.

## What changed since v0.9.1

About 620 commits, in these themes. Each theme names its pull requests.

- **The catalog is now a database** (SQLite, pure Go) by default, with a proven one-way move from
  `catalog.json` on first start. `OBELISK_CATALOG_ENGINE=json` keeps the old file
  ([#17](https://github.com/nathansottung/obelisk/pull/17) to [#24](https://github.com/nathansottung/obelisk/pull/24)).
- **Safer writes.** Every writer is checked against the real location of your sources
  ([#5](https://github.com/nathansottung/obelisk/pull/5), [#8](https://github.com/nathansottung/obelisk/pull/8), [#12](https://github.com/nathansottung/obelisk/pull/12)).
  Nothing you own is removed or overwritten without a typed **Delete** or **Overwrite**
  ([#9](https://github.com/nathansottung/obelisk/pull/9), [#40](https://github.com/nathansottung/obelisk/pull/40)).
  A copy is recorded only after the drive confirms it ([#72](https://github.com/nathansottung/obelisk/pull/72)).
- **"Verified" says less and means more.** Only the copy that was read gets credit. A failed copy,
  an adopted package nothing has proved, and a copy that lost its repair files no longer count
  ([#15](https://github.com/nathansottung/obelisk/pull/15), [#35](https://github.com/nathansottung/obelisk/pull/35), [#80](https://github.com/nathansottung/obelisk/pull/80) to [#83](https://github.com/nathansottung/obelisk/pull/83), [#96](https://github.com/nathansottung/obelisk/pull/96)).
- **Sign-in on every start**, one process per data folder, owner-only secrets
  ([#10](https://github.com/nathansottung/obelisk/pull/10), [#26](https://github.com/nathansottung/obelisk/pull/26), [#29](https://github.com/nathansottung/obelisk/pull/29)).
- **Catalog recovery** on a clean machine from an exported copy, and a start after an interrupted
  restore or journal ([#74](https://github.com/nathansottung/obelisk/pull/74), [#85](https://github.com/nathansottung/obelisk/pull/85), [#86](https://github.com/nathansottung/obelisk/pull/86)).
- **Keys:** key writes are locked, flushed and read back; a key is issued only once every keystore
  holds it ([#42](https://github.com/nathansottung/obelisk/pull/42)). Encryption is still not ready (see below).
- **Screens rewritten after the first dogfood run** ([#88](https://github.com/nathansottung/obelisk/pull/88) to [#95](https://github.com/nathansottung/obelisk/pull/95), [#101](https://github.com/nathansottung/obelisk/pull/101), [#103](https://github.com/nathansottung/obelisk/pull/103) to [#106](https://github.com/nathansottung/obelisk/pull/106)):
  menu and layout, plan with real drives, flash-drive and SSD kinds, par2 progress, search first,
  the system folder picker, dialogs that fit a small window, a Home page that tells the truth,
  one copy per volume.
- **A space check before a restore repairs a copy, and a note when it did** ([#102](https://github.com/nathansottung/obelisk/pull/102)).
- **Every check has one outcome** (passed, failed or not checked). An old VERIFIED no longer hides a
  later failed check, and an unreadable drive is not called damaged ([#109](https://github.com/nathansottung/obelisk/pull/109)).
  The useful scope and review documents are kept in [docs/scope](docs/scope/README.md) and
  [docs/review](docs/review/README.md) ([#108](https://github.com/nathansottung/obelisk/pull/108)).
- **Security and data safety:**
  - A restore refuses names that would land on the same file on Windows or macOS: case-only
    differences, Unicode forms and reserved names ([#113](https://github.com/nathansottung/obelisk/pull/113)).
    Archives whose names start the same no longer share package or Recovery Kit file names
    ([#114](https://github.com/nathansottung/obelisk/pull/114)).
  - The read-back after a write reads from the drive, not the computer's memory, where the system
    allows it, and says how each file was read ([#116](https://github.com/nathansottung/obelisk/pull/116)).
  - On Linux and macOS the data folder, catalog and settings are private to your account
    ([#115](https://github.com/nathansottung/obelisk/pull/115)); CI checks this with a second account
    ([#120](https://github.com/nathansottung/obelisk/pull/120), [#124](https://github.com/nathansottung/obelisk/pull/124)).
  - Key pages are not cached, a key sheet check needs the whole sheet, and every page sends
    security headers ([#112](https://github.com/nathansottung/obelisk/pull/112)). Repeated wrong access
    tokens are slowed down, and a short token gets a warning at start ([#121](https://github.com/nathansottung/obelisk/pull/121)).
  - Downloaded restore tools are pinned by checksum ([#119](https://github.com/nathansottung/obelisk/pull/119)),
    and Docker images are pinned by digest, with a health check ([#117](https://github.com/nathansottung/obelisk/pull/117)).
  - Every release file and the image carry a build attestation (see "Check your download").
- **Warnings say what happened, why it matters and what to do**, with the details folded
  ([#122](https://github.com/nathansottung/obelisk/pull/122)).
- Go 1.27.5, a vulnerability-scan job, and CI that rejects an unfinished test stream
  ([#66](https://github.com/nathansottung/obelisk/pull/66), [#77](https://github.com/nathansottung/obelisk/pull/77), [#84](https://github.com/nathansottung/obelisk/pull/84)).

## 1. Proven on real hardware

Only what was done on a real machine and written down. Each line names its source and date.

| Claim | Source | Date |
|---|---|---|
| On a Windows laptop: scan, build, write to an exFAT flash drive (reached VERIFIED), find a file by name with the drive unplugged, full restore into a new folder. 105 files restored, all matching. | [DOGFOOD.md](docs/DOGFOOD.md) section 9, as the owner reported it | 2026-12-20 |
| On that laptop, 4096 bytes overwritten in the middle of the tar on the drive: **Verify a medium** (level B) reported CHECK FAILED. A restore then ran "par2 repair (on a copy)" and finished, and all 105 files matched the hashes taken from the originals (`originals-hashes.txt`). The tar on the drive was not changed by the restore. | [DOGFOOD.md](docs/DOGFOOD.md), "Damage test on the laptop" | 2026-12-20 |
| A hand restore of a public, a private (encrypted) and a spanned package, following `RESTORE.txt` with `par2`, `gpg` and the Windows `tar` (the spanned parts were first joined with `copy /b`; the passphrase was given on standard input), on Windows 10: byte-identical files, names such as `café.txt` and `日本語/写真.txt` intact; a damaged 512-byte block repaired in the public and spanned ones. All three packages were built by Obelisk's pipeline from a test harness, not by the app, and sat in folders on the laptop's internal disk, not on a flash drive, disc or tape. | [AUDIT-2026-12-restore-drill.md](docs/review/AUDIT-2026-12-restore-drill.md) | 2026-12-11 |

Not counted as proven:

- **The copy on the owner's flash drive.** It was damaged on purpose in the damage test and is still
  damaged. It is not a proven copy until it is written again and verified.
- The first restore in that test **failed**: the disk filled during the repair copy. Obelisk did not
  check the space first. #102 adds the check; it has tests only, not a second run on hardware.
- The hand restore was not done from a flash drive, a disc, a tape, a Mac, or by a person who had not
  seen the code.

## 2. Should work (tested in CI only)

These have automated tests (both catalog engines, Windows and Linux) and no recorded run on real
hardware.

- The catalog database, the move from `catalog.json`, backups of the database, and recovery of a catalog on a clean machine.
- Durable publish: a copy is recorded only after the file and its folder entry are flushed.
- Copy credit rules, per-copy keys, copy IDs, and **Refill staging** from a verified copy.
- The checks on destinations and sources (aliases, links, short names, live source and device identity).
- The delete gate and the rule that Obelisk removes only its own scratch.
- Sign-in, one process per data folder, download tickets.
- Hand restore of public, private and spanned packages with GNU `tar` on Linux and `tar` on Windows, on every push.
- par2 repair, plans, Compare, Card Check; mirror, "back up changes" and Adopt with the limits listed in section 3.
- Key writes and key placement rules (without real keystore drives).
- The rewritten screens, checked by automated tests.
- [#102](https://github.com/nathansottung/obelisk/pull/102) (repair space check) and [#109](https://github.com/nathansottung/obelisk/pull/109) (one outcome for every check).
- Builds for six targets (Windows, Linux and macOS, x64 and ARM). Only the Windows x64 build has been run by a person.

## 3. Questionable (works, with caveats)

One line each; the detail is in [KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md).

- **Pulling a drive or losing power during a write.** Not tested with a real drive; exFAT and FAT32 have no journal. [Section](docs/KNOWN_ISSUES.md#pulling-a-drive-or-losing-power-during-a-write).
- **Read-back after a write can still come from the operating system's cache on some systems.** Since [#116](https://github.com/nathansottung/obelisk/pull/116), Windows reads past the cache. macOS turns caching off for the file, which does not drop pages already cached, and Linux asks the kernel to drop them, which it may decline. Where that happens, a drive that drops writes could be credited until the next full Verify. The write job's note shows the weakest read in that write. Mirror jobs and disc checks do not report it yet.
- **Copies written before #35 show "not identified"** and lose credit until checked once; older spanned sets until rewritten. [Section](docs/KNOWN_ISSUES.md#copy-id-file-on-new-media).
- **A copy retired by an old rebuild** may carry a key and hash that are not the ones it was written with; restore it by hand. [Section](docs/KNOWN_ISSUES.md#rebuilding-a-package-that-already-has-copies).
- **Adopted packages:** repair files are not checked, and an old adopted package can restore when its hash differs (with a warning). [Section](docs/KNOWN_ISSUES.md#fixed-on-main).
- **Mirror of two or more folders in one run:** Verify fails and the files stop counting. Mirror again instead. [Section](docs/KNOWN_ISSUES.md#checking-a-mirror-of-two-or-more-folders).
- **Mirror each archive to a folder of its own**, or a replaced file can be miscounted. [Section](docs/KNOWN_ISSUES.md#pulling-a-drive-or-losing-power-during-a-write).
- **Two files with one path on a drive** (names differing only in letter case) are not copied. [Section](docs/KNOWN_ISSUES.md#two-files-with-the-same-path-on-a-drive).
- **A package that holds two names differing only by case, or a name Windows cannot create,** is built on a case-sensitive source; a restore on Windows can stop part way, and Windows `tar` by hand can overwrite one file with the other. Read in the code, not run ([AUDIT-2026-12-hazards.md](docs/review/AUDIT-2026-12-hazards.md)).
- **A file edited after it was backed up** can still show as protected by the older copy. [Section](docs/KNOWN_ISSUES.md#a-file-edited-after-it-was-backed-up).
- **A package whose data file is gone keeps its old VERIFIED.** Nothing is recorded when the file cannot be found. Go by the newest check.
- **Windows `tar` and non-Latin names:** `RESTORE.txt` may send you to 7-Zip, which is more than the three stock tools ([restore drill](docs/review/AUDIT-2026-12-restore-drill.md)).
- **Leftovers list** can offer a file a running job is using; remove nothing from it while a job runs. [Section](docs/KNOWN_ISSUES.md#removal-and-overwrite-since-pr-40).
- **Sign-in** keeps out other accounts and web pages, not programs under your own account or an administrator. [Section](docs/KNOWN_ISSUES.md#status).
- **Media written before #31** may hold plain file names or a plain tar; the section has a read-only check. [Section](docs/KNOWN_ISSUES.md#check-media-written-before-pr-31).

## 4. Not ready

- **Encryption and keys (M5).** Do not encrypt real data. The Keys page has no button to create the first keystores, so an encrypted build on a new setup refuses; a put-away keystore drive is not recognised ([#43](https://github.com/nathansottung/obelisk/issues/43)); there is no key test (D122, after [#45](https://github.com/nathansottung/obelisk/pull/45)); a new key has no offline copy. [Section](docs/KNOWN_ISSUES.md#keys-since-pr-42).
- **Tape (M4) and Blu-ray:** not proven on any drive or disc ([AUDIT-2026-12-deferred-checks.md](docs/review/AUDIT-2026-12-deferred-checks.md)).
- **The Docker image** is published with each release but is not tested ([ROADMAP.md](docs/ROADMAP.md), "Docker").
- **A free-space check before a spanned write** ([#65](https://github.com/nathansottung/obelisk/pull/65), open).
- **A whole check of a spanned set** ([#38](https://github.com/nathansottung/obelisk/issues/38)).
- **A restore space estimate.** Only the repair check exists (#102).
- **macOS and Linux:** untested on real hardware. A Mac cannot be the writing machine, and, by reading the code, Obelisk in a container cannot restore or write to a mounted folder on Docker's usual storage ([DOGFOOD.md](docs/DOGFOOD.md), G5).
- **A drive that carries the catalog**, so a second machine can only adopt it ([DOGFOOD.md](docs/DOGFOOD.md), G3).
- **Not built:** resumable first scan, scheduled re-checks, a `version` command, 3 million files and 115 TB proof, copy missing, fill gaps, coverage map, alerts, hardware-key encryption, decryption proven with other OpenPGP tools (D04), the map, missing-files and orphan views (D22, D23, D123), the TrueNAS app (D14). See [ROADMAP.md](docs/ROADMAP.md) and [BUILD-PLAN.md](docs/BUILD-PLAN.md).

## Check your download

Each release carries `SHA-256SUMS.txt`, covering the zips and the source archive. Put it beside the
file you downloaded and run:

- Windows (PowerShell): `(Get-FileHash .\obelisk-windows-amd64.zip -Algorithm SHA256).Hash` and compare with the line in `SHA-256SUMS.txt`.
- Linux or macOS: `sha256sum -c --ignore-missing SHA-256SUMS.txt` (macOS: `shasum -a 256 -c --ignore-missing SHA-256SUMS.txt`).

Each zip, the source archive and the Docker image also carry a GitHub build attestation. It shows the file was built by this repository's release workflow from the tagged commit, not uploaded by hand. With the GitHub CLI:

- A zip: `gh attestation verify obelisk-windows-amd64.zip -R nathansottung/obelisk`
- The image: `gh attestation verify oci://ghcr.io/nathansottung/obelisk:0.9.2-beta.1 -R nathansottung/obelisk`

A file that passes shows the workflow and commit it was built from. A file that does not was not built here; don't run it. `SHA-256SUMS.txt` is not yet signed with a GPG key; that comes in a later release.

## Getting your files back without Obelisk

[docs/RESTORE_RUNBOOK.md](docs/RESTORE_RUNBOOK.md) is the hand-restore runbook, and every zip holds a
copy as `RESTORE_RUNBOOK.md`. Every package also carries its own `RESTORE.txt`. A restore needs only
`par2`, `gpg` and `tar`.
