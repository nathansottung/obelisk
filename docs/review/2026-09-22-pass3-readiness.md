# Pass 3 — Test gaps (D) and release readiness (I)

- **Date:** 2026-09-22.
- **Status:** AI review, not a security certification.
- **Source:** the owner saved these four sections from the Claude Code chat after the full report write was blocked.
- **Scope:** findings are referred to by ID only. The IDs are defined in `2026-09-22-pass1-integrity.md`, `2026-09-22-pass2-security.md`, and `docs/development/OB_STATUS.md`. R-1 is new in this pass.
- **State:** HEAD `4878a2d`. PowerShell resolves par2 1.4.0, GnuPG 2.5.22 and bsdtar 3.5.2.
- **Executed this pass:**
  - the state check;
  - one scratch run of the HEAD exe with an empty `-data` folder and no `-init-config`. It exited 1 and bound no port.
- Everything else was read, not run. Skips are not passes.

**Gates used in section 1:**
- **Block alpha:** blocks sending the ZIP to any tester, and the Windows inventory/search alpha.
- **Block beta:** blocks the backup/recovery beta.
- **Block stable:** blocks stable backup/recovery and production claims.
- **Info:** tracked only; blocks nothing.

---

## 1. Test-gap matrix

### Block alpha

| Area | Current evidence | Missing evidence | Risk if wrong | Smallest meaningful test | Source change? | Other machine / helper / HW? | Gate |
|---|---|---|---|---|---|---|---|
| S-1 regression | `apiguard_test.go` (8), no Host case | Non-loopback Host refused | Tester exposure via the shipped exe | Guard unit test: non-loopback Host gets 403 on GET and PUT | yes | no | Alpha |
| S-3 regression | none | Escaping of names from media | Tester exposure via the shipped exe | Node UI harness renders a hostile-name fixture; asserts no script runs | yes | no | Alpha |
| Package ships full exe | Pass 1 §5; no-init run exits 1 | Package test proving no server mode in the ZIP | Every backend ID reachable | `package.test.mjs` asserts the packaged binary refuses non-`--gui-*` modes | yes | no | Alpha |
| R-1 | `release.yml:6-9`, `:86-92` | Prerelease and `latest` exclusion; release gated on CI | Unreviewed six-platform binaries; `latest` moved | Dry-run the tag in a fork with push disabled; record planned tags and assets | CI only | no | Alpha |
| Package extraction, Mark-of-the-Web, unsigned scripts | `package.test.mjs` runs on MOTW-free copies only | Downloaded ZIP with Zone.Identifier under default policy | Tester can't launch, or bypasses policy | Extract a MOTW-tagged ZIP with Explorer; record `Launch.ps1` behavior | no | clean VM | Alpha |
| Real unsupported Node | Simulated version input only | Real Node 22 / 20 / x86 | Wrong runtime accepted | Run `Launch.ps1` with a real Node 22 install; assert refusal | no | VM or second node | Alpha |
| Clean-machine run | DEFERRED_BY_OWNER | Any run off the dev machine | Hidden dev-machine dependency | Full QUICKSTART on a clean Windows VM | no | clean VM | Alpha |
| `build.mjs` reproducible from HEAD | Pinned to e3d9bef (Pass 1 §3) | Rebuild at HEAD | Package ≠ reviewed source | Build from HEAD twice; compare hashes | yes | no | Alpha |
| Node suites run anywhere automatically | 2 of 8 gui-preview suites run; the rest are env-gated | CI or a script that supplies fixtures | Regressions unseen | One script that builds fixtures and runs all Node suites | no (harness only) | no | Alpha |
| ACL-denied enumeration (inventory) | Inventory tests cover symlinks, not denied dirs | Denied subtree during `--gui-disposable-inventory` | Silent omission | Deny-read ACE on a temp subfolder; assert refusal or a recorded problem | maybe | no | Alpha |
| Symlink / junction / mount in inventory | `gui_inventory_windows_test.go` (junction); `gui_inventory_test.go` (symlink skipped without privilege) | Symlink case on Windows; mount points | Out-of-scope reads | Developer-mode or elevated run of the skipped symlink case | no | privilege | Alpha |
| UNKNOWN-scope comparison | L-10; UI label present | Test asserting the UI label is always shown | Overstated completeness | Node test: UNKNOWN scope shows the label and no "complete" wording | maybe | no | Alpha |

### Block beta

| Area | Current evidence | Missing evidence | Risk if wrong | Smallest meaningful test | Source change? | Other machine / helper / HW? | Gate |
|---|---|---|---|---|---|---|---|
| C-1, H-1, H-2, M-12, M-13, M-14 (PR-04) | `mirror_test.go:111`, one direction only | Both directions, drive roots, junctions, leaf re-check | Source overwrite | Pass 1 smallest tests, one per ID, temp folders only | yes | no | Beta |
| H-3, H-4, H-5, H-6, H-7, H-10, M-4 | none | Certification truthfulness | False VERIFIED | Pass 1 smallest tests, one per ID | yes | tar, gpg, par2 (present) | Beta |
| H-8, H-9, M-15, S-5 | `appbackup_test.go` (export only) | Restore of keys and config | Key loss; untrusted config | Restore-bundle fixtures, one per ID | yes | no | Beta |
| S-2 | Observed once (Pass 2) | Helper env is minimal; stored error is capped | Secret persisted in records | Build with a known sentinel env var; assert it never appears in records | yes | no | Beta |
| S-4, S-13, S-15 | none | Privileged-setting boundary | Code execution via config | Per-ID assertion that the setting is refused or confirmed | yes | no | Beta |
| S-6 (write, burn, BagIt and seal paths) | `TestIntegration_PrivacyMode` (manifest only) | Every file on the medium checked | Plaintext on media | Grep every written file for a fixture name | yes | no | Beta |
| S-7, cross-version decrypt | Pass 2 packet dump (2 gpg builds) | Pinned args; decrypt with 2.2, 2.4 and Sequoia | 30-year restore failure | Packet assertion test plus a decrypt matrix | yes | older gpg, `sq` | Beta |
| S-8, OB-008 | Both hostile-name tests fail on Windows (OBX-006) | Member validation | Writes outside the output folder on restore | Crafted tar fixture; assert nothing lands outside the output folder | yes | no | Beta |
| OBX-006 (tar Unicode) | 7 fail on Windows (Pass 2) | Any passing Unicode build on Windows | Packages can't be built | The existing 7 tests turn green | yes (design) | no | Beta |
| S-9, M-6, helper-missing paths | Tests pin tools (`payload_naming_test.go:22-42`) | Product resolver under Git Bash PATH order; missing configured tool | Wrong tool used | Resolver test with a fake PATH entry and a missing pin | yes | no | Beta |
| Hand restore from `RESTORE.txt` | none | Stock-tool restore without the app | Doctrine 1 unproven | Script that runs only the `RESTORE.txt` commands; compare bytes | no | tar, gpg, par2 | Beta |
| M-1, M-2, M-3, M-7, M-8, M-9, M-10, M-11 | Record / Sub only | Regression per ID | Integrity loss | Pass 1 smallest tests | yes | no | Beta |
| S-10, OB-011 | icacls shows inherited ACEs only (Pass 2) | Owner-only ACL on secret files | Key disclosure to other local users | icacls assertion after key generation | yes | no | Beta |
| Cancel / interrupt | Config-init and inventory CLI tests only | Write, mirror, span and restore cancel (L-3) | Partial files at final names | Kill mid-write; assert no partial file at a final name | yes | no | Beta |
| Windows race | NOT TESTED (no cgo) | `-race` on Windows | Data races | Windows CI job with cgo | no | gcc or CI | Beta |
| CI coverage | Linux only; no Node; no Windows; release not gated on CI; branch CI result not examined | Windows job, Node job, release needs CI | Unseen regressions | `windows-latest` job running the non-OBX-006 suite | no (CI only) | CI | Beta |

### Block stable

| Area | Current evidence | Missing evidence | Risk if wrong | Smallest meaningful test | Source change? | Other machine / helper / HW? | Gate |
|---|---|---|---|---|---|---|---|
| Linux / macOS special names | Linux CI only; hostile names include newline and tab on non-Windows | macOS NFD; native runtime | Name loss | Run the existing name suites on macOS | no | macOS | Stable |
| Case-sensitive filesystem | no test | Case-variant siblings | Collisions | Two case-variant files through inventory, build and restore | maybe | Linux or case-sensitive dir | Stable |
| Large catalogs | `catalog_scale_test` (env-gated); CI perf budget | Real-size inventory and search | Unusable at scale | `OBELISK_SCALE` run with recorded limits | no | no | Stable |
| Docker | docs only | Image build, Compose lifecycle, volumes | Deployment failure | Compose up / init / restart on a runner | no | Docker | Stable |
| Physical tape | parsers only (S-16) | Any drive | Unqualified media claims | Brief §6.10 workflow on LTO-8 | no | LTO drive | Stable |
| Physical optical | burn path only (S-4) | Any burner | Unqualified media claims | One burn, verify, restore | no | burner | Stable |
| S-11, S-12, S-14 | read / grep only | Regression per ID | Supply chain; escrow content | Per ID | yes / CI | no | Stable |
| Signing, SmartScreen | unsigned | Signed build | Tester trust | Signed build on a clean VM | no | certificate | Stable |

### Info

| Area | Current evidence | Missing evidence | Risk if wrong | Smallest meaningful test | Source change? | Other machine / helper / HW? | Gate |
|---|---|---|---|---|---|---|---|
| Mutation during inventory | Final recheck pass (L-9) | Same-size, same-mtime rewrite | Stale hash recorded | Documented assumption; add a disclosure test | no | no | Info |
| Malformed catalogs (GUI reader) | `gui_catalog_test.go`, 4 MiB cap | Fuzz corpus | Viewer crash or misread | Go fuzz target on the GUI decode path | no | no | Info |
| More than 2 snapshots | Refused by design | Refusal test at 3 | Silent truncation | Assert 3 inputs are refused | no | no | Info |
| S-16, S-17, L-1 to L-8 | Sub / Record | Regression per ID | Low | Pass 1 / Pass 2 smallest tests | yes | no | Info |

### R-1: what the draft's proposed tag would trigger

The draft's proposed tag `v0.9.0-dev-comparison.1` matches `v*` (`release.yml:6-9`). There is no prerelease filter and no draft check.

| Job | What it builds and pushes | IDs exposed |
|---|---|---|
| `release` (`:17-63`) | A 6-target cross-build: windows/amd64, windows/arm64, linux/amd64, linux/arm64, darwin/arm64, darwin/amd64. Each target zip holds the **full** binary plus README, LICENSE and RESTORE_RUNBOOK. It also builds the escrow source tarball and an unsigned `SHA-256SUMS.txt`. `action-gh-release` sets no `prerelease:` or `draft:` flag, so the result is a normal published release. None of these assets is the reviewed ZIP. | C-1, H-1 to H-10, M-1 to M-15, S-1 to S-17 (all platforms); S-12 |
| `image` (`:65-105`) | A GHCR image for linux/amd64 and linux/arm64. `{{version}}` gives `0.9.0-dev-comparison.1`. `{{major}}.{{minor}}` is omitted for prereleases (INFERRED from the action's documented behavior, not run). `type=raw,value=latest` is unconditional, so **`latest` moves to this dev build**. | S-14, S-12, M-8 |

Whether publishing the draft in the GitHub UI creates a tag push that fires the workflow is **INFERRED, not verified**. Assume it does.

---

## 2. Readiness by scope

| Scope | Current status | Evidence that exists | Blocking (IDs) | Nonblocking | Smallest next milestone |
|---|---|---|---|---|---|
| 1. Source-only developer collaboration | ✓ Ready, with caveats | Build and vet clean. Go: 284 pass, 44 skip (P1). Tool-gated: 29 pass, 7 fail (P2). Records are detailed. Linux CI is defined. | none for sharing source | 30 commits not on main; branch CI result not examined; no SECURITY.md; README claims (Pass 4) | Merge strategy plus a green CI run on the branch |
| 2. Windows generated-data dev preview | ✓ Owner only. ✗ Other testers. | Package tests 10/10 and owner walkthroughs (records). Packaged paths: no material defect (P1). No-init exe exits 1 (P3). | S-1, S-3 (via the shipped exe), R-1, `build.mjs` HEAD pin, clean-machine run (DEFERRED_BY_OWNER) | MOTW behavior; real unsupported Node; Node suites automated | Launcher-only binary, rebuilt from HEAD |
| 3. Windows inventory/search alpha (expendable copies) | ✗ Not ready | Same as scope 2, plus inventory tests (junction, symlink refusal) | Everything in scope 2; ACL-denied enumeration; clean-VM run; MOTW; real unsupported Node | L-9 and L-10 disclosure tests; more than 2 snapshots | Scope-2 milestone plus one clean-VM run |
| 4. Windows production inventory/search | ✗ Not ready | none beyond scope 3 | Persistent identity (brief §6.1-6.2); scale; M-8; OB-007; signing | Fuzzed catalogs | Identity and scale design |
| 5. Backup/recovery beta | ✗ Not ready | Tool-gated suite: 29 pass, 7 fail (P2). Linux CI runs the same tests with GNU tar. | C-1, H-1 to H-10, M-1 to M-15, S-2, S-4 to S-10, OBX-006, OB-004 (PR-04), no hand-restore test, Windows race | L-1 to L-8, S-16, S-17 | PR-04 (never modify source) |
| 6. Stable backup/recovery | ✗ Not ready | none beyond scope 5 | Everything in scope 5; cancel and interrupt (L-3); S-11, S-12, S-14; second-machine run; signing; physical media | prose-lint | After beta |
| 7. Linux inventory/search | ✗ Not qualified | Cross-build; Linux CI config (result not examined) | No Linux package (the launcher is win32-only); no native run; case-sensitive and special-name tests | none | Native run of the name suites on Linux |
| 8. macOS inventory/search | ✗ Not qualified | Cross-build only | No macOS CI, package or native run; NFD names | none | Native run on macOS |
| 9. Docker | ✗ Not qualified | Dockerfile, Compose file, docs | R-1, S-14, M-8, no runtime test | Base-image digest pins | Compose lifecycle run |
| 10. Tape | ✗ Not qualified | Parser tests (17) | S-16, H-6, OB-012, OB-013, no drive | none | Brief §6.10 workflow on LTO-8 |
| 11. Optical / Blu-ray | ✗ Not qualified | Burn queue and dvdisaster tests (8) | S-4, S-6, H-4, no burner | none | One burn, verify and restore on real hardware |

---

## 3. Draft ZIP verdict

**The draft ZIP (`33d1d9e5…`) must not go to any tester as-is.**

| Question | Answer | Basis |
|---|---|---|
| May it go to any tester as-is? | ✗ No | The ZIP ships the full `obelisk.exe` (P1 §5). Every backend ID is compiled in: C-1, H-1 to H-10, M-1 to M-15, S-1, S-3 to S-10, S-13 to S-15. |
| Does a bare double-click start the legacy server? | ✗ No, on a fresh profile | Executed in P3: with no config, the exe exits 1 and never binds a port. |
| When does the server start anyway? | ✓ Yes if the tester already has an Obelisk data dir (`~/.obelisk` or `~/.mnemo`), or runs it with `-init-config` | `config.go:134-151`; `main.go:286-303` |
| Are the launched paths safe? | ✓ No material defect found | P1 packaged-path evidence. S-1 and S-3 do not apply to `server.mjs`. |
| May it be published as a GitHub release? | ✗ No | R-1 |
| May the owner keep using it? | ✓ Yes | Owner-only dogfood on generated data is the accepted, recorded scope. |

**Smallest change that makes it safe for testers**

1. **Launcher-only binary.** Build `bin/obelisk.exe` from an entry point that contains only `--gui-disposable-inventory` and `--gui-catalog-readonly`. This removes every backend ID above from the package. Size S.
2. **Make `build.mjs` build from HEAD**, not the pinned e3d9bef. Record the source SHA in `package-manifest.json`. Size S.
3. **Add a package test** asserting that the packaged binary refuses any mode other than `--gui-*` and has no listener code path. Size S.
4. **New package review and owner acceptance** of the rebuilt ZIP. The accepted `33d1d9e5…` stays frozen, as the records require.
5. **Distribute privately**, not as a GitHub release, until R-1 is closed.

**Why S-1 alone is not enough.** Closing S-1 leaves S-3 and S-4 reachable, and leaves C-1 and H-1 to H-10 in the shipped binary. The launcher-only binary closes all of them for the package in one step, without waiting for PR-04.

**Still recommended before any tester (not a safety blocker):** one clean-VM run from a downloaded ZIP with Mark-of-the-Web, and a real unsupported-Node check.

---

## 4. Next five milestones

S-1 and S-2 come first, then never modify source. One evidence-based exception: M3 is small and doesn't depend on M2, so it can run in parallel. It is the fastest route to tester safety.

| # | Milestone | IDs closed | Tests added | Gate unblocked | Size |
|---|---|---|---|---|---|
| M1 | Legacy server and helper hardening: loopback Host allowlist; `Sec-Fetch-Site` check; token redacted from responses; minimal helper environment; stored tool errors capped | S-1, S-2, S-13, S-15 | Guard unit tests (non-loopback Host refused; cross-site navigation refused); sentinel env var never appears in chunk, job or HTTP records | Beta prerequisite; safer owner use of the full exe | S |
| M2 | Never modify source (PR-04): identity-based checks in both directions, drive roots, junctions, leaf re-validation at each mutation | C-1, H-1, H-2, M-12, M-13, M-14, OB-004 | Pass 1 smallest tests for each ID, on temp folders; `TestIntegration_SourceSafetyRefusals` extended | Beta | L |
| M3 | Launcher-only package, reproducible from HEAD: GUI-only entry point for `bin/obelisk.exe`; `build.mjs` derives the source from HEAD with a clean-tree check instead of the e3d9bef pin; new package review | Package exposure of all backend IDs (section 3) | Package test: non-`--gui-*` modes refused; two builds from one HEAD give identical hashes | Alpha (scope 2 to testers) | S–M |
| M4 | Merge to main and CI coverage | R-1, S-12, CI-coverage gap | `windows-latest` job; Node suites job; release needs CI; `latest` excluded for prereleases; actions pinned by SHA | Alpha distribution by release; beta CI gate | M |
| M5 | Executable config and restore trust boundary: privileged settings, restore drops or quarantines execution fields, keystore merge, device rule, owner-only ACLs, UI escaping | S-3, S-4, S-5, S-10, H-8, H-9, M-15 | Restore-bundle fixtures for each ID; Node UI harness escaping test; icacls assertion | Beta | M |

**Merge strategy (M4)**

- The branch is 30 commits ahead of main and 0 behind (P1 §1), so main can take it **without rewriting any commit**.
- Use a **fast-forward**, or a `--no-ff` merge commit if you want a visible boundary. Either way, every SHA the records cite (be6f60f, 4878a2d, 58711f5, and the rest) is kept.
- Do **not** squash or rebase. The evidence chain depends on those exact SHAs.
- Preconditions before merging:
  - one green Linux CI run on the branch (not examined in this review);
  - M4's release guard in place before any `v*` tag exists on main (R-1).
- Merging is for source collaboration, not a release claim. Keep main untagged until M1–M3 land.

**Reproducible `build.mjs` (M3)**

- Replace the hard-coded base and implementation asserts with HEAD-derived values plus a clean-tree check.
- Record the source SHA and Go version in `package-manifest.json`.
- Prove it by building twice from one HEAD and comparing the ZIP hashes.
- The existing `GOPROXY=off` setting needs the module cache in place. Record that as a build prerequisite.

**After these five, in dependency order:**

1. Certification truthfulness: H-3, H-4, H-5, H-6, H-7, H-10, M-4.
2. Archive portability: OBX-006, S-7, S-8, S-9, plus the hand-restore test.
3. Private media: S-6.
4. Persistence and locking: M-8, OB-007, Windows race.
5. The rest: M-1 to M-3, M-7, M-9 to M-11, S-11, S-14, S-16, S-17.

---

## Open questions for Pass 4

1. The README "enforced invariant" wording.
2. The recovery kit's "≥2 devices" wording.
3. There is no SECURITY.md.
4. CONTRIBUTING exists only under `docs/`.
5. The UI mode names differ from the brief.
6. The summary table in `OB_STATUS.md` is stale.
