# Screenshots — capture these

These are the screenshots we would like to have. None of them exist yet, so
no page embeds them. When one is captured, commit it here and then add the
embed to the page that needs it.

| File | View | What to show |
|------|------|--------------|
| `home.png` | Home tab (default) | the pipeline-map strip (Catalog → Package → Write → Verify) with live counts, and the per-archive health table showing package-status stamps, protection, drift, and verify-due |
| `getting-started.png` | Home tab, empty catalog | the Getting Started checklist with a mix of ✓ done and numbered next-step buttons (run against a fresh `-data` dir) |
| `vault.png` | Archives tab | archives list, the file-search box with a result showing copies/volumes, and a drift badge |
| `packages.png` | Packages tab | a few packages across the lifecycle rail (PLANNED → STAGED → VERIFIED), build timings + copy tags visible |
| `volumes.png` | Volumes tab | registered volumes with barcode/location/last-verified, and one expanded showing its packages + files |
| `verify.png` | Packages / a package detail | verify history, an "under-protected (1 of 2 copies)" tag, and ring-buffer telemetry from a throttled write |

Optional extras worth having: `burn.png` (burn queue disc squares),
`recoverykit.png` (Settings/Keys → recovery kit warning), `settings.png`
(Preflight tool checks + LTFS row).

To grab them: run the binary (`obelisk -port 7821`), open
<http://127.0.0.1:7821>, and screenshot each tab. A throwaway `-data` dir with
a small sample archive makes for clean, representative shots.

## Handbook shots wanted

The handbook pages do not embed these yet. File names are what each page would use.

**handbook\00-what-is-this.md**

- `../img/00-home.png` — the app's Home screen on first open, showing the left-hand
  tabs and the "Getting started" checklist.

**handbook\01-install-and-first-run.md**

- `../img/01-download.png` — the Releases page with the Windows/Mac/Linux files.
- `../img/01-getting-started.png` — the Getting started checklist on first run.
- `../img/01-tools-found.png` — Settings with tar/gpg/par2 all showing "found."

**handbook\02-set-up-safely.md**

- `../img/02-staging-folder.png` — The Settings page with the staging folder path filled in.
- `../img/02-two-keystores.png` — The Keys tab showing two keystores listed as reachable.
- `../img/02-qr-card.png` — A printed QR key card (or the print preview of one).

**handbook\03-your-first-backup.md**

- `../img/03-create-archive.png` — The Archives tab with a new archive named Family Photos.
- `../img/03-scan-job.png` — The Jobs tab showing a scan job in progress.
- `../img/03-plan-packages.png` — The Plan packages dialog with a target size chosen.
- `../img/03-build-staged.png` — The Packages tab showing the lifecycle rail reaching STAGED.
- `../img/03-write-verify.png` — The Jobs tab showing MB/s and ETA during a write.
- `../img/03-restore-txt.png` — The package folder open on the drive, showing RESTORE.txt and the other files.

**handbook\04-the-3-2-1-setup.md**

- `../img/04-assign-profile.png` — The Protection tab assigning the 3-2-1 Standard profile.
- `../img/04-partial-status.png` — A file showing PARTIAL status with the "2/3 copies · kinds ok · 0/1 offsite" message.
- `../img/04-second-copy.png` — Writing the package to a second volume of a different kind.
- `../img/04-mark-offsite.png` — A volume's detail page with the Mark offsite button.

**handbook\05-tape.md**

- `../img/05-tape-settings.png` — Settings tab showing an LTFS tape detected.
- `../img/05-tape-plan.png` — Plan packages dialog with LTO-8/LTO-9 chosen as the target.
- `../img/05-tape-write.png` — Jobs tab with a tape write running, showing MB/s and ETA.
- `../img/05-tape-span.png` — Packages tab showing the "Write next segment →" button on a spanned package.

**handbook\06-discs-and-drives.md**

- `../img/06-discs-and-drives-burncmd.png` — Settings tab with the burn command configured.
- `../img/06-discs-and-drives-queue.png` — Create burn queue dialog with archive and media kind selected.
- `../img/06-discs-and-drives-squares.png` — Burn tab showing green/amber/red/grey disc squares.
- `../img/06-discs-and-drives-mirror.png` — Archives tab "Mirror backup…" dialog picking folders and a target drive.
- `../img/06-discs-and-drives-dock-start.png` — Dock tab starting a session and choosing archives.
- `../img/06-discs-and-drives-dock-ingest.png` — Dock session with a drive ready to inventory and a coverage bar.

**handbook\07-checking-on-your-archive.md**

- `../img/07-checking-on-your-archive-verify.png` — "Verify a medium…" dialog on the Packages tab with level B selected.
- `../img/07-checking-on-your-archive-drift.png` — "Rescan & compare" drift report showing unarchived/modified/missing/moved files.
- `../img/07-checking-on-your-archive-jobdetail.png` — a finished job's detail view with its Artifacts list and Show actions.
- `../img/07-checking-on-your-archive-explorer.png` — the Explorer with Validation colouring, greens and reds beside the breakdown panel.

**handbook\08-getting-files-back.md**

- `../img/08-restore-window.png` — The restore window with Package folder, Restore into, and the "Only these paths" box.
- `../img/08-jobs-restore.png` — The Jobs tab showing a restore running through par2, decrypt, extract.
- `../img/08-adopt-media.png` — The Volumes tab with the "Adopt existing media" button.
- `../img/08-restore-txt.png` — A `RESTORE.txt` file open in a plain text viewer.

**handbook\09-the-recovery-kit.md**

- `../img/09-keys-export.png` — The Keys tab with the Export Recovery Kit button.
- `../img/09-kit-contents.png` — The `obelisk-recovery-kit` folder open, showing its files and the `keys/` folder.
- `../img/09-qr-card.png` — One QR card image and its matching text card.

**handbook\10-where-your-data-lives.md**

- `../img/10-where-screen.png` — The "Where your data lives" screen, showing the writes table and the "never writes to" list.
- `../img/10-jobs-writes.png` — A running job on the Jobs tab with its "Writes:" line.

**handbook\11-keeping-a-backup-current.md**

- `../img/11-back-up-changes.png` — The "Back up changes" dialog with the two base choices and the live delta preview.
- `../img/11-backup-history.png` — The Backup history list on an archive.

**handbook\12-moving-to-a-new-computer.md**

- `../img/12-moving-backup-dialog.png` — the "Back up this app's records" dialog with a
  destination folder chosen and the keystore checkbox visible.
- `../img/12-moving-restore-firstrun.png` — the first-run "Start fresh / Restore from an
  app backup" chooser.
- `../img/12-moving-restore-summary.png` — the post-restore summary showing recovered
  counts and the "plug in any drive" next step.
