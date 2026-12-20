# Obelisk — Whole-Repository Review Brief for Claude

**Prepared:** 2026-09-22  
**Purpose:** Give a fresh reviewer a precise, non-authoritative description of what has been built, what has been reviewed/published, what remains bounded or unqualified, and what to inspect for accuracy, completeness, and missing test coverage.

> **Evidence boundary:** This document summarizes owner-reported Codex execution results and repository/history records supplied in the working conversation. It is **not** a substitute for reading the current repository, current reports, tests, manifests, release assets, or live Git state. The reviewer must verify current source and records directly. If repository evidence conflicts with this brief, the repository/current execution wins.

## 1. Product intent

Obelisk is intended to be an open-source archival inventory, backup, recovery, and media-management utility for users whose data already exists across local folders, external drives, NAS storage, offline media, tape, optical media, and other locations.

Core product principles:

- Inventory existing storage without implying that enrollment copies, moves, deletes, or reorganizes originals.
- Treat **content identity** and **physical occurrences** as separate concepts.
- Support discovery by name, path, folder/project, hash, version, and storage medium, including offline locations.
- Make uncertainty explicit: **unknown is not zero; offline is not lost; copied is not verified**.
- Preserve source files, known-good destinations, configuration, catalogs, and keys across supported failure cases.
- Keep Guided / Studio / Expert as disclosure levels, not different preservation guarantees or permissions.
- Build toward progressively qualified workflows rather than claiming universal support ahead of evidence.

Intended high-level workspaces:

- **Library** — inventory storage, browse/search recorded holdings, compare known copies, organize projects.
- **Back Up** — reviewed recurring/incremental copy workflows.
- **Archive** — packaging, media queues, verification, tape/optical operations.
- **Find** — search names/paths/hashes/versions/occurrences and plan recovery.
- Shared utilities: Activity, Devices & locations, Settings.

## 2. Current reported source checkpoint

Most recent owner-reported published source checkpoint:

```text
Branch:
feat/windows-comparison-alpha-package

Implementation commit:
be6f60f178c793835cdbad82c9f774f61fd4071d

Evidence / verified remote / current next-task base:
4878a2d14c74e4f3ab2e30a5de55b6df5c63ef16
```

Owner reported local HEAD, remote-tracking ref, and fresh live lookup all matched the evidence SHA at publication. Verify this live state instead of assuming it.

## 3. Current local test package / draft release

Most recent reviewed local Windows comparison package:

```text
0.9.0-dev-comparison-package.e3d9bef998a2-windows-amd64-local.zip
```

Expected SHA-256:

```text
33d1d9e5087c35aca23606957777f3d13ff8267de798c9848c79ada4697f00d2
```

A previous, inventory-only package is intentionally retained separately:

```text
SHA-256:
f25125c46acca5635b2297305d849888fbded129281708875a64289c4b22c5de
```

The comparison ZIP reportedly underwent package integrity/member checks, extracted-package tests, generated-pair inventory and comparison walkthroughs, browser sessions, source locking while viewing/comparing, second-reader failure and clean reopen controls, split-stop and actual typed-console stop, and a separate offline build that was byte-identical.

A later release preflight reportedly established that all 22 archive members passed integrity checks, a fresh OFF/OFF → OFF/ON smoke walkthrough passed, and exactly three draft assets were uploaded and downloaded with matching hashes: the ZIP, `SHA256SUMS.txt`, and `TESTING.md`.

The GitHub release is intentionally still an **unpublished draft / prerelease**. Public binary distribution has not been authorized.

## 4. Implemented and reviewed feature slices

### 4.1 Configuration read / initialization safety

Published and reviewed scope includes:

- fail-closed configuration reads;
- checked configuration updates;
- deliberate first use using `-init-config`;
- initialization that **continues serving** instead of initialize-and-exit;
- no-replace first publication using hard-link semantics on the application-state/configuration filesystem;
- preservation of late-arriving files, directories, symlinks, and dangling-symlink entries;
- ordinary update behavior kept separate from initialization behavior;
- truthful post-publication error classification;
- Docker/Compose first-use documentation covering bootstrap, stop/wait, and normal restart.

Important retained boundary: hard-link support applies to the application-state/configuration filesystem used by initialization; it is **not** a universal requirement for source disks, backup destinations, Blu-ray, or tape.

Do **not** infer Docker runtime qualification, power-loss guarantees, arbitrary filesystem support, or broad concurrency safety.

### 4.2 Job-state loading safety

Published and reviewed scope includes:

- complete job-state validation before adoption;
- startup error propagation;
- protection against stale writes after refused loads;
- handling invalid/null records without panic;
- restore validation before replacement;
- canonical restore-member handling;
- rejection of noncanonical names and duplicates before publication;
- targeted recheck of the restore-member bypass.

The review process caught and corrected a real restore-member validation bypass where `./jobs.json` or `Jobs.json` could replace good job history before rejection.

### 4.3 GUI preview and Figma alignment

A runnable GUI preview was built and aligned against exported design references.

Implemented/reviewed areas include:

- application shell;
- Library;
- Find functionality;
- Smith Wedding / project comparison view;
- Evidence Inspector;
- keyboard navigation and skip-to-content behavior;
- static demo mode;
- synthetic-data isolation.

The original local Figma source remains intentionally preserved and excluded from publication. The actual design file was not directly renderable by Codex; readable PDF/PNG references were used instead.

Design caveats:

- teal/light presentation remains provisional;
- not every Figma screen/state exists as a readable reference;
- polished buttons must not imply backend operations are actually enabled;
- Back Up / Archive / all utilities are not fully represented by the accepted GUI slice.

### 4.4 Read-only native catalog integration

Published and reviewed scope includes:

- Library, Find, and inspector reading persisted synthetic native catalogs;
- a bounded read-only adapter;
- recorded source paths treated as text rather than opened automatically;
- refusal of unsupported advanced sections;
- explicit unavailable state for live capacity, parity, availability, and current verification;
- exact native-ID transport through native reader, protocol, Node, browser, selection, and lookup;
- failure propagation so a reader failure does not leave a successful bootstrap displayed;
- corrected bounded stop-command parsing.

Review findings corrected in this slice:

1. reader failure previously left a successful catalog bootstrap displayed;
2. large native IDs could lose JavaScript precision and select the wrong evidence;
3. `stop` split across input chunks was ignored.

### 4.5 Disposable inventory producer

Published and reviewed scope includes:

- bounded inventory of small, quiescent, generated Windows folders;
- creation of a **new** native catalog;
- no-replace output publication;
- browsing the produced snapshot through the accepted read-only viewer;
- source/output separation;
- exact supported filename transport;
- explicit handling of malformed encoded names;
- search fidelity for supported newline/control-character cases;
- optional `.DS_Store` exclusion;
- durable scope disclosure;
- canonical scope-key validation.

`.DS_Store` contract:

- default OFF;
- when enabled, exclude regular files named exactly `.DS_Store`;
- nested matching files can be excluded;
- do not delete or modify source files;
- do not broaden to all hidden files, sidecars, directories with the same name, or unrelated metadata;
- reopening the catalog must preserve whether scope was OFF, ON, or UNKNOWN and the observed exclusion count where supported.

Compatibility boundary:

- newer scoped catalogs require the corrected compatible reader;
- the identified older reader refuses them;
- supported older unscoped catalogs retain UNKNOWN scope;
- do not strip metadata or silently migrate catalogs merely to satisfy an older reader.

### 4.6 Windows developer-alpha packaging

A Windows x64 package was created so a tester does not need Go, Git, or the repository checkout.

Current declared prerequisites:

- Windows x64;
- Node 24 x64;
- PowerShell 5.1;
- a browser.

The package can generate expendable fixtures, inventory them, view snapshots, stop, and reopen.

Second-machine qualification remains intentionally deferred by the owner.

### 4.7 Multi-snapshot Library / Find

Published and reviewed scope includes:

- two fixed snapshots in one read-only session;
- A / B / All filtering;
- exact snapshot-qualified record selection;
- per-source scope and observation time;
- duplicate input refusal;
- failure handling;
- visible Snapshot A/B labels across Library, Find, summaries, selectors, totals, and inspector attribution.

A substantive review found a source-label ambiguity when two snapshots shared the same basename. That was corrected and targeted-rechecked.

Important boundary:

- Snapshot A/B are session qualifiers, **not persistent storage identity**.
- Search results from multiple snapshots are not automatically deduplicated into one content object or treated as independently verified copies.

### 4.8 Recorded-snapshot comparison

Published and reviewed scope includes:

- explicit user-selected reference snapshot;
- accepted supported root alignment;
- exact relative-path comparison;
- comparison based on complete recorded sets rather than search pages;
- filters;
- two-sided evidence;
- support for these result classes:
  - recorded checksum agreement;
  - recorded difference;
  - inconclusive recorded pair;
  - only recorded in reference;
  - only recorded in counterpart.

The comparison intentionally uses **recorded evidence**, not live source verification.

Important semantic boundaries:

- record IDs do not define correspondence;
- basenames do not define correspondence;
- matching sizes/timestamps alone do not prove same content;
- missing counterpart record does not automatically mean the physical file is absent;
- exclusions and UNKNOWN scope remain visible;
- comparison does not prove drives are synchronized or copies are independent protection.

### 4.9 Comparison-capable Windows package

A newer Windows package was created to dogfood generated paired sources, separate inventories, multi-snapshot Library/Find, comparison, scope-aware `.DS_Store` examples, and stop/reopen behavior.

Reviewed ZIP:

```text
33d1d9e5087c35aca23606957777f3d13ff8267de798c9848c79ada4697f00d2
```

The earlier inventory-only ZIP remains preserved and separate.

## 5. Safety/history work already present before the recent GUI/package sequence

Repository records indicate prior accepted or published slices involving:

- rejected catalog reads not falling through to empty replacement;
- no delete-existing-destination fallback after failed rename;
- checked batch/job completion and truthful completion/UI behavior;
- keystore validation/conflict handling;
- Windows TAB filename fixture correction;
- containment around a Windows external-tar content-verification problem.

The reviewer must inspect the actual current ancestry and records rather than infer that all older work is merged to `main` or universally applicable.

## 6. Known unresolved or deliberately deferred areas

These should be assessed for accuracy and completeness, but **not automatically treated as defects in the current test package**.

### 6.1 Production-scale inventory and persistent storage management

Still outside the currently demonstrated package:

- arbitrary user-selected production folders;
- persistent storage registration;
- durable storage identity/history across reconnects;
- incremental inventory refresh;
- large collection scale qualification;
- concurrent inventory writers;
- hostile-filesystem races;
- ACL qualification;
- power-loss qualification;
- production catalog mutation workflows.

### 6.2 Multi-snapshot identity/history

Current A/B labels are session-only.

Still to scope/implement/qualify:

- durable identity for storage/snapshot history;
- persistent registry of known storage;
- long-term mapping of repeated inventories;
- semantics for history, refresh, and superseded observations;
- cross-catalog occurrence aggregation beyond the current bounded two-input session.

### 6.3 Comparison and reconciliation beyond recorded evidence

Current comparison is read-only and recorded-snapshot based.

Still outside scope:

- live reread/verification of sources;
- persistent comparison decisions;
- automatic or reviewed registration of matching copies;
- synchronization;
- reconciliation/migration operations;
- selecting authoritative versions;
- deletion/deduplication;
- proving independent protective copies.

### 6.4 Back Up and Recovery

The GUI architecture includes Back Up, but the recent package does not establish a complete production backup workflow.

Need source mapping and qualification for:

- plan/review/execute copy workflows;
- incremental/recurring backups;
- source/destination boundary enforcement;
- retention/history;
- cancellation/retry behavior;
- destination verification;
- recovery into a separate target;
- byte/name comparison after recovery;
- app state / catalog / configuration / key recovery.

Existing files such as `incremental.go`, `mirror.go`, `recoverykit.go`, `writer.go`, etc. should be treated as evidence that backend work may already exist—not as proof that the complete user workflow is qualified.

### 6.5 Archival packaging / external helpers

Repository contains archival-related code such as BagIt, verification, encryption/recovery, PAR2/dvdisaster integration, optical/tape code, etc.

Current tool inventory reported:

- Node 24.19.0 present;
- PATH Go 1.27.0;
- retained Go 1.26.8;
- Git 2.55.0;
- Windows bsdtar 3.5.2;
- alternate GNU tar 1.35;
- Chrome 153.0.8010.48 found through file metadata;
- GPG not found in bounded search;
- PAR2 not found;
- C compiler not found;
- Docker not found;
- inspected optional/media helpers not found.

Tool presence is not integration qualification.

The reviewer should inspect how helpers are discovered/selected, what happens when they are missing, whether failure remains non-destructive and truthful, and whether docs match actual helper behavior.

### 6.6 Windows external-tar Unicode

A historical Windows external-tar Unicode compatibility problem remains a distinct workstream.

Recent inventory/search filename fixes **must not be assumed to close archive/tar Unicode round-trip behavior**.

The current containment reportedly refuses unsafe Windows external-tar builds where effective content verification would be disabled. The actual Unicode compatibility implementation should be inspected and classified accurately.

### 6.7 Race / concurrency / atomicity / persistence

Still not globally qualified:

- Windows race detector;
- multi-store atomicity;
- concurrent writers;
- retained generations;
- cross-file restore/setup transactions;
- GenerateKey/catalog coordination;
- broad ACL behavior;
- power loss;
- malicious same-principal interference.

Some bounded persistence protections are already reviewed. Do not conflate bounded fixes with global atomicity.

### 6.8 Docker / container deployment

Configuration docs were reviewed for consistency, but Docker runtime was not available in the relevant review.

Current tool inventory also reported Docker not found.

Need separate runtime evidence before claiming image build, Compose lifecycle, volume semantics, hard-link capability on chosen mounts, restart behavior, or containerized recovery behavior.

### 6.9 Linux / macOS

The repo contains multiple platform-specific files for device identity, directory sync, disk free, mounts, memory/CPU, etc., and recent work reported Linux/macOS cross-build/vet in some slices.

That is **not native runtime qualification**.

Need to assess path semantics, case/Unicode behavior, permissions, symlink/mount boundaries, package/runtime behavior, metadata preservation, and platform-specific filesystem edge cases.

### 6.10 Physical media / tape / optical

Product direction:

- one generation-independent streaming/buffering/preservation architecture;
- LTO-8 is the first owned physical qualification target, **not the product generation limit**;
- intended support envelope includes LTO-1 through LTO-10/future capability-based extensions where practical;
- drive/media/OS/driver/backend combinations must be qualified explicitly;
- Blu-ray is a separate media workflow.

Required ring-buffer properties include bounded memory, configurable prefill, backpressure, slow/fast consumer handling, short input/EOF, read/write failure handling, cancellation, blocked-I/O limits, cleanup, and truthful throughput measurements.

No simulation result should be treated as qualification of a physical tape drive.

The first real-media qualification workflow should eventually prove:

```text
identify exact drive/HBA/media
→ preflight
→ build/verify package
→ buffered write
→ checked closure
→ reload/reread
→ locate
→ restore
→ compare expected names/bytes
→ independent recovery
```

No real tape/disc write should be performed merely for this review.

### 6.11 PR-04 source/destination boundary work

Historical records say substantial PR-04 source/destination-boundary work was developed on an earlier machine but was not found as a published/recovered candidate on the new desktop at the time of that audit.

Reviewer should determine current truth:

- Has that work since been recovered?
- Has equivalent logic landed through later changes?
- Are the intended guarantees covered elsewhere?
- Is it still genuinely missing?

Do **not** reconstruct PR-04 from prose during review.

### 6.12 Second-machine / clean-machine qualification

Explicitly **DEFERRED_BY_OWNER**.

Do not treat this as forgotten or completed.

The current developer packages have been tested on the development machine and relocated/extracted environments, but this is not the same as qualification on another Windows PC or a clean VM.

### 6.13 Historical Windows security alert

One Windows security alert occurred during a publication/receipt workflow. A subsequent full/offline scan was reported negative.

The exact historical alert classification remains unresolved.

Do not call it confirmed malware or confirmed false positive; do not disable Defender or add exclusions for review; do not replay suspicious commands merely to reproduce it.

Assess release/security implications from actual current artifacts and platform warnings.

## 7. Current release posture

A GitHub **unpublished draft prerelease** was prepared for the Windows comparison package.

Reported draft properties:

- targets source checkpoint `4878a2d14c74e4f3ab2e30a5de55b6df5c63ef16`;
- marked prerelease;
- no public release publication performed;
- three assets: comparison ZIP, `SHA256SUMS.txt`, `TESTING.md`;
- uploaded assets were downloaded and hash-verified;
- no public binary distribution has been authorized.

The existing public GitHub release visible before this draft was an older `v0.9.1` release with preexisting platform ZIP assets. Do not confuse that older release with the new comparison developer preview.

## 8. What I want Claude to review

Perform an independent whole-repository review against the **actual current repository**, current documentation, current feature branch ancestry, tests, package source, and review records.

### A. Accuracy of this brief

For every major section above, classify it as:

- Accurate;
- Accurate but incomplete;
- Stale/superseded;
- Misstated;
- Not verifiable from current repo/evidence.

Give source/report anchors.

### B. Completeness of the implemented product map

Identify meaningful implemented capabilities that this brief omits, especially backend features that already exist but are not connected to the new GUI, safety behavior already implemented but not represented in the recent package, recovery/backup/media features with real existing code and tests, legacy functionality accidentally omitted from the new package, and important CLI/API workflows not surfaced in the GUI.

Do not promote a source file to “complete feature” merely because it exists.

### C. Missing or misleading release claims

Review README, handbook, release checklist, release workflow, package documentation, draft TESTING/checksums if available, version labels, and “supported” or “verified” wording.

Identify any place that could make a reasonable tester believe live verification happened when only recorded evidence was compared; production data is safe when only generated data was qualified; another OS is supported from cross-build alone; tape/optical support is qualified because code exists; or missing-helper paths passed because they were skipped.

### D. Test gaps

Produce a prioritized test-gap matrix.

For each gap include:

```text
Area
Current evidence
Missing evidence
Risk if wrong
Smallest meaningful test
Whether it needs source change
Whether it needs another machine / VM / helper / real hardware
Suggested release gate: block alpha / block beta / block stable / informational
```

Pay particular attention to package extraction and downloaded unsigned-script behavior; actual unsupported Node version rather than simulated version input; second-machine / clean-machine run; special-character filenames on native Linux/macOS; case-sensitive filesystem behavior; symlink/reparse/junction/mount boundaries; ACL-denied enumeration; filesystem mutation during inventory; interruption/cancellation; large catalogs and search scale; memory/resource limits; malformed/adversarial catalogs; multiple catalogs beyond two; persistent identity/history; comparison with incomplete/UNKNOWN scopes; recovery verification; external tar Unicode; helper integration; Windows race; Docker; CI; and physical media.

Do not require all of these for the current developer preview. Assign the correct release stage.

### E. Security review

Perform a practical security pass over local HTTP server exposure, path handling, arbitrary file read risk, adapter execution, subprocess handling, archive extraction, catalog parser bounds, search/query transport, large integer identity, command parsing, temporary files, executable/helper discovery, shell quoting, release/package scripts, secrets/token handling, configuration bootstrap, backup/restore archives, and untrusted filenames/Unicode.

Do not weaken security settings or run destructive proofs.

### F. Data-integrity review

The most important question:

> Could any supported operation silently destroy, overwrite, omit, misidentify, misattribute, or incorrectly certify user data or evidence?

Inspect configuration, catalog loading, job loading, catalog generation, no-replace publication, restore, backup/copy, comparison, migration, keys, archive packaging, helper failures, and incomplete operations.

Distinguish current package paths, existing backend but unexposed paths, and future/unimplemented workflows.

### G. Architecture / maintainability

Assess whether the recent GUI/package work duplicates domain logic in JavaScript that belongs in Go; creates a parallel catalog model; risks divergence between packaged and source behavior; preserves native catalog authority; creates excessive review/evidence complexity; and has clear boundaries between product code, developer-preview code, packaging code, and historical review records.

Recommend consolidation where useful, but do not propose a framework rewrite merely for taste.

### H. Documentation and contributor readiness

Assess whether a technically competent community contributor can determine what Obelisk is; what currently works; what is experimental; how to build/test; how to report bugs; where tests/evidence live; what not to use on production data; how to add platform/media support; and what standards or invariants must not be weakened.

Identify missing CONTRIBUTING/testing/release/security documentation.

### I. Release recommendation by scope

Do **not** give one vague “ready/not ready” answer.

Give separate readiness for:

1. source-only developer collaboration;
2. Windows generated-data developer preview;
3. Windows inventory/search alpha for expendable real-world copies;
4. Windows production inventory/search;
5. backup/recovery beta;
6. stable backup/recovery;
7. Linux inventory/search;
8. macOS inventory/search;
9. Docker deployment;
10. tape;
11. optical/Blu-ray.

For each include:

```text
Current status
Evidence that exists
Blocking evidence/features
Nonblocking improvements
Smallest next milestone
```

## 9. Reviewer rules

- Read current repository instructions and current living records first.
- Treat current source/commit identities as authoritative over historical chat prose.
- Do not replay completed review cycles solely because this is a fresh Claude session.
- Do not modify code unless separately authorized.
- Do not merge, tag, publish, install helpers, alter security settings, or touch real archive/media.
- Distinguish source inspection from execution.
- Distinguish author results, Codex reviewer results, owner reports, and your own execution.
- Do not combine overlapping test counts.
- Do not treat skips as passes.
- Do not infer platform or hardware qualification from cross-builds.
- Do not treat AI review as human/security certification.
- Preserve historical reports rather than rewriting old verdicts.
- Prefer one consolidated list of actual findings over repeated style-only observations.

## 10. Desired output

Create one dated whole-repository review report containing:

1. Executive summary.
2. Verified current repository/branch/HEAD state.
3. Accuracy check of this brief.
4. Feature map: implemented / integrated / reviewed / packaged / qualified.
5. Material correctness and data-integrity findings, ordered by severity.
6. Security findings.
7. Test-gap matrix by release stage.
8. Platform/support matrix.
9. Packaging/release assessment.
10. Documentation/community-readiness assessment.
11. Recommended next 5 bounded milestones.
12. Clear list of claims the project can safely make today.
13. Clear list of claims it should **not** make yet.
14. Exact checks you executed versus evidence you only reviewed.
15. Remaining limitations.

If no material defect is found, say that explicitly but still identify evidence gaps.

Do not edit code during this review. Stop with the report and a concise handoff for the owner.
