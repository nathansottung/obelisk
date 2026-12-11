# Open pull requests #45–#70 (step 8)

All 26 open PRs, the four drafts (#56, #58, #61, #62) included. For each: what it changes, conflicts, whether its tests pass here, and a recommendation with the reason. **Nathan merges; the audit merges nothing.**

## How the tests were run here

Each PR head was exported with `git archive pr/N` into `%USERPROFILE%\obelisk-test-tmp2\prs\prN` (no checkout; the worktree was not touched), then `go vet ./...` and `go vet -tags guionly ./...`. The seven PRs that change code or CI (#45, #65–#70) ran the full suite, `go test -json -count=1 ./...`, on the default SQLite engine, with the known-failure gate. The 19 docs-only PRs ran the docs-claim tests (`docs_claims_test.go`, `readme_claims_test.go`), the only tests that read docs. Same machine, Go and tools as STEP2_RESULTS.md. Log: `obelisk-test-tmp2\prs\prs.log`. Not run per PR: the catalog.json engine (main passes on both, STEP2_RESULTS.md), Linux, and the race detector; so #67's new test has no JSON-engine run anywhere. The docs-claim tests read README and STATUS only, so for the 18 docs PRs other than #46 they show the PR breaks nothing, not that its content is right. In step 9, the Node gate tests that #45 and #66 add were also run here (both pass); the other Node suites (gui-preview, windows-alpha) and `hand-restore.mjs` were not run per PR.

**Result: every PR passes its tests here. One vet failure: #67's `guionly` vet** (`event_delete_test.go:9:7: undefined: openEngineStore`), the same failure its CI shows. #45's gate lists 9 must-pass tests (main has 7), because #45 adds two.

The CI failures on #56, #59 and #66 are infrastructure: an apt mirror that could not find `par2`, and a cancelled run. They pass here.

## Recommendations

Counts: Close 1, Fix 6, Hold 6, Merge 10, Merge after #69 (retargeted) 1, Merge after a CI re-run 2.

| PR | Tests here | Recommendation | Why |
| --- | --- | --- | --- |
| #45 | vet ✓, guionly vet ✓, full suite pass/fail/skip 1,092 / 0 / 41, gate ✓; its six Node gate tests pass (step 9) | **Hold** | Ready once Nathan rules on A1 (how many proven copies) and A2 (shared key). Before merging: resolve the conflict with #66; decide whether `POST /api/keys/{ref}/reveal` is allowed (A7); make the proof typed, not pasted (A1); bump the schema for the new key fields (K8). Spell out for the fix: `/reveal` returns the passphrase in a reply with no-store (`pr/45:main.go:2589-2596`), and `prove` takes the proof text and its kind from the client, so a paste-back of the revealed key passes (`pr/45:main.go:2618-2625`). It also fixes the adopted-package guard (HAZARDS step 9). |
| #46 | vet ✓, guionly vet ✓, docs-claim tests ✓ | **Fix** | Remove "merge with a merge commit" (AGENTS.md:36, vision §10); align D06 with the Nov 23 ruling (A6); add the missing locked rulings, including the Dec 11 wording ruling. |
| #47 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Fix** | Drop the questions Nathan already ruled on (exFAT, the scale claim) and stop treating 3M/115 TB as a beta gate. |
| #48 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Merge** | A proposal; its open questions are in QUESTIONS.md E. |
| #49 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Fix** | Name one real event folder as the pilot fixture (vision §4). |
| #50 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Merge** | A proposal; questions in QUESTIONS.md F. |
| #51 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Hold** | Until the post-quantum rule is ruled (G); move the password-manager export to the first key (Nov 25). |
| #52 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Merge** | A proposal; questions in QUESTIONS.md F. |
| #53 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Merge** | A proposal; it correctly asks before touching D78 (QUESTIONS.md D7). |
| #54 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Merge** | A proposal; tripwire choice in QUESTIONS.md H. |
| #55 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Merge** | A review record. |
| #56 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Hold** | Draft, marked in progress. Its CI failure is an apt flake (par2 not found); the local run passes. |
| #57 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Fix** | Drop the re-asked signing question (ruled); date the announcement after the real restore drill. |
| #58 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Hold** | Draft. Act on its toolchain High separately (DEPENDENCIES.md: go1.27.0 vs 1.27.5). |
| #59 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Merge after a CI re-run** | Its CI failure is a cancelled run; locally it passes. |
| #60 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Merge** | A review record; its Highs are what #45 addresses. |
| #61 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Hold** | Draft. Its unsigned-release High is KEY_ISSUES.md 5. |
| #62 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Hold** | Draft, in progress. |
| #63 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Merge** | A review record. Its "Safe to email" flag is judged by the Dec 11 wording ruling (UI text only). |
| #64 | vet ✓, guionly vet ✓, docs-claim tests ✓ (these read README and STATUS only, not what this PR adds) | **Close** | Re-file as a proposal: the "Nathan confirmed on 2026-12-10" items are not confirmed (A4), the year-in-review is out of scope, and "Free up array space" removes source data (A5). |
| #65 | vet ✓, guionly vet ✓, full suite pass/fail/skip 1,070 / 0 / 41, gate ✓ | **Merge** | Fixes the missing capacity check and the "3 media / tape-4-of-4" count. Follow-up, not a blocker: `checkSpanFreeSpace` lets the write go ahead when free space cannot be read (`pr/65:span.go:413`), as the single-medium writer does; HAZARDS.md also notes no margin for cluster rounding and that space a write-over would free is not counted. |
| #66 | vet ✓, guionly vet ✓, full suite pass/fail/skip 1,068 / 0 / 41, gate ✓; its own Node tests (`node --test scripts/ci/go-known-failures.test.mjs`) 4 pass, 0 fail, run in step 9 | **Merge after a CI re-run** | Its CI failure is an apt flake; locally it passes. Land it before #45, or rebase #45 onto it: they conflict in three files. |
| #67 | vet ✓, guionly vet ✗, full suite pass/fail/skip 1,069 / 0 / 41, gate ✓ | **Fix** | `go vet -tags guionly` fails here too: `event_delete_test.go:9:7: undefined: openEngineStore`. Add `//go:build !guionly` to the test file. Its tests pass. |
| #68 | vet ✓, guionly vet ✓, full suite pass/fail/skip 1,069 / 0 / 41, gate ✓ | **Merge** | UI only; passes. |
| #69 | vet ✓, guionly vet ✓, full suite pass/fail/skip 1,070 / 0 / 41, gate ✓ | **Fix** | Changed in step 9. The new data folder gets `os.Mkdir(dir, 0o700)` (`pr/69:catalog_recover.go:59-66`), which sets no owner-only ACL on Windows. The recovered catalog brings back its registered sources, and nothing checks the new folder against them, or its Everyone/Guests rights, before writing (locality is checked, `catalogdb_fs_windows.go:14-45`; rights are not, `dataowner.go`). Add both checks. Medium, as in HAZARDS.md. |
| #70 | vet ✓, guionly vet ✓, full suite pass/fail/skip 1,070 / 0 / 41, gate ✓ | **Merge after #69, retargeted** | Changed in step 9. Its base is the #69 branch (`obk-p007-recover-portable-catalog`) and the repository does not delete branches on merge (`delete_branch_on_merge=false`), so GitHub will not retarget it. After #69 merges, retarget #70 to main by hand; if #69 is squashed, rebase #70 first. |

**Suggested order**, if Nathan merges, and after the review by the other tool that vision §10 asks for (no PR has one): #66 → #65 → #67 (after its fix) → #68 → #69 (after its fix) → #70 (retargeted to main) → #45 (after A1, A2, A7, K8 and a rebase onto #66). The docs PRs can land in any order; #46 first, so its corrected agent rules apply to the rest.

**Process across all 26:** none has a GitHub review or a comment; branch protection requires 0 approvals (HAZARDS.md High 6). The vision asks for a fresh review of every PR by the other tool (§10).

## Conflicts between PRs

### Conflicting pairs, checked with `git merge-tree --write-tree --name-only` (objects only, no refs)

| Pair | Result |
| --- | --- |
| #45 × #66 | CONFLICT: `.github/workflows/ci.yml`, `scripts/ci/go-known-failures.mjs`, `scripts/ci/go-known-failures.test.mjs` (add/add) |
| #45 × #65, #67, #68, #69, #70 | clean |
| #69 × #70 | clean (stacked) |

### File → PR map (files touched by more than one open PR)

| File | PRs |
| --- | --- |
| `.github/workflows/ci.yml` | #45, #66 |
| `scripts/ci/go-known-failures.mjs` | #45, #66 |
| `scripts/ci/go-known-failures.test.mjs` (new in both) | #45, #66 |
| `pipeline.go` | #45, #65 |
| `store.go` | #45, #67 |
| `ui/index.html` | #45, #68 |
| `main.go` | #45, #69, #70 |
| `catalog_recover.go`, `catalog_recover_test.go`, `docs/RESTORE_RUNBOOK.md` | #69, #70 |

Every other file belongs to one PR. Each scope and review PR adds a single new file under `docs/scope/` or `docs/review/`.

### CI failure detail

- `pr/56` (run 48463043681, **push**, job 148867969213; its pull_request run 48463049570 passed — corrected in step 9) and `pr/66` (run 48567104716, job 149224788307): `sudo apt-get install -y gnupg par2` failed with "E: Unable to locate package par2", exit 100. The aggregate job "Linux (vet, build, test, race)" then failed on "tests: failure". The push runs on the same SHAs passed. This is an infrastructure flake. Re-run.
- `pr/59` (run 48462323718, push): "Linux (vet, build, test)" was CANCELLED and the aggregate failed. The pull_request run passed. Re-run.
- `pr/67` (runs 48567612019 and 48567589994): `go test` passed under the gate, but `go vet -tags guionly ./...` failed with `.\event_delete_test.go:9:7: undefined: openEngineStore`. `openEngineStore` lives in `store_engine_test.go`, which is `//go:build !guionly`. The new test file has no build tag. This is a real defect.

---

## Per-PR detail

Gathered by a helper from the PR heads and `gh pr view`/`gh pr checks` (read-only), checked by the lead auditor against the local test results above. Where the helper's provisional recommendation differs from the table above, the table is final.

### #45 Make, copy and prove a key before anything is encrypted with it

- Not a draft. Base `main`, head `feat/key-ready` @ `1e9cb14`, 5 commits ahead, 0 behind.
- Diff: 35 files, +2685/−117. Go code about +1090, Go tests about +1276, CI (ci.yml, gate script and its new tests), ui/index.html (+187), README, KNOWN_ISSUES, handbook.
- **What it changes.** A key becomes "ready" only when it is in every keystore and one offline copy (printout, plain-text file, or password-manager note) has been proven by typing or pasting it back (`pr/45:keys_ready.go:3-16,174-184`). Builds stop making a key per package and use one shared "current key", with an optional per-package key (`keys_ready.go:11-16`). A build with no ready key refuses with 409 before any job starts. The Keys page gets Create key, offline-copy, and Prove dialogs. Key sheets get numbered lines (`L02/03`), so missing lines are named, which fixes #60's High. Adopted packages can never be built, encrypted, re-written, or written over (`adopted_guard.go`). App-state restore takes the keystore lock and merges keystores. The hand check no longer puts the passphrase on the command line, which fixes #60's Medium. The CI gate counts a skipped subtest of a must-pass test as not passed, and two must-pass tests are added (`scripts/ci/go-known-failures.mjs`).
- **CI:** all 12 job entries pass (6 jobs × push and pull_request). Mergeable: MERGEABLE/CLEAN.
- **Overlaps:** a real textual conflict with #66 (3 files). Merges clean with #65, #67, #68, #69, #70.
- **Ruling conflicts and points for Nathan:**
  1. Vision §4 Keys says "Several copies are required (Nov 25)". On #45, the first proof alone makes the key ready (`pr/45:keys_ready.go:180-183`; `ProvenAt` is set on the first proof at `:580-583`). The handbook says "Make at least one of these, and as many as you like" (`pr/45:docs/handbook/02-set-up-safely.md:62`). Nov 25 also calls for a Bitwarden import step. The password-manager note is vendor-neutral and was "not pasted into Bitwarden" (PR body).
  2. One shared key for every package (`keys_ready.go:11-16`, handbook `:76`) replaces per-build keys. Per-copy key records (D88/D110) stay. The change in policy is not in the ledger and has no dated ruling.
  3. Plain-text key file placement refuses any drive that holds a backup, with no override (`keys_ready.go:457-459`). The vision allows an override with notice. This is stricter, so probably acceptable, but it differs from the ruling.
  4. Comment wording at `keys_ready.go:3` says "safe to depend on". It is a code comment, not UI. Low.
- **New or changed tests:** TestAdopted_NeverEncryptedOrRewritten, TestAdopted_OnlyTheBuildEncrypts, TestAdopted_AnotherPackageNeverWritesOverAnAdoptedCopy, TestUI_AdoptedPackageShowsAdoptedAsFoundAndNoEncrypt, TestAppRestore_KeystoresTakeTheLockAndKeepNewerKeys, TestAppRestore_UnreadableBackupKeystoreNeverReplacesAReadableOne, TestAppRestore_ConflictingKeySecretRefusesBeforeChangingAnything, TestHandRestore_OldPerPackageKeyAndNewSharedKey (subtests "old package with its own key (frozen)", "two new packages with one shared key"), TestKeyReady_NoGetRouteServesTheKey, TestKeyReady_EncryptedBuildRefusesWithNoReadyKey, TestKeyReady_CreateCopyProveBuild, TestKeyReady_ProofNamesMissingAndChangedLines, TestKeyReady_PasswordManagerNote, TestKeyReady_RotationWaitsForProof, TestKeyReady_SeparateKeyForOnePackage, TestKeyReady_TextFilePlacement, TestKeyReady_OldKeysShowNotProven, TestKeyReady_SentinelPassphraseNeverLeaks, TestUI_ProveDialogLeavesNoTypedKeyWhenClosed, TestUI_FirstStartToEncryptedBuildThroughThePage, TestKeySheet_HandChecksKeepThePassphraseOffTheCommandLine, TestKeySheet_MissingMiddleLineFailsAndNamesIt, TestKeySheet_MissingLastLineFailsAndNamesIt, TestKeySheetVerifyRoute_MissingMiddleLine. Edits to existing tests: frozen_fixture_test.go, integration_test.go, key_placement_test.go, paperkey_test.go, payload_naming_test.go, per_copy_review_test.go, per_copy_test.go, private_sidecar_test.go. Node: 6 tests in the new `scripts/ci/go-known-failures.test.mjs`.
- **Provisional rec: hold.** The code is ready, but Nathan has to rule on "several copies" and the shared key. If he wants several copies, it needs a small fix. Merge it before or after #66, then rebase the other.

### #46 Document the shared workflow and decision ledger

- Not a draft. Base `main`, head `obk-p001-ledger` @ `009deeb`, 1 commit.
- Diff: 8 files, +304/−505, docs only. Adds AGENTS.md, DECISIONS.md, RUNLOG.md, handoff/OBK-P001.md, and handoff/TEMPLATE.md. Reduces CLAUDE.md to `@AGENTS.md`. Retires CODEX_HANDOFF.md, which fixes the vision §9 drift. Adds a "Current work" block to STATUS.md.
- **What it changes.** It moves the old CLAUDE.md rules verbatim into AGENTS.md and adds a cloud task workflow (`pr/46:AGENTS.md:48-95`). DECISIONS.md lists D01–D119, distilled from ROADMAP, CONTRIBUTING, KNOWN_ISSUES, and STATUS, plus two "Proposed" items (`:128-131`).
- **CI:** all pass. MERGEABLE/CLEAN.
- **Ruling conflicts:**
  1. `pr/46:AGENTS.md:36` "When CI is green, merge with a merge commit." This is carried over from main's CLAUDE.md:36. `:72-73` adds "For agents, these workflow rules take precedence… Never merge". That leaves a self-contradicting list. Vision §10: agents never merge, and Nathan merges. Drop step 4 or reword it as "Nathan merges".
  2. `pr/46:docs/DECISIONS.md:12` D06 "Prove … at 3 million files and 115 TB". Vision §4 Release path: "the beta publishes a measured size limit and 3M-file support waits for v1.0" (Nov 23). D06 needs that qualifier. #47:14 already treats D06 as a beta gate.
  3. The ledger leaves out locked rulings from vision §4: the typed words "Delete" and "Overwrite" (D42 says only "typed confirmation"); Everyone/Guests refusal and the Users warning; "never say safe to format"; "once private, always private"; "an adopted backup cannot be encrypted"; key readiness needing a typed-back offline copy (D77 lacks it, as `pr/60:docs/review/R03-keys.md:13` notes); several key copies; SHA-256 on media with BLAKE3 internal only; no two-way sync (D35 is close); the beta labeled not v1.0; exFAT in the beta; the Nov 23 "yes to all" beta items; the v1.0 gates (Blu-ray pilot plus LTO drill).
  4. Every row cites a doc, not a dated Nathan ruling. `:3` says "the original fix plan is pending". `pr/46:docs/STATUS.md:8` says "commit FIX_PLAN.md", but the vision calls it OBELISK_FIX_PLAN.md.
  5. Formatting: a blank line at `DECISIONS.md:102` ends the table, so D96–D119 do not render as table rows. D115–D118 (dated 11-24) sit after 11-26 rows.
  6. The AGENTS.md title is "Working rules for Claude sessions" (`:1`), but the file now serves Codex too. Test temp folder `%USERPROFILE%\obelisk-test-tmp` (`:7`) is unchanged from main and consistent with "C: drive and temp folders only".
- **Provisional rec: fix.** Remove the merge step, qualify D06, add the missing rulings with dates, and fix the table break. Then merge.

### #47 Scope: beta-finish

- Not a draft. Head `obk-s01-scope-beta-finish` @ `a97921e`, 10 commits (9 identical "Scope beta-finish" commits plus a formatting fix; squash them). 1 file, +72, docs only (`docs/scope/beta-finish.md`).
- **What it changes.** A spec for the beta remainder: exFAT destinations, guided key import, restore sizing, planned-only package counts, and a "Tested with…" release note with a measured ceiling. Five proposed acceptance tests (`:44-50`).
- **CI:** all pass. CLEAN.
- **Ruling conflicts:** `:14` "D06 requires proof at 3 million files and 115 TB" is framed as a beta requirement, which conflicts with vision §4 (3M waits for v1.0). The rest of `:14` matches the ruling. Q1 `:62` and Q2 `:63` were already decided: exFAT is supported in the beta (Nov 2026), and the beta publishes a measured limit (Nov 23). Guided import (`:21`) is framed as "Choose a key file or enter a recovery key". The Nov 23 ruling is "guided import moves keys out of old app backups", which this does not cover.
- **Open questions:**
  - `:62` "What capability qualifies exFAT for beta?" (mirror-only vs. package and restore proof)
  - `:63` "How much scale to claim?"
  - `:64` "Which import inputs ship first?"
  - `:65` "What to do when restore space is unknown?"
  - `:24` "The current numeric beta limit stays open until measured."
- **Provisional rec: fix.** Reword D06, mark Q1 and Q2 as answered, and align import with "keys out of old app backups".

### #48 Scope: platforms

- Not a draft. Head `obk-s07-scope-platforms` @ `1f538e0`, 9 commits (one per section). 1 file, +84, docs only.
- **What it changes.** Spec for the macOS write guard, a read-only TrueNAS source with ZFS diff and scrub, ntfy alerts, and the parked rclone and TL2000 work (D36). Each capability gets its own readiness check and its own release.
- **CI:** pass. CLEAN.
- **Ruling conflicts:** none found. It keeps hardware separate and ships one capability at a time (`:78`), which matches vision §3.
- **Open questions:**
  - `:18` "Keep both as scope options pending Nathan's ruling" (cloud, TL2000)
  - `:74` Mac support floor
  - `:75` TrueNAS data source (narrow read-only provider vs. privileged ZFS)
  - `:76` Cloud and TL2000 roadmap
  - `:77` ntfy deployment (self-hosted vs. remote)
  - `:78` Release order
- **Provisional rec: merge** as a proposal.

### #49 Scope: shakedown

- Not a draft. Head `obk-s02-scope-shakedown` @ `005083b`, 9 identical commits. 1 file, +72, docs only.
- **What it changes.** A runbook spec for the Blu-ray pilot and the LTO commissioning drill, done on scratch data with a hand restore on a second host. Five proposed tests.
- **CI:** pass. CLEAN.
- **Ruling conflicts:** `:9` "use scratch data… Originals and production media are outside the pilot" and `:62` (fixtures "small public only, or public and private"). Vision §4: the v1.0 Blu-ray pilot is "one real event folder through the full lifecycle, restored by hand from RESTORE.txt". A scratch copy of a real event folder satisfies both. The spec should say so.
- **Open questions:**
  - `:62` Which fixtures qualify the pilot?
  - `:63` Which drives and hosts may be used?
  - `:64` Which tape check permits release? (one tape, every segment, or both)
  - `:65` What should be published? (raw transcripts vs. sanitized evidence)
- **Provisional rec: fix (small).** Name "a copy of one real event folder" as the pilot fixture.

### #50 Scope: drive-intelligence

- Not a draft. Head `obk-s04-scope-drive-intelligence` @ `5a24a83`, 9 commits. 1 file, +64, docs only.
- **What it changes.** Spec for compare-to-reference, an orphan classifier, read-only adoption, the per-drive recovery map (the "puzzle"), and one-way copy-missing that never overwrites (`:19` offers "Leave this file alone" or "Copy under a new name").
- **CI:** pass. CLEAN.
- **Ruling conflicts:** none. It keeps the D40 no-compression rule for payloads (`:13`, `:56`).
- **Open questions:**
  - `:13` "leave the exact portable encoding to Nathan's ruling"
  - `:55` Map refresh on every scan or only on selected targets?
  - `:56` Compressed NAS map format, or uncompressed encrypted JSON?
  - `:57` Credit a unique orphan immediately or after review?
  - `:58` Same-name clash: renamed copy or leave alone?
- **Provisional rec: merge** as a proposal.

### #51 Scope: keys-roadmap

- Not a draft. Head `obk-s06-scope-keys-roadmap` @ `2eb05b3`, 9 commits. 1 file, +64, docs only.
- **What it changes.** A post-beta spec for hardware keys (daily, spare, and offline recovery recipients), password-manager export with a paste-back check, per-copy encryption descriptors, and re-encryption into new copies.
- **CI:** pass. CLEAN.
- **Ruling conflicts:**
  1. Hardware enrollment uses public "recipient fingerprints" (`:17`, `:23`, `:41`). `:57` recommends recording the cipher first and adopting a policy later. Nathan's Dec 2 PQ proposal says "any public-key feature (YubiKey, recipients) must be post-quantum or not ship". That rule is proposed, not ruled, so this is a tension, not a breach.
  2. `:13` and `:55` put the password manager after beta ("optional manual secure-note workflow before any Bitwarden integration"). The Nov 25 ruling includes Bitwarden import as part of the first key's backup. #45 partly delivers this with a vendor-neutral note.
- **Open questions:**
  - `:13` "Hardware enrollment must meet a custody rule Nathan approves"
  - `:54` Separate key pairs on two hardware keys, or one pair on both?
  - `:55` Does a vault copy count as one of the two keystores?
  - `:56` Should a revoked key trigger an automatic rewrite of past media?
  - `:57` Require particular algorithms now, or record evidence first?
  - `:58` Unattended verification when a touch is required?
- **Provisional rec: hold** until the PQ rule is ruled, then fix `:57` to match.

### #52 Scope: space-map

- Not a draft. Head `obk-s05-scope-space-map` @ `d53672c`, 9 commits. 1 file, +65, docs only.
- **What it changes.** Spec for a layered treemap (file type, verified copies, drives, offsite, seen before), Lightroom/XMP favourites, saved dashboards, and CSV/JSON export.
- **CI:** pass. CLEAN.
- **Ruling conflicts:** none. `:13` cites D06 only as a scale target. Favourites are read-only from sidecars (`:52`).
- **Open questions:**
  - `:56` What does "WizTree-fast" promise?
  - `:57` How should Lightroom and XMP favourites conflict?
  - `:58` What does "Seen before" mean across renamed paths?
  - `:59` Does an export contain raw file paths by default?
- **Provisional rec: merge** as a proposal.

### #53 Scope: restore-keystore

- Not a draft. Head `obk-s03-scope-restore-keystore` @ `6d654d2`, 10 commits. 1 file, +74, docs only.
- **What it changes.** Spec for restoring onto a smaller array with a user-chosen reserve, never deleting or moving files (`:21`). Also covers recognizing a put-away keystore drive by stable disk identity, the beta prerequisite in vision §4 (Nov 26).
- **CI:** pass. CLEAN.
- **Ruling conflicts:** none. `:16` correctly asks before relaxing the D78 refusal. Smaller-array restore comes "after" the beta per the vision, and the spec does not claim it for the beta.
- **Open questions:**
  - `:16` Narrow ruling to allow offline placement evidence, "subject to Nathan's decision"
  - `:64` What restore selection ships first?
  - `:65` May a run resume after restart?
  - `:66` What disk evidence warrants offline trust?
  - `:67` Which operation may use the offline check?
- **Provisional rec: merge** as a proposal.

### #54 Scope: resilience

- Not a draft. Head `obk-s08-scope-resilience` @ `27b5af3`, 9 commits. 1 file, +82, docs only.
- **What it changes.** Spec for a read-only ransomware tripwire (baseline, event journal, advisory alerts) and a parked succession bundle (D36).
- **CI:** pass. CLEAN.
- **Ruling conflicts:** none locked. `:73` recommends "Advisory first. Treat any pause as a separate ruling", but the vision §7 wish says "pause on suspicious activity, re-hash recent files, trigger on hash mismatch". Flag it so Nathan chooses.
- **Open questions:**
  - `:19` Succession parked under D36
  - `:72` Trigger thresholds
  - `:73` Notice behaviour (advisory or optional pause)
  - `:74` Succession status (park or pilot)
  - `:75` Proof scope (sample or full-media)
  - `:76` Trust transfer (digest or signature)
- **Provisional rec: merge** as a proposal.

### #55 Review: restore and integrity (R01)

- Not a draft. Head `obk-r01-review-restore` @ `a8d1baa`, 6 commits. 1 file, +87, docs only. Status COMPLETE.
- **What it changes.** Inventories media artifacts. Records a stock-tool restore in system temp: par2 verify, a one-byte repair, gpg decrypt, and tar extract, then diff, all exit 0 (`:25-42`). Grades the D-rules and lists findings.
- **CI:** pass. CLEAN.
- **High and Medium findings to check:**
  - M1 `:66`: a copy with missing recovery data (PAR2 volumes) can still get verification credit. Sidecar hashes omit PAR2, and optical and flat Verify skip sidecars. Code: `writer.go:596`, `per_copy.go:27`, `burner.go:270`.
  - M2 `:67`: restore starts without a space estimate for the destination. `writer.go:847–929`.
  - M3 `:68`: there is no whole-set re-verification for spanned sets (tape prerequisite, issue #38). `span.go:303–323`.
  - M (D03) `:55`: stock Windows tar cannot extract all Unicode names. `tarpkg.go:74`, `hand_restore_test.go:103`.
  - M (D41) `:58`: the generic runbook omits span gathering and lists BLAKE3 as an alternative on media. That conflicts with "SHA-256 is the hash on media" (vision §4). `docs/RESTORE_RUNBOOK.md:44,78`.
  - M follow-up `:86`: a parity-only volume can exceed the custom target size (512,380 B vs. a 262,144 B target). `pipeline.go:879–892`, `span.go:84–97`. #65 adds a write-time free-space check but leaves the planner unchanged, so this is only partly fixed.
- **Provisional rec: merge** as a record.

### #56 Review: catalog and scale (R04), draft

- **Draft.** Head `obk-r04-review-catalog` @ `71abb88`, 11 commits. 1 file, +524, docs only. Status "IN PROGRESS" (`:1`).
- **What it changes.** Store transaction boundaries, 1M-file measurements with 3M projections (`:31-37`), frozen fixture checks, scratch process-kill checkpoints, and an index of 317 Store methods.
- **CI:** push run failed (Linux test and aggregate) because of the apt `par2` flake; pull_request run ✓ (corrected in step 9). BLOCKED.
- **High and Medium findings to check:**
  - M `:19`: SQLite commits sibling units when one metadata unit fails. `catalogdb_store.go:241–297`.
  - M `:21`: JSON job publication has a crash window between catalog.json and jobs.json. `store_jobs.go:73–96`.
  - M `:23`: confirmed retention loss. After a refused replacement, SQLite durably deleted the old comparison. `store_drives.go:235–275,400–428`, `catalogdb_store.go:240–305`. A scratch probe confirms it (`:90`).
  - M `:25`: a refused DeleteEvent can later publish without clearing assignments. `store.go:3196–3221`, `catalogdb_files.go:467–472`. **#67 fixes this.**
  - M `:43`: per-release historical JSON fixture coverage is incomplete.
  - M `:12` (D06): 3M files and 115 TB not measured.
  - NOT DONE `:57`, `:59`.
- **Provisional rec: hold.** Finish it, re-run CI, then merge as a record.

### #57 Scope: product-launch

- Not a draft. Head `obk-s09-scope-product-launch` @ `6cd2f07`, 9 commits. 1 file, +78, docs only.
- **What it changes.** Spec for the obeliskarchive.net site, the download page, a copies-only quick start, a restore-without-Obelisk page, funding options, and an r/DataHoarder draft.
- **CI:** pass. CLEAN.
- **Ruling conflicts:**
  1. `:29` drafts "Obelisk beta: testing long-term backup and restore on copies" for r/DataHoarder. `:70` recommends "a bounded invitation after beta evidence". Vision §4: "Announcements wait for a real restore drill", and the launch post is built on the 83 MB/s and fake-hash story with the tape drill as proof.
  2. `:72` treats release authenticity as an open question. Vision §4 already rules "releases signed by the GitHub workflow with no key held by a person". #61 shows that is not implemented yet.
  3. `:69` asks about domain ownership. The vision names obeliskarchive.net as the domain.
- **Open questions:**
  - `:18` Paid edition, donations, domain ownership, and message timing need Nathan's approval
  - `:68` Funding model
  - `:69` Domain ownership
  - `:70` Announcement timing
  - `:71` Support surface
  - `:72` Release authenticity
- **Provisional rec: fix.** Tie the post to the v1.0 drill, mark signing as ruled, and record the domain.

### #58 Review: security surface (R05), draft

- **Draft.** Head `obk-r05-review-security` @ `4f2a6ac`, 6 commits. 1 file, +278, docs only. "IN PROGRESS".
- **What it changes.** Route inventory (226 patterns, `:16` — main registers 189 unique patterns; the difference is probably the `/api/archives` and `/api/packages` aliases, `main.go:696-701`, table up to `:249`), local server checks, child-process wrappers, regression links, and a govulncheck run.
- **CI:** pass. CLEAN.
- **High and Medium findings to check:**
  - High `:276`: toolchain update. govulncheck flagged 13 standard-library advisories in Go 1.27.0 (fixed in 1.27.2–1.27.4). Main pins `toolchain go1.27.0` (`go.mod:9`), which confirms the premise.
  - M `:270`: no CI scenario with a separate OS account for the owner re-entry and authorization boundary.
  - NOT DONE `:278`: per-handler classification of the action and check routes.
- **Provisional rec: hold** (finish it). Act on the toolchain bump in its own PR.

### #59 Review: safety and deletion (R02)

- Not a draft. Head `obk-r02-review-safety` @ `a6f0b6c`, 5 commits. 1 file, +243, docs only. COMPLETE.
- **What it changes.** Inventories file-mutation call sites (`:18-181`). Runs mutation probes on the removal and source rules (`:183-189`). Covers Windows ACL grants (`:193`, which matches the Everyone/Guests and Users rulings), mirror keep-old, timestamped exports, the destructive gate, and alias coverage.
- **CI:** push run had a cancelled Linux test job and a failed aggregate; pull_request run ✓. BLOCKED.
- **High and Medium findings to check:**
  - M `:217-225`: write-capable opens go beyond the static guard's symbol list (`removal_rule_test.go:140`). Proposed test TestWritableFileOpensRequireOwnership. It found no unguarded write.
  - No Highs. The others are Low (`:14-16`, `:227`).
- **Provisional rec: merge** after a CI re-run.

### #60 Review: keys and encryption (R03)

- Not a draft. Head `obk-r03-review-keys` @ `370470e`, 5 commits. 1 file, +132, docs only.
- **CI:** pass. CLEAN.
- **High and Medium findings to check:**
  - High `:90-97`: an incomplete paper copy (one line omitted) passes `/api/keysheet/verify` when there is no reference or an unknown one. #45 fixes this (TestKeySheet_MissingMiddleLineFailsAndNamesIt, TestKeySheetVerifyRoute_MissingMiddleLine).
  - High `:99-105` (also `:13`): offline proof is absent from the build lifecycle, and the Keys page cannot create a first key. #45 fixes this. `:13` notes the offline-proof rule is not a ledger row, which feeds #46 fix 3.
  - M `:107-111`: the manual fingerprint line puts the secret on the command line (`paperkey.go:129–132`). #45 fixes this.
  - M `:113-118` (also `:14`): the in-use keystore check can fall back to volume identity, which cannot prove physical separation. `key_placement.go:91–133`.
  - M `:18` (D98): secret handling partly traced. `gpgpin.go:49–103`, `recoverykit.go:164–204`.
- **Provisional rec: merge** as a record. Cross-check the fixes once #45 lands.

### #61 Review: build and release (R07), draft

- **Draft.** Head `obk-r07-review-build` @ `921f582`, 5 commits. 1 file, +86, docs only. "IN PROGRESS".
- **CI:** pass. CLEAN.
- **High and Medium findings to check:**
  - High `:12`, `:69-73`: an unfinished `go test -json` stream passes the known-failure gate. The gate drops non-terminal events (`scripts/ci/go-known-failures.mjs:30–34` on main). Windows ignores the go exit code (`ci.yml:258`, `:423`). **#66 fixes this.**
  - M `:10` (D11): no CLI version command. `main.go:37,59,706`.
  - M `:13`, `:77-81` (D67): no artifact signatures or attestations on release downloads or the image (`release.yml:76`). This contradicts vision §4 "releases signed by the GitHub workflow". Record it as drift.
  - `:63`: the race job and the scale checks run only on the default engine. The JSON race suite never runs.
- **Provisional rec: hold** (finish it).

### #62 Review: tests and docs (R08), draft

- **Draft.** Head `obk-r08-review-tests` @ `db27b86`, 7 commits. 1 file, +434, docs only. "IN PROGRESS".
- **What it changes.** Coverage attempts. All six cloud runs stopped at a nil dereference in TestDestAuth_SidecarAndCleanupObeyAuthority after the overlay refusal (`:15`), which is a test-robustness bug worth its own fix. Also mutation sensitivity (`:387-395`), weak tests (`:397-399`), and documentation-vs-code findings.
- **CI:** pass. CLEAN.
- **High and Medium findings to check:**
  - High `:414`: handbook `08-getting-files-back.md:145` treats the adoption hash as proof of integrity, but adoption sets the first baseline (`adopt.go:283,328`).
  - High `:415`: README `:497` says the tape campaign checks everything on one tape, and STATUS `:20` implies whole-set span checks. Segments are not re-checked (`writer.go:686`, `span.go:326`).
  - High `:423`: handbook `11-keeping-a-backup-current.md:32` says retry checks what reached the drive. It uses copy records without re-reading or checking verification status (`incremental.go:90`).
  - M `:416`: README `:22` intro is out of date about restore and encryption.
  - M `:417`: README `:980` and handbook `00:52` say "no delete" or "never deletes user data", but kept-version and output removal exist (`ui/index.html:3153`).
  - M `:418`: handbook `02:48` setup wording (#45 rewrites this section).
  - M `:419`: handbook `06:116` promises an inventory file on adopted drives, and none is written (`dock.go:553`).
  - M `:420`: handbook `08:151` says each medium carries a catalog snapshot, but it is only an optional seal sidecar (`finalize.go:388`).
  - M `:421`: handbook `12:80` says settings return automatically (`appbackup.go:633`).
  - M `:422`: KNOWN_ISSUES `:73` on rebuild and parity placement is stale (`pipeline.go:1230`, `span.go:81`).
  - M `:424`: handbook `08:17` empty-folder rule vs. `restore_guard.go:227`.
  - M `:425`: handbook `12:76` "newer build always refused" vs. the schema-number check (`appbackup.go:457`).
  - M `:9`, `:10`, `:11`: D38 coverage, D61 fixture inventory, D118 broad claims.
- **Provisional rec: hold** (finish it). The docs findings feed the audit directly.

### #63 Review: wording and UX (R06)

- Not a draft. Head `obk-r06-review-wording` @ `06797a0`, 6 commits. 1 file, +253, docs only. COMPLETE.
- **What it changes.** Searches for format, erase, and reuse verdicts and finds none (`:7`, `:24`). Reviews risk dialogs (`:28-33`), compares counts across screens (`:35-49`), counts planned-only packages (`:51-53`), and runs prose lint (`:55-59`).
- **CI:** pass. CLEAN.
- **High and Medium findings to check (no High, `:63`):**
  - M1 `:65`: "Medium verified ✓" shows when bytes match but no copy is credited (`writer.go:628,653`; `ui/index.html:2385,2399`). **#68 fixes this.**
  - M2 `:66`: Home, Packages, Dock, and Card Check give valid but conflicting protection signals (`home.go:266`, `dock.go:921`, `ui/index.html:1540,2247`).
  - M3 `:67`: one key-placement title covers same-drive, offline, and unknown cases (`key_placement.go:55`, `ui/index.html:2370`).
  - M4 `:68`: "Safe to email" on the structure export (`ui/index.html:1550`, `exports.go:44`). This is the same pattern as the banned "safe to format" (vision §4 Words).
  - Lows include U+2715 instead of U+2717 (`ui/index.html:3705`), "Vault" labels, and the README "archive the originals" verb (`README.md:756`), which conflicts with "Retire, never archive as a verb".
- **Provisional rec: merge** as a record.

### #64 Scope: product roadmap and media qualification

- Not a draft. Head `obk-s10-scope-product-plan` @ `f2d1e97`, 6 commits. 1 file, +107, docs only (`docs/scope/product-plan.md`). Owner sign-off is required on every claim below.
- **What it changes.** Maps a "handwritten plan" to code and scopes (`:11-31`). Marks four sections "Confirmed". Proposes a first delivery slice for tape, HDD, and SSD write and verify with a RAM ring and two proofs for "Verified against source" (`:83-99`). Gives an implementation order (`:101-107`).
- **CI:** pass. CLEAN.
- **Ruling conflicts:**
  1. `:33` "Confirmed — full catalog on each synced drive", `:35` "Nathan confirmed on 2026-12-10…", and `:41` "Confirmed — reconcile changes when a drive reconnects". Vision §9: Nathan must confirm these.
  2. `:52` "Confirmed — find, retrieve and offload files across drives" and `:69` "Confirmed — encryption, YubiKey support and post-quantum protection". Neither is in the vision as ruled. PQ is "Proposed, not yet ruled" (vision §4 Keys).
  3. `:13` and `:107` list a year-in-review report. Vision §9 says it belongs to **Cue**, a separate project, so it is out of scope here.
  4. `:58` "Free up array space… a separately confirmed removal" removes **source** data after offload. Vision §4: "The tool never modifies source data". This is a doctrine breach no matter how well it is gated.
  5. `:45-46`, `:60` reconcile with "choose a direction for copying missing files". This sits close to "No true two-way sync, ever". It needs a statement that each operation is one-way.
  6. `:73` "A classical-only token credential may unlock access to a post-quantum workflow" conflicts with the proposed PQ rule. `:79` adds WebAuthn passkeys, which no ruling or wish mentions.
  7. `:7` Release promise "HDD, SSD and supported tape drives" leaves out Blu-ray and the beta's Windows and local-drive label (vision §4).
- No questions section. Decision items appear inline: `:58` "Proposed default: require at least two verified copies…", `:104` "Decide whether warnings alone or a user-selected policy can block a job", and `:107` "Decide whether the selected tape scope is LTFS first…".
- **Provisional rec: close.** Re-file it as a proposal with no "Confirmed" labels, no Cue item, and no source removal.

### #65 Check capacity before writing spanned media

- Not a draft. Head `obk-p003-span-capacity` @ `f5b6243`, 1 commit. 3 files, +77/−3: Go code (`span.go`, `pipeline.go`) and a test.
- **What it changes.** Adds `checkSpanFreeSpace` (`pr/65:span.go:410-443`), called in `spanWriteNext` before the first write of a segment (`span.go:206-208`). It counts the segment bytes, the required sidecars, the staged PAR2 set when it travels with that segment, and the copy ID. The spanned RESTORE.txt heading now gives total media and the body says "data volumes" (`pipeline.go:2021-2023`), which fixes R01's Low at `pr/55:...:87`.
- **CI:** pass. CLEAN.
- **Notes:**
  - It fails open when free space cannot be read (`span.go:413`, "let I/O report an unknown capacity"). This matches `writer.go:408`.
  - The planner is unchanged, so R01's parity-only over-target finding (`pr/55:...:86`) is still open at plan time.
  - Frozen fixtures that say "tapes/drives" (`testdata/frozen/*/FROZEN-SPANNED/RESTORE.txt`) are correctly left unedited.
- **New tests:** TestSpanFreeSpaceIncludesParityAndSidecars, TestSpannedRestoreNoteCountsDedicatedParityMedium (in `span_set_test.go`).
- **Provisional rec: merge.** Track the planner half separately.

### #66 Reject incomplete Go test results in CI

- Not a draft. Head `obk-p004-test-stream-gate` @ `564ded0`, 1 commit. 3 files, +93/−7: CI only (ci.yml, the gate script, and a new Node test file).
- **What it changes.** The gate now tracks packages and tests that started but never finished, build-fail events, and a stream with no terminal package result. Any of these fails the gate (`pr/66:scripts/ci/go-known-failures.mjs:33-55,75-80`). ci.yml runs the new Node tests (`:139`). This fixes #61's High.
- **CI:** pull_request run failed on the apt `par2` flake; push run ✓. BLOCKED.
- **Overlaps:** **real conflict with #45** in all three files. Both add `go-known-failures.test.mjs`, and both edit the same ci.yml step and gate header. Their changes do different things: #45 handles subtest skips and adds must-pass tests, #66 handles stream completeness. Both need to land.
- **New tests (Node):** "accepts a completed package and test stream", "rejects a stream with no package result", "rejects a package result with a test still running", "rejects build failures reported outside the test event stream".
- **Provisional rec: merge** after a CI re-run. Whichever of #45 and #66 lands second must combine both.

### #67 Preserve events when assignment clearing fails

- Not a draft. Head `obk-p005-event-delete-safety` @ `f3beedd`, 1 commit. 2 files, +69/−6: Go code (`store.go`) and a new test.
- **What it changes.** `DeleteEvent` now clears file assignments in the backend *before* removing the event header from memory. A refused clear therefore leaves the event intact, and a later flush cannot publish a half-done delete (`pr/67:store.go:3202-3209`). This fixes #56's Medium at `pr/56:docs/review/R04-catalog.md:25`.
- **CI:** **real failure.** Windows "test with known-failure gate, guionly build and vet" fails at `go vet -tags guionly`: `event_delete_test.go:9:7: undefined: openEngineStore`. `openEngineStore` is in `store_engine_test.go` behind `//go:build !guionly`. BLOCKED.
- **New tests:** TestDeleteEventPreservesEventWhenClearingAssignmentsFails (SQLite only; JSON has no equivalent branch, per `pr/56:...:80`).
- **Provisional rec: fix.** Add `//go:build !guionly` to `event_delete_test.go`. Then merge.

### #68 Distinguish verified copies from matching bytes

- Not a draft. Head `obk-p006-copy-verification-message` @ `1ae7972`, 1 commit. 2 files, +35/−2: UI and a Go-driven Node UI harness test.
- **What it changes.** A new `showCopyVerification` (`pr/68:ui/index.html:2398-2403`) is used by both the direct Verify and the "Verify it" paths. It shows "Medium verified ✓" only when `credited>0`. Otherwise it shows "Bytes match. No backup copy was credited." plus the server's `not_credited` reason, or "Verify failed…". This fixes #63's M1 and matches D02 and D100.
- **CI:** pass. CLEAN.
- **New tests:** TestVerifyCopyUIReportsAnUncreditedMatch (`verify_copy_ui_test.go`; skips when node is missing).
- **Provisional rec: merge.**

### #69 Recover a portable catalog on a clean machine

- Not a draft. Head `obk-p007-recover-portable-catalog` @ `279dd0a`, 1 commit. 4 files, +193: Go code, a test, and the runbook.
- **What it changes.** Adds the CLI subcommand `obelisk recover-catalog -from <json> -sha256 <digest> -data <new folder>` (`pr/69:main.go:60-66`, `catalog_recover.go:17-83`). It checks the file's SHA-256 against the recorded digest, the schema range, and the JSON keys. Then it creates a *new* data folder (`os.Mkdir` fails if the folder exists), takes the data-dir lock, publishes `catalog.json` without replacing anything (`publishAbsent`), and syncs the folder. The runbook gains a "Recovering the catalog on a clean machine" section (`docs/RESTORE_RUNBOOK.md:86-101`).
- **CI:** pass. CLEAN.
- **Questions for the lead auditor:**
  - The new data folder is not passed through the destination, ACL, or locality checks before `catalog.json` is written (`catalog_recover.go:61-80`). Confirm whether a later `-data … -init-config` start applies the Everyone/Guests and locality checks. **Answered in step 9:** locality yes (`catalogdb_fs_windows.go:14-45`), rights no (no ACL check in `dataowner.go` or at startup).
  - Exit codes (1 on error, 0 on success or `-h`) are not documented. Vision §3 says "Every command documented, with exit codes".
- **New tests:** TestRecoverPortableCatalogAcrossEngines, TestRecoverPortableCatalogRejectsBeforeCreatingFolder (`catalog_recover_test.go`).
- **Provisional rec: merge.** Document the exit codes.

### #70 Automate the clean-machine catalog recovery drill

- Not a draft. **Base `obk-p007-recover-portable-catalog` (#69)**, head `obk-p008-automate-catalog-recovery` @ `58ed17e`, 2 commits ahead of main (includes #69's `279dd0a`). Its own diff over #69 is 1 file, +65/−1 (`config_init_cli_test.go`). Against main: 5 files, +258/−1.
- **What it changes.** Extends the real-binary lifecycle test. It runs `recover-catalog` and checks that a bad digest is refused without creating the folder, that an existing folder is refused, and that the bytes match exactly. Then it starts the server on the recovered folder and checks that `/api/archives` returns the archive (`pr/70:config_init_cli_test.go:265-324`). It uses the existing fixture token `cli-fixture-secret`, a test value.
- **CI:** pass. CLEAN.
- **Changed tests:** TestConfigInitCLI_Lifecycle (new recovery stage; the `run` helper takes extra readiness checks).
- **Provisional rec: merge after #69.** Corrected in step 9: GitHub will not retarget it, because branches are not deleted on merge; retarget by hand.

---

## Second review (step 9)

**Raised by: independent Claude subagent (step 9)**, the same fresh agent that reviewed the other four files, given the same instruction. It confirmed the "Tests here" column against `prs.log`, the counts, the drafts, the only conflict (#45 × #66) and the #67 diagnosis. Points and responses:

1. **Raised:** #70 will not be retargeted to main when #69 merges (`delete_branch_on_merge=false`; base `obk-p007-recover-portable-catalog`). **Response:** agreed and checked with `gh`; recommendation changed to "merge after #69, retargeted by hand".
2. **Raised:** #69's folder is not owner-only on Windows, and the recovered catalog does bring sources back, unchecked. **Response:** agreed; #69 changed from Merge to Fix, matching HAZARDS.md (Medium).
3. **Raised:** the #69 question for the lead auditor was left open. **Response:** agreed and answered: locality yes, rights no.
4. **Raised:** #63's "Safe to email" is more than wording: Structure Exports say it and list private names; the Dec 11 ruling is not in the rulings file. **Response:** agreed; row updated, tied to K2. The ruling was given by Nathan in chat on 2026-12-11 and is recorded in SUMMARY.md.
5. **Raised:** #56's push and pull_request runs were swapped. **Response:** agreed and fixed.
6. **Raised:** #66's and #45's own Node tests were never run here. **Response:** agreed; run in step 9: #66 4 pass, 0 fail; #45 6 pass, 0 fail.
7. **Raised:** the docs-claim tests prove nothing about 18 of the 19 docs PRs. **Response:** agreed; each row now says so.
8. **Raised:** Linux, race and the JSON engine were not run per PR. **Response:** agreed; stated.
9. **Raised:** merge recommendations are not conditional on the review vision §10 asks for. **Response:** agreed; the merge order now says so.
10. **Raised:** #65's follow-ups omit two HAZARDS points. **Response:** agreed; added.
11. **Raised:** #45's hold list should spell out `/reveal` and the pasted proof. **Response:** agreed; added.
12. **Raised:** off-by-one citations in #65 and #67. **Response:** agreed; #65 fixed; #67's range already contains the change.
13. **Raised:** #58's 226 patterns vs 189. **Response:** agreed; note added (aliases).

