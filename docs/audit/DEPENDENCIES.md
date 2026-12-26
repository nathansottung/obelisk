# Obelisk dependency audit

Documentation only. This file records what Obelisk is built on and where the risk sits, as asked in the vision document, section 8. It proposes no rebuild, swap or replacement of any dependency.

- Repository state audited: `main` at `dd271ca` (merge of PR #44).
- Public facts are **as of 11 Dec 2026** unless another date is given. A fact that could not be checked is marked "not verified".
- Local commands: `GOFLAGS=-mod=readonly GOTOOLCHAIN=local go list -m all`, `go list -deps` (per GOOS and with `-tags guionly`), `go mod graph`, and `grep` over non-test `.go` files. No tests were run.

**How "active maintainers" was measured.** For GitHub-hosted projects: the commits on the default branch since 2025-12-11, read with the GitHub REST API (`/repos/{r}/commits?since=…`), grouped by author login with bots left out. For the modernc.org modules: the same count with the GitLab API (`/projects/cznic%2F…/repository/commits?since=…`). The tables give the commit count and the people with the most commits. This counts people who committed, not people with merge or release rights. For projects off GitHub and GitLab (GNU tar, xorriso, cdrtools, ImgBurn, ITDT, L&TT), the maintainer count is not verified.

**How release dates were found.** Go modules: `proxy.golang.org/<module>/@v/<version>.info` and `/@latest`. Programs: GitHub or GitLab releases and tags, the project's download pages, and GNU FTP listings, each cited.

---

## 1. Summary table

Risk means the risk to Obelisk if the item stalls or breaks. It is not a judgment of the project's quality.

| # | Item | Kind | Pinned or used version | Latest upstream (Dec 2026) | Risk | Why |
|---|---|---|---|---|---|---|
| 1 | Alpine `alpine:3.20` runtime image | Container | tag `3.20`, no digest | 3.25 (2026-12-03) | **High** | Support for 3.20 ended 2026-04-01. The image carries the restore tools: gnupg 2.4.9 from a series that reached end of life 2026-06-30, par2cmdline 0.8.1 from 2020, and GNU tar 1.35. |
| 2 | Release signing | Release | SHA-256SUMS.txt only | n/a | **High** | The release has no signature, cosign or provenance. The checksum file sits in the same GitHub Release as the files it covers, so it shows a download is intact but not who published it. |
| 3 | Go toolchain | Build | `toolchain go1.27.0` (go.mod), `golang:1.27.0-alpine` | go1.27.5 (2026-12-08) | **Medium** | Five patch releases behind. Standard-library fixes, `archive/tar` among them, reach releases only when go.mod changes. Which of those fixes are security fixes was not verified. |
| 4 | modernc.org/sqlite (+ libc, memory, mathutil) | Go, direct | v1.60.1 | v1.64.0 (2026-12-01) | **Medium** | The default catalog engine. One person wrote most of it (Jan Mercl: 199 of 384 commits in 12 months, plus 41 as "cznic"). Mitigated by the catalog.json export and the `guionly` build, which leaves it out. |
| 5 | github.com/skip2/go-qrcode | Go, direct | pseudo-version 2020-06-17 | same, no release since | **Medium** | No commit since 2020-06-17 and no tagged release. It renders the QR codes on key recovery cards. Any QR reader can still read cards already printed. |
| 6 | par2cmdline (program) | Restore path | Windows CI: 1.4.0 (SHA-512 checked). Linux CI: Ubuntu `par2`, version not pinned. Image: 0.8.1. Escrow: 0.8.1 | v2.0.0 (2026-11-21) | **Medium** | Very active, but two people did most of the work (mnightingale 276 and BlackIkeEagle 163 of 482 commits). 2.0.0 rewrote threading and the build. Obelisk tests 1.4.0, ships 0.8.1, and has not tested 2.0.0. |
| 7 | GnuPG (program) | Restore path | Windows CI: 2.5.22 (SHA-256 checked). Image: 2.4.9. Escrow source: 2.4.5 (sha256 blank) | 2.5.25 (2026-12-09, per NEWS) | **Medium** | Mature and active. g10 Code does most of the work (dd9jn 216 and NIIBE 82 of 348 commits). The image and the escrow source both pin the 2.4 series, which reached end of life 2026-06-30. The OpenPGP format itself is low risk (§4.2). |
| 8 | README restore claim about 7-Zip | Restore docs | n/a | n/a | **Low** | The README and every RESTORE.txt name 7-Zip for Unicode names on Windows. Older 7-Zip (18.05, 19.00) ignored pax headers, which Obelisk relies on for Unicode and long names (§4.1). **Lead auditor's test:** 7-Zip 26.06 extracted the drill package with `café.txt` and `日本語/写真.txt` correct (RESTORE_DRILL.md). Older versions remain unproven, and RESTORE.txt names no minimum version. |
| 9 | docker-compose `ghcr.io/…/obelisk:latest` | Deploy | `:latest` | n/a | **Medium** | An archive tool deployed from a moving tag. Vision §9 already lists this. |
| 10 | Optical burners other than xorriso (growisofs, cdrecord/wodim/cdrskin, ImgBurn) | Hardware, optional | the user's choice | growisofs 7.1 (2008), cdrkit 1.1.11 (2010), cdrtools 3.02 (2022), ImgBurn 2.5.8.0 (2013) | **Medium** | Upstreams that are frozen or whose author has died. Only the burn step breaks. The default burner, xorriso, is maintained. |
| 11 | dvdisaster | Hardware, optional | not pinned | upstream 0.79.10. Fork speed47 v0.79.10-pl6 (2026-04-06) | **Medium** | Upstream is dormant and a fork carries it on. Optional extra ECC layer: par2 repair works without it. |
| 12 | modernc.org/libc and other modernc indirect modules | Go, indirect | libc v1.77.1, memory v1.12.1, mathutil v1.7.1 | libc v1.83.1 | **Medium** | Same team and risk as item 4. They come with sqlite. |
| 13 | stenc | Hardware, optional (Linux) | not pinned | 2.0.1 (2025-07-23) | **Low** | No commits in 12 months. Only drive-level tape AES management depends on it. |
| 14 | Tape diagnostics: ITDT, sg3_utils (tapeinfo, sg_logs), HPE L&TT | Hardware, optional | not pinned | ITDT 9.6.3 (build 20250314). sg3_utils tag release-1.49 (2026-07-18). L&TT 6.6 (date not verified) | **Low** | Read-only health readout. Two of the four are proprietary vendor tools. |
| 15 | smartctl (smartmontools) | Optional | not pinned | 7.5 (2025-05-12) | **Low** | Active (345 commits, chrfranke 261). Drive health readout only. |
| 16 | github.com/zeebo/blake3 (+ klauspost/cpuid) | Go, direct | v0.2.4, cpuid v2.0.12 | v0.3.0 (2026-10-20), cpuid v2.4.2 | **Low** | Pre-1.0. Catalog-internal hash only, never on media. |
| 17 | github.com/boombuler/barcode | Go, direct | v1.1.0 | v1.1.1 (2026-11-22) | **Low** | Small but active. Releases since v1.1.0 are cut by a second maintainer. v1.1.1 fixes only the `qr` package, which Obelisk does not use. |
| 18 | golang.org/x/sys, x/text | Go, direct | v0.48.0, v0.41.0 | v0.51.0, v0.45.0 | **Low** | Go project. x/sys underlies every destination guard, so it has the widest reach of any module. |
| 19 | GNU tar, bsdtar (libarchive) as readers | Restore path | Alpine tar 1.35. Windows System32 bsdtar 3.5.2 on the audit machine | GNU tar 1.35 (2023-07-18). libarchive 3.8.11 (2026-10-30) | **Low** | Obelisk writes its own tar with Go `archive/tar`. The external tar runs only in Adopt. |
| 20 | GitHub Actions (10 actions) | CI | pinned by full SHA with a version comment | several newer minors | **Low** | Every SHA matches its version tag. Some pins are one or two minors behind. |
| 21 | Node.js in CI, and at run time for the Windows alpha package (step 9) | CI; alpha package | Windows jobs: setup-node `'24'`. Linux jobs: the runner's own Node, not pinned | v24.24.0 (2026-12-07). End of life 2028-04-30 | **Low** | Built-in `node:` modules only, no npm packages. |
| 22 | ffprobe (FFmpeg) | Optional | not pinned | n9.1 tag (2026-11-19) | **Low** | Only reads creation dates at ingest. |
| 23 | git | Optional, at run time | not pinned | v2.56.1 (2026-10-23) | **Low** | Fallback that makes the escrow source tarball in dev builds. Releases embed the source instead. |
| 24 | OS utilities: lsblk, diskutil, powershell, mount, xdg-open, open, rundll32, gpgconf | Platform | OS-provided | n/a | **Low** | Device identity, LTFS detection, opening the browser. All best-effort. |
| 25 | czkawka, rclone | Listed in the tools panel only | n/a | czkawka 12.0.2, rclone v1.76.1 | **Low** | Detected (`--version`) but never run for work. |
| 26 | Test-only and graph-only modules (pprof, golang-lru, zeebo/assert, zeebo/pcg, x/mod, x/sync, x/tools, modernc cc/ccgo/gc/…) | Go, indirect | see §2.3 | | **Low** | In `go list -m all` and go.sum but never compiled into Obelisk. |

---

## 2. Go modules

Toolchain: `go 1.26.0` directive, `toolchain go1.27.0` (go.mod lines 3 and 9). The machine used for this audit has go1.27.4, run with `GOTOOLCHAIN=local`.

### 2.1 What is actually compiled in

The output of `go list -deps -f '{{.Module}}' .` for each target:

| Module | windows | linux | darwin | guionly build | tests |
|---|---|---|---|---|---|
| boombuler/barcode, skip2/go-qrcode, zeebo/blake3, klauspost/cpuid/v2, x/sys, x/text | yes | yes | yes | yes | yes |
| modernc.org/sqlite, libc, mathutil, memory, dustin/go-humanize, remyoudompheng/bigfft | yes | yes | yes | **no** | yes |
| google/uuid | no | yes | yes | no | no (windows) |
| mattn/go-isatty, ncruces/go-strftime | yes | no | yes | no | yes (windows) |

Every other module in `go list -m all` is in the module graph only (§2.3).

### 2.2 Modules compiled into Obelisk

| Module | Version | D/I | Pre-1.0 or pseudo | Release date of this version | Latest (date) | Maintainer | Commits in last 12 mo (top authors) | License | Source |
|---|---|---|---|---|---|---|---|---|---|
| github.com/boombuler/barcode | v1.1.0 | direct | | 2025-07-22 | v1.1.1 (2026-11-22) | Florian Sundermann (boombuler). Releases v1.1.0 and v1.1.1 published by danielwhite | 77 (danielwhite 65, SashaMIT 4, xobust 3, others 1–2) | MIT | [repo](https://github.com/boombuler/barcode), [v1.1.1 notes](https://github.com/boombuler/barcode/releases/tag/v1.1.1) |
| github.com/skip2/go-qrcode | v0.0.0-20200617195104-da1b6568686e | direct | **pseudo-version, no tag ever** | 2020-06-17 | same | Tom Harwood (skip2) | **0**. Last commit 2020-06-17. Not archived. 36 open issues | MIT | [repo](https://github.com/skip2/go-qrcode), [proxy](https://proxy.golang.org/github.com/skip2/go-qrcode/@latest) |
| github.com/zeebo/blake3 | v0.2.4 | direct | **pre-1.0** | 2024-08-14 | v0.3.0 (2026-10-20) | Jeff Wendling (zeebo) | 28 (BobDu 26, zeebo 1, mgomes 1) | CC0-1.0 (LICENSE file; GitHub shows NOASSERTION) | [repo](https://github.com/zeebo/blake3) |
| github.com/klauspost/cpuid/v2 | v2.0.12 | indirect (via blake3) | | 2022-03-18 | v2.4.2 (2026-10-20) | Klaus Post | 11 (klauspost 5, six others 1 each) | MIT | [repo](https://github.com/klauspost/cpuid) |
| golang.org/x/sys | v0.48.0 | direct | pre-1.0 (Go x/ convention) | 2026-08-31 | v0.51.0 (2026-12-02) | Go project (Google) | 93 on the GitHub mirror (tklauser 11, ianlancetaylor 7, many others) | BSD-3-Clause | [mirror](https://github.com/golang/sys) |
| golang.org/x/text | v0.41.0 | direct | pre-1.0 (Go x/ convention) | 2026-08-11 | v0.45.0 (2026-12-09) | Go project | 42 (gopherbot 15, neild 12, rsc 10) | BSD-3-Clause | [mirror](https://github.com/golang/text) |
| modernc.org/sqlite | v1.60.1 | direct | | 2026-09-29 | v1.64.0 (2026-12-01) | Jan Mercl (cznic) | 384 (Jan Mercl 199, Ian Chechin 97, "cznic" 41, Josh Bleecher Snyder 22, others ≤6) | BSD-3-Clause (the bundled SQLite C source is public domain) | [GitLab](https://gitlab.com/cznic/sqlite) |
| modernc.org/libc | v1.77.1 | indirect | | 2026-09-21 | v1.83.1 (2026-12-08) | Jan Mercl | 200, the API page cap (Jan Mercl 196, three others 1–2) | BSD-3-Clause | [GitLab](https://gitlab.com/cznic/libc) |
| modernc.org/memory | v1.12.1 | indirect | | 2026-08-19 | v1.13.2 (2026-12-09) | Jan Mercl | 17 (Jan Mercl 14, Josh Bleecher Snyder 3) | BSD-3-Clause (not verified per file) | [GitLab](https://gitlab.com/cznic/memory) |
| modernc.org/mathutil | v1.7.1 | indirect | | 2024-12-26 | same | Jan Mercl | 0 | BSD-3-Clause (not verified) | [GitLab](https://gitlab.com/cznic/mathutil) |
| github.com/dustin/go-humanize | v1.0.1 | indirect | | 2023-01-10 | v1.1.0 (2026-09-17) | Dustin Sallings | 36 (dustin 11, many one-off contributors) | MIT (LICENSE file; GitHub shows NOASSERTION) | [repo](https://github.com/dustin/go-humanize) |
| github.com/google/uuid | v1.6.0 | indirect | | 2024-01-23 | same | Google | 0. Last commit 2024-11-14 | BSD-3-Clause | [repo](https://github.com/google/uuid) |
| github.com/mattn/go-isatty | v0.0.24 | indirect | pre-1.0 | 2026-07-23 | same | Yasuhiro Matsumoto (mattn) | 11 (mattn 10) | MIT | [repo](https://github.com/mattn/go-isatty) |
| github.com/ncruces/go-strftime | v1.0.0 | indirect | | 2025-10-08 | v1.2.1 (2026-12-10) | Nuno Cruces | 5 (ncruces 2) | MIT | [repo](https://github.com/ncruces/go-strftime) |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | indirect | **pseudo-version** | 2023-01-29 | same | Rémy Oudompheng | 0. Last commit 2023-01-29 | BSD-3-Clause | [repo](https://github.com/remyoudompheng/bigfft) |

#### What Obelisk uses each direct module for, and what it would affect

**github.com/boombuler/barcode** (1 non-test file)
- `label.go:21-22` imports `barcode` and `barcode/code128`. `label.go:29` calls `code128.Encode`, and `label.go:33` calls `barcode.Scale(bc, 520, 120)`.
- Used for: the Code128 strip on printable volume labels.
- If unmaintained: label barcodes keep working as long as the Go compiler accepts the code. Code128 is a fixed standard. The labels on media are already printed. Restore never reads them.
- Note: the commits of the last 12 months are almost all one person's, and that person cut the last two releases. That person's commit activity was all that was checked, not their maintainer status. v1.1.1 changes only the `qr` package.

**github.com/skip2/go-qrcode** (3 non-test files)
- `label.go:23,46`: `qrcode.Encode(payload, qrcode.Medium, 240)` for the volume-ID QR on labels.
- `main.go:31,2581` and `recoverykit.go:19,182`: `qrcode.Encode("MNEMO1|"+ref+"|"+pass, qrcode.Medium, 320)`, the QR on **key recovery cards**.
- If unmaintained: nothing breaks while it compiles. The QR standard (ISO/IEC 18004) is fixed. Any phone or zbar scanner can read cards already printed, so restore does not depend on this library. At risk are new cards, if a future Go release ever broke this unmaintained code. There is also nobody to fix any encoding bug found later.

**github.com/zeebo/blake3** (1 non-test file)
- `hashing.go:24`. `hashing.go:67` calls `blake3.New()` and `hashing.go:77` calls `blake3.Sum256`.
- Used for: the fast catalog-internal content hash, computed beside SHA-256 in one read (go.mod comment). Never written to media.
- If unmaintained: scan, drift and dock first-pass hashing. Restore and media verification use SHA-256 from the standard library and do not need it. Pre-1.0 (v0.2.4). The newer v0.3.0 was not checked for API or output changes.

**golang.org/x/sys** (22 non-test files, 35 including tests)
- `unix`: `catalogdb_fs_darwin.go:8`, `catalogdb_fs_linux.go:8`, `catalogdb_lock_unix.go:9`, `destpolicy_linux.go:12`, `deststage_noreplace_linux.go:8`, `deststage_noreplace_unix.go:5`, `deststage_unix.go:30`, `scratch_unix.go:5`.
- `windows`: `catalogdb_fs_windows.go:11`, `catalogdb_lock_windows.go:9`, `destpolicy_windows.go:15`, `destprivate_windows.go:22`, `deststage_windows.go:21`, `deviceid_partition_windows.go:13`, `ownerfile_windows.go:14`, `physdisk_windows.go:12`, `publish_absent_windows.go:10`, `rename_retry_windows.go:9`, `scratch_windows.go:9`, `session_private_windows.go:11`, `source_unavailable_windows.go:8`, `writecheck_windows.go:12`.
- Used for: handle-relative create, rename and dispose, ACLs, volume queries, renameat, fstatfs and flock. These are the destination guard, catalog locking and the write checks.
- If unmaintained: of all the modules, this one would affect the most code. It is part of the Go project, so in practice it stays maintained as long as Go does.

**golang.org/x/text** (1 non-test file)
- `classify.go:25` imports `unicode/norm`. `classify.go:95` calls `norm.NFC.String(p)`.
- Used for: NFC normalization, so names compare the same across drives and platforms.
- If unmaintained: cross-drive name comparison. It is part of the Go project.

**modernc.org/sqlite** (2 files import it directly. 10 non-test files use `database/sql`)
- `catalogdb.go:45` is the blank-import driver. `catalogdb_files.go:20,26` calls `sqlite.MustRegisterDeterministicScalarFunction("obelisk_lower", …)`.
- Files using `database/sql`: `catalogdb.go`, `catalogdb_backup.go`, `catalogdb_chunks.go`, `catalogdb_copy_values.go`, `catalogdb_drives.go`, `catalogdb_files.go`, `catalogdb_jobs.go`, `catalogdb_migrate.go`, `catalogdb_rows.go`, `catalogdb_store.go`.
- Used for: the default catalog engine. CI's `windows` job runs the suite with `OBELISK_CATALOG_ENGINE: json` and `windows-sqlite` runs it on the database (`ci.yml:163-175`, `327`).
- If unmaintained: the catalog database and its migrations. Media and restore do not depend on it, because packages carry their own BagIt manifest and RESTORE.txt. A catalog.json export exists (vision §8). The `guionly` launcher build leaves it out (confirmed with `go list -tags guionly -deps`). The project is a transpile of SQLite's C source, so each SQLite upstream release needs the maintainer to re-transpile. Most of that work is done by one person.

### 2.3 Modules in the graph only (never compiled into Obelisk)

These appear in `go list -m all` and go.sum because a dependency's go.mod requires them, usually for its own tests or code generators. `go list -deps` shows none of them in any Obelisk build or in its tests. They only affect `go mod download` and go.sum checking.

| Module | Version | Required by | Release date | Note |
|---|---|---|---|---|
| github.com/google/pprof | v0.0.0-20260802141513-ef3492d7dac3 (pseudo) | modernc.org/sqlite | 2026-08-02 | Google. Not compiled |
| github.com/hashicorp/golang-lru/v2 | v2.0.7 | modernc.org/libc | 2023-09-21 | Not compiled |
| github.com/zeebo/assert | v1.1.0 | zeebo/blake3 | 2019-11-15 | blake3's tests |
| github.com/zeebo/pcg | v1.0.1 | zeebo/blake3 | 2021-09-09 | blake3's tests |
| golang.org/x/mod | v0.41.0 | x/text, modernc libc | 2026-08-24 | Go project |
| golang.org/x/sync | v0.23.0 | x/text, modernc libc | 2026-08-31 | Go project |
| golang.org/x/tools | v0.50.0 | x/text, modernc libc | 2026-09-08 | Go project |
| modernc.org/cc/v4 | v4.29.7 | modernc libc | 2026-09-12 | The C front end of the transpiler |
| modernc.org/ccgo/v4 | v4.36.1 | modernc libc | 2026-09-21 | The C-to-Go transpiler |
| modernc.org/fileutil | v1.4.0 | libc, sqlite | 2026-02-18 | |
| modernc.org/gc/v2 | v2.6.5 | libc | 2025-03-12 | |
| modernc.org/gc/v3 | v3.1.5 | libc | 2026-06-24 | |
| modernc.org/goabi0 | v0.2.0 | libc | 2025-07-02 | |
| modernc.org/opt | v0.2.0 | libc | 2026-03-24 | |
| modernc.org/sortutil | v1.2.1 | libc | 2024-12-28 | |
| modernc.org/strutil | v1.2.1 | libc | 2024-12-27 | |
| modernc.org/token | v1.1.0 | libc | 2022-11-13 | |

Dates come from `proxy.golang.org/<module>/@v/<version>.info`.

---

## 3. External programs Obelisk runs

Every process start goes through three wrappers in `hardening.go`. Each builds a minimal environment.
- `helperCommand` (`hardening.go:166-170`) calls `exec.Command`.
- `helperCommandContext` (`hardening.go:173-177`) calls `exec.CommandContext`.
- `burnProgramCommand` (`hardening.go:183-187`) calls `exec.Command` and keeps the caller's PATH.

No non-test file calls `exec.Command` anywhere else, and none uses `os.StartProcess` or `syscall.Exec`. Configured tool paths are limited to known program names (`toolconfig.go:16-27`). `progpath.go:17-26` refuses anything but `.exe` on Windows. par2 extra arguments are allow-listed (`toolconfig.go:66-82`).

### 3.1 Restore-path programs

| Program | Call sites (file:line) | What for | Maintainer | Latest release | Commits in last 12 mo | License | If it stopped being maintained |
|---|---|---|---|---|---|---|---|
| **gpg** (GnuPG). Accepted names: `gpg`, `gpg2` (`toolconfig.go:18`) | Encrypt: `gpgpin.go:94` via `run()` (`pipeline.go:1724`), called from `BuildChunk` at `pipeline.go:1508` (payload) and `pipeline.go:1592` (manifest). Decrypt: `pipeline.go:1189` (`decryptRoundtripHash`, the build round-trip check), `writer.go:968` (`RestoreChunk`), `privacy.go:93` (`gpgDecryptToMem`), `adopt.go:196` (Adopt listing). Agent cleanup: `gpgpin.go:76` (`gpgconf --kill all`). Version probe: `pipeline.go:204` | Symmetric AES-256 encryption of payloads and manifests. Decryption for verify and restore | g10 Code GmbH (Werner Koch). Commits on the GitHub mirror: dd9jn (Koch) 216, NIIBE Yutaka 82, Philip 21 | 2.5.25 per NEWS (2026-12-09). The download page lists 2.5.24 (2026-09-23) as stable. 2.4 end of life 2026-06-30. 2.2 end of life 2024-12-31 | 348 | GPL-3.0-or-later | Encrypted builds and restores. The format is open and other implementations read it (§4.2), so already-written media stay readable. [download](https://gnupg.org/download/index.html), [NEWS](https://github.com/gpg/gnupg/blob/master/NEWS), [mirror](https://github.com/gpg/gnupg) |
| **par2** (par2cmdline). Accepted name: `par2` | Create: `pipeline.go:1697,1700` (`runPar2Create`, with a retry without extra args), called from `pipeline.go:1564`. Verify and repair: `writer.go:905` (`verify`), `writer.go:915` (`repair`), both in `RestoreChunk`. `per_copy.go:79` (`par2CanRepair`, `verify` exit code 1). Version probe: `pipeline.go:204` | Reed–Solomon repair data (`create -r<N> -n1`), then verify or repair at restore | Parchive volunteers. Commits: mnightingale 276, BlackIkeEagle 163, animetosho 16 | **v2.0.0 (2026-11-21)**. 1.4.0 (2026-09-09), 1.3.0 (2026-08-15). 0.8.1 (2020-02-09) | 482 | GPL-2.0-or-later | Repair data on new builds, and verify or repair at restore. The PAR2 format has other readers (§4.3). [releases](https://github.com/Parchive/par2cmdline/releases) |
| **tar** (any). Accepted names: `tar`, `bsdtar`, `gtar` (`toolconfig.go:17`) | `adopt.go:174` (`tar -tvf <payload>`) and `adopt.go:202` (`tar -tvf -` fed by gpg). Version probe: `pipeline.go:204` | **Only to list members when adopting archives made outside Obelisk.** Obelisk writes and extracts its own packages with Go `archive/tar` (`tarpkg.go:4-10`: "No external tar runs during a build or an Obelisk restore") | GNU tar: GNU project (Sergey Poznyakoff, Paul Eggert; count not verified). bsdtar: libarchive (stoeckmann 513, DHowett 409, kientzle 340 commits) | GNU tar 1.35 (2023-07-18). libarchive 3.8.11 (2026-10-30). Windows 10 19045 System32 `tar.exe` = bsdtar 3.5.2 (local `tar --version`) | libarchive 1981 | GNU tar GPL-3.0-or-later. libarchive BSD-2-Clause | Adopt only. Users restore by hand with `tar -xf` (RESTORE.txt). [GNU tar FTP](https://ftp.gnu.org/gnu/tar/), [libarchive](https://github.com/libarchive/libarchive) |

### 3.2 Optical: burners and disc ECC

The burn command is one program and its arguments, never run through a shell (`burncmd.go:1-10`). It must be one of the burners listed in `burnargs.go:30-32`: `xorriso`, `xorrecord`, `cdrecord`, `wodim`, `cdrskin`, `growisofs`, `imgburn`. Each is checked against its own option allow-list (`burnargs.go:58-140`). The burner runs at `burncmd.go:98` (`runBurnProgram` → `burnProgramCommand`). The default is `optical.go:29`: `xorriso -outdev /dev/sr0 -volid "{LABEL}" -blank as_needed -map "{SRC}" / -commit -eject`.

**Windows IMAPI and isoburn:** grep finds no call to IMAPI2, `isoburn.exe`, `hdiutil` or `drutil`. On Windows the supported burners are ImgBurn, or cdrecord-style ports given by the user.

| Program | Call site | Maintainer | Latest release | Activity | License | Impact | Source |
|---|---|---|---|---|---|---|---|
| xorriso (also xorrecord, cdrskin, from libburnia) | `burncmd.go:98`. The default at `optical.go:29` | Thomas Schmitt (libburnia). Count not verified | GNU xorriso 1.5.8.pl02 (2026-05-24). 1.5.8 (2026-04-02) | Active (2026 releases) | GPL-3.0-or-later (GNU xorriso). Not re-verified for cdrskin | Default burns | [GNU FTP](https://ftp.gnu.org/gnu/xorriso/), [xorriso](https://www.gnu.org/software/xorriso/) |
| growisofs (dvd+rw-tools) | `burncmd.go:98` | Andy Polyakov (inactive). Distributions patch it | 7.1 (2008-03-05) | **Frozen upstream** | GPL-2.0 | Only users who pick growisofs | [Wikipedia](https://en.wikipedia.com/wiki/Growisofs), [BLFS](https://linuxfromscratch.org/blfs/view/svn/multimedia/dvd-rw-tools.html) |
| cdrecord (cdrtools / schilytools) | `burncmd.go:98` | Jörg Schilling died in 2021. The community schilytools continue on Codeberg with low activity | cdrtools 3.02 (2022-09-18). The last Schilling release was 2021-09-18 | Low | CDDL-1.0 / GPL-2.0 mix (not re-verified) | Only cdrecord users | [cdrtools](https://cdrtools.sourceforge.net/private/cdrecord.html), [Debian list 2025-11](https://lists.debian.org/debian-user/2025/11/msg00388.html) |
| wodim (cdrkit) | `burncmd.go:98` | Debian (packaging only) | 1.1.11 (2010-10-17). Debian upload 9:1.1.11-5 (2025-09) | **Upstream frozen** | GPL-2.0 | Only wodim users | [Wikipedia](https://www.wikipedia.org/wiki/Cdrkit), [Debian tracker](https://tracker.debian.org/pkg/wodim) |
| ImgBurn | `burncmd.go:98` (Windows) | LIGHTNING UK! (closed source) | 2.5.8.0 (2013-06-16) | **Frozen**. Old installers bundled adware | Proprietary freeware | Only Windows users who pick ImgBurn | [imgburn.com](https://imgburn.com/), [Wikipedia](https://en.wikipedia.org/wiki/ImgBurn) |
| dvdisaster | `dvdisaster.go:139` (`-d <dev> -e <ecc> -m<RS02/RS03> -c`, `dvdisaster.go:77-83`) | Upstream Carsten Gnörlich, site at dvdisaster.jcea.es. Fork: speed47 (speed47 83, vk496 62 commits in 12 mo) | Upstream 0.79.10 (date not verified). Fork v0.79.10-pl6 (2026-04-06) | Upstream dormant. The fork is active | GPL-3.0 | Optional disc-level ECC. Non-fatal (`dvdisaster.go:97-101`). par2 still repairs | [upstream](https://dvdisaster.jcea.es/), [fork](https://github.com/speed47/dvdisaster) |

### 3.3 Tape

| Program | Call site | What for | Maintainer | Latest | Activity | License | Impact | Source |
|---|---|---|---|---|---|---|---|---|
| stenc | `stenc.go:246` (`-f <dev>`, status). `stenc.go:322` (`runStenc`: key set or `-e off`) | Drive-level tape AES key (Linux only, `stenc.go:84-89`) | scsitape org | 2.0.1 (2025-07-23) | **0 commits in 12 mo.** 2 commits in 24 mo (jonasstein) | GPL-2.0 | Drive-encryption panel only. Not on the restore path, and the README warns against relying on it | [repo](https://github.com/scsitape/stenc) |
| ITDT (`itdt`) | `tape.go:230` with argv from `tape.go:98-101` (`-f <dev> tapealert`) | Tape health (read-only) | IBM | ITDT-SE/GE 9.6.3, build 20250314 (change log updated 2026-02-13) | Vendor | Proprietary | Health readout only | [change log](https://www3.software.ibm.com/storage/ITDT1/ListOfChanges.html) |
| tapeinfo, sg_logs (sg3_utils) | `tape.go:230`, `tape.go:104-115` | TapeAlert and log pages | Douglas Gilbert | GitHub mirror tag release-1.49 (2026-07-18). Latest GitHub "release" is 1.48 (2023-08-30) | 84 commits (doug-gilbert 63) | BSD-2-Clause / GPL-2.0 mix (GitHub: NOASSERTION. Not verified) | Health readout only | [mirror](https://github.com/doug-gilbert/sg3_utils) |
| HPE L&TT (`hp_ltt`, `ltt`, `hpe_ltt`) | `tape.go:230`, `tape.go:118-121` | Health | HPE | 6.6 (date not verified) | Vendor | Proprietary | Health readout only | [HPE](https://buy.hpe.com/us/en/storage/storage-software/storage-device-management-software/hpe-library-tape-tools/p/406729) |
| LTFS | **Never run.** Detected through mounts: `/proc/mounts` or `mount` (`ltfs_unix.go:44`). Windows uses the volume FS name (`ltfs_windows.go:57`, no process) | Telling LTFS-mounted tapes apart. Writing is ordinary file I/O | IBM, HPE, Quantum drivers. Reference implementation LinearTapeFileSystem/ltfs | ltfs v2.4.9.1-10524 (2026-11-11) | Active | Reference implementation BSD-3-Clause. Vendor builds vary | Tape as a destination works only with an LTFS driver the user installs | [ltfs](https://github.com/LinearTapeFileSystem/ltfs) |
| mt | **Not called** (grep finds no `"mt"`) | | | | | | | |

### 3.4 Drive health, metadata, escrow and platform utilities

| Program | Call site | What for | Maintainer / latest | License | Impact |
|---|---|---|---|---|---|
| smartctl | `smart.go:188` (`-j -a <dev>`) | SMART health | smartmontools: Christian Franke 261 of 345 commits. Release 7.5 (2025-05-12) ([repo](https://github.com/smartmontools/smartmontools)) | GPL-2.0-or-later | Health panel only |
| lsblk (util-linux) | `deviceid_unix.go:71`, `smart_unix.go:40` | Device identity. Mapping a path to a SMART device | util-linux: karelzak 1069 of 2194 commits. v2.42.4 latest tag found | GPL-2.0 (mixed) | Linux device identity |
| diskutil | `deviceid_unix.go:129` | macOS device identity | Apple (built in) | Proprietary | macOS device identity |
| powershell | `deviceid_windows.go:83` (`Get-Disk` query) | Windows disk serial and model | Microsoft (built in) | Proprietary | Windows device identity |
| mount | `ltfs_unix.go:44` | LTFS detection fallback | OS | | Informational |
| xdg-open / open / rundll32 url.dll | `session_signin.go:196-205` | Opening the UI in the browser | OS | | Convenience only |
| ffprobe (FFmpeg) | `metadata.go:91` | Media creation date at ingest | FFmpeg project. n9.1 tag (2026-11-19) | LGPL-2.1+/GPL | Optional metadata |
| git | `escrow.go:191` (`git archive --format=tar.gz … HEAD`) | Escrow source tarball when no release embed exists (dev builds) | Git project. v2.56.1 (2026-10-23) | GPL-2.0 | Dev builds only. Release builds embed `escrow/obelisk-src.tar.gz` (`release.yml`) |
| gpgconf | `gpgpin.go:76` | Stops the per-run agent | GnuPG | GPL-3.0+ | Cleanup |
| czkawka, rclone | Only `--version` (`pipeline.go:204`) through the tools panel (`tools.go:75-80`, `toolconfig.go:23-24`) | Listed as optional. Never run for work | czkawka 12.0.2 (2026-09-09). rclone v1.76.1 (2026-12-09) | rclone MIT. czkawka not verified | None today |

---

## 4. Restore-path formats

### 4.1 POSIX pax tar (written by `tarpkg.go`)

**What Obelisk writes.** Code at `tarpkg.go:95-102`, checked by running Go 1.27 `archive/tar` with the same header settings:
- One regular-file member per file (`Typeflag: tar.TypeReg`) with `Format: tar.FormatPAX`. The BagIt payload manifest comes first. The writer emits **no directory entries, symlinks or hard links**. Readers create parent folders as they extract.
- Header fields: mode (permission bits only), mtime truncated to whole seconds, size. uid, gid, uname and gname are left empty. The magic is POSIX `ustar\0` with version `00`, not the GNU `ustar  ` variant.
- **Pax extended header (`x`) records appear only when ustar cannot hold a field:**
  - Non-ASCII name: a `path=` record holding the UTF-8 name. The pax member is called `<dir>/PaxHeaders.0/<name>`. The ustar name field gets an **ASCII-stripped fallback**: `photos/café.jpg` comes out as `photos/caf.jpg`.
  - Name over 100 bytes: if it splits at a `/` into prefix (≤155) and name (≤100), plain ustar is used with no pax header. Otherwise a `path=` record is written and the ustar name is truncated.
  - File over 8 GiB − 1: a `size=` record. A 9 GiB test file gave `size=9663676416`.
  - mtime: no record, because whole seconds fit in ustar.
- There are no GNU `L`/`K` long-name records, no sparse files, and no global (`g`) headers. The Obelisk reader skips `g` headers (`tarpkg.go:192`) and refuses anything that is not a file or folder (`tarpkg.go:202-212`).
- Tests: `tar_unicode_names_test.go`, `tar_names_test.go`, `tar_writer_test.go`. `hand_restore_test.go:171-190` uses `café.txt`, `日本語/写真.txt` and a supplementary-plane name. CI runs the hand restore with **GNU tar on Linux** and **System32 bsdtar on Windows** (`ci.yml:82-84`, `267-276`).

**Programs that read pax tar.**

| Reader | Pax `path` (UTF-8 and long names) | Pax `size` (>8 GiB) | Notes | Source |
|---|---|---|---|---|
| GNU tar ≥1.14 (1.35 current) | yes | yes | Tested in CI on Linux | [GNU tar portability](https://www.gnu.org/software/tar/manual/html_section/Portability.html) |
| bsdtar / libarchive (Windows 10+ `tar.exe`, macOS `tar`, FreeBSD) | yes | yes | Tested in CI on Windows. On Windows, libarchive reads the UTF-8 pax names (how it converts them internally was not verified). `tarpkg.go:9-11` records why *Obelisk itself* avoids running Windows `tar` (OBX-006: file lists and arguments go through the ANSI code page). That hazard is in creating archives from arguments, not in extracting pax names. Extracting with Windows `tar -xf` passes in CI | [tar(5)](https://man.archlinux.org/man/tar.5) |
| Python `tarfile` | yes (PAX is the default format since 3.8) | yes | | [docs](https://docs.python.org/3/library/tarfile.html) |
| Go `archive/tar` | yes | yes | Obelisk's own restore path | stdlib |
| 7-Zip | **caveat** | not verified | Reports against 7-Zip 18.05 and 19.00 say pax headers were *extracted as extra files and not parsed*. Such a reader would produce `PaxHeaders.0/…` files and use the ASCII-stripped or truncated ustar names. 7-Zip 22.00 added pax *writing*. Lead auditor's test, 2026-12-11: 7-Zip 26.06 (x64) extracted the drill tar with every Unicode name correct and no `PaxHeaders` files, so current 7-Zip reads pax `path`. Versions before that were not tested | [7-Zip bug #2116](https://sourceforge.net/p/sevenzip/bugs/2116), [tar portability table](https://cdrtools.sourceforge.net/private/portability-of-tar-features.html), [ip7z/7zip](https://github.com/ip7z/7zip) |
| BusyBox tar | partial (not verified per version) | not verified | | [busybox tar_pax.txt](https://coral.googlesource.com/busybox/+/refs/tags/1_5_1/docs/tar_pax.txt) |
| Apache Commons Compress | yes | yes | | [docs](https://commons.apache.org/proper/commons-compress/tar.html) |

**Caveat for the record.** A reader that ignores pax headers still extracts ASCII names up to 100 bytes, and names that split at a `/`, correctly. For any Unicode name it extracts a **different, wrong name**, plus stray `PaxHeaders.0` files. `README.md:1133-1135` lists "GNU tar / bsdtar / 7-Zip" as interchangeable. The 7-Zip entry holds for 7-Zip 26.06 (tested); older 7-Zip is unproven (see summary item 8).

### 4.2 OpenPGP (RFC 4880 and RFC 9580)

**Obelisk's pinned gpg options** (`gpgpin.go:51-62`):
- On every run: `--homedir <fresh temp dir> --no-options --batch --quiet --yes --no-symkey-cache --pinentry-mode loopback --passphrase-fd 0`.
- To encrypt: `--symmetric --cipher-algo AES256 --s2k-cipher-algo AES256 --s2k-mode 3 --s2k-digest-algo SHA512 --s2k-count 65011712 --compress-algo none -o <out> <in>`.
- To decrypt: the same common options and `-d <in>`.
- `gpg_pin_test.go:56-87` checks the output packets: a **version-4 SKESK** (tag 3, AES-256, iterated and salted S2K, SHA-512, count byte 0xFF, no encrypted session key), followed by **SEIPD version 1** (tag 18, CFB with MDC). So GnuPG 2.5's newer defaults do not apply to Obelisk's output.

**Standing of this packet set in the standards.**
- RFC 9580 (July 2024), Table 26 in §10.3.2.1, marks "v1 SEIPD with v4 SKESK" as a combination implementations may generate ("Generate? Yes"). v4 SKESK must not precede v2 SEIPD (§5.3).
- §9.3: "Implementations MUST implement AES-128. Implementations SHOULD implement AES-256."
- §3.7.2 recommends Argon2. Iterated and salted S2K "MAY be used if care is taken to use a high octet count and a strong passphrase." RFC 9580's own test vectors use the count 65011712 (0xFF), so the maximum count is normal.
- The same packet set is plain RFC 4880 (SKESK v4 + SEIPD v1 + AES-256 + S2K type 3).
- Source: [RFC 9580](https://www.rfc-editor.org/rfc/rfc9580.html).

**Programs that read it.**

| Program | Latest (date) | License | Independent of GnuPG? | Caveats for this packet set | Source |
|---|---|---|---|---|---|
| GnuPG 1.4 / 2.x | 2.5.25 (2026-12-09) | GPL-3.0+ | reference | gpgpin.go says "any gpg 2.x". `--no-symkey-cache` and `--pinentry-mode loopback` are needed only to *encrypt*. Decryption with plain `gpg -d` needs neither. The exact first GnuPG version with `--no-symkey-cache` was not verified (it appears in the NEWS notes for 2.3.0) | [NEWS](https://github.com/gpg/gnupg/blob/master/NEWS) |
| Gpg4win / Kleopatra | 5.1.1 (2026-09-23, bundles GnuPG 2.5.24; from secondary sources, not verified on gpg4win.org) | GPL | **No.** It is GnuPG underneath | Same as GnuPG | [Gpg4win](https://en.wikipedia.org/wiki/Gpg4win) |
| Sequoia-PGP `sq` | sequoia-sq v1.5.1 (2026-11-26) | LGPL-2.0-or-later (not verified) | yes (Rust) | Supports SEIPDv1 and iterated and salted S2K. **README.md:1278-1279 says Obelisk's decrypt tests with Sequoia are "still pending"**. Sequoia's GnuPG drop-in (sequoia-chameleon-gnupg) v0.13.2 is dated 2026-12-02 | [GitLab](https://gitlab.com/sequoia-pgp/sequoia-sq) |
| RNP (used by Thunderbird) | v0.18.1 (2025-11-21) | BSD-2-Clause (GitHub: NOASSERTION) | yes (C++) | Not tested by Obelisk | [repo](https://github.com/rnpgp/rnp) |
| OpenPGP.js | v6.3.3 (2026-11-20) | LGPL-3.0 | yes (JS) | Not tested by Obelisk. The maximum S2K count is slow in a browser but valid (not measured) | [repo](https://github.com/openpgpjs/openpgpjs) |
| GopenPGP / ProtonMail go-crypto | gopenpgp v3.5.2 (2026-09-30). go-crypto v1.5.2 (2026-09-28) | MIT / BSD-3-Clause | yes (Go) | Not tested by Obelisk | [gopenpgp](https://github.com/ProtonMail/gopenpgp) |
| Bouncy Castle / PGPainless | PGPainless 2.0.4 (2026-07-09) | MIT / Apache-2.0 | yes (Java) | Not tested by Obelisk | [pgpainless](https://github.com/pgpainless/pgpainless) |

**Compatibility caveats for AES-256 symmetric with these pins.**
1. AES-256 is "SHOULD", not "MUST", in RFC 9580 §9.3. Every implementation listed supports it, but a minimal RFC 9580 implementation could support only AES-128.
2. Because Obelisk pins SEIPD v1, the GnuPG/LibrePGP vs RFC 9580 AEAD split (OCB "v5" packets against SEIPD v2) does not apply to its files. The pin test enforces this.
3. Using the maximum iteration count costs time, not compatibility.
4. `--compress-algo none` means no compressed-data packet, so a reader needs no ZLIB or BZip2 support.
5. Tests across implementations are not done yet: CI tests GnuPG only (2.5.22 on Windows, Ubuntu's GnuPG on Linux).

### 4.3 PAR2

Obelisk runs `par2 create -r<N> -n1 [allowed tuning flags] <file.par2> <payload>` (`pipeline.go:1693-1702`), then `par2 verify` and `par2 repair` (`writer.go:905,915`, `per_copy.go:79`). The par2 set covers a single file, the payload `<name>.tar` or `<name>.tar.gpg`.

| Program | Platforms | Latest (date) | License | Verify and repair? | Notes | Source |
|---|---|---|---|---|---|---|
| par2cmdline | all | v2.0.0 (2026-11-21) | GPL-2.0+ | yes | Reference. 2.0.0 moved to CMake and std::thread and added a library API (release notes). Obelisk CI tests 1.4.0 on Windows and Ubuntu's `par2` on Linux. The image and escrow carry 0.8.1 | [releases](https://github.com/Parchive/par2cmdline/releases) |
| par2cmdline-turbo | all | v1.5.0 (2026-08-20) | GPL-2.0+ | yes | A fork with ParPar's fast GF code. Same CLI | [repo](https://github.com/animetosho/par2cmdline-turbo) |
| MultiPar | Windows | v1.3.3.6 (2026-03-01) | not verified (no license detected on GitHub) | yes | Yutaka Sawada, 27 of 31 commits in 12 mo | [repo](https://github.com/Yutaka-Sawada/MultiPar) |
| QuickPar | Windows | 0.9.1 (2004, not verified) | freeware | yes | Unmaintained for about two decades | not verified |
| ParPar | all (Node) | v0.4.6 (2026-08-20) | not verified | **create only** (no verify or repair) | Cannot restore by itself | [repo](https://github.com/animetosho/ParPar) |
| par2deep | | not verified | not verified | | A frontend that calls par2. No repository could be confirmed | not verified |

**Caveats:**
- The payload name is generated by Obelisk. Whether it is always ASCII was not verified. par2cmdline 2.0.0 changed Windows path handling: "Fall back to the ANSI code page when a path is not valid UTF-8" (PR #341). That matters only for non-ASCII payload names.
- `-t`/`-T` thread flags (`toolconfig.go:66`) differ between builds. Obelisk retries without the extras if par2 refuses them (`pipeline.go:1699-1701`).

---

## 5. Build, CI and release

### 5.1 Go toolchain
- `go.mod:3` sets `go 1.26.0`. `go.mod:9` sets `toolchain go1.27.0`.
- `scripts/ci/go-version.sh` reads the toolchain line and fails if `Dockerfile` `ARG GO_VERSION` differs. It is `1.27.0` at `Dockerfile:14`.
- CI and release use `GOTOOLCHAIN: local` and `actions/setup-go` with that exact version.
- Upstream: go1.27.0 came out 2026-08-19. Patches since: 1.27.1 (09-01), 1.27.2 (10-08), 1.27.3 (10-20), 1.27.4 (11-10), **1.27.5 (12-08)**. Sources: [go.dev/dl JSON](https://go.dev/dl/?mode=json&include=all), [release history](https://go.dev/doc/devel/release), golang/go tag dates.
- License BSD-3-Clause. 4494 commits to golang/go in 12 months.

### 5.2 Docker
- Build stage: `FROM golang:${GO_VERSION}-alpine`, which resolves to `golang:1.27.0-alpine`. **Pinned by tag, not by digest.** Docker Hub last updated the tag 2026-08-19.
- Runtime stage: `FROM alpine:3.20` (`Dockerfile:24`). **Pinned by tag, not by digest.** Docker Hub tag `3.20` was last updated 2026-04-17 with digest `sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc`. **Alpine 3.20 support ended 2026-04-01** ([Alpine releases](https://alpinelinux.org/releases/)).
- `apk add --no-cache tar gnupg par2cmdline ca-certificates wget` (`Dockerfile:27`) installs versions that are not pinned. In v3.20 those are **gnupg 2.4.9-r0, par2cmdline 0.8.1-r1 and tar 1.35-r2** ([pkgs.alpinelinux.org](https://pkgs.alpinelinux.org/package/v3.20/main/x86_64/gnupg)).
- Drift: the comment at `Dockerfile:32` still says /data holds catalog.json, as vision §9 already notes. `docs/ARCHITECTURE.md:3-5` still says "flat-file catalog".

### 5.3 GitHub Actions

Each action is pinned by full commit SHA with a version comment. Each SHA was checked against `git/ref/tags/<version>`, and all match. softprops points at an annotated tag whose target is the pinned commit.

| Action | Pin | Version | Version date | Latest (date) | Used in |
|---|---|---|---|---|---|
| actions/checkout | 3d3c42e5aac5ba805825da76410c181273ba90b1 | v7.0.1 | 2026-07-20 | v7.0.1 | ci.yml (every job), release.yml |
| actions/setup-go | b7ad1dad31e06c5925ef5d2fc7ad053ef454303e | v7.0.0 | 2026-07-16 | v7.1.0 (2026-11-17) | ci.yml, release.yml |
| actions/setup-node | 820762786026740c76f36085b0efc47a31fe5020 | v7.0.0 | 2026-07-14 | v7.2.0 (2026-12-02) | ci.yml (windows, windows-sqlite, node) |
| actions/upload-artifact | 043fb46d1a93c77aae656e7c1c64a875d1fc6a0a | v7.0.1 | 2026-04-10 | v7.0.2 (2026-10-07) | ci.yml:315 |
| softprops/action-gh-release | efb35369e0ad2afab669f228072c1b0d510eae64 | v3.0.3 | 2026-08-30 | v3.0.5 (2026-11-30) | release.yml |
| docker/setup-qemu-action | 99012661954931238ded8c8b007157a8430204e1 | v4.4.0 | 2026-09-15 | v4.4.0 | release.yml |
| docker/setup-buildx-action | f87e5991a6d7451dcb8d9637bfbc97413f497069 | v4.4.1 | 2026-09-16 | v4.4.1 | release.yml |
| docker/login-action | dbcb813823bdd20940b903addbd779551569679f | v4.6.0 | 2026-07-29 | v4.8.0 (2026-11-05) | release.yml |
| docker/metadata-action | dc802804100637a589fabce1cb79ff13a1411302 | v6.2.0 | 2026-07-02 | v6.2.0 | release.yml |
| docker/build-push-action | c3c9e263c25d99ce0380d002d59b67737d91b0dc | v7.4.0 | 2026-09-15 | v7.4.0 | release.yml |

Runners: `ubuntu-latest` and `windows-latest`. Both are moving labels.

### 5.4 Node in CI
- Windows jobs use `actions/setup-node` with `node-version: '24'`, a moving major (`ci.yml:191,356,452`).
- **Linux jobs run `node` without setup-node**, so they use whatever Node the runner image ships (`ci.yml:84,139,145`). That is not pinned.
- The scripts (`scripts/ci/*.mjs`, `scripts/gui-preview`, `scripts/windows-alpha`) import only `node:` built-ins. The repository has no `package.json` and no npm dependencies.
- Node 24 "Krypton": LTS from 2025-10-28, maintenance from 2026-10-20, end of life 2028-04-30. The latest release is v24.24.0 (2026-12-07) ([schedule](https://github.com/nodejs/Release/blob/main/schedule.json)).

### 5.5 par2 and GnuPG in CI
- Linux (`ci.yml:40,136`): `sudo apt-get install -y gnupg par2` from Ubuntu's archive. **Versions are not pinned and not checksummed by Obelisk.** apt verifies its own archive signatures.
- Windows (`ci.yml:171-174` and `336-339`):
  - `PAR2_URL=https://github.com/Parchive/par2cmdline/releases/download/v1.4.0/par2cmdline-1.4.0-win-x64.zip`, with `PAR2_SHA512=e6e7048e3e1d2b7077c196ef37f38a266848f29021aaa676fa9fabffc9302073d9c8bae41dfd6b5122c76618432e3e544e0e94e5f9128dd867ef66b743088441`, checked at `ci.yml:200`.
  - `GNUPG_URL=https://www.gnupg.org/ftp/gcrypt/binary/gnupg-w32-2.5.22_20260831.exe`, with `GNUPG_SHA256=2e5841e345d56f05199351bfcf585d28c6dc2326c8f76962f1e402f41f6d10e9`, checked at `ci.yml:217`.
  - The checksums are copied by hand in two places and must change together. No GnuPG signature is checked.
- Escrow sources (`escrow_manifest.json`): par2cmdline **0.8.1** and gnupg **2.4.5** source tarballs, both with **`"sha256": ""`**. The manifest says a hash is "verified only when present". Neither matches the versions CI tests (1.4.0 and 2.5.22).

### 5.6 Release hosting and signing (`release.yml`)
- Trigger: a `v*` tag. CI runs first as a reusable workflow. The tag is classified as release (`vX.Y.Z`) or prerelease (`vX.Y.Z-…`), and any other tag is refused.
- Binaries are built with `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.appVersion=${TAG}"` for windows, linux and darwin on amd64 and arm64. Each zip includes README, LICENSE and RESTORE_RUNBOOK. The source tarball is made by `git archive` and embedded as `escrow/obelisk-src.tar.gz`.
- **Hosting: GitHub Releases** through softprops/action-gh-release. The release holds the zips, `obelisk-src-<tag>.tar.gz` and `SHA-256SUMS.txt`.
- **Container: ghcr.io/\<owner\>/\<repo\>**, multi-arch linux/amd64 and linux/arm64, through docker/build-push-action. Tags are `{{version}}`, plus `{{major}}.{{minor}}` and `latest` for non-prereleases. The build uses the GitHub Actions cache.
- **Signing: none.**
  - No GPG or minisign signature, no Sigstore or cosign, no `actions/attest-build-provenance`, no SBOM. The image push sets no explicit `provenance:` or `sbom:`. Whether build-push-action v7 adds a default provenance attestation was not verified.
  - `RELEASE_CHECKLIST.md:99,112,124,136` keeps public signing as an open gate. Windows binaries are unsigned (no Authenticode).

---

## 6. Notes found while auditing (for the drift list)

- `README.md:1133-1135` lists 7-Zip as a tar reader; 7-Zip 26.06 reads pax names correctly (tested), older versions are unproven (§4.1).
- `README.md:1278-1279`: decrypt tests with Sequoia and with older GnuPG are still pending.
- `escrow_manifest.json` pins par2cmdline 0.8.1 and gnupg 2.4.5 with empty sha256. The gnupg pin is in a series that reached end of life 2026-06-30.
- The container ships par2cmdline 0.8.1 and gnupg 2.4.9, while CI on Windows tests par2 1.4.0 and gnupg 2.5.22. Upstream par2cmdline is at 2.0.0. No single version set is tested end to end on all surfaces.
- `docs/ARCHITECTURE.md:3-5` describes a flat-file catalog, but SQLite is the default engine.
- klauspost/cpuid is v2.0.12 (2022) because blake3 v0.2.4 asks for that version. This is noted only, not a request to change it.

## Second review (step 9)

**Raised by: independent Claude subagent (step 9)**, a fresh general-purpose agent that had not seen the audit work, given the instruction "Check this report against the repository. List anything wrong, missing or overstated, with file:line. Do not change files." Each point below is the reviewer's, followed by the lead auditor's response. The lead auditor re-read the cited code for every point marked agreed.

1. **Raised:** Node.js 24 is a runtime dependency of the Windows alpha package, not only CI (`scripts/windows-alpha/Launch.cmd:7-12`).
   **Response:** Agreed; re-read Launch.cmd. Item 21 is now **Medium** for the alpha package: a tester without Node 24 cannot start it.
2. **Raised:** The escrow downloads (Obelisk binaries, reader sources) are unpinned, not just the two toolchain blanks.
   **Response:** Agreed; see HAZARDS.md hazard 14.
3. **Raised:** The container image's escrow source is the placeholder, because the image build never runs `git archive`.
   **Response:** Agreed; it was in HAZARDS.md and is now noted here.
4. **Raised:** Ratings disagree with HAZARDS (Alpine, 7-Zip).
   **Response:** Alpine: HAZARDS now matches (High). 7-Zip: disagreed, see HAZARDS.md step 9 log.
5. **Raised:** Minor: ustar mtime holds only for 1970-2242; wget and ca-certificates are image dependencies; cmd.exe is a restore-path dependency on Windows.
   **Response:** Agreed; noted below.

### Notes added in step 9

- Node.js 24 x64 is required to start the Windows alpha package (`scripts/windows-alpha/Launch.cmd:7-12`, SUPPORTED.md:6): Medium.
- Escrow: Obelisk binaries, SHA-256SUMS and the reader sources (LibRaw 0.21.2, dcraw 9.28.0, OpenJPEG 2.5.2) are fetched without an expected hash (`escrow.go:496-498`, `escrow_manifest.json`).
- The container image ships the placeholder escrow source (`release.yml:115-170` builds with `COPY . .`; the image has no git).
- The image also depends on wget and ca-certificates for its HEALTHCHECK (`Dockerfile:27`).
- On Windows, the spanned hand restore depends on cmd.exe (`copy /b`).
- A ustar mtime holds only for 1970-2242; other times get a pax record.
