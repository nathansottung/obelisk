# Build, CI and release review

Status: IN PROGRESS

Reviewed main at `dd271ca66b47b0b0284de2241aa24b193dcd2274`. The decision ledger and run instructions came from `obk-p001-ledger` at `009deeb`, separate from the review branch base. No code or workflow files changed.

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D11 | partly | Release-version build matrix in progress | Roadmap version command | CLI lacks a dedicated version path. Version is set by the linker and surfaced in the startup log and health response. | Medium | main.go:37, main.go:59, main.go:706 |
| D37, D115, D117 | yes | CI validates Go version and builds six CGO-disabled targets | Contributing build and check | Regular release binaries use CGO disabled. The separate race test needs CGO enabled. | — | go.mod:3, .github/workflows/ci.yml:26, .github/workflows/ci.yml:58, .github/workflows/ci.yml:141 |
| D38 | partly | Linux and Windows run the catalog database and JSON suites. Gate probe pending. | Workflow and contributor guidance | The race job covers the default engine. Dedicated Linux scale checks cover the catalog database. | Medium | .github/workflows/ci.yml:67, .github/workflows/ci.yml:97, .github/workflows/ci.yml:141, .github/workflows/ci.yml:163, .github/workflows/ci.yml:327 |
| D67 | partly | Release-flag reproducibility check in progress | Contributing release steps | Release upload includes binary ZIPs, source archive and checksums. Signing review pending. | Medium | .github/workflows/release.yml:76 |
| D109 | yes | Linux aggregate job runs even after failure or cancellation. Windows test jobs allow 60 minutes. | Workflow comments | Could verify the repository rule comment but branch-protection API access returned HTTP 403. | — | .github/workflows/ci.yml:151, .github/workflows/ci.yml:166, .github/workflows/ci.yml:330 |

## Step 1 and 2. Release builds and reproducibility

In progress. Builds use two scratch clones of the same commit, the release script’s source-archive input, `-trimpath`, `CGO_ENABLED=0` and `-ldflags "-s -w -X main.appVersion=v0.0.0-review.7"`. Bitwise comparison uses the native Linux AMD64 artifact from both directories.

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
