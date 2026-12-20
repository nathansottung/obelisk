# Windows launcher-only package (M3) independent review — 2026-09-22

**ACCEPT WITH FINDINGS**

The M3 claim holds for the reviewed local Windows, unsigned, generated-data scope.
The packaged `bin/obelisk.exe` contains only `--gui-disposable-inventory` and
`--gui-catalog-readonly`. It refuses every other invocation with exit 2, binds
nothing and writes nothing. The ZIP rebuilds byte-identically from the commit in a
separate worktree. No finding is a safety defect in the package. One Medium
finding (R-M3-1, pre-existing) blocks handing the ZIP to a tester as a **download**.
Seven Low/Info findings are wording, identity and test-strength gaps.

This verdict is not owner acceptance, public-release approval, second-machine
qualification or security certification. Owner acceptance is a separate step and
is not recorded here. No fixes were made. The only file added to the checkout is
this report, and it is uncommitted.

## Authority, independence and executors

The owner submitted the M3 package-review prompt in the Claude Code chat on
2026-09-22. **Reviewer:** Claude (Opus 5.5), in a session that did not write M3.
**M3 author:** the session recorded as co-author of `ae01f16` (same model family).
This is a context-separate AI review, not an independent human review. No
delegation was used.

Every result below is labelled **(reviewer)** or **(author)**. Author results are
listed only for comparison and were not re-derived unless stated. Skips are listed
as skips.

Review evidence root, abbreviated **R**:

`%LOCALAPPDATA%\ObeliskDev\m3-review-20260922-171942`

Author evidence, abbreviated **A1**, **A2**, **AT**:

- `…\ObeliskDev\m3-launcher-build-20260922-170712-1`
- `…\ObeliskDev\m3-launcher-build-20260922-170712-2`
- `…\ObeliskDev\m3-package-test-20260922-170841`

The reviewer read these folders and did not modify them. The author's package-test
logs in AT were not examined, so they are not counted here.

## Subject and checkpoint

- Branch `feat/m3-launcher-binary`, HEAD
  `ae01f16f9ca89f8bf9a8db85d18beee88c3fa267`, parent
  `4878a2d14c74e4f3ab2e30a5de55b6df5c63ef16`.
- At entry, the only untracked items were `Untitled.pdf`, `docs/Obelisk.fig` and
  `docs/review/`. No tracked changes. All three were left untouched.
- The reviewer created two detached worktrees under R (`ae01f16` and `4878a2d`)
  and removed them with `git worktree remove` at closeout. `git worktree list`
  now shows only the main checkout. No branch was created. No commit, push, tag,
  release, upload or install was made.

## 1. Diff (reviewer, read)

`git diff --stat 4878a2d..ae01f16` shows 8 files, +381/−12:

| File | Change |
|---|---|
| `main.go` | +2: `//go:build !guionly` and a blank line. **Nothing else changed.** Confirmed. |
| `main_gui.go` | New, 101 lines. `//go:build guionly`. A two-case `switch` on `os.Args[1]`; everything else goes to stderr with exit 2. Adds exact copies of 10 helpers from `main.go`. |
| `gui_only_build_test.go` | New, 241 lines, untagged. Builds GUI and full binaries, compares symbols and bytes against a full-build control, runs a refusal loop, one inventory smoke test, and an AST drift check of the helper copies. |
| `scripts/windows-alpha/build.mjs` | Replaces the `e3d9bef` pin with a HEAD-derived base and a tracked-clean check. Reads launcher files from the commit, not the working tree. Adds `-tags guionly`, label `0.9.2-dev-comparison.<sha12>`, and manifest fields `binary`, `build.flags`, `build.GOPROXY`. Drops `acceptedRuntimeImplementation`. |
| `scripts/windows-alpha/package.test.mjs` | +18: one new test (refusal loop, port probe, manifest fields). |
| `scripts/windows-alpha/launcher.mjs` | Help text only (2 lines). **Not listed in the review prompt.** Read in full. |
| `QUICKSTART.md`, `SUPPORTED.md` | One paragraph each. |

**Doc count.** The prompt names three doc files, including TESTING. M3 changes
only two docs (QUICKSTART, SUPPORTED) plus the launcher help text. No TESTING file
exists in the repository (`git ls-files | grep -i testing` is empty). See R-M3-7.

## 2. Reproduction (reviewer, executed)

Command, run in the `ae01f16` worktree under `R\worktree`:

```text
node scripts/windows-alpha/build.mjs R\repro-build
  "C:\Program Files\Go\bin\go.exe" %USERPROFILE%\go\pkg\mod
```

These are the same Go executable and module cache as the author's builds, per
`A1/commands.json`. Go 1.27.0 windows/amd64, Node v24.19.0 x64, host 10.0.19045.
Exit 0; 22 entries.

| Artifact | Bytes | SHA-256 | Executor |
|---|---:|---|---|
| Claimed ZIP | — | `cbe16a80c9aadf82d3125df2141c80ecdb3397a5e593d78fcce624cd88e36dc9` | author claim |
| A1 ZIP | 8,189,179 | `cbe16a80…6dc9` | author build, hashed by reviewer |
| A2 ZIP | 8,189,179 | `cbe16a80…6dc9` | author build, hashed by reviewer |
| **R/repro-build ZIP** | 8,189,179 | **`cbe16a80…6dc9`** | **reviewer** |
| Packaged manifest | 6,122 | `9421e79507032fffb1b397935c4e36b175030f70bd6bc9087eb86da211115b5b` | reviewer |
| `bin/obelisk.exe` | 8,040,960 | `1b91fb75830a5e57861e0ec64d6685eb1a40d6be6ce6d26cd8a0ee760fa56054` | reviewer |
| `build-source.json` (93 entries) | — | `bcd00efd376bc19bdbec5d4902f2627cb39e084569bea475c7fa946b7c728faf` (identical in A1) | reviewer |
| Full-build control exe (not packaged) | 15,349,248 | `9c601b91…779c` | reviewer |

The ZIP is **byte-identical** across three builds: two by the author and one by
the reviewer from a separate worktree path. This is one host, one toolchain and one
module cache. It is not a cross-machine reproducibility guarantee. The manifest
records `node` and `host`, so a different Node patch version or OS build changes
the manifest and therefore the ZIP hash.

The frozen artifacts were checked at entry and at closeout. They are unchanged:

- `33d1d9e5087c35aca23606957777f3d13ff8267de798c9848c79ada4697f00d2`, the accepted
  comparison ZIP.
- `f25125c46acca5635b2297305d849888fbded129281708875a64289c4b22c5de`, the earlier
  inventory ZIP.

## 3. Members and manifest (reviewer, executed)

The ZIP has 22 stored entries, with fixed 1980-01-01 timestamps. No directories,
absolute paths or `..` segments. The entries match the `package-files.mjs`
allowlist exactly. Manifest hashes cover the 21 content entries and match the
extracted bytes in all four extractions.

| Entry | Bytes | CRC-32 | SHA-256 |
|---|---:|---|---|
| bin/obelisk.exe | 8,040,960 | 57b0faf9 | 1b91fb75830a5e57861e0ec64d6685eb1a40d6be6ce6d26cd8a0ee760fa56054 |
| preview/server.mjs | 8,302 | 6d045e44 | 23462190074dd33fb2e4a917d32bdbaf89f55806c9754bc26189618578f63a98 |
| preview/stop-command.mjs | 966 | 56515a07 | 93ed563ff27c53e2c7951e9837ac9e192f7d2f0cb8890098034021875f45fe36 |
| preview/catalog-adapter.mjs | 8,627 | 66af1b4d | a2390de2b093a40dba9bf4a7336561035ea60ad3111d55c287964a7e27b76980 |
| preview/index.html | 1,511 | 0f249c3f | bd3c41bc59bb3c0363b77f8a58495fb36d037902cadf524504ece47d27588a9a |
| preview/app.mjs | 25,884 | 4da9d3e5 | 82abcbaf623c8ffc9fb207f1050701a747032ec1a89bf1c98f8763cce9694db2 |
| preview/fixtures.mjs | 3,820 | c1ec328f | 0c1c7901dec126e906352d9759e31627e2b8d173995343387d382f0f3c980628 |
| preview/style.css | 15,166 | 83c2c556 | c83a028b4acd992be316f918770a77cb723685b57f1d74e8d576d5c4324f12c7 |
| preview/catalog-ui.mjs | 16,297 | 9c91b7cc | 89acc7e5f01c7ab4348b69597dd7d0e581136d5de9287c07d6a1eb29cd0630c7 |
| preview/catalog-protocol.mjs | 5,299 | c3532bd3 | 0d8b4c96553b3a4ba2116f13f7ee2959ec9c185e62780f29d5c749d45cd4c3d1 |
| preview/catalog-names.mjs | 1,083 | 6b097a1b | bb474efa405372e1f64abd46068f398444018c28abda1a06053975f89e0f22e9 |
| preview/recorded-comparison.mjs | 4,986 | 6673580a | 8cf3a8402c6487f6a40c31f94b9bc121e47e611d94f21861d1ed901febec8fc0 |
| preview/comparison-ui.mjs | 7,569 | 3253cdf2 | 8075d2dcc060010fd7b5679298cb6801a5990b17b085b1240a7f5de173381d41 |
| Launch.ps1 | 452 | 66698be1 | f8968ca7d2b29f620b16c523ce14947f4a0c2337fa7a2a0308eb9f1ca5c9bafa |
| launcher.mjs | 8,724 | fb9d296a | a3f8701711e0769c7d0e492328d47e90cfe9650842d1da3257566fabcfd78177 |
| tutorial-fixtures.mjs | 1,160 | 02c5d87b | 0b78078eb79c661b81004485e576a2b7731b5273f1d805f2821dd79c883b8d7f |
| QUICKSTART.md | 9,461 | 3ec6ea7c | 66e03a81cc84d3cecd9c8ed5304c08fda0d20c44cdc8119ce13999594aad77ee |
| SUPPORTED.md | 5,854 | f0afb6fc | a011e1e5b279554c482cde240f39e14ec0f62eae405375cca978b7c4630b1229 |
| BUG-REPORT.md | 1,143 | 1e011b12 | 8b2c17fa9b4f6f397ab67cf495281e479aa51ba96b64c16bcc4a926dd3e289c0 |
| LICENSE | 1,076 | eef58bf2 | 07fa9d18f12dc119b85d838c2cd94b40716c6182f4a98c20597cee9dc15e9f3a |
| THIRD-PARTY-NOTICES.txt | 12,189 | 9ee89b47 | 684f1ee151c75906f737676134aa13babfdaf0e17fb609ff487a29885adccc0f |
| package-manifest.json | 6,122 | eea6b53f | 9421e79507032fffb1b397935c4e36b175030f70bd6bc9087eb86da211115b5b |

Manifest fields compared with the actual build:

| Field | Manifest | Actual | Match |
|---|---|---|---|
| `sourceCommit` | `ae01f16f9ca8…8267` | worktree HEAD | ✓ |
| `build.flags` | `-trimpath -buildvcs=false -tags guionly -ldflags -X main.appVersion=0.9.2-dev-comparison.ae01f16f9ca8` | `go version -m`: `-tags=guionly`, `-trimpath=true`, CGO_ENABLED=0, windows/amd64 | ✓ (but the `-X` flag has no effect; see R-M3-2) |
| `build.goVersion` | go1.27.0 windows/amd64 | `go version -m`: go1.27.0 | ✓ (toolchain changed; see R-M3-3) |
| `build.GOPROXY` | `off` | `artifact.json` env: GOPROXY=off, GOSUMDB=off, GOFLAGS=-mod=readonly, GOTOOLCHAIN=local | ✓ |
| `binary` | "launcher-only (-tags guionly) … no HTTP server, UI or backend routes" | §4 | ✓ |
| `scriptIdentities[*].revision` | `ae01f16…` for all 9 | blobs at HEAD; the tree was clean | ✓ |
| `acceptedRuntimeImplementation` | absent | — | ✓ (intended) |

## 4. Binary contents (reviewer, executed)

Method: `go tool nm` on the packaged exe, compared with a full-build control made
from the same worktree. Reachability was traced with `go build -tags guionly
-ldflags=-dumpdep` (`R/bin/gui.dumpdep`). A byte scan covered ASCII and UTF-16LE
(`R/strings-scan.mjs`, `R/strings-scan.json`).

`main.*` symbols fall from 1,188 (full build) to 68 (GUI build).

| Symbol | GUI | Full |
|---|:-:|:-:|
| `main.main`, `main.runGUIInventory`, `main.runGUICatalog` | ✓ | ✓ |
| `main.api`, `main.uiFS`, `main.runJob` | — | ✓ |
| `net/http.(*Server).Serve`, `net/http.(*conn).serve` | — | ✓ |
| `net.Listen`, `net.(*TCPListener).Accept` | — | ✓ |
| `net/http.(*Transport).RoundTrip` | — | ✓ |
| `os/exec.Command`, `os/exec.(*Cmd).Start` | — | ✓ |
| `main.embeddedObeliskSource`, `main.escrowManifestJSON` | — | ✓ |
| `main.appVersion` | — | ✓ |

The 68 remaining `main.*` symbols are the inventory producer and scope code, the
GUI catalog reader and validator, and `(*Store).Search` with its helpers. Search is
reached only from `runGUICatalog`. The rest are package-level initializers:
tape-parser regexps, `barcodeSeq`, event vocabularies, and `hashing.go`'s `init`,
which only stores an atomic bool.

**What is still linked, and why.** `net`, `net/http`, `crypto/x509`, `archive/zip`
and `image/png` are present. `-dumpdep` shows that `net/http` survives only through
its own package initializer, `net/http.init`, which runs because untagged files
such as `escrow.go` import `net/http`. `net.(*Dialer).DialContext` is reachable
only as the method value `DialContext-fm`, stored during that init. No code path
from `main.main` dials, resolves, listens or spawns a process: `RoundTrip`,
`Client.Do`, `Listen` and `os/exec` are all absent. `os/signal` is reached from
`runGUIInventory` (`signal.NotifyContext`).

**Strings.** The scan found:

- no `C:\Users`, the username as a local path, `source\repos`, `AppData`, `ObeliskDev`
  or `go\pkg\mod`;
- no token or credential patterns (`ghp_`, `github_pat`, `-----BEGIN`, bearer,
  API keys);
- no UI or route markers (`/api/`, `X-Requested-By`, "Paranoid mode", "instrument
  of negentropy");
- no `-listen`, `-init-config`, `.obelisk`, `.mnemo`, `escrow`, `obelisk-src` or
  `releases/download`;
- no commit SHAs and no version strings.

The 21 `nathansottung` hits are the public module path
`github.com/nathansottung/obelisk` in build info and `-trimpath` file names, as
expected. "simulated PCT/CAST failure" and "private key" come from Go's standard
FIPS crypto self-tests, not project code. `127.0.0.1`/`localhost` come from the
`net` package's DNS and hosts defaults. None is a dev-only project string.

**Why `escrow.go` is in a GUI-only build, and whether it should be.** Build
constraints apply per file. `escrow.go` and the other backend files (`mirror.go`,
`writer.go`, `finalize.go`, …) have no constraint, so they are still compiled as
part of `package main`. The linker then removes everything unreachable from
`main.main` and package init. For `escrow.go`, that removes every function and
both `//go:embed` variables. The escrow tarball placeholder and manifest bytes are
not in the exe: `escrow`/`obelisk-src` match 0 times, against 120 in the full
build. What remains is the package init of its imports (`net/http`,
`archive/zip`), which is inert as shown above.

Excluding `escrow.go` by tag would mean tagging it and every file that references
it, which is broad churn in unreviewed backend files for no reachable-code gain.
**It does not need to be excluded.** It should be pinned by a regression assertion
(R-M3-5). Note that `build.mjs` still copies `ui/` into the build source. The file
that embeds it (`main.go`) is excluded, so this is harmless and the copy is only
recorded in `build-source.json`.

## 5. Behavior (reviewer, executed)

| Run | Location(s) | Result |
|---|---|---|
| `node --test scripts/windows-alpha/package.test.mjs`, `OBELISK_ALPHA_BUILD=A1` (the claimed ZIP) | `R/pkgtest-author-zip/extracted-one`, `…/relocated café O'Brien & +%#` | **11 passed, 0 failed, 0 skipped**, exit 0 |
| Same suite, `OBELISK_ALPHA_BUILD=R/repro-build` | `R/pkgtest-repro-zip/extracted-one`, `…/relocated café O'Brien & +%#` | **11 passed, 0 failed, 0 skipped**, exit 0 |
| `go test -run TestGUIOnly -v .` (worktree) | temp | **2 passed** (3 subtests), 0 failed |
| `go test .`, full default suite at `ae01f16` | worktree | **315 pass, 7 fail, 8 skip** top-level; subtests 406 / 5 / 0 |
| Same at parent `4878a2d` (control) | worktree-parent | **313 pass, 7 fail, 8 skip**; subtests 403 / 5 / 0 |
| `go vet .` (default tags) | worktree | clean |
| `go vet -tags guionly .` | worktree | **fails**: `apiguard_test.go:22: undefined: apiGuard` (R-M3-4) |
| `go vet -tags guionly .` on the test-free build source | `R/repro-build/source` | clean |

The package suite runs its own two extractions per invocation, so four extractions
were exercised in total.

The 7 Go failures are identical at HEAD and parent: the OBX-006 tar-Unicode family
(`TestBuildChunk_Unicode*`, `…WrongFileSelection_LookalikeNeighbour`,
`TestBuildFilelist_IsNulDelimited`, `TestBuildRestore_HostileFilenamesRoundTrip`,
`TestBuildRestore_UnicodeRoundTrip`). They ran under Git Bash, where PATH resolves
`/usr/bin/tar`. The 8 skips are identical and env-gated or privilege-gated. M3 adds
exactly its 2 tests and introduces no regression.

**Refusal matrix (reviewer, `R/refusal-matrix.mjs`, `R/refusal/refusal-matrix.json`).**
Target: the extracted exe from the claimed ZIP. The profile variables (USERPROFILE,
HOME, APPDATA, LOCALAPPDATA) pointed at a fake profile containing **pre-existing
`.obelisk\config.json` and `.mnemo\config.json`**. That is the condition under
which the full exe starts its server (Pass 3 §3). 29 invocations were run:

- empty and `""`;
- `-listen 127.0.0.1:<free>`, `-init-config`, and `-data <new> -init-config -listen …`;
- `-data <existing .obelisk>`;
- `--help`, `-h`, `/?`, `help`, `version`, `--version`, `-version`, `serve`;
- near-misses: `--gui-disposable-inventoryx`, `=x`, upper case, single dash, a
  leading space, a trailing NBSP, `gui-catalog-readonly`, `--gui-catalog-readonly-x`;
- other names: `--gui-preview`, `--gui-inventory`, `--gui-catalog`, `--restore`,
  `--backup`, `-mirror`, `café`.

Every invocation exited **2** within 154 ms with the refusal text and 0 bytes of
stdout. No invocation accepted a connection on the probed port. The file tree was
unchanged and the `-data` target was not created. Both real modes with no arguments
exit **1** with their own usage text and write nothing.

**Walkthrough (reviewer, commands; `R/walk`).** All steps ran through `Launch.ps1`
from the relocated extract of the reproduced ZIP, with a bounded PATH:

- `generate-pair` exit 0: 11 source files per side by independent walk.
- Inventories: ALPHA OFF, BETA OFF and BETA ON (`--ignore-ds-store`) exit 0,
  recording 11 / 11 / 9 files. Re-running ALPHA `off.json` refused with exit 1.
  BETA source hashes were unchanged.
- `view ALPHA-off BETA-on`: URL served 200. Legacy `/api/keys` returned 404. The
  server stayed live after `st` and before the LF of `op\r\n`, then exited 0.
  Both readers exited 0, "Packaged child waited" code 0, and the URL then refused
  connections.

**Browser (reviewer, automated; not by hand).** `browser-rehearsal.mjs` ran with
headless Chrome 153.0.8010.53 against the claimed-ZIP extracts: **9 sessions, 9
normal stops**, exit 0. Check counts were off 8, on 8, foreign 8, refused 2,
static 3, pair 18, pair-reversed 18, pair-scope 19 and pair-reopen 18. These are
overlapping checks, not 102 unique tests, and they are identical to the accepted
comparison package's review. The harness asserts OFF/OFF agreement 9 and
ALPHA-OFF/BETA-ON agreement 7.

The reviewer visually inspected `R/browser/pair-scope/comparison-summary.png`. It
shows 12 keys in the union; reference 11, counterpart 9; agreement 7, difference 1,
inconclusive 0, reference-only 3, counterpart-only 1. The three `.DS_Store` rows
show as reference-only under the counterpart's scope.

**SKIPPED:** the requested OFF/OFF → OFF/ON walkthrough *by hand in a browser*.
The reviewer has no interactive browser. The automated rehearsal and command
walkthrough above are substitutes, not a human pass.

## 6. Mark-of-the-Web (reviewer, executed; `R/motw`)

Setup:

1. Copied the claimed ZIP (hash unchanged, `cbe16a80…`) and added a
   `Zone.Identifier` stream: `ZoneId=3`, `HostUrl=https://example.invalid/…`.
2. Extracted it with `Shell.Application.NameSpace(zip).Items()` →
   `CopyHere`, the Explorer compressed-folder handler.
3. **All 22 extracted files carry ZoneId=3**, including `Launch.ps1`,
   `launcher.mjs` and `bin/obelisk.exe`.

Policy context. The reviewer's shell had a harness-set process variable,
`PSExecutionPolicyPreference=Bypass`. The probe removed it, so fresh
`powershell.exe` 5.1.19041.6456 processes saw only the persisted scopes:
MachinePolicy, UserPolicy, CurrentUser and Process Undefined; **LocalMachine
Unrestricted**. That is this host's setting, not the Windows 10 client default
(Restricted). No persisted policy was changed.

The rows marked *process-scope* pass `-ExecutionPolicy` to that one child process
only. They show what a tester with a different policy would see. They are not
this host's default.

| Package | Policy | stdin | Result |
|---|---|---|---|
| MOTW | **persisted (Unrestricted)** | EOF | exit 1, `AuthorizationManager check failed` (prompt could not be answered) |
| MOTW | **persisted (Unrestricted)** | `D` | exit 1, "cannot be loaded because you opted not to run this software now" |
| MOTW | **persisted (Unrestricted)** | `R` | exit 0; `check` ran, `filesVerified: 21` |
| MOTW | RemoteSigned (process-scope) | EOF / `D` | exit 1, "is not digitally signed" |
| MOTW | AllSigned (process-scope) | EOF / `D` | exit 1, "is not digitally signed" |
| MOTW | Restricted (process-scope) | EOF / `D` | exit 1, "running scripts is disabled" |
| no MOTW (control) | persisted / RemoteSigned | EOF | exit 0, `filesVerified: 21` |
| no MOTW (control) | AllSigned / Restricted | EOF | exit 1 |

Under this host's policy, PowerShell shows the "Run only scripts that you trust"
security warning. The run fails closed unless the user chooses R (Run once). After
R, nothing further prompts. Node runs the MOTW-tagged `launcher.mjs`, and that
launcher starts the MOTW-tagged exe through CreateProcess. SmartScreen does not
apply to that path.

Under RemoteSigned, a downloaded extract cannot run at all. Under Restricted, even
a non-downloaded extract cannot run. In every case QUICKSTART tells the tester to
stop at a script-policy block and not to try alternate forms. A downloading tester
therefore reaches a dead end (R-M3-1).

The prompt was not tested in an interactive console. The R answer came through
redirected stdin.

## 7. Documentation (reviewer, read)

| Claim | Verdict |
|---|---|
| QUICKSTART: "launcher-only: it contains only the inventory and read-only viewer modes and refuses every other command" | Accurate (§4, §5). |
| QUICKSTART: "It has no HTTP server, web UI or backup/archive routes" | Accurate for the **exe**. Ambiguous for a tester, because `view` starts the package's Node loopback HTTP server and web UI. See R-M3-6. |
| QUICKSTART: "separate from the earlier accepted inventory-only ZIP and awaits its own package review" | **Stale.** It does not mention the accepted comparison ZIP `33d1d9e5…`, which this package supersedes for the same content. R-M3-6. |
| SUPPORTED: "every other argument is refused with exit status 2" | Accurate for the first argument. Arguments after a valid mode go to that mode. |
| SUPPORTED: "The legacy HTTP server, embedded web UI and backend routes are not compiled in" | Accurate: `main.go` is excluded. Backend *logic* files are compiled but not linked (§4). "Not linked" would be the more exact word for them. |
| SUPPORTED: "Licensing notices cover linked dependencies" | Accurate as a superset. `go-qrcode` has 0 linked symbols and `barcode` has only init symbols, but both are still listed. Conservative; acceptable. |
| SUPPORTED: "recorded separately in this candidate's report" | **Dangling reference.** No M3 implementation report exists. R-M3-6/R-M3-7. |
| launcher help: "contains only the inventory and read-only viewer modes" | Accurate. |
| TESTING | No such document exists. R-M3-7. |

No other overstated word was found. "Not a sandbox", "unsigned" and "hashes are not
signatures" remain correct and present.

## 8. M3 decisions to review (reviewer assessment)

The author's list is not recorded in the repository. The five items below come
from the review prompt.

1. **Duplicated helpers.** Acceptable. `TestGUIOnlyHelpers_MatchMainGo` compares the
   comment-stripped printed declarations, plus the `appVersion` literal, of every
   `main_gui.go` function against `main.go`, and it passed. A new helper that other
   files need breaks the guionly build, and the default `go test` catches that
   because `TestGUIOnlyBinary` builds it.
   A cleaner later refactor would move the 10 helpers into one untagged file and
   delete them from `main.go`. M3 correctly avoided touching `main.go`'s body, so
   this is not required now.
2. **Untracked files at build.** Sound. Every packaged and source byte comes from
   `git show <HEAD>:<path>`, and the tracked-clean check (`--untracked-files=no`)
   covers the builder scripts that actually execute (`build.mjs`, `zip.mjs`,
   `package-files.mjs`). Untracked files cannot reach the package.
   What remains outside the commit is the Go toolchain, the module cache and the
   notice texts read from them (R-M3-3, R-M3-8).
3. **Vet with guionly.** Needs a follow-up. `go vet -tags guionly .` cannot
   type-check, because the untagged tests reference `main.go` symbols. As a result
   the guionly production file set is never vetted as built. The reviewer's vet of
   the test-free source copy is clean. R-M3-4.
4. **Notices.** Acceptable. The header was reworded to "modules recorded in this
   launcher-only Obelisk binary", which matches `go version -m`, and all four
   modules plus the Go runtime licence are retained. Over-inclusion is the safe
   direction.
5. **Evidence folders.** A1, A2 and AT exist and are consistent with the claim.
   The two builds are byte-identical and `commands.json` shows every step. However,
   no in-repo record points to them or states their results, unlike the earlier
   package cycles, which had an IMPLEMENTATION record before review. R-M3-7.

## Findings

| ID | Severity | Finding | Suggested action |
|---|---|---|---|
| **R-M3-1** | Medium (distribution; pre-existing; fails closed) | A downloaded ZIP extracted by Explorer propagates ZoneId=3 to every file. `Launch.ps1` is then refused under RemoteSigned/AllSigned/Restricted and prompts under Unrestricted. QUICKSTART tells testers to stop at any policy block, so a downloading tester cannot run the package as documented. Not a safety defect. | Owner decision before any tester: sign `Launch.ps1`; or document one approved step (for example `Unblock-File` on the extracted folder) and remove the conflict with "no alternate forms"; or deliver out of band without MOTW. Re-run §6. |
| **R-M3-2** | Low | `-X main.appVersion=0.9.2-dev-comparison.<sha12>` is a no-op. `appVersion` is unreferenced in the guionly build and the linker drops it, so the exe carries no version or commit label. The manifest's `build.flags` implies otherwise. Identity rests only on the manifest hash. | Reference `appVersion` (for example in the refusal message, or a `--gui-version` mode) and add an assertion. Or drop the flag and say so in the manifest. |
| **R-M3-3** | Low | The toolchain changed from Go 1.26.8 (accepted `33d1d9e5…`) to Go 1.27.0 without being pinned or called out. DefaultGODEBUG differs: `asynctimerchan`, `gotypesalias`, `tls3des` and `x509keypairleaf` are removed; `tracebacklabels` and `x509sslcertoverrideplatform` are added. `winsymlink=0` and `winreadlinkvolume=0` are unchanged. The package tests pass on the new binary. | Have `build.mjs` assert an expected Go version, or record the toolchain change as a deliberate reviewed decision. |
| **R-M3-4** | Low | The guionly production build is never vetted, because `go vet -tags guionly .` fails in test files. | Run `go vet -tags guionly` in `build.mjs`'s test-free `source` directory before building, or tag the tests. |
| **R-M3-5** | Low (test strength) | The Go symbol test checks only 5 absent symbols. It does not assert `net.Listen`, `os/exec.(*Cmd).Start`, `net/http.(*Transport).RoundTrip` or `main.embeddedObeliskSource`, all of which are absent now. The package test's port probe fires immediately after spawn, so it races the child; the real guard is exit 2 before the 30 s timeout. | Extend the absent list. In the package test, probe after the child exits, or poll during a short window. |
| **R-M3-6** | Low (docs) | QUICKSTART's provenance sentence is stale (it mentions only the inventory-only ZIP). "It has no HTTP server, web UI" can be read as package-level. SUPPORTED cites "this candidate's report", which does not exist. | Name `33d1d9e5…` as the superseded accepted package. Say "the executable has no …; `view` runs the Node loopback viewer". Point to a real record. |
| **R-M3-7** | Info | No M3 implementation record. The prompt's third doc (TESTING) does not exist. The status records (`OB_STATUS`, `NEXT_ACTIONS`, `CODEX_HANDOFF`, `REVIEW_COVERAGE`) are not updated. The author's decisions and evidence are not recorded in-repo. | Add an M3 IMPLEMENTATION record and update the status records at the owner checkpoint. |
| **R-M3-8** | Info (pre-existing) | With GOSUMDB=off and an existing module cache, extracted module directories are trusted without `go mod verify`. | Add `go mod verify` to `build.mjs`. |

No Critical or High findings.

## Executed vs. only read

**Executed by the reviewer:**

- `git diff`/`show`/`status`/`worktree`;
- `build.mjs` in a separate worktree, plus a full-build control;
- `go version -m`, `go tool nm`, `-ldflags=-dumpdep`;
- byte scan of the exe;
- package suite ×2 (four extractions);
- `TestGUIOnly*`, the full Go suite at HEAD and at the parent;
- `go vet` in three configurations;
- a 29-case refusal matrix plus 2 mode-usage cases;
- a command walkthrough;
- the automated Chrome rehearsal (9 sessions) and one screenshot inspection;
- the MOTW extraction and a 13-case launch matrix;
- frozen-ZIP hashes at entry and closeout.

**Read only:**

- `main_gui.go`, `gui_only_build_test.go`, `build.mjs`, `package.test.mjs`,
  `launcher.mjs`, QUICKSTART, SUPPORTED, BUG-REPORT, `package-files.mjs`,
  `zip.mjs`, `extract.ps1`, `Launch.ps1`, `escrow.go` (header and embeds);
- author `commands.json` and `artifact.json`.

**Not executed:**

- a hand browser walkthrough;
- an interactive-console MOTW prompt;
- a clean VM or second machine;
- a real unsupported Node install;
- Ctrl+C;
- the author's AT results, which were not examined.

## Handoff

1. Verdict **ACCEPT WITH FINDINGS**: the launcher-only claim for `ae01f16` holds; owner acceptance is a separate step.
2. ZIP `cbe16a80…6dc9` reproduced byte-identically by the reviewer in a separate worktree (same host, Go 1.27.0, same module cache).
3. Package suite 11/0 on the claimed ZIP and 11/0 on the reproduction (reviewer); four extractions.
4. Exe: no server, routes, UI, listener, HTTP client, `os/exec` or escrow bytes; `net/http` survives only as inert package init.
5. 29/29 non-GUI invocations exit 2, bind nothing and write nothing, even with an existing `.obelisk`/`.mnemo` config.
6. Full Go suite: identical 7 OBX-006 failures and 8 skips at HEAD and parent; no M3 regression.
7. MOTW: a downloaded, Explorer-extracted ZIP cannot run `Launch.ps1` as documented (R-M3-1); this must be resolved before any tester gets a download.
8. Low follow-ups: no-op version stamp (R-M3-2), unpinned toolchain change (R-M3-3), guionly vet gap (R-M3-4), test strength (R-M3-5), doc wording (R-M3-6).
9. Frozen `33d1d9e5…` and `f25125c4…` unchanged; reviewer worktrees removed; this report is the only checkout change, uncommitted.
10. Next: owner decides R-M3-1 and accepts or rejects; if code changes follow, rebuild from the new HEAD and repeat §2–§6.
