# Troubleshooting

This page lists the small snags people hit, in plain language. Each entry has three parts: **Symptom** (what you see), **Why** (what is really going on), and **Fix** (what to do). None of these problems put your original files at risk — Obelisk only ever reads your originals, never changes or deletes them, and never sends anything over the internet.

A couple of words used below:

- A **"tool"** here means one of the three free helper programs Obelisk relies on: **tar** (packs files together), **gpg** (encrypts and decrypts), and **par2** (makes and uses repair data).
- The **"status lamp"** is the small indicator at the bottom-left that tells you if the app is ready.
- A **"staging folder"** is the temporary scratch workspace where the app builds one package at a time.
- A **"source root" / "source folder"** is a folder you told Obelisk to back up. The app refuses to **write** anything into these, so your originals are never at risk.

---

## Setup

**Symptom:** The status lamp says **"setup needed — see Settings."**
**Why:** tar or par2 is not installed on your computer (gpg too, if you use encryption), so the app is not fully ready.
**Fix:** Open the **Settings** tab — it shows per-computer hints for installing each tool. On **Windows**, `tar` already ships with Windows 10 and later; get `gpg` from **Gpg4win**; get `par2` with `choco install par2cmdline`. On a **Mac**, use Homebrew: `brew install gnupg` and `brew install par2`. On **Linux**, use your package manager (for example `apt install par2 gnupg tar`). After installing, click around Settings and confirm each tool shows **"found."**

**Symptom:** The **Settings** page or another screen seems slow the very first time you open it.
**Why:** The app is checking your backup tools for the first time.
**Fix:** Nothing — just wait a moment. It is fast every time after that.

---

## Building and writing

**Symptom:** Building an encrypted package stops with **"refusing to encrypt: need 2 keystores."**
**Why:** Encryption is only allowed once you have at least **two** keystores (two copies of your secret), so a single lost keystore can never wipe out your data.
**Fix:** Add a second keystore path in **Settings**, ideally on a different device (like a USB stick). Or, if you do not need encryption, turn encryption off for this package.

**Symptom:** A whole package shows **FAILED** (a red rail).
**Why:** The build or the staging step failed partway through.
**Fix:** Open the **Jobs** tab and read the error. The two most common causes are (1) not enough staging space — in **Settings**, point the staging folder at a bigger, faster drive — or (2) a missing tool — fix it as in the Setup section above.

**Symptom:** Building refuses with **"not enough space"** (or will not start).
**Why:** Your staging folder's drive is too small or too full. Staging only needs room for **one** package at a time, but it does need that much.
**Fix:** In **Settings**, point the staging folder at a bigger, faster drive with plenty of free space.

**Symptom:** A write, Mirror, Back up changes, Overwrite or Re-write stops with **"<volume> isn't plugged in"**, or says the folder is on a different drive than the volume you chose.
**Why:** Before writing, Obelisk compares the drive behind the folder with the drive recorded for the volume. They differ, so a copy written there would be recorded on the wrong drive. Nothing was written.
**Fix:** Plug in the volume's drive and choose a folder on it, or choose the volume that belongs to the folder.

**Symptom:** Obelisk asks about a drive it **"can't tell"**, or a copy shows **drive not confirmed**.
**Why:** Obelisk cannot show that the copy is on the volume's drive: the drive reports no serial number, the volume has none on record (copies made by older versions), or two drives report the same identity. The copy is kept and counts as a copy, but not as offsite or a second kind of media until the drive is confirmed.
**Fix:** For packages: plug in the drive, open **Packages**, choose **Verify a medium…** and pick the folder that holds the package folders. For a mirror, or if the label stays: open the volume, choose **Detect drive identity…** and pick a folder on the drive, then check the copy: **Re-verify mirror…** (level B) for a mirror, **Verify a medium…** for a package. If you are asked while writing, go on only if you are sure it is the right drive.

- A drive with a partition ID and no serial number is recorded only when every copy on the volume is found on it at its recorded place: give it the drive letter or mount path it had.
- A spanned set keeps the label. A check does not remove it; writing the whole set again does, and Obelisk does that only after **Refill staging**, offered when staging is missing or damaged. If the package's staging is intact, there is currently no way to remove the label.
- A drive with neither a serial number nor a partition ID keeps the label.

**Symptom:** The volume is recorded as the **wrong drive**, so the right one is refused.
**Why:** A check can record the drive it read the copies on. If another drive was plugged in when you went on, that one is on record.
**Fix:** Plug in the right drive, open the volume, choose **Detect drive identity…** and pick a folder on it. Obelisk names both drives and asks before replacing, also when it can't tell whether they are one drive. After a replacement every mirror on the volume, and any copy not found on the drive by its copy ID, shows **drive not confirmed**. Check them on the drive; a full (level B) check removes the label.

**Symptom:** Adopting, running a plan or burning stops because the folder is on the **system disk** or a **source disk**.
**Why:** A copy there is lost together with the originals, so Obelisk does not record it.
**Fix:** Choose a folder on the backup drive or disc.

**Symptom:** An error like **"refusing: <path> is inside a source root."**
**Why:** You pointed a **write** destination — staging, a backup target, or the recovery kit — at a folder that sits inside one of the folders you are backing up. The app never writes into your originals.
**Fix:** Choose a different folder that is **not** inside any of your scanned source folders.

---

## Media (drives, discs, tapes)

**Symptom:** A package **copy** shows red/failed after a write or a verify.
**Why:** The medium did not match its fingerprint — usually a bad drive, disc, or cable — so that copy cannot be trusted.
**Fix:** Use **"Re-write this copy"** to write a fresh copy to the same volume (the failed one is kept in your history for the record). Or write the copy to a different drive.

**Symptom:** A volume is **SEALED** and will not accept new writes.
**Why:** You finalized (sealed) that volume on purpose, which locks it against further writing.
**Fix:** Click **"Unseal…"** to allow writing again. Unsealing is logged, so there is always a record.

**Symptom:** A disc burn failed, or a disc came out as a **coaster** (unusable).
**Why:** The burn was interrupted. The burn queue automatically reset that disc to **pending**.
**Fix:** Re-burn onto a **fresh blank** disc. Also confirm the burn command is set correctly in **Settings**.

---

## Restoring

**Symptom:** A restore stops asking for a **passphrase**, and nothing you type works.
**Why:** The package is encrypted and needs the correct passphrase from a reachable keystore (or from a Recovery Kit QR card).
**Fix:** Plug in a keystore that holds that key and confirm it appears on the **Keys** tab, then try the restore again. See guide 09 for the Recovery Kit.

**Symptom:** A restore fails at the **"par2 verify"** stage.
**Why:** The medium is damaged, or the source path points at the wrong folder. par2 can only repair a limited amount of damage.
**Fix:** Re-check that the **Package folder** path points at the real package folder on the medium. If a drive is badly failing, restore from another copy of the same package on a different medium.

**Symptom:** A check says the **data matches**, but the **repair files (par2) are missing or damaged**.
**Why:** The packed files on that copy are right, and you can restore from it today. Its repair files are the part that fixes later damage, and they are not all there, so Obelisk does not count it as a verified copy.
**Fix:** The message ends with the step that fits. If the package is still in staging, click **Write to volume** on the **Packages** tab and make a new copy. You should now see a copy marked **verified**. If this is the only copy, and the package and its source files are gone, restore the files from it and back them up as a new package.

**Symptom:** A copy shows **"Warning: repair files not recorded"**.
**Why:** The copy was written before Obelisk kept a record of repair files, or you adopted it. It still counts as a copy. Obelisk does not check its repair files.
**Fix:** You do not have to do anything. If you want a copy with a record, click **Verify medium** on the package first. Go on only if the check says the data matches and the package still counts as verified. This matters most for a package you adopted with an older version, which did not check it. Then use **Write to volume** to make a new copy. If the package is no longer in staging, use **Refill staging** on this copy before you write. If the check says the copy is damaged, do not write from it: restore it, because its repair files may still repair the data.

**Symptom:** A write or burn stops because the **repair files (par2) in staging** are missing or damaged.
**Why:** A copy written without them could not be repaired later. The packed data in staging may still be good.
**Fix:** On the **Packages** tab, click **Make repair files again**. Obelisk checks the staged data first, then makes new files from it. Files that did not match are kept in a folder beside the package, named in the job's result. Then write the package.

**Symptom:** You are hunting for an **"import my catalog"** or **"rebuild"** button after losing your computer, and cannot find one.
**Why:** There isn't one — by design. Obelisk has no automatic catalog-import feature.
**Fix:** Rebuild your catalog by re-adopting your media instead: install Obelisk fresh, create an Archive with the same name, then on the **Volumes** tab use **"Adopt existing media"** on each backup drive. Or restore by hand with par2 → gpg → tar per the `RESTORE.txt` on each medium. See guide 08.
