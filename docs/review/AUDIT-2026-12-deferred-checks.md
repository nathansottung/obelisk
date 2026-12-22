# December 2026 audit: checks that need hardware

> **About this document**
> - **Written:** 2026-12-11, on main at `dd271ca`.
> - **From:** [PR #71](https://github.com/nathansottung/obelisk/pull/71).
> - **State today (checked 2026-12-21, main at `21338fd`):** none of these has been run. The audit machine had one internal disk, no external, optical or tape drive, no Docker, and no Linux or Mac. Use this list to plan the dogfood and tape milestones (M3, M4) and the internal test. **A skipped test is not a passed test.**
> - **Overruled or superseded:** the audit's Docker section was left out (see the note in [AUDIT-2026-12-hazards.md](AUDIT-2026-12-hazards.md)).

## A. Tests that skip without a real drive

| Test | What it proves | Needs |
| --- | --- | --- |
| `TestMirrorKeep_OnExFAT` | A mirror keeps the older version of a replaced file on a drive with no hard links | An exFAT volume. CI runs it on a throwaway virtual disk on every push. |
| `TestManual_FolderMountedDrive` | Obelisk reads a drive's disk and partition from the volume that holds a path, including a drive mounted in a folder | A USB drive mounted in an empty NTFS folder; steps in `docs/development/MANUAL_CHECK_FOLDER_MOUNT.md` |
| `TestVolumeHealth_SystemDisk` | A SMART reading of a real disk is recorded | `smartctl` installed; then a USB drive behind a bridge |

## B. The restore drill on real media

Build a public, a private and a spanned package; write it with the app; restore by hand with only par2, gpg and tar, following RESTORE.txt word for word; damage one block and repair it.

| Medium | What it proves that the folder drill did not |
| --- | --- |
| exFAT USB drive | Writes, renames and verify on a file system with no journal, no ACLs and coarse timestamps |
| NTFS USB drive through a dock | Drive identity through a USB bridge; a hidden or repeated serial; folder-ACL checks on a drive from another PC |
| Blu-ray (BD-R) | Burning, free-space reporting, the dvdisaster layer, reading back from the disc after ejecting; whether the default burn shows long and non-Latin names and files over 4 GiB on Windows |
| LTO tape through LTFS | Spanning across tapes, throughput (record MB/s), reading back after unload |
| Linux with GNU tar | The hand restore on the other main platform (CI already does this) |
| Someone else, from the printed key card | That RESTORE.txt is enough for a person who is not the builder |

## C. Hazards that need a real device

| Hazard | What to do |
| --- | --- |
| Power loss and USB pull | Pull the drive mid-publish and again just after the job says COMPLETED, with Windows write caching in both modes; check that the catalog does not credit a missing or short file |
| Sleep | Start a long write and let the laptop sleep; check what the job and the catalog say on wake |
| Drive identity | Show what Obelisk records for a bridge that hides or repeats serials, a multi-bay dock and a sector-cloned drive; a clone must not count as a second copy |
| Media near full | Fill a destination to within a few MB and write; the write should fail early and cleanly |
| False "verified" | Write to a fake-capacity stick and to a drive with bad sectors; see whether the write says verified |
| Put-away keystore drive ([#43](https://github.com/nathansottung/obelisk/issues/43)) | Unplug a keystore drive, plug it in under another letter, and check it is recognised by its stable disk ID |
| Windows | Restore onto an NTFS drive that carries another PC's ACLs; scan a OneDrive folder with online-only files; write while Defender scans |
| exFAT | Pull power during a rename; check timestamps restored from exFAT against the source |
| Time | Scan a FAT32 or exFAT drive written by a Mac or a camera in another time zone |
| Scale | Catalog, package and verify at NAS scale; the beta publishes a measured limit |

## D. Platforms

- **macOS:** builds for `darwin/amd64` and `darwin/arm64`, but D12 requires a destination guard, CI and real backup, verify and restore runs before it is qualified. Nothing has been run on a Mac.
- **Linux and Windows on arm64:** built, not run.
