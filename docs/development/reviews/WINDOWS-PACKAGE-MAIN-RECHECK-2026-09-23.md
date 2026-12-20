# Windows developer package — focused recheck on main 6198cb9 — 2026-09-23

**ACCEPT WITH FINDINGS**

The package built from main `6198cb9` keeps every property accepted for
`a406f07` (ZIP `0c386d87…`):
- It rebuilds byte-identically from a clean worktree.
- Only the four members the diff predicts changed.
- The launcher-only executable still has no reachable server, listener, HTTP
  client, process start or escrow payload, and it reports its version.
- The package suite, the refusal matrix, the `Launch.cmd` walkthrough and both
  Mark-of-the-Web paths pass.

R-M3R-2 and R-M3R-4 are closed. The only open item is the earlier Low finding
R-M3R-1, carried forward unchanged because `Launch.cmd` is byte-identical.

This is not owner acceptance, release approval, second-machine qualification or
security certification. No source was edited. Nothing was committed, pushed,
released or changed in policy. This report is the only checkout change, and it is
uncommitted.

## Independence (read this first)

This is **not an independent review**. The reviewer is Claude (Opus 5.5), in the
same session that wrote most of the changes under review:
- the M4b cleanup commits (`b021d12`, `6904901`, `474975c`, `07a2ca5`);
- the adapter refusal fix (`105ea4b`);
- the CI fixes (`83606b5`, `95f58d9`, `fa002b5`);
- the merge resolutions;
- the M3 author's own changes, which were reviewed earlier in this session.

The results below are executed checks and can be re-run by anyone. The judgement
calls are the author's. An independent pass should re-read §1 in particular.

Executors:
- **reviewer:** this session.
- **CI:** GitHub Actions run `35869999087` on `6198cb9`.

Evidence root **R**: `%LOCALAPPDATA%\ObeliskDev\main-recheck-20260923-095754`

## Subject and checkpoint

- `origin/main` = `6198cb995fc01a8f83a2dd41c6141413cfd450be`, the merge of PR #3,
  which contains `fa002b5`.
- The reviewer used a detached worktree at `R\worktree` (clean at entry, removed at
  closeout). The main checkout was not touched apart from this report.
- Frozen ZIPs, hashed at entry and at exit: `33d1d9e5…00d2` and `f25125c4…c5de`.
  Both are unchanged.

## 1. Diff a406f07..6198cb9 for everything that reaches the package or binary (reviewer, read)

Scope: every path in the build's `build-source.json` (95 files), plus the
packaged runtime and launcher files, the builder scripts and LICENSE. That is 118
paths. **25 of them changed.** Every hunk was read in full.

| File(s) | Reaches | Change |
|---|---|---|
| `scripts/gui-preview/catalog-adapter.mjs` | package | A well-formed `{"ok":false,"error":…}` load response now fails the mode at once and gives the reader a 2 s grace period to exit before a kill. Invalid responses are still killed at once. The display is unchanged, and no catalog data can appear on refusal. |
| `scripts/windows-alpha/SUPPORTED.md` | package | "links no code" becomes "has no reachable code". New paragraph: use `Launch.cmd` for every action; the exe alone only prints its refusal. |
| `main_gui.go` | guionly binary | The nine helper copies are removed, along with their `log` and `filepath` imports. `appVersion` has no literal default, and an unstamped build reports `unstamped`. |
| `app_helpers.go` (new, untagged) | guionly binary | The nine helpers moved from `main.go`. An AST comparison with `a406f07:main.go` shows **9 of 9 identical** (reviewer, executed: `R\astcmp`). |
| `hardening.go` (new, untagged) | compiled, not linked | Loopback Host and Fetch-Site rules, config redaction, the helper environment allowlist, `helperCommand`/`helperCommandContext`/`burnShellCommand`, and capped and cleaned tool text. None of it is linked into the guionly binary (§3). |
| `adopt.go`, `burner.go`, `deviceid_*.go`, `dvdisaster.go`, `escrow.go`, `ltfs_unix.go`, `metadata.go`, `pipeline.go`, `privacy.go`, `smart*.go`, `stenc.go`, `tape.go`, `writer.go` | compiled, not linked | `exec.Command*` becomes the hardening helpers, and stored error text is capped. `writer.go`'s `tail` now cuts on a character boundary and cleans its output. |
| `setup.go` | compiled, not linked | The setup response returns `redactConfig(cfg)`. |
| `main.go`, `ui/index.html` | build source only | Excluded by `!guionly`: API Host/Fetch-Site guard, token redaction, capped JSON errors, and helper removal. `ui/index.html` is embedded only by `main.go`. |
| `go.mod` | build | Comment only. `toolchain go1.27.0` is unchanged. |

Not changed since a406f07: `Launch.cmd`, `launcher.mjs`, QUICKSTART, TESTING,
BUG-REPORT, the other preview modules, `build.mjs`, `zip.mjs`,
`package-files.mjs` and `gui_catalog.go`/`gui_inventory*.go`.

## 2. Reproduction (reviewer, executed)

`node scripts/windows-alpha/build.mjs R\build-{1,2} "C:\Program Files\Go\bin\go.exe" %USERPROFILE%\go\pkg\mod`
from the clean 6198cb9 worktree. Go 1.27.0, Node v24.19.0, host 10.0.19045. Both
builds exited 0 with 23 entries.

| Artifact | SHA-256 |
|---|---|
| **ZIP `0.9.2-dev-comparison.6198cb995fc0-windows-amd64-local.zip`** (build 1) | **`45a5bebd2ade73cc04174758963a3ce2e0a6ce445ae3ece56996ccd8cd18afd9`** |
| Same ZIP, build 2 | `45a5bebd…afd9`, identical |
| `build-source.json` | identical across both builds |
| `bin/obelisk.exe` | `f5342d1698b637bbaba553e1614c50c9f7515b0f657c774b9f6d1f782a44ca14` (8,041,472 bytes) |

Same limit as before: one host, one toolchain, one module cache.

## 3. Members, manifest, binary (reviewer, executed)

**Members.** 23 entries, all stored, dated 1980-01-01, no unsafe names. Both
builds are identical. Compared with the accepted `a406f07` ZIP, **exactly 4
members changed**:

| Member | SHA-256 (6198cb9) |
|---|---|
| bin/obelisk.exe | f5342d1698b637bbaba553e1614c50c9f7515b0f657c774b9f6d1f782a44ca14 |
| preview/catalog-adapter.mjs | 1aa5ad86b2451c210316cfef06323877c21d1018e1d9f67a71747c8782881081 |
| SUPPORTED.md | a2adff333b1880f12ae89c3ffa0fb9842204fe0d4a62416a5bd6c83129425371 |
| package-manifest.json | 70c6a6be5e6429c42925e9b9d92d4d5204e14e7d6482239825123d3a7ade4ce3 |

The other 19 members are byte-identical to the accepted package; the full table is
in `R\members.json`.

**Manifest.**
- 22 file entries with 0 mismatches against the members.
- Every script, preview and LICENSE member equals its committed blob at 6198cb9
  (0 mismatches).
- 10 `scriptIdentities`, all at revision `6198cb99…`, with 0 mismatches.
- `sourceCommit` `6198cb99…`, `version` `0.9.2-dev-comparison.6198cb995fc0`,
  `toolchain` go1.27.0, flags `-trimpath -buildvcs=false -tags guionly -X main.appVersion=…`.
- `go version -m` confirms `-tags=guionly`, `-trimpath=true` and CGO off.

**Binary symbols**, compared with a full-build control from the same worktree:

| Symbol | GUI | Full |
|---|:-:|:-:|
| `main.main`, `runGUIInventory`, `runGUICatalog`, `appVersion` | ✓ | ✓ |
| `main.api`, `uiFS`, `runJob`, `apiGuard`, `loopbackHostAllowed` | — | ✓ |
| `main.helperCommand`, `helperCommandContext`, `burnShellCommand`, `helperEnv` | — | ✓ |
| `net/http.(*Server).Serve`, `net.Listen`, `net.(*TCPListener).Accept`, `net/http.(*Transport).RoundTrip` | — | ✓ |
| `os/exec.Command`, `os/exec.(*Cmd).Start`, `os.StartProcess`, `syscall.CreateProcess` | — | ✓ |
| `main.embeddedObeliskSource`, `main.escrowManifestJSON` | — | ✓ |
| `net.(*Dialer).DialContext`, `syscall.Listen`/`Connect` (linked through `net/http` initialization) | ✓ | ✓ |

- **`main.*` symbol count:** 70 in the GUI build, against 1,208 in the full build.
- **Reachability** (`-dumpdep`, walked from `main.main` without entering package
  initializers): the dialer, the listen/connect/bind/socket syscalls,
  `net.Listen`, `os.StartProcess`, `syscall.CreateProcess`, `burnShellCommand`
  and `net/http.(*Transport)` are all **not reached**.
- One false positive: a prefix match hit `main.helperCommandContext.arginfo1`,
  which is argument metadata, not code. `go tool nm` shows no `helperCommand`
  symbol in the binary.

**Strings** (ASCII and UTF-16LE):
- No local paths, credentials, UI or route markers.
- No `hardening`, `gnupghome`, `m4b` or `main-recheck` strings.
- The 21 `nathansottung` hits are the public module path.
- `0.9.2-dev-comparison.6198cb995fc0` appears once, `unstamped` once (the live
  fallback), and **`0.9.0-dev` 0 times**.

## 4. Behaviour (reviewer, executed; CI where marked)

| Run | Location | Result |
|---|---|---|
| `package.test.mjs` from the 6198cb9 worktree, build 1 | `R\pkgtest\extracted-one` and `…\relocated café O'Brien & +%#` | **13 pass, 0 fail, 0 skip** |
| Refusal matrix, extracted exe, fake profile with `.obelisk`/`.mnemo` configs | `R\refusal` | **29/29 exit 2** within 138 ms. Versioned refusal text, no stdout, no port accepted, tree unchanged, `-data` not created. Both real modes with no arguments exit 1. |
| Walkthrough through **`Launch.cmd`** (`cmd.exe /d /s /c`), relocated hostile-path extract | `R\walk` | See below |
| CI `35869999087` on `6198cb9` (CI) | GitHub | Linux, Windows and Node all succeeded. The Windows gate reported **323 pass, exactly the 7 known failures, 10 skip**, and the GnuPG step's agent check printed `agent-ok`. |

Walkthrough details (reviewer):
- `generate-pair` exit 0, with 11 source files on each side.
- ALPHA OFF, BETA OFF and BETA ON inventories each exit 0 with `published:true`,
  recording 11 / 11 / 9 files. Each reports `version`
  `0.9.2-dev-comparison.6198cb995fc0`.
- Re-running ALPHA `off.json` exits 1 and leaves its bytes unchanged. Sources are
  unchanged.
- Classes computed independently from the catalogs:
  - OFF/OFF: union 12, **9 / 1 / 0 / 1 / 1**;
  - ALPHA-OFF/BETA-ON: union 12, **7 / 1 / 0 / 3 / 1**.

  Both match QUICKSTART.
- `view A B` and then `view A B-on`:
  - HTTP 200, legacy `/api/keys` 404;
  - query groups 11/11 and 11/9;
  - `Native catalog reader version: 0.9.2-dev-comparison.6198cb995fc0`;
  - still live before the final LF of `stop`;
  - both readers exit 0 and "Packaged child waited" reports 0;
  - the URL refuses connections afterwards, and the catalogs are unchanged.

## 5. Mark-of-the-Web (reviewer, executed; `R\motw`)

Copies of the build-1 ZIP (hash unchanged) were tagged `ZoneId=3`, with one copy
then unblocked via `Unblock-File`. Both were extracted with
`Shell.Application…CopyHere`, Explorer's compressed-folder handler.

| Extract | Tagged files | Command Prompt (`check`, `generate`, both inventories, `view`/stop) | Double-click (`InvokeVerb('open')`) |
|---|---|---|---|
| ZoneId=3 | **23/23** | All exit 0, no prompt. Inventories publish with the version; readers and child waited 0; URL refused after stop. | **"Open File - Security Warning"**: Unknown Publisher, Windows Command Script, Run/Cancel. Screenshot of the dialog only: `R\motw\dblclick\dialog-real-motw.png`. Dismissed with Cancel; nothing ran. |
| Unblocked | **0/23** | Same results, no prompt | No dialog. `Launch.cmd` ran the launcher: a stub copy with a byte-identical `Launch.cmd` logged 1 invocation. |

This matches QUICKSTART's "What Windows may still show" section. Not executed: a
real browser download, the Properties checkbox, and a double-click from Explorer's
own window.

## 6. Prior findings

| ID | Status | Evidence |
|---|---|---|
| **R-M3R-2**: SUPPORTED "links no code" overstated | **Closed** | The packaged `SUPPORTED.md` contains "has no reachable code" once and "links no code" 0 times. §3 confirms that nothing reachable listens, makes HTTP requests or starts processes. |
| **R-M3R-4**: dead `0.9.0-dev` literal | **Closed** | The packaged exe has 0 occurrences. `main_gui.go` declares `appVersion` without a literal. `TestGUIOnlyBinary` checks both absence (with a full-build control) and the `unstamped` fallback. |
| R-M3R-3: toolchain pin vs Docker/CI | Closed (read) | `Dockerfile` has `ARG GO_VERSION=1.27.0`, checked against go.mod by `scripts/ci/go-version.sh`. CI and release take the version from go.mod; no `stable` remains. |
| R-M3R-1: `%*` re-parses unquoted `^`-escapes | **Open (Low), unchanged** | `Launch.cmd` is byte-identical to the a406f07 package. QUICKSTART still says to keep quotes. |

## Findings

| ID | Severity | Finding | Suggested action |
|---|---|---|---|
| R-M3R-1 | Low (carried) | See §6. Only reachable through tester-typed unquoted escapes. | As before: say explicitly that paths must be quoted and `^` must not be used. |
| R-MAIN-1 | Info (process) | This recheck was performed by the session that authored the changes; it is not independent. | An independent reader should re-check §1 and the adapter refusal change before tester distribution. |
| R-MAIN-2 | Info (docs) | SUPPORTED says the exe "on its own only prints its refusal message". That is true for a bare or unknown invocation. With the two mode flags and valid arguments it runs those modes, as SUPPORTED says one paragraph earlier. | Optional: "run without the launcher's arguments, it only prints its refusal message". |

No Critical, High or Medium findings.

## Executed vs. read

**Executed (reviewer):**
- worktree, two builds and hash comparison;
- member and manifest parsing, and blob comparison;
- AST comparison of the moved helpers;
- `go version -m`, `go tool nm` against a full-build control, `-dumpdep` reachability;
- the byte scan;
- `package.test.mjs` (two extractions);
- the 29-case refusal matrix;
- the `Launch.cmd` walkthrough with independent class computation;
- MOTW extraction (tagged and unblocked), Command Prompt runs, and the
  double-click probe with a dialog-only screenshot;
- frozen-ZIP hashes at entry and exit.

**Read only:**
- the diff hunks in §1 (all 25 files in scope);
- `hardening.go` in full;
- `Dockerfile` and `ci.yml` for R-M3R-3.

**From CI, not re-run locally for this recheck:** the full Go suite and gate, and
the Node suites, on `6198cb9` (run `35869999087`, all succeeded).

**Not executed:**
- a hand browser walkthrough;
- the Chrome rehearsal;
- an interactive console, Ctrl+C and `Terminate batch job`;
- a real browser download;
- a clean VM or second machine;
- an independent human review.

## Handoff

1. Verdict **ACCEPT WITH FINDINGS** for main `6198cb9`; owner acceptance is a separate step and is not recorded.
2. ZIP `0.9.2-dev-comparison.6198cb995fc0-windows-amd64-local.zip`, SHA-256 `45a5bebd2ade73cc04174758963a3ce2e0a6ce445ae3ece56996ccd8cd18afd9`, rebuilt twice byte-identically.
3. Only 4 of 23 members changed from the accepted a406f07 package (exe, adapter, SUPPORTED, manifest), exactly as the diff predicts.
4. Exe: no reachable server, listener, HTTP client, process start, hardening helper or escrow payload; the version is present and `0.9.0-dev` is gone.
5. `package.test.mjs` 13/13; refusal matrix 29/29 exit 2; the `Launch.cmd` walkthrough gives 9/1/0/1/1 and 7/1/0/3/1.
6. MOTW: Command Prompt runs with no prompt, tagged or not; double-click on a tagged extract shows the documented warning, and Cancel runs nothing.
7. CI on `6198cb9`: Linux, Windows (exactly 7 known failures) and Node all succeeded.
8. R-M3R-2 and R-M3R-4 are closed; R-M3R-3 is closed by reading; R-M3R-1 (Low) stays open.
9. This is an author-session recheck, not an independent review (R-MAIN-1); an independent pass should re-read §1.
10. Frozen `33d1d9e5…` and `f25125c4…` are unchanged; the worktree is removed; this report is uncommitted; evidence is in `R`.
