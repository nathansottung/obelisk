# Windows launcher-only package (M3) focused re-review — 2026-09-22

**ACCEPT WITH FINDINGS**

The fixes in `c27c43e` and `a406f07` close the prior Medium finding (R-M3-1) and
five of the seven Low/Info findings. The other two are partly closed. The ZIP
`0c386d87…f93d` rebuilds byte-identically from `a406f07` in a separate worktree.
It has 23 members, and all of them match the manifest and the committed blobs. The
packaged exe carries and reports its version, links no server, listener, HTTP
client, process start or escrow payload, and refuses every non-GUI invocation with
exit 2. A downloaded ZIP extracted by Explorer now runs from Command Prompt without
any prompt. Double-clicking `Launch.cmd` from that extract shows the "Open File -
Security Warning" dialog exactly as QUICKSTART describes, and Cancel prevents
execution.

There are no Critical, High or Medium findings. The new findings (R-M3R-1…4) are Low
or Info: a `%*` re-parse of unquoted escapes in `Launch.cmd`, one overstated
SUPPORTED sentence, a go.mod comment that over-claims the pin, and a dead default
version string.

This is not owner acceptance, public-release approval, second-machine
qualification or security certification. Owner acceptance is not recorded here. No
source was edited. The only checkout change is this uncommitted report.

## Authority, independence and executors

The owner submitted the focused re-review prompt in the Claude Code chat on
2026-09-22. **Reviewer:** Claude (Opus 5.5), in a session that wrote neither M3 nor
the fixes. **Fix author:** the session recorded as co-author of `c27c43e` and
`a406f07` (same model family). This is a context-separate AI review, not an
independent human review. No delegation was used.

Every result is marked **(reviewer)** or **(author)**. Author results appear only
for comparison.

- Evidence root **R**: `%LOCALAPPDATA%\ObeliskDev\m3-rereview-20260922-185745`
- Author evidence **A**: `…\ObeliskDev\m31-verify`. Only the `final-a` ZIP was
  hashed and used. The author's test logs were not examined.

## Subject and checkpoint

- Branch `feat/m3-launcher-binary`, HEAD `a406f07525d2a8ce1e46d8c3ce21712d99b3f7eb`,
  on `c27c43e` on `ae01f16`.
- At entry, the only untracked items were `Untitled.pdf`, `docs/Obelisk.fig`,
  `docs/review/` and the prior review report. No tracked changes. All were left
  untouched.
- The reviewer added two detached worktrees under R (`a406f07` and `ae01f16`) and
  removed them at closeout. `git worktree list` shows only the main checkout. No
  branch, commit, push, tag, release, upload, install or policy change was made.
- Frozen ZIPs, hashed at entry and at closeout (reviewer): `33d1d9e5…00d2` and
  `f25125c4…c5de`. Both are unchanged.

## Prior findings: new status

| ID | Prior | Status | Evidence (reviewer) |
|---|---|---|---|
| **R-M3-1** MOTW dead end | Medium | **Closed** | `Launch.ps1` is replaced by `Launch.cmd`. From a ZoneId=3, Explorer-extracted package, `check`, `generate`, both inventories and `view`/stop all exit 0 from `cmd.exe` with no prompt (§6). Double-click shows the dialog QUICKSTART describes, and Cancel runs nothing. QUICKSTART's Unblock-before-extract step leaves 0 of 23 files tagged. |
| R-M3-2 no-op version stamp | Low | **Closed** | `main.appVersion` is linked. The string `0.9.2-dev-comparison.a406f07525d2` appears in the exe, in the refusal text, in each inventory result, in the reader line and in the viewer footer (§4, §5). See R-M3R-4 for the leftover default literal. |
| R-M3-3 unpinned toolchain | Low | **Closed for the package; open elsewhere** | go.mod has `toolchain go1.27.0`. `build.mjs` asserts the exact `go version` and records `build.toolchain`. Dockerfile and release CI do not follow the pin (R-M3R-3). |
| R-M3-4 guionly never vetted | Low | **Closed** | `go vet -tags guionly .` exits 0 in the worktree. `build.mjs` runs it on the build source (exit 0 in the repro `commands.json`). |
| R-M3-5 test strength | Low | **Closed** | The Go absent list adds `net.Listen`, `TCPListener.Accept`, `Transport.RoundTrip`, `os/exec.Command`, `Cmd.Start`, both escrow symbols and the escrow bytes. The package test checks that the port is free **after** exit and that the exit is prompt, using a profile with `.obelisk`/`.mnemo` configs. The syscall-level primitives are not asserted (see R-M3R-2). |
| R-M3-6 doc wording | Low | **Closed** | QUICKSTART names `33d1d9e5…` as superseded and says "The executable has no HTTP server…; `view` runs the package's own Node.js viewer". SUPPORTED now points to `docs/development/reviews/`. A new overstatement is logged as R-M3R-2. |
| R-M3-7 records | Info | **Partly closed** | `TESTING.md` exists and is packaged. There is still no M3 implementation record, and no status record changed: `git diff 4878a2d..a406f07 -- docs` is empty. Both review reports are uncommitted. |
| R-M3-8 no `go mod verify` | Info | **Closed** | `build.mjs` runs `go mod verify` (exit 0, 92 ms in the repro `commands.json`). |

## 1. Diff (reviewer, read)

`git diff --stat ae01f16..a406f07`: 41 files, +392/−120. Read in full: `Launch.cmd`,
`main_gui.go`, `build.mjs`, `package.test.mjs`, `go.mod`, QUICKSTART, SUPPORTED,
TESTING, BUG-REPORT, `.gitattributes`, `gui_catalog.go`, `gui_inventory.go`,
`catalog-adapter.mjs`, `catalog-ui.mjs`, `server.mjs`, `launcher.mjs`,
`package-files.mjs` and `gui_only_build_test.go`.

| Change | Assessment |
|---|---|
| `Launch.cmd` (13 lines, ASCII, CRLF, `*.cmd -text`) | Uses `setlocal DisableDelayedExpansion`, finds `node.exe` via `%%~$PATH:I`, runs `"%OBELISK_NODE%" "%~dp0launcher.mjs" %*`, then `exit /b %ERRORLEVEL%`. Correct for quoted arguments. Unquoted escapes are re-parsed (R-M3R-1). |
| `main_gui.go` | One line: the refusal now names `appVersion` and `Launch.cmd`. |
| `gui_inventory.go`, `gui_catalog.go` | Add a `version` field to the inventory result and to the reader's first response. Additive only. |
| `catalog-adapter.mjs`, `server.mjs`, `catalog-ui.mjs` | The reader version is validated (`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,63}$`), display-only, and optional for older readers. It is shown in the startup line and the footer. |
| `build.mjs` | Adds the toolchain assert, `go mod verify`, `go vet -tags guionly`, and the manifest fields `version`, `build.toolchain` and `prerequisites.shell`. |
| `package.test.mjs` | Moves to `cmd.exe /d /s /c` with a quoted path, taskkill of the process tree, 3 new tests, and a stronger refusal test. It has 13 tests. |
| 22 `*_test.go` files | Tagged `//go:build !guionly`. See §5 for default-run coverage. |
| `go.mod` | `toolchain go1.27.0`, with a comment (R-M3R-3). |

## 2. Reproduction (reviewer, executed)

`node scripts/windows-alpha/build.mjs R\repro-build "C:\Program Files\Go\bin\go.exe" %USERPROFILE%\go\pkg\mod`
ran in the `a406f07` worktree with Go 1.27.0 windows/amd64, Node v24.19.0 and host
10.0.19045. It exited 0 with 23 entries in 50 s.

| Artifact | Bytes | SHA-256 | Executor |
|---|---:|---|---|
| Claimed ZIP | — | `0c386d878e37b80e8d960fa0263611fead9f00bb2a056ee9a25eb8ed7345f93d` | author claim |
| A `final-a` ZIP | 8,197,883 | `0c386d87…f93d` | author build, hashed by reviewer |
| **R/repro-build ZIP** | 8,197,883 | **`0c386d87…f93d`** | **reviewer** |
| `bin/obelisk.exe` | 8,041,984 | `23eb5d5bbda62a0c9978f88b7cae2cbb8e1c55c4519ec2a970a421c575e88e4e` | reviewer |
| Full-build control exe (not packaged) | 15,349,248 | — | reviewer |

The reproduction is byte-identical. The same limits as before apply: one host, one
toolchain and one module cache. The manifest records `node` and `host`, so a
different patch version changes the ZIP hash.

## 3. Members and manifest (reviewer, executed)

The ZIP has 23 entries. All are stored (method 0) with 1980-01-01 timestamps. None
has an absolute path, a `..` segment or a backslash. The author and reproduction
listings are identical.

| Entry | Bytes | CRC-32 | SHA-256 |
|---|---:|---|---|
| bin/obelisk.exe | 8,041,984 | 1121730f | 23eb5d5bbda62a0c9978f88b7cae2cbb8e1c55c4519ec2a970a421c575e88e4e |
| preview/server.mjs | 8,484 | f35d5f4d | de0368c0ad6ff2a09a8a43034b920ffbd94857de71c243c3b409b632fa277356 |
| preview/stop-command.mjs | 966 | 56515a07 | 93ed563ff27c53e2c7951e9837ac9e192f7d2f0cb8890098034021875f45fe36 |
| preview/catalog-adapter.mjs | 9,305 | a25d7260 | 6327203b72d3329009a83262a21eb49a78a228426bacd182efa0f4206c4bfc46 |
| preview/index.html | 1,511 | 0f249c3f | bd3c41bc59bb3c0363b77f8a58495fb36d037902cadf524504ece47d27588a9a |
| preview/app.mjs | 25,884 | 4da9d3e5 | 82abcbaf623c8ffc9fb207f1050701a747032ec1a89bf1c98f8763cce9694db2 |
| preview/fixtures.mjs | 3,820 | c1ec328f | 0c1c7901dec126e906352d9759e31627e2b8d173995343387d382f0f3c980628 |
| preview/style.css | 15,166 | 83c2c556 | c83a028b4acd992be316f918770a77cb723685b57f1d74e8d576d5c4324f12c7 |
| preview/catalog-ui.mjs | 16,373 | 75940a6d | a61babc12646f887c4fdf51dcaf62d2efdaaeae3e6ff919a496b58a0875db0cd |
| preview/catalog-protocol.mjs | 5,299 | c3532bd3 | 0d8b4c96553b3a4ba2116f13f7ee2959ec9c185e62780f29d5c749d45cd4c3d1 |
| preview/catalog-names.mjs | 1,083 | 6b097a1b | bb474efa405372e1f64abd46068f398444018c28abda1a06053975f89e0f22e9 |
| preview/recorded-comparison.mjs | 4,986 | 6673580a | 8cf3a8402c6487f6a40c31f94b9bc121e47e611d94f21861d1ed901febec8fc0 |
| preview/comparison-ui.mjs | 7,569 | 3253cdf2 | 8075d2dcc060010fd7b5679298cb6801a5990b17b085b1240a7f5de173381d41 |
| Launch.cmd | 621 | 843cad2a | cb448902459b46be59f5a84ac82a395a05e882e79b450353daa1c0ad744ecc0b |
| launcher.mjs | 8,912 | 5ed33ac2 | afb8c8ca8e06c44c72739c931ebde93dccf04fe5d2f45a6113b0eae78ede821b |
| tutorial-fixtures.mjs | 1,160 | 02c5d87b | 0b78078eb79c661b81004485e576a2b7731b5273f1d805f2821dd79c883b8d7f |
| QUICKSTART.md | 11,809 | fa363e02 | f19db1126985963ae72e2e77dd4d5bc3218db6fd434aef89ab17c596a054bd59 |
| SUPPORTED.md | 6,419 | a7a21c0f | 0d4974a4f135185abd8dbdbc9da2d7c0a7be2c31ed71e147d2db2b2c5af1050b |
| TESTING.md | 2,722 | 0efaa8ca | b066a02459002d2e335614d9857df412aea559daf299980868afa6da8c104eb9 |
| BUG-REPORT.md | 1,227 | db02c2f7 | 340586a25457481ec83630bf78a46686185b75a97005a512e4f254e8d04bc705 |
| LICENSE | 1,076 | eef58bf2 | 07fa9d18f12dc119b85d838c2cd94b40716c6182f4a98c20597cee9dc15e9f3a |
| THIRD-PARTY-NOTICES.txt | 12,189 | 9ee89b47 | 684f1ee151c75906f737676134aa13babfdaf0e17fb609ff487a29885adccc0f |
| package-manifest.json | 6,694 | 88e89997 | 77faab4c20621861a1454e4a2671e04ff6206d50ab29ad4cf1259c1ad444d949 |

Checks against the manifest and the source:

- The manifest `files` list has 22 entries, and all bytes and hashes match the
  members.
- Every script, preview and LICENSE member equals its `git show a406f07:<path>`
  blob (0 mismatches).
- All 10 `scriptIdentities` match the blobs at revision `a406f07…`.
- `Launch.ps1` is absent, and `Launch.cmd` and `TESTING.md` are present.

| Field | Manifest | Actual | Match |
|---|---|---|---|
| `sourceCommit` | `a406f07525d2…99b3f7eb` | worktree HEAD | ✓ |
| `version` / `packageID` | `0.9.2-dev-comparison.a406f07525d2` / `…-windows-amd64-local` | exe string, all reported versions | ✓ |
| `build.goVersion` / `toolchain` | go1.27.0 / go1.27.0 | `go version -m`: go1.27.0; go.mod `toolchain go1.27.0` | ✓ |
| `build.flags` | `-trimpath -buildvcs=false -tags guionly -ldflags -X main.appVersion=…a406f07525d2` | `-tags=guionly`, `-trimpath=true`, CGO_ENABLED=0; the version is present in the exe | ✓ |
| `build.GOPROXY` | off | env in `build.mjs` | ✓ |
| `prerequisites.shell` | Launch.cmd via Command Prompt; no PowerShell | `Launch.cmd` commands contain no PowerShell | ✓ |
| `binary` | launcher-only …; reports version in results, handshake and refusal | §4, §5 | ✓ |

## 4. Binary contents (reviewer, executed)

Method:
- `go tool nm` on the packaged exe, compared with a full-build control from the same
  worktree;
- reachability traced with `go build -tags guionly -ldflags=-dumpdep`
  (`R/bin/gui.dumpdep`, `R/reach.mjs`), following edges from `main.main` without
  entering package `init` functions;
- an ASCII and UTF-16LE byte scan (`R/strings-scan.mjs`).

`main.*` symbols: 70 in the GUI build and 1,194 in the full build. The GUI build
went from 68 to 70 because of `main.appVersion` and its string.

| Symbol | GUI | Full |
|---|:-:|:-:|
| `main.main`, `main.runGUIInventory`, `main.runGUICatalog`, `main.appVersion` | ✓ | ✓ |
| `main.api`, `main.uiFS`, `main.runJob` | — | ✓ |
| `net/http.(*Server).Serve`, `net/http.(*conn).serve` | — | ✓ |
| `net.Listen`, `net.(*TCPListener).Accept`, `net.(*ListenConfig).Listen` | — | ✓ |
| `net/http.(*Transport).RoundTrip` | — | ✓ |
| `os/exec.Command`, `os/exec.(*Cmd).Start`, `os.StartProcess`, `syscall.CreateProcess` | — | ✓ |
| `main.embeddedObeliskSource`, `main.escrowManifestJSON` | — | ✓ |
| `net.(*Dialer).DialContext`, `syscall.Socket`/`Bind`/`Listen`/`Connect` | ✓ | ✓ |

**Reachability.**
- The `net` dialer and the socket syscalls are linked, as in the prior review. They
  survive only through `net/http`'s package initializer.
- From `main.main`, none of `DialContext`, `syscall.Listen`/`Connect`/`Bind`/`Socket`,
  `net.Listen`, `net.socket`, `Resolver`, `Transport` or `os.StartProcess` is
  reachable (8,473 nodes reached).
- The only `os/exec` hits in `-dumpdep` are metadata (`stmp_*`, `.opendefer`,
  `.arginfo1`). No `os/exec` symbol is in the final binary.

**Strings.**
- No local paths (`C:\Users`, the username as a path, `AppData`, `ObeliskDev`,
  `source\repos`, `go\pkg\mod`, `Program Files`).
- No tokens or credentials, no UI or route markers, and no `-listen`,
  `-init-config`, `.obelisk`, `.mnemo`, `escrow`, `obelisk-src`, `Launch.ps1`,
  `powershell` or evidence-folder names.
- The 21 `nathansottung` hits are the public module path. "private key", "secret",
  "token", `127.0.0.1` and `localhost` come from Go's standard library, as before.

**Version.** `0.9.2-dev-comparison.a406f07525d2` appears once, and so does the
refusal text "…use Launch.cmd". One dead `0.9.0-dev` literal remains (R-M3R-4).

## 5. Behavior (reviewer, executed)

| Run | Location | Result |
|---|---|---|
| `node --test scripts/windows-alpha/package.test.mjs`, `OBELISK_ALPHA_BUILD=A\final-a` (claimed ZIP) | `R/pkgtest-author-zip/extracted-one`, `…/relocated café O'Brien & +%#` | **13 pass, 0 fail, 0 skip**, exit 0 |
| Same, `OBELISK_ALPHA_BUILD=R\repro-build` | `R/pkgtest-repro-zip/…` (2 extractions) | **13 pass, 0 fail, 0 skip**, exit 0 |
| `go test -run TestGUIOnly -v .` | worktree `a406f07` | **2 pass** (3 subtests), 0 fail |
| `go test -json -count=1 .`, full default suite | worktree `a406f07` | **315 pass, 7 fail, 8 skip**; subtests 406 / 5 / 0 |
| Same, control | worktree `ae01f16` | **315 pass, 7 fail, 8 skip**; subtests 406 / 5 / 0 |
| `go vet .` / `go vet -tags guionly .` | worktree `a406f07` | both clean (exit 0) |

The seven failures are identical at both commits. They are the OBX-006 tar-Unicode
family, run under Git Bash, where PATH resolves `/usr/bin/tar`. The 8 skips are
identical and gated by environment or privilege. There are no regressions.

**The 22 `!guionly` tags do not drop tests from the default run.** `go test -list '.*' .`
gives the same 330 top-level test names at `ae01f16` and at `a406f07`
(`diff` is empty). Under `-tags guionly`, 217 tests now compile and list, where
before the package failed to compile. The guionly test run itself was **not
executed**.

**Refusal matrix** (reviewer; `R/refusal-matrix.mjs`, `R/refusal/refusal-matrix.json`):
- Target: the exe extracted from the claimed ZIP (`23eb5d5b…`).
- The profile variables pointed at a fake profile with **pre-existing
  `.obelisk\config.json` and `.mnemo\config.json`**.
- 29 invocations, the same set as the prior review.

Result:
- all 29 exit **2** within **98 ms**;
- stderr contains `Obelisk 0.9.2-dev-comparison.a406f07525d2: this build contains only --gui-disposable-inventory and --gui-catalog-readonly; use Launch.cmd`;
- 0 stdout bytes, no connection accepted on the probed port;
- the file tree is unchanged, and the `-data` target was not created.

Both real modes with no arguments exit **1** with their usage text.

**Walkthrough** (reviewer; `R/walkthrough.mjs`, `R/walk/walkthrough-results.json`).
Every step ran through **`Launch.cmd` via `cmd.exe /d /s /c`**, relative to the
package directory. The package was the relocated `café O'Brien & +%#` extract of
the reproduced ZIP, with a bounded PATH.

- `generate-pair` exit 0; the source walk finds 11 files per side.
- Inventories ALPHA OFF, BETA OFF and BETA ON (`--ignore-ds-store`) each exit 0 with
  `published:true`, record 11 / 11 / 9 files and report
  `version: 0.9.2-dev-comparison.a406f07525d2`.
- Re-running ALPHA `off.json` exits 1, and the bytes are unchanged. Sources are
  unchanged.
- Classes computed independently from the catalogs' `rel_path` + `sha256`:
  - OFF/OFF: union 12, reference 11, counterpart 11, **9 / 1 / 0 / 1 / 1**;
  - ALPHA-OFF/BETA-ON: union 12, 11 / 9, **7 / 1 / 0 / 3 / 1**.

  Both match QUICKSTART and TESTING.
- `view A B` and then `view A B-on`:
  - URL 200, legacy `/api/keys` 404;
  - query group sizes 11/11 and 11/9;
  - `Native catalog reader version: 0.9.2-dev-comparison.a406f07525d2`;
  - still live after `st` and before `op\r\n`;
  - both readers waited with code 0, "Packaged child waited" code 0;
  - the URL refuses connections after stop; catalogs unchanged.

**Browser (reviewer, automated; not by hand).** `browser-rehearsal.mjs` ran with
headless Chrome 153.0.8010.53 against the claimed-ZIP extracts. Note that this
harness starts `launcher.mjs` with Node directly, not through `Launch.cmd`.
- **9 sessions, 9 normal stops**, exit 0.
- Check counts: off 8, on 8, foreign 8, refused 2, static 3, pair 18,
  pair-reversed 18, pair-scope 19, pair-reopen 18. These are identical to the prior
  review.
- The reviewer inspected `R/browser/pair-scope/comparison-summary.png` (union 12;
  reference 11, counterpart 9; 7 / 1 / 0 / 3 / 1; the three `.DS_Store` rows are
  reference-only). The footer reads **"Read-only snapshot · reader
  0.9.2-dev-comparison.a406f07525d2"**.
- The reviewer also inspected `library-all.png`: OFF shows 11 included, and ON shows
  9 included with 2 excluded.

**SKIPPED:** the OFF/OFF → OFF/ON walkthrough *by hand in a browser*, Ctrl+C
together with Command Prompt's `Terminate batch job (Y/N)?`, and any interactive
console. The reviewer has no interactive session. The command walkthrough and the
automated rehearsal are substitutes, not a human pass.

## 6. Mark-of-the-Web (reviewer, executed; `R/motw`)

Setup:
- The claimed ZIP was copied twice (hash unchanged, `0c386d87…`), and each copy got
  a `Zone.Identifier` with `ZoneId=3` and `HostUrl=https://example.invalid/…`.
- In one copy the mark was then removed with `Unblock-File`. This is the equivalent
  of the Properties → Unblock checkbox. The GUI checkbox itself was not clicked.
- Both were extracted with `Shell.Application…CopyHere`, which is Explorer's
  compressed-folder handler.

| Extract | Tagged files | Executor |
|---|---|---|
| ZoneId=3 ZIP | **23 of 23** (ZoneId=3, ReferrerUrl = the ZIP path) | reviewer |
| Unblocked ZIP | **0 of 23** | reviewer |

**From Command Prompt** (`cmd.exe /d /s /c "Launch.cmd …"`, cwd = extract, bounded
PATH; `R/motw/motw-cmd-results.json`):

| Extract | `check` | `generate` | `inventory` off / on | `view` + stop | Prompt shown |
|---|---|---|---|---|---|
| ZoneId=3 | exit 0, `filesVerified` = manifest count (22) | exit 0 | exit 0 / 0, `published:true`, version reported | URL 200; readers and child waited 0; URL refused after stop | **none** |
| Unblocked | exit 0 | exit 0 | exit 0 / 0 | same | none |

`cmd.exe` does not consult the zone for a batch file started from the console. Node
then starts the tagged exe through CreateProcess, which gets neither an AES nor a
SmartScreen check. PowerShell and execution policy are no longer involved.

**By double-click** (`R/dblclick.ps1`). The probe calls
`Shell.Application…ParseName('Launch.cmd').InvokeVerb('open')` from a helper
process, which is Explorer's open verb. It never presses Run, and any dialog is
dismissed with IDCANCEL. The screenshot captures only the dialog window
(PrintWindow).

| Package | Dialog | Launcher ran? |
|---|---|---|
| Real ZoneId=3 extract | **"Open File - Security Warning"** (#32770) | no (Cancel) |
| Stub copy, ZoneId=3 `Launch.cmd` | same dialog | **no**: the stub log gained no line after Cancel |
| Stub copy, no MOTW, plain path | none | yes: `launcher.mjs` from the package directory |
| Stub copy, no MOTW, path `stub café O'Brien & +%# !^(1) 雪` | none | yes: the exact path was received |

Dialog text, verbatim:
- "The publisher could not be verified. Are you sure you want to run this software?"
- Name: `…\Launch.cmd`
- Publisher: **Unknown Publisher**
- Type: **Windows Command Script**
- From: local extract path
- Buttons: **Run** / **Cancel**, with "Always ask before opening this file" ticked
- Footer: "This file does not have a valid digital signature that verifies its
  publisher…"

Screenshot: `R/motw/dblclick/dialog-stub-motw-visible.png`, 480×351, dialog only.
This matches QUICKSTART's "Skipped Unblock and double-clicked" bullet word for
word. The first two probes ran the helper with a hidden window style. The dialog
then existed but was not shown, until IDCANCEL dismissed it. The visible re-run is
the recorded result.

A "stub copy" is the extract with `launcher.mjs` replaced by a 4-line argv logger.
`Launch.cmd` in it is byte-identical (`cb448902…`).

Not executed:
- a real browser download (the Zone.Identifier was written by the reviewer);
- the Properties-dialog checkbox;
- a double-click from Explorer's own window, as opposed to the shell verb from a
  helper;
- SmartScreen with reputation data;
- a clean VM.

## 7. Launch.cmd argument and path safety (reviewer, executed; `R/cmdargs`)

All cases run `cmd.exe /d /s /c "<line>"`, the way Command Prompt runs a typed line,
against stub copies.

| Case | Plain package path | Hostile package path `café O'Brien & +%# !^(1) 雪` |
|---|---|---|
| `Launch.cmd check` (relative) | exact | exact |
| Quoted workspace `…\ws café O'Brien & +%# !^(1) 雪 ;,=` | exact | exact |
| Quoted `%NOT_DEFINED%` | literal, exact | literal, exact |
| Quoted `%DEFINED%` | expanded by the **calling** shell (as documented), not by `Launch.cmd` | same |
| Quoted `!` and `^` | exact (delayed expansion off) | exact |
| Absolute `"…\Launch.cmd" check` from another cwd | `launcher.mjs` resolved in the package | same |
| Exit code 7 from the launcher | `cmd` returns **7** | **7** |
| No `node.exe` on PATH | exit 1, prerequisite message | — |
| A `node.exe` planted in the cwd | **not used**; PATH's Node was used | — |
| Unquoted `C:\a^&echo INJECTED` | **`echo INJECTED` ran**; launcher received `C:\a` | same |
| Unquoted `C:\a^^b` | launcher received `C:\ab` | same |

Quoted arguments, `%`, `&`, spaces and non-ASCII (including a CJK character outside
the OEM code page) are safe in the package path, in
`%~dp0` and in arguments. The unquoted-escape rows are R-M3R-1.

## 8. Dockerfile and CI Go versions (reviewer, read; report only)

| Consumer | Go | Effect of `toolchain go1.27.0` |
|---|---|---|
| `build.mjs` (package) | the Go exe passed in, `GOTOOLCHAIN=local` | must equal go1.27.0 or the build aborts ✓ |
| `Dockerfile` | `FROM golang:1.22-alpine` | INFERRED, not run: official golang images set `GOTOOLCHAIN=local`, so the image builds with Go 1.22.x, which meets `go 1.22.2`, and ignores the toolchain line. Under `GOTOOLCHAIN=auto` it would download go1.27.0 instead. |
| `ci.yml`, `release.yml` | `actions/setup-go@v5`, `go-version: stable` | builds with whatever "stable" resolves to on the run date. That equals go1.27.0 only by coincidence. `release.yml`'s six-platform binaries are not pinned. |

The package pin works. The go.mod comment "Release and package builds use exactly
this toolchain" is untrue for Docker and release (R-M3R-3). Nothing here changes
the package verdict.

## 9. Documentation (reviewer, read)

| Claim | Verdict |
|---|---|
| QUICKSTART: unblock the ZIP before extracting, and what Windows may show | Accurate. Unblock gives 0 tagged files. The double-click dialog text matches. Command Prompt gives no prompt. |
| QUICKSTART: "Command Prompt may then ask `Terminate batch job (Y/N)?`… either answer is fine" | Plausible from `Launch.cmd`'s structure (the next line is `exit /b`). **Not executed.** |
| QUICKSTART: "The executable has no HTTP server…; `view` runs the package's own Node.js viewer" | Accurate. Closes R-M3-6. |
| QUICKSTART/TESTING counts 9/1/0/1/1 and 7/1/0/3/1 | Accurate (§5, independent computation and browser). |
| TESTING step 6: the direct exe prints `Obelisk <version>: …` and exits 2 | Accurate (§5). |
| SUPPORTED: "links no code to listen on a port, make HTTP requests or start other programs" | **Overstated.** The listen, connect and dial primitives are linked through `net/http` init but unreachable from `main.main`. Nothing reachable listens, dials or spawns. R-M3R-2. |
| SUPPORTED: "its build tests check the linked symbols against a full-build control" | Accurate for the named symbols. |
| SUPPORTED: "`main.go` … is not compiled in, and the remaining backend code is not linked" | Accurate. |
| BUG-REPORT: version line fields | Accurate. |

## New findings

| ID | Severity | Finding | Suggested action |
|---|---|---|---|
| **R-M3R-1** | Low (robustness; tester-typed input only) | `Launch.cmd` expands `%*` inside a batch line, so cmd parses the arguments a second time. An **unquoted** caret-escaped metacharacter typed by the tester is executed. For example, `Launch.cmd view C:\a^&echo INJECTED` runs `echo INJECTED`, and `^^` loses a caret. Quoted arguments are unaffected (§7). QUICKSTART already says to keep quotes. This is not reachable from package or catalog content. | Say explicitly in QUICKSTART/TESTING that every path must be quoted and that `^` escapes must not be used. Optionally add a package test that fails on unquoted metacharacters. There is no simple batch-only fix for `%*`. |
| **R-M3R-2** | Low (docs) | SUPPORTED says the executable "links no code to listen on a port, make HTTP requests or start other programs". `net.(*Dialer).DialContext` and `syscall.Socket`/`Bind`/`Listen`/`Connect` are linked (through `net/http` init), though unreachable from `main.main`. The Go test does not assert the syscall level. | Reword to "no code path in the executable listens, makes HTTP requests or starts programs; the network primitives linked by package initialisation are unreachable". Optionally assert unreachability with `-dumpdep`. |
| **R-M3R-3** | Low (build hygiene; report only) | The go.mod comment says release and package builds use exactly `go1.27.0`. Only `build.mjs` enforces it. `Dockerfile` uses `golang:1.22-alpine` (INFERRED: builds with 1.22.x), and `ci.yml`/`release.yml` use `setup-go` with `stable`. | Narrow the comment to the Windows package builder, or pin `setup-go` with `go-version-file: go.mod` and bump the Docker base image. Track this with R-1. |
| **R-M3R-4** | Info | The exe still holds `main_gui.go`'s default literal `0.9.0-dev` as dead bytes, because `-X` replaces the variable, not the literal. A build without `-X` would report `0.9.0-dev`. The package test pins the reported version to the manifest, so the shipped package is unaffected. | None required. Optionally default to `"unstamped"` so an unstamped build is obvious. |

No Critical, High or Medium findings.

## Executed vs. only read

**Executed by the reviewer:**
- `git diff`/`show`/`ls-tree`/`worktree`;
- `build.mjs` in a separate worktree, plus a full-build control;
- member and manifest parsing and blob comparison;
- `go version -m`, `go tool nm`, `-ldflags=-dumpdep` with a reachability walk;
- a byte scan of the exe;
- package suite ×2 (four extractions), `TestGUIOnly*`;
- the full Go suite at `a406f07` and `ae01f16`;
- `go test -list` under both tag sets;
- `go vet` in two configurations;
- the 29-case refusal matrix plus 2 mode-usage cases;
- the `Launch.cmd` command walkthrough with an independent class computation;
- the Chrome rehearsal (9 sessions) and two screenshot inspections;
- the MOTW Explorer extraction (tagged and unblocked);
- the Command Prompt MOTW runs;
- the double-click probe (4+1 cases) with a dialog-only screenshot;
- the `Launch.cmd` argument matrix (20 cases);
- frozen-ZIP hashes at entry and closeout.

**Read only:**
- the source files listed in §1;
- `Dockerfile`, `ci.yml`, `release.yml`;
- the repro `commands.json`.

**Not executed:**
- a hand browser walkthrough;
- an interactive console, Ctrl+C and `Terminate batch job`;
- a real browser download or the Properties checkbox;
- a double-click from Explorer's own window;
- `go test -tags guionly .`;
- a Docker build or CI run;
- a clean VM or second machine;
- a real unsupported Node install;
- the author's `m31-verify` test logs.

## Handoff

1. Verdict **ACCEPT WITH FINDINGS** for ZIP `0c386d87…f93d` at `a406f07`; owner acceptance is a separate step and is not recorded.
2. The reviewer reproduced it byte-identically in a separate worktree (Go 1.27.0, same host and module cache); all 23 members match the manifest and the committed blobs.
3. R-M3-1 is **closed**: a MOTW-tagged Explorer extract runs every action from Command Prompt without a prompt; double-click shows the documented warning, and Cancel runs nothing.
4. R-M3-2, -4, -5, -6 and -8 are closed. R-M3-3 is closed for the package (Docker and CI are open, R-M3R-3). R-M3-7 is partly closed: TESTING exists, but there is no implementation or status record.
5. The exe reports `0.9.2-dev-comparison.a406f07525d2` everywhere claimed; no server, listener, HTTP client, process start or escrow payload is reachable.
6. Refusals: 29/29 exit 2 in ≤98 ms with the versioned text, no port and no writes, even with existing `.obelisk`/`.mnemo`.
7. Package suite 13/0 on both the claimed and the reproduced ZIP. The Go suite is identical at HEAD and at ae01f16 (315/7/8, OBX-006 only), and the default run has the same 330 tests.
8. The walkthrough through `Launch.cmd` and the Chrome rehearsal give OFF/OFF 9/1/0/1/1 and OFF/ON 7/1/0/3/1, with the reader version in the footer.
9. New findings, Low/Info only: unquoted `^`-escapes re-parsed by `%*` (R-M3R-1), SUPPORTED "links no code" overstated (R-M3R-2), go.mod pin comment vs Docker/CI (R-M3R-3), dead `0.9.0-dev` literal (R-M3R-4).
10. Frozen `33d1d9e5…` and `f25125c4…` are unchanged; the reviewer's worktrees are removed; this report is the only checkout change, uncommitted. Next: the owner decides acceptance and whether to fix the R-M3R items before any tester.
