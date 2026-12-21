# December 2026 audit: hazards still worth tracking

> **About this document**
> - **Written:** 2026-12-11, on main at `dd271ca`.
> - **From:** [PR #71](https://github.com/nathansottung/obelisk/pull/71) (closed without merging; the full record is on the branch `audit/claude`).
> - **State today (checked 2026-12-21, main at `21338fd`):** this is a short list taken from the audit's hazard file, not the audit. Several hazards were fixed after it was written (marks below). It leaves out the audit's compliance mapping, dependency list, catalog table dump, question list and per-PR verdicts. Those stay on the branch `audit/claude`.
> - **Overruled or superseded:** the audit's PR advice (merge, hold, close) is out of date. The wording ruling it quotes is in force: wording rules apply only where words can mislead a user, not to every file.
> - **Not copied on purpose:** hazards about the local web server, the container image and downloads of tools. They are with the owner until they are fixed.

**Marks (added 2026-12-21; the audit text is summarised, not changed).** Open = still true on main. Fixed = fixed on main. Changed = the code, text or ruling moved. Not checked = not re-checked. Checks that say "read" were made by reading the code, not by running it.

## 1. A copy that is credited but not there

| Hazard | Mark | Where |
|---|---|---|
| The read-back right after a write hashes the same open file, so the read can come from the operating system's cache, not the medium. A drive that drops writes could be credited as verified until the next full Verify. README.md:484 and :545 and a comment at `mirror.go:66` say more than the code does. | **Open** (read) | No read bypasses the cache (no `FILE_FLAG_NO_BUFFERING` or `O_DIRECT`). `destauth.go:1192-1200`. Not in KNOWN_ISSUES.md. |
| The folder entry that names a new file was not flushed before the catalog recorded the copy. | Fixed | [#72](https://github.com/nathansottung/obelisk/pull/72); an unconfirmed folder entry is now reported (KNOWN_ISSUES.md) |
| Nothing keeps the PC awake during a long write. | Open (read) | No `SetThreadExecutionState` or equivalent in the code |
| An interrupted write starts over; nothing resumes a partial tape or span write. | Open | Time, not data |
| Stage verify does not hash the first tar member (`manifest-sha256.txt`); a source file with that name at the package root becomes a second member. | Open | `pipeline.go:1230`, `:1249-1252` |

## 2. Names that clash

| Hazard | Mark | Where |
|---|---|---|
| A package holding two names that differ only by case, or a name Windows cannot create (`CON`, trailing dot or space), builds on a case-sensitive source. An in-app restore on Windows then stops part way, and a restore by hand with Windows `tar` can overwrite one file with the other. Mirrors and plans already refuse such names (`classify.go`). | **Open** (read; no refusal found in the package build) | `tarpkg.go`, `pipeline.go` |
| A symbolic link in a source makes any package that holds it fail to build; empty folders are never archived. | Open (read) | `tarpkg.go`: "is not a regular file" |
| Alternate data streams and mark-of-the-web are not archived, and no document says so. | Not checked | |

## 3. Keys

| Hazard | Mark | Where |
|---|---|---|
| Every encrypted build makes a new key and uses it at once, with no offline copy and no typed-back proof. | Open | `pipeline.go:1600`. Belongs to M5 ([#45](https://github.com/nathansottung/obelisk/pull/45), the key test). Do not encrypt real data until then. |
| An adopted package could be rebuilt and encrypted. | Fixed | [#96](https://github.com/nathansottung/obelisk/pull/96) |
| A machine with one physical disk cannot make a private package (two keystores on one disk are refused). | Changed | Ruled: refuse, with an override; not built |
| No way to add a replacement keystore after losing one; encrypted builds stay blocked. | Not checked | KNOWN_ISSUES.md |
| A put-away keystore drive is not recognised. | Open | [#43](https://github.com/nathansottung/obelisk/issues/43) |
| Keystores on exFAT get no owner-only protection and no warning. | Not checked | `ownerfile_windows.go` |

## 4. Restore by hand

| Hazard | Mark | Where |
|---|---|---|
| Windows `tar` can refuse names outside the system code page; RESTORE.txt then names 7-Zip, which is outside the three stock tools and has no minimum version. | Open | RESTORE.txt names 7-Zip; the version is not named |
| The spanned parity set sits on one medium alone; losing it removes all repair for the set (the segments still restore if undamaged). | Open (by design) | `span.go` |
| The spanned hand-restore test builds a plain package; an encrypted span is not restored by hand in CI. | Open | `hand_restore_test.go:290` |
| RESTORE.txt does not say the Windows `copy /b` line must run in `cmd.exe`, gives no command for the Integrity hash, and says nothing about long paths. | Not checked | KNOWN_ISSUES.md says the `cmd.exe` part |
| Whether a disc burned with the default command (Rock Ridge, no Joliet) shows long and non-Latin names on Windows, and files over 4 GiB, is untested. | Open | Needs the Blu-ray test |

## 5. Catalog and size

| Hazard | Mark | Where |
|---|---|---|
| 3 million files and 115 TB are not proven. | Changed | D06: the beta publishes a measured limit; 3 million waits for v1.0 |
| No frozen fixture of today's schema (catalog 9, database 2), and nothing makes the next change add one. | Open | `store.go:971` (schema 9), `catalogdb.go:58` (database schema 2); `testdata/frozen` has JSON 8 and database 1 only. CONTRIBUTING.md says a schema change adds one |
| `resolveDataDir` looks only for `catalog.json`, so a data folder with only `catalog.db` can lose to an old folder. | Open (read, low) | `main.go:353` |
| The catalog is not encrypted, and it lists every file name, including the names that private media hide. So do its backups and exports. Media sidecars carry drive notes in plain text. | Open (by design) | Plan around it: keep the data folder private. |
| A restored file's time that cannot be set is ignored without a word (for example before 1980 on FAT). | Not checked | `tarpkg.go` |

## 6. Drives and media

| Hazard | Mark | Where |
|---|---|---|
| A drive identity reported through a USB bridge is only a note; nothing treats it as weaker. Nothing detects two drives that report one serial. | Open (read) | `deviceid.go` |
| A spanned write has no free-space check. | Open (read) | `span.go`; a check was written in [#65](https://github.com/nathansottung/obelisk/pull/65), which stays open |
| No check of real free space before a burn or a tape write. | Changed | A single write checks free space (`writer.go:418`) and skips the check if it cannot be read; spans and burns do not check |
| Two tests run on exFAT in CI (keep older version, durable publish); package verify, restore and the keystores are not run there. | Open | Two tests run on exFAT: the mirror keep test and the durable publish test (`ci.yml:332`, `:347`) |

## 7. Process

| Hazard | Mark | Where |
|---|---|---|
| Agents were told to merge when CI is green. The ruling is that agents never merge. | Fixed | [#75](https://github.com/nathansottung/obelisk/pull/75): `CLAUDE.md` points to `AGENTS.md`, whose step 4 leaves merging to the owner |
| Releases are unsigned; the two public pre-releases (v0.9.0, v0.9.1) predate the safety work. | Open | KNOWN_ISSUES.md lists release signing |
| README.md:484 and :545 overstate the read-back (see section 1). This is an accuracy fault, not a wording-rule fault. | Open | |
| No support bundle (one export with versions, settings, logs and recent jobs, with paths and secrets removed), and no throughput history over time. | Open | Reporting over data Obelisk already has, except the throughput samples |
