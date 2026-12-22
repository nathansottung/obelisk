# December 2026 audit: restore drill

> **About this document**
> - **Written:** 2026-12-11, on main at `dd271ca`.
> - **From:** [PR #71](https://github.com/nathansottung/obelisk/pull/71).
> - **State today (checked 2026-12-21, main at `21338fd`):** the results are evidence for the release notes: public, private and spanned packages built by Obelisk restored byte for byte by hand on Windows. The drill wrote to folders on the C: drive of a laptop, not to a USB drive, disc or tape. CI repeats the hand restore on every push (`hand restore with GNU tar` on Linux, System32 `tar` on Windows). The drill on real media is in [AUDIT-2026-12-deferred-checks.md](AUDIT-2026-12-deferred-checks.md).
> - **Overruled or superseded:** nothing. Tool paths and the test-harness details were left out.

## Result

Windows 10, C: drive only. Tools: Windows `tar.exe` (bsdtar), par2cmdline 1.4.0, GnuPG 2.5.24.

| Package | Hand restore with RESTORE.txt | Byte-identical | Damage and repair |
| --- | --- | --- | --- |
| Public (plain) | par2 verify, tar -xf: passed | 5 of 5 files | one 512-byte block repaired |
| Private (encrypted, names hidden) | par2 verify, gpg -d, tar -xf: passed | 5 of 5 files | not repeated (same par2 path) |
| Spanned (plain, 3 segments plus a par2 medium) | `copy /b` rejoin, par2 verify, tar -xf: passed | 6 of 6 files, including a 300 KB random file | one 512-byte block repaired |

Every file name restored exactly, including `café.txt` and `日本語/写真.txt`, with Windows' own tar on that machine.

## What was checked

- The real app could not build a private package on a laptop with one disk, because it refuses two keystores on one physical disk. The three packages were built by Obelisk's own pipeline from a test harness, with two temp folders standing in for two devices. The harness was never added to the repository.
- On the private medium no source file name appeared in any file.
- Packet check of the encrypted payload: AES-256, iterated and salted key derivation with SHA-512, integrity protection (MDC), no compression packet.
- The passphrase was given on standard input, not typed at gpg's prompt. That is the one difference from the words of RESTORE.txt.
- Damage test: overwriting one 512-byte block repaired cleanly. Overwriting 11% of a package with 10% redundancy did not repair ("You need 13 more recovery blocks"); that is par2 working as designed.
- 7-Zip 26.06 extracted every name correctly where tar might refuse. Older 7-Zip (18.05, 19.00) is reported to ignore pax headers.

## Observations

- **Windows tar and non-Latin names.** RESTORE.txt tells the reader to use 7-Zip if tar refuses a name. Where that happens, "stock par2, gpg and tar" is not enough on Windows.
- **par2 block size on small packages is tiny** (8 bytes for a 9 KB package), so the par2 files were about 20 times the payload. Harmless at that size; the block size for large packages was not checked.
- **The spanned par2 set sits on one medium of its own.** Losing it removes all repair for the set.
- **Wording.** The spanned RESTORE.txt header says "SPANNED across 3 media" and then "tape-4-of-4" for the par2 medium (see R01, follow-up).
- **No command for the Integrity line.** RESTORE.txt gives the SHA-256 but not the command to compute it (`certutil -hashfile X SHA256` on Windows, `sha256sum X` elsewhere).
