# Defensive review of the security surface

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #58](https://github.com/nathansottung/obelisk/pull/58).
> - **State today (checked 2026-12-21, main at `21338fd`):** the toolchain finding is closed. One coverage gap remains. This review does not cover everything. Other security findings are open and are with the owner until they are fixed.
> - **Overruled or superseded:** the Go vulnerability scan was against Go 1.27.0; main now builds with Go 1.27.5. The route table (226 routes) was left out because it goes out of date with each change.

**Marks (added 2026-12-21; the review below is unchanged).** Open = still true on main. Fixed = fixed on main. Changed = the code or text changed so the finding no longer reads as written. Not checked = not re-checked.

| Finding | Mark | Where |
|---|---|---|
| High: Go 1.27.0 standard-library advisories | Fixed | [#77](https://github.com/nathansottung/obelisk/pull/77) moved to Go 1.27.5 and added a govulncheck job for Linux, Windows and macOS (`.github/workflows/ci.yml:509-537`). |
| Medium: no CI run with a second OS account for the owner re-entry file | Open | `.github/workflows/ci.yml` has no such job |
| Per-handler state classification for action routes | Not checked |  |

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D106 | Yes | Dynamic route tests; host, origin, and one-use ticket checks | KNOWN_ISSUES.md | Separate local OS account untested | — | session_auth.go:245,582 |
| D98 | Yes | Destructive prepare and execute tests | STATUS.md | Destination integration needs a compatible runner | — | destructive.go:262 |
| D99 | Yes at audited wrapper boundaries | Helper environment and argument validation checks | STATUS.md | External helper behavior varies by platform | — | hardening.go:104,167; burncmd.go:71 |
| D97 | Partly verified | Source-gate concurrency and destination authorization tests | STATUS.md | Destination writes cannot be validated on this cloud root | — | source_gate_test.go:315 |

## 1. Route inventory

The recording mux returned 226 patterns (the table of them was left out of this copy), including aliases and the UI entry point. `newAppMux` records the actual runtime registrations rather than a fixture list. A private session, the configured bearer credential, or an operation-specific download ticket authorizes ordinary app routes. A download ticket applies only to its bound GET resource. In the full table (PR #58), “Action” means a stateful operation, job, or output-producing request. A POST can read user media while recording a job, as Card Check does. “Gated” denotes a route that refuses direct use and points callers to the gate. Full per-handler state classification remains open for routes tagged Action or check. The prepared destructive token is required only at that gate's execute endpoint.

## 2. Local server checks

The existing loopback HTTP tests passed the recorded-route session requirement, same-origin and foreign-origin decisions, host checks, mandatory UI header, one-time bearer exchange, token exclusion from the config API, and single-use download tickets. The destructive legacy-route test stopped during setup when the cloud rejected an overlay destination. These results cover the in-process server wired by the production handler and no new attack harness. A dedicated second local OS account was not available or tested. The production sign-in reentry path has process-owner checks, which need regular cross-account coverage.

## 3. Child processes

The production Go calls to `exec.Command` and `exec.CommandContext` are centralized in three wrappers at `hardening.go:167–188`. Standard tools, GnuPG and tape helpers use explicit argument vectors and a restricted environment. The burner validates and tokenizes the configured command before substituting the source and label into their arguments. Its wrapper preserves a limited search path where needed. The GnuPG wrapper supplies the passphrase via standard input and uses a private home (`gpgpin.go:37–89`). Helper-output filtering caps text and redacts known protected values (`hardening.go:202–252`). The source scan found no shell call through these wrappers. This establishes the calling conventions, while actual helper-specific parsing depends on the installed executable.

## 4. Regression links

| Earlier concern | Existing regression |
| --- | --- |
| Destination substituted after authorization | `TestDestAuth_PublicationSubstitution` in destauth_repair_test.go:135 |
| Registry changes after source authorization | `TestAuthorize_SeesASourceRegisteredSinceItsCheck` in source_gate_test.go:315 |
| Whole-drive source / filesystem-root aliasing | `TestDestAuth_FilesystemRootOverlap` in destauth_repair_test.go:15 |
| Host and Origin policy | `TestAPIGuard_NonLoopbackHostRefused` in hardening_test.go:171 and `TestAPIGuard_ForeignOriginForbidden` in apiguard_test.go:109 |
| Helper environment and recorded output | `TestHelperEnv_SentinelNeverReachesHelperOrRecords` in hardening_test.go:317 |
| One-use download credential | `TestDownloadTicket_WorksOnceForOneURLAndOneSession` in session_review_test.go:83 |

**Medium coverage gap.** Keep a CI scenario with independent OS accounts and a real authenticated server to verify the owner reentry file and authorization boundary on every supported platform. The review found no unauthenticated normal application route in the dynamic session test. Destination-write safeguards still require their supported-filesystem runners.

## 5. Dependency scan

The first govulncheck v1.1.4 run panicked in its older Go SSA analyzer. The source-mode retry with govulncheck v1.10.0 completed and reported 13 standard-library advisory matches in Go 1.27.0, zero additional matches in imported packages, and two advisories in required modules without detected calls.

**High priority toolchain update.** The scan flagged GO-2026-6859 (fixed in Go 1.27.4), GO-2026-6809 (fixed in 1.27.3), and GO-2026-6603, 6604, 6605, 6607, 6608, 6609, 6610, 6611, 6612, 6613, and 6617 (fixed in 1.27.2). Update the toolchain pin and matching release inputs to the latest supported 1.27 patch, rebuild release artifacts, and rerun govulncheck on each supported platform. Scanner reachability reflects static analysis and does not by itself establish exposure in a particular deployment.

**NOT DONE** — a separate OS account and supported-destination destructive fixture were unavailable. The dynamic authentication tests did run against loopback. Per-handler state classification is still open for action and check routes.
