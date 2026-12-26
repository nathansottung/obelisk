# Deferred — what this audit could not prove here

This audit ran on a laptop with one internal disk (Disk 0: C: NTFS and D: exFAT, both partitions of the same NVMe), no external drive, no optical or tape drive, no Docker, and no Linux or Mac machine. The audit's rules allowed only C:. Everything below needs hardware or a platform the audit did not have. **A skipped test is not a passed test.**

Run every command from a clone of the repository, in PowerShell, with `TMP` and `TEMP` set to a test temp folder on C:, unless the item says otherwise.

## A. Tests in the suite that skip without a real drive

| Test | What it proves | Needs | Command to run it later |
| --- | --- | --- | --- |
| `TestMirrorKeep_OnExFAT` (`mirror_exfat_windows_test.go`) | A mirror keeps the older version of a replaced file on a drive with no hard links, by copying it aside first | An **exFAT** volume (a USB drive, or a VHDX as CI makes) | `$env:OBELISK_EXFAT_TEST_DIR='X:\'; $env:OBELISK_REQUIRE_EXFAT='1'; go test -count=1 -v -run '^TestMirrorKeep_OnExFAT$' .` CI runs this on a throwaway VHDX on every push (`.github/workflows/ci.yml`, "mirror keep test on exFAT (no skips)"). |
| `TestManual_FolderMountedDrive` (`deviceid_volume_windows_test.go:141`) | Obelisk reads a drive's disk and partition from the volume that holds a path, including a drive mounted in a folder and a junction that crosses to it | An **NTFS, exFAT or FAT32 USB drive** mounted in an empty NTFS folder | Steps in `docs/development/MANUAL_CHECK_FOLDER_MOUNT.md`: `$env:OBELISK_MANUAL_MOUNT='<mount folder>'; go test -count=1 -v -run '^TestManual_FolderMountedDrive$' .`, then again with `OBELISK_MANUAL_LINK` set to a junction |
| `TestVolumeHealth_SystemDisk` | A SMART reading of a real disk is recorded | `smartctl` installed (smartmontools); then a USB drive behind a bridge to see what the bridge hides | Install smartmontools, then `go test -count=1 -v -run '^TestVolumeHealth_SystemDisk$' .` |

The other 38 skips on the SQLite engine and the skips on the JSON engine need no drive: they belong to the other catalog engine, are Unix-only (POSIX permissions, a second Unix account), are GUI fixture generators, are a helper process, or are scale and performance gates that CI runs on Linux (`OBELISK_SCALE=1`, `OBELISK_PERF=1`). They are listed with their reasons in STEP2_RESULTS.md.

## B. The restore drill on real media (step 3, repeated on hardware)

The drill in RESTORE_DRILL.md wrote to folders on C:. Repeat it for each medium below: build a public, a private and a spanned package; write it with the app; restore by hand with only par2, gpg and tar, following RESTORE.txt word by word; damage one block of the payload and repair it with par2.

| Medium | What it proves that the folder drill did not | How |
| --- | --- | --- |
| **exFAT USB drive** | Writes, renames and verify on a filesystem with no journal, no ACLs and coarse timestamps | Format a spare USB drive exFAT; register it as a destination; write the three packages; restore on another PC |
| **NTFS USB drive through a dock** | Drive identity through a USB bridge; a hidden or repeated serial; folder-ACL checks on a drive from another PC | Use the dock Nathan owns; check the identity Obelisk records against the serial on the drive's label |
| **Blu-ray (BD-R)** | Burning, UDF free-space reporting, the dvdisaster ECC layer, reading back from the disc after ejecting | The Blu-ray pilot from vision §4: one real event folder through the full lifecycle, restored by hand from RESTORE.txt |
| **Blu-ray: the disc's file system** (raised in step 9) | The default burn command is xorriso with Rock Ridge and no Joliet (`optical.go:29`); RESTORE_RUNBOOK.md:94 says UDF. Whether Windows reads the names and a payload over 4 GiB from the default burn is untested | Burn the drill packages with the default command; read them back on Windows and on Linux |
| **LTO-8 tape through LTFS** | Spanning across tapes, tape throughput, LTFS behaviour, reading back after unload | The commissioned tape drill from vision §4; record MB/s for comparison with the 83 MB/s origin story |
| **Linux with GNU tar** | The hand restore on the other main platform | Restore the three drill packages on Linux; CI already does this on every push (`hand restore with GNU tar (no skips)`) |
| **A stranger, from the printed key card** | That RESTORE.txt is enough for someone who is not the builder | Hand a medium and the printed card to someone else; watch without helping |

## C. Hazards that need a real device (from HAZARDS.md)

| Hazard | What to do | Needs |
| --- | --- | --- |
| 3. Power loss and USB pull | Pull the drive mid-publish and again just after the job says COMPLETED, with Windows write caching "quick removal" and "better performance"; then check that the catalog does not credit a missing or short file | exFAT USB and NTFS USB drives |
| 3. Sleep | Start a long write and let the laptop sleep; check what the job and the catalog say on wake | The laptop on battery |
| 4. Drive identity | Show what Obelisk records for a bridge that hides or repeats serials, a multi-bay dock, and a sector-cloned drive; check that a clone is not counted as a second copy | A JMicron or ASMedia bridge, a dock, a cloned drive |
| 5. Media near full | Fill a destination to within a few MB and write; check that the write fails early and cleanly | exFAT and NTFS USB, a BD-R, an LTFS tape |
| 6. False "verified" | Write to a fake-capacity USB stick and to a drive with known bad sectors; see whether the write says VERIFIED (High 1 in HAZARDS.md predicts it can) | A fake-capacity stick; a failing drive |
| 8 / issue #43. Put-away keystore drive | Unplug a keystore drive, plug it in under another letter, and check that it is recognized by stable disk ID | Two USB drives for keystores |
| 10. Windows | Restore a package onto an NTFS USB drive that carries another PC's ACLs; scan a OneDrive folder with files online-only; write while Defender scans | NTFS USB drive, OneDrive, Defender |
| 11. exFAT | Pull power during a rename on exFAT; check timestamps restored from exFAT against the source | exFAT USB drive |
| 12. Time | Scan a FAT32 or exFAT drive written by a Mac or a camera in another time zone | A camera card or a Mac-written drive |
| 9. Scale | Catalog, package and verify at NAS scale; the beta publishes a measured limit (vision §4) | The TrueNAS (read-only) — only with Nathan's say-so |

## D. Docker

Docker Desktop is not installed on this laptop, so the image was not built or run. To run the check later:

```powershell
docker build -t obelisk:audit .
docker run --rm -d --name obelisk-audit -p 127.0.0.1:7821:7821 -e OBELISK_AUTH_TOKEN=<random test token> -v <test source>:/source:ro -v <test data>:/data obelisk:audit
```

Then check: sign-in with the token; `GET /api/health` returns 200 and `ok: true`; a scan of `/source` completes and the source is unchanged (hash it before and after); the container's `HEALTHCHECK` turns healthy; and `docker exec obelisk-audit id` shows which user it runs as (HAZARDS.md High 7 says root). Stop it with `docker stop obelisk-audit`.

## E. Platforms

- **macOS:** builds for `darwin/amd64` and `darwin/arm64` (step 2), but D12 requires a destination guard, CI and real backup, verify and restore runs before it is qualified. Nothing was run on a Mac.
- **Linux on arm64 and Windows on arm64:** built, not run.
