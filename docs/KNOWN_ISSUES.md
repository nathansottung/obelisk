# Known issues

## Status

Obelisk is pre-release. A full review in November 2026 found data-safety
problems. Do not trust it with your only copy of anything. v0.9.2-beta.1 is a
test build: use it on copies, and keep your originals and another backup.

Sign-in keeps out other accounts on the PC and web pages. It does not keep out
programs running under your own account, or an administrator.

Download links open with a normal click or a middle-click. "Save link as" does
not work.

## Found in v0.9.2-beta.1

v0.9.2-beta.1 is a test build. **Use it on copies, and keep your originals and another backup.**

The release build was run from first launch to restore, with faults added on purpose. Restore held up: all 387 test files came back byte for byte, and a damaged package was caught. But some screens claim more than is true, and discs are not ready. Here is what turned up, and what to do until each is fixed.

*How this was tested: the Linux x64 release build, in a browser, with made-up files and virtual drives. Windows, real drives and real discs were not part of this run. Item 7 is from the names in the disc image, and item 9 from ImgBurn users' reports; neither was seen on a Windows PC.*

### Check these before you trust a copy

**1. A copy can be recorded on the wrong drive.**
Fixed on main by [#132](https://github.com/nathansottung/obelisk/pull/132), after this build: before anything is written, Obelisk now compares the drive behind the folder with the volume you chose. A different drive is refused, and the message names both. Adopting, docking, running a plan and burning check too. A drive that cannot be told apart (no serial number, a volume registered without one, a cloned partition, or one serial on two volumes) is asked about; if you go on, the copy counts as a copy, but not as offsite or a second kind of media, and shows "drive not confirmed". Older copies on volumes with no drive on record get the same label on upgrade. To clear it, verify the copy on that drive, after **Detect drive identity…** on the volume where needed ([STATUS](STATUS.md#upgrade-notes) has the steps). A spanned set keeps the label until the whole set is written again. If the package's staging is intact, there is currently no way to remove the label. A check can record the wrong drive for a volume if you went on with another drive plugged in; **Detect drive identity…** replaces it after naming both, and every mirror on the volume then shows the label until it is checked again. Discs and tape are not compared with each other, but a folder on the system disk or a source disk is refused for them.
*In v0.9.2-beta.1:* Obelisk does not check that the drive you write to is the volume you picked. If the drive is unplugged, or the folder is on another disk, the copy goes where the path leads and still counts as verified on the volume you named. Two copies on one drive can count as two. Open the drive in your file manager before each write, and check that the new package folder is on it. If the write window says "This is the same disk as your original files", stop.

**2. An edited file can keep credit from its old version**, and **3. a renamed file can show "no backup" when it has one.**
Both are fixed on main by [#128](https://github.com/nathansottung/obelisk/pull/128), after this build: a copy now counts for a file only when it holds the file's current bytes.
*In v0.9.2-beta.1:* after a rescan, open **Review changes…** and back up everything marked "needs backup". Then check each edited file with SHA-256, as in [A file edited after it was backed up](#a-file-edited-after-it-was-backed-up): **Back up changes** can still skip it on this build. A renamed file is listed in **Review changes…** under Moved, with its old name; search for the old name to see its copies.

**4. Planning during a scan packs only part of the archive.**
The plan takes the files scanned so far and says nothing. In the test it packed 75 of 388. Home does list the rest as having no backup.
Fixed on main by [#136](https://github.com/nathansottung/obelisk/pull/136), after this build.
*In v0.9.2-beta.1:* wait until the scan says COMPLETED on Jobs, then plan.

### Discs (Blu-ray and DVD)

**Don't rely on disc backups yet.** No disc has been burned and restored on real hardware with this build. These turned up with a stand-in burner that wrote real disc images.

**5. A good disc can be marked "not burned".**
Fixed on main by [#137](https://github.com/nathansottung/obelisk/pull/137), after this build: a burn waits for the drive to show the disc, a disc that can't be read in that time is kept as **not read back**, and the suggested command no longer ejects. The Burn tab shows that state, with **Check this disc** to count it. A burn command you saved with `-eject` still ejects: take `-eject` out in Settings.
*In v0.9.2-beta.1:* the suggested xorriso command ejects the disc, and Obelisk tries to read it back at once, before the drive can load it again. The burn is then marked failed, and the page says "That disc was not burned", even when the disc is fine. Leaving `-eject` off the end of the burn command may help; it has not been tried on a real drive. Don't throw away a "failed" disc before you have looked at it.

**6. A disc marked failed can't be put right.**
Fixed on main by [#137](https://github.com/nathansottung/obelisk/pull/137), after this build: a disc that only could not be read is no longer marked failed, and one an earlier version marked failed for that reason has **Check this disc** on the Burn tab. **Verify a medium…** still gives such an old one no credit, so use the button, and use it before **Retry failed discs**, which burns a new blank.
*In v0.9.2-beta.1:* **Verify a medium…** can read the disc and find it good, but the copy still gets no credit, and **Retry failed discs** burns a new blank. There is no way round this. The files on the disc are still good to restore by hand, so keep it.

**7. Discs from the suggested xorriso command show changed names on Windows.**
Fixed on main by #142, after this build: the suggested command turns Joliet on, and Obelisk warns about a saved command that does not. A command you saved is not changed: use the suggested one in Settings. Not yet tried on a real disc.
*In v0.9.2-beta.1:* Windows does not read the kind of long names that command writes. `Name.tar.vol000+200.par2` becomes `NAME_TAR_VOL000_.PAR`, so the steps in `RESTORE.txt` don't match the disc.
*Until fixed:* add `-joliet on` before `-map`. Discs already burned can be read with their real names on Linux.

**8. Long package names stop xorriso.**
Fixed on main by #142, after this build: a package name over 32 characters, or not plain ASCII, gets a shorter disc label, which the Burn tab shows. Files on the disc keep their full names, up to 64 characters. Windows may show only the first 16 characters of a label on a disc burned with xorriso.
*In v0.9.2-beta.1:* a disc label may have at most 32 characters. A longer package name makes the burn fail before it starts.
*Until fixed:* use a short archive name.

**9. Big packages on discs are not proven on Windows.**
A full Blu-ray holds one file far larger than 4 GB. On main (#142, after this build) the suggested ImgBurn command chooses UDF, which allows this, but it has not been tried on a real disc, so this stays open. A command you saved is not changed.
*In v0.9.2-beta.1:* the suggested ImgBurn command does not choose a disc format that allows this, and ImgBurn may stop and ask.
*Until proven:* watch the first burn, and choose UDF if ImgBurn asks.

**A package split into parts can't be burned.** A file too big for one disc is split into parts, and only a write to drives or tapes handles that. On main (#142, after this build) Obelisk leaves such a package out of a burn queue and says so.
*In v0.9.2-beta.1:* the burn can end as verified, but the disc's `RESTORE.txt` does not match its files and it counts for nothing.
*Until fixed:* write the package to drives or tapes with **Write next segment** on the Packages page. For a disc, a file this size has to be planned for a larger disc from the start.

### Messages and searches that mislead

**10. Failed jobs don't show on Home.** In Guided view, Jobs is not in the menu either. *Until fixed:* switch to **Standard** and look at Jobs after each write.

**11. New files found by a rescan have no type or capture date.** Searching for Originals, or by date, can miss them.
Fixed on main by #141, after this build: a rescan records the same type, capture date and camera serial as a first scan. To fill in or correct files an earlier rescan recorded, plug the source in and run **Rescan & compare** once. A date in audio or video needs ffprobe; if ffprobe was missing or failed, scan the folder again once it works.
*In v0.9.2-beta.1:* search by name.

**12. Two copy goals.** Home uses your archive's profile (3 copies by default). Packages uses the number in Settings (2 by default). *Until fixed:* go by Home.

**13. An unencrypted package may say "decrypt round-trip".** Nothing was encrypted. The content check beside it is real.

**14. "Recognized backups" can praise a drive that holds only a few files,** or one with a failed copy. *Until fixed:* go by the Health list.

**15. Skipped files are not shown after a scan or a plan.** A scan skips links and files it cannot read, and a plan leaves out files that are now links. The results name them, but the pages show only counts. *Until fixed:* run **Rescan & compare**. Its list headed "Some files could not be read" names the links, each marked as a link, and the files that cannot be read, 200 entries at most.

**16. Dates are in UTC,** so an evening job can show tomorrow's date.

### Slow or awkward

**17. Every rescan reads every file in full.** On a large archive this can take a day or more.

**18. A running job can't be stopped or resumed.** If a write is cut off, the half copy gets no credit, but a hidden `.obelisk-stage` folder can stay on the drive.

**19. The first launch needs a flag.** On Windows, use `Start Obelisk.cmd`. On Linux and Mac, add `-init-config` the first time only.

**20. On Linux, another program can block writes.** The message says the destination "is busy". Wait and try again.

### Not ready

Encryption, tape, Mac as the writing machine, and Docker. See the [release notes](../RELEASE-NOTES-0.9.2.md).

### What comes next

The next goal is a release candidate that does three things well: hard drives, flash drives and discs. Items 1 and 5 to 9 come first. The plan is in [handoff/RC1.md](handoff/RC1.md).

### Reporting a problem

Say what you did, what you expected and what you saw, with your system and the version shown at the top left. **Leave out file names, folder paths and keys.**

## Fixed on main

- A copy is no longer recorded on a drive it isn't on: every request that records a copy compares the folder's drive with the volume you chose, refuses a different drive and names both, and asks when the drive cannot be identified (the copy then shows "drive not confirmed", and counts as a copy but not as offsite or a second kind of media until the drive is confirmed). Older copies that cannot be confirmed are labelled the same way on upgrade. A volume made while writing records its drive's serial and partition. Tested with made-up drive identities, not real drive-letter reuse on Windows ([#132](https://github.com/nathansottung/obelisk/pull/132)).
- Card Check no longer says a card is safe to format; it reports the number of verified copies and when they were last checked ([#25](https://github.com/nathansottung/obelisk/pull/25)).
- One Obelisk process now owns a data folder; a second is refused ([#26](https://github.com/nathansottung/obelisk/pull/26)).
- The local web interface now requires a signed-in session on every start ([#29](https://github.com/nathansottung/obelisk/pull/29)).
- Encrypted media no longer receive `filelist.txt` or a plain tar. Private media also keep every plain file list off the medium, and restore notes name only files on it ([#31](https://github.com/nathansottung/obelisk/pull/31)). Encrypted media with private media off still show file names in their manifest. Media already written are not changed. See below.
- Obelisk no longer removes or overwrites anything you own unless you type **Delete** or **Overwrite**. It removes on its own only files it made, inside its own folders ([#40](https://github.com/nathansottung/obelisk/pull/40)). See below for what changes in use.
- Key sync can no longer erase a key that was just made, and a crash during a key change no longer loses a key. Obelisk no longer writes an encrypted package to the drive that holds its key ([#42](https://github.com/nathansottung/obelisk/pull/42)). See below for what changes in use.
- A copy is recorded only after the drive confirms it, where the drive can be asked ([#72](https://github.com/nathansottung/obelisk/pull/72)). See below.
- The catalog can be recovered on a clean machine from an exported copy ([#74](https://github.com/nathansottung/obelisk/pull/74)). Settings, keys and job history are not in that export.
- A failed copy no longer counts as holding its files ([#80](https://github.com/nathansottung/obelisk/pull/80)), an adopted package counts as verified only when something proves it ([#81](https://github.com/nathansottung/obelisk/pull/81)), and a copy that lost its repair files is not counted ([#82](https://github.com/nathansottung/obelisk/pull/82)). Packages adopted before this keep their old mark until you run **Verify a medium…** on that drive. Loose files adopted from a folder still count from the hash taken that day. Repair files of adopted copies, and of copies written before #82, are not checked: these copies still count, with a warning.
- Every restore checks the data against its recorded hash ([#83](https://github.com/nathansottung/obelisk/pull/83)). One exception: a package adopted by an older version and never verified can still be restored when the hash differs. Unless its own records confirm the data, the job warns.
- An adopted package whose data is an empty build no longer passes Verify, and cannot be refilled or written ([#96](https://github.com/nathansottung/obelisk/pull/96)). An empty copy that nothing has read yet still counts until it is read.
- A copy counts for a file only when it holds the file's current bytes, whatever name it lists them under ([#128](https://github.com/nathansottung/obelisk/pull/128)). An edited file no longer keeps credit from the copy of its older version, and a renamed file keeps the copies that hold its bytes. **Back up changes** with **Everything not yet on this volume** now picks files by path: a file whose bytes are already on the drive under another name is copied to its own path. With **Everything not fully protected**, a renamed file, or a file whose bytes another copy already holds, counts as protected and is not copied to its own path. A file that is clearly gone from its source is skipped once the drive holds its bytes. The first run after the upgrade copies files that were wrongly skipped before. See [Upgrade notes](STATUS.md#upgrade-notes).
<<<<<<< HEAD
- An archive is no longer planned or copied while it is scanned ([#136](https://github.com/nathansottung/obelisk/pull/136)). Plan, build, mirror, **Back up changes**, compiling a saved plan and the structure export are refused until a scan or **Rescan & compare** of that archive ends, and a scan or rescan is refused until they end. A plan's answer now carries how many of the archive's files it holds, and a warning when the last scan of a folder did not finish or could not read some files. The pages show the count and the warnings after **Plan**, in the **Back up changes** preview, on a saved plan and on a finished job, and a clicked structure export refused for a scan says so on the page. Writing a package already built is not held.
=======
- An archive is no longer planned or copied while it is scanned ([#136](https://github.com/nathansottung/obelisk/pull/136)). Plan, build, mirror, **Back up changes**, compiling a saved plan and the structure export are refused until a scan or **Rescan & compare** of that archive ends, and a scan or rescan is refused until they end. A plan's answer now carries how many of the archive's files it holds, and a warning when the last scan of a folder did not finish or could not read some files. The pages do not show the count or the warning yet. Writing a package already built is not held.
- A file found or changed by **Rescan & compare** gets its type, capture date and camera serial read the same way as by a first scan, so searching by type or date finds it (#141). The next rescan fills in files an earlier rescan recorded, and corrects a date left from before an edit. For audio and video this needs ffprobe.
>>>>>>> fix/b5-disc-names

## Keys since PR #42

- **New first step before the first encrypted build: create the keystores.** An encrypted build now needs every keystore present and readable. It no longer creates missing keystore files, because a key may be issued only once it is in every keystore. Keystores are now created only by generating a key, and **the Keys page has no button for that yet**. On a new setup, encrypted builds refuse and name the missing keystore until that button is added. Setups whose keystores already exist are not affected. Plain builds are not affected.
- **A disconnected keystore blocks encrypted writes.** While any keystore is not connected, every encrypted build, write, span-write, refill and copy re-write refuses and asks you to reconnect it. This includes a keystore kept on a drive you store somewhere else. Obelisk cannot yet recognise that drive when it comes back, because Windows renumbers disks as drives are plugged in. Reconnect the keystore, or for a write of a package that is already built confirm **Write here anyway**, then check afterwards that its drive holds no package encrypted with its keys. A fix is tracked in [#43](https://github.com/nathansottung/obelisk/issues/43) and is required before the beta. A build has no such override yet: it refuses until every keystore is connected.
- **A key may not sit beside what it unlocks.** An encrypted package is not written to a drive that holds a keystore, or to a drive Obelisk cannot identify. Two partitions of one disk count as one drive. **Write here anyway** goes ahead and shows an **ACTION NEEDED** notice, also kept in the log, that says what to move or check. Plain packages are not checked.
- **Each keystore keeps its previous version.** A `keys.json.prev` file sits beside each keystore. It holds every key the keystore held before its last change, and Obelisk never removes it. Keep it with its keystore.
- **Sync reports differences.** When keystores disagree, sync keeps every key from all of them and names the keys each one lacked. It never picks one side.

## Removal and overwrite since PR #40

- **Leftovers are listed, not swept.** Files an earlier or interrupted run left in Obelisk's folders now stay until you remove them. Settings lists each under **Kept automatically, and left behind**, with its size and age.
- **Kept mirror versions use space.** When a mirror would replace a different file, it first keeps the old one under `_obelisk-previous/<time of the run>/` on that drive. These are never removed on their own and never count as copies. Remove them with **Remove kept versions…**.
- **Writing over an existing copy asks first.** If the package's folder on the destination already holds something, the write stops and says what it is, then offers **Verify it** or **Overwrite…**.
- **Exports get new names.** Each Recovery Kit, escrow bundle, BagIt export and app backup goes in a new folder named by when it was made, with an `EXPORT-INFO.txt`. Older ones are labelled superseded on the export screen and are never changed.
- **Escrow tool caches from before the upgrade.** A cached tool file whose hash no longer matches its pin cannot be refreshed, because Obelisk has no record of downloading it. Remove the file yourself to let it download again.
- **A leftover can be offered while a job is using it.** The list has no age floor yet, so a build or stage that is running now may appear. Do not remove anything from the list while a job runs.

## Check media written before PR #31

Media written before [#31](https://github.com/nathansottung/obelisk/pull/31) may hold plain file names or a plain tar, even if the package was encrypted or private media was on. A plain tar exposes file contents as well as names. The fix cannot change discs or tapes already written.

These checks only read the medium. Mount a tape through LTFS read-only. Replace `E:\` or `/path/to/medium` with the medium.

On Windows, in PowerShell:

```powershell
Get-ChildItem -LiteralPath E:\ -Recurse -File -Force | Where-Object { $_.Name -match '(\.manifest\.json|\.manifest\.hidden|^catalog_snapshot\.json|^INVENTORY\.md|^manifest-sha256\.txt|^tagmanifest-sha256\.txt|^bag-info\.txt|^filelist\.txt|\.tar)$' } | Select-Object -ExpandProperty FullName
```

On Linux or macOS:

```bash
find /path/to/medium -type f \( -name '*.manifest.json' -o -name '*.manifest.hidden' -o -name catalog_snapshot.json -o -name INVENTORY.md -o -name manifest-sha256.txt -o -name tagmanifest-sha256.txt -o -name bag-info.txt -o -name filelist.txt -o -name '*.tar' \) -print
```

Read the results for each package folder:

| Found | Meaning |
|---|---|
| `NAME.tar` beside `NAME.tar.gpg` | **Plain copy of the contents.** The encryption does not protect this medium. |
| `filelist.txt` | Plain file names. |
| `.NAME.manifest.hidden` | Plain file names, left by an older burn. |
| `catalog_snapshot.json` or `INVENTORY.md` in `OBELISK_SEAL`, `OBELISK_DOCK`, or an older `MNEMOSYNE_SEAL` or `MNEMOSYNE_DOCK` folder | Open the file. If a private package lists file names, they are exposed. A package showing `encrypted_file_list`, or "File names are encrypted", is clean. |
| `NAME.manifest.json`, `manifest-sha256.txt`, `tagmanifest-sha256.txt` or `bag-info.txt` beside `NAME.manifest.json.gpg` | Plain file names on a private medium. |
| `NAME.manifest.json` or the BagIt files with no `.gpg` manifest | Normal for a package that was not private. Its file names are readable. |
| `NAME.tar` with no `NAME.tar.gpg` | Normal for an unencrypted package. |

An older build may also have named an unencrypted payload `NAME.tar.gpg`. If `tar -tf NAME.tar.gpg` lists files, that payload is a plain tar.

If a medium exposes something it should not, keep it physically secure. It may be your only copy, so do not erase or destroy it yet. Files on write-once media cannot be removed, and Obelisk cannot rebuild a package that is already written. Make a clean copy by hand instead:

1. Confirm the payload is really encrypted. Run `tar -tf NAME.tar.gpg`, or `tar -tf NAME.seg001` for a spanned package. **If it lists any file, stop.** That payload is plain, so a copy of it would be too. It needs a new encrypted package made from the original files.
2. Copy only these files to a new medium: `NAME.tar.gpg` (or every tape's `NAME.segNNN`), every `NAME.tar.gpg*.par2` file (on a spanned set, these are on the last tape), and `RESTORE.txt`. A spanned package may need a new set of media. Put `RESTORE.txt` and the manifest on each one.
3. Copy the manifest. For a private package, copy `NAME.manifest.json.gpg`. For a package that was not private, `NAME.manifest.json` shows file names but holds the per-file hashes. Keep it unless the names must be hidden. Without it, the list is still inside the encrypted tar.
4. On the new medium, run `par2 verify NAME.tar.gpg.par2`. For a spanned package, first rejoin the segments in a temporary folder, as `RESTORE.txt` shows. On Windows, run its `copy /b` line in `cmd.exe`, not PowerShell.
5. Test the passphrase and the contents in `cmd.exe` or a Unix shell, without writing the plain tar to disk: `gpg -d NAME.tar.gpg | tar -tf -`
6. Label the new medium. Obelisk's catalog does not record this copy on its own.

Decide what to do with the old medium only after the new one verifies.

Older private media can also have a `RESTORE.txt` that names `NAME.manifest.json` when only `NAME.manifest.json.gpg` is there. Read the list with `gpg -d NAME.manifest.json.gpg`. Older spanned packages can show a garbled last segment name in `RESTORE.txt`. The rejoin commands in that file are still correct.

## Rebuilding a package that already has copies

Each copy now records its own key and hashes. A rebuild gives the package new ones and changes no existing copy, so older copies keep verifying and restoring in the app, and Obelisk no longer warns before a rebuild.

When a catalog is upgraded, each existing copy inherits its package's current key and hash. **One limit applies to a copy that an earlier version retired after an accepted rebuild.** It stays listed as superseded, and the key and hash it inherits may not be the ones it was written with. Restore such a copy by hand with `par2`, `gpg` and `tar`, using the key named in the `RESTORE.txt` on its medium. The old key is still in the keystore.

If staging is damaged or gone, **Refill staging** on a verified copy brings the package back from that copy after checking it against the copy's own hash. A copy that fails a check but can be repaired by its `par2` set shows as repairable.

## Copy ID file on new media

Each new write now puts a small `COPY-ID.txt` beside the package. It holds a format version and a random ID, and nothing else. It is not needed for a restore by hand. Obelisk uses it to tell copies apart, so a moved drive, a second copy of the same build and a retired copy are no longer confused.

**After the upgrade, every copy written before this change shows "not identified, verify to confirm" and no longer counts as protecting its package.** Its last-verified date is kept. Run a full check (Verify) of each medium to give its copies their credit back. Obelisk never writes an ID onto an existing medium. A package built before this change keeps its older `RESTORE.txt`, without the line about the file, until it is rebuilt.

**A spanned set written before this change cannot get its credit back by a check**, because Obelisk has no check for a whole spanned set. It stays "not identified" until the set is written again. It still restores, in the app and by hand. A check for a whole spanned set is tracked in [#38](https://github.com/nathansottung/obelisk/issues/38) and is required before tape is a qualified target.

If two media hold the same ID, for example after a drive was cloned, neither counts until you choose which one is the copy. Write a new copy to the other medium to give it its own ID.

## Pulling a drive or losing power during a write

Obelisk now records a copy only after the file and the folder entry that names it have been flushed to the drive. It asks the drive to write them. A drive or USB adapter that reports a write as done before it is done can still lose it.

When the drive does not confirm a file, nothing is recorded for it and the file stays where it is. Run the job again: a mirror, "back up changes" or a plan records the file once the drive confirms it. For a package, choose Overwrite or another folder.

On some drives Obelisk cannot ask whether the names of new files are stored, because the file system does not offer it or a folder's permissions refuse it. It still records the copies there. The job's row on the Jobs page and the log say what was not confirmed.

If Obelisk is stopped while it replaces a package copy, the copy it was replacing does not count until you write or verify it again. If it is stopped while a mirror or "back up changes" replaces older versions, the files it set out to replace do not count as backed up until you mirror the archive to the same folder again. "Back up changes" does it too, unless a source file changed again after the stop; it then says the file was not backed up and asks for a mirror. The older versions are still on the drive. If another archive is mirrored to that folder too, its replaced files stop counting in the same way, until you mirror that archive again.

**Mirror each archive to a folder of its own.** If you mirror several source folders together, and a later mirror from another archive replaces a file in one of their subfolders, Obelisk can miss that the older copy is gone and still count it. The reverse can happen as well: if a drive is now at another path or letter, replacing a file can stop a file with the same name and content in another folder from counting, though that copy is untouched. Run the mirror again to find and replace a copy that is gone. If another archive's file is in its place, that file is kept under `_obelisk-previous/` and stops counting, so mirror one of the two archives to a folder of its own. Run the mirror or "back up changes" again to count an untouched one.

**exFAT and FAT32 have no journal.** If an exFAT or FAT32 drive is pulled, or the power fails, during a write, the last file written can be lost or damaged, and the drive's folders can be left needing a repair. A file that was being written when the drive was pulled is not recorded as a copy. Run Verify on a drive that was pulled during a write before you rely on its copies (for a mirror of several folders, run the mirror again instead). NTFS keeps a journal and repairs its own folders after a power cut.

This has not yet been tested by pulling a real drive.

## Two files with the same path on a drive

Two files in an archive can need the same path on a drive, for example when two source folders have names that differ only in letter case. Neither is copied. "Back up changes" asks you to rename one, scan the archive and run again.

- **After a plain rename** it can take two runs, because the catalog still holds the old name during the first.
- **If you rename a file and also edit it before the scan**, the old name stays in the catalog. The other file is then still not copied, by "back up changes" or by a mirror, however often you run them. Make another copy of that file yourself until this is fixed.

## Checking a mirror of two or more folders

Verify of a mirror made from two or more source folders in one run fails even when nothing is damaged, because the check leaves out the folder names. **Its files then stop counting as backed up.** Do not run Verify on such a mirror. Mirror the archive to the same folder again instead: Obelisk compares the files already there, copies only what differs, and counts them again. A mirror of one folder is not affected.

## A file edited after it was backed up

Fixed on main by [#128](https://github.com/nathansottung/obelisk/pull/128), after v0.9.2-beta.1. In v0.9.2-beta.1 and earlier, a file you edit and scan again can still show as fully protected by the copy of its older version. **Back up changes** with **Everything not fully protected** can then skip it. **Everything not yet on this volume** is not a safe way round this: it also skips a file when the same bytes are already anywhere on that drive. On those builds, after a backup, compare the SHA-256 of the file on the drive with the SHA-256 of the file in your folder. Do not compare modified times: mirror copies do not keep them. On Windows, run `Get-FileHash -Algorithm SHA256 "E:\path\file"` in PowerShell for each; on Mac, `shasum -a 256 /path/file`; on Linux, `sha256sum /path/file`. If the two differ, the drive does not hold your latest version: keep the original, and copy that file to the drive again yourself, or back it up again with a build that has #128.

## Found while dogfooding, not fixed yet

- A file you deleted or renamed on purpose comes back in **Review changes…** after every rescan. There is no way yet to say you meant it.
- Sizes are shown only in GB, so a small file reads 0.00 GB.
- A package planned for one disc size can't be planned again for another: its files already belong to a package, and there is no button to remove one. Choose the disc size before you plan.
- Restoring from a damaged copy does not check for free space before it repairs, and does not say that it repaired.
- An earlier "verified" can still be shown after a later check of the copy failed. Go by the newest check.
- The Verify results do not say whether a damaged package can be repaired with its `par2` files. The copy's line in Archives does.

## Found by reading the code, not fixed yet

Each of these was found by reading the code, and none is fixed. The advice under each is what to do until it is.

- **A mirror of two folders can change layout when only one folder changed.** **Back up changes** adds the folder names to the paths only when files from more than one folder are in the run. A run where only one folder changed puts its files at the top of the destination folder, not under its folder name. There is no workaround yet. Rescan, and look at the drive after each run, and keep your originals.
- **An update to a mirror renews the check date of the whole mirror.** After **Back up changes**, the whole mirror shows as freshly verified, though only the files copied in that run were read. Run **Verify a medium…** at level B (Full) on the drive when you need to know it is all good. Point it at the exact folder the mirror was written to; from any other folder it does not check the mirror.
- **A read-back can be answered from the computer's memory.** After a write, Obelisk reads the copy back, but where the system does not allow a direct read the answer may come from memory, not the drive. Windows reads past the cache. macOS turns caching off for the file, which does not drop pages already cached. Linux only asks the kernel to drop the cache, and the kernel may decline. Where the file system refuses an uncached read, Obelisk reads normally, which the cache may answer, and the job note says which kind of read it was. A later **Verify** is a separate read of the drive.
- **A package folder missing from a drive is left out of Verify, not reported missing.** **Verify a medium…** only reports packages whose folder is on the drive. If a folder was deleted or moved, nothing says so. Compare the list of packages on the drive with the Packages tab.
- **The weekly preview uses the last scan.** **Back up changes** shows and copies what the catalog holds, not what is in your folders now. Run **Rescan & compare** first.
- **A package that has not been built can be offered as a restore source.** A file's version list names planned packages as holding its bytes, though nothing is written yet. Restore from a package that shows a verified copy on a volume.
- **Versions cannot restore from a plain mirror.** The version list can name a mirror as holding a file, but restoring a version needs a package. Copy the file back from the mirror by hand.
- **A restored folder cannot be packaged again unchanged.** A restore of a whole package leaves a file called `manifest-sha256.txt` at the top, which Obelisk makes itself and reserves for its own package list. Move that file out of the restored folder before you scan it.
- **Two partitions of one disk count as two copies.** Copies are counted by volume, and each partition is its own volume, so one disk can satisfy "two copies". Count your own disks, not the number shown.
- **A spanned set counts as offsite when only some of its parts are.** One tape or disc of the set at an offsite location is enough. Move every part of the set offsite before you rely on it.

## Being fixed

- "Recognized backups" that praise a drive holding a few files ([#144](https://github.com/nathansottung/obelisk/pull/144), a draft)
- Creating the first keystores from the Keys page, key backups, and recognising a put-away keystore drive
- Interrupted moves and upgrades
- What the screens claim about a damaged copy
- Recovery instructions
- A GPG signature on `SHA-256SUMS.txt` (release files and the image already carry GitHub build attestations)
