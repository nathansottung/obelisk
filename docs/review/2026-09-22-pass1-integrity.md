# Obelisk whole-repo review, Pass 1 of 4: brief accuracy (A) and data integrity (F)

- **Date:** 2026-09-22
- **Reviewer:** Claude (Opus 5.5), AI source review with local execution. This is not a human audit and not a security certification.
- **Mode:** read-only. I edited no code and made no commits, merges, tags, pushes, `gh` calls, helper installs, security-setting changes, or media access. The only file I wrote in the repository is this report.
- **Input:** `docs/review/OBELISK_CLAUDE_WHOLE_REPO_REVIEW_BRIEF_2026-09-22.md` (untracked). The pass prompt named `docs/review/2026-09-22-brief.md`, which does not exist. I treat the brief as a set of claims, not as fact.
- **Method:** I ran git, build, vet, and tests myself. Six parallel AI sub-reviews read the source, one per area. I re-read the code behind every Critical finding and most High findings myself; section 4 marks which ones.

---

## 1. Verified repo state (raw output)

```text
$ git status
On branch feat/windows-comparison-alpha-package
Untracked files:
	Untitled.pdf
	docs/Obelisk.fig
	docs/review/
nothing added to commit but untracked files present

$ git rev-parse HEAD
4878a2d14c74e4f3ab2e30a5de55b6df5c63ef16

$ git rev-parse --abbrev-ref --symbolic-full-name @{u}
fatal: no upstream configured for branch 'feat/windows-comparison-alpha-package'

$ git show-ref | grep comparison-alpha
4878a2d14c74e4f3ab2e30a5de55b6df5c63ef16 refs/heads/feat/windows-comparison-alpha-package
4878a2d14c74e4f3ab2e30a5de55b6df5c63ef16 refs/remotes/origin/feat/windows-comparison-alpha-package

$ git ls-remote origin feat/windows-comparison-alpha-package
4878a2d14c74e4f3ab2e30a5de55b6df5c63ef16	refs/heads/feat/windows-comparison-alpha-package

$ git merge-base --is-ancestor be6f60f HEAD && echo "be6f60f IS ancestor"
be6f60f IS ancestor          (be6f60f178c793835cdbad82c9f774f61fd4071d)

main..HEAD: 30
HEAD..main: 0
```

- ✓ HEAD, the local remote-tracking ref, and the live remote all equal `4878a2d1…`.
- ✓ `be6f60f1…` is an ancestor of HEAD.
- The branch has no upstream configured (no `branch.<name>.remote`). The tracking ref exists, so this does not change any claim.
- `main` is `d97809b`, which is tag `v0.9.1`. None of the 30 branch commits is on `main`, including every OB/OBX safety fix.

**Instruction files:** there is no `AGENTS.md` or `CLAUDE.md` in the repo. I read `README.md`, `docs/development/OB_STATUS.md`, `NEXT_ACTIONS.md`, `NEW_DESKTOP_BASELINE-2026-09-19.md`, and the comparison-package acceptance record.

**Build and vet** (`CGO_ENABLED=0`, `go version go1.27.0 windows/amd64`):

```text
go build ./...   exit=0
go vet ./...     exit=0
```

**Go tests:** `CGO_ENABLED=0 go test -json -count=1 ./...`, one uncached run, package `ok` in 143.2 s.

| Result | Top-level tests | Subtests |
|---|---|---|
| pass | 284 | 394 |
| fail | 0 | 0 |
| skip | **44** | 0 |

The 44 skips break down as follows. A skip is not a pass.

- **36: required tool `par2` not found.** gpg is also missing; the helper reports the first missing tool. The skipped tests include:
  - every end-to-end build, write, restore, span, adopt, privacy, and version-restore test;
  - `TestIntegration_SourceSafetyRefusals`;
  - 7 of 8 OBX-006 containment tests;
  - all 5 Unicode tar tests;
  - both OB-008 hostile-filename tests;
  - `TestBuildChunk_TerminalStageWriteIsDurabilityGate` and `TestWriteChunk_FailedFinalFlushRecordsNoCopy`.
- **4: GUI fixture generators** that need explicit output paths.
- **4 others:** POSIX permission (`cardcheck_test.go:147`); `OBELISK_SCALE` not set; `OBELISK_PERF` not set; `smartctl` not installed.

**What this means:** on this machine, the par2, gpg, and tar archive pipeline has **no executed test evidence at all**. That covers doctrines 1, 2, 3 and 8, and the only end-to-end source-safety test.

**Node tests** (Node v24.19.0), run separately from the Go tests. I did not add the two sets together.

| File | Result |
|---|---|
| `scripts/gui-preview/preview.test.mjs` (`--test-isolation=none`) | 7 pass, 0 fail, 0 skip |
| `scripts/gui-preview/stop-command.test.mjs` | 5 pass, 0 fail, 0 skip |
| `catalog`, `catalog-correction`, `inventory-correction`, `inventory-scope-keys`, `multi-snapshot`, `recorded-comparison` (`.test.mjs`) | **Not run.** Each throws at load because it needs fixture and reader paths in environment variables (for example `recorded-comparison.test.mjs:9`). Node reports this as 1 failing file-level test. It is a harness prerequisite, not a product defect. |
| `scripts/windows-alpha/package.test.mjs` | **Not run.** It needs `OBELISK_ALPHA_BUILD` and `OBELISK_ALPHA_TEST` pointing at a built package. |
| `scripts/windows-alpha/boundary.test.mjs` | Not run cleanly. It has the same environment-variable prerequisite. |

The sub-reviews also ran targeted Go selections. Those overlap with the full run above, so I do not add them to it. All passed, and their only skips were tool-gated.

---

## 2. Doctrine table

Legend:
- **✓** the code enforces it, and a test that actually ran on this machine proves it.
- **Partial** the code enforces part of it, or the proving test did not run.
- **✗** no enforcement found.

| # | Doctrine | Verdict | Enforcing code | Test | Gap |
|---|---|---|---|---|---|
| 1 | Restore path is par2, then gpg, then tar, stock tools only | Partial | `RESTORE.txt` text: `pipeline.go:1400-1461` (single medium), `:1487-1524` (spanned). In-app restore uses the same order: `writer.go:675-743`. | `TestPayloadNamingEndToEnd` and `TestIntegration_PlaintextPackage` exist but **skipped**. `TestRenameCompat_RestoreTxtNotRequired` passed. | No test runs the `RESTORE.txt` commands by hand without the app. `RESTORE.txt` write errors are dropped (`pipeline.go:1406`, `:1460`). The spanned instructions never say to collect the par2 set (`:1505-1514`). |
| 2 | par2 computed over ciphertext | Partial (code order is correct; the test skipped) | Order is tar `pipeline.go:1088-1091`, then gpg `:1131-1133`, then round-trip `:1154`, then `par2 create` over `payloadPath` (`.tar.gpg` when encrypted) `:1189-1190`. | `TestIntegration_FullChainCorruptRepairRestore`: skipped | Needs a run on a host that has gpg and par2. |
| 3 | Compression always none | Partial | `--compress-algo none` at `pipeline.go:1133` and `:1214`. tar runs as `--format=posix -cf/-rf`, never with `-z`. No config key controls compression. | **none**. No test asserts the gpg arguments or inspects packets. | A `tools` override can point at any binary (`pipeline.go:163`). The escrow bundle is `.tar.gz` (`escrow.go:165`, `:189`), but it is not a package payload. |
| 4 | Secrets only in keystore files, at least two on different devices | Partial; ✗ for "different devices" | Count only: `keystore_validation.go:200-205`, `MinKeystores` `pipeline.go:27`. Catalog and manifest hold the key ref and SHA-256 fingerprint only (`pipeline.go:385-399`, `:1368`). | `TestKeystoreValidation_*` passed (17). `TestIntegration_KeystoreEnforcement` skipped. | Nothing checks for duplicate paths, case aliases, or device identity. `["a.json","a.json"]` passes. Passphrases leave the keystore on purpose: the `POST /api/keys` response, the QR endpoint, the recovery kit, and an include-keys app backup. See H-9 and M-15. |
| 5 | Tool never deletes or modifies source data | ✗ (edge paths) | Design intent holds: no delete-from-source path, mirror never prunes, quarantine only moves files. | `mirror_test.go:111` covers only destination-inside-source. `TestIntegration_SourceSafetyRefusals` skipped. | Source files can be **replaced** through plan execution (C-1), mirror to a parent folder (H-2), and a drive-root source (H-1). Quarantine through a junction can move a source file (M-13). |
| 6 | Every write destination validated against source roots (PR-04) | **Partial**; PR-04 is still missing | A single lexical guard, `Store.AssertOutsideSources` `store.go:1891-1914`, called at preflight. The GUI inventory producer has the strong model: identity checks in both directions and link refusal (`gui_inventory.go:187-207`). | `mirror_test.go:111`; the `TestIntegration_SourceSafetyRefusals` test skipped | Details follow this table. |
| 7 | SHA-256 canonical on media; BLAKE3 internal only | ✓ | `ChunkFileRef` has no BLAKE3 field (`store.go:193-199`). Manifest, BagIt, and seal writers build from it (`pipeline.go:1342-1388`, `bagit.go:121-199`, `finalize.go:280-286`). BLAKE3 is used only for in-app matching (`cardcheck.go:244`, `dock.go:372`). | `TestBlake3NeverOnMedia` (`hashing_test.go:80`) passed | The test covers the manifest only, not BagIt or seal files. |
| 8 | Manifests and `RESTORE.txt` on every medium; restore never needs the app | Partial | Disk and LTFS tape copy whatever is in staging (`writer.go:383-396`) without requiring or re-reading it. Span skips a missing sidecar with `continue` (`span.go:301-305`). Optical burns the whole staging folder (`burner.go:183`). | none check that sidecars exist on the written medium | See H-4 (stale sidecars certified) and M-4 (sidecars not required or re-read). |
| 9 | Catalog: one `catalog.json`, atomic write, schema v8, migration registry | ✓ with residuals | `const currentSchemaVersion = 8` `store.go:850`. Append-only registry of 8 entries `store.go:862-904`, replayed at `:1371-1378`. Newer schema opens read-only `:1237-1244`. Temp file, `Sync`, rename, `syncDir` `:1452-1473`. Fail-closed load `:1199-1228`. | `schema_test.go` (4), `catalog_open_test.go` (fail-closed set), `atomic_replace_test.go` (8), all passed | `syncDir` does nothing on Windows. The pre-migration backup error is dropped (`store.go:1390`, M-7). No process lock (M-8). No test fails the real `writeCatalog` rename. |

**Doctrine 6 detail, why PR-04 counts as missing:**
- **Direction:** the guard refuses only destination-inside-source. It never refuses source-inside-destination.
- **Resolution:** it compares text after `Abs`, `Clean`, and lowercasing. There is no `EvalSymlinks`, junction, 8.3, `\\?\`, or `SameFile` handling.
- **Timing:** it runs at preflight only. Per-file leaf paths are never re-checked.
- **Drive roots:** it fails open for drive-root sources (H-1).
- **Missing guards:** keystore writes are unguarded at write time. So are `escrow_cache_dir`, structure export, and the restored config.
- **Records:** there is no PR-04 commit or branch (`git log --all` grep found nothing; `git branch -a` shows none). `NEW_DESKTOP_BASELINE-2026-09-19.md:9` says "PR-04 candidate not yet transferred". OB-004 is still `CONFIRMED_AT_BASELINE` (`OB_STATUS.md:34`, `:347-384`).

### Doctrine 9 reconciliation: the brief's "native catalog"

- **Verdict: same format, not a successor and not a second model.** The GUI reader calls the same decoder `decodeCatalogJSON` (`store.go:1159`, from `gui_catalog.go:66`) into the same `catalog` struct. It requires schema version 8 exactly and runs no migration (`gui_catalog.go:83-85`).
- **The GUI accepts only a strict subset of v8.** It refuses any populated section outside Collections, Folders, Files, Chunks, Volumes, Locations, and one `GUI_DISPOSABLE_INVENTORY_V1` audit event (`gui_catalog.go:113-119`, `gui_inventory_scope.go:117-143`). Other limits: 4 MiB, row caps, SHA-256 only.
- **The producer writes that subset** to a caller-chosen new path, never to `catalog.json` (`gui_inventory.go:210-343`).
- **In practice the two sides cannot share real files:**
  - A catalog saved by the main app is refused by the GUI reader, because `openStore` always seeds Profiles and Templates (`store.go:1301-1310`). I found this by reading code; no test covers it.
  - A GUI catalog placed as `catalog.json` would open in the main app. The app would then add Profiles and Templates and save, after which the GUI reader refuses it.
- **Duplicated logic:**
  - Comparison classification exists only in JavaScript (`recorded-comparison.mjs:20-53`). Go has no equivalent.
  - Name and scope validation exist in both Go and JavaScript.

---

## 3. Brief accuracy table (section A)

Verdicts: **Accurate**, **Accurate but incomplete**, **Stale**, **Misstated**, **Not verifiable**. PF means external evidence at `%LOCALAPPDATA%\ObeliskDev\windows-comparison-release-preflight-20260921-224256\`, which is outside the repo; a sub-review read it. ACC means `docs/development/reviews/WINDOWS-COMPARISON-ALPHA-PACKAGE-ACCEPTANCE-2026-09-21.md`.

| § | Claim | Verdict | Anchor | Note |
|---|---|---|---|---|
| — | Brief path `docs/review/2026-09-22-brief.md` | Misstated | the actual file is `docs/review/OBELISK_CLAUDE_WHOLE_REPO_REVIEW_BRIEF_2026-09-22.md` | untracked |
| 1 | Product intent and workspaces | Accurate but incomplete | README.md; `ui/index.html`; plans.go; dock.go | 1. The legacy UI in the shipped exe already exposes Back Up, Archive, plans, dock, quarantine and restore. The brief presents these as future workspaces. 2. The backend UI modes are `guided`/`standard`/`complete` (`setup_test.go:219`), not Guided/Studio/Expert. 3. The "unknown is not zero…" wording is not in the repo. |
| 2 | Implementation be6f60f, evidence 4878a2d, local = tracking = live | Accurate | section 1 of this report; ACC:11-14 | No upstream is configured. The tracking ref exists and matches. |
| 3 | ZIP name `…e3d9bef998a2…` | Accurate | ACC:21, 38-41; `scripts/windows-alpha/build.mjs:13`, `:45` | The ZIP was built from the e3d9bef runtime plus packaging inputs that were not yet committed, and was not rebuilt from be6f60f. `build.mjs:34-35` hard-requires HEAD == e3d9bef, so the committed builder **cannot rebuild the ZIP at 4878a2d**. The brief omits this. |
| 3 | SHA-256 `33d1d9e5…` | Accurate | ACC:22; `RELEASE_CHECKLIST.md:132`; `OB_STATUS.md:1484` | |
| 3 | Inventory ZIP `f25125c4…` kept separately | Accurate | ACC:24-26 | 20 members |
| 3 | Package checks, walkthroughs, source locks, stop tests, byte-identical offline build | Accurate but incomplete | IMPL:162-208; REV:89-121, 203-309 | The brief omits the retained harness failures (REV:288-296, IMPL:202-208) and that byte equality holds only in the recorded environment (REV:119-121). |
| 3 | 22 archive members | Accurate | `package-files.mjs` has 18 entries, plus 4 in `build.mjs:50-61` | The preflight pass on all 22 members appears only in PF. |
| 3 | Smoke run; 3 draft assets uploaded, downloaded, hash-matched | Not verifiable in the repo; accurate per PF | PF `release-preflight.md` | The repo's living records still say "No binary upload/release/tag is authorized" (`RELEASE_CHECKLIST.md:112`, `:136`; `OB_STATUS.md:1513`). **The repo is stale relative to the draft release.** |
| 4.1 | Config read and init safety | Accurate | 3ea444a, da22f1d; `config.go:47-132`, `:303-321` | Tests `TestConfigBoundary_*`, `TestConfigInit_*`, and `TestConfigInitCLI_Lifecycle` passed. Docker was checked in docs only. |
| 4.2 | Job-state safety; `./jobs.json`/`Jobs.json` bypass fixed | Accurate | 58711f5; `appbackup.go:276-322`; `job_load.go:33-140` | `TestJobRestoreMembers_*` and `TestJobLoad_*` passed. There is still no transactional restore (see H-8, M-2, M-3). |
| 4.3 | GUI preview and Figma alignment | Accurate but incomplete | 0a195a8, 433ceda | The brief omits the skip-link defect that the review found and fixed. |
| 4.4 | Read-only native catalog; R1-R3 fixed | Accurate | d254d7b, 5bc3a58; `gui_catalog.go` | "Native catalog" means the same v8 format, restricted to a subset (section 2). |
| 4.5 | Disposable inventory; `.DS_Store` default OFF; UNKNOWN scope | Accurate | `gui_inventory.go:444-450` (default false), `:272`; `gui_inventory_scope.go:117-119` | |
| 4.6 | Windows alpha prerequisites: Win x64, Node 24, PS 5.1, browser | Accurate but incomplete | `launcher.mjs:94` enforces win32, x64 and Node 24 | PowerShell 5.1 is declared but **not enforced** (`Launch.ps1`). The unsupported-Node refusal was tested with a simulated version only (REV:222-224). |
| 4.7 | Multi-snapshot; same-basename fix | Accurate | 265f93f, 4abbfa5 | |
| 4.8 | Recorded comparison, 5 classes, boundaries | Accurate | `recorded-comparison.mjs:4`, `:21-39` | "Agreement" requires SHA-256 on both sides, 64 hex characters, and equal size. Paths match exactly, with no case or Unicode folding. |
| 4.9 | Comparison package | Accurate but incomplete | be6f60f; ACC:62-64 | The brief omits that the ZIP ships the **full** `obelisk.exe`, including every backend HTTP route and the legacy UI. It is not sandboxed (`launcher.mjs:25`). |
| 5 | Earlier safety slices | Accurate but incomplete | 20c425d, 726eb73, f98310c, d147a82, e62ee09, 7c9b6ea | **None of these commits is on `main`.** The brief hints at this but never says it outright. |
| 6.1-6.3 | Production-scale, identity, and reconciliation work deferred | Accurate | ACC:58-66 | |
| 6.4 | Back Up and Recovery not qualified | Accurate but incomplete | `OB_STATUS.md:35-43` | The brief omits the open register items: OB-004 (P0), OB-005, OB-007 through OB-013. It also omits the new findings in section 4. |
| 6.5 | Tool inventory | Accurate but incomplete; partly not verifiable | `NEW_DESKTOP_BASELINE-2026-09-19.md:60-95` | GNU tar 1.35 is not recorded anywhere in the repo. The brief omits the 36 helper-gated skips. |
| 6.6 | External-tar Unicode still open; containment in place | Accurate | 7c9b6ea; `pipeline.go:856-865`, `:979-982` | Containment covers `BuildChunk` only, not restore or adopt tar. Its tests skipped here, so there is no current-machine evidence either way. |
| 6.7 | Race, atomicity, persistence not qualified | Accurate but incomplete | `OB_STATUS.md:37` (OB-007) | No process lock exists at all (M-8). |
| 6.8 | Docker runtime untested | Accurate | OBX-004 recheck:56 | |
| 6.9 | Linux/macOS cross-build is not runtime evidence | Accurate | | |
| 6.10 | Physical media and ring buffer | Accurate but incomplete | `writer.go:46`; `OB_STATUS.md:699-786` | The brief omits the ring-buffer defects already on record: OB-012 (producer strands on writer error) and OB-013 (the starvation counter stops at 1). |
| 6.11 | PR-04 not recovered | Accurate: **still missing** | `NEW_DESKTOP_BASELINE:9`; `NEXT_ACTIONS.md:302`; no commit or branch | No equivalent logic has landed in the main-app write paths. Only the GUI inventory producer has identity-based boundary checks. |
| 6.12 | Second-machine qualification deferred by owner | Accurate | ACC:68-69 | |
| 6.13 | Historical alert unresolved | Accurate but incomplete; partly not verifiable | WINDOWS-INVENTORY-ALPHA-PACKAGE-IMPLEMENTATION:21-25 | "Full/offline scan" is not recorded in the repo. |
| 7 | Draft prerelease properties | Not verifiable in the repo; accurate per PF | PF:146-166; `.github/workflows/release.yml:6-9` (runs on v-tags only) | |
| 7 | Earlier public release is v0.9.1 | Accurate but incomplete | `git tag`; PF | v0.9.0 is also public. The package version `0.9.0-dev` sorts **below** the public v0.9.1, although its code sits on top of v0.9.1. |

**Stale records the brief inherits:**
- The summary table at `OB_STATUS.md:31-43` still lists OB-001, OB-002, OB-003 and OB-006 at their baseline classifications, although later appended entries record fixes.
- `README.md:72-97` claims "an enforced invariant" and says "every writable destination is validated". C-1, H-1 and H-2 below contradict both.

---

## 4. Data-integrity findings (section F)

Central question: can any supported operation silently destroy, overwrite, omit, misidentify, misattribute, or wrongly certify data or evidence?

**Answer:** for the packaged launcher paths (GUI inventory producer, read-only catalog viewer, multi-snapshot, comparison), I found **no material defect**. For backend paths, **yes**: several confirmed paths can overwrite source originals or record a copy as verified when it is not. Those backend paths are compiled into the shipped `bin/obelisk.exe` and reachable over its HTTP API and legacy UI. The launcher does not invoke them.

**Path tags:**
- **PACKAGED:** the launcher runs it (`--gui-disposable-inventory`, `--gui-catalog-readonly`, preview JS).
- **BACKEND-UNEXPOSED:** it is in the shipped exe and reachable by running `obelisk.exe` directly (HTTP on 127.0.0.1:7821 plus legacy UI), but no launcher action reaches it.
- **FUTURE:** not implemented.

**Verification column:**
- **Me:** I re-read the code myself in this session.
- **Sub:** traced by a sub-review with file:line anchors, not re-read by me.
- **Record:** already on file in `OB_STATUS.md`, and still present.

### Critical

| ID | Path / tag | Trigger | Evidence | Verified | Existing test | Smallest proving test |
|---|---|---|---|---|---|---|
| C-1 | Plan execution: `POST /api/plans/{id}/execute`. BACKEND-UNEXPOSED | The plan `DestinationRoot` is a parent of a registered source root. Example: source `D:\Photos\2019`, destination `D:\Photos`. A planned path, or an override such as `2019/a.jpg` or `../x/a.jpg`, lands on an existing source file. The docked drive's file then **replaces the source original**, which has different content. | Only the root is guarded (`plans.go:686`). The leaf `dest` is built at `:742` and never re-checked. `atomicRename` replaces at `:768`. `SetOverride` stores `dest` without rejecting `..` (`plans.go:355-365`), and `filepath.Join` then escapes the root. | Me | none | 1. Register a source file `R/2019/a.jpg` with bytes X. 2. Plan destination `R`; override hash Y to `2019/a.jpg`. 3. Execute from a temp "drive". 4. Assert the source still holds X. Expected today: X is replaced. Run only on disposable temp folders. |

### High

| ID | Path / tag | Trigger | Evidence | Verified | Existing test | Smallest proving test |
|---|---|---|---|---|---|---|
| H-1 | Source guard, all main-app writes. BACKEND-UNEXPOSED | A source is registered at a drive root (`D:\`) or at `/`. | `normPath("D:\\")` returns `d:/`, so the prefix tested is `d://` and `d:/backup` passes (`store.go:32-41`, `:1908`). `ScanFolder` accepts drive roots. A sub-review ran a scratch copy of the logic: `dest=D:\Backup, root=D:\` gives `refused=false`. | Me (read) + Sub (executed copy) | none | Unit test: with source `D:\`, `AssertOutsideSources("D:\\x")` must return an error. |
| H-2 | Mirror and incremental: `POST /api/mirror`, `.../backup-changes`. BACKEND-UNEXPOSED | The mirror destination is a **parent** of a source folder, and the archive has at least two folders. The computed destination path equals the source path. The source file is replaced by a copy of itself: new file object, ACLs, alternate data streams and hard links lost, temp file created inside the source. The catalog then credits it as a backup copy, which is **false protection**. | The guard is one-directional (`store.go:1908`). Also `mirror.go:136`, `:188-222`, `:256`; `incremental.go:304`, `:350-357`. | Sub (guard direction: Me) | `mirror_test.go:111` covers the other direction only | Sources `R/s1` and `R/x/s2`; call `MirrorToVolume(dest=R)`. It must refuse. Today it succeeds, and `os.SameFile` against a pre-stat of `s1/f` is false. |
| H-3 | Verify: `POST /api/chunks/{id}/verify`. BACKEND-UNEXPOSED | A package has exactly one current copy. Verify runs with any `dest_dir`, for example the staging folder. | `VerifyChunk` hashes whatever payload it finds (`writer.go:463-495`). `UpdateCopyVerifyLevel` credits the sole copy when no path matches (`store.go:3160-3162`). That resets verify-due and satisfies the finalize gate. The same fallback applies in the verify campaign (`writer.go:583`). | Me | none | 1. Write to medium A. 2. Delete A's payload. 3. Call `VerifyChunk(id, c.StagedDir)`. 4. Assert A's copy is not verified. |
| H-4 | Build then write after a failure: `/build`, `/write`. BACKEND-UNEXPOSED | 1. A package reached STAGED, then a write failed its stream hash, leaving it FAILED (`writer.go:355`). 2. A rebuild fails after the encrypt step (round-trip mismatch, par2, or manifest). 3. The status stays FAILED with the **new** `EncHash`, and the old `StagedDir` is still set. 4. `WriteChunk` accepts FAILED, checks the payload against the new hash, and copies the **stale** par2, manifest and `RESTORE.txt` from the old build. The medium is certified although hand restore will fail. In the round-trip branch, the ciphertext is already known not to decrypt. | Rebuild is allowed from FAILED (`pipeline.go:964`). Staging is not cleaned (`pipeline.go:1005`). New `KeyRef`/`EncHash` are set before success (`:1130`, `:1136`). `StagedDir` is set only on success (`:1228`). `WriteChunk` accepts FAILED (`writer.go:303`). Span and burn do not check status at all (`span.go:128-133`, `burner.go:155-167`). | Me | none | 1. Build and write to STAGED. 2. Corrupt the staged payload; write, reaching FAILED. 3. Rebuild with `buildDecryptPassphraseHook` returning a wrong passphrase. 4. Write again. It must refuse. Today it returns `verify_ok:true`. Needs gpg and par2. |
| H-5 | Rewrite to the same medium: `/write`, `/rewrite-copy`. BACKEND-UNEXPOSED | Write to the folder that already holds a verified copy. `os.Create` truncates the good payload. If the write then fails, the old `Copy{VerifyOK:true}` stays and the package still shows VERIFIED over a truncated file. | `writer.go:70`, `:303`, `:347-350`, `:375-376` (OB-012 records the truncation, not the stale record) | Sub (two sub-reviews independently) | none | 1. Build, write, verify to M. 2. Inject a write failure on a second write to M. 3. Assert `VerifiedCopyCount()==0`. |
| H-6 | Span-write: `/span-write`. BACKEND-UNEXPOSED | The staged payload rots during a multi-medium run. Each segment is checked only against its own read-back. The assembled set is never checked against `EncHash`, and a VERIFIED set is recorded. | `span.go:189-214`, `:242-257`; compare `writer.go:378` | Sub | none | 1. Build a spanned package. 2. Flip one staged byte between segments. 3. Assert the write fails. |
| H-7 | Plan collisions: `/plans/{id}/execute`. BACKEND-UNEXPOSED | Two different files route to the same planned path (for example `{filename}` with two `DSC1.jpg`). The second replaces the first, and **both** hashes are marked satisfied and credited. | `plans.go:214`, `:577-583`, `:773`, `:814-836`; de-duplication exists only in the preview (`templates.go:185-206`) | Sub | `conflicts_test.go:111` covers the preview only | Two different `DSC1.jpg` on one drive. Compile and execute. Assert a refusal, or two files on disk. |
| H-8 | App-backup restore with keys: `POST /api/appbackup/restore`. BACKEND-UNEXPOSED | The restore bundle carries `keystores/ks.json`. The current `<data>/keystores/ks.json` is **overwritten without merge or validation**. The pre-restore copy includes only 4 files and **not keystores**, so keys held only in the current keystore are lost. The restored file is written 0644. | `appbackup.go:455-460` (pre-copy list; errors dropped), `:465-491` | Me | none (`TestAppBackup_IncludeKeys` covers export only) | 1. `data/keystores/ks.json` holds K1 and K2. 2. Restore a bundle whose `ks.json` holds K1 only. 3. Assert K2 is still retrievable or present in `pre-restore-*`. Use a temp data dir. |
| H-9 | Keystore device rule: `PUT /api/config`, `POST /api/keys`. BACKEND-UNEXPOSED | `keystore_paths` = the same path twice, a case alias, or two folders on one disk. It passes as two keystores. The recovery kit tells the user the keys are on at least two devices. | `keystore_validation.go:200-205`; `config.go:193-197`; `recoverykit.go:568`; `datamap.go:67` | Sub (two sub-reviews) | none | `SaveConfig({"keystore_paths":[p,p]})`, then `GenerateKey`. It must refuse. |
| H-10 | Write and verify recording. BACKEND-UNEXPOSED | A catalog save fails during write or verify recording. The job finishes COMPLETED with `verify_ok:true`, and memory shows VERIFIED. After a restart the copy record (or key metadata) is gone. | `_ =` drops at `store.go:2408` (`UpdateChunk`), `:3108-3119` (`RecordCopy`), `:3163` (`UpdateCopyVerifyLevel`), `:3180`, `:3414-3418`; `writer.go:415-433`, `:493-498`. OB-002 fixed the batch and STAGED paths only. | Sub (the `_ = s.save()` at `store.go:3163`: Me) | none | Set `Store.failSave` after the payload streams. Run `WriteChunk` through `runJob`. Assert the job is not a plain COMPLETED. |

### Medium

| ID | Path | Issue | Evidence | Verified | Smallest proving test |
|---|---|---|---|---|---|
| M-1 | Package restore | `par2 repair` rewrites the payload **on the archival medium** during restore. When par2 exists, the ciphertext is never compared with `EncHash`. Extracted files are never re-hashed against catalog hashes. | `writer.go:672-743` (OB-009) | Record + Sub | Restore from a read-only copy of a medium with one flipped byte. Assert the medium bytes are unchanged and the output is hash-checked. |
| M-2 | App-backup restore | The catalog member is hash-checked but never decoded before replacing `catalog.json`. A self-consistent bad catalog is published, and the next start fails closed. | `appbackup.go:327-395`, `:493-516` | Sub | Bundle whose `catalog.json` is `{` with a matching hash. Assert Inspect or Restore refuses. |
| M-3 | App-backup restore | No running-job check. The live `a.Store` is swapped mid-flight. An old-store job can overwrite the restored catalog, or `FinishJob` can hit a same-ID restored row. | `main.go:858-872`; `store.go:3677-3679`; OB-010 | Record + Sub | Block a job, restore, unblock. Assert the restored bytes and rows are unchanged. |
| M-4 | Build and write sidecars | `RESTORE.txt` and manifest writes are not required and not read back. Routine verify hashes only the payload, so sidecar rot goes undetected. | `pipeline.go:1406`, `:1460`; `writer.go:383-396`, `:477` | Sub | Delete `RESTORE.txt` after build, then write. Expect an error. |
| M-5 | par2 settings | Redundancy can be 0%, giving a par2 set with no recovery blocks. `par2_extra_args` is split on spaces and placed before the file arguments. | `integrity.go:76-78`; `pipeline.go:650`, `:1245` | Sub | Set 0%, build, expect a refusal. |
| M-6 | Helper resolution | A configured tool path that is missing silently falls back to PATH (for example msys tar or gpg), while Preflight still shows ok. | `pipeline.go:163-172` | Sub | `Tools{"tar":"C:/nope/tar.exe"}`: `a.tool("tar")` should error. |
| M-7 | Catalog migration | The `backupBeforeMigrate` write error is dropped. The 7-to-8 migration changes data (it drops colliding route keys, `store.go:954`), and the original pre-v8 bytes are lost if that backup fails. | `store.go:1384-1391` | Sub | Fault the backup write. Assert the migration refuses. |
| M-8 | Catalog and all state | No process lock. The `.tmp` name is fixed. Two instances on one `-data` directory lose updates or splice files. | `store.go:1452`; OB-007 | Record + Sub | Two `OpenStore` on one dir, each saves. Assert the second is refused. |
| M-9 | Incremental "volume" base | Compares against catalog hashes, so files changed since the last scan, duplicate content at other paths, and moved files are skipped. The destination tree ends up incomplete. | `incremental.go:159-160` | Sub | Modify a file without rescanning, run backup-changes, assert the new bytes land. |
| M-10 | BagIt export | Copies staged bytes with no `EncHash` check, so a corrupt payload gets a valid manifest. A missing payload still reports `conformant:true`. Re-export leaves stale files. | `bagit.go:276-301`, `:338` | Sub | Flip a staged byte. Export must error. |
| M-11 | Recovery kit | `safeName` truncates names to 24 characters, so two archives with the same prefix silently overwrite each other's `STRUCTURE-*` files. | `recoverykit.go:95-111` | Sub | Two archives with the same 24-character prefix. Assert two distinct files. |
| M-12 | Unguarded destinations | These write destinations are never checked against sources: keystore writes (checked only at config save), `escrow_cache_dir`, structure export, `export_dir` on removal, the restored config (skips `SaveConfig` checks), and the restore `source_dir` (where par2 repair writes). | `pipeline.go:342-355`; `escrow.go:461`, `:540-560`; `removal.go:29-56`; `appbackup.go:451-505` | Sub | Restore an app backup whose config points `keystore_paths` inside a source, then `GenerateKey`. Expect a refusal. |
| M-13 | Symlink and junction aliases | A restore or quarantine through a junction that points at a source overwrites originals (possibly with an older version) or moves them. | `store.go:1895`; OB-004 | Record + Sub | Junction `R/out` pointing at a source; `RestoreChunk(outputDir=R/out)` must refuse. |
| M-14 | Docked, snapshotted and adopted drives | Not counted as sources. A plan destination on the mount being read, or a mirror onto an adopted drive, overwrites same-named files there. | `plans.go:682-686`; `dock.go:278` | Sub | Plan destination = `mountPath/sub`. Expect a refusal. |
| M-15 | Restored config | `KeystorePaths` is repointed to `<data>/keystores/*`, so all keystores collapse onto one device while still counting as two or more. | `appbackup.go:434-442` | Sub | Restore a bundle with 2 keystores. Assert a warning or refusal. |

### Low

| ID | Issue | Evidence | Verified |
|---|---|---|---|
| L-1 | A null `catalog.json` decodes, is re-seeded, and is saved as new. No data is lost. | `store.go:1213` | Sub |
| L-2 | `OpenStore` saves recovery or migration changes before validating `jobs.json`. A startup refused over jobs has still rewritten the catalog. | `store.go:1311-1326` | Sub |
| L-3 | Only a process crash resets in-flight state, and partial payloads stay at their final names on the medium. The write, mirror, span and restore paths have no user cancel. | `store.go:1269-1286`; `writer.go:70` | Sub |
| L-4 | `upsertMirrorChunk` replaces the file list wholesale, so a later scoped run drops earlier credits (under-counts protection). | `dock.go:548`; `plans.go:835` | Sub |
| L-5 | Version restore returns success with `hash_verified:false` when re-hashing fails. | `versions.go:352-369` | Record |
| L-6 | Payload-Oxum counts files that the manifest skips. | `bagit.go:104-128` | Sub |
| L-7 | Any job with a nil error shows as COMPLETED with the green `VERIFIED` style, including a recovery kit with omitted key cards (listed only as warnings). | `main.go:596`; `ui/index.html:2929` | Sub |
| L-8 | The spanned output's close error is ignored. The spanned `RESTORE.txt` never mentions the par2 set. | `span.go:351`; `pipeline.go:1505-1514` | Sub |
| L-9 | GUI inventory: a same-size rewrite that restores the mtime during the walk is not detected. This is a documented assumption that the tree is quiescent. PACKAGED. | `gui_inventory.go:57`, `:292-374` | Sub |
| L-10 | GUI comparison: results carry `complete:true` when scope is UNKNOWN. The UI does add "Recorded-set absence only". PACKAGED. | `recorded-comparison.mjs`; `comparison-ui.mjs:37` | Sub |

### Packaged-path evidence (no material defect found)

These are the GUI inventory producer, catalog reader, multi-snapshot and comparison paths. Sub-review anchors:
- **Source and output kept apart.** Overlap is refused both by path and by file identity (`gui_inventory.go:191-204`).
- **No-replace publish.** Staged file, `Sync`, then `os.Link` (`:431-439`).
- **Links refused, not skipped.** Links and reparse points are refused (`:58-88`, `gui_inventory_windows.go:63-91`).
- **Errors abort the run.** Any error publishes nothing (`:217-319`).
- **Full-content hash.** SHA-256 over the whole file, with a size check (`:296-306`).
- **Walk rechecked.** A final pass rechecks every observation (`:346-374`).
- **Exact large IDs.** IDs travel as decimal strings end to end.
- **Strict agreement.** Comparison "agreement" requires SHA-256 on both sides and exact size.
- **Exact path match.** Paths match exactly; case or NFC/NFD variants never count as agreement.
- **Loopback only.** The server binds 127.0.0.1 and checks the Host header (`server.mjs:30-31`, `:67`).

Tests: `TestGUI*` and `TestAtomicRename*` passed. Node `preview` passed 7/7 and `stop-command` 5/5. The comparison, multi-snapshot, catalog and inventory Node suites **did not run** here; see section 1.

### Evidence gaps (no finding, no proof either)
- All tar, gpg and par2 paths (36 skips). No end-to-end build, write, restore or span ran on this machine.
- Windows race: not testable (no cgo or gcc).
- No test fails the real `writeCatalog` rename.
- Keystore and kit file permissions on NTFS (OB-011) are not tested.
- No test runs the `RESTORE.txt` commands without the app.
- CI (`.github/workflows/ci.yml`) is Linux-only per the records. No CI result was examined in this pass.

---

## 5. Feature map (section B, partial)

Column meanings:
- **Pkg:** "exe" means compiled into the shipped `bin/obelisk.exe` but not launched by the launcher. "launched" means the launcher runs it.
- **Qualified:** real-environment evidence recorded in `docs/development/reviews`.
- **Tests:** "tool" means the tests need tar, gpg and par2, so they skipped here.

| Capability | Code | Tests | GUI-wired | Pkg | Qualified |
|---|---|---|---|---|---|
| GUI inventory producer | `gui_inventory.go:443` | 18 Go + Node (env-gated) | new GUI | launched | dev machine only |
| GUI catalog reader | `gui_catalog.go:298` | 6 Go + Node (env-gated) | new GUI | launched | dev machine only |
| Multi-snapshot (JS session) | `catalog-adapter.mjs:94` | 2 Go + 7 Node (env-gated) | new GUI | launched | dev machine only |
| Recorded comparison (**JS only**) | `recorded-comparison.mjs:20` | 2 Go + 7 Node (env-gated) | new GUI | launched | dev machine only |
| Config init and read safety | `config.go`; `main.go:75` | 18 | legacy | exe | reviewed; Docker not run |
| Job load and restore validation | `job_load.go` | 13 | legacy | exe | reviewed |
| Setup wizard and keystores | `setup.go:239`; `keystore_validation.go` | 25 | legacy | exe | reviewed (OB-006, partial) |
| Scan, hash, catalog | `pipeline.go:480` | 5 | legacy | exe | no |
| Package build: tar, gpg, par2 | `pipeline.go:955` | 27 (tool) | legacy | exe | **no**; containment reviewed |
| Write and ring buffer | `writer.go:282` | 4 | legacy | exe | no |
| Span across media | `span.go:110` | 2 (tool) | legacy | exe | no |
| Package restore / version restore | `writer.go:624`; `versions.go:335` | tool / 6 | legacy | exe | no |
| Verify levels and campaigns | `verify_levels.go`; `writer.go:463` | 3 | legacy | exe | no |
| Mirror | `mirror.go:122` | 4 | legacy | exe | no |
| Incremental backup-changes | `incremental.go:258` | 3 | legacy | exe | no |
| Plans (compile, execute) | `plans.go:667` | 2 | legacy | exe | no |
| Quarantine (moves files) | `quarantine.go:431` | 3 | legacy | exe | no |
| Adopt media and folder | `adopt.go:224`, `:375` | 3 (tool) | legacy | exe | no |
| Dock sessions and drive snapshots | `dock.go:147`; `snapshot.go` | 3 | legacy | exe | no |
| Recovery kit | `recoverykit.go` | 2 indirect | legacy | exe | no |
| App backup export and restore | `appbackup.go` | 12 | legacy | exe | reviewed (OB-003) |
| Escrow and paper key | `escrow.go`; `paperkey.go` | 13 | legacy | exe | no |
| BagIt export | `bagit.go` | 6 | legacy | exe | no |
| Tape status and stenc | `tape.go`; `stenc.go` | 17 (parsers) | legacy | exe | no drive |
| LTFS detection | `ltfs_*.go` | 0 direct | indirect | exe | no (stub-level) |
| Optical burn queue and dvdisaster | `burner.go`; `dvdisaster.go` | 8 | legacy | exe | no |
| Finalize and seal | `finalize.go:165` | 2 | legacy | exe | no |
| SMART, card check | `smart.go`; `cardcheck.go` | 11 | legacy | exe | no |
| Formats census, profiles and protection, treemap, data map | various | ~15 | legacy | exe | no |
| EXIF and metadata, space advisor, mounts | `exif.go`; `space.go` | **0** | legacy | exe | no |

**Backend features the brief omits entirely:**
- quarantine;
- archive removal;
- retire and unretire;
- adopt;
- plans, including execute-from-drive and overrides;
- conflicts;
- dock and snapshot;
- card check;
- SMART;
- finalize, seal and unseal;
- labels, barcodes, locations and offsite;
- the burn queue with a shell-executed command (`burner.go:310`);
- key generation, sync, QR and paper key;
- app-backup restore plus the hourly auto-export goroutine (`main.go:102`);
- legacy `~/.mnemo` migration;
- the data map, treemap, census, templates, events, and structure and plan exports;
- the non-localhost bind with bearer-token auth.

**Most important packaging fact the brief omits:** the ZIP ships the full server binary. Run directly, it serves the legacy UI and all 149 routes, including C-1 and H-1 through H-10.

---

## 6. Executed vs. only read

**Executed by me in this session:**
- `git status`, `rev-parse`, `ls-remote`, `merge-base`, `rev-list --count`, `show-ref`, `config`
- `go build ./...` and `go vet ./...`
- full `go test -json -count=1 ./...` with skip reasons (section 1)
- `node --test` on all 8 gui-preview test files, with only `preview` and `stop-command` running meaningfully (section 1)
- targeted source reads for C-1, H-1, H-3, H-4, H-8, doctrine 9, and the preview bind address and Node version gate

**Executed by sub-reviews** (overlapping selections, not added to the totals):
- targeted Go selections covering config, jobs, keystore, app backup, atomic rename, durable completion, BagIt, ring copy, GUI, schema, mirror, quarantine, incremental and plans
- all passed; the only skips were tool-gated (gpg or par2)
- one scratch-copy `go run` of the guard logic outside the repo (drive-root probe)

**Only read, not executed:**
- every archive pipeline path (build, write, span, restore, adopt, burn): no gpg or par2 on this machine
- all tape, optical, SMART and dvdisaster behavior
- the Windows package ZIP and its `package.test.mjs`
- the env-gated Node suites
- Docker
- Linux and macOS behavior
- CI results
- the external PF release-preflight evidence, which a sub-review read; I did not open it

**No destructive proof was run.** Every "smallest proving test" in section 4 is described only.

---

## 7. Open questions for Pass 2 (security)

1. **Legacy HTTP surface in the packaged exe.** It serves 149 routes on 127.0.0.1:7821, and `apiGuard` checks only an `X-Requested-By` header. Can a web page in the user's browser drive destructive routes (C-1, restore, quarantine, `PUT /api/config` with `burn_command`) through DNS rebinding or a simple request? Does the Host or Origin check cover rebinding?
2. **`burn_command` runs through `cmd /C` or `sh -c`** with `{SRC}` substituted unquoted (`burner.go:183-185`, `:310-326`). It can be set through `PUT /api/config`.
3. **Secrets over HTTP:**
   - `GET /api/config` returns `auth_token` (`main.go:769`).
   - The QR passphrase endpoint accepts `?token=` (`main.go:2222`).
   - `POST /api/keys` returns the passphrase.
4. **Secret file modes.** Recovery-kit key files and restored keystores are written 0644 (OB-011; `appbackup.go:469`). What is the NTFS ACL position?
5. **Private-media leaks:**
   - `manifest-sha256.txt`, `filelist.txt` and the seal `INVENTORY.md` carry plaintext paths onto media (`writer.go:390`; `burner.go:183`; `finalize.go:280-341`).
   - With `delete_tar_after_encrypt:false`, the plaintext tar can reach optical media and BagIt exports (`pipeline.go:1165`; `burner.go:183`).
6. **Extraction confinement.** Restore has no member validation or confinement (OB-008) and relies on external tar defaults. `parseTarTOC` parses untrusted `tar -tvf` text (OBX-005).
7. **Tool path fallback.** A missing configured tool falls back to PATH (M-6), which lets a PATH-planted `tar` or `gpg` substitute.
8. **gpg packet format.** Is OCB/AEAD versus MDC pinned for 30-year restore portability and integrity (`pipeline.go:1131`)? The recovery README suggests Sequoia as an alternative decrypter.
9. **Escrow `git archive`** runs from the process's current directory (`escrow.go:185-195`).
10. **Package scripts.** Downloaded, unsigned `Launch.ps1` and execution-policy behavior; `extract.ps1`; the builder pinned to e3d9bef.
11. **OBX-006 note.** The recorded, unconfirmed bsdtar output hypothesis that possibly came from an uninitialized buffer (`OB_STATUS.md:799`).

---

## Handoff (10 lines)

1. Repo state is verified: HEAD equals the remote at 4878a2d, be6f60f is an ancestor, 30 ahead of main and 0 behind. Nothing from the branch is merged to main.
2. Build and vet are clean. Go: 284 passed, 394 subtests passed, 0 failed, 44 skipped. 36 of the skips are missing par2 or gpg, so the archive pipeline has no executed evidence here.
3. Doctrine 7 (SHA-256 on media) and 9 (catalog v8 and registry) hold. Doctrines 1-4 and 8 are partial. Doctrine 5 fails on edge paths. Doctrine 6 (PR-04) is partial and PR-04 is still missing.
4. Critical C-1: plan execution guards only its root, so a destination above a source can overwrite source originals.
5. High, confirmed by me: drive-root sources disable the guard (H-1), and verify credits a sole copy from any path (H-3).
6. High, also confirmed by me: a failed rebuild lets write certify stale sidecars (H-4), and app-backup restore overwrites keystores with no pre-copy (H-8).
7. High, traced by sub-reviews: mirror to a parent replaces sources (H-2), rewrite truncates a verified copy (H-5), span skips the whole-set hash (H-6), plan collisions double-credit (H-7), the keystore device rule is not checked (H-9), and dropped save errors fake COMPLETED (H-10).
8. Packaged launcher paths (inventory, viewer, comparison) show no material defect. But the ZIP ships the full server exe, so every backend finding is one double-click away.
9. Brief accuracy: mostly accurate. The ZIP can't be rebuilt at HEAD, and the repo records are stale about the draft release. The brief omits OB-004 through OB-013 and roughly 15 backend features. The README "enforced invariant" claim is contradicted by C-1 and H-1.
10. Pass 2 should start with the legacy HTTP surface in the packaged exe, the `burn_command` shell path, and secrets over HTTP and on disk (section 7).

---

## Addendum, 2026-09-22 (added during Pass 2). Correction to section 1.

The original text above is unchanged. This note corrects one claim in it.

- **Claim corrected:** section 1 says "gpg is also missing; the helper reports the first missing tool."
- **What was true:** Pass 1 ran its commands from Git Bash. There, `which -a gpg` resolves `/usr/bin/gpg` first, which is MSYS GnuPG 2.4.9. `which -a tar` resolves GNU tar 1.35 (`/usr/bin/tar`) ahead of `C:\Windows\system32\tar`. gpg was on PATH during Pass 1. The 36 skips came from `par2` alone: its pin `C:/Tools/par2/par2.exe` did not exist and `par2` was not on PATH (`payload_naming_test.go:22-42`).
- **State at Pass 2 (PowerShell 5.1):** `where.exe` resolves `C:\Tools\par2\par2.exe` (par2cmdline 1.4.0), `C:\Program Files\GnuPG\bin\gpg.exe` (GnuPG 2.5.22), and `C:\Windows\System32\tar.exe` (bsdtar 3.5.2). No MSYS tar or gpg resolves ahead of them in PowerShell.
- **Result of the rerun:** the 36 tool-gated tests ran with no skips: 29 pass, 7 fail. See `2026-09-22-pass2-security.md` section 1.
- **Consequence for Pass 1 wording:** "the par2, gpg, and tar archive pipeline has no executed test evidence at all" was true for Pass 1. It no longer holds after the Pass 2 rerun.
