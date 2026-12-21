# Cross-device test: one drive, four devices

A hand test you run yourself to prove the plain (unencrypted) core loop across
machines. One spare drive is **written** on one machine, then **read and restored** on
the others. It also proves par2 repair and a restore with no Obelisk. Encryption, tape
and optical are not part of it.

Every step has an expected result. If you see something else, stop, mark the cell ✗ in
the table at the end, and write down what you saw ("When something fails").

**How this was checked.** Written against commit `dd271ca`. The app was driven through
its web API (not the browser) on one Windows PC, with small made-up files and a folder
standing in for the drive; a second and third copy of Obelisk on the same PC, each with
its own empty catalog, stood in for the other machines. No one clicked through the steps in
a browser for that check, and no second PC was used. Every
PowerShell block below was run with a folder standing in for the drive. The drive-label
lookup in 1.3 was **not** run against a real volume: it was tested only by replacing it
with that folder's path. The bash blocks were run in Git Bash on Windows. Button labels
come from reading `ui/index.html`. The wording of the page names, the status lamp, the
Getting started checklist, the Plan and Write dialogs, the drive-notice, the Jobs
progress line, the Archives page, the folder window and the Restore button (steps 1.1
and A3 to A16) was updated afterwards by reading `ui/index.html` again; those steps
were not clicked through. A step marked **(not tried)** had never been run by
anyone when this guide was written: Mac, NAS, Docker, a real exFAT drive, a drive really
unplugged. The owner has since run part of the laptop steps with a real exFAT drive: see
the table in section 9.

**Order.** First evening: steps A, H, B and S, on the two Windows PCs. Second evening:
C (Mac) and D (NAS). Do them in order; later steps need the drive from A.

## 1. Before you start

### 1.1 What you need

| Device | Role |
|---|---|
| A. Windows laptop | Writes the drive. Scans the originals. |
| B. Windows desktop | Starts with an empty catalog. Reads and restores. |
| C. Mac | Reads and restores. It cannot write the drive today (G1). |
| D. NAS running Obelisk in Docker | Reads and restores. Read the warning at the top of section 7 first. |

- **Test files:** copies, never originals. 30 to 300 files, 200 MB to 2 GB, with a
  folder inside a folder, a name with a space, a file over 100 MB. Use plain English
  letters in names: accents differ between Windows and Mac. Keep all test folders
  inside your user folder, in one folder called `dogfood`, never at the top of a drive
  such as `C:\`.
- **Spare drive, wipeable, formatted exFAT, label `DOGFOOD`.** exFAT is the one format
  all four devices can read. Unplug every other external drive first. In File Explorer,
  open the spare drive and check it holds nothing you want and its size matches the
  drive in your hand. Then right-click it, **Format…**, **exFAT**, label `DOGFOOD`,
  **Start**. If two drives could be the one, stop.
- **Where Obelisk may write (from `destpolicy_*.go`):** Windows: NTFS, exFAT, FAT32
  (exFAT and FAT32 cannot record who may change files, so Obelisk asks first; FAT32
  cannot hold a file over 4 GB). Linux: ext4, XFS, Btrfs, tmpfs, exFAT, FAT, and every
  folder above it must pass too: accepted file system, owned by root or the user
  running Obelisk, not writable by others. Docker overlay, ZFS, network and FUSE are
  refused. macOS: nothing. Reading has no such list.
- **Tools on every device:** `tar` (built in) and `par2`. gpg is not needed. Windows:
  <https://github.com/Parchive/par2cmdline/releases> or `choco install par2cmdline`,
  with `par2.exe` on your `PATH`. Mac: `brew install par2`. Debian or Ubuntu:
  `sudo apt install par2`. Alpine: `apk add par2cmdline`. Check with `par2 --version`.
- **Encryption off.** Never set up encryption on these machines: in **Settings** leave
  the keystores box empty and **Paranoid mode** unticked. The status lamp at the foot of
  the left column then reads "tar · par2 ready · encryption not set up" (with no gpg
  installed it reads "tar · par2 ready · encryption unavailable (no gpg)"; both are
  fine). "setup needed — see Settings" means `tar` or `par2` was not found. In
  **Plan packages…** **Encrypt packages (AES-256)** is then unticked and cannot be ticked,
  and a line under it reads "Encryption is not set up, so packages are planned without
  it."
- **Names in the left column.** The pages are Home, **Archives**, Packages, Volumes,
  Jobs, Settings and others. **How much to show** at the foot has three buttons,
  **Guided**, **Standard** and **Everything**. **Standard** (all the tools) is the one
  this guide uses. The old link `#vault` still opens **Archives**.
- **Browse…** opens your computer's own folder window when Obelisk runs on that
  computer (Windows, Mac). Choose the folder there. The box stays editable, so a folder
  that does not exist yet can still be typed. Only in Docker, or when you reach Obelisk
  from another computer, does the page show its own **Choose a folder** list instead.

### 1.2 One build from one commit

The published pre-releases and the `latest` image in `docker-compose.yml` are old. Do
not use them.

1. On the laptop: `git clone https://github.com/nathansottung/obelisk.git`, then in the
   folder `git fetch origin` and `git rev-parse --short origin/main`. Write that
   commit id in the table; it is `<SHA>` below. Run `git checkout <SHA>`.
2. Install Go. `go.mod` names the toolchain (`go1.27.0` at the time of writing); a Go
   of 1.21 or newer fetches it.
3. Build, in PowerShell:

```powershell
$sha = '<SHA>'
$env:CGO_ENABLED = '0'
go build -trimpath -ldflags "-s -w -X main.appVersion=dogfood-$sha" -o dist\obelisk.exe .
$env:GOOS = 'darwin'; $env:GOARCH = 'arm64'
go build -trimpath -ldflags "-s -w -X main.appVersion=dogfood-$sha" -o dist\obelisk-darwin-arm64 .
Remove-Item Env:GOOS, Env:GOARCH
```

4. Copy `dist\obelisk.exe` to the desktop and the Mac file to the Mac. (Intel Mac:
   `GOARCH = 'amd64'`; `uname -m` tells you.) The NAS builds its own image (section 7).

Every device's start-up line must read `Obelisk dogfood-<SHA>`.

### 1.3 Start, stop, variables

- First start on a device: `.\obelisk.exe -init-config -listen 127.0.0.1:7821 -data "$HOME\dogfood\data"`.
  Later starts: the same without `-init-config`. Stop with Ctrl+C in its window.
  Obelisk keeps its window busy. Use a second window for every other command, on the
  Mac too.
- If the browser tab closes and asks you to sign in, run the same program with
  `-signin` in a second terminal.

Run this in each PowerShell window you use (a new window needs it again):

```powershell
$w = "$HOME\dogfood"
$drive = (Get-Volume -FileSystemLabel DOGFOOD).DriveLetter + ':\'
$pkg = Join-Path $drive 'Dogfood-C0001'
$drive
```

Expected: one drive letter, such as `E:\`. If you see only `:\`, an error, or two
letters, stop.

### 1.4 Hash compare commands

Restored folders hold your files plus one extra file, `manifest-sha256.txt`, which
Obelisk puts in the package. The commands leave it out, and `.DS_Store` (Finder), so a
clean restore matches exactly. They also report a file whose name differs only in
letter case or accent.

PowerShell, paste once per window:

```powershell
function Get-TreeHash($root) {
  $root = (Resolve-Path -LiteralPath $root).Path.TrimEnd('\')
  Get-ChildItem -LiteralPath $root -Recurse -File -Force | ForEach-Object {
    $rel = $_.FullName.Substring($root.Length + 1).Replace('\', '/')
    if ($rel -ne 'manifest-sha256.txt' -and $_.Name -ne '.DS_Store') {
      '{0}  {1}' -f (Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash.ToLower(), $rel
    }
  } | Sort-Object { $_.Substring(66) }
}
function Show-HashResult($expected, $actual) {
  $e = [Collections.Generic.HashSet[string]]::new([StringComparer]::Ordinal)
  $a = [Collections.Generic.HashSet[string]]::new([StringComparer]::Ordinal)
  $expected | Where-Object { $_ } | ForEach-Object { [void]$e.Add($_) }
  $actual | Where-Object { $_ } | ForEach-Object { [void]$a.Add($_) }
  if ($e.Count -eq 0 -or $a.Count -eq 0) { 'MISMATCH: no files were hashed (check the folder path)'; return }
  $bad = 0
  foreach ($l in $e) { if (-not $a.Contains($l)) { "missing or changed: $l"; $bad++ } }
  foreach ($l in $a) { if (-not $e.Contains($l)) { "extra or changed:   $l"; $bad++ } }
  if ($bad) { 'MISMATCH' } else { "MATCH: all $($a.Count) files are identical" }
}
```

Compare two folders: `Show-HashResult (Get-TreeHash $src) (Get-TreeHash $out)`.
Compare with the saved list: `Show-HashResult ([IO.File]::ReadAllLines((Join-Path $drive 'originals-hashes.txt'))) (Get-TreeHash $out)`.
Expected: `MATCH: all N files are identical`.

macOS and Linux (works in `bash` and `zsh`; no comments, so paste it whole).
`compare_hashes` takes the saved list first, then the folder:

```bash
hashes() {
  ( cd "$1" && find . -type f ! -path './manifest-sha256.txt' ! -name .DS_Store | sed 's|^\./||' | LC_ALL=C sort |
    while IFS= read -r f; do
      if command -v sha256sum >/dev/null 2>&1; then sha256sum -- "$f"; else shasum -a 256 -- "$f"; fi
    done ) | sed -E 's/^([0-9a-f]{64}) [ *]/\1  /' | LC_ALL=C sort
}
compare_hashes() {
  t=$(mktemp -d)
  LC_ALL=C sort "$1" > "$t/expected.txt"
  hashes "$2" > "$t/actual.txt"
  if [ -s "$t/actual.txt" ] && diff "$t/expected.txt" "$t/actual.txt"; then echo "MATCH: all $(wc -l < "$t/actual.txt" | tr -d ' ') files are identical"; else echo "MISMATCH"; fi
  rm -rf "$t"
}
```

## 2. First evening, step A: the laptop writes the drive

In PowerShell, in the folder with `obelisk.exe`.

**A1.** `New-Item -ItemType Directory "$HOME\dogfood\source", "$HOME\dogfood\data", "$HOME\dogfood\staging" | Out-Null`.
Copy your test files into `source`. Write down the file count (File Explorer counts
hidden files; so does the scan) and size.

**A2.** Start Obelisk (1.3, with `-init-config`). Expected: `Obelisk dogfood-<SHA> — http://127.0.0.1:7821 …`, and the browser opens signed in. Check `<SHA>`.

**A3.** Click **Start fresh** and answer: any, **One main place**, **External drives**
only, **Standard** under "How much to show" (shows **Volumes** and
**Jobs**), **Most careful**; **Next →**, then **Finish setup ✓**, then **Start the
checklist →**. Expected: **Getting started**, a checklist whose first unfinished step
has a button. Once an archive exists it moves to the top of **Home**, and it stays
there until one copy has been verified (after A11 it should be gone from **Home**).

**A4.** **Settings**, panel **External tools**. Expected: `tar` and `par2` **found**.

**A5.** **Settings**, **Work folder for building backups (staging)**: **Browse…** (the
system's folder window opens when Obelisk runs on this PC), pick `dogfood\staging` and confirm the window, **Save storage settings**. Expected: a saved message and a free-space
line.

**A6.** **Archives**: type `Dogfood` in **New archive name**, **Create archive**, keep
**One main place (like a NAS)**, **Create archive**. Expected: a `Dogfood` row, 0 files.

**A7.** **Scan folder…** on the row, **Browse…** to `dogfood\source`, **Start scan**.
Expected: **Jobs** shows the scan COMPLETED with "N files cataloged", and the row shows
your file count. If the count differs from A1, write down which files.

**A8.** **Plan packages…**: **Target medium** starts on **Choose…**, or on the DOGFOOD
drive if it is the only removable drive plugged in. Either way pick **Custom size…** as
below. **Plan** with no choice made shows "Choose a target medium first." The list shows **Plugged-in drives** first, then **Tape and
disc**, then **Other**. Pick **Custom size…** under **Other**, then **Custom size (GB…)**
a number above your data (`50` for 2 GB), **par2 redundancy %** `10`. **Encrypt packages
(AES-256)** is unticked and greyed out (see 1.1); leave it. **Plan**. Expected:
**Plan created**, "1 package(s)".

**A9.** **Packages**: the row `Dogfood-C0001` has a **plaintext** tag. **Build package**,
**Build now**. Expected: the build job COMPLETES and the rail reads **STAGED**. The
staging folder `Dogfood-C0001` holds the `.tar`, `.tar.par2`, `.tar.vol…par2`,
`.manifest.json`, `RESTORE.txt`, `bagit.txt`, `bag-info.txt`, `manifest-sha256.txt`.

**A10.** Plug in the drive. **Write to volume…**, **Drive or folder to write to** **Browse…** to the
drive. Under **Volume this copy lands on** (it starts on **Choose…**) choose **+ register new volume…**: **Label**
`DOGFOOD-0001`, **Location** `test shelf`. **Kind** starts on **Choose…**; Obelisk may
fill it in from the drive and write "Looks like: … Change it if that is wrong." The
kinds are **Hard drive**, **SSD**, **Flash drive**, **Tape**, **Disc** and **Other**.
Choose the one that fits your spare drive (**Hard drive** or **Flash drive**); leaving
**Choose…** gives "Choose what kind of volume this is". **Write + read-back verify**.
Expected (not tried): a window titled "This drive can't record who may change files",
saying "What we found: … is on an exFAT drive, which can't record who may change
files", "What that means: any account, on any PC this drive is plugged into, could
change or delete your backup copies. Obelisk still reads every copy back and compares
it with the original." and "Who it's fine for: If this drive stays with you and only
your own PCs use it, this is usually fine." A **Details** line is folded away. Under
**Choose one**, pick **Use it anyway**, type `Continue`, **Use this folder**. Any other
notice or a refusal: write down its exact words. If you see "destination volume is
busy", wait and try again.

**A11.** Watch **Jobs**. While a job runs, its line shows a percentage and, in small
type, files done, MB/s, GB done and a time left: "ETA …", "about … left in this step",
or "time unknown" (never blank). Expected: `Write Dogfood-C0001 → … — verified` COMPLETED; the
rail reads **VERIFIED** and the row says **under-protected (1 of 2 copies)**, which is
normal here.

**A12.** Look at the drive. Expected: folder `Dogfood-C0001` with the `.tar`, par2
files, `.manifest.json`, `RESTORE.txt`, `COPY-ID.txt` and the three BagIt files.
`RESTORE.txt` says "This package is stored UNENCRYPTED".

**A13.** **Packages**, **Verify medium**. Expected: **Medium verified ✓**.

**A14.** Laptop only. Save the originals' hashes on the drive. Run the 1.3 variables
and the 1.4 functions, then:

```powershell
$src = "$w\source"
$lines = @(Get-TreeHash $src)
if ((Test-Path -LiteralPath $pkg) -and $lines.Count -gt 0) {
  [IO.File]::WriteAllText((Join-Path $drive 'originals-hashes.txt'), ($lines -join "`n") + "`n")
  $lines.Count
} else { "STOP: nothing was saved. Check the drive letter and that $src holds your files." }
```

Expected: your file count. Obelisk ignores this file.

**A15.** (Not tried with a drive really unplugged.) Eject and unplug the drive. Open
**Archives**: **Find a file** is the first box on the page, above the exports and the
list, and says it also finds files on drives that are not plugged in. Type part of a file
name. Expected: a row with the path, a **Partial** badge, and "1/1 B-verified ·
DOGFOOD-0001 (test shelf) — ✓ verified". **Volumes**, `DOGFOOD-0001`: click the package
name to list its files.

**A16.** Plug the drive back in. **Restore package…**: **Package folder** blank (or the package
folder if the letter changed), **Restore into** `…\dogfood\restore-A` (full path, must
**not exist**), **Only these paths** empty, **Restore** (a line under it says "Repairs with par2 if
needed, decrypts if encrypted, then unpacks."). Expected: a
**Create …\restore-A?** window; click **Create**. The job COMPLETES.

**A17.** Run the 1.3 variables and 1.4 functions, then
`Show-HashResult (Get-TreeHash "$w\source") (Get-TreeHash "$w\restore-A")`.
Expected: `MATCH: all N files are identical`.

**A18.** Stop Obelisk (Ctrl+C).

## 3. First evening, step H: restore with no Obelisk (Windows desktop)

Do this on the desktop **before** you start Obelisk there. Better still, use a PC that
has never had Obelisk. Install `par2` if needed.

**H1.** Plug in the drive. Open `RESTORE.txt` in a text editor. Expected: it lists
`par2 verify Dogfood-C0001.tar.par2` and `tar -xf Dogfood-C0001.tar`.

**H2.** Run the 1.3 variables, then:

```powershell
if (Test-Path -LiteralPath "$pkg\Dogfood-C0001.tar") {
  New-Item -ItemType Directory "$w\hand-restore" | Out-Null
  par2 verify "$pkg\Dogfood-C0001.tar.par2"
  & "$env:SystemRoot\System32\tar.exe" -xf "$pkg\Dogfood-C0001.tar" -C "$w\hand-restore"
} else { "STOP: run the 1.3 variables first and check the drive is plugged in." }
```

Expected: par2 prints `All files are correct, repair is not required.` (exit 0). The
`hand-restore` folder fills with your folders, files and `manifest-sha256.txt`. The
commands read the drive and write only to local disk. If par2 reports damage, stop;
never repair on the drive (copy the folder first, S1). The full path to `tar.exe` is
deliberate: Git's `tar` can come first on `PATH` and fail.

**H3.** Check the payload hash against `RESTORE.txt`, independent of Obelisk:

```powershell
Select-String -Path "$pkg\RESTORE.txt" -Pattern 'Integrity'
(Get-FileHash "$pkg\Dogfood-C0001.tar" -Algorithm SHA256).Hash.ToLower()
```

Expected: the second line equals the hash after `payload` on the `Integrity` line.

**H4.** Paste the 1.4 functions, then
`Show-HashResult ([IO.File]::ReadAllLines((Join-Path $drive 'originals-hashes.txt'))) (Get-TreeHash "$w\hand-restore")`.
Expected: `MATCH: all N files are identical`.

## 4. First evening, step B: the desktop adopts and restores

The desktop has an empty catalog and the drive carries no catalog (G3), so all it can do
is **adopt** the drive.

**B1.** Start Obelisk on the desktop (1.3, with `-init-config`). Expected: the start-up
line shows `dogfood-<SHA>`; the browser opens. Answer the setup as in A3 (**Standard**).

**B2.** **Archives**: create an archive `Dogfood` as in A6. (Adoption needs one.)

**B3.** **Volumes**, **Adopt media…**: **Archive to adopt into** `Dogfood`, **Mounted
medium / folder to scan** **Browse…** to the drive's top folder, **Volume** **+ register
new volume…** with **Label** `DOGFOOD-0001`, **Kind** the same kind as in A10,
**Deep adopt** unticked, **Scan & adopt**. Expected: the job finishes and its summary reads
"adopted 1 · verified 1 · not verified 0 · damaged 0 · skipped-duplicate 0 · unreadable 0".
The package's line in the job's details may also say that the catalog has no record of its
repair files (par2), as in B5.
The Adopt window says a package is marked **ADOPTED-VERIFIED** only if it matches its
manifest, its RESTORE.txt and its par2 set.

**B4.** **Packages**. Expected: `Dogfood-C0001` with an **adopted** tag. **Volumes**,
`DOGFOOD-0001`, click the package name: the file list (from the manifest). Note the
gaps (G3): **Archives** shows 0 files, and **Find a file** finds nothing.

**B5.** **Verify medium**. Expected, in the message: "The data on this copy of
Dogfood-C0001 matches, and it still counts as a copy. Warning: the catalog has no record
of its repair files (par2), so they were not checked, and damage to it may not be
repairable. A new copy has them on record." It is not the plain **Medium verified ✓**.
The hash check in H3, C4 or D3 stays the independent check.

**B6.** **Restore package…** as in A16 with `restore-B`. Expected: the same.

**B7.** Run the 1.3 variables and 1.4 functions, then
`Show-HashResult ([IO.File]::ReadAllLines((Join-Path $drive 'originals-hashes.txt'))) (Get-TreeHash "$w\restore-B")`.
Expected: `MATCH: all N files are identical`. Stop Obelisk.

## 5. First evening, step S: a damaged package, repaired (Windows only)

Do it on either Windows PC. par2 repair is proven on Windows only; the Mac and Linux
cells are n/a. **Never damage the drive.** The copy shares the drive's `COPY-ID.txt`, so
do not run **Verify medium**, **Adopt** or **Verify a medium…** on it: Obelisk would
report "two media hold this copy's ID" and stop crediting the drive's copy. For a second
try, use a new name such as `damage-2` in every path below.

**S1.** Run the 1.3 variables, then:

```powershell
if (Test-Path -LiteralPath "$w\damage") { "STOP: $w\damage already exists. Use a new name." } else { Copy-Item $pkg "$w\damage" -Recurse }
Get-ChildItem "$w\damage" -Name
```

Expected: the `.tar`, par2 files and the rest.

**S2.** Overwrite 4096 bytes in the middle of the **copy**:

```powershell
$f = "$w\damage\Dogfood-C0001.tar"
if (Test-Path -LiteralPath $f) {
  $fs = [IO.File]::Open($f, 'Open', 'ReadWrite')
  [void]$fs.Seek([int64]($fs.Length / 2), 'Begin')
  $junk = [byte[]](,[byte]0xFF * 4096)
  $fs.Write($junk, 0, $junk.Length)
  $fs.Close()
} else {
  "STOP: there is no damaged copy at $f. Do S1 first."
}
```

Expected: no output. Your test data must be more than a few KB.

**S3.** Check that the path holds `damage`, then:
`par2 verify "$w\damage\Dogfood-C0001.tar.par2"; $LASTEXITCODE`.
Expected: `Target: "Dogfood-C0001.tar" - damaged. Found … data blocks.`,
`Repair is required.`, `Repair is possible.`, and `1`.

**S4.** `par2 repair "$w\damage\Dogfood-C0001.tar.par2"; $LASTEXITCODE`. Expected:
`Repair complete.` and `0`. A file `Dogfood-C0001.tar.1` holds the damaged bytes.

**S5.** Run the S3 command again. Expected: `All files are correct, repair is not required.` and `0`.

**S6.** Restore from the repaired copy and compare (1.4 functions loaded):

```powershell
if (Test-Path -LiteralPath "$w\damage\Dogfood-C0001.tar") {
  New-Item -ItemType Directory "$w\damage-restore" | Out-Null
  & "$env:SystemRoot\System32\tar.exe" -xf "$w\damage\Dogfood-C0001.tar" -C "$w\damage-restore"
  Show-HashResult ([IO.File]::ReadAllLines((Join-Path $drive 'originals-hashes.txt'))) (Get-TreeHash "$w\damage-restore")
} else { "STOP: run the 1.3 variables first and check S1 made the damaged copy." }
```

Expected: `MATCH: all N files are identical`.

**S7 (optional).** Start Obelisk again (the A2 command without `-init-config`). On a
fresh damaged copy (`damage-2`, S1 and S2), **Restore package…** with **Package folder** = that
folder and a new **Restore into**. Expected: the job COMPLETES and the hashes match. Obelisk
repairs a copy in its own work folder and leaves yours alone. The finished job says
**Repaired.**: the copy was damaged, Obelisk repaired it in its own work folder, the restored
files come from the repaired data, and the damaged copy itself was not changed and still needs
replacing or repairing. Before it copies anything it checks that the output drive has room for
the repair (about two payloads, the repair files, the unpacked files, and the largest of them again while files are placed) and stops with the amount needed if not. The finished job also says how many files it restored and where.
The matching hashes are still the proof.

## 6. Second evening, step C: the Mac

The Mac cannot write the drive (G1) and restores only into a **new folder** (G2).

**C1.** Plug in the drive. Expected: `/Volumes/DOGFOOD`. Obelisk does not write to it,
but macOS may add hidden files. To stop that: `diskutil unmount /Volumes/DOGFOOD`, then
`diskutil mount readOnly` with the device name from `diskutil list`. (not tried)

**C2.** Install par2 (1.1). `par2 --version` prints a version. (not tried)

**C3.** In Terminal, in the folder with the binary:

```bash
chmod +x ./obelisk-darwin-arm64
xattr -d com.apple.quarantine ./obelisk-darwin-arm64
mkdir -p "$HOME/dogfood/data"
```

The `xattr` line may say there is no such attribute; that is fine. (not tried)

**C4.** Do the hand restore first, before Obelisk runs, with the drive's own files.
Paste the 1.4 bash block first; `compare_hashes` needs `originals-hashes.txt` from the
drive:

```bash
PKG="/Volumes/DOGFOOD/Dogfood-C0001"
mkdir -p "$HOME/dogfood/hand-restore" && par2 verify "$PKG/Dogfood-C0001.tar.par2" && tar -xf "$PKG/Dogfood-C0001.tar" -C "$HOME/dogfood/hand-restore"
grep Integrity "$PKG/RESTORE.txt"
shasum -a 256 "$PKG/Dogfood-C0001.tar"
compare_hashes /Volumes/DOGFOOD/originals-hashes.txt "$HOME/dogfood/hand-restore"
```

Expected: par2 prints `All files are correct, repair is not required.`; the `shasum`
hash equals the one after `payload` on the `Integrity` line; `MATCH: all N files are
identical`. (not tried)

**C5.** Start Obelisk: `./obelisk-darwin-arm64 -init-config -listen 127.0.0.1:7821 -data "$HOME/dogfood/data"`.
Expected: `Obelisk dogfood-<SHA> …` and the browser opens. If macOS refuses, allow it in
**System Settings → Privacy & Security**. (not tried)

**C6.** Answer the setup as in A3 (**Standard**), then do B2 to B5 as written, with
**Mounted medium / folder to scan** `/Volumes/DOGFOOD`. Expected: the same results.
(not tried)

**C7.** **Restore package…**, **Restore into** `/Users/<your-account>/dogfood/restore-C`
**typed by hand** (**Browse…** lists only existing folders). It must not exist; `dogfood`
must. Expected: no **Create** window; the job COMPLETES. An existing folder is refused:
that is G2, not a failure. (not tried)

**C8.** In a second Terminal window (paste the 1.4 block again if it is a new window):
`compare_hashes /Volumes/DOGFOOD/originals-hashes.txt "$HOME/dogfood/restore-C"`.
Expected: `MATCH`. Stop Obelisk. (not tried)

## 7. Second evening, step D: the NAS in Docker

**Read this first.** On Docker's usual storage (`overlay2`) Obelisk in a container is
**expected to refuse** every restore and write to a mounted folder. This was found by
reading `destpolicy_linux.go`, not by trying it. The guard checks every parent folder up
to `/`, and `/` in a container is the overlay, which it refuses. It also refuses a folder
not owned by root or writable by others. So the proof on the NAS is the **hand restore**
(D1 to D3). The in-app attempt (D4 to D7) is optional and last; it records the exact
message. Never change the permissions of a share. Make a **new, empty** folder for this
test and mount only that one.

**D1.** Mount the drive on the NAS (it must support exFAT) and make a new empty folder
for the restore. Run, with the two paths replaced and checked:

```bash
docker run --rm -it --mount type=bind,source=/PATH/TO/THE/MOUNTED/DRIVE,target=/drive,readonly --mount type=bind,source=/PATH/TO/A/NEW/RESTORE/FOLDER,target=/out alpine:3.20 sh -c 'test -z "$(ls -A /out)" || { echo "STOP: the restore folder is not empty"; exit 1; }; apk add --no-cache par2cmdline tar && par2 verify /drive/Dogfood-C0001/Dogfood-C0001.tar.par2 && tar -xf /drive/Dogfood-C0001/Dogfood-C0001.tar -C /out'
```

The drive's mount must end in `readonly`. Docker stops with an error if either path
does not exist. It cannot tell a wrong folder from the right one, so check both. If the
restore folder is not empty, the command prints STOP and restores nothing. Expected: par2 prints `All
files are correct, repair is not required.` and the restore folder fills. (not tried)

**D2.** On the NAS host, with the 1.4 bash block pasted:
`compare_hashes /PATH/TO/THE/MOUNTED/DRIVE/originals-hashes.txt /PATH/TO/A/NEW/RESTORE/FOLDER`.
Expected: `MATCH`. (not tried)

**D3.** `grep Integrity` on the drive's `RESTORE.txt` and `sha256sum` of the `.tar`, as
in C4. Expected: the hashes agree. (not tried)

**D4 (optional).** Build the image from the same commit. On the laptop
`git archive --format=tar.gz -o obelisk-<SHA>.tar.gz <SHA>`; copy it to the NAS, then:

```bash
mkdir -p ~/dogfood
mkdir -p ~/obelisk-src && tar -xzf obelisk-<SHA>.tar.gz -C ~/obelisk-src
cd ~/obelisk-src && docker build --build-arg VERSION=dogfood-<SHA> -t obelisk-dogfood:<SHA> .
printf 'OBELISK_AUTH_TOKEN=%s\n' "$(openssl rand -hex 32)" > ~/dogfood/obelisk.env
chmod 600 ~/dogfood/obelisk.env
```

Without `--build-arg` the version reads `docker`. The token file stays outside the build
folder and out of every chat and table. (not tried)

**D5 (optional).** One-time setup. Stop it from a second terminal with
`docker stop obelisk-init`:

```bash
docker run --rm --name obelisk-init --pull never --env-file ~/dogfood/obelisk.env -v dogfood-data:/data -v dogfood-staging:/staging obelisk-dogfood:<SHA> -listen 127.0.0.1:7821 -data /data -init-config
```

Expected: `Obelisk dogfood-<SHA> …`. (not tried)

**D6 (optional).** Run it. The container listens on `0.0.0.0` and refuses to start
without the token. This test scans no sources; if you add one, end its mount in `:ro`.

```bash
docker run -d --name obelisk-dogfood --pull never --env-file ~/dogfood/obelisk.env -p 7821:7821 -v dogfood-data:/data -v dogfood-staging:/staging --mount type=bind,source=/PATH/TO/THE/MOUNTED/DRIVE,target=/drive,readonly --mount type=bind,source=/PATH/TO/A/NEW/RESTORE/FOLDER,target=/restore obelisk-dogfood:<SHA> -listen 0.0.0.0:7821 -data /data
```

Expected: `docker logs obelisk-dogfood` shows `auth: ON — access token required`. Open
`http://<nas-address>:7821` and paste the token. Answer the setup as in A3
(**Standard**), then do B2 to B5 with **Mounted medium** `/drive`. (not tried)

**D7 (optional).** Run `docker info --format '{{.Driver}}'` and write down the answer.
Then try the restore into `/restore/restore-D`. Expected with `overlay2`, `overlayfs`,
`fuse-overlayfs`, `aufs` or `zfs`: Obelisk **refuses**, no **Create** window opens and no
job starts (G5). Write down the exact message and mark the cell n/a (G5). With `btrfs` it
can work, if the folder is owned by root and others cannot write to it. If it works,
run `compare_hashes /PATH/TO/THE/MOUNTED/DRIVE/originals-hashes.txt /PATH/TO/A/NEW/RESTORE/FOLDER/restore-D`.
(not tried)

**D8.** (not tried) Clean up the optional part: `docker stop obelisk-dogfood`,
`docker rm obelisk-dogfood`, `docker volume rm dogfood-data dogfood-staging`, and delete
`~/dogfood/obelisk.env`.

## 8. Known gaps

| # | Gap and reason |
|---|---|
| G1 | **The Mac cannot be the writing machine.** Mirror, Back up changes and plan jobs are refused on macOS (`destpolicy_other.go`). A package **Write to volume…** takes another path (`openOutFolderUnguarded`, `outfolder.go`) that the guard does not refuse. It does not check the file system or who else can change the folder. CI only builds for macOS. Untested, so this guide does not use it. |
| G2 | **A Mac restore must go into a folder that does not exist.** **Browse…** cannot pick one. `restore_guard.go`. |
| G3 | **The drive carries no catalog.** A second machine can only adopt it. Its **Archives** table shows 0 files and **Find a file** finds nothing; the files show only under **Volumes**. |
| G4 | **An adopted package may have no record of its repair files.** The Adopt window says it checks a package against its manifest, `RESTORE.txt` and par2 set, but this catalog did not make the package, so **Verify medium** may say the par2 files were not checked (B5). Restore still repairs through par2. H3, C4 and D3 compare by hand as an independent check. |
| G5 | **Obelisk in a container cannot restore or write to a mounted folder on Docker's usual storage.** `destpolicy_linux.go` checks every parent up to `/`, and `/` in a container is the overlay. Found by reading, not tried. The README and the refusal text still say to mount a host folder. |
| G6 | **A NAS that cannot mount exFAT cannot be tested with the drive.** Not an Obelisk limit. Mark the cell ✗ with the reason; do not copy the folder to a NAS volume and call it a pass. |
| G7 | **A moved drive letter makes "Verify medium" and "Restore package…" report "payload not found"** (they use the recorded place). Type the new package folder in **Package folder**, or use **Verify a medium…**. |

## 9. Pass/fail table

✓ pass, ✗ fail, n/a not applicable. An empty cell has no result yet. `G1` and the others
are in section 8.

Laptop results so far, as the owner reported them on 2026-12-20: "laptop scan, build, exFAT
write, offline search and restore passed; 105 files matched". Only the cells those words
cover are ticked. The S7 cell comes from the damage test below.

| Check | A laptop | B desktop | C Mac | D NAS |
|---|---|---|---|---|
| Start-up line shows `dogfood-<SHA>` | | | | n/a if only D1 to D3 |
| Scan count equals source (A1, A7) | scan passed; count not reported | n/a | n/a | n/a |
| Plan encryption off; row says plaintext (A8, A9) | | n/a | n/a | n/a |
| Build reaches STAGED (A9) | ✓ | n/a | n/a | n/a |
| Write reaches VERIFIED (A10, A11) | ✓ | n/a | n/a (G1) | n/a |
| Drive holds the expected files (A12) | | | | |
| Verify medium passes (A13, B5, C6, D6) | | | | n/a if only D1 to D3 |
| Find a file by name, drive unplugged (A15) | ✓ | n/a (G3) | n/a (G3) | n/a (G3) |
| Hand restore: par2 verify, tar, hash matches RESTORE.txt (H2, H3, C4, D1, D3) | n/a | | | |
| Hand restore hashes equal the originals (H4, C4, D2) | n/a | | | |
| Adopt: one adopted package (B3, C6, D6) | n/a | | | n/a if only D1 to D3 |
| Full restore into a new folder (A16, B6, C7, D7) | ✓ | | | n/a (G5) unless D7 works |
| Restored hashes match (A17, B7, C8, D7) | ✓ 105 files | | | n/a (G5) unless D7 works |
| Damaged copy: par2 verify fails (S3) | | | n/a | n/a |
| par2 repair, then verify passes (S4, S5) | | | n/a | n/a |
| Restore from repaired copy matches (S6) | | | n/a | n/a |
| Obelisk repairs during restore (S7, optional) | ✓ 105 files, second try | | n/a | n/a |

### Damage test on the laptop, 2026-12-20

Reported by the owner. Build `dogfood-4128c74`, exFAT flash drive, 105 files, 7.3 GB. It
differed from step S: the damage was made on the drive itself, not on a copy of the
package, and Obelisk did the checking and the repair. S3 to S6, which use `par2` by hand,
were not reported, so their cells stay empty.

| What was done | Result |
|---|---|
| 4096 bytes overwritten in the middle of the tar on the drive | SHA-256 of the damaged tar: `C1DFD68E593FE3718F38C510F3185E578C142E9D75F6B11D4597D31C2577A6C6` |
| **Verify a medium**, level B | ✓ Found the damage: CHECK FAILED, 0/1 ok. It did not say the package could be repaired |
| First restore | ✗ Failed partway: the disk filled up during the repair copy. Nothing had checked the space first |
| Second restore, after freeing space | ✓ Ran "par2 repair (on a copy)" and COMPLETED. It never said that it had repaired |
| Restored files against `originals-hashes.txt` | ✓ 105 of 105 match |
| Tar on the drive afterwards | ✓ Same SHA-256 as before the restore, so Obelisk did not change it. That copy is still damaged |

par2 repair is proven on Windows only, so the Mac and NAS cells for the damage rows are
n/a. Step S runs on either Windows PC; put the result in that PC's column.

| Record | Value |
|---|---|
| Date | |
| Commit `<SHA>` | |
| Drive: make, size, format | exFAT; make and size not recorded |
| File count and size | 105 files on the laptop run; size not recorded |
| Notes | |

### When something fails

Write down: the step number and device; the exact words on screen (and a screenshot);
the last 20 lines of Obelisk's window (`docker logs --tail 20 obelisk-dogfood` on the
NAS). Never write the access token anywhere. Do not delete anything to fix a failure.
Obelisk removed nothing; the originals were never changed. Keep the drive until the
results are recorded.
