# Compliance feature map — features that do not exist yet

Created on Nathan's request of 2026-12-11. This file lists features that HIPAA, GDPR, SOC 2, OAIS/ISO 16363 and supply-chain practice would call for, and that Obelisk does **not** have on main at `dd271ca`. The map of features that exist is FEATURES.md. The reasoning behind each row is in COMPLIANCE.md (cited by section); decisions are the L-questions in COMPLIANCE.md §7.2.

None of these makes Obelisk "compliant". They make it easier for an organization to show evidence. Size is a rough guess: **S** about a day, **M** a few days, **L** a week or more, before tests and review.

| Feature | Why (which controls) | Today | Size | Ties to |
|---|---|---|---|---|
| Audit log viewer and export | HIPAA 164.312(b); GDPR 5(2); SOC 2 CC7.2 | none; only the newest entry shows on Home (`home.go:241`); the log is inside the portable export (`catalogdb_rows.go:1332`) | S | L4; DATABASE.md §5 |
| Tamper-evident audit log (hash chain, chain head in each daily backup and export) | HIPAA 164.312(b), (c)(2); GDPR 5(2) | none (`store.go:847-851`: time, action, detail) | M | L4 |
| Audit of reads: key reveals and QR views, exports, sign-ins and failed sign-ins | HIPAA 164.312(b); SOC 2 CC6.1 | none: key routes log nothing (`main.go:2558-2588`); restores are logged (`writer.go:1020`) | S | L5; QUESTIONS.md A7; KEY_ISSUES.md 6 |
| Audit entries that survive a failed save | HIPAA 164.312(b) | `Store.Log` ignores the save error (`store.go:2133-2138`) | S | HAZARDS.md "Added by the lead auditor" |
| Sign-out button | HIPAA 164.312(a)(2)(iii) | none (HAZARDS.md hazard 13) | S | L6 |
| Idle session timeout setting | HIPAA 164.312(a)(2)(iii) | sessions last 24 h from sign-in (`session_auth.go:52`) | S | L6 |
| Named operator on each audit entry (OS account and sign-in kind) | HIPAA 164.312(a)(2)(i), (d); SOC 2 CC6.2 | none; only the free-text `by` on seals (`main.go:3107`) | S | L7 |
| Multi-user accounts with roles | HIPAA 164.312(a)(2)(i); SOC 2 CC6.2, CC6.3 | none | L | L7 (after v1.0) |
| TLS, or a documented reverse proxy with a start-up warning off loopback | HIPAA 164.312(e); SOC 2 CC6.6, CC6.7 | plain `http.Serve` (`main.go:208`) | S (docs and warning) / M (built-in TLS) | L8; KEY_ISSUES.md 7; HAZARDS.md High 7 |
| Token strength check and sign-in rate limit | HIPAA 164.312(d); SOC 2 CC6.6 | none (`session_auth.go:362`; HAZARDS.md hazard 13) | S | HAZARDS.md hazard 13 |
| Owner-only catalog files and data folder | HIPAA 164.312(a)(1); GDPR 32(1)(b) | `0o644` files in a `0o755` folder on Unix (`store.go:1899`, `:1498`) | S | QUESTIONS.md K1 (a) |
| Encrypted catalog copies that leave the data folder (app backups, exports, drive snapshots) | GDPR 32(1)(a); SOC 2 C1.1 | plain (DATABASE.md §4) | M | QUESTIONS.md K1 (b), K5 |
| Private media on by default for encrypted packages | GDPR 25, 32(1)(a) | off by default (`pipeline.go:114-120`) | S | L10; QUESTIONS.md K2, K6 |
| Identity-only media sidecars (no notes, location or key notes) | GDPR 5(1)(c), 5(1)(f) | whole volume record on media (`mirror.go:656-659`, `finalize.go:386-410`) | S | QUESTIONS.md K6 |
| Key per archive, kept as a supported path beside the shared key | GDPR 17 (enables crypto-erasure) | main: key per package (`pipeline.go:1500-1508`); PR #45: shared key plus a separate key per package (`pr/45:keys_ready.go:11-16`) | M | L3; QUESTIONS.md A2 |
| Erasable-archive class with a gated erase flow (key tombstone, key-copy checklist, catalog purge) | GDPR 17; SOC 2 C1.2, P4 | none; keys are add-only (`keystore_lock.go:19-20`) | L | L1, L2; COMPLIANCE.md §6.2 |
| Erasure certificate (what, when, which media still hold unreadable ciphertext) | GDPR 17, 5(2) | none | M | L1 |
| Records-of-processing export (categories held, where, how long) | GDPR 30 | none; raw list in DATABASE.md §3 | S | L11 |
| Retention settings: job-row cap, per-archive "review by" date that reports only | GDPR 5(1)(e); SOC 2 P4 | none (DATABASE.md §5) | M | L9; QUESTIONS.md K3 |
| Leftover kept copies listed for removal behind the gate; automatic app backups pruned by count | GDPR 5(1)(e) | never pruned (DATABASE.md §4) | S | QUESTIONS.md K4 |
| Media disposal record ("disposed" state with date, method, typed reason) | HIPAA 164.310(d)(2)(i); SOC 2 C1.2 | none | S | L14 |
| Fixity report export per archive (every copy, last full read, level, result) | ISO 16363 4.4; HIPAA 164.308(a)(7)(ii)(D); GDPR 32(1)(d) | data in copy and verify rows; no report (DIAGNOSTICS.md "Per file") | M | DIAGNOSTICS.md; QUESTIONS.md C2 |
| Restore-test evidence report (package, medium, hashes compared, files, result) | HIPAA 164.308(a)(7)(ii)(D); SOC 2 A1.3; GDPR 32(1)(d) | a log line only (`writer.go:1020`) | M | QUESTIONS.md D7; RESTORE_DRILL.md |
| "What is lost if this drive dies" report | HIPAA 164.308(a)(7)(ii)(E); ISO 16363 5.1 | none; `OnlyOn` is per comparison (`xdrive_lists.go:49`) | M | DIAGNOSTICS.md "Whole archive" |
| PREMIS-style preservation metadata (events, agents, rights) in exports | OAIS PDI provenance; ISO 16363 4.4, 4.5 | manifest fields only (`pipeline.go:1788-1815`) | M | COMPLIANCE.md §4.3 |
| Signed manifests or a signed per-medium hash list | HIPAA 164.312(c)(2) | unkeyed SHA-256 on media | M | QUESTIONS.md G (post-quantum rule applies to any public-key signing) |
| Support bundle with redaction | SOC 2 CC7.3, CC7.4 | none (DIAGNOSTICS.md) | M | QUESTIONS.md C3, K7 |
| Alerts when verify is overdue or a copy fails | SOC 2 CC7.2; GDPR 32(1)(d) | screens only | M | vision §7 (ntfy) |
| Signed releases with build provenance (keyless attestations) | SLSA Build L2; Scorecard Signed-Releases | none (`release.yml:71-112`) | S | QUESTIONS.md B1; KEY_ISSUES.md 5; HAZARDS.md High 5 |
| SBOM per release (CycloneDX or SPDX) and image SBOM | Supply chain; SOC 2 CC7.1 | none (DEPENDENCIES.md §5.6) | S | L12 |
| govulncheck in CI, blocking | Scorecard Vulnerabilities; SOC 2 CC7.1 | none (HAZARDS.md hazard 14) | S | L12 |
| `SECURITY.md` with a reporting route | Scorecard Security-Policy | none | S | L12 |
| Scorecard workflow, CodeQL, Dependabot | Scorecard SAST, Dependency-Update-Tool | none (`.github/` holds only `workflows/`) | S | L12 |
| Fuzz tests for tar, manifest and keystore parsers | Scorecard Fuzzing | none (no `func Fuzz`) | M | L12 |
| Docker base images pinned by digest, non-root user | Scorecard Pinned-Dependencies; SOC 2 CC6.8 | tag pins, root (`Dockerfile:15`, `:24`; HAZARDS.md High 7) | S | KEY_ISSUES.md 7; QUESTIONS.md I |
| Required review on main | SOC 2 CC8.1; Scorecard Code-Review, Branch-Protection | 0 approvals; `CLAUDE.md:36` tells agents to merge | S (a setting and a doc line) | QUESTIONS.md A3; KEY_ISSUES.md 8 |
| Handbook page on regulated use (what it supports, what it does not) | All frameworks (avoid false claims) | none | S | L11 |
