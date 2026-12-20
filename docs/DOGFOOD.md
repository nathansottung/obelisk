# Cross-device test: one drive, four devices

This is a hand test. You run it yourself, on four devices, to prove the plain
(unencrypted) core loop works across machines:

1. One spare drive is **written** on one machine.
2. The same drive is **read and restored** on the other three.
3. A damaged package is **repaired** with par2.
4. The files come back with **no Obelisk installed or running**, using only par2 and tar.

Encryption, tape and optical are not part of this test.

Every step has an expected result. If what you see differs, stop, mark the cell ✗ in
the table at the end, and write down what you saw (see "When something fails").

**How this guide was checked.** It was written against commit `dd271ca` and the
Windows steps were run on a Windows PC, driving the app's own web interface calls
instead of clicking, on small made-up files. The par2 damage and repair commands, the
hash compare commands and the hand restore were run exactly as written below, on
Windows. The macOS, Linux and Docker steps, and every button label, come from
reading the code (`ui/index.html`, `main.go`, `pipeline.go`, `destpolicy_*.go`,
`restore_guard.go`, `adopt.go`). Nothing here was run on a Mac, on a NAS, in Docker,
or on a real exFAT drive. Where the code and a real device could disagree, the guide
says so. A later commit may change a label; if a button is not where the guide says,
write that down.

## Contents

- [1. Before you start](#1-before-you-start)
- [2. Device A, the Windows laptop: write the drive](#2-device-a-the-windows-laptop-write-the-drive)
- [3. Device B, the Windows desktop: read and restore](#3-device-b-the-windows-desktop-read-and-restore)
- [4. Device C, the Mac: read and restore](#4-device-c-the-mac-read-and-restore)
- [5. Device D, the NAS in Docker: read and restore](#5-device-d-the-nas-in-docker-read-and-restore)
- [6. A damaged package, repaired with par2](#6-a-damaged-package-repaired-with-par2)
- [7. Restore with no Obelisk](#7-restore-with-no-obelisk)
- [8. What a second machine can do with the drive](#8-what-a-second-machine-can-do-with-the-drive)
- [9. Known gaps](#9-known-gaps)
- [10. Pass/fail table](#10-passfail-table)

## 1. Before you start

### 1.1 Who does what

| Device | Role | Why |
|---|---|---|
| A. Windows laptop | **Writes** the drive, scans the originals, makes the first restore | Windows can write a package to an exFAT drive after you accept a notice (step A12). |
| B. Windows desktop | Reads and restores | Starts with an empty catalog. |
| C. Mac | Reads and restores | **Cannot write the drive today.** See gap G1. |
| D. NAS, Obelisk in Docker | Reads and restores | Needs the drive mounted into the container. See section 5. |

Do the sections in order: A, then B, C, D, then sections 6 and 7. Sections 6 and 7
need the drive from A.

### 1.2 Test data: copies only

- Use **copies** of real files, never the originals. Obelisk only reads sources, but this
  is a test.
- Put the copies in one folder. Aim for 30 to 300 files, about 200 MB to 2 GB.
- Include: a subfolder inside a subfolder, a file name with a space, one file over
  100 MB, and a few small files.
- Use plain English letters in file names. Accented or non-Latin names can differ
  between Windows and Mac, and the Windows `tar` refuses a name its code page cannot
  hold (RESTORE.txt says so). That is a real limit, but it would hide the result of
  this test.
- Keep every folder for this test **inside your user folder**, in one folder called
  `dogfood`. Do not make folders at the top of a drive such as `C:\`. The write guard
  stops and asks about a folder that other accounts on the PC can change, and a
  folder made at a drive's top is one.

Folders used below (Windows names; on Mac and Linux they sit in `~/dogfood`):

| Folder | Holds |
|---|---|
| `dogfood\source` | the copies of your files (device A only) |
| `dogfood\data` | Obelisk's own catalog and settings |
| `dogfood\staging` | scratch space for building packages (device A only) |
| `dogfood\restore-A`, `restore-B`, `restore-C`, `restore-D` | restored files, one folder per device. **Each must not exist yet** when you restore into it. |
| `dogfood\damage` | the damaged copy in section 6 |
| `dogfood\hand-restore` | the no-Obelisk restore in section 7 |

### 1.3 The spare drive

- Use a spare drive you can **wipe**. Formatting erases everything on it. Check the
  drive letter or name twice before you format.
- **Format it exFAT.** exFAT is the one format all four devices can read: Windows and
  macOS read and write it, and Linux reads and writes it with a current kernel. NTFS
  is read-only on a Mac, and Mac formats such as APFS do not mount on Windows.
- Name the drive `DOGFOOD`.
  - Windows: Explorer, right-click the drive, **Format…**, File system **exFAT**,
    Volume label `DOGFOOD`, **Start**.
  - Mac: **Disk Utility**, pick the drive, **Erase**, Format **ExFAT**, Name `DOGFOOD`.
    (Pick the drive itself, not only the volume under it.)
- What Obelisk accepts as a place to **write** (from `destpolicy_windows.go` and
  `destpolicy_linux.go`):

| System | Write allowed to | Notes |
|---|---|---|
| Windows | NTFS, exFAT, FAT32 | exFAT and FAT32 cannot record who may change files, so Obelisk asks you first (step A12). FAT32 cannot hold a file over 4 GB; Obelisk refuses such a job up front. |
| Linux | ext4, XFS, Btrfs, tmpfs, exFAT, FAT | A Docker container's own overlay filesystem is refused. Network and FUSE filesystems are refused. |
| macOS | nothing | See gap G1. |

- Reading (Adopt, Verify, and the source of a restore) has no such list. It reads
  whatever the device can mount.
- A NAS must be able to mount exFAT itself. If yours cannot, see gap G11.

### 1.4 What to install

Each device needs the Obelisk build (1.5), plus two small tools. gpg is **not** needed,
because the test is unencrypted.

| Tool | Windows | Mac | Linux / NAS host |
|---|---|---|---|
| `tar` | built in (Windows 10 and later) | built in | built in (Alpine uses `apk add tar`) |
| `par2` | Windows build from <https://github.com/Parchive/par2cmdline/releases>, or `choco install par2cmdline`. Put `par2.exe` in a folder on your `PATH`. | `brew install par2` | `sudo apt install par2` (Alpine: `apk add par2cmdline`) |

Check each device: open a new terminal and run `par2 --version` and `tar --version`.
Expected: each prints a version. (The Docker image already carries both.)

### 1.5 One build, one commit, on every device

The published pre-releases are old. The `docker-compose.yml` file points at
`ghcr.io/nathansottung/obelisk:latest`, which is also an old build. Do not use either.
Build every device from **one named commit**.

1. On the laptop, get the source and pick the commit:

   ```powershell
   git clone https://github.com/nathansottung/obelisk.git
   cd obelisk
   git fetch origin
   git rev-parse --short origin/main
   ```

   Expected: it prints a short commit id such as `dd271ca`. Write it in the table in
   section 10 and use it everywhere below as `<SHA>`. Then run `git checkout <SHA>`.
2. You need Go. `go.mod` names the toolchain (`toolchain go1.27.0` at the time of
   writing). If your Go is 1.21 or newer, it fetches that toolchain by itself.
3. Build one binary per system from that one checkout. The version string carries the
   commit, so you can check each device runs the same build:

   ```powershell
   $sha = '<SHA>'
   $env:CGO_ENABLED = '0'
   go build -trimpath -ldflags "-s -w -X main.appVersion=dogfood-$sha" -o dist\obelisk.exe .
   $env:GOOS = 'darwin'; $env:GOARCH = 'arm64'
   go build -trimpath -ldflags "-s -w -X main.appVersion=dogfood-$sha" -o dist\obelisk-darwin-arm64 .
   Remove-Item Env:GOOS, Env:GOARCH
   ```

   Expected: no errors, and files in `dist`. For an Intel Mac use `GOARCH = 'amd64'`
   and a file name ending `-amd64`. Run `uname -m` on the Mac to see which one it is
   (`arm64` or `x86_64`).
4. Copy `dist\obelisk.exe` to the desktop and the matching file to the Mac. A file
   that came by download, AirDrop or a network share may carry a "quarantine" mark. On
   the Mac, run `xattr -d com.apple.quarantine ./obelisk-darwin-arm64` if macOS blocks
   it, then `chmod +x ./obelisk-darwin-arm64`.
5. For the NAS, the image is built there from the same commit (section 5).

Every device's start-up line must end up showing `Obelisk dogfood-<SHA>`. That is the
first row of the table.

### 1.6 Turn encryption off

Encryption is **on by default** in the plan dialog. To keep it off:

- In **Plan packages…**, untick **Encrypt packages (AES-256)** (step A10). It is ticked
  when the dialog opens.
- In **Settings**, leave **Where your encryption passphrases live (keystores)** empty.
  Leave **Paranoid mode — hide the file list on encrypted media** unticked.

Proof that it is off:

- The package row on **Packages** shows a **plaintext** tag and no key.
- The drive holds `Dogfood-C0001.tar` (not `.tar.gpg`) and `Dogfood-C0001.manifest.json`.
- `RESTORE.txt` says "This package is stored UNENCRYPTED".

Expected side effect: the status lamp at the bottom left of the page keeps reading
**setup needed — see Settings**, because no key folders are set. That is fine here.

### 1.7 Start and stop

Always start with an explicit data folder, so a real Obelisk install is never touched:

- Windows (PowerShell), first run only: `.\obelisk.exe -init-config -listen 127.0.0.1:7821 -data "$HOME\dogfood\data"`
- Windows, every later start: the same command **without** `-init-config`.
- Mac: `./obelisk-darwin-arm64 -init-config -listen 127.0.0.1:7821 -data "$HOME/dogfood/data"`

`-init-config` makes the settings file. After the first run, leave it off. If port 7821
is busy (another Obelisk, say), stop that one, or use another port such as
`127.0.0.1:7831` and use it in every address below.

Stop Obelisk with Ctrl+C in its window. The window is the app. Closing it stops it.

If you close the browser tab and Obelisk asks you to sign in again, open a second
terminal and run the same program with `-signin` (add `-listen` if the port is not
7821). Expected: the browser opens signed in.

### 1.8 Hash compare commands (used in A19, B7, C7, D7, 6 and 7)

Restored folders hold the original files plus **one extra file**,
`manifest-sha256.txt` in the top folder. Obelisk puts it inside the package. It is a
list of the files' hashes (a hash is a short fingerprint of a file's exact contents).
The commands below leave that one file out, so a clean restore matches the originals
exactly.

**PowerShell** (paste once per window):

```powershell
function Get-TreeHash($root) {
  $root = (Resolve-Path -LiteralPath $root).Path.TrimEnd('\')
  Get-ChildItem -LiteralPath $root -Recurse -File -Force | ForEach-Object {
    $rel = $_.FullName.Substring($root.Length + 1).Replace('\', '/')
    if ($rel -ne 'manifest-sha256.txt') {
      '{0}  {1}' -f (Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash.ToLower(), $rel
    }
  } | Sort-Object { $_.Substring(66) }
}
function Show-HashResult($expected, $actual) {
  $e = @($expected | Where-Object { $_ }); $a = @($actual | Where-Object { $_ })
  if ($e.Count -eq 0 -or $a.Count -eq 0) { 'MISMATCH: no files were hashed (check the folder path)'; return }
  $diff = Compare-Object $e $a
  if ($diff) { $diff; 'MISMATCH' } else { "MATCH: all $($a.Count) files are identical" }
}
```

- Hash a folder: `Get-TreeHash "$HOME\dogfood\source"` prints one `hash  path` line per
  file.
- Compare two folders: `Show-HashResult (Get-TreeHash $src) (Get-TreeHash $out)`.
- Compare a folder with the saved list (device B, C, D and later steps):
  `Show-HashResult ([IO.File]::ReadAllLines('E:\originals-hashes.txt')) (Get-TreeHash $out)`.

Expected: `MATCH: all N files are identical`, where N is your file count. Any other
output is a difference: each line shows the hash and name that is on one side only.

**macOS and Linux** (paste once per window; works in `bash` and `zsh`):

```bash
hashes() {
  ( cd "$1" && find . -type f ! -path './manifest-sha256.txt' | sed 's|^\./||' | LC_ALL=C sort |
    while IFS= read -r f; do
      if command -v sha256sum >/dev/null 2>&1; then sha256sum "$f"; else shasum -a 256 "$f"; fi
    done ) | sed -E 's/^([0-9a-f]{64}) [ *]/\1  /' | LC_ALL=C sort
}
compare_hashes() {   # compare_hashes <saved-list-file> <folder>
  t=$(mktemp -d)
  LC_ALL=C sort "$1" > "$t/expected.txt"
  hashes "$2" > "$t/actual.txt"
  if [ -s "$t/actual.txt" ] && diff "$t/expected.txt" "$t/actual.txt"; then echo "MATCH: all $(wc -l < "$t/actual.txt" | tr -d ' ') files are identical"; else echo "MISMATCH"; fi
  rm -rf "$t"
}
```

- Save a list: `hashes "$HOME/dogfood/source" > /tmp/originals.txt`.
- Compare a folder with a list: `compare_hashes /Volumes/DOGFOOD/originals-hashes.txt "$HOME/dogfood/restore-C"`.

Expected: `MATCH: all N files are identical`.

## 2. Device A, the Windows laptop: write the drive

Plug in nothing yet. Open **PowerShell** in the folder that holds `obelisk.exe`.

**A1.** Make the folders. Run:

```powershell
$w = "$HOME\dogfood"
New-Item -ItemType Directory "$w\source", "$w\data", "$w\staging" | Out-Null
```

Expected: no output, and the three folders exist.

**A2.** Copy your test files into `dogfood\source` (File Explorer is fine).
Expected: the folder holds your files in their subfolders. Write down the file count
and the total size: right-click the folder, **Properties**.

**A3.** Start Obelisk the first time:

```powershell
.\obelisk.exe -init-config -listen 127.0.0.1:7821 -data "$HOME\dogfood\data"
```

Expected: a line like `Obelisk dogfood-<SHA> — http://127.0.0.1:7821  (data: … · auth: sign-in required; obelisk -signin opens a new session)`, and your browser opens on the Obelisk page, already signed in.

**A4.** Compare the version in that line with the commit you wrote down.
Expected: they match. If not, you built or copied the wrong file: stop.

**A5.** In the browser you see **Welcome to Obelisk — Setting up — fresh, or from a
backup?** Click **Start fresh**. Answer the five questions, then click **Next →** after
each:

| Question | Pick |
|---|---|
| What kind of data are you protecting? | any |
| Where does it mainly live right now? | **One main place** |
| What will you back up TO? | **External drives** only |
| How much guidance do you want? | **Standard** (this shows **Volumes** and **Jobs** in the left column) |
| How careful should checking be? | **Most careful** |

On question 5 click **Finish setup ✓**.
Expected: **You're set up ✓**. Click **Start the checklist →**. Expected: **Home** shows
**Getting started**.

**A6.** Click **Settings** in the left column. Find the **External tools** panel.
Expected: `tar` and `par2` show **found**. (gpg may show found or missing; it does not
matter here.) If `par2` shows missing, install it (1.4), reload the page, and look again.

**A7.** On **Settings**, under **Storage & staging**, find **Work folder for building
backups (staging)**. Click **Browse…**, pick `dogfood\staging` in your user folder, then
click **Save storage settings**.
Expected: a "saved" message, and a line under the box that reports the free space.
Leave the keystores box empty.

**A8.** Click **Archives** in the left column. In the box **New archive name**, type
`Dogfood` and click **Create archive**. A **New archive** window opens. Keep **One main
place (like a NAS)** selected and click **Create archive**.
Expected: a row `Dogfood` in the **Archives** table with 0 files.

**A9.** On the `Dogfood` row click **Scan folder…**. Click **Browse…**, pick
`dogfood\source`, then click **Start scan**.
Expected: the page jumps to **Jobs**. A `Scan … hashing source files` job reaches
COMPLETED, with the note **N files cataloged**. Back on **Archives**, the `Dogfood`
row shows your file count and size.

Check: the file count is the number you wrote down in A2.

**A10.** On the `Dogfood` row click **Plan packages…**. Set:

- **Target medium**: **Custom size…**
- **Custom size (GB, only for Custom/HDD)**: a number bigger than your data, so you get
  one package (for 2 GB of data, type `50`).
- **par2 redundancy %**: `10`
- **Encrypt packages (AES-256)**: **untick it**.

Click **Plan**.
Expected: **Plan created**. It says "This plan: 1 package(s)" and shows a
staging-space verdict.

**A11.** Click **Packages** in the left column. On the row `Dogfood-C0001`, check it
shows a **plaintext** tag. Click **Build package**, then **Build now**.
Expected: the page jumps to **Jobs**; `Build Dogfood-C0001 — staged` reaches COMPLETED.
On **Packages** the lifecycle rail reads **STAGED**. In `dogfood\staging\Dogfood-C0001`
you see `Dogfood-C0001.tar`, `Dogfood-C0001.tar.par2`,
`Dogfood-C0001.tar.vol000+200.par2` (the repair data; the numbers vary),
`Dogfood-C0001.manifest.json` and `RESTORE.txt`.

**A12.** Plug in the DOGFOOD drive. On **Packages** click **Write to volume…** on
`Dogfood-C0001`. In **Destination**, click **Browse…** and pick the drive (for example
`E:\`). Note its letter. Under **Volume this copy lands on**, choose **+ register new
volume…** and fill in:

- **Label**: `DOGFOOD-0001`
- **Kind**: `HDD` (or `SSD`)
- **Location**: `test shelf`
- **Offsite**: leave unticked

Click **Write + read-back verify**.
Expected, from the code (not run on a real exFAT drive): a notice titled **This drive
can't record who may change files**. It explains that exFAT has no folder permissions,
no hard links and no stable file IDs. Choose **Use it anyway**, type `Continue` in the
box, and click **Use this folder**. This is the only prompt you should get. If you get a
different notice or a refusal, write down its exact words.
Then expected: a message **Write started — see Jobs**.

**A13.** Watch **Jobs**.
Expected: `Write Dogfood-C0001 → E:\ — verified` reaches COMPLETED. On **Packages** the rail reads **VERIFIED**, and the row shows **under-protected
(1 of 2 copies)**. That tag is normal: Obelisk wants two copies, and this test makes one.

**A14.** Open the drive in File Explorer.
Expected: a folder `Dogfood-C0001` holds `Dogfood-C0001.tar`,
`Dogfood-C0001.tar.par2`, `Dogfood-C0001.tar.vol…par2`, `Dogfood-C0001.manifest.json`,
`RESTORE.txt`, `COPY-ID.txt` and three small BagIt files (`bagit.txt`, `bag-info.txt`,
`manifest-sha256.txt`). Open `RESTORE.txt`. Expected: the first lines say "This package
is stored UNENCRYPTED" and show `par2 verify` and `tar -xf` commands.

**A15.** On **Packages**, click **Verify medium** on `Dogfood-C0001`.
Expected: a message **Medium verified ✓**, and the copy line shows **✓ verified (B,
full)**.

**A16.** Save a list of the originals' hashes **on the drive**, so it travels with it.
Paste the helper functions from 1.8, then run:

```powershell
$w = "$HOME\dogfood"; $src = "$w\source"; $drive = 'E:\'   # your drive letter
[IO.File]::WriteAllText((Join-Path $drive 'originals-hashes.txt'), ((Get-TreeHash $src) -join "`n") + "`n")
(Get-Content (Join-Path $drive 'originals-hashes.txt')).Count
```

Expected: the number printed is your file count. Obelisk ignores this extra file.

**A17.** Find a file by name with the drive **unplugged**. In File Explorer, eject the
drive (right-click, **Eject**) and unplug it. In Obelisk click **Archives**. In the box
**Find a file — path, hash, extension, protection status**, type part of one file name.
Expected: a row for that file with its path, its size, a **Partial** protection
badge, and **1/1 B-verified · DOGFOOD-0001 (test shelf) — ✓ verified**. The drive is
not plugged in, and the answer still comes from the catalog. Click **Volumes**, then
the `DOGFOOD-0001` row. Expected: `Dogfood-C0001` is listed; click its name to see
every file in it.

**A18.** Plug the drive back in. On **Packages** click **Restore package…** on
`Dogfood-C0001`. Set:

- **Source (package folder on the medium; blank = recorded location)**: leave blank if
  the drive has the same letter as before. If the letter changed, type the package
  folder, for example `F:\Dogfood-C0001`.
- **Restore into**: type `…\dogfood\restore-A` (your full path). The folder must **not
  exist yet**.
- **Only these paths (optional, one per line)**: leave empty.

Click **par2 → decrypt → extract**.
Expected: a window **Create …\restore-A?** Click **Create …\restore-A**. Then **Restore
started — see Jobs**, and `Restore Dogfood-C0001` reaches COMPLETED. The folder holds
your folders and files, plus `manifest-sha256.txt`.

**A19.** Compare the hashes with the originals. Paste 1.8's PowerShell functions if
this is a new window, then:

```powershell
$w = "$HOME\dogfood"; $src = "$w\source"; $out = "$w\restore-A"
Show-HashResult (Get-TreeHash $src) (Get-TreeHash $out)
```

Expected: `MATCH: all N files are identical`.

**A20.** Stop Obelisk (Ctrl+C in its window). Then go to section 6 and section 7 later,
or carry the drive to device B now.

## 3. Device B, the Windows desktop: read and restore

The desktop starts with **no catalog**. See section 8 for what that means.

**B1.** Copy `obelisk.exe` (the same build as A) to the desktop. In PowerShell, in its
folder, make the folders:

```powershell
$w = "$HOME\dogfood"
New-Item -ItemType Directory "$w\data" | Out-Null
```

Expected: the folder exists. Install `par2` (1.4) if it is missing.

**B2.** Start Obelisk:

```powershell
.\obelisk.exe -init-config -listen 127.0.0.1:7821 -data "$HOME\dogfood\data"
```

Expected: the start-up line shows `Obelisk dogfood-<SHA>`, and the browser opens signed in.
Compare `<SHA>` with the table.

**B3.** In the browser click **Start fresh** and answer as in A5 (the answers do not
matter here, except pick **Standard** for the guidance question so **Volumes** and
**Jobs** show). Click **Start the checklist →**.
Expected: **Getting started**. In **Settings**, **External tools** shows `par2` and
`tar` as **found**.

**B4.** Click **Archives**. In **New archive name** type `Dogfood`, click **Create
archive**, keep **One main place (like a NAS)**, click **Create archive**.
Expected: a row `Dogfood` with 0 files. (The adopt step needs an archive to put the
package in.)

**B5.** Plug in the drive. Click **Volumes**, then **Adopt media…**. Set:

- **Archive to adopt into**: `Dogfood`
- **Mounted medium / folder to scan**: **Browse…**, pick the drive root (for example
  `E:\`)
- **Volume this copy lands on**: **+ register new volume…**, **Label** `DOGFOOD-0001`,
  **Kind** `HDD`, **Location** `test shelf`
- **Deep adopt**: leave unticked

Click **Scan & adopt**.
Expected: **Adoption started — see Jobs**, then `Adopt media — E:\ — adopted 1 ·
skipped-duplicate 0 · unreadable 0` reaches COMPLETED. (`originals-hashes.txt` on the
drive is not a package and is ignored.)

**B6.** Click **Packages**.
Expected: `Dogfood-C0001` is listed with an **adopted** tag and the rail reads **ADOPTED
· VERIFIED**. Click **Volumes**, then `DOGFOOD-0001`, then the package name.
Expected: the file list, taken from `Dogfood-C0001.manifest.json` on the drive. It has
the same files as device A.

Now note what does **not** work, and mark it in the table as a known gap (G3): the
**Archives** table shows `Dogfood` with **0 files**, and typing a file name in **Find a
file** returns **No matches.**

**B7.** Check the drive's package **without trusting Obelisk's own check**. In
PowerShell:

```powershell
$drive = 'E:\'     # your drive letter
$pkg = Join-Path $drive 'Dogfood-C0001'
Select-String -Path "$pkg\RESTORE.txt" -Pattern 'Integrity'
(Get-FileHash "$pkg\Dogfood-C0001.tar" -Algorithm SHA256).Hash.ToLower()
par2 verify "$pkg\Dogfood-C0001.tar.par2"
```

Expected: the hash printed by the second command equals the hash after the word
`payload` on the `Integrity` line of `RESTORE.txt`, and par2 prints **All files are correct, repair is not required.** par2
only reads, so it writes nothing to the drive.

Why this step exists: on Packages, **Verify medium** on an adopted package compares the
file with the hash Obelisk recorded **when it adopted it**. A package damaged before
adoption passes that check (gap G4). The two commands above compare with the hash
written at build time.

**B8.** On **Packages** click **Verify medium** on `Dogfood-C0001`.
Expected: **Medium verified ✓**. If you moved the drive to another letter, the button
reports that the payload was not found; use **Verify a medium…** at the top of
**Packages**, **Browse…** to the drive, and click **Verify everything found**.

**B9.** Restore. On **Packages** click **Restore package…**. Leave **Source** blank
(or type the package folder if the letter changed). In **Restore into** type
`…\dogfood\restore-B` (full path, not existing). Leave **Only these paths** empty.
Click **par2 → decrypt → extract**, then **Create …\restore-B** in the window that opens.
Expected: `Restore Dogfood-C0001` reaches COMPLETED on **Jobs**.

**B10.** Compare with the saved list (paste the 1.8 functions first):

```powershell
$w = "$HOME\dogfood"; $out = "$w\restore-B"
Show-HashResult ([IO.File]::ReadAllLines('E:\originals-hashes.txt')) (Get-TreeHash $out)
```

Expected: `MATCH: all N files are identical`.

**B11.** Stop Obelisk (Ctrl+C).

## 4. Device C, the Mac: read and restore

The Mac cannot write the drive today (gap G1) and can restore only into a **new
folder** (gap G2). This section uses neither limit as a failure: it reads and restores.

**C1.** Plug in the drive. Expected: it appears on the desktop and in Finder as
`DOGFOOD`, at `/Volumes/DOGFOOD`.

**C2.** Open **Terminal**. Install par2 if it is missing:
`brew install par2`. Then run `par2 --version`.
Expected: a version prints.

**C3.** Put the binary (same build as A) in a folder. Make it runnable:

```bash
chmod +x ./obelisk-darwin-arm64        # use the file name you copied
xattr -d com.apple.quarantine ./obelisk-darwin-arm64 2>/dev/null || true
mkdir -p "$HOME/dogfood/data"
```

Expected: no output.

**C4.** Start Obelisk:

```bash
./obelisk-darwin-arm64 -init-config -listen 127.0.0.1:7821 -data "$HOME/dogfood/data"
```

Expected: a line `Obelisk dogfood-<SHA> — http://127.0.0.1:7821 …` and the browser opens
signed in. If macOS says the file cannot be opened, go to **System Settings → Privacy
& Security** and allow it, then run the command again. Compare `<SHA>` with the table.

**C5.** Click **Start fresh** and answer as in A5 (pick **Standard** for guidance).
Click **Start the checklist →**. In **Settings**, **External tools** shows `par2` and
`tar` as **found**. Then do steps B4, B5 and B6 exactly as written, with one change: in
**Mounted medium / folder to scan** type `/Volumes/DOGFOOD`.
Expected: the same results as B4 to B6, including the gap in B6.

**C6.** Check the package without Obelisk, in Terminal:

```bash
PKG="/Volumes/DOGFOOD/Dogfood-C0001"
grep Integrity "$PKG/RESTORE.txt"
shasum -a 256 "$PKG/Dogfood-C0001.tar"
par2 verify "$PKG/Dogfood-C0001.tar.par2"
```

Expected: the hash printed by `shasum` equals the hash after the word `payload` on the
`Integrity` line of `RESTORE.txt`, and par2 prints **All files are correct, repair is not required.**

**C7.** On **Packages**, click **Verify medium**. Expected: **Medium verified ✓**.

**C8.** Restore. On **Packages** click **Restore package…**. Leave **Source** blank, or
type `/Volumes/DOGFOOD/Dogfood-C0001`. In **Restore into** **type** the full path
`/Users/<your-account>/dogfood/restore-C`. The folder must **not exist**, and its parent
(`dogfood`) must. **Browse…** only lists folders that already exist, so type the end
of the path by hand. Click **par2 → decrypt → extract**.
Expected: no "Create" window (the Mac has none; Obelisk makes the folder itself).
`Restore Dogfood-C0001` reaches COMPLETED on **Jobs**. If you pick a folder that
already exists, Obelisk refuses it with a message that a restore on this system goes
into a new folder. That refusal is the known limit, not a failure of the test: type a
new name.

**C9.** Compare hashes. Paste the macOS commands from 1.8, then:

```bash
compare_hashes /Volumes/DOGFOOD/originals-hashes.txt "$HOME/dogfood/restore-C"
```

Expected: `MATCH: all N files are identical`.

**C10.** Stop Obelisk (Ctrl+C in Terminal).

## 5. Device D, the NAS in Docker: read and restore

Facts the container sets (from `Dockerfile`, `main.go`, `docker-compose.yml`):

- It listens on `0.0.0.0:7821` and **refuses to start** without
  `OBELISK_AUTH_TOKEN`. The page asks for that token once.
- The drive must be **mounted into the container**. Mount it **read-only** (`:ro`):
  reading, verifying and restoring never write to it.
- Sources must be mounted into the container too, also `:ro`. **This test scans no
  sources on the NAS**, so it needs no source mount. If you add one later, use
  `-v /path/to/data:/sources/name:ro`.
- The restore output needs a **writable** folder mounted in, here `/restore`.
- `/data` (the catalog) must be on a local disk that supports hard links, not on a
  network share.
- The image built without a build argument reports its version as `docker`. Pass
  `--build-arg VERSION=dogfood-<SHA>`, as below, so it matches the others.
- Do not use `docker-compose.yml` as it stands: its image is the old `latest`, and its
  `/mnt/tank/...` mounts are examples.

Run these on the NAS (over SSH) or on any machine with Docker that can reach it.

**D1.** Get the source for commit `<SHA>` onto the NAS. On the laptop, in the
checkout:

```powershell
git archive --format=tar.gz -o obelisk-<SHA>.tar.gz <SHA>
```

Copy `obelisk-<SHA>.tar.gz` to the NAS, then on the NAS:

```bash
mkdir -p ~/obelisk-src && tar -xzf obelisk-<SHA>.tar.gz -C ~/obelisk-src
cd ~/obelisk-src
docker build --build-arg VERSION=dogfood-<SHA> -t obelisk-dogfood:<SHA> .
```

Expected: the build ends with no error. (It needs internet for the base images.)

**D2.** Make a token file. Keep it private; never paste it into the table, a chat or an
issue:

```bash
cd ~/obelisk-src
printf 'OBELISK_AUTH_TOKEN=%s\n' "$(openssl rand -hex 32)" > .env
chmod 600 .env
```

Expected: `.env` exists. (The start-up line never prints the token.)

**D3.** Initialize, once. This starts the app on the container's own loopback, with no
published port. In the same terminal:

```bash
docker run --rm --name obelisk-init --pull never --env-file .env \
  -v dogfood-data:/data -v dogfood-staging:/staging \
  obelisk-dogfood:<SHA> -listen 127.0.0.1:7821 -data /data -init-config
```

Expected: a line `Obelisk dogfood-<SHA> — http://127.0.0.1:7821 …`. Check the
`<SHA>`. In a second terminal run `docker stop obelisk-init`. Expected: the first
terminal returns.

**D4.** Start it for real. Replace the two host paths:

```bash
docker run -d --name obelisk-dogfood --pull never --env-file .env -p 7821:7821 \
  -v dogfood-data:/data -v dogfood-staging:/staging \
  -v /PATH/TO/THE/MOUNTED/DRIVE:/drive:ro \
  -v /PATH/TO/A/RESTORE/FOLDER:/restore \
  obelisk-dogfood:<SHA> -listen 0.0.0.0:7821 -data /data
docker logs obelisk-dogfood
```

Expected: the log shows `Obelisk dogfood-<SHA> … auth: ON — access token required`.

**D5.** On any computer, open `http://<nas-address>:7821`.
Expected: a box **This server requires an access token**. Paste the token (from `.env`
on the NAS) and submit. Then the Obelisk page loads signed in.

**D6.** Click **Start fresh** and answer as in A5 (pick **Standard** for guidance). Do
steps B4 to B6 as written, with these changes: in **Mounted medium / folder to scan**
type `/drive`.
Expected: the same results as B4 to B6, including the gap in B6.

**D7.** Check the package without Obelisk, in the NAS shell (the drive's path on the
host):

```bash
PKG="/PATH/TO/THE/MOUNTED/DRIVE/Dogfood-C0001"
grep Integrity "$PKG/RESTORE.txt"
sha256sum "$PKG/Dogfood-C0001.tar"
```

Expected: the hash printed by `sha256sum` equals the hash after the word `payload` on
the `Integrity` line. (par2 on the host is optional here; section 7 shows how
to run it from a plain container if the NAS has none.)

**D8.** On **Packages** click **Verify medium**. Expected: **Medium verified ✓**.

**D9.** Restore. **Restore package…**, **Source** blank (or `/drive/Dogfood-C0001`),
**Restore into** `/restore/restore-D`, then **par2 → decrypt → extract**.
Expected, if the destination guard accepts the folder: a **Create /restore/restore-D?**
window, then COMPLETED on **Jobs**. **Warning:** this is the step most likely to fail
on a NAS, and the reason is in the code, not in your setup:

- On Linux the guard walks **every parent folder up to `/`** and refuses a Docker
  overlay filesystem by name: "unsupported destination: this folder is on a container
  overlay filesystem". In a container `/` is that overlay. Whether a mounted folder
  gets past it could not be confirmed without Docker (gap G5).
- It also refuses a folder whose owner is not root or the user running the container,
  or whose mode lets group or others write ("unsafe destination namespace"). NAS
  shares are often mode 777. Use `chmod 755` on the host restore folder first.

If the restore is refused, mark the cell ✗ and write down the **exact** message. That
message is the finding. Do not work around it.

**D10.** Compare hashes in the NAS shell, on the host side of the restore folder
(paste the Linux commands from 1.8):

```bash
compare_hashes "/PATH/TO/THE/MOUNTED/DRIVE/originals-hashes.txt" "/PATH/TO/A/RESTORE/FOLDER/restore-D"
```

Expected: `MATCH: all N files are identical`.

**D11.** Stop it: `docker stop obelisk-dogfood`.

## 6. A damaged package, repaired with par2

Do this on device A (any device can). **Never damage the drive.** You damage a
**copy** on the local disk.

**Warning about Obelisk:** the copy holds the same `COPY-ID.txt` as the drive. Do **not**
run **Verify medium**, **Adopt** or **Verify a medium…** on the damaged copy. Obelisk
would see two media with one copy ID, report "two media hold this copy's ID: choose
which one is the copy", and stop crediting the drive's copy. (This was seen in the
test run.) The steps below use only par2 and tar, plus one optional restore in S9.

**S1.** Copy the package folder from the drive to local disk. The target folder
`damage` must not exist yet.

PowerShell:

```powershell
$w = "$HOME\dogfood"
$drive = 'E:\'     # your drive letter
$pkg = Join-Path $drive 'Dogfood-C0001'
Copy-Item $pkg "$w\damage" -Recurse
```

macOS / Linux:

```bash
W="$HOME/dogfood"
PKG="/Volumes/DOGFOOD/Dogfood-C0001"      # Linux: your mount path
cp -R "$PKG" "$W/damage"
```

Expected: `dogfood\damage` holds `Dogfood-C0001.tar` and its par2 files.

**S2.** Overwrite 4096 bytes in the **middle** of the payload `Dogfood-C0001.tar` (the
copy only).

PowerShell:

```powershell
$f = "$w\damage\Dogfood-C0001.tar"
$fs = [IO.File]::Open($f, 'Open', 'ReadWrite')
[void]$fs.Seek([int64]($fs.Length / 2), 'Begin')
$junk = [byte[]](,[byte]0xFF * 4096)
$fs.Write($junk, 0, $junk.Length)
$fs.Close()
```

macOS / Linux:

```bash
cd "$W/damage"
F=Dogfood-C0001.tar
SIZE=$(wc -c < "$F" | tr -d ' ')
head -c 4096 /dev/zero | tr '\0' '\377' | dd of="$F" bs=4096 seek=$((SIZE / 2 / 4096)) conv=notrunc
```

Expected: no error. (`dd` prints "4096 bytes … copied". The file keeps its size.)
If your test data is very small (a few KB), the damage covers most of the file: use
the 30+ file data set from 1.2.

**S3.** Verify. It must **fail**.

PowerShell: `cd "$w\damage"; par2 verify Dogfood-C0001.tar.par2; $LASTEXITCODE`
macOS / Linux: `cd "$W/damage"; par2 verify Dogfood-C0001.tar.par2; echo "exit code $?"`

Expected (the block counts differ with your data size):

```
Target: "Dogfood-C0001.tar" - damaged. Found 1994 of 1997 data blocks.
Repair is required.
1 file(s) exist but are damaged.
Repair is possible.
```

and an exit code of `1`.

**S4.** Repair.

`par2 repair Dogfood-C0001.tar.par2`

Expected: `Repair complete.` and an exit code of `0`. A new file `Dogfood-C0001.tar.1`
appears: par2 keeps the damaged bytes under that name.

**S5.** Verify again. It must **pass**.

`par2 verify Dogfood-C0001.tar.par2`

Expected: `All files are correct, repair is not required.` and exit code `0`.

**S6.** Check the repaired payload equals the drive's.

PowerShell:

```powershell
(Get-FileHash "$w\damage\Dogfood-C0001.tar").Hash
(Get-FileHash "$pkg\Dogfood-C0001.tar").Hash
```

macOS / Linux: `shasum -a 256 "$W/damage/Dogfood-C0001.tar" "$PKG/Dogfood-C0001.tar"`
(on Linux `sha256sum`).

Expected: the two hashes are identical.

**S7.** Restore from the repaired copy with tar alone, into an empty folder.

PowerShell:

```powershell
New-Item -ItemType Directory "$w\damage-restore" | Out-Null
cd "$w\damage-restore"
tar -xf "$w\damage\Dogfood-C0001.tar"
```

macOS / Linux:

```bash
mkdir "$W/damage-restore" && cd "$W/damage-restore"
tar -xf "$W/damage/Dogfood-C0001.tar"
```

Expected: your folders and files, plus `manifest-sha256.txt`.

**S8.** Compare hashes (1.8).
On device A, against the originals: `Show-HashResult (Get-TreeHash "$w\source") (Get-TreeHash "$w\damage-restore")`.
On any other device, against the saved list (`originals-hashes.txt` on the drive).
Expected: `MATCH: all N files are identical`.

**S9 (optional).** See Obelisk repair by itself. Make a **fresh** damaged copy (S1 into a
new folder name, S2). In Obelisk, **Packages**, **Restore package…** on
`Dogfood-C0001`, **Source** = the damaged copy's folder, **Restore into** a new folder.
Expected: the job reaches COMPLETED and the hashes match (S8). Obelisk runs par2
verify, finds the damage, repairs **a copy of it in its own work folder**, and extracts
that. It leaves your damaged copy alone. Obelisk does not say on screen that it had to
repair (gap G8); the proof is the matching hashes.

## 7. Restore with no Obelisk

This proves the drive does not depend on Obelisk. Do it on every device you can. Use a
device that has never had Obelisk if you have one.

**H1.** Quit Obelisk if it runs (Ctrl+C in its window; on the NAS `docker stop
obelisk-dogfood`). Make sure no Obelisk window is open.
Expected: nothing is listening on `127.0.0.1:7821`.

**H2.** Make sure `par2` and `tar` run (1.4). Where to get par2 on each system:

| System | par2 |
|---|---|
| Windows | <https://github.com/Parchive/par2cmdline/releases> (Windows build), or `choco install par2cmdline` |
| macOS | `brew install par2` |
| Debian, Ubuntu | `sudo apt install par2` |
| Alpine | `apk add par2cmdline` |

**H3.** Plug in the drive and open `RESTORE.txt` in the package folder in a plain text
editor. Read it.
Expected: it says what the package is, then lists:

```
1) VERIFY / REPAIR:
     par2 verify Dogfood-C0001.tar.par2
     par2 repair Dogfood-C0001.tar.par2      (only if verify fails)
2) EXTRACT all, or one file (tar reads it directly, no gpg step):
     tar -xf Dogfood-C0001.tar
```

**H4.** Make an empty folder, go into it, and run the two commands with the package's
full path. RESTORE.txt writes bare file names because it expects you to stand in the
package folder. Pointing at the drive from an empty folder runs the same commands
and leaves the drive untouched.

PowerShell:

```powershell
$w = "$HOME\dogfood"
$drive = 'E:\'     # your drive letter
$pkg = Join-Path $drive 'Dogfood-C0001'
New-Item -ItemType Directory "$w\hand-restore" | Out-Null
cd "$w\hand-restore"
par2 verify "$pkg\Dogfood-C0001.tar.par2"
tar -xf "$pkg\Dogfood-C0001.tar"
```

macOS / Linux (a NAS host works too):

```bash
W="$HOME/dogfood"
PKG="/Volumes/DOGFOOD/Dogfood-C0001"      # your mount path
mkdir "$W/hand-restore" && cd "$W/hand-restore"
par2 verify "$PKG/Dogfood-C0001.tar.par2"
tar -xf "$PKG/Dogfood-C0001.tar"
```

Expected: par2 prints `All files are correct, repair is not required.` (exit code 0).
`tar` prints nothing and the folder fills with your folders, files and
`manifest-sha256.txt`.

If par2 reports damage, stop. Do not repair on the drive. Copy the package folder to
local disk (S1) and run `par2 repair` there.

**H5.** Compare hashes (1.8) against `originals-hashes.txt` on the drive (or the
originals, on device A).
Expected: `MATCH: all N files are identical`.

**NAS variant, no par2 on the host.** Run a plain Alpine container, **not** the Obelisk
image's app:

```bash
mkdir -p /PATH/TO/A/RESTORE/FOLDER/hand-restore
docker run --rm -it \
  -v /PATH/TO/THE/MOUNTED/DRIVE:/drive:ro \
  -v /PATH/TO/A/RESTORE/FOLDER/hand-restore:/out \
  alpine:3.20 sh -c 'apk add --no-cache par2cmdline tar && cd /out &&
    par2 verify /drive/Dogfood-C0001/Dogfood-C0001.tar.par2 &&
    tar -xf /drive/Dogfood-C0001/Dogfood-C0001.tar'
```

Expected: the same two results as H4, and the files in `hand-restore`.

## 8. What a second machine can do with the drive

From `adopt.go`, `main.go` and what was run: **the drive carries no catalog.** Each
package folder carries its own file list (`…manifest.json`), its repair data and
`RESTORE.txt`. A second machine with an empty catalog learns the drive only by
**adopting** it (**Volumes**, then **Adopt media…**). It needs an archive to put the
package in, and a volume (a record of the physical drive).

What adoption does, and what is true afterwards:

- It scans the folder you give it for `*.tar` and `*.tar.gpg` files, directly in it and
  **one folder down**. Point it at the drive's top folder. A package inside a folder
  inside a folder is not found.
- It hashes each payload, reads `…manifest.json` for the file list, and records a
  package marked **ADOPTED · VERIFIED** with a copy on the volume. It writes nothing
  to the drive.
- Running it again does nothing new: a payload already known is skipped.
- Each package's files show on **Volumes**, then the volume, then the package name.
- **Restore package…** works, including repair, and the files come back byte for byte
  (tested on Windows).
- The **Archives** table shows 0 files, and **Find a file** finds nothing, because the
  search covers files that were **scanned from a source** (gap G3).
- Nothing on this machine knows the original source folder or the scan history. Those
  exist only in device A's catalog.
- **Verify medium** on an adopted package confirms the file has not changed since it
  was adopted (gap G4).
- Moving the whole catalog from A to another device is a different feature
  (**Settings**, **Back up this app's records…**, then **Restore from an app backup…**).
  This test does not use it.

## 9. Known gaps

These are things the test needs or expects that the app does not do today. They are not
workarounds; each says why.

| # | Gap | Why |
|---|---|---|
| G1 | **The Mac cannot be the writing machine.** Mirror, Back up changes and plan jobs are refused on macOS: "mirror, backup and plan jobs are not yet supported on darwin". | `destpolicy_other.go`: the destination guard cannot confirm no one else can change a folder on a Mac, so it refuses. A package **Write to volume…** takes a different path on a Mac (`openOutFolderUnguarded` in `outfolder.go`) and is not refused by the guard. No test runs it on a Mac and this guide does not use it. Treat Mac writing as untested, not as supported. |
| G2 | **On the Mac a restore must go into a folder that does not exist yet.** An existing folder is refused. **Browse…** cannot pick a folder that is not there. | `restore_guard.go` (`newRestoreFolder`), `main.go` (`restoreGate`). |
| G3 | **A second machine cannot search the drive by name,** and its **Archives** table shows 0 files. | Search reads scanned files. Adoption records the package and its file list, but not scanned files. The list is visible only under **Volumes**. |
| G4 | **Adopting a damaged package makes it look verified,** and **Verify medium** then passes. Tested on Windows with a package damaged in the middle. | `adopt.go` records the hash of the payload as it is read. It does not compare it with `ciphertext_hash` in the manifest or the hash in `RESTORE.txt`. Restore still catches and repairs damage through par2. This is why steps B7, C6 and D7 compare by hand. |
| G5 | **A container may refuse every write and restore destination.** | `destpolicy_linux.go` checks every parent folder up to `/` and refuses an overlay filesystem. Inside Docker `/` is one. Could not be run here (no Docker); D9 will show it. |
| G6 | **`docker-compose.yml` uses the old `latest` image,** and an image built without `--build-arg VERSION=…` reports its version as `docker`. | `docker-compose.yml`, `Dockerfile`. The guide builds one image from a named commit and tags it by commit. |
| G7 | **The published pre-releases are old.** | Build from one commit (1.5). |
| G8 | **A restore that had to repair damage does not say so on screen.** The job reaches COMPLETED. The only trace is `repaired: true` in the job's stored result. | No UI text uses it. |
| G9 | **The drive carries no catalog,** so a second machine knows only what adoption reads. | Not built yet. |
| G10 | **The handbook says "Vault" tab; the left column says Archives.** The handbook's "Create archive box" is now a question window ("One main place" or "Scattered"). This guide uses the current labels. | `ui/index.html` (`NAV_GROUPS`, `addColl`). |
| G11 | **A NAS that cannot mount exFAT cannot be tested with the drive.** | Not an Obelisk limit. Do not copy the package folder to a NAS volume and call it a pass: that tests adoption, not the drive. Mark the cell ✗ with the reason. |
| G12 | **The status lamp reads "setup needed" with encryption off.** | It also requires two key folders. Harmless here. |
| G13 | **Restored folders hold one extra file,** `manifest-sha256.txt`. | It is inside the package. The compare commands leave it out. |
| G14 | **Drive letters change.** **Verify medium** and **Restore package…** use the location recorded when the package was written; a new letter makes them report "payload not found". | Type the new package folder in **Source**, or use **Verify a medium…**. |
| G15 | **The exFAT write notice (A12) was read from the code, not seen.** | `destchoice.go` text; no exFAT drive was available. |

## 10. Pass/fail table

Fill in one cell per check: ✓ pass, ✗ fail, or `n/a` where the guide says the check does
not apply. If a ✗ or `n/a` has a reason, write it in the notes under the table.

| Check | A laptop | B desktop | C Mac | D NAS |
|---|---|---|---|---|
| Start-up line shows `dogfood-<SHA>` | | | | |
| First run: browser signed in, `tar` and `par2` found | | | | |
| Scan: file count equals the source (A2, A9) | | n/a | n/a | n/a |
| Plan with encryption off; package row says plaintext (A10, A11) | | n/a | n/a | n/a |
| Build reaches STAGED, folder has the expected files (A11) | | n/a | n/a | n/a |
| Write reaches VERIFIED (A12, A13) | | n/a | n/a (G1) | n/a |
| Drive holds the expected files; RESTORE.txt says UNENCRYPTED (A14) | | | | |
| Verify medium passes on the writing device (A15) | | n/a | n/a | n/a |
| Find a file by name with the drive unplugged (A17) | | n/a (G3) | n/a (G3) | n/a (G3) |
| Adopt the drive; package shows ADOPTED · VERIFIED (B5, B6) | n/a | | | |
| File list shows under Volumes (B6) | | | | |
| Hand check: payload hash equals RESTORE.txt, par2 verify passes (B7, C6, D7) | | | | |
| Verify medium passes on the reading device (B8, C7, D8) | n/a | | | |
| Full restore into a new folder completes (A18, B9, C8, D9) | | | | |
| Restored hashes equal the originals or the saved list (A19, B10, C9, D10) | | | | |
| Damaged copy: par2 verify fails (S3) | | | | |
| par2 repair completes; verify passes (S4, S5) | | | | |
| Restore from the repaired copy: hashes match (S7, S8) | | | | |
| Restore with no Obelisk: par2 verify and tar; hashes match (H4, H5) | | | | |

| Record | Value |
|---|---|
| Date | |
| Commit (`<SHA>`) | |
| Drive: make, size, format | |
| Number of files, total size | |
| Which device wrote the drive | |
| Notes | |

### When something fails

Write these down for each ✗, so the problem can be found again:

1. The **step number** (for example B9) and the **device**.
2. The **exact words** on screen: the toast, the dialog, the **Jobs** row. Copy the
   text; do not describe it. Add a screenshot.
3. The **last 20 lines** of Obelisk's window (Mac and Windows), or
   `docker logs --tail 20 obelisk-dogfood` (NAS). Obelisk never prints the access token.
   Check anyway before you share them.
4. The **start-up line** (it holds the version) and the operating system version.
5. For a hash mismatch: the lines `Show-HashResult` or `compare_hashes` printed.
6. Whether the same step fails a second time.
7. What you did that the guide did not say.

Do **not** write the access token, or any key, in the table, a chat, or an issue. Do
not delete anything to "fix" a failure. The drive, the originals and every folder in
`dogfood` stay as they are until you decide.

### Clean up

When you are done, the originals were never changed. You can delete the folders in
`dogfood` by hand. Obelisk removed nothing. Keep the drive as it is until the results
are recorded: it is the evidence.
