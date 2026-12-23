# Obelisk Restore Runbook

**Audience: anyone, decades from now, with no Obelisk installed.**

Every package on every medium carries this same information in its own
`RESTORE.txt` and manifest (`*.manifest.json`, or `*.manifest.json.gpg`
on private media). Obelisk is a convenience, never a
requirement — restoration depends on exactly three ubiquitous,
open-source, standardized programs:

| Step | Tool | Standard / longevity argument |
|------|------|-------------------------------|
| 1. Repair  | `par2` | Parchive 2.0 spec (2003), Reed–Solomon; par2cmdline is open source with many independent implementations |
| 2. Decrypt | `gpg`  | OpenPGP, RFC 4880/9580; AES-256 is a NIST FIPS-197 standard |
| 3. Extract | `tar`  | POSIX pax/ustar, IEEE 1003.1; readable by every Unix since the 1980s and Windows 10+ |

There is **no compression layer anywhere** — media files don't compress,
and removing the layer removes a future dependency. What tar extracts is
byte-identical to the originals.

## What a package looks like on the medium

```
PHOTOS-C0003/
  PHOTOS-C0003.tar.gpg            the data: a POSIX tar, AES-256 encrypted
  PHOTOS-C0003.tar.gpg.par2       parity index (over the CIPHERTEXT)
  PHOTOS-C0003.tar.gpg.vol*.par2  parity blocks (~10% redundancy)
  PHOTOS-C0003.manifest.json      full file list, sizes, hashes, key_ref
  RESTORE.txt                   these instructions, package-specific
```

Private media carry `PHOTOS-C0003.manifest.json.gpg` instead of the plaintext
manifest, so a lost medium shows no file names. Read it with the package's
passphrase:

```bash
gpg -d PHOTOS-C0003.manifest.json.gpg
```

Parity is computed over the *ciphertext* deliberately: a damaged medium
can be repaired **without any key present** — repair and custody of
secrets are independent problems.

## Before you start: work on a copy

Keep the original medium unchanged. Copy the whole package folder, repair files
(`*.par2`) included, to a healthy working drive, and run everything below on that
copy only: `par2 repair` rewrites the files it repairs. Extract into a separate,
empty folder. When it is done, compare the restored names and counts with the
manifest, and the hashes too if the manifest lists them, before you rely on the
result. The `RESTORE.txt` on every medium, including those this version writes, runs the
commands in the package's own folder; copy the package first and extract into an
empty folder anyway.

## The three commands

```bash
# 1. verify, and repair only if needed (no passphrase required)
par2 verify PHOTOS-C0003.tar.gpg.par2
par2 repair PHOTOS-C0003.tar.gpg.par2

# 2. decrypt (prompts for the passphrase of the key_ref in RESTORE.txt)
gpg -d -o PHOTOS-C0003.tar PHOTOS-C0003.tar.gpg

# 3. extract all, or one file
tar -xf PHOTOS-C0003.tar -C /path/to/empty/folder
tar -xf PHOTOS-C0003.tar -C /path/to/empty/folder "2025/Smith Wedding/highlights/0042.NEF"
```

Low disk space? Pipe instead of staging the tar:
`gpg -d PHOTOS-C0003.tar.gpg | tar -xf - -C /path/to/empty/folder`

Do not use a pipe, or `>` to a file, in Windows PowerShell 5.1: it turns the bytes
into text and corrupts the data. There, use `gpg -d -o NAME.tar NAME.tar.gpg` and
then `tar -xf NAME.tar -C <empty folder>`.

Names on Windows: a package made on Linux or macOS can hold `Photo.jpg` and `photo.jpg`, or names Windows reserves (`CON`, `PRN`, `AUX`, `NUL`, `COM1`-`COM9`, `LPT1`-`LPT9`), or names ending in a dot or a space. Windows tar, and any exFAT or NTFS drive, lets the second of two names that differ only in case overwrite the first, and fails on the reserved or odd names, partway through. Obelisk refuses such a restore before anything reaches the output folder and lists the names. By hand, extract on a Linux or macOS drive that tells case apart, or extract one member at a time and give it a new name.

## Where the keys are

Passphrases are **never** in the catalog database. They exist in:

1. **Keystore files** (`keystore.json`) — plain JSON, registered in at
   least two locations on different physical devices. Human-readable on
   purpose; protect the files, not the format.
2. **Printed QR cards** — one per key_ref (`GET /api/pipeline/keys/{ref}/qr`),
   payload `MNEMO1|<key_ref>|<passphrase>`. Print, label, fireproof box.

Losing every copy of a key means that package is cryptographically gone.
That is what AES-256 promises. This is why key generation *refuses to
run* unless two keystores are registered and in sync.

## Verifying without restoring

`RESTORE.txt` and the manifest record SHA-256 (or BLAKE3) hashes of both
the tar and the ciphertext. Any era's hashing tool can confirm medium
integrity without touching a key, using the hash in `RESTORE.txt`:

```bash
sha256sum PHOTOS-C0003.tar.gpg     # compare to "ciphertext" in RESTORE.txt
```

## Recovering the catalog on a clean machine

You don't need the catalog to restore a package: the three commands above are
enough. The catalog tells you which medium holds which file.

You need an **Export the portable catalog** JSON file and its SHA-256, which is
in the `.sha256` file beside it. An older export has no such file; see "The
SHA-256 does not match" below for how to get it. If you have an app backup (`obelisk-appbackup-*.tar`), use
that instead: it holds your settings too. Start Obelisk with
`-data /path/to/new-data -init-config` and choose **Restore from an app backup**.

The export is plain text and lists every file name and folder path in the
catalog. Keep it somewhere private.

**1. Check the export.** This installs nothing:

```sh
obelisk recover-catalog -from /path/to/obelisk-catalog.json -sha256 YOUR_EXPORT_SHA256 -check
```

It compares the SHA-256, then runs a first start on copies of the catalog in the
system's temporary folder, with each catalog engine, and removes the copies. An
export that passes will open.

Both commands read the whole catalog into memory, as the first start does. A
catalog of a million files (a 300 MB export) used about 5 GB of memory and took
about three minutes; the first start used almost as much. A smaller catalog needs
less, roughly in proportion. Allow free disk space of about four times the
export's size.

For a catalog that large, use a computer with at least 8 GB of memory and close
other programs first. If memory runs out, the command may just stop. Nothing is
lost: the export is only read. Use a computer with more memory, or restore
without the catalog: no package needs it.

**2. Recover it into a new data folder** on a local drive. The command makes the
folder, so it must not exist yet:

```sh
obelisk recover-catalog -from /path/to/obelisk-catalog.json -sha256 YOUR_EXPORT_SHA256 -data /path/to/new-data
```

It runs the same checks again. It also refuses a data folder that is inside, or
holds, a source folder listed in the catalog. Source drives don't need to be
connected. If it can't tell where a source folder is, because your account can't
read it, it says which one, and goes on only if the catalog recorded that folder
on another drive than the new data folder's. If it stops, do what the message
says: choose a data folder on another drive, when it offers that, or have an
administrator give your account access to that folder.

**3. Start Obelisk on it.** Use `-init-config` the first time only. Give `-data`
every time: without it, Obelisk looks in its usual folder and not in this one.

```sh
obelisk -data /path/to/new-data -init-config
```

**4. Put back what the catalog does not hold.** Your settings, your encryption
keys and the job history are not in the export, so Obelisk starts with default
settings:

- In **Settings**, set the staging folder and the keystore locations again, and
  check the paths to `par2`, `gpg` and `tar`.
- Put your own copies of the keystore files (`keystore.json`) in those
  locations. The export cannot bring back a lost key. A printed key card also
  works with the commands above.
- Connect a drive the catalog lists and restore one package as a test.

The catalog is as old as the export. Copies made after it are not listed.

### If it stops or refuses

| Exit code | Meaning |
|---|---|
| 0 | The catalog was recovered, or it passed the check. |
| 1 | It was refused, interrupted, or something failed. The message says why. |
| 2 | The command line is wrong. |

- **After a failure or Ctrl+C**, the command removes what it made, so you can
  run it again. If it could not remove something, it names it.
- **After a power cut or a killed process**, the new folder can be left without a
  catalog. Don't start Obelisk on it. Run the command again with another folder
  name, then delete the first folder. A check that was killed can leave a folder
  named `obelisk-check-` and a number in the temporary folder. It holds a copy of
  the catalog, so delete it too.
- **The SHA-256 does not match**: the file is incomplete, was changed, or is
  another export. Copy it again from where it was exported. If you have no
  recorded SHA-256, `sha256sum` (or `Get-FileHash` on Windows) gives the file's
  own. Using that still checks that the catalog opens, but it cannot tell
  you whether the file changed since the export.
- **A newer version wrote it**: use that version of Obelisk or a later one.
- **The catalog is damaged and a record "is empty", and you have no other
  export**: neither catalog engine can use it as it is. Copy the export, open the copy in
  a text editor, and delete the word `null` where that record should be, with one
  comma beside it if there is one. Then recover the copy. Its SHA-256 is a new
  one, so get it with `sha256sum` or `Get-FileHash`.
- **"This catalog will not open" for another reason, and you have no other
  export**: make a new,
  empty folder, copy the file into it under the name `catalog.json`, set the
  environment variable `OBELISK_CATALOG_ENGINE=json` for every start, and start Obelisk with
  `-data` and `-init-config` as above. That skips the catalog database and its
  stricter checks, so treat what it shows with care. If that start also refuses
  the catalog, open the file in a text editor: it still says which medium holds
  which file. Keep the export unchanged.

Keep the export and its SHA-256 where you can reach them when this computer is
gone.

## If Obelisk says the catalog is damaged

Your packages are not affected, and you can restore them without a catalog. The
message names the damaged file. Stop Obelisk first, and copy the damaged file to
another folder to keep it.

1. **A daily backup.** Look beside the damaged file for `catalog.db.bak-` or
   `catalog.json.bak-` and a date. Copy the newest one to another folder and rename
   that copy to the damaged file's name. For `catalog.db`, also move
   `catalog.db-wal`, `catalog.db-shm` and `catalog.db-journal` away if they are
   there: left behind, they can damage the copy. Then copy the renamed file over
   the damaged one. Check that the copy has exactly this name
   before you start. Without it, Obelisk can start a new, empty catalog. If the
   copy is refused too, try the one before it. Media written after the backup are
   not listed in it.
2. **An app backup or an export.** Use it in a new data folder, as in "Recovering
   the catalog on a clean machine" above.
3. **An older copy.** A file beside it named `catalog.json.pre-sqlite-` and a date is
   the catalog from before it moved to `catalog.db`. Copy it into a new, empty
   folder under the name `catalog.json`, and start Obelisk with `-data` and that
   folder and `-init-config`. Anything recorded since is not in it.
4. **None of these, and `catalog.json` has a record that "is empty".** Keep a copy of the
   file, open it in a text editor, and delete the word `null` where that record
   should be, with one comma beside it if there is one. Start Obelisk again.
5. **Nothing else works.** Keep the damaged file, and start Obelisk with
   `-data /path/to/new-data -init-config` for a new catalog. The `RESTORE.txt` with
   each package says how to restore it.

Use the catalog.json engine (`OBELISK_CATALOG_ENGINE=json`) only when the message
says so. It reads the same file, with the same damage.

## Media-specific notes

- **LTO/LTFS tape**: mount with any LTFS implementation (IBM Storage
  Archive, HPE StoreOpen, open-source `ltfs`); the package appears as a
  normal folder. LTFS is ISO/IEC 20919.
- **Hard drives**: plain filesystem; prefer widely-readable filesystems
  (exFAT/NTFS/ext4) and note the choice on the label.
- **Optical (BD-R)**: packages planned at 23/46/92 GB burn 1:1 onto
  25/50/100 GB discs; the disc filesystem (UDF) is ISO 13346.
