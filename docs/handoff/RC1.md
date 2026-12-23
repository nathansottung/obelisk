# Obelisk: handoff to the first release candidate

*Written 11:32 PM EST, December 22, 2026, against `main` @ `4d8b26f` (tag `v0.9.2-beta.1`).*
*For Claude Code sessions working toward the release candidate. Repo: github.com/nathansottung/obelisk.*

*Added to the repo on December 23, 2026. Section 1, the opening prompt, is left out. Since this was written, step 0 wording ([#127](https://github.com/nathansottung/obelisk/pull/127)) and B2, copy credit by content ([#128](https://github.com/nathansottung/obelisk/pull/128)), have merged. #128 credits a copy to every file in the archive whose current hash and size its listing holds.*

**Goal: a release candidate that reliably backs up to, checks, and restores from hard drives, flash drives and optical discs, unencrypted, on Windows.**

---

## 2. What the release candidate must do

**In:** Windows 10/11 x64. Internal and USB hard drives and SSDs (NTFS, exFAT). Flash drives (exFAT; FAT32 up to its 4 GB file limit). BD-R 25 GB, and DVD-R if a drive is to hand. Packages (tar + par2) and mirrors. Verify, repair, find a file with the drive unplugged, restore, and restore by hand.

**Out:** encryption, tape, Docker, Mac as the writing machine, BD-R 50/100 unless tested, spanning one file across discs, schedules, cloud. They may stay in the app, but the release notes and the screens must call them not ready.

**Reliable means:**

1. No screen credits a copy that isn't there, isn't on that medium, or holds other bytes.
2. Any failure says what happened, on Home, and leaves the older copies as they were.
3. A person can get one file, or everything, back on a second PC, with Obelisk or with only `par2` and `tar`.
4. Every claim in the release notes names a real device and a date.

**This changes the build order.** D120 puts tape (M4) next, with Blu-ray as a proposal inside it. Nathan asked on December 22 for hard drives, flash and optical first. It is recorded as D124. Tape and encryption follow the release candidate.

---

## 3. Rules that hold throughout

From `AGENTS.md`, `docs/CONTRIBUTING.md` and Nathan's rulings. Read those files; this is the short form.

- **Never** merge, tag or push to main. Nathan merges, with a merge commit, once CI is green.
- Failing test first, then the fix. Both catalog engines (default, and `OBELISK_CATALOG_ENGINE=json`), then the known-failure gate.
- One full suite at a time. CI takes about 45 minutes.
- Fresh review for every PR. Fix every High and Medium. Post Lows to issue #6.
- Update `docs/STATUS.md` in the same PR, and `docs/KNOWN_ISSUES.md` for each fix.
- Work on `C:` and temp folders only. Never touch a NAS, mapped drive or external drive unless Nathan says so. Leave the drive labeled DOGFOOD alone: its package is damaged on purpose.
- Never delete user data. Sources are read-only. Removal needs a typed **Delete**, and replacing needs a typed **Overwrite**.
- What goes on media must restore by hand with `par2`, `gpg` and `tar`. No compression.
- Never edit or rebuild `testdata/frozen`. A schema change adds a new fixture made by the old code.
- Never say "safe to format" or "safe to delete". Say how many copies exist and when they were checked.
- Words on screen: short and plain. ✓ and ✗ are the only pictographs. A warning says what happened, why it matters, and one thing to do.
- `ui/index.html` stays one plain JavaScript file with no build step.
- No accounts, ever. The app sends nothing out.
- Public commits, PRs and docs: no private review IDs, no local folder paths, no file names from real shoots.
- Give Nathan one-line PowerShell commands. Multi-line pastes have scrambled before.

**About the code pointers below:** the findings come from running the release build. Causes marked **Read** come from reading the source, which was not built or changed. Check each one before you fix it.

---

## 4. Where things stand

**Proven on a Windows laptop, December 20:** scan, build, write to an exFAT flash drive, find a file with the drive unplugged, full restore. 105 files matched. A 4 KB hole in the tar was found by Verify and repaired on a copy.

**Proven in the December 22 run** (Linux release build, virtual drives): 387 files restored exactly, one file restored alone, a 16 KB hole caught, a restore onto the source refused, a killed write given no credit, a full drive failed cleanly with no credit.

**Never done on real hardware:** any disc, a restore on a second PC, a pulled drive, NTFS on USB, anything on Mac or Linux.

**Unmerged branches worth reading before you write new code.** Most start from the old base `dd271ca`, so expect conflicts. Port the ideas and tests; check first whether main already has them.

| Branch | Why it matters here |
|---|---|
| `fix/back-up-changes` | Commit `acc50e0` refuses a mirror onto a drive known to be another one. This is half of B1 |
| `obk-p003-span-capacity` (#65) | Free-space check before a spanned write. Small: 3 files |
| `fix/adopt-check` | Credits an adopted copy only when its bytes are proven |
| `fix/parity-credit` | Makes lost repair files again |
| `wip/mirror-repair` | Backs up again a mirrored file whose copy failed; contained in `fix/back-up-changes` |
| `feat/key-ready` (#45) | Encryption. Leave it |

---

## 5. Blockers

Fix all of these before a release candidate. **Seen** = watched happening in the release build. **Read** = found in the code. **Reported** = from other people's reports.

### B1. A copy is credited to a drive it isn't on

**Seen, four ways:**

| Test | Result |
|---|---|
| Drive "Elements A" unmounted; write to its old path | Copy went to the system disk; recorded as verified on Elements A |
| A plain folder on the system disk, volume Elements A | Same |
| A folder on drive "Passport B", volume Elements A | Recorded as verified on Elements A |
| Protection count after these | "2/3 copies, offsite ok". Only one real drive held a good copy |

The first case also showed "This is the same disk as your original files", but the write button still worked. **Back up changes** with the drive absent said "Already current".

**Cause (read):**
- `resolveVolume` in `main.go` (about line 568) registers a new volume from the Write window without its drive identity. `POST /api/volumes` does record it, through `resolveVolumeIdentity`, when given a `mount_path`.
- The package write in `writer.go` (about line 403) reads the serial and partition of the target into `prior`, but I found no comparison with the chosen volume.

**Fix:**
1. Record serial and partition ID when a volume is registered from Write, Back up changes or Mirror.
2. Before any byte is written, compare the target with the volume. Known and different: refuse, and name both drives. Known and same: go on.
3. Unknown (a bridge that hides the serial): ask, once per run, and mark the copy's drive as unconfirmed.
4. A removable volume whose path now resolves to the system or source disk: refuse. Say "Elements A isn't plugged in."
5. Fill in identity for old volumes the next time a known copy ID is read on them. Never guess.
6. Pick the volume from the drive, not the other way round: once a drive is chosen, preselect its volume.

**Tests:** absent drive; swapped drive on the same letter; two volumes on one disk; hidden serial; a volume from before the fix. Run each for package write, mirror, back up changes and burn.
**Windows matters most:** drive letters get reused. Test E: as drive one, then E: as drive two.

### B2. Copy credit follows the path, not the content

**Seen:** an edited file kept "2/3 copies" when its new version had one. A renamed file showed "no backup" when its bytes were verified elsewhere. The edited half is S.0 in `docs/BUILD-PLAN.md`.

**Cause (read):** `fileCopiesLocked` in `store_chunks.go` keys credit by `FileID`. A file record belongs to a path, so an edit keeps the ID and a rename gets a new one.

**Fix:** credit a file for a copy only when the hash and size in that copy's listing match the file's current hash and size. Give the credit to any file in the archive with that hash. Keep old versions restorable and shown as old versions.

**Watch for:** listings that store the hash only where it differs from the file (SQLite slice S5, `docs/STATUS.md`). Reading "no hash stored" as "same as the file now" would bring the bug straight back. Check empty files, duplicate files, and speed at 150,000 files.

### B3. Discs: a good burn is marked failed, and stays failed

**Seen:** with the suggested command, which ends in `-eject`, the job failed with "burned disc unreadable". The page then said "That disc was not burned." and, below it, "All discs burned ✓", at 0 of 1. Fifteen seconds later the same disc was readable and complete. **Verify a medium…** read it, found it good, and gave it 0 credit. **Retry failed discs** asks for a new blank.

**Cause (read):** in `burner.go`, `BurnNextOn` calls `findPayload(mount, c)` straight after the burner exits. There is no wait, and no way to tell "can't see a disc" from "read it and it's wrong". `recordBurnCopy(false, false)` then marks the copy failed under "(unregistered)". The UI text is in `vBurn`.

**Fix:**
1. Split the result: **burn failed**, **burned, not read back yet**, **read back and wrong**, **verified**. Only the third is a bad disc.
2. After a burn, wait for the disc to come back (up to a few minutes, with "Close the tray to check this disc"). Then read its `COPY-ID.txt` and hash it.
3. Add **Check this disc** for a disc in the second state. It must be able to earn credit.
4. Keep the volume the user named. A disc that wasn't read back should be recorded on that volume, unverified.
5. "All discs burned ✓" only when every disc is DONE.
6. Drop `-eject` from the default, or eject only after the check.

**Watch for:** the drive may show the old contents until the disc is reloaded. The copy ID check already guards this; keep it. Don't trust ImgBurn's own verify as proof.

### B4. A plan made during a scan packs part of the archive

**Seen:** planned while the scan ran. The package held 75 of 388 files, with no warning. Home did show the other 313 as having no backup.

**Cause (read):** `POST /api/plan` in `main.go` has no check for a scan running on that archive.

**Fix:** refuse to plan, build, mirror or back up changes while a scan or rescan of that archive runs. Use the existing `claimWork`. Also warn when the last scan did not finish, and show "75 of 388 files" on every plan.

### B5. Disc names and sizes on Windows

| Problem | Evidence | Fix |
|---|---|---|
| The xorriso default writes Rock Ridge names and no Joliet. The plain names become `DISC_TEST_C0001_TAR_VOL000_.PAR`, so `RESTORE.txt` and Obelisk can't find the files on Windows | **Seen** in the disc image; not yet on a Windows PC | Add `-joliet on`. **Seen:** the image then lists every name in full |
| xorriso refuses a label over 32 characters, exit code 5 | **Seen** | Make a short, unique `{LABEL}` for the disc; keep the full name in the files |
| A full BD-R package is one tar of about 20 GB. The suggested ImgBurn command sets no file system | **Reported:** ImgBurn asks to switch to UDF for files over 4 GB, which would hang the job | Set `/FILESYSTEM` to a UDF choice. `burnargs.go` already allows it. Choose the exact value from a real burn |
| `docs/INTERNAL-TEST.md` burns a 0.15 GB package, so it can never catch the size problem | **Read** | Add a disc with a package over 20 GB |

Recommend **ImgBurn as the Windows default**. xorriso is awkward to get on Windows.

---

## 6. Must fix, after the blockers

| ID | Problem | Where | Done when |
|---|---|---|---|
| M1 | New files found by a rescan have no role or capture date. Searching Originals found 0 of 5 new RAW files | `drift.go`, the `UpsertFileErr` call; compare `ScanFolder` in `pipeline.go` | Rescan and first scan give the same record. Old records are filled in (`BackfillFileMedia` exists) |
| M2 | Failed and interrupted jobs never reach Home, and Guided mode hides Jobs | `home.go` never reads jobs | Home shows them first, with Try again, until dealt with |
| M3 | Two copy goals: Home said 3, Packages said 2 | `required_copies` in `config.go`; profiles in `profiles.go` | One goal, from the profile |
| M4 | Every rescan reads every byte: 386 MB for no changes | `drift.go` sends every path to `parallelHash` | Unchanged size and time means no read. A separate **Full check** reads everything. Say on screen which one ran |
| M5 | No Stop. No Try again. A dead page keeps saying RUNNING | jobs in `main.go`, `store.go`; `ui/index.html` | Stop leaves no credit and cleans its own temp folder. The page says when it lost contact, then recovers |
| M6 | A cut-off write leaves a hidden `.obelisk-stage` folder on the drive (128 MB in the test) | `leftovers.go` looks only in Obelisk's own folders | Listed when that drive is next seen, removable with a typed Delete |
| M7 | The PC can sleep during a long write or burn (**read**, from the December audit) | none yet | Windows stays awake while a job runs (`SetThreadExecutionState`), and only then |
| M8 | "decrypt round-trip" on an unencrypted package | `pipeline.go`, about line 1644 | Shows "not encrypted". Keep the stored field readable |
| M9 | "Recognized backups" praised a drive with 6 of 393 files and a failed copy | `home.go`, `ContainPct` | Says "6 of 393 files"; silent when a copy there has failed |
| M10 | Skipped files aren't mentioned; the job stores them in `problems` | jobs view | "387 files recorded, 1 skipped", with the reason |
| M11 | Dates cut from UTC | `slice(0,10)` across `ui/index.html` | One helper, local time |
| M12 | The drive picked in Plan is asked for again in Write, as a typed path | Plan and Write windows | Carried through, with label and kind filled in |
| M13 | On the Restore page the filled button is **Write to volume…** | `vChunks(…, true)` | **Restore** is the only main button. Search results have one too |
| M14 | A disc package's main button is **Write to volume…**, and Guided mode hides Burn | Packages page, `NAV_GROUPS` | Disc packages say **Burn…**, and Burn shows once discs are chosen in setup |
| M15 | A plain first launch quits with a configuration error; double-clicking `obelisk.exe` does the same | `main.go`, about line 108 | A computer with no data folder opens the welcome page. A folder that existed and is gone still refuses |
| M16 | Home card for an archive with changes splits in two | nested links in the Home archive card | One card |
| M17 | Sizes only in GB: a 200 KB photo reads 0.00 GB | `GB()` in `ui/index.html`; `homeBytes` does it right | Unit fits the size |
| M18 | The same deliberate delete or rename returns on every rescan | the Drift page | "I meant to do that" records it (D121) |
| M19 | A link to a file can stop a package building (**read**, from the December audit) | `tarpkg.go` | Skipped and named at scan, or stored. Never a build that fails late |

**Can wait past the release candidate:** the 6-page menu, the new Home, Protect a folder as one flow, schedules, alerts, installers, the Linux lock on `/` (`acquireDestLease` in `destpolicy_linux.go`), phone layout. The UI/UX review document, which is not in the repo, covers them. If B1, M12, M13 and M15 are done well, the first run is already much shorter.

---

## 7. Order of work

Each line is one PR unless it grows. Lines in the same step can run in parallel in separate worktrees; they touch different files, except that most touch `ui/index.html`, so land those one by one.

| Step | PRs | Why here |
|---|---|---|
| 0 | Known issues, this handoff, stale docs | Public honesty first; the build is already out |
| 1 | B1 · then B2 | Everything else is judged by copy credit, so it must be right |
| 2 | B4 · M1 · M8 with M11, M16 and M17 | Small and separate |
| 3 | B3 · then B5 | Same files; states first, then commands |
| 4 | M2 with M5 · M6 · M7 | One idea: a job that fails is seen and can be tried again |
| 5 | M3 · M4 · M9 with M10 · M18 · M19 | Truth and speed for daily use |
| 6 | M12 with M14 · M13 · M15 | First run and restore |
| 7 | Hardware runs, section 10. Fix what they find | No release candidate without them |
| 8 | Release notes, checklist, version. Nathan tags | |

**Start the first real burn early,** right after step 3, on a throwaway package. A disc is where the surprises are.

---

## 8. Decisions for Nathan

Suggested answers, **not rulings**, except rows marked Ruled. Ask before building on one that changes a ruling.

| # | Question | Blocks | Suggested |
|---|---|---|---|
| 1 | Hard drive, flash and optical before tape? | the ledger | Ruled: D124 |
| 2 | Name of the build? v1.0.0 is tied to the tape drill and the public launch | step 8 | `v0.10.0-rc.1` |
| 3 | When the drive can't be identified, ask or refuse? | B1 | Ruled: D125. Ask once per run, and show the copy as "drive not confirmed" |
| 4 | Does the original count toward 3-2-1? Today the default wants 3 copies besides it, on 2 kinds of media | M3 | Count it while its last scan is recent and clean |
| 5 | Should two kinds of media be required by default? A user with only hard drives can never pass | M3 | No. Two separate devices by default; keep the strict profile |
| 6 | Can a rescan trust size and time? A change that keeps both would wait for the Full check | M4 | Yes, with the Full check dated on screen |
| 7 | ImgBurn as the Windows default burner? It is free but closed source; the discs it makes are standard | B5 | Yes |
| 8 | Packages or plain files by default on hard drives? | later | Leave as it is for the release candidate |

---

## 9. Stale or conflicting text to fix in PR 0

- `RELEASE-NOTES-0.9.2.md` section 3 says a read-back may come from the system's cache. Section "What changed" of the same file says #116 fixed that where the system allows. Make them agree.
- `docs/BUILD-PLAN.md` still lists 1.4, S.3 and S.5 as open. #116 and #117 look like they cover them. Check, then update.
- `README.md` says "re-verify it on a schedule". Nothing runs on a schedule.
- `docs/handoff/PAUSE-2026-12.md` was written before the last merges and the tag.
- The handbook's disc chapter and the README give the xorriso command from B5. Change them with B5, not before.
- Record the new build order in `docs/DECISIONS.md` once Nathan confirms it.

---

## 10. Proof on real hardware

CI can't show any of this. **Test data only, and media with nothing on it that matters.** Nathan runs these; Claude writes the steps with one-line commands and records results in `docs/DOGFOOD.md`, with device, date and build.

**Media:** one USB hard drive (NTFS), one USB hard drive or SSD (exFAT), one flash drive (exFAT), one flash drive (FAT32), three or more blank BD-Rs. Two Windows PCs.

| # | Test | HDD NTFS | HDD exFAT | Flash exFAT | Flash FAT32 | BD-R |
|---|---|---|---|---|---|---|
| 1 | Write a package, unplug, plug in, Verify passes | [ ] | [ ] | [ ] | [ ] | [ ] |
| 2 | Package over 20 GB (FAT32: refused before copying) | [ ] | [ ] | [ ] | [ ] | [ ] |
| 3 | Find a file with the medium unplugged | [ ] | [ ] | [ ] | [ ] | [ ] |
| 4 | Restore one file, then everything, on PC 2; hashes match | [ ] | [ ] | [ ] | [ ] | [ ] |
| 5 | Restore by hand on PC 2 from `RESTORE.txt` alone | [ ] | [ ] | [ ] | [ ] | [ ] |
| 6 | Damage a copy of the package; it is caught and repaired | [ ] | [ ] | [ ] | [ ] | [ ] |
| 7 | Pull the drive mid-write (disc: cancel or fail a burn) | [ ] | [ ] | [ ] | [ ] | [ ] |
| 8 | Pull the drive right after COMPLETED, then Verify | [ ] | [ ] | [ ] | [ ] | n/a |
| 9 | Swap two drives so each gets the other's letter; write | [ ] | [ ] | [ ] | [ ] | n/a |
| 10 | Write with the chosen drive unplugged | [ ] | [ ] | [ ] | [ ] | no disc in |
| 11 | Nearly full medium: refused before copying | [ ] | [ ] | [ ] | [ ] | [ ] |
| 12 | Names with accents, Japanese, spaces, long paths | [ ] | [ ] | [ ] | [ ] | [ ] |
| 13 | Let the laptop try to sleep mid-write | [ ] | [ ] | [ ] | [ ] | [ ] |
| 14 | Mirror, edit, rename, delete, back up changes | [ ] | [ ] | [ ] | [ ] | n/a |

For discs, also: eject and reload before the check; a disc from the wrong package in the drive; read the disc on a Mac if one is handy.

**The full pilot:** a real archive Nathan chose, read from one of its backup drives, to BD-R. It already has other backups. First ask its size, which PC has the burner, and the disc size. Leave staging room for one disc at a time.

### Ready to tag when

- [ ] B1 to B5 and M1 to M19 are fixed, or moved out by Nathan with a line in Known Issues.
- [ ] Every box above is ticked, or marked n/a with a reason.
- [ ] In every failure test, no copy was credited that wasn't there.
- [ ] Someone who hasn't seen the code restored from a disc and a flash drive with `RESTORE.txt` only.
- [ ] Both engines pass in CI on Linux and Windows, with no known failures.
- [ ] The largest archive actually tested is stated in the release notes.
- [ ] An upgrade from a v0.9.2-beta.1 data folder keeps every record. Copies that B1 can't confirm lose credit with a reason, not silently.
- [ ] The hardware runs used the release zip, not a local build.

---

## 11. How to reproduce the findings

**Wrong drive (B1).** Register two volumes. Write a package to a folder on drive two, but choose volume one. Then unplug drive one and write to its old path.

**Edit and rename (B2).** Scan, build, write, verify on two drives. Edit one file, rename another, then **Rescan & compare**. Search for both.

**Rescan role (M1).** Add five `.NEF` files after the first scan. **Rescan & compare**. Search with role Originals.

**Scan race (B4).** Start a scan of a large folder and plan straight away.

**Disc states (B3) without a burner.** The Linux build runs whatever program named `xorriso` is first on `PATH`. A stand-in like this gives real images and a tray delay. Use it in the system temp folder of a cloud or Linux session, never beside a real burner:

```bash
#!/bin/bash
# Test stand-in for xorriso: writes a real ISO, then "loads the tray" after 15 s.
src=""; vol=DISC
while [ $# -gt 0 ]; do case "$1" in -map) src="$2"; shift 2;; -volid) vol="$2"; shift 2;; *) shift;; esac; done
W="$HOME/burn-test"; mkdir -p "$W/optical"; rm -f "$W/disc.iso"; find "$W/optical" -mindepth 1 -delete
/usr/bin/xorriso -outdev "stdio:$W/disc.iso" -volid "$vol" -blank as_needed -map "$src" / -commit >/dev/null 2>&1 || exit 5
( sleep 15; /usr/bin/xorriso -indev "stdio:$W/disc.iso" -osirrox on -extract / "$W/optical"; chmod -R u+w "$W/optical" ) >/dev/null 2>&1 &
exit 0
```

Set the verify folder to `burn-test/optical`. Remove the `sleep` to see the passing case. For CI, make the same three states a Go test by replacing `runBurnProgram`, as `burncmd_test.go` already does.

**Names on the disc (B5).** `isoinfo -l -i disc.iso` lists what Windows would see without Joliet; `isoinfo -J -l -i disc.iso` lists the Joliet names.

---

## 12. What this handoff does not know

- Nothing here was seen on Windows. Reproduce each blocker there first. B1 may behave better where drives report a serial, and worse where letters are reused.
- exFAT and FAT32 were not tested in this run; the system used couldn't mount them. CI covers two exFAT tests, and one Windows laptop run covers one flash drive.
- No real disc has been burned. Windows' handling of a 20 GB file on each disc format is unproven.
- Line numbers are from `4d8b26f` and will move.
- Whether a file bigger than one disc can be planned for discs was not checked. The plan must refuse it clearly or say it isn't supported.

## 13. When you finish a session

Update `docs/STATUS.md`, `docs/KNOWN_ISSUES.md` and `docs/RUNLOG.md`. Write `docs/handoff/` notes from `TEMPLATE.md`. Report what is merged, what is waiting on Nathan, what failed, and the next single prompt.

## Sources

- The repo at `4d8b26f`: `AGENTS.md`, `docs/BUILD-PLAN.md`, `docs/DECISIONS.md`, `docs/KNOWN_ISSUES.md`, `docs/DOGFOOD.md`, `docs/review/`, `docs/scope/`.
- The UI/UX review and plan, December 22, 2026 (not in the repo).
- ImgBurn and files over 4 GB: https://forum.imgburn.com/topic/20256-automatically-change-file-system
