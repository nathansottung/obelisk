# Internal test checklist: Windows, unencrypted

This is the checklist for the Windows internal build. It walks one small backup
from install to restore, on Windows only, with **no encryption**. Encryption,
keystores, the Keys page, tape, Linux and Mac are not part of this build's test.
Leave encryption off at every step.

This checklist is for the package that `scripts/build-windows.ps1` makes: a zip named
`obelisk-windows-amd64-<version>.zip` with `obelisk.exe` in it and a one-line
`SHA-256SUMS.txt`. A release zip differs: it is named `obelisk-windows-<arch>.zip`
with no version, its program is `obelisk-windows-<arch>.exe`, and its
`SHA-256SUMS.txt` has seven lines (six zips and the source tarball), so pick the line
for your zip.

For each step: do what **Do** says, compare with **Expect**, and tick **Pass** or
**Fail**. **Unexpected looks like** lists what to write down if it happens. Put the
exact words from the screen in the notes line. Keep going after a fail unless the
step says to stop.

## Rules

- **Test data only.** Everything you back up, damage or restore in this checklist
  comes from step 3.1. Never point Obelisk at your own photos or documents, and
  never use a drive that holds files you need.
- **Damage only the copy.** Step 10 changes one byte. It does that to a copy of the
  package that step 10 makes for the purpose, never to your source files, to the
  copy Obelisk wrote, or to the disc.
- Use a USB drive with nothing on it that you need. Obelisk only adds folders to a
  drive, but a drive in a test is a drive that can go wrong.
- Use `C:` for everything that is not the test drive or the disc. The test folder is
  `C:\ObeliskTest`.
- Windows PowerShell 5.1 is enough for every command here. Open it from the Start
  menu as yourself, not as administrator.

## What you need

- **A PC that has never run Obelisk as the user who does this test.** On PC 1 and
  PC 2, `%USERPROFILE%\.obelisk` (and `%USERPROFILE%\.mnemo`) must not exist. Check in
  PowerShell with `Test-Path $HOME\.obelisk, $HOME\.mnemo`: both must print `False`. If
  one exists, stop. Use another PC, or a new Windows user account made for the test.
  This checklist writes settings and records into that folder.
- A Windows PC (**PC 1**) with a Blu-ray writer and a blank BD-R.
- A USB drive formatted **exFAT**. To check, right-click the drive in File Explorer,
  choose **Properties**, and read *File system*.
- A second Windows PC (**PC 2**) with a USB port.
- The test package, `obelisk-windows-amd64-<version>.zip`, and `SHA-256SUMS.txt`.
- `par2` on both PCs (`choco install par2cmdline`, or the Parchive download).
  Windows 10 and 11 already have `tar`.
- ImgBurn on PC 1, for the disc in step 7. Another burner works if this build
  accepts its command (see step 7.1).

In the commands below, change `X:` to your USB drive's letter and `Y:` to your
Blu-ray writer's letter.

## 1. Install

### 1.1 Check the zip

- **Do:** Put the zip and `SHA-256SUMS.txt` in one folder. Open PowerShell there and
  run:

  ```powershell
  Get-Content .\SHA-256SUMS.txt
  (Get-FileHash .\obelisk-windows-amd64-*.zip -Algorithm SHA256).Hash
  ```

- **Expect:** The file has one line: a long hash, two spaces, the zip's name. The
  second command prints the same hash. Upper or lower case does not matter.
- **Unexpected looks like:** The hashes differ, or the file names a different zip.
  Stop and report it. Do not run this build.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 1.2 Unzip

- **Do:** Right-click the zip, choose **Extract All…**, and extract to a new folder,
  `C:\ObeliskTest\app`.
- **Expect:** Six files: `obelisk.exe`, `Start Obelisk.cmd`, `README.md`, `LICENSE`,
  `RESTORE_RUNBOOK.md` and `INTERNAL-TEST.md`.
- **Unexpected looks like:** A file is missing, there is a folder inside the folder,
  or Windows says the zip is damaged.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 1.3 Start Obelisk

- **Do:** Double-click `Start Obelisk.cmd`. If a blue box says **Windows protected
  your PC**, click **More info**, then **Run anyway**. (The build is not signed.)
- **Expect:** A black window opens and prints a line like
  `Obelisk <version> — http://127.0.0.1:7821`, then a line saying it is opening your
  browser. Your browser opens on **Home** and is signed in. The black window stays
  open: it is the program. If the setup questions do not appear (step 2.1), stop:
  this PC has been used with Obelisk before.
- **Unexpected looks like:**
  - The black window closes at once, or says `Obelisk.exe is not in this folder`.
  - The window says the address is in use, or that another Obelisk owns the data
    folder.
  - The browser shows **Sign-in required** and nothing else. In PowerShell, in
    `C:\ObeliskTest\app`, run `.\obelisk.exe -signin`.
  - Windows Firewall asks to let Obelisk reach the network. Choose **Cancel** and
    write it down.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 1.4 Check the version

- **Do:** Read the version in the black window. Read it again in the browser, under
  **OBELISK** at the top of the left menu (it says `archival backup · <version>`).
  Compare both with the zip's file name.
- **Expect:** The same version in all three places. It includes a short commit
  (after a `+`, or after a `g` in a name like `v0.9.1-624-gabc1234`) and does not
  end in `-dirty`. Write it in the results block at the end.
- **Unexpected looks like:** The versions differ, or say `unstamped`, `0.9.0-dev` or
  `-dirty`.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 1.5 Stop and start again

- **Do:** Click the black window and press **Ctrl+C**. Wait for it to print that it
  is saving the catalog and stopping, and for the window to end. Double-click
  `Start Obelisk.cmd` again.
- **Expect:** It starts as before and the browser opens on **Home**. The first-time
  setup questions of step 2.1 show again, because nothing is set up yet. If the setup questions do not appear, stop.
- **Unexpected looks like:** An error about the configuration or the data folder.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 2. Set up

### 2.1 The setup questions

- **Do:** On **Home**, the first screen is **Setting up — fresh, or from a backup?**.
  Click **Start fresh**. Answer:
  1. *What kind of data are you protecting?* **A mix of things**, then **Next →**
  2. *Where does it mainly live right now?* **One main place**, then **Next →**
  3. *What will you back up TO?* Tick **External drives** and **Blu-ray / DVD**,
     then **Next →**
  4. *How much to show.* **Everything**, then **Next →**
  5. *How careful should checking be?* **Most careful**, then **Finish setup ✓**.

  Then click **Start the checklist →**.
- **Expect:** A page headed **You’re set up ✓** lists your answers. After the button,
  **Home** shows **Getting started**: a checklist with steps for the tools, the
  staging folder, the archive, the scan, the plan, the build and a verified copy.
  The left menu shows every page, including **Burn**, **Volumes** and **Jobs**.
- **Unexpected looks like:** The questions come back after you finish. The menu
  still hides **Burn** or **Volumes**. A red error box.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 2.2 The tools

- **Do:** Open **Settings** and find **External tools**.
- **Expect:** **tar** and **par2** show **found**. **gpg** may show **not
  installed**: that is fine, this test has no encryption. The lamp at the bottom of
  the left menu says `tar · par2 ready · encryption not set up` (or `… encryption
  unavailable (no gpg)` without gpg).
- **Unexpected looks like:** **par2** or **tar** shows **not installed**, or the lamp
  says **setup needed — see Settings**. Install par2, reopen **Settings**, and note
  it if it still does not change.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 2.3 The staging folder

- **Do:** In **Settings**, under **Storage & staging**, type
  `C:\ObeliskTest\staging` in **Work folder for building backups (staging)**. The
  folder does not exist yet: click **Create this folder** under the box, then **Save
  storage settings**.
- **Expect:** A message under the box says the folder was made, and the page says the
  settings were saved. On **Home**, the step **Set a staging folder** is ticked.
- **Unexpected looks like:** An error about the folder. (Nothing is created until you
  click the button; that is correct.)
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 3. Scan

### 3.1 Make the test data

- **Do:** In PowerShell, run this. It makes 17 files, about 144 MiB, with random
  contents, and a list of their hashes:

  ```powershell
  $src = 'C:\ObeliskTest\source'
  New-Item -ItemType Directory -Force -Path "$src\2024\Shoot A", "$src\2024\Shoot B", "$src\Docs" | Out-Null
  $rng = New-Object System.Security.Cryptography.RNGCryptoServiceProvider
  function New-RandomFile([string]$Path, [int]$MB) {
    $buf = New-Object byte[] 1048576
    $s = [System.IO.File]::Create($Path)
    try { for ($i = 0; $i -lt $MB; $i++) { $rng.GetBytes($buf); $s.Write($buf, 0, $buf.Length) } } finally { $s.Close() }
  }
  foreach ($n in 1..8) { New-RandomFile "$src\2024\Shoot A\IMG_$n.NEF" 12 }
  foreach ($n in 1..6) { New-RandomFile "$src\2024\Shoot B\IMG_$n.NEF" 8 }
  'Notes for the test.' | Set-Content "$src\Docs\notes.txt"
  'Budget, test data only.' | Set-Content "$src\Docs\Budget 2024.txt"
  'A name with an apostrophe.' | Set-Content "$src\Docs\O'Brien notes.txt"
  Get-ChildItem $src -Recurse -File | Get-FileHash -Algorithm SHA256 | ForEach-Object { $_.Hash } | Sort-Object | Out-File C:\ObeliskTest\source-hashes.txt -Encoding ascii
  (Get-Content C:\ObeliskTest\source-hashes.txt).Count
  ```

- **Expect:** The last line prints `17`.
- **Unexpected looks like:** Red error text, or a number other than 17.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 3.2 Create the archive

- **Do:** Open **Archives**. In the box *New archive name (e.g. Family Archive or
  Client Work)* type `Internal Test`, then click **Create archive**.
- **Expect:** A row **Internal Test** appears in the table, with 0 files and a green
  **Scan folder…** button.
- **Unexpected looks like:** No row, or a red message.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 3.3 Scan the test folder

- **Do:** Click **Scan folder…** on the row. In **Scan into “Internal Test”**, click
  **Browse…** next to *Folder to catalog* and choose `C:\ObeliskTest\source`, then
  click **Start scan**.
- **Expect:** The message *Scan started — see Jobs*, and the **Jobs** page opens. The
  scan job reaches **COMPLETED** within a minute or so. On **Archives**, the row
  shows **17** files and about **0.15 GB**.
- **Unexpected looks like:** The job stops at **FAILED** or **INTERRUPTED**. The file
  count is not 17. The job is still **RUNNING** after five minutes.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 4. Plan

### 4.1 Plan one package for a Blu-ray

- **Do:** On **Archives**, click **Plan packages…** on the row. In **Plan packages for
  “Internal Test”**, set **Target medium** to **Blu-ray 25 GB** (under *Tape and
  disc*). Leave **par2 redundancy %** at `10`. Make sure **Encrypt packages
  (AES-256)** is **not** ticked. It is greyed out and unticked, with a note, when
  encryption is not set up. Click **Plan**.
- **Expect:** A page **Plan created** with *This plan: 1 package(s) → 1 media of
  BD-R25*, a largest package of about 0.15 GB, and a staging line that does not warn
  of too little room. Click **Go to Packages →**.
- **Unexpected looks like:** More than one package. A message that encryption is
  required. A red staging line.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 5. Build

### 5.1 Build the package

- **Do:** On **Packages**, find the new package and write its name down: you need it
  in steps 6 to 12. It carries a **plaintext** tag. Click **Build package**, read the
  staging need, then click **Build now**.
- **Expect:** *Build started — see Jobs*. The job finishes. On **Packages** the
  lifecycle bar reaches **STAGED** and the row offers **Write to volume…**. In
  `C:\ObeliskTest\staging` there is a folder with the package's name.
- **Unexpected looks like:** The bar turns red (**FAILED**). The tag says
  **AES-256**. The build runs for more than ten minutes.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 6. Write to exFAT

### 6.1 Write the package to the USB drive

- **Do:** Plug in the USB drive. On **Packages**, click **Write to volume…** on the
  package. In **Drive or folder to write to** type `X:\Obelisk-test` (or use
  **Browse…**). Two windows may appear; read each:
  - **Create this folder?**: click **Create folder**.
  - **This drive can't record who may change files**: choose **Use it anyway**, type
    `Continue`, and click **Use this folder**.

  Under **Volume this copy lands on** choose **+ register new volume…** and fill in
  **Label** `TEST-EXFAT`, **Kind** as offered (Obelisk preselects one; correct it if
  wrong), **Location** `test bench`, **Offsite** not ticked. Click **Write +
  read-back verify**.
- **Expect:** *Write started — see Jobs*. On **Jobs** the write shows its speed (MB/s)
  and ends **VERIFIED** in green. On **Packages** the bar reaches **VERIFIED** and the
  package's copies line names **TEST-EXFAT** as verified. The folder
  `X:\Obelisk-test\<package name>` holds the package's `.tar`, its `.par2` files, its
  manifest, `RESTORE.txt` and `COPY-ID.txt`.
- **Unexpected looks like:** The job ends **FAILED** or **CHECK FAILED**. It ends
  **COMPLETED** but the package is not **VERIFIED**. A warning that the drive is the
  same disk as your source files. Files are missing from the folder.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 6.2 Check Home

- **Do:** Open **Home**.
- **Expect:** The **Getting started** checklist is gone (it stays only until one copy
  is verified). **Internal Test** is listed with its health.
- **Unexpected looks like:** The checklist is still there with a step undone that you
  did.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 7. Write to Blu-ray

### 7.1 Set the burn command (once)

- **Do:** Put the blank BD-R in the writer. Open **Settings**, scroll to
  **Advanced**, and find **Discs — burning & repair**. In **Disc-burning command**
  enter this on one line, with `Y:` changed to your writer's letter and the path
  changed if ImgBurn is somewhere else (**Use the suggested command** fills in the
  same line with `E:`). The `/FILESYSTEM`, `/UDFREVISION` and `/ROOTFOLDER` options have
  not been tried on a real disc yet: write down anything ImgBurn says about them:

  ```
  "C:\Program Files (x86)\ImgBurn\ImgBurn.exe" /MODE BUILD /BUILDOUTPUTMODE DEVICE /BUILDINPUTMODE STANDARD /DEST Y: /SRC "{SRC}" /VOLUMELABEL "{LABEL}" /FILESYSTEM "UDF" /UDFREVISION "2.50" /ROOTFOLDER YES /START /CLOSESUCCESS /NOIMAGEDETAILS
  ```

  In **Folder to re-read a burned disc from (optional)** type `Y:\`. Click **Save
  advanced settings** at the bottom of that section. A box asks you to type
  `Confirm`: type it and click **OK**.
- **Expect:** The settings save, and the command is still in the box when you reopen
  **Settings**.
- **Unexpected looks like:** *Burn command not changed*, or a message that the command
  must run a disc burner. The box is empty after you reopen the page.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 7.2 Make the burn queue

- **Do:** Open **Burn** and click **Create burn queue…**. In **New burn queue** choose
  the archive **Internal Test** and **Blu-ray 25 GB**, then click **Gather
  packages**. Confirm the box that asks if you want to create a burn queue.
- **Expect:** A queue with one square, and the line *Next: <package name> (0.15 GB)*.
- **Unexpected looks like:** An error, or a queue with no squares.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 7.3 Burn the disc

- **Do:** Click **Insert blank → Burn next disc (1/1)**. In **Burn next disc:
  <package name>**, under **Volume this copy lands on** choose **+ register new
  volume…** and enter **Label** `TEST-BD-1`, **Kind** **Disc**, **Location** `test
  bench`. Click **Burn this disc**. When ImgBurn finishes, label the disc
  `TEST-BD-1` (the window shows the label to write), and leave it in the writer or
  put it back.
- **Expect:** *Burn started — see Jobs*, a progress bar and speed on **Jobs**, and the
  square turns green. **Burn** says *All discs burned ✓*. The disc, opened in File
  Explorer, holds the package files, either at the top or in a folder named after the
  package. The package's copies line on **Packages** now names **TEST-BD-1** (it may
  say *verify to confirm*; step 9.2 does that).
- **Unexpected looks like:** A red square, or a message that the burner could not
  start. ImgBurn opens and waits for you. The disc is empty.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 8. Offline search

### 8.1 Search with the drive unplugged

- **Do:** In File Explorer, right-click the USB drive and choose **Eject**. Take the
  disc out of the writer. On **Archives**, in **Find a file**, type `IMG_3` in *path
  contains…*.
- **Expect:** Two matches, `IMG_3.NEF` under `Shoot A` and under `Shoot B`, each with
  its size, a protection badge and a copies line such as *verified on 2 volumes, 2
  copies listed · TEST-EXFAT (test bench) · TEST-BD-1 (test bench)*. The page says
  the search reads the catalog, so it also finds files on drives that are not
  plugged in.
- **Unexpected looks like:** *No matches*. An error saying a drive is missing.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 8.2 Search by hash

- **Do:** Open `C:\ObeliskTest\source-hashes.txt`, copy the first 12 characters of
  any line, and paste them into *hash (exact or prefix)*.
- **Expect:** Exactly one file.
- **Unexpected looks like:** *No matches*, or more than one file.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 8.3 Restart with the drive still out

- **Do:** Press **Ctrl+C** in the black window, wait for it to stop, and double-click
  `Start Obelisk.cmd` again. Open **Archives**, then **Packages**.
- **Expect:** The archive still shows 17 files. The package is still there, with its
  copies on **TEST-EXFAT** and **TEST-BD-1**. Obelisk does not mark a copy bad just
  because its drive is unplugged.
- **Unexpected looks like:** An empty archive list, a missing package, or a copy
  marked failed.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 9. Verify

### 9.1 Verify the USB drive

- **Do:** Plug the USB drive back in. Open **Verify**, click **Verify a medium…**, type
  `X:\Obelisk-test` in *Mounted medium / folder to scan*, leave the level at **B —
  Full**, and click **Verify everything found**.
- **Expect:** *Verify campaign started — see Jobs*. The job ends **VERIFIED** in
  green. **Packages** shows the copy on **TEST-EXFAT** as verified, with today's
  date.
- **Unexpected looks like:** **CHECK FAILED**. A message that no cataloged packages
  were found. The package loses a verified copy.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 9.2 Verify the disc

- **Do:** Put the disc in the writer. Click **Verify a medium…** again, type `Y:\` (or `Y:\<package name>\` if the files are in a folder),
  level **B**, and click **Verify everything found**.
- **Expect:** The job ends **VERIFIED**. **Packages** shows the copy on **TEST-BD-1**
  as verified, so the package has two verified copies.
- **Unexpected looks like:** **CHECK FAILED**, or a message that no cataloged package
  was found on a disc that holds the package.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 10. Damage and repair

This step changes one byte, in a copy that you make here on the USB drive. It does
not touch the copy Obelisk wrote, the disc or `C:\ObeliskTest\source`.

### 10.1 Make a damaged copy

- **Do:** In PowerShell, with the USB drive plugged in, replace `<package name>` with
  the name from step 5.1:

  ```powershell
  $Pkg  = '<package name>'
  $Real = "X:\Obelisk-test\$Pkg"
  $Test = "X:\Obelisk-damage-test\$Pkg"
  New-Item -ItemType Directory -Force -Path "X:\Obelisk-damage-test" | Out-Null
  Copy-Item -LiteralPath $Real -Destination $Test -Recurse
  Remove-Item -LiteralPath "$Test\COPY-ID.txt"
  $fs = [System.IO.File]::Open("$Test\$Pkg.tar", 'Open', 'ReadWrite')
  $fs.Position = [long]($fs.Length / 2)
  $b = $fs.ReadByte()
  $fs.Position = [long]($fs.Length / 2)
  $fs.WriteByte(($b -bxor 255))
  $fs.Close()
  ```

  (`COPY-ID.txt` is removed so Obelisk does not take the test copy for the real one.)
- **Expect:** No red text. The folder `X:\Obelisk-damage-test\<package name>` exists
  and its `.tar` is the same size as the original.
- **Unexpected looks like:** An error opening the `.tar`. If the package's files are
  named differently, list the folder with `Get-ChildItem` and adjust the name.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 10.2 Verify the damaged copy

- **Do:** On **Verify**, click **Verify a medium…**, type `X:\Obelisk-damage-test`,
  level **B**, and click **Verify everything found**.
- **Expect:** The job ends **CHECK FAILED**. On **Packages** the real copy on
  **TEST-EXFAT** is unchanged and still verified: the damaged folder is not one of
  the registered copies.
- **Unexpected looks like:** The job ends **VERIFIED** or **COMPLETED**. The real
  copy turns red, or the package loses a verified copy.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 10.3 Repair the copy by hand

- **Do:** In PowerShell:

  ```powershell
  cd "X:\Obelisk-damage-test\$Pkg"
  par2 verify "$Pkg.tar.par2"
  par2 repair "$Pkg.tar.par2"
  ```

  (If the name differs, run `Get-ChildItem` and use the `.par2` file that has no
  `.vol` in its name.)
- **Expect:** `par2 verify` says the `.tar` is damaged and that a repair is possible.
  `par2 repair` ends with *Repair complete*. A file with `.1` added to its name (the
  damaged original) stays in the folder.
- **Unexpected looks like:** *Repair is not possible*, or par2 is not found.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 10.4 Verify the repaired copy

- **Do:** Click **Verify a medium…** again with `X:\Obelisk-damage-test`.
- **Expect:** The job ends **COMPLETED**, not **CHECK FAILED**. It is not green
  **VERIFIED**: this folder holds no copy ID, so Obelisk reads it but does not count
  it as a copy. That is correct.
- **Unexpected looks like:** **CHECK FAILED** again.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 10.5 Tidy up

- **Do:** In File Explorer, delete the folder `X:\Obelisk-damage-test`. Leave
  `X:\Obelisk-test` alone.
- **Expect:** The test folder is gone and `X:\Obelisk-test\<package name>` is still
  there.
- **Unexpected looks like:** Anything missing from `X:\Obelisk-test`.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 11. Restore on a second PC

### 11.1 Install on PC 2

- **Do:** On PC 2, repeat steps 1.1 to 1.4 and 2.1 to 2.2, with the same answers in
  2.1. Copy `C:\ObeliskTest\source-hashes.txt` from PC 1 to the top level of the USB
  drive (not inside `Obelisk-test`).
- **Expect:** Obelisk runs on PC 2 and shows the same version as on PC 1.
- **Unexpected looks like:** A different version, or any of those steps failing on
  this PC. Report which one.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 11.2 Adopt the USB drive

- **Do:** Plug the USB drive into PC 2. On **Archives**, create an archive named
  `Internal Test` (as in step 3.2). Open **Volumes** and click **Adopt media…**. In
  **Adopt existing media** choose the archive **Internal Test**, click **Browse…**
  and choose `X:\Obelisk-test` for *Mounted medium / folder to scan*, register a new
  volume (**Label** `TEST-EXFAT-PC2` and a **Kind**), leave **Deep adopt** off, and
  click **Scan & adopt**.
- **Expect:** *Adoption started — see Jobs*. The job ends **COMPLETED** and reports 1
  package verified, none damaged. **Packages** lists the package with the tag
  **adopted** and the label **ADOPTED · VERIFIED**.
- **Unexpected looks like:** The job reports the package as damaged or not verified.
  No package appears.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 11.3 Restore the files

- **Do:** Open **Restore** and click **Restore package…** on the package. In **Restore
  <package name>** leave **Package folder** empty, choose **Restore into**
  `C:\ObeliskTest\restored` (a new, empty folder; accept it if Obelisk offers to
  create it), leave **Only these paths** empty, and click **Restore**.
- **Expect:** *Restore started — see Jobs*. The job ends **COMPLETED**.
  `C:\ObeliskTest\restored` holds the 17 files plus
  `manifest-sha256.txt`, which every package's tar also holds.
- **Unexpected looks like:** The job fails at the par2 or extract stage. The folder is
  empty or holds fewer than 17 files plus that one.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 11.4 Compare with the original hashes

- **Do:** In PowerShell on PC 2, with the path to `source-hashes.txt` changed to where
  you put it:

  ```powershell
  $want = Get-Content 'X:\source-hashes.txt'
  $got  = Get-ChildItem 'C:\ObeliskTest\restored' -Recurse -File | Where-Object { $_.Name -ne 'manifest-sha256.txt' } | Get-FileHash -Algorithm SHA256 | ForEach-Object { $_.Hash } | Sort-Object
  Compare-Object $want $got
  ```

- **Expect:** No output at all.
- **Unexpected looks like:** A line with `<=` (a file missing or changed) or `=>` (an
  extra file). Write down the hash.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 12. Restore by hand, without Obelisk

This step shows the backup does not need Obelisk. Do it on PC 1, from the disc. The
instructions are in `RESTORE_RUNBOOK.md` (in the folder you unzipped) and in
`RESTORE.txt` on every package.

### 12.1 Stop Obelisk

- **Do:** On PC 1, press **Ctrl+C** in the black window and close it. Close the
  browser tab. Put the disc in the writer.
- **Expect:** No Obelisk window is open.
- **Unexpected looks like:** The window does not stop.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 12.2 Read the instructions on the disc

- **Do:** Open `RESTORE.txt` from the disc in Notepad.
- **Expect:** It says the package is stored unencrypted, names two programs, `par2`
  and `tar`, and gives `par2 verify`, `par2 repair` and `tar -xf` lines with your
  package's file names. It does not ask for a passphrase or `gpg`.
- **Unexpected looks like:** The file is missing or empty, names another package, or
  asks for a key.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 12.3 Check and extract

- **Do:** In PowerShell. If the package files are in a folder on the disc, add that
  folder to `$Dir`:

  ```powershell
  $Dir = 'Y:\'    # or 'Y:\<package name>\' if the files are in a folder
  $Pkg = '<package name>'
  New-Item -ItemType Directory -Force -Path C:\ObeliskTest\by-hand | Out-Null
  par2 verify "$Dir$Pkg.tar.par2"
  tar -xf "$Dir$Pkg.tar" -C C:\ObeliskTest\by-hand
  ```

  Use `tar -xf <file>` as shown. In Windows PowerShell 5.1, do **not** pipe the data or
  redirect it to a file: PowerShell turns the bytes into text and breaks them. That
  rules out `gpg -d … | tar -x` and `> file.tar`. For an encrypted package you would
  run `gpg -d -o NAME.tar NAME.tar.gpg` (with `-o`) and then `tar -xf NAME.tar`.
  This package is not encrypted, so there is no `gpg` step.
- **Expect:** `par2 verify` says all files are correct. `tar` prints nothing, and
  `C:\ObeliskTest\by-hand` fills with the 17 files plus `manifest-sha256.txt`.
- **Unexpected looks like:** par2 reports damage on a disc that passed step 9.2. `tar`
  says the archive is damaged or cannot be opened. A file is refused with
  *unreadable filename* (the test names are plain, so none should be).
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 12.4 Compare with the original hashes

- **Do:**

  ```powershell
  $want = Get-Content 'C:\ObeliskTest\source-hashes.txt'
  $got  = Get-ChildItem 'C:\ObeliskTest\by-hand' -Recurse -File | Where-Object { $_.Name -ne 'manifest-sha256.txt' } | Get-FileHash -Algorithm SHA256 | ForEach-Object { $_.Hash } | Sort-Object
  Compare-Object $want $got
  ```

- **Expect:** No output at all.
- **Unexpected looks like:** Any `<=` or `=>` line.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

## 13. A big disc (over 20 GB)

This step puts one file of about 20 GB on a BD-R 25, to show that a file far over 4 GB
burns, reads and restores on Windows. Use a second blank BD-R. It needs about 75 GB free
on `C:` (the test file, the staged package and the restored copy) and takes a long time.

### 13.1 Make the big test data

- **Do:** In PowerShell. The file is random bytes and holds nothing of yours:

  ```powershell
  New-Item -ItemType Directory -Force -Path C:\ObeliskTest\big | Out-Null
  $r = New-Object System.Random; $b = New-Object byte[] 64MB; $f = [System.IO.File]::Create('C:\ObeliskTest\big\big.bin'); try { 1..300 | ForEach-Object { $r.NextBytes($b); $f.Write($b, 0, $b.Length) } } finally { $f.Close() }
  (Get-FileHash C:\ObeliskTest\big\big.bin -Algorithm SHA256).Hash | Set-Content C:\ObeliskTest\big-hash.txt
  ```

- **Expect:** No red text. `big.bin` is 20,132,659,200 bytes.
- **Unexpected looks like:** An error about disk space.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 13.2 Scan, plan and build

- **Do:** As in steps 3.2 to 5.1, with an archive named `Big Test`, the folder
  `C:\ObeliskTest\big`, and **Blu-ray 25 GB**.
- **Expect:** One package of about 20 GB, not split into parts, ending **STAGED**.
- **Unexpected looks like:** More than one package, or **FAILED**.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

### 13.3 Burn and check

- **Do:** Put the blank BD-R in the writer. Make a burn queue for **Big Test** as in step
  7.2 and burn it as in step 7.3, with **Label** `TEST-BD-2`. The disc label is the package name
  unless the **Burn** tab shows another.
- **Expect:** ImgBurn burns without asking anything about file size or file system. The
  square turns green. In File Explorer the disc is named with the disc label (Windows may show only its start), and the file names
  are the full ones, as in `RESTORE.txt`.
- **Unexpected looks like:** ImgBurn stops with a question or an error: write down its
  exact words. Shortened names. A red square.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

A real burn here should also settle whether `UDF` alone is right or ImgBurn should write
`ISO9660 + UDF`: note which this disc reads as on each PC you try.

### 13.4 Restore and compare

- **Do:** In Obelisk, restore the package as in step 11.3, with **Package folder** set to
  the folder on the disc that holds `RESTORE.txt` (`Y:\` or `Y:\<package name>`) and
  **Restore into** `C:\ObeliskTest\big-restored`. Then in PowerShell:

  ```powershell
  (Get-FileHash C:\ObeliskTest\big-restored\big.bin -Algorithm SHA256).Hash -eq (Get-Content C:\ObeliskTest\big-hash.txt)
  ```

- **Expect:** The job ends **COMPLETED** and PowerShell prints `True`. If `big.bin` is in
  a folder under `big-restored`, change the path to match.
- **Unexpected looks like:** A failed job, or `False`.
- [ ] Pass  - [ ] Fail
- Notes: ______________________________________________

Once step 13 passes, you can remove `C:\ObeliskTest\big` and `C:\ObeliskTest\big-restored`
to free the space.

## After the test

Leave `C:\ObeliskTest` and the drives as they are until the results are read.
Everything in `C:\ObeliskTest` and on the USB drive is test data and can be deleted
afterwards. Obelisk keeps its own records in the `.obelisk` folder in the user folder
of the account you tested with. Keep it until the results are read. Do not use this
build for real backups, and do not point it at any other account's `.obelisk`.

## Results

| | |
|---|---|
| Build version (from step 1.4) | |
| Date | |
| Tester | |
| PC 1 (make, Windows version) | |
| PC 2 (make, Windows version) | |
| USB drive (make, size, exFAT confirmed) | |
| Blu-ray writer (make) | |
| BD-R discs (make, size) | |
| Steps that failed | |
| Anything unexpected that did not fail a step | |

Send this file back with the ticks, the notes, and a screenshot of any red message.
