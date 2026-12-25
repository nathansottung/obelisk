# Keeping a backup current (the weekly ritual)

Your first backup is a snapshot in time. But you keep working — new shoots land, edits happen, projects grow. **Keeping a backup current** means topping it up with just what's new, without re-copying everything. Obelisk makes this a short ritual you can do weekly. Mirror backups made this way are not yet a reliable recovery copy, so keep your originals and see [Known issues](../KNOWN_ISSUES.md) before you rely on one.

The good news up front: **you never have to think about "full vs. incremental" backups.** Old backup tools make you schedule a slow "full" backup now and then, with faster "incrementals" in between, and pray the chain stays intact. Obelisk doesn't work that way. It tracks **every file individually** — so it can work out, file by file, what the catalog says is already backed up. "Back up changes" copies the difference, as of your last scan. There's no chain to break, but there is a step to remember: rescan first.

Some words you'll see:

- **Delta** = the difference — the files that are new or changed since what's already backed up.
- **Volume** = one physical drive, tape, or disc you back up onto.
- **Mirror** = plain-file copies you can browse with any file manager (the default for drives).
- **Session** = one "back up changes" run, recorded in your history.

---

## The weekly steps

1. **Rescan first.** On the **Archives** tab, choose **Rescan & compare** for the archive, wait for it to finish, and look at any files it could not read. The preview below is worked out from the **last scan**, not from the folders as they are now, so a file you added or edited since then will not show up until you rescan.
2. Plug in the drive you rotate your backups onto, and wait for it to mount.
3. Click **Back up changes…** on the archive you're keeping current.
4. Choose **what to back up** (see the two options below). Pick the destination volume — or register a new one right there.
5. Read the preview: it shows **how many files, how many gigabytes, a per-type breakdown, and whether it fits** on the drive. Nothing has moved yet.
6. Click **Back up changes**. Each file is copied and then read back and checked against its fingerprint, then recorded as a verified copy. The read-back may be answered from the computer's memory on some systems (see the README). Then check the drive against your source list before you rely on it.

Do it weekly (or whenever you've done a batch of work). Before you rely on the result, check that the files on the drive match your source list.

---

## The two choices, in plain terms

When you click **Back up changes**, you pick one of two things to copy:

- **"Everything not yet on this volume."** Copies the files this particular drive doesn't already hold — new files and changed ones. A file is also skipped when the drive already holds the same bytes under another name or folder, and a file you edited after it was backed up may not be copied again; see [Known issues](../KNOWN_ISSUES.md). It is the everyday choice, but it does not guarantee that a rotated drive matches your originals.

- **"Everything not fully protected."** Copies the files that haven't yet met your safety goal (their **profile** — how many copies, on how many kinds of media, how many offsite). Use this when your aim is to **raise overall protection** — for example, making a second or third copy of everything that's still short.

Either way, the preview shows what Obelisk plans to copy, judged from the last scan, before you commit.

---

## If a run is interrupted

If a run is interrupted — the drive is unplugged, the power blips, you cancel it — rescan the archive and run **Back up changes** again. Then check the destination against the source list before you rely on it. Mirror backups made this way are not yet a reliable recovery copy; see [Known issues](../KNOWN_ISSUES.md).

---

## Where drives land — and mirrors vs. packages

The output follows the destination:

- **Drives (the default): plain-file mirrors.** Your files land in their normal folder structure. You can browse or restore them with any file manager — no Obelisk, no key, no unpack step. Each drive also carries a refreshed inventory sidecar describing what's on it.
- **Tape or optical: packages.** Obelisk plans the delta into media-sized packages, which you then build and write from the **Packages** tab (each write records a verified copy). Tape and disc can't be browsed like a folder, so sealed packages are the right shape for them.

---

## Your backup history

Every run is recorded as a named **session** — for example, *"Incremental to ARCH-03 — 214 files, 8.1 GB, 2026-07-09."* Open **Backup history…** on the archive to see them, newest first. These sessions also teach the **Home** screen to recognize your rotation: a drive you keep backing up shows up as *"looks like periodic backups of &lt;Archive&gt;"* — no configuration needed.

## If something looks off

- **"Nothing new to back up."** followed by a warning. The only files this drive still lacks are now links, or are below one, so they are left out. The warning names them and says what to do.
- **"No files to copy, judged from the last scan."** The catalog lists nothing in scope that this drive lacks. That is only as current as your last scan, so run **Rescan & compare** and look again if you have worked on the files since.
- **"Too big."** The delta may not fit on the destination's free space. This count includes files that are already there, as after an interrupted run, so you can still start it: Obelisk reads the drive first, and copies nothing if the rest does not fit. Otherwise free some room, use a larger drive, or narrow the scope with **Limit to specific folders**.
- **The preview shows more than you expected.** If you modified a lot of files (or a re-edit touched many sidecars), they all count as "changed." Check the **Rescan & compare** view to see exactly what differs.
