# Compliance mapping — December 2026 audit

Main at `dd271ca`, open PRs #45–#70. Citations are `file:line` on main unless marked `pr/N:`. Audit docs are cited by name and section (for example HAZARDS.md High 1). "Inferred" means read from code with no test behind it. No code, test or other doc was changed, and no test was run.

## 0. Scope

- **Tool, not organization.** HIPAA, GDPR, SOC 2 and ISO 16363 apply to organizations and their processes. A tool cannot be "compliant" with them. This file says what Obelisk supports, what it lacks, and what evidence a user could show an auditor. It never says Obelisk is compliant with anything.
- **A single-user local app.** Obelisk is one Go binary serving a web UI on `127.0.0.1:7821` (`main.go:75`) to one OS account. It has no user accounts. Its own documentation says sign-in does not keep out programs running under the same account or an administrator (`docs/KNOWN_ISSUES.md:9-10`). Controls about users, roles and networks are judged with that in mind.
- **Pre-release.** The project says not to trust it with an only copy until a beta ships (`docs/KNOWN_ISSUES.md:5-7`). Every rating below is for main as it stands.
- **What "evidence" means here.** A file, export or record a user could hand an auditor today: the catalog (`catalog.db`), its portable export, verify events, job records, the audit log, RESTORE.txt and manifests on media, BagIt exports, CI logs. Each table row says whether that evidence exists today.
- **Ratings.** **Supports**: the tool does what the control needs from a tool, with tests. **Partly**: some of it, or with a known gap. **Missing**: the tool does not help. **Out of tool scope**: the control is about the organization's process, people or premises.
- Not legal advice. Statements about regulators' views are marked as general understanding.

---

## 1. HIPAA Security Rule

### 1.1 Technical safeguards, 45 CFR 164.312

| Control | What Obelisk does | Gap | Evidence a user could show | Rating |
|---|---|---|---|---|
| **(a)(1) Access control** (standard) | Every route needs a session; deny by default (`session_auth.go:244-283`, `TestRoutes_EveryRegisteredRouteNeedsASession`). Host, Origin and `X-Requested-By` checks on every `/api/` call (`main.go:251-280`, `apiguard_test.go`). Non-loopback bind refused without a token (`main.go:167-173`). Keystores and config are owner-only (`TestSecretFiles_AreOwnerOnly`). | No access control on the catalog file itself: `catalog.json` is `0o644` in a `0o755` folder (`store.go:1899`, `store.go:1498`; DATABASE.md §4). Same-account programs and admins are not kept out (`docs/KNOWN_ISSUES.md:9-10`). | Test names above, from CI logs. No access report. | Partly |
| **(a)(2)(i) Unique user identification** (required) | None. One OS account, no user names. The only "who" field is the free-text `by` the request sends when sealing a volume (`main.go:3107`, `main.go:3121`, `store.go:351`). | No user ID on any audit entry (`store.go:847-851` has `At`, `Action`, `Detail` only). | None today. | Missing |
| **(a)(2)(ii) Emergency access procedure** (required) | Every medium restores by hand with par2, gpg and tar from its RESTORE.txt (`pipeline.go:1905-1964`; `TestHandRestore_FromRESTORE_txt`, `TestHandRestore_SpannedFromRESTORE_txt`; RESTORE_DRILL.md). Recovery Kit with key pages (`recoverykit.go:31-73`). Paper key sheets with line checks (`main.go:2648`). | Encrypted spans are never hand-restored in CI (HAZARDS.md hazard 7). On main, keys have no proven offline copy (HAZARDS.md High 3). | RESTORE.txt on each medium; Recovery Kit folder; RESTORE_DRILL.md; CI hand-restore logs. | Supports |
| **(a)(2)(iii) Automatic logoff** (addressable) | Sessions last 24 hours from sign-in and end when Obelisk stops (`session_auth.go:52`, `TestSession_ExpiresAndCannotBeAltered`). | No idle timeout and no sign-out (HAZARDS.md hazard 13; no logout route in `session_auth.go`). | None. | Missing |
| **(a)(2)(iv) Encryption and decryption** (addressable) | Packages can be encrypted with GnuPG symmetric AES-256, S2K SHA-512, no compression (`gpgpin.go:51-63`; `TestBuildChunk_GpgOutputIsPinned`). Passphrases are 288 random bits (`pipeline.go:442-446`), passed on stdin, never on a command line (`gpgpin.go:53`). Private media hide file names on the medium (`pipeline.go:1580-1595`). | Catalog, its backups and exports are plain and hold every file name, private packages included (DATABASE.md §3, §4; QUESTIONS.md K1, K2). Mirrors are plain file copies. Private media is off by default (`pipeline.go:114-120`; `PrivateMedia` not set). A one-disk machine cannot encrypt (`keystore_rules.go:151`). GnuPG is not, as a rule, a FIPS 140-validated module (general understanding, not verified). | Manifest on each medium names the cipher (`pipeline.go:1811-1814`); `gpg --list-packets` output (RESTORE_DRILL.md). | Partly |
| **(b) Audit controls** (required) | An audit table with time, action and free-text detail (`store.go:847-851`), written from about 105 call sites (DATABASE.md §2 "audit"). Restores, deletes, removals, exports, seals and unseals are logged (`writer.go:1020`, `versions.go:391`, `destructive_ops.go:261`, `removal.go:101`, `export_gate.go:47`). Verify events are an append-only per-package history (`store.go:738-750`). Never pruned (DATABASE.md §5). | No screen or route shows or exports the log; the home page shows only the newest entry (`home.go:241`). No tamper evidence: anyone with the file can edit it. No user field. Reads are not logged: `POST /api/keys` and `GET /api/keys/{ref}/qr.png` return a passphrase with no log line (`main.go:2558-2588`). `Store.Log` ignores a save error (`store.go:2133-2138`). | The audit is inside the portable catalog export (`catalogdb_rows.go:1332`; `TestPortableCatalog_HoldsEveryRecordOnBothEngines`) and app backups. Not as its own report. | Partly |
| **(c)(1) Integrity** (standard) | The tool never modifies source data, checked by identity (HAZARDS.md hazard 1, many tests). SHA-256 per file on media (`pipeline.go:752`, `:971`, `:1004`). Only full-read (level B) checks earn credit (`verify_levels.go:1-66`). Damaged copies lose credit at once (`damaged_copy_test.go`). par2 repair data on every package. Typed "Delete"/"Overwrite" gate (`destructive.go:145-238`). Repair runs on a copy, never on the medium (`writer.go:908-916`). | Write-time "verified" reads the OS cache, not the medium (HAZARDS.md High 1). A recorded copy can vanish after a power cut (HAZARDS.md High 2). | Verify events per package; `copy.last_verified_at`; Card Check report. | Supports |
| **(c)(2) Mechanism to authenticate ePHI** (addressable) | Restore checks par2, then the payload hash against the catalog, before extracting (`writer.go:901-927`). Encrypted packages carry the OpenPGP MDC, so tampering by anyone without the key is detected (RESTORE_DRILL.md packet check). Catalog hashes are held apart from the media. | Hashes on media are not keyed or signed. Someone who can write a plain medium can replace the payload and its manifest consistently; only the catalog's own hash would catch it. The MDC is a modification check, not AEAD (`gpg_pin_test.go`). | Verify results compared to catalog hashes; `sha256sum` against RESTORE.txt "Integrity" line. | Partly |
| **(d) Person or entity authentication** (required) | A new secret every start (`session_auth.go:87`); one-time 60-second sign-in link (`session_auth.go:53`, `TestSignIn_LinkWorksOnceThenIsRefused`); owner-only sign-in file for `-signin` (`TestSigninFile_SecondAccountCannotRead`); bearer token compared in constant time (`session_auth.go:200-204`). HttpOnly, SameSite=Strict cookie (`TestSession_CookieFlags`). | Authenticates "the OS account that started Obelisk", not a person. No token strength check and no rate limit (HAZARDS.md hazard 13). | Test names, from CI logs. | Partly |
| **(e)(1) Transmission security** (standard) | Native: loopback only by default (`main.go:75`), so data does not cross a network. Frames denied (`session_auth.go:589-595`). The escrow fetch, the only network call, uses HTTPS (`escrow.go:209`, `:218`). | Docker or LAN: plain HTTP on every interface (`main.go:208`, `http.Serve`; HAZARDS.md High 7). No `crypto/tls` anywhere in non-test code. | None. | Partly |
| **(e)(2)(i) Integrity controls** (addressable) | Media moved between sites keep SHA-256, par2 and MDC checks (rows above). | No integrity protection on HTTP traffic beyond TCP when bound off loopback. Escrow downloads have no expected hash (`escrow.go:496-498`; HAZARDS.md hazard 14). | Verify events after a medium returns. | Partly |
| **(e)(2)(ii) Encryption** (addressable) | Packages on media can be encrypted (row (a)(2)(iv)). | No TLS for a non-loopback bind. No documented reverse-proxy setup. | None. | Missing |

### 1.2 Contingency plan, 45 CFR 164.308(a)(7)

This is where an archive tool matters most.

| Control | What Obelisk does | Gap | Evidence a user could show | Rating |
|---|---|---|---|---|
| **(ii)(A) Data backup plan** (required) | Packages and mirrors on drives, discs and tape; required copies (default 2) and offsite tracking (`pipeline.go:118`; DIAGNOSTICS.md "Whole archive"); under-protected count on Home. The catalog backs itself up daily (`catalogdb_backup.go:37-45`). | No scheduler: jobs run when the user starts them (BEST_IN_CLASS.md "disappointed" 7). | Home totals and under-protected count; volume and copy records. | Supports |
| **(ii)(B) Disaster recovery plan** (required) | Gives the parts of a plan: RESTORE.txt per medium, `docs/RESTORE_RUNBOOK.md`, Recovery Kit, escrow bundle of tools and source (`escrow.go:342-449`), app backup to move the catalog (`appbackup.go:126-197`). | The plan itself is the organization's. The runbook has drift (HAZARDS.md hazard 7). No "what is lost if this drive dies" report (DIAGNOSTICS.md). | Recovery Kit, runbook, escrow bundle. | Partly |
| **(ii)(C) Emergency mode operation plan** (required) | — | About running the business during an emergency. | — | Out of tool scope |
| **(ii)(D) Testing and revision procedures** (addressable) | Verify campaigns with levels and a verify-due window (default 12 months, `pipeline.go:118`); in-app restore into a new folder, logged (`writer.go:1020`). CI restores by hand on every push (`scripts/ci/hand-restore.mjs`). | No restore-test record: a restore is a log line, not a report of hashes compared. No in-app drill mode. No restore test on real media yet (DEFERRED.md). | Verify events; restore log lines; RESTORE_DRILL.md for this audit. | Partly |
| **(ii)(E) Applications and data criticality analysis** (addressable) | Profiles and protection summaries (`profiles.go`), format risk tiers (`formats.go:34`), roles such as ORIGINALS (DATABASE.md §2 "file"). | The analysis is the organization's; the tool records the result. | Census and protection screens. | Partly |

### 1.3 Device and media controls, 45 CFR 164.310(d)

| Control | What Obelisk does | Gap | Evidence | Rating |
|---|---|---|---|---|
| **(2)(i) Disposal** (required) | Obelisk never erases a medium. Card Check gives copies and dates, never a format verdict (`cardcheck_ui_test.go:21-35`). | No "disposed" or "destroyed" state for a volume, with date and method. | None. | Missing |
| **(2)(ii) Media re-use** (required) | Card Check tells the user what is backed up and where, as of a date (vision §4 "Words"). | No wipe, by design; the user must use another tool. | Card Check report. | Partly |
| **(2)(iii) Accountability** (addressable) | Each volume keeps serial, model, partition, label, barcode, location, offsite flag, notes (DATABASE.md §2 "volume"); copy IDs on each medium (`copy_id.go`); seal records with free space (`store.go:349-362`); SMART history (`store.go:3145`). | Bridge serials are not weighted weaker (HAZARDS.md hazard 4); `by` is free text. | Volume list, INVENTORY.md and FINALIZATION.json on sealed media (`finalize.go:386-410`). | Supports |
| **(2)(iv) Data backup and storage** (addressable) | Making a verified copy before moving equipment is the tool's core job. | Same "verified" caveat (HAZARDS.md High 1). | Copy records and verify events. | Supports |

**HIPAA retention.** HIPAA requires Security Rule documentation to be kept six years (164.316(b)(2)); retention of medical records themselves is set by state law (general understanding). Obelisk keeps everything forever by default (DATABASE.md §5), which meets any retention floor but conflicts with GDPR when both apply (§6).

---

## 2. GDPR

| Control | What Obelisk does | Gap | Evidence | Rating |
|---|---|---|---|---|
| **5(1)(a) Lawfulness, fairness, transparency** | The "Where your data lives" map lists every place Obelisk writes (`datamap.go:43`, `TestDataMap_WritesAndNever`). | Lawful basis and notices are the controller's. The map is stale on the default engine (`datamap.go:49-57`; DATABASE.md §4). | Data map screen. | Out of tool scope |
| **5(1)(b) Purpose limitation** | — | The controller's decision. | — | Out of tool scope |
| **5(1)(c) Data minimisation** | Scan history capped at 10 per drive (`scanhistory.go:58-74`), compares at 50 (`compare.go:72`). | Every drive scan stores every path on the drive, archived or not (`snap_file`, DATABASE.md §2). EXIF camera serials are stored for every file. No setting to leave fields out. | None. | Partly |
| **5(1)(d) Accuracy** | Drift detection between rescans; verify against stored hashes; the catalog never claims a copy without a read (D02, BEST_IN_CLASS.md item 2). | About keeping archived bytes accurate, not about correcting a person's data inside a file. | Drift report, verify events. | Supports |
| **5(1)(e) Storage limitation** | `versions_retained` cap (`pipeline.go:68`); scan and compare caps. | Packages are permanent by doctrine. Audit, jobs and verify events are never pruned (DATABASE.md §5). Pre-restore, pre-schema and automatic app backups are never pruned (DATABASE.md §4). No retention period per archive. | None. | Missing |
| **5(1)(f) Integrity and confidentiality** | Integrity: see HIPAA (c)(1). Confidentiality: package encryption and private media. | Catalog plain and not owner-only on Unix; plain sidecars on media carry drive notes, location and archive names (`mirror.go:656-659`, `finalize.go:386-410`; QUESTIONS.md K6). | As HIPAA (c)(1). | Partly |
| **5(2) Accountability** | Audit log, verify events, job records, manifests on media. | No export of the audit log; no tamper evidence; no user field; no records-of-processing export. | Portable catalog export (`catalog_export.go:31-55`, with its SHA-256). | Partly |
| **Art. 17 Erasure** | Records can be deleted behind the typed word: events, templates, plans, profiles (`destructive_ops.go:37-44`, `:202-256`). "Remove archive" forgets file and folder records (`removal.go:68-104`, `store.go:2270-2300`). | Remove keeps every package and its file listing (`store.go:2285-2286`), and first writes a fresh Structure Export of every path (`removal.go:88-94`). No function deletes package bytes on media; quarantine only moves them (`main.go:1849-1851`; no purge in `quarantine.go`, inferred). Keys are add-only (`keystore_lock.go:19-20`). Backups keep removed records. See §6. | Audit line "forgot N file(s)" (`removal.go:101`). No erasure certificate. | Missing |
| **Art. 25 Data protection by design and by default** | Defaults: loopback only (`main.go:75`); full build verify, 10% par2, 2 copies, 12-month verify (`pipeline.go:114-120`); private manifest when private media is on; "once private, always private" (`pipeline.go:1583-1586`). | Private media is off by default. Encryption is a choice per package. Catalog is plain (K1). | Settings screen; manifest `cipher` field. | Partly |
| **Art. 30 Records of processing** | — | The controller writes the record. The tool has no export of what categories it holds, where, and for how long. DATABASE.md §3 has the raw list. | None. | Missing |
| **32(1)(a) Pseudonymisation and encryption** | AES-256 packages; private media hide names. Hashes replace names nowhere. | Catalog plain. Plain manifests on non-private encrypted packages list every name and per-file SHA-256 (`pipeline.go:1788-1802`). | Manifest on medium. | Partly |
| **32(1)(b) Confidentiality, integrity, availability, resilience** | Copies across media and places; par2; verify; one process per data folder (`dataowner.go:138`); durable catalog (SQLite WAL, `synchronous=FULL`, `catalogdb.go:67`). | HAZARDS.md Highs 1 and 2; Docker as root over HTTP (High 7). | Copy and verify records. | Partly |
| **32(1)(c) Restore availability and access in a timely manner** | Hand restore with stock tools, proven in CI and in this audit's drill (RESTORE_DRILL.md). In-app restore with par2 repair. | Windows names outside the code page may need 7-Zip (QUESTIONS.md D1). | RESTORE.txt; drill record. | Supports |
| **32(1)(d) Regular testing** | Verify-due window, levels A/B/C, campaigns (`writer.go:669`). | No restore-test report; no scheduler; no alert when verify is overdue beyond the screen. | Verify events. | Partly |

---

## 3. SOC 2 Trust Services Criteria (2017, points of focus revised 2022)

SOC 2 reports on a service organization's system. Obelisk is not a service. A user's auditor would look at how the user's organization runs Obelisk, so most rows below describe what Obelisk lets that organization show.

| Criterion | What Obelisk does | Gap | Evidence | Rating |
|---|---|---|---|---|
| **CC6.1** Logical access security | Session gate, API guard, owner-only secrets (HIPAA (a)(1)). | Catalog not owner-only on Unix; same-account programs not kept out. | Test names. | Partly |
| **CC6.2, CC6.3** User registration, roles, least privilege | None. One user, all rights. | No roles, no named users. | None. | Missing |
| **CC6.6** Protection from threats outside the boundary | Loopback default; non-loopback refused without a token; Host, Origin and header checks; no CORS (`main.go:251-280`). | No TLS; Host check off when not on loopback (`hardening.go:38-40`); no rate limit; no CSP script rule (HAZARDS.md hazard 13). | Test names. | Partly |
| **CC6.7** Transmission, movement and removal of information | Encrypted packages and private media for media that leave the site. | Plain sidecars and mirrors on media; plain catalog copies in app backups and exports (DATABASE.md §4). | Manifest `cipher` field per package. | Partly |
| **CC6.8** Unauthorized or malicious software | Process starts only through hardening helpers (`TestProcessStartsOnlyThroughHardeningHelpers`); gpg in its own home with `--no-options` (`gpgpin.go:51-54`). | Releases unsigned (HAZARDS.md High 5); escrow downloads unpinned (`escrow.go:496-498`). | SHA-256SUMS.txt beside the release (same place as the files). | Partly |
| **CC7.1** Detection of configuration changes and vulnerabilities | `go vet` in CI (`ci.yml:49-50`); race detector job (`ci.yml:115`). | No govulncheck, no SAST beyond vet, no dependency update bot (§5). | CI logs. | Missing |
| **CC7.2** Monitoring for anomalies | Drift reports, verify-due states, SMART history, damaged-copy credit loss. | No alerts (ntfy is planned, vision §7); no ransomware tripwire yet (QUESTIONS.md H). | Screens only. | Partly |
| **CC7.3, CC7.4** Evaluating events; incident response | — | The organization's process. No support bundle (DIAGNOSTICS.md). | — | Out of tool scope |
| **CC7.5** Recovery from incidents | Restore by hand or in the app; Recovery Kit; app backup restore behind the gate (`destructive_ops.go:84-100`). | As HIPAA (a)(2)(ii). | RESTORE.txt, Recovery Kit. | Supports |
| **CC8.1** Change management (of Obelisk itself) | CI must pass before a release builds (`release.yml:27-29`, `:54`); actions pinned by SHA; least-privilege workflow tokens (`ci.yml:11`, `release.yml:20`, `:57`, `:119-121`). | Branch protection requires 0 approvals; main's `CLAUDE.md:36` tells agents to merge on green CI; merged PRs #2–#44 have no GitHub review; 26 open PRs unreviewed (HAZARDS.md High 6, hazard 16; QUESTIONS.md A3; KEY_ISSUES.md 8). | Git history, CI runs. No review record after Sept 2026 (`docs/development/reviews`). | Partly |
| **A1.1** Capacity | Free-space check before a single write (`writer.go:395-410`); staging peak (`space.go:25`). | Skipped when free space cannot be read (`writer.go:408`); no span check on main (HAZARDS.md hazard 5). | Job errors. | Partly |
| **A1.2** Backup and recovery infrastructure | The tool's purpose (HIPAA 308(a)(7)(ii)(A)). | — | Copy records. | Supports |
| **A1.3** Recovery plan testing | Verify campaigns; CI hand restore. | No restore-test evidence report. | Verify events. | Partly |
| **PI1.1** Processing specifications | Every package documents itself: manifest with version, hashes, cipher, par2 (`pipeline.go:1788-1830`); RESTORE.txt. | — | Manifest and RESTORE.txt on media. | Supports |
| **PI1.2** Complete and accurate inputs | Scans hash every file in full (`incremental.go:470`); unreadable files and folders are recorded (D99, `scan_problems_test.go`). | Symlinks make a build fail; empty folders are not archived (HAZARDS.md step 9, hazard 10). | Scan records with problems. | Supports |
| **PI1.3** Processing | Build verify (full by default); job end and catalog changes commit together (D102, `durable_completion_test.go`). | Stage verify skips the first tar member (HAZARDS.md hazard 6). | `build_verified` in the manifest (`pipeline.go:1807-1810`). | Partly |
| **PI1.4, PI1.5** Outputs and stored data | Restore checks par2 and the payload hash (`writer.go:901-927`); verify credits only full reads. | HAZARDS.md Highs 1 and 2. | Verify events; restore log. | Partly |
| **C1.1** Identify and maintain confidential information | Encryption and private media per package. | No label of an archive as confidential beyond "encrypted"; catalog plain (K1, K2). | Manifest flags. | Partly |
| **C1.2** Dispose of confidential information | None. | No erasure workflow; keys add-only (§6). | None. | Missing |
| **P1–P3, P5–P8** Privacy: notice, choice, collection, access, disclosure, quality, monitoring | — | The organization's process. | — | Out of tool scope |
| **P4** Use, retention and disposal | Version cap only. | No retention or disposal settings (GDPR 5(1)(e)). | None. | Missing |

---

## 4. OAIS (ISO 14721) and ISO 16363

The README already uses OAIS words: a Package is "the plain-English equivalent of an OAIS AIP" (`README.md:1106-1113`). This section checks that mapping.

### 4.1 Information packages

| OAIS | Obelisk | Notes |
|---|---|---|
| SIP (Submission) | A source folder plus its scan (`folder`, `file` rows; DATABASE.md §2). | No formal SIP and no ingest agreement. Inferred mapping. |
| AIP (Archival) | A package: pax tar, optional gpg, par2, `NAME.manifest.json`, RESTORE.txt, COPY-ID.txt, BagIt tag files (RESTORE_DRILL.md "What each medium held"). | Self-describing on the medium. Each copy on a volume is a replica of the AIP. |
| DIP (Dissemination) | A restore into a new folder (`restore_guard.go:332`); a BagIt export (`bagit.go:209`, `:221`); a Structure Export (`exports.go:105`). | The BagIt export is the hand-off to other repositories (`docs/COMPARISON.md:90-100`). |

### 4.2 Functional entities

| Entity | What Obelisk does | Gap | Rating |
|---|---|---|---|
| **Ingest** | Scan, classify roles, build, build verify (`pipeline.go:1240`; `integrity.go:50`). | No ingest receipt for a producer; symlinks fail a build. | Supports |
| **Archival Storage** | Copies on several volumes, copy IDs, per-copy credit, level-B verify, par2, refresh by re-write behind the gate (`destructive_ops.go:16-35`). | HAZARDS.md Highs 1 and 2; spanned sets cannot be re-verified later (issue #38). No media migration plan feature. | Partly |
| **Data Management** | The catalog: 37 tables, two engines, migrations proved by record equality (DATABASE.md §1, §6). | Catalog plain; growth unbounded (DATABASE.md §5). | Supports |
| **Administration** | Settings, profiles, templates, the delete gate, audit log. | No audit export; one user. | Partly |
| **Preservation Planning** | Format census with risk tiers including `AT-RISK` (`formats.go:34`, `GET /api/census`); escrow of tools and their source on media. | No format migration; no technology watch beyond the census. | Partly |
| **Access** | Search, explore, per-file versions (`main.go:2494`), restore of a package or one file version (`versions.go:391`). | No access log of who viewed what. | Supports |

### 4.3 Representation Information and Preservation Description Information

| Item | What Obelisk records | Where | Gap | Rating |
|---|---|---|---|---|
| **Representation Information** | RESTORE.txt with every command; `docs/RESTORE_RUNBOOK.md`; open formats (pax tar, OpenPGP, PAR2; DEPENDENCIES.md §4); escrow bundle with reader binaries and source. | Every medium. | Escrow sources have blank hashes (`escrow_manifest.json`; DEPENDENCIES.md §5.5). Runbook drift (HAZARDS.md hazard 7). | Supports |
| **Fixity** | SHA-256 per file in the manifest and in `manifest-sha256.txt`; payload and ciphertext hashes in RESTORE.txt; par2; MDC. | Media and catalog. | Write-time read-back from cache (High 1). | Supports |
| **Provenance** | Manifest: `obelisk_version`, `created_utc`, `source_root`, `build_verified`, `cipher`, `key_ref` (`pipeline.go:1788-1815`). Catalog: jobs, audit, verify events, seals. | Media and catalog. | Not in a standard form such as PREMIS events and agents. No agent (user) field. | Partly |
| **Context** | Archive, event, role, collection ID (`file`, `event` rows; manifest `collection_id`). | Catalog; manifest. | Event names are not on media. | Partly |
| **Reference** | Package name, copy ID on each medium (`copy_id.go`), `External-Identifier` in bag-info (`bagit.go:154`). | Media and catalog. | No persistent identifier scheme beyond names and copy IDs. | Supports |
| **Access Rights** | `encrypted`, `private_manifest` flags. | Manifest and catalog. | No rights statement field. | Partly |

### 4.4 ISO 16363 (trustworthy digital repositories)

| Section | What the tool contributes | Gap | Rating |
|---|---|---|---|
| **3. Organizational infrastructure** (governance, staffing, policies, finance) | Nothing; this is about the repository's organization. | — | Out of tool scope |
| **4.1–4.2 Ingest and AIP creation** | AIP built from the source with full verify; manifest and hashes. | No ingest agreement or SIP receipt. | Supports |
| **4.3 Preservation planning** | Format census and risk tiers. | No migration path; no documented preservation strategy per format. | Partly |
| **4.4 AIP preservation** | Multiple copies, fixity checks on a schedule window, par2, refresh. | Highs 1 and 2; no fixity report export per archive. | Partly |
| **4.5 Information management** | Catalog with descriptive data (events, roles, EXIF dates). | No standard descriptive metadata export (beyond BagIt and structure exports). | Partly |
| **4.6 Access management** | Restore and DIP exports. | No access log. | Partly |
| **5.1 Technical infrastructure risk management** | Copies by location and offsite count; SMART; tool escrow; hand restore. | No single-point-of-failure report (DIAGNOSTICS.md); hardware unproven (DEFERRED.md). | Partly |
| **5.2 Security risk management** | Delete gate, source gate, session gate, encryption. | Highs 5–7 in HAZARDS.md. | Partly |

---

## 5. Supply chain

### 5.1 SBOM

- **No SBOM is produced.** `release.yml` has no CycloneDX or SPDX step and the image push sets no `sbom:` (`release.yml:155-170`; DEPENDENCIES.md §5.6).
- **What exists instead.** Release binaries are built with `go build -trimpath -ldflags "-s -w …"` (`release.yml:91-92`). These flags do not remove Go's build info, so `go version -m obelisk-…` should list every compiled module with its version and go.sum hash (inferred; not run on a release asset). `-trimpath` drops local paths. The release job checks out the repo, so VCS data is likely embedded; the escrow step overwrites a tracked file first (`release.yml:76-79`), so `vcs.modified` is likely `true` (inferred).
- The dependency list with licenses is in DEPENDENCIES.md §1–§2.

### 5.2 OpenSSF Scorecard checks (read from the repo, not from a Scorecard run)

| Check | Today | Evidence | Rating |
|---|---|---|---|
| Branch-Protection | Protected, but 0 approvals required | HAZARDS.md High 6 | Partly |
| Code-Review | No reviews on merged PRs #2–#44 | HAZARDS.md hazard 16 | Missing |
| Signed-Releases | No signature, no attestation | `release.yml:71-112`; HAZARDS.md High 5 | Missing |
| Pinned-Dependencies | Actions pinned by SHA; Docker bases by tag; apk and apt unpinned; Node `'24'` | DEPENDENCIES.md §5.2–§5.4; `Dockerfile:15`, `:24`, `:27` | Partly |
| Token-Permissions | `contents: read` by default; write only where needed | `ci.yml:11`; `release.yml:20`, `:57`, `:119-121` | Supports |
| Dangerous-Workflow | No `pull_request_target`; the tag name reaches the shell through `env:` | `release.yml:39-41` | Supports |
| SAST | `go vet` only; no CodeQL or gosec | `ci.yml:49-50`, `:324-325` | Missing |
| Fuzzing | No `func Fuzz` in any test file (grep) | — | Missing |
| Vulnerabilities | No govulncheck; PR #58 reports hits on Go 1.27.0; five patch releases behind | HAZARDS.md hazard 14; DEPENDENCIES.md item 3 | Missing |
| Security-Policy | No `SECURITY.md` | `ls` of the repo root and `.github/` | Missing |
| Dependency-Update-Tool | No Dependabot or Renovate config | `.github/` holds only `workflows/` | Missing |
| Maintained | Active commits and 26 open PRs in Dec 2026 | HAZARDS.md hazard 16 | Supports |
| License | MIT at the repo root | `LICENSE` | Supports |
| CI-Tests | Tests on Linux, Windows, both engines, race job, hand restore | `ci.yml`; HAZARDS.md hazard 7 | Supports |
| Binary-Artifacts | `escrow/obelisk-src.tar.gz` placeholder and four `fixture-file.bin` test fixtures are tracked | `git ls-files` | Partly |

### 5.3 SLSA provenance

- **Build level: none today.** SLSA Build L1 requires provenance that describes how the artifact was built. `release.yml` makes none: no `actions/attest-build-provenance`, no SLSA generator (`release.yml:71-112`; DEPENDENCIES.md §5.6). Whether build-push-action v7 adds a default image attestation was not verified.
- **What is in place for L2–L3.** The build runs on a hosted platform (GitHub Actions) from a tag, after CI passes, with pinned actions. Adding `actions/attest-build-provenance` would give signed provenance from a hosted builder, which is the L2 bar (general understanding). L3 also needs the provenance to be made where the build steps cannot forge it, such as a reusable workflow isolated from the build (general understanding). KEY_ISSUES.md 5 already drafts the attestation step.
- The vision rules releases are "signed by the GitHub workflow with no key held by a person" (vision §4). Keyless attestations fit that (QUESTIONS.md B1).

---

## 6. Tensions with the rulings

### 6.1 Where the rulings and the frameworks pull apart

| Ruling (vision §4) | Pulls against | Why |
|---|---|---|
| Permanent archives; no source change; nothing deleted without a typed word | GDPR Art. 17; 5(1)(e) storage limitation | A data subject may have a right to erasure. Obelisk has no path to erase a package from its media. |
| Write-once media (BD-R; WORM tape) | Art. 17 | Bytes on a written BD-R cannot be removed. On LTFS, a delete changes the index; data stays until overwritten (general understanding). Only destroying the medium or the key removes access. |
| "The tool never modifies source data" | Erasure at source | Correct for Obelisk; erasure at source is the user's job. Obelisk must not become the deleting tool (QUESTIONS.md A5). |
| Keys proven and kept forever; keys only ever added | Crypto-erasure | Keystores merge by union and keep a previous generation (`keystore_lock.go:14-20`); a key sync keeps the union (`pipeline.go:675`). PR #45: "No key is ever removed" (`pr/45:keys_ready.go:16`). A removed key would come back. |
| Once private, always private | (Aligned with Art. 25 and 32) | But the catalog keeps every private name (DATABASE.md §3; K2). |
| Audit log never pruned (DATABASE.md §5) | 5(1)(e) | The audit `detail` holds paths and archive names in free text (DATABASE.md §2 "audit"). Keeping it forever keeps those names forever. |
| HIPAA documentation retention (six years) | GDPR erasure | When both apply, the stricter retention and the erasure right must be balanced by the controller. Art. 17(3) has exceptions, for example legal obligations (general understanding). |

### 6.2 Crypto-erasure

Crypto-erasure means destroying every copy of a key, so the ciphertext it protects is unreadable on every medium, including write-once media. For Obelisk it needs all of the following.

1. **A key used only by the data to erase.**
   - On main, each encrypted build makes its own key (`pipeline.go:1500-1508`). So per-package crypto-erasure is possible in principle.
   - PR #45 switches to one shared current key for every build (`pr/45:keys_ready.go:11-16`; QUESTIONS.md A2). Destroying that key destroys every package made with it. Crypto-erasure of one package becomes impossible, except for a package built with a "separate key" (`pr/45:keys_ready.go:13-15`).
   - Erasure for one person needs a key per data subject, or per archive that holds only that person's data. Obelisk has no notion of a data subject. A wedding archive holds many people.
2. **Every copy of that key destroyed.** Copies Obelisk makes or knows of:
   - both keystores and each `keys.json.prev` (`keystore_lock.go:14-20`);
   - app backups made with `include_keys` (`appbackup.go:178-194`), which are never pruned when automatic (`appbackup.go:888-966`);
   - `pre-restore-<stamp>/` folders, which hold every keystore and are never pruned (`appbackup.go:700-712`; DATABASE.md §4);
   - Recovery Kit `keys/` pages and QR cards (`recoverykit.go:52-73`);
   - the browser cache, since the QR image is served on a GET without `no-store` (`main.go:2574-2588`; KEY_ISSUES.md 6).
   Copies outside Obelisk, which the key rulings require: printed key cards, password-manager entries, plain-text files on other drives (vision §4 "Keys"; PR #45's save-file and prove routes). Obelisk cannot see or destroy these. It can only list them for the user.
3. **No plaintext left beside the ciphertext.** Today these remain after a key is gone:
   - For an encrypted package without private media: the plain `NAME.manifest.json` on the medium, with every file name, its SHA-256 and the source root (`pipeline.go:1788-1802`). Private media is off by default (`pipeline.go:114-120`).
   - BagIt `manifest-sha256.txt` sidecars on non-private media (`docs/COMPARISON.md:94-97`).
   - RESTORE.txt with payload hashes (RESTORE_DRILL.md).
   - par2 files: they protect the ciphertext only (vision §4), so they hold no plaintext. They do carry the payload's file name, which is the package name.
   - Media sidecars `catalog_snapshot.json` and INVENTORY.md with archive names and drive notes (`mirror.go:629-659`, `finalize.go:386-410`).
   - Mirrors: plain file copies, never encrypted. Crypto-erasure does not apply to them.
   - The catalog, its daily backups (up to 11, `catalogdb_backup.go:37-45`), app backups, portable exports, Structure Exports (and "Remove archive" writes a new one first, `removal.go:88-94`), the audit and job text.
   - Per-file hashes let anyone holding a known file confirm it was archived (DATABASE.md §3).
4. **Proof.** An erasure needs a record: which key, which packages, which media still hold unreadable ciphertext, which outside copies the user says they destroyed, and when. Nothing like it exists today.

**Regulators' view (general understanding, hedged).** GDPR does not say how to erase. Encrypted data is generally still personal data for anyone who holds, or can reasonably get, the key. Destroying every copy of a key, so that no one can decrypt by reasonable means, is widely treated as a way to put data "beyond use", especially for backups that cannot be edited. This holds only if the key is truly unrecoverable. With key copies on paper, in password managers and in old app backups, a controller would find that hard to show. Check current EDPB and national authority guidance before relying on it.

**Conclusion.** On main, crypto-erasure of one package is possible in principle (one key per package) but unsupported: keys cannot be removed, and names and hashes stay in plain sidecars and the catalog. With PR #45's shared key it becomes impossible for any package that uses the shared key. Even with a dedicated key, Obelisk can never prove the out-of-tool key copies are gone.

**Options.**
- (a) **Permanent by design.** State in the handbook that Obelisk archives are not designed for erasure, and that data subject to erasure requests should not go into packages (mirrors on rewritable drives can be deleted by the user).
- (b) **An "erasable archive" class.** The archive gets its own key, never the shared key; private media forced on; no plain manifest or BagIt sidecar on media; a gated "erase" flow that removes the key from every keystore and `.prev` with a tombstone so sync never re-adds it, lists every known key copy for the user to tick off, removes catalog records and their backups, and writes an erasure certificate.
- (c) **Physical erasure only.** Rewrite rewritable media without the package; destroy write-once media; record the disposal.

**Recommendation.** (a) now, written into the handbook and the doctrine, because (b) breaks the "keys kept forever" and "permanent archives" rulings and needs Nathan's decision. Keep (b) possible: when ruling A2, keep PR #45's separate-key path, so a later erasable class does not need a new key model. Add (c)'s disposal record anyway, since HIPAA 164.310(d) asks for it (L14).

---

## 7. Gaps and questions

### 7.1 Consolidated gaps

1. No erasure path, and keys cannot be removed (§6; GDPR 17, SOC 2 C1.2, P4).
2. Audit log: no export, no tamper evidence, no user field, reads and key reveals not logged (HIPAA (b), GDPR 5(2)).
3. No retention settings for audit, jobs, kept copies and archives (GDPR 5(1)(e); DATABASE.md §5; QUESTIONS.md K3, K4).
4. Catalog plain and not owner-only on Unix; holds private names (QUESTIONS.md K1, K2).
5. No unique user ID and no named operator (HIPAA (a)(2)(i), SOC 2 CC6.2).
6. No idle timeout and no sign-out (HIPAA (a)(2)(iii)).
7. No TLS or documented reverse proxy off loopback (HIPAA (e), SOC 2 CC6.6).
8. Unsigned releases, no SBOM, no provenance (§5; HAZARDS.md High 5).
9. No govulncheck, SAST beyond vet, fuzzing, SECURITY.md or update bot (§5.2).
10. No required code review; agents told to merge (SOC 2 CC8.1; HAZARDS.md High 6).
11. "Verified" at write reads cache; publish not durable (HAZARDS.md Highs 1, 2) — weakens every integrity row.
12. No restore-test evidence report or fixity report per archive (HIPAA 308(a)(7)(ii)(D), GDPR 32(1)(d), ISO 16363 4.4).
13. No records-of-processing export (GDPR 30).
14. No disposal record for media (HIPAA 164.310(d)(2)(i)).
15. Provenance not in a standard form (OAIS PDI, PREMIS).
16. Private media off by default; plain manifests list names on encrypted media (GDPR 25, 32(1)(a)).

### 7.2 Questions for Nathan

Each is a decision. QUESTIONS.md uses A–K; these continue as L.

**L1. Is Obelisk ever meant to erase an archive?**
- (a) No: archives are permanent; the handbook says so and warns against packaging data subject to erasure. (b) Yes, through an opt-in "erasable archive" class (§6.2 option b). (c) Physical erasure only.
- **Recommendation: (a) for the beta and v1.0, with (b) kept possible.** It keeps the rulings intact today and does not close the door.

**L2. Can a key ever be destroyed?** Keystores are add-only (`keystore_lock.go:19-20`); PR #45 says no key is ever removed.
- (a) Never. (b) Only for a key marked "erasable" at creation, behind a typed word, with a tombstone and a certificate. (c) Any key, behind a typed word.
- **Recommendation: (a) until L1 is answered; then (b) if L1 is (b).** Removing a key loses data forever; it should exist only for keys made for that purpose.

**L3. Shared key and erasure (ties A2).**
- (a) Shared key only. (b) Shared key by default, plus PR #45's separate key per package kept as a supported path. (c) A key per archive.
- **Recommendation: (b).** It keeps A2's recommendation and leaves crypto-erasure possible for the packages that need it.

**L4. Should the audit log be exportable and tamper-evident?**
- (a) As now. (b) A hash chain over entries, an export with the chain head, and the head written into each daily backup. (c) As (b), plus the head printed on each sealed medium's INVENTORY.md.
- **Recommendation: (b).** It turns the log into evidence at low cost. (c) can follow.

**L5. Which reads should be audited?**
- (a) None. (b) Key reveals and QR views, exports, restores (already), sign-ins and sign-in failures. (c) Every API read.
- **Recommendation: (b).** These are the reads an auditor asks about; (c) would flood the log.

**L6. Session timeout and sign-out.**
- (a) As now (24 h, no sign-out). (b) A sign-out button now, and an idle timeout setting: off by default on loopback, on (for example 15 minutes) when bound off loopback. (c) An idle timeout always on.
- **Recommendation: (b).**

**L7. Who did it?**
- (a) No operator field. (b) Record the OS account name and the sign-in kind (link, `-signin`, token) on each audit entry. (c) Multi-user accounts.
- **Recommendation: (b) now; (c) after v1.0 if a business edition needs it.**

**L8. Non-loopback use.**
- (a) Document a reverse proxy with TLS (for example Caddy) as the only supported LAN setup, and warn at start when bound off loopback. (b) Built-in TLS. (c) Refuse non-loopback outside the container.
- **Recommendation: (a)**, with KEY_ISSUES.md 7's Docker fixes.

**L9. Retention settings.**
- (a) Keep all forever. (b) Keep audit and versions forever; cap job rows (K3); add a per-archive "review by" date that reports only and never deletes. (c) Age-based pruning of everything.
- **Recommendation: (b).** It answers storage limitation with a review, not an automatic delete.

**L10. Private media by default for encrypted packages.**
- (a) As now (off). (b) On by default whenever a package is encrypted. (c) Always on, no setting.
- **Recommendation: (b).** An encrypted package with a plain list of names beside it surprises users; this ties to K2 and K6.

**L11. How the project describes itself in regulated settings.**
- (a) Say nothing. (b) A handbook page, "Using Obelisk where HIPAA or GDPR applies", listing what it supports and what it does not, never the word "compliant". (c) Leave it to this audit file.
- **Recommendation: (b).** Users will ask; a plain page stops a false claim.

**L12. Supply-chain set before the beta.**
- (a) Signing only (B1). (b) Attestations, an SBOM per release (CycloneDX or SPDX from the module list), govulncheck blocking in CI, and `SECURITY.md`. (c) As (b), plus the Scorecard workflow, CodeQL and fuzz tests for the tar and manifest parsers.
- **Recommendation: (b) before the beta, (c) before v1.0.**

**L13. FIPS 140.**
- (a) State plainly that Obelisk uses GnuPG, which is not, as a rule, FIPS-validated. (b) Document how to point Obelisk at a validated OpenPGP build. (c) Ship a validated module.
- **Recommendation: (a).** (c) conflicts with stock-tool restore.

**L14. A disposal record for media.**
- (a) None. (b) A "disposed" volume state with date, method and a typed reason, kept in the audit; Obelisk still never wipes. (c) Obelisk wipes media.
- **Recommendation: (b).** (c) would break the "never delete without the app and a typed word" spirit and add risk.

---

## Counts

| Framework | Supports | Partly | Missing | Out of tool scope |
|---|---|---|---|---|
| HIPAA (21 rows: 164.312, 164.308(a)(7), 164.310(d)) | 5 | 11 | 4 | 1 |
| GDPR (14 rows) | 2 | 7 | 3 | 2 |
| SOC 2 (21 rows) | 4 | 11 | 4 | 2 |
| OAIS and ISO 16363 (20 rows: entities, PDI, 16363) | 7 | 12 | 0 | 1 |
| Supply chain (Scorecard, 15 rows; SBOM and SLSA provenance are also Missing, §5.1, §5.3) | 5 | 3 | 7 | 0 |
