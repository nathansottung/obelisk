# Discs, mirror drives, and adopting old drives

This guide covers three ways to keep copies that don't involve tape: burning discs, copying plain files to an external drive, and bringing a box of old drives into Obelisk. As always, the app only reads your source folders. It never changes, moves, or deletes your originals, and it never sends anything over the internet.

Some words you'll see:

- **Package** = one media-sized sealed unit the app makes (bundled files + repair data + a contents list + a plain-text restore guide). You unpack it to get your files back.
- **Mirror** = plain files copied straight to a drive. No sealing, no unpacking — you browse them with any file manager, like an ordinary folder.
- **Archive** = a body of work you keep together (for example, "Wedding Photos 2024").
- **Hash / fingerprint** = a short code made from a file's exact contents. Change one byte and it changes. This is how the app proves a copy matches the original.
- **Mount / mounted** = when a drive or disc shows up as a drive letter (like `E:\`) you can open.
- **Read-only** = the app only looks; it never writes to or changes the thing it is reading.

---

## Part A: Burning Blu-ray or DVD discs

Discs are handy for small, cheap, shelf-stable copies. Obelisk burns them from the **Burn** tab using a **burn queue** — a list of packages to burn, one disc each, all the same disc type.

### Step 1: Set up a burn command (one time)

Obelisk uses a separate burning program on your computer to actually write discs. You tell it which one to use, once.

1. Open the **Settings** tab.
2. Find the burn command setting and point it at your burning program. On the Settings page, click **Use the suggested command** to fill in the one for the computer Obelisk runs on, then change the drive to yours. Obelisk never changes a command you have saved.

   On Windows the suggestion is **ImgBurn**:

   ```
   "C:\Program Files (x86)\ImgBurn\ImgBurn.exe" /MODE BUILD /BUILDOUTPUTMODE DEVICE /BUILDINPUTMODE STANDARD /DEST E: /SRC "{SRC}" /VOLUMELABEL "{LABEL}" /FILESYSTEM "UDF" /UDFREVISION "2.50" /ROOTFOLDER YES /START /CLOSESUCCESS /NOIMAGEDETAILS
   ```

   The ImgBurn file system options (`/FILESYSTEM "UDF" /UDFREVISION "2.50" /ROOTFOLDER YES`) have not been tried on a real disc yet.

   Elsewhere it is **xorriso** (install it with `apt install xorriso` on Linux or `brew install xorriso` on macOS):

   ```
   xorriso -outdev /dev/sr0 -volid "{LABEL}" -blank as_needed -joliet on -map "{SRC}" / -commit
   ```

   `{SRC}` is the package's staged folder, and `{LABEL}` is the disc label: the package name, or a shorter one (A-Z, 0-9 and `_`) when the name is over 32 characters or not plain ASCII. The Burn tab shows it where it differs from the package name. Windows may show only its first 16 characters on a disc burned with xorriso (Joliet); files on the disc keep their full names, up to 64 characters. Obelisk fills both in for each disc.

   Other burners work too, such as **growisofs** on Linux. The burn command just needs to write the `{SRC}` folder to the disc and return success (exit code 0).

You should now see a burn command saved in Settings. Without this, the Burn tab has nothing to run.

### Step 2: Create a burn queue

1. Open the **Burn** tab.
2. Choose **Create burn queue…**.
3. Pick the **Archive** you want to burn.
4. Pick the **media kind**: Blu-ray or DVD.
5. Optionally give the queue a name so you can recognize it later.

You should now see a new queue with one square for each disc to burn. Each square is a package.

### Step 3: Burn the discs one at a time

1. Put a blank disc of the right type into your burner.
2. If the disc was used before, wait until its contents show in the verify folder (Settings) before you click. A blank disc shows nothing; that is fine. Take any other disc out. Click **Insert blank → Burn next disc**. A window asks which volume this disc is. Pick one, or give the disc a new volume of its own; discs with no volume of their own count as one copy, because Obelisk cannot tell them apart.
3. Wait. The **Jobs** tab shows the progress bar and speed. On Windows, Obelisk keeps the PC awake until the job ends, including while your burning program waits for your answer. It cannot stop a closed lid, your own choice of Sleep, or a flat battery. Plug a laptop in: on battery, some laptops sleep anyway. On Mac and Linux, set the computer not to sleep during a burn.
4. When the disc finishes, take it out and write on it, with a marker, the label the window showed: the volume's name, or the package name if you gave the disc no volume.
5. Insert the next blank and repeat until every square is done.

**Before you reuse a rewritable disc,** make sure it shows in the verify folder when you click Burn. Obelisk then sees which package it held and stops counting that copy. If the disc is not shown, Obelisk cannot know what it held: a copy of another package that was on it may still read as verified. Verify the other package before you rely on it.

The squares change colour so you always know where you are:

- **Green** = done and good.
- **Amber** = burning right now.
- **Red** = a problem: the burn failed, the disc was read and was wrong or could not be read whole, or it was not recorded. The text under the queue says which.
- **Grey** = not burned yet.
- **Amber outline** = burned, and not read back.

You should now see squares turn green one by one as you burn and label each disc.

### If a disc is burned but not read back

With a verify folder set, Obelisk waits a few minutes after the burn for the drive to show the disc again. If it asks you to close the tray, close it. If the disc still can't be read, the job says it **has not been read back**. It does not count as a copy yet, and it is not marked bad. Keep that disc.

To get it counted, put it in the drive and press **Check this disc** on the Burn tab. When all of it matches, it counts and its square turns green. If it does not match, the disc is marked failed. If the drive reports errors reading it, clean the disc or try another drive, then check it again; it is not burned again unless you ask with **Burn it again…**. If you named a new volume for the disc, the disc is recorded on it, not counted until it is checked, and **Check this disc** has it chosen for you. This holds too if Obelisk was closed while waiting for the disc, or if the disc could not be read whole. A burn that failed makes no new volume. If the disc is found bad, its new volume stays, empty; choose it from the list for the next disc.

While Obelisk is waiting for the drive, **Stop waiting** ends the wait and keeps the disc as not read back. A burn or check that reads a folder on the system disk, a source disk or another volume's drive counts nothing; set the burn verify folder in Settings to your disc drive.

### About reboots and coasters

A burn queue is tough. If the app or your PC restarts in the middle of a burn, the queue is still there when you come back. The disc that was burning resets to **pending** (grey). That half-burned disc may be a **coaster** (a ruined disc), so throw it away and burn that one onto a fresh blank. If the burner had already finished and Obelisk was only waiting to read the disc, keep it: it is listed as not read back.

### Optional: an extra armour layer for discs (dvdisaster ECC)

Discs die differently from drives. A scratch or a bad patch of dye kills a **run of neighbouring sectors** all at once — a kind of damage that a per-file repair can't always see coming. Every package already carries **par2** repair data, which protects the *contents* of the payload file. **dvdisaster** adds a second, different kind of armour: a layer of repair data computed across the disc's whole physical surface — every sector, not just the payload file — so even a scratch that wipes out a whole band of the disc at once can be healed.

This layer is **completely optional and never required to restore**. Your files come back from par2 + tar (+ gpg if encrypted) whether or not dvdisaster was ever used — the RESTORE.txt on every disc says this in plain words. dvdisaster is just belt-and-suspenders for the physical disc.

To turn it on:

1. Install **dvdisaster** (open source — `apt install dvdisaster` on Linux, `brew install dvdisaster` on macOS, or dvdisaster.jcea.es on Windows). Like the drive-health tool, if it isn't installed the feature simply hides, with an install hint in **Settings → External tools**.
2. In **Settings → Optical burning**, set **Disc-level ECC** to **RS02** or **RS03**.
3. Optionally tell it which optical drive to read (blank works when your burn command already names one, like `/dev/sr0`).

After each disc **verifies**, Obelisk reads it back and writes an error-correction file named `<package>.ecc`. Because that file is made *after* the disc is finished, it can't live on the disc it protects — so it either **rides onto the next disc in the set** (tick "Carry onto the next disc") or **stays in your staging folder**, your choice. Keep those `.ecc` files with your discs; if a disc later develops read errors, dvdisaster can use its `.ecc` to repair it.

---

## Part B: Mirror copies to a plain external drive

A **mirror** copies an archive's files onto an external drive as ordinary, browsable files. There is no sealing and no unpacking — you can open the drive on any computer with any file manager, even without Obelisk. This is the best choice for a drive you actually browse.

1. Open the **Archives** tab.
2. Choose **Mirror backup…**.
3. Pick the folders you want to copy. Every path box has a **Browse…** button.
4. Pick the target external drive as the destination.
5. Start the mirror and watch the **Jobs** tab for progress, MB/s, and ETA.

As it works, each file is copied and then **re-read and checked** against its fingerprint, so you know it matched what was written — not just that it copied. (On some systems the read-back may be answered from the computer's memory; the README says which.)

You should now see the job finish with every file copied and verified. Open the drive in your normal file manager and your files are right there as plain folders.

**Writing a package over an earlier copy.** A write never replaces what is already in the package's folder on the destination. It says what is there first: this build, intact (then **Verify it** instead), this build without all its repair files, a partial write from an earlier run, or other files. Only then does it offer **Overwrite…**, which lists exactly the files it would replace and runs only after you type **Overwrite**. The same holds for writing the next tape of a set onto a tape that holds another set.

**A mirror never destroys what is already on the drive.** A file already there with the same content is left alone. A different file at the same path (an older copy, or a file of your own) is first kept as an earlier version in `_obelisk-previous/<time of the run>/`, at the same path inside it, and only then is the new copy put in place. The job says how many files it kept and how much space they use, and names separately any that were not Obelisk's own earlier copies. **Kept versions use space on the drive until you remove them**: they are never removed on their own, never count as copies, and are removed only with **Remove kept versions…** and the typed word **Delete**. Before it starts, a mirror checks that the drive has room for the new copies and the kept versions, and stops if not.

---

## Part C: Adopting a box of old drives (Dock sessions)

Have a shelf of old external drives full of backups you made by hand over the years? The **Dock** tab brings them in, one drive at a time, and records which of your files they already hold. This is how you **adopt** existing plain-file backups without re-copying anything.

Dock is **read-only toward your source folders and toward the old drives' folders** — it looks and fingerprints, but it does not change your files. It does write one small inventory file onto each old drive so you have a record of what was found.

### Prerequisite: scan the original source first

Dock recognizes files by their **contents** (their fingerprints), not by name. To match the loose files on an old drive, Obelisk needs something to compare them against. So you must have already **scanned the original source folder into an Archive**. If you have not done that yet, do it first (see the earlier archive and scan steps). Without it, there is nothing to match against.

### Step 1: Start a Dock session

1. Open the **Dock** tab.
2. Start a new session.
3. Pick which **Archive** (or archives) to check the drives against.

You should now see the session waiting for a drive.

### Step 2: Plug in a drive and inventory it

1. Plug one old drive into your computer.
2. Within about 5 seconds it appears in the Dock session.
3. Click **Inventory this drive**.

Obelisk fingerprints every file on the drive and matches it **by content** against your archive. Because it matches by content, it still recognizes your files even if they were renamed or moved into different folders on that old drive. Every match is recorded as a verified copy, and a small inventory file is written onto the drive.

You should now see a **coverage bar** showing how much of the archive that drive covers, and each matched file recorded as a verified copy.

### Step 3: Repeat, re-verify, and export

1. Unplug that drive and plug in the next one. Repeat Step 2 for the whole box.
2. If you plug in a drive Obelisk has seen before, it offers **Re-verify…** instead of Inventory. Re-verify re-checks that the drive still holds good copies.
3. When you're done, use **Export report (.md)** to save a plain-text summary of what each drive holds.

You should now see rising coverage as you work through the box, and a saved report you can keep.

---

## How to know it worked

- **Discs:** every square in the burn queue is green, and each disc is labeled with a marker.
- **Mirror:** the Jobs tab job finished with every file copied and verified, and you can open the plain files on the drive in any file manager.
- **Dock:** the coverage bar rose as you inventoried drives, Obelisk recorded the matches as verified copies, and you exported a report.

## If something went wrong

- **The Burn tab won't burn.** Check that a burn command is set in Settings (Part A, Step 1). Without it, there's nothing to run.
- **A disc turned red (failed).** Read the text under the queue. If it offers **Check this disc**, check it first. Otherwise set that disc aside and use **Retry failed discs** to burn a new blank.
- **The app restarted mid-burn.** That's fine. The queue survived. The disc that was burning is now grey (pending); discard it and re-burn on a new blank. A disc that was already burned and was being read back is kept: see **If a disc is burned but not read back**.
- **Dock finds no matches on an old drive.** Almost always this means the original source was never scanned into an Archive, so there's nothing to compare against. Scan the source first (see the prerequisite), then run the Dock session again. Your files are safe either way — Dock only reads.
- **A drive doesn't appear in Dock.** Give it a few more seconds. Confirm it mounts (shows a drive letter) in your normal file manager first.
