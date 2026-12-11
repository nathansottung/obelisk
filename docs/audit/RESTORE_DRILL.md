# Restore drill — December 2026 audit (step 3)

Run 2026-12-11 on Windows 10 Pro 19045, laptop, C: drive only. Tools: System32 `tar.exe` (bsdtar), par2cmdline 1.4.0 (`C:\Tools\par2\par2.exe`), GnuPG 2.5.24 (`C:\Program Files\GnuPG\bin\gpg.exe`). Commit under test: main `dd271ca`.

## Result

| Package | Built by | Media written | Hand restore with RESTORE.txt | Byte-identical | Damage and repair |
| --- | --- | --- | --- | --- | --- |
| Public (plain) | Obelisk pipeline | 1 folder | ✓ par2 verify, tar -xf | ✓ 5 of 5 files | ✓ one 512-byte block repaired |
| Private (encrypted, hidden names) | Obelisk pipeline | 1 folder | ✓ par2 verify, gpg -d, tar -xf | ✓ 5 of 5 files | not repeated (same par2 path as public) |
| Spanned (plain, 3 segments + par2 medium) | Obelisk pipeline | 4 folders | ✓ copy /b rejoin, par2 verify, tar -xf | ✓ 6 of 6 files, incl. a 300 KB random file | ✓ one 512-byte block repaired |

Every file name restored exactly, including `café.txt` and `日本語/写真.txt`, with Windows' own tar on this machine.

## How the packages were built

The real app cannot build a private package on this laptop: it refuses two keystores on one physical disk (`keystore_rules.go:151`, "are on the same device"), and the laptop has one disk (Disk 0 holds both C: and D:; D: is off-limits to this audit). So all three packages were built by Obelisk's own pipeline (`App.BuildChunk`, `App.WriteChunk`, `App.SpanWriteNext`) from a small harness test, `TestAuditDrill`. The harness ran in a throwaway copy of `dd271ca` made with `git archive` under `%USERPROFILE%\obelisk-test-tmp2\drill-src`; it was never added to the repository. It uses the repo's own `newTestApp` (`payload_naming_test.go:46`), which places the two keystores in two temp folders treated as two devices. That is the only shortcut; the build, encryption, par2 and write code are the shipping code.

Command and output:

```
go test -count=1 -run '^TestAuditDrill$' -v .        (DRILL_OUT=%USERPROFILE%\obelisk-test-tmp2\drill)
--- PASS: TestAuditDrill (16.81s)
    --- PASS: TestAuditDrill/public (2.45s)
    --- PASS: TestAuditDrill/private (8.21s)
    --- PASS: TestAuditDrill/spanned (6.15s)
```

Source set per package: `hello.txt`, `sub/notes.txt`, `café.txt`, `日本語/写真.txt`, `deep/a/b/c/d.txt`; the spanned package adds `big.bin` (300,000 random bytes). par2 redundancy 10%.

## What each medium held

- Public: `DRILL-public.tar`, `.tar.par2`, `.tar.vol000+115.par2`, `DRILL-public.manifest.json`, `RESTORE.txt`, `COPY-ID.txt`, and BagIt files (`bagit.txt`, `bag-info.txt`, `manifest-sha256.txt`).
- Private: `DRILL-private.tar.gpg`, `.tar.gpg.par2`, `.tar.gpg.vol000+116.par2`, `DRILL-private.manifest.json.gpg`, `RESTORE.txt`, `COPY-ID.txt`. No BagIt files. No plain file name from the source appears in any file on the medium (searched for `hello.txt`, `café.txt`, `notes.txt`, `写真`: none found).
- Spanned: media 1–3 each hold one segment (`.seg001`–`.seg003`), the manifest, `RESTORE.txt` and `COPY-ID.txt`; medium 4 holds only the par2 set plus the same three files. The four `RESTORE.txt` copies are identical.
- No medium held an `OBELISK_SEAL`: the seal is written when a volume is finalized, which the drill did not do.

## The hand restores, step by step

Each medium's files were copied into an empty folder, then the commands in its `RESTORE.txt` were run in order, through `cmd`, with System32 tar first on PATH.

Public:
```
par2 verify DRILL-public.tar.par2   -> "All files are correct, repair is not required."  exit 0
tar -xf DRILL-public.tar            -> exit 0
payload SHA-256 b1e49cfb…68e1a4e    -> equals the RESTORE.txt "Integrity" line
```

Private:
```
par2 verify DRILL-private.tar.gpg.par2           -> all correct, exit 0
gpg -d -o DRILL-private.tar DRILL-private.tar.gpg -> "AES256.CFB encrypted data", exit 0
tar -xf DRILL-private.tar                        -> exit 0
ciphertext SHA-256 43c09087…6cc153, tar SHA-256 8437983b…f9541f -> both equal RESTORE.txt
gpg -d DRILL-private.manifest.json.gpg           -> decrypts (1,808 characters)
```
One deviation from the words of RESTORE.txt: a person types the passphrase at gpg's prompt; the drill gave it on stdin (`--batch --pinentry-mode loopback --passphrase-fd 0`) with a fresh, empty `--homedir`, as `hand_restore_test.go:93` does. The passphrase is a throwaway test key; it was never printed.

Packet check (`gpg --list-packets`): symmetric-key packet v4, cipher 9 (AES-256), S2K mode 3 (iterated and salted), hash 10 (SHA-512), count 65,011,712; then a tag-18 encrypted packet, version 1, MDC 2 (integrity-protected); then a literal data packet. No compression packet. This matches doctrine §4 ("Compression is always none") and the pinned settings.

Spanned:
```
copy /b DRILL-spanned.seg001+DRILL-spanned.seg002+DRILL-spanned.seg003 DRILL-spanned.tar -> "1 file(s) copied."
par2 verify DRILL-spanned.tar.par2 -> all correct, exit 0
tar -xf DRILL-spanned.tar          -> exit 0
payload SHA-256 21180f63…e6dc2     -> equals RESTORE.txt
```

## Damage and repair

1. Public, fair test: overwrote one 512-byte tar block (offset 1024) of a copy of `DRILL-public.tar` with random bytes. `par2 verify` reported "damaged. Found 1088 of 1152 data blocks … Repair is possible" (exit 1). `par2 repair` reported "Repair complete" (exit 0). The repaired file's SHA-256 equals the original. A second verify passed.
2. Spanned: overwrote 512 bytes at offset 150,000 of the rejoined `DRILL-spanned.tar`. Verify: "Found 1982 of 1986 data blocks … Repair is possible". Repair complete; hash equals the original.
3. Public, over-margin test (recorded for honesty): overwriting 1,024 bytes of the 9 KB payload (11%, above the 10% redundancy) could not be repaired: "You need 13 more recovery blocks". That is par2 working as designed, not a defect.

## Observations for the hazard list

- **Windows tar and non-Latin names.** Every RESTORE.txt says Windows' built-in tar refuses names outside the system code page and points to 7-Zip. On this machine bsdtar restored `日本語/写真.txt` correctly, so the refusal depends on the code page and Windows build. Where it happens, "stock par2, gpg and tar" is not enough on Windows and the user needs 7-Zip: a gap against doctrine §4 promise 2. `hand_restore_test.go:96-118` accepts that refusal as the only allowed failure. The fallback RESTORE.txt names was tested too: 7-Zip 26.06 (`7z x DRILL-public.tar`) extracted every file with its exact Unicode name and no stray pax files. Older 7-Zip (18.05, 19.00) is reported to ignore pax headers (DEPENDENCIES.md), and RESTORE.txt names no minimum version.
- **par2 block size on small packages is tiny**: 8 bytes for the 9 KB public package (1,152 blocks) and 156 bytes for the spanned one, so the par2 files are about 20 times the payload. Harmless at this size; the audit did not check the block size Obelisk picks for large packages (see HAZARDS.md, media size).
- **The spanned par2 set sits on one medium of its own** ("tape-4-of-4"). Losing that one medium removes all repair ability for the whole set, though the segments still restore if undamaged.
- **Wording:** the spanned RESTORE.txt header says "SPANNED across 3 media" and then "tape-4-of-4" for the par2 medium. The count is 3 data media plus 1 par2 medium; the header could say so.
- **No command for the Integrity line.** RESTORE.txt gives the SHA-256 but not the command to compute it (`certutil -hashfile X SHA256` on Windows, `sha256sum X` elsewhere). A stranger may skip that check.

## Not done here (see DEFERRED.md)

The same drill on real media: an exFAT USB drive, an NTFS USB drive through a dock, a Blu-ray disc, and an LTO tape through LTFS; a drill on Linux with GNU tar; a restore by someone other than the builder, from the printed key card.
