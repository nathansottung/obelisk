Status: IN PROGRESS

# Defensive review of the security surface

Reviewed main at `dd271ca66b47b0b0284de2241aa24b193dcd2274`; mapped rulings using the decision ledger on `obk-p001-ledger`.

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D106 | Yes | Dynamic route tests; host, origin, and one-use ticket checks | KNOWN_ISSUES.md | Separate local OS account untested | — | session_auth.go:245,582 |
| D98 | Yes | Destructive prepare and execute tests | STATUS.md | Destination integration needs a compatible runner | — | destructive.go:262 |
| D99 | Yes at audited wrapper boundaries | Helper environment and argument validation checks | STATUS.md | External helper behavior varies by platform | — | hardening.go:104,167; burncmd.go:71 |
| D97 | Partly verified | Source-gate concurrency and destination authorization tests | STATUS.md | Destination writes cannot be validated on this cloud root | — | source_gate_test.go:315 |

## 1. Route inventory

The recording mux returned 226 patterns, including aliases and the UI entry point. `newAppMux` records the actual runtime registrations rather than a fixture list. A private session, the configured bearer credential, or an operation-specific download ticket authorizes ordinary app routes. A download ticket applies only to its bound GET resource. In the table, “Action” means a stateful operation, job, or output-producing request. A POST can read user media while recording a job, as Card Check does. “Gated” denotes a route that refuses direct use and points callers to the gate. Full per-handler state classification remains open for routes tagged Action or check. The prepared destructive token is required only at that gate's execute endpoint.

| Method | Path | Auth | State | Delete token |
| --- | --- | --- | --- | --- |
| GET/HEAD | `/` and embedded UI assets | Public | Read | — |
| DELETE | `/api/archives/{id}` | Required | Gated | Via execute |
| DELETE | `/api/collections/{id}` | Required | Gated | Via execute |
| DELETE | `/api/profiles/{id}` | Required | Gated | Via execute |
| GET | `/api/archives` | Required | Read | — |
| GET | `/api/archives/{id}/backup-history` | Required | Read | — |
| GET | `/api/archives/{id}/census` | Required | Read | — |
| GET | `/api/archives/{id}/drift` | Required | Read | — |
| GET | `/api/archives/{id}/explore-stats` | Required | Read | — |
| GET | `/api/archives/{id}/folders` | Required | Read | — |
| GET | `/api/archives/{id}/integrity` | Required | Read | — |
| GET | `/api/archives/{id}/protection` | Required | Read | — |
| GET | `/api/archives/{id}/removal-info` | Required | Read | — |
| GET | `/api/archives/{id}/tree` | Required | Read | — |
| GET | `/api/archives/{id}/treemap` | Required | Read | — |
| GET | `/api/browse` | Required | Read | — |
| GET | `/api/burnqueues` | Required | Read | — |
| GET | `/api/census` | Required | Read | — |
| GET | `/api/chunks` | Required | Read | — |
| GET | `/api/chunks/{id}` | Required | Read | — |
| GET | `/api/collections` | Required | Read | — |
| GET | `/api/collections/{id}/backup-history` | Required | Read | — |
| GET | `/api/collections/{id}/census` | Required | Read | — |
| GET | `/api/collections/{id}/drift` | Required | Read | — |
| GET | `/api/collections/{id}/explore-stats` | Required | Read | — |
| GET | `/api/collections/{id}/folders` | Required | Read | — |
| GET | `/api/collections/{id}/integrity` | Required | Read | — |
| GET | `/api/collections/{id}/protection` | Required | Read | — |
| GET | `/api/collections/{id}/removal-info` | Required | Read | — |
| GET | `/api/collections/{id}/structure-export` | Required | Read | — |
| GET | `/api/collections/{id}/tree` | Required | Read | — |
| GET | `/api/collections/{id}/treemap` | Required | Read | — |
| GET | `/api/compare/runs` | Required | Read | — |
| GET | `/api/compare/runs/{id}` | Required | Read | — |
| GET | `/api/compare/runs/{id}/export` | Required | Read | — |
| GET | `/api/config` | Required | Read | — |
| GET | `/api/config/held-settings` | Required | Read | — |
| GET | `/api/conflicts` | Required | Read | — |
| GET | `/api/data-map` | Required | Read | — |
| GET | `/api/data-migration` | Required | Read | — |
| GET | `/api/dock/session` | Required | Read | — |
| GET | `/api/dock/session/{id}` | Required | Read | — |
| GET | `/api/dock/session/{id}/candidates` | Required | Read | — |
| GET | `/api/dock/session/{id}/report` | Required | Read | — |
| GET | `/api/escrow` | Required | Read | — |
| GET | `/api/events` | Required | Read | — |
| GET | `/api/events/{id}` | Required | Read | — |
| GET | `/api/events/{id}/suggestions` | Required | Read | — |
| GET | `/api/exports` | Required | Read | — |
| GET | `/api/files/{id}` | Required | Read | — |
| GET | `/api/formats` | Required | Read | — |
| GET | `/api/health` | Required | Read | — |
| GET | `/api/home` | Required | Read | — |
| GET | `/api/integrity` | Required | Read | — |
| GET | `/api/jobs` | Required | Read | — |
| GET | `/api/jobs/{id}` | Required | Read | — |
| GET | `/api/keys` | Required | Read | — |
| GET | `/api/keys/{ref}/qr.png` | Required | Read | — |
| GET | `/api/leftovers` | Required | Read | — |
| GET | `/api/locations` | Required | Read | — |
| GET | `/api/media` | Required | Read | — |
| GET | `/api/mirror-previous` | Required | Read | — |
| GET | `/api/mounts` | Required | Read | — |
| GET | `/api/packages` | Required | Read | — |
| GET | `/api/packages/{id}` | Required | Read | — |
| GET | `/api/pathinfo` | Required | Read | — |
| GET | `/api/perf` | Required | Read | — |
| GET | `/api/plans` | Required | Read | — |
| GET | `/api/plans/{id}` | Required | Read | — |
| GET | `/api/plans/{id}/export` | Required | Read | — |
| GET | `/api/plans/{id}/tree` | Required | Read | — |
| GET | `/api/preflight` | Required | Read | — |
| GET | `/api/profiles` | Required | Read | — |
| GET | `/api/protection` | Required | Read | — |
| GET | `/api/quarantine` | Required | Read | — |
| GET | `/api/quarantine/consequence` | Required | Read | — |
| GET | `/api/reference` | Required | Read | — |
| GET | `/api/scans` | Required | Read | — |
| GET | `/api/search` | Required | Read | — |
| GET | `/api/setup` | Required | Read | — |
| GET | `/api/space-advice` | Required | Read | — |
| GET | `/api/sysinfo` | Required | Read | — |
| GET | `/api/tape/encryption` | Required | Read | — |
| GET | `/api/tape/status` | Required | Read | — |
| GET | `/api/templates` | Required | Read | — |
| GET | `/api/tools` | Required | Read | — |
| GET | `/api/verify-levels` | Required | Read | — |
| GET | `/api/volumes` | Required | Read | — |
| GET | `/api/volumes/by-barcode` | Required | Read | — |
| GET | `/api/volumes/next-barcode` | Required | Read | — |
| GET | `/api/volumes/{id}` | Required | Read | — |
| GET | `/api/volumes/{id}/finalize-preview` | Required | Read | — |
| GET | `/api/volumes/{id}/label` | Required | Read | — |
| GET | `/api/volumes/{id}/scans` | Required | Read | — |
| GET | `/api/volumes/{id}/snapshot` | Required | Read | — |
| GET | `/api/volumes/{id}/treemap` | Required | Read | — |
| GET | `/api/xdrive/lists` | Required | Read | — |
| GET | `/api/xdrive/lists/export` | Required | Read | — |
| POST | `/api/adopt` | Required | Action | — |
| POST | `/api/appbackup/export` | Required | Action | — |
| POST | `/api/appbackup/inspect` | Required | Read | — |
| POST | `/api/appbackup/restore` | Required | Gated | Via execute |
| POST | `/api/archives` | Required | Action | — |
| POST | `/api/archives/{id}/adopt-folder` | Required | Action | — |
| POST | `/api/archives/{id}/assign` | Required | Action | — |
| POST | `/api/archives/{id}/backup-changes` | Required | Action | — |
| POST | `/api/archives/{id}/backup-delta` | Required | Action | — |
| POST | `/api/archives/{id}/bagit-export` | Required | Action | — |
| POST | `/api/archives/{id}/reconcile` | Required | Action | — |
| POST | `/api/archives/{id}/retire` | Required | Action | — |
| POST | `/api/archives/{id}/scan` | Required | Action | — |
| POST | `/api/archives/{id}/structure-export-save` | Required | Action | — |
| POST | `/api/archives/{id}/unretire` | Required | Action | — |
| POST | `/api/burnqueues` | Required | Action | — |
| POST | `/api/burnqueues/{id}/next` | Required | Action | — |
| POST | `/api/burnqueues/{id}/reset` | Required | Action | — |
| POST | `/api/card-check` | Required | Read | — |
| POST | `/api/catalog/export` | Required | Action | — |
| POST | `/api/chunks/{id}/bagit-export` | Required | Action | — |
| POST | `/api/chunks/{id}/build` | Required | Action | — |
| POST | `/api/chunks/{id}/copies/settle` | Required | Action | — |
| POST | `/api/chunks/{id}/read-medium-manifest` | Required | Read/check | — |
| POST | `/api/chunks/{id}/refill` | Required | Action | — |
| POST | `/api/chunks/{id}/restore` | Required | Action | — |
| POST | `/api/chunks/{id}/rewrite-copy` | Required | Gated | Via execute |
| POST | `/api/chunks/{id}/span-write` | Required | Action | — |
| POST | `/api/chunks/{id}/verify` | Required | Action | — |
| POST | `/api/chunks/{id}/write` | Required | Action | — |
| POST | `/api/collections` | Required | Action | — |
| POST | `/api/collections/{id}/adopt-folder` | Required | Action | — |
| POST | `/api/collections/{id}/assign` | Required | Action | — |
| POST | `/api/collections/{id}/backup-changes` | Required | Action | — |
| POST | `/api/collections/{id}/backup-delta` | Required | Action | — |
| POST | `/api/collections/{id}/bagit-export` | Required | Action | — |
| POST | `/api/collections/{id}/reconcile` | Required | Action | — |
| POST | `/api/collections/{id}/retire` | Required | Action | — |
| POST | `/api/collections/{id}/scan` | Required | Action | — |
| POST | `/api/collections/{id}/structure-export-save` | Required | Action | — |
| POST | `/api/collections/{id}/unretire` | Required | Action | — |
| POST | `/api/compare` | Required | Action | — |
| POST | `/api/config/held-settings/apply` | Required | Action | — |
| POST | `/api/config/held-settings/discard` | Required | Action | — |
| POST | `/api/config/remove-token` | Required | Action | — |
| POST | `/api/conflicts/detect` | Required | Action | — |
| POST | `/api/conflicts/{id}/resolve` | Required | Action | — |
| POST | `/api/data-migration` | Required | Action | — |
| POST | `/api/destinations/check` | Required | Read | — |
| POST | `/api/destinations/create` | Required | Action | — |
| POST | `/api/destinations/make-private/apply` | Required | Action | — |
| POST | `/api/destinations/make-private/preview` | Required | Read | — |
| POST | `/api/destinations/use-anyway` | Required | Action | — |
| POST | `/api/destructive/execute` | Required | Action | Required |
| POST | `/api/destructive/prepare` | Required | Action | Issues token |
| POST | `/api/dock/session/{id}/close` | Required | Action | — |
| POST | `/api/dock/session/{id}/ingest` | Required | Action | — |
| POST | `/api/dock/sessions` | Required | Action | — |
| POST | `/api/escrow/fetch` | Required | Action | — |
| POST | `/api/events` | Required | Action | — |
| POST | `/api/events/batch` | Required | Action | — |
| POST | `/api/events/cluster` | Required | Action | — |
| POST | `/api/events/{id}/assign` | Required | Action | — |
| POST | `/api/events/{id}/delete` | Required | Gated | Via execute |
| POST | `/api/events/{id}/unassign` | Required | Action | — |
| POST | `/api/events/{id}/update` | Required | Action | — |
| POST | `/api/files/{id}/restore` | Required | Action | — |
| POST | `/api/import/plan` | Required | Action | — |
| POST | `/api/import/structure` | Required | Action | — |
| POST | `/api/infer-structure` | Required | Read/check | — |
| POST | `/api/keys` | Required | Action | — |
| POST | `/api/keys/sync` | Required | Action | — |
| POST | `/api/keysheet/verify` | Required | Read/check | — |
| POST | `/api/locations` | Required | Action | — |
| POST | `/api/locations/{id}` | Required | Action | — |
| POST | `/api/mirror` | Required | Action | — |
| POST | `/api/packages/{id}/bagit-export` | Required | Action | — |
| POST | `/api/packages/{id}/build` | Required | Action | — |
| POST | `/api/packages/{id}/copies/settle` | Required | Action | — |
| POST | `/api/packages/{id}/read-medium-manifest` | Required | Read/check | — |
| POST | `/api/packages/{id}/refill` | Required | Action | — |
| POST | `/api/packages/{id}/restore` | Required | Action | — |
| POST | `/api/packages/{id}/rewrite-copy` | Required | Gated | Via execute |
| POST | `/api/packages/{id}/span-write` | Required | Action | — |
| POST | `/api/packages/{id}/verify` | Required | Action | — |
| POST | `/api/packages/{id}/write` | Required | Action | — |
| POST | `/api/plan` | Required | Action | — |
| POST | `/api/plans` | Required | Action | — |
| POST | `/api/plans/{id}/adopt-destination` | Required | Action | — |
| POST | `/api/plans/{id}/close` | Required | Action | — |
| POST | `/api/plans/{id}/compile` | Required | Action | — |
| POST | `/api/plans/{id}/delete` | Required | Gated | Via execute |
| POST | `/api/plans/{id}/execute` | Required | Action | — |
| POST | `/api/plans/{id}/move-folder` | Required | Action | — |
| POST | `/api/plans/{id}/override` | Required | Action | — |
| POST | `/api/plans/{id}/park` | Required | Action | — |
| POST | `/api/plans/{id}/update` | Required | Action | — |
| POST | `/api/profiles` | Required | Action | — |
| POST | `/api/profiles/{id}/duplicate` | Required | Action | — |
| POST | `/api/protection/recompute` | Required | Action | — |
| POST | `/api/quarantine` | Required | Gated | Via execute |
| POST | `/api/quarantine/reconcile` | Required | Action | — |
| POST | `/api/quarantine/{id}/restore` | Required | Action | — |
| POST | `/api/recoverykit` | Required | Action | — |
| POST | `/api/reference` | Required | Action | — |
| POST | `/api/setup` | Required | Action | — |
| POST | `/api/tape/check` | Required | Action | — |
| POST | `/api/tape/drive-key` | Required | Action | — |
| POST | `/api/templates` | Required | Action | — |
| POST | `/api/templates/preview` | Required | Read/check | — |
| POST | `/api/templates/{id}/delete` | Required | Gated | Via execute |
| POST | `/api/templates/{id}/update` | Required | Action | — |
| POST | `/api/verify-campaign` | Required | Action | — |
| POST | `/api/volumes` | Required | Action | — |
| POST | `/api/volumes/{id}/assign-barcode` | Required | Action | — |
| POST | `/api/volumes/{id}/drive-encryption` | Required | Action | — |
| POST | `/api/volumes/{id}/finalize` | Required | Action | — |
| POST | `/api/volumes/{id}/health` | Required | Action | — |
| POST | `/api/volumes/{id}/identify` | Required | Action | — |
| POST | `/api/volumes/{id}/location` | Required | Action | — |
| POST | `/api/volumes/{id}/offsite` | Required | Action | — |
| POST | `/api/volumes/{id}/unseal` | Required | Action | — |
| POST | `/api/volumes/{id}/verify-mirror` | Required | Action | — |
| PUT | `/api/archives/{id}/integrity` | Required | Action | — |
| PUT | `/api/collections/{id}/integrity` | Required | Action | — |
| PUT | `/api/config` | Required | Action | — |
| PUT | `/api/integrity` | Required | Action | — |
| PUT | `/api/profiles/{id}` | Required | Action | — |
| GET | `/auth/signin` | Single-use sign-in link | Creates session | — |
| POST | `/api/session/reenter` | Owner-only credential proof | Issues sign-in link | — |
| POST | `/api/session/exchange` | Bearer credential | Issues sign-in link | — |
| POST | `/api/session/ticket` | Browser session | Issues one-use download ticket | — |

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
