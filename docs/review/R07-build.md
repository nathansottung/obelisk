Status: IN PROGRESS

# Build, CI and release review


Reviewed main at `dd271ca66b47b0b0284de2241aa24b193dcd2274`. The decision ledger and run instructions came from `obk-p001-ledger` at `009deeb`, separate from the review branch base. No code or workflow files changed.

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D11 | partly | Six release targets built; native server reports injected version | Roadmap version command | CLI lacks a dedicated version path. Version is set by the linker and surfaced in the startup log and health response. | Medium | main.go:37, main.go:59, main.go:706 |
| D37, D115, D117 | yes | CI validates Go version and builds six CGO-disabled targets | Contributing build and check | Regular release binaries use CGO disabled. The separate race test needs CGO enabled. | — | go.mod:3, .github/workflows/ci.yml:26, .github/workflows/ci.yml:58, .github/workflows/ci.yml:141 |
| D38 | partly | Linux and Windows run the catalog database and JSON suites. Truncated-stream probe exits 0. | Workflow and contributor guidance | An interrupted test stream can pass. The race job and dedicated scale checks cover only the default engine. | High | .github/workflows/ci.yml:67, .github/workflows/ci.yml:97, .github/workflows/ci.yml:141, .github/workflows/ci.yml:163, .github/workflows/ci.yml:327 |
| D67 | partly | Six two-folder comparisons matched | Contributing release steps | Release upload includes binary ZIPs, source archive and checksums. Downloads and the container lack artifact signatures. | Medium | .github/workflows/release.yml:76 |
| D109 | yes | Linux aggregate job runs even after failure or cancellation. Windows test jobs allow 60 minutes. | Workflow comments | Could verify the repository rule comment but branch-protection API access returned HTTP 403. | — | .github/workflows/ci.yml:151, .github/workflows/ci.yml:166, .github/workflows/ci.yml:330 |

## Step 1. Release builds

All six builds succeeded with Go 1.27.0 from a scratch copy of the pinned commit, using the same embedded source-archive preparation as release CI, plus its `-trimpath`, `CGO_ENABLED=0` and `-ldflags "-s -w -X main.appVersion=v0.0.0-review.7"` settings. All artifacts contain the injected version string and their Go build metadata reports CGO disabled and the requested architecture. Runtime verification ran on Linux AMD64. An authenticated loopback GET to `/api/health` returned `{"ok":true,"schema_version":9,"version":"v0.0.0-review.7"}`, and the server was stopped. Foreign target version evidence is static. **NOT DONE:** The non-native runtime version probes need their target platforms or an equivalent runner.

| Target | Format | Version evidence |
| --- | --- | --- |
| Linux AMD64 | ELF x86-64, static | Startup and health response |
| Linux ARM64 | ELF AArch64, static | Embedded string |
| Windows AMD64 | PE32+ x86-64 | Embedded string |
| Windows ARM64 | PE32+ ARM64 | Embedded string |
| macOS AMD64 | Mach-O x86-64 | Embedded string |
| macOS ARM64 | Mach-O ARM64 | Embedded string |

No `version` command dispatch exists in the current CLI. See [main.go:59](../../main.go#L59). The Roadmap requirement remains open.

## Step 2. Reproducibility

Both source archives made by `git archive` were identical. Linux AMD64 from two separate folders matched byte for byte at SHA-256 `daf2cb9a5dd3918abc3531baa23e0dac0bc2204610fc68afd3915aa3a06224bb`. The other five platform pairs matched too.

| Target | SHA-256 (same in each build folder) |
| --- | --- |
| darwin-amd64 | `7f1f79055b4d70e663b0a614b80cb0f7b3c0ab510665d7cc351bb205efa87b4a` |
| darwin-arm64 | `7c4279a0683e52761fa5a742fb61db821a35a92c7eedea15bed826b3c3a82fd8` |
| linux-amd64 | `daf2cb9a5dd3918abc3531baa23e0dac0bc2204610fc68afd3915aa3a06224bb` |
| linux-arm64 | `23c325f198c19f4db194dff8d2e4e774cedb5a1833501c65a311b13dbf064434` |
| windows-amd64 | `74a853e2d5d1456ea38afa19f7ec4b6aafdce8e2344bbb9568673660454bc7c4` |
| windows-arm64 | `855ad328bad7c65ded4939ce6ca1bd9eac5c2c1bfa50ec596b74032df12a13e9` |

A controlled packaging check kept all four Linux ZIP input files byte-identical and set their timestamps one minute apart. Using the same `zip -q -r` form as release CI produced different archive hashes. Entry CRCs, compressed sizes and extracted content all matched. ZIP timestamps and extra fields changed. See [.github/workflows/release.yml:95](../../.github/workflows/release.yml#L95).

## Step 3. Workflow jobs and gaps

| Workflow | Job | Timeout | What it proves |
| --- | --- | --- | --- |
| CI | Linux (vet, build, test) | 45 min job, 30 min per Go suite | Vet, build, six-target cross-compilation, both catalog engines, destination boundaries, hand restore via GNU tar, tree expansion budget and database 1M scale proof. Prose lint is advisory. |
| CI | Linux (race detector) | 70 min job, 50 min Go | Race run and slow-test report with the default catalog engine. |
| CI | Linux (vet, build, test, race) | 5 min | Requires both Linux jobs to report success and runs regardless of their outcome. Workflow identifies it as branch-protected. |
| CI | Windows (test with known-failure gate, guionly build and vet) | 60 min job, 50 min Go | JSON engine, pinned native restore tools, System32 bsdtar round trip, mounted exFAT mirror history case, Windows GUI-only build and vet. |
| CI | Windows (catalog database engine, known-failure gate) | 60 min job, 50 min Go | SQLite engine with System32 tar and the same Windows failure gate. |
| CI | Node suites (gui-preview, Windows) | 30 min | GUI preview lifecycle, fixture generation and Node suites. |
| Release | CI on the tagged commit | Delegated to CI | Gates all release publishing on the same CI suite. |
| Release | Classify tag | 5 min | Normal release vs prerelease rules, refuses malformed version tags. |
| Release | release | 30 min | Builds six targets after CI and tag validation, archives releases and hashes uploads. |
| Release | image | 60 min | Publishes Linux AMD64 and ARM64 image to GHCR after CI and tag validation. |

The Workflow explicitly states the Linux aggregate is required. The installed GitHub integration could not read the full branch-protection check list, so required Windows/Node statuses could not be confirmed from live settings.

The workflows cross-build macOS but run no tests on it. The normal Go matrix never enables the JSON race suite. `TestCatalogScale`, `TestCatalogDBEngineScale` and `TestDriveCompareScale1M` require `OBELISK_SCALE` but are outside the one CI scale selector. `TestCatalogEngineScale1M` runs only with its default SQLite engine because CI never sets `OBELISK_SCALE_ENGINE=json`. The second-local-account case explicitly requires root on Linux and is not configured in CI. An automated 3M-file/115 TB physical media drill is outside the checked-in workflow.

## Step 4. Known-failure gate

The allowlist at `scripts/ci/go-known-failures.mjs:14` is empty, so there are no current issue links to check. The comment requires a tracked gap for future entries. The array has no structured issue-link validation.

### High. An unfinished stream can pass the gate

A synthetic JSONL stream supplied a package start, all seven must-pass results, then a run event for a final test with no terminal event for either that test or the package. The checked-in gate returned exit 0 and printed `packages: none reported` and `Gate passed`. The same probe with a must-pass result removed returned exit 1. The gate discards all nonterminal events at lines 30–34, so an unfinished log can look green once the required tests have passed. The Windows workflows deliberately ignore the original process exit as the final check at `.github/workflows/ci.yml:258` and `:423`.

A regression test should feed a complete passing stream and a copy ending after a final test starts. It should expect success only for the complete stream and require explicit terminal package records.

## Step 5. Release authenticity and checksums

### Medium. Release downloads and image have no artifact signature

The upload step uses the GitHub release token and the image push uses the job’s `GITHUB_TOKEN`. The workflow has no signing step, OIDC permissions or artifact-attestation step. Thus the same publishing account can replace binaries and their checksums without leaving an independently verifiable signature. `SHA-256SUMS.txt` includes every file uploaded by the ZIP and source-tarball globs. The checksum file does not hash itself. The image is a separate artifact from those downloads.

A release dry-run should inventory source and binary downloads, fail on a missing checksum, and independently verify keyless signatures or attestations for the checksum manifest and the published container digest. No release or tag was created.

## Remaining work

- **NOT DONE:** Runtime version reporting on the five non-native binaries. The static linkage evidence and bitwise comparisons are complete.
- The Linux aggregate’s required-check designation is documented by the workflow. The live branch-protection API returned HTTP 403, so the complete repository rule list was not verified.
