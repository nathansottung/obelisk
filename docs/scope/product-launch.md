Status: COMPLETE

# Scope: product-launch

Started: 2026-12-09T22:08:31-05:00

Based on main at `dd271ca`. Decision IDs refer to the [ledger on the open workflow branch](https://github.com/nathansottung/obelisk/blob/009deebed96f1a9f41658b48855a622a0320230e/docs/DECISIONS.md). Proposed behavior and tests require a later implementation prompt.

## 1. What it does

A small public site helps someone decide whether Obelisk is ready for their archive. It explains the tested platforms, shows how to try it on copies, links to the official release and explains how to get files back with standard tools. People can support maintenance through a donation or a separately approved paid offering. The announcement invites bounded beta feedback and says which checks remain open.

## 2. Rulings and tensions

- **D02, D05, D11–D13, D32, D40–D41, D67, D69–D70, D95, D109, D119.** Describe evidence for the exact published build. Report cross-builds, automated tests and real hardware drills distinctly. Blu-ray, LTO and originals follow their gates in order. A checksum without a trusted provenance decision does not establish who produced an artifact.
- **D33–D36, D45, D59, D75–D81, D98, D107.** Keep core restore independent of subscriptions, sites and accounts. Preserve existing license commitments and formats. Payment or promotion cannot require archive upload, key disclosure, or activating a parked capability.
- **D53–D54, D62–D65, D118.** Use plain instructions with visible expected results and current UI labels. State what a user can safely try, which systems are supported and how to report a problem without exposing filenames, paths or keys.
- A paid edition, donations, domain ownership and message timing are proposed. Nathan must approve the model, copy and timing before any public action.

## 3. User flow and screen text

| Step | Proposed copy and behavior |
| --- | --- |
| obeliskarchive.net home | “Check and restore your own backups.” Explain the evidence scope, supported systems and present release status using the exact qualified build. At pre-release, display “Try it on copies. Keep your originals and another backup.” |
| Download | “Download the tested beta.” Show exact version and commit, platform, build status and verified download instructions. Link to the canonical release and current known issues. If there is no qualified beta, display “Beta is still being tested” and link to source and test notes. |
| Try it | “Try your first backup on copies.” Send users to the handbook steps with a disposable test archive, scratch destination, verified copy and short restore drill. Provide a help route that asks only for redacted diagnostics. |
| Get files back | “Restore without Obelisk.” Link to the runbook and what to gather before starting. Keep this path available independently of payment or site accounts. |
| Support maintenance | “Support development.” If donations are approved, display provider, purpose and fee information on an optional page. If paid support or a paid edition is approved, publish a plain comparison and state which version the instructions refer to. |
| r/DataHoarder | Draft an owner-reviewed post titled “Obelisk beta: testing long-term backup and restore on copies.” State maintainer affiliation, tested limits, known gaps, exact release and a request for useful and redacted feedback. Check community posting rules at send time. Nathan decides whether and when to post. |

## 4. Catalog and schema

The site, funding page and announcement require no catalog change, account data or local phone-home behavior. Build a static release manifest outside the catalog with version, commit, qualification matrix, artifact URLs and checksums, and links to relevant hand-restore evidence. If a hosted donation uses a third-party provider, keep payment identity at the provider. Any future paid-edition state needs its own design and privacy review. Core archive and recovery data remain readable under the existing license and format contract.

## 5. Code and publication touchpoints

| Area | Current entry points | Proposed seam |
| --- | --- | --- |
| Versioned binaries and checksums | [.github/workflows/release.yml:31](../../.github/workflows/release.yml#L31), [.github/workflows/release.yml:76](../../.github/workflows/release.yml#L76) | Export exact tag/commit and artifact manifest. Resolve signing/provenance as a release task and keep prereleases off stable/latest. |
| Platform evidence | [README.md:138](../../README.md#L138), [.github/workflows/ci.yml:20](../../.github/workflows/ci.yml#L20), [RELEASE_CHECKLIST.md:62](../../RELEASE_CHECKLIST.md#L62) | Maintain a release-specific matrix where a successful cross-build never implies runtime qualification. Refresh historical qualifications before launch. |
| Evidence and instructions | [docs/ROADMAP.md:230](../ROADMAP.md#L230), [docs/RESTORE_RUNBOOK.md:44](../RESTORE_RUNBOOK.md#L44), [docs/handbook/01-install-and-first-run.md:1](../handbook/01-install-and-first-run.md#L1), [docs/KNOWN_ISSUES.md:1](../KNOWN_ISSUES.md#L1) | Publish a copies-only quick start, recovery and problem report link alongside each qualified build. |
| Rights and funding | [LICENSE:1](../../LICENSE#L1), [README.md:1411](../../README.md#L1411), [escrow_manifest.json:1](../../escrow_manifest.json#L1) | Preserve MIT notice and third-party terms. Establish the owner and payment model before adding site links or commercial copy. |
| Site and announcement | No site repository or publication workflow identified in this scope | Separate deploy and approval. Use source-controlled public copy and only a verified canonical GitHub release link. |

## 6. Acceptance tests

Start with checks that fail on the missing site or on a fixture with inconsistent evidence.

- **TestLaunchManifestMatchesReleaseCommit** reads a candidate site's manifest and release metadata. It fails if an artifact, embedded version or checksum does not match, if a tag is missing, or if a pre-release is marked stable.
- **TestLaunchClaimsMatchEvidence** fails if the site calls an untested cross-build supported, if a hardware feature has no qualifying drill, or if its tested limits differ from the published qualification matrix.
- **TestLaunchQuickStartRestoresWithoutAccount** follows the published instructions on a qualified scratch system, then restores a fixture using the runbook and verifies file hashes without an account, network or purchase.
- **TestLaunchLinksAndAccessibility** checks release, source, license, known issues, handbook and restore links on a staging build. Keyboard and screen-reader smoke checks must convey release state and link purpose.
- **TestLaunchSiteDoesNotCollectArchiveData** checks the public pages and support flow for upload prompts, seeded private diagnostics or third-party tracking before the user selects an external payment link.
- **TestLaunchAnnouncementGate** uses an unpublished draft against a checklist for release proof, attribution, limits, license, community rules and written owner approval. An incomplete gate must keep it in draft.

## 7. Data risks and controls

- Promotional wording can encourage use on sole copies. Make the copies-only beta limit visible above the download, and keep public claims tied to current evidence.
- Lookalike links or stale artifacts can lead to unexpected binaries. Use canonical HTTPS links and fingerprints for the exact build. Keep checksum transport and signing claims distinct.
- Public issue reports can expose paths and keys. Provide a redaction template and describe what can safely be shared. Keep any uploaded diagnostic out of a marketing site.
- Payment or domain failure must not impair archive access. Keep the local recovery path operational without hosted services or a license server. Link source and runbook from the official repository too.
- Selling or posting before startup, filesystem and recovery gates pass would increase exposure. Use a private staging run and a named owner gate before activating the domain, checkout or community post.

## 8. Questions for Nathan

| Question | Options | Recommendation |
| --- | --- | --- |
| Funding model | Donations, paid support, or paid edition | Start with optional donations once proof and operations are ready. Evaluate paid support before splitting features. |
| Domain ownership | Existing owner, project org, or alternative | Verify ownership and renewal responsibility. Keep the canonical repository and release independent of the domain. |
| Announcement timing | Invite a small copies-only beta, or wait for a public launch | Run a bounded invitation after beta evidence. Reserve broad promotion until the Blu-ray, LTO and originals sequence passes. |
| Support surface | GitHub issues only, mailing list, or hosted help | Start with issues and a redaction template. Document that support cannot accept archive contents or keys. |
| Release authenticity | Checksums, signed attestations, or platform signing | Keep checksums, choose a provenance plan per platform, and disclose what verification evidence each release actually provides. |

## 9. Size and prompt sequence

**M** for the site and launch materials, excluding qualification fixes and any paid edition. Proposed prompts: P-L1 evidence matrix and exact release checklist; P-L2 static site and independent restore path; P-L3 publication rehearsal, link and accessibility checks; P-L4 funding and announcement copy for owner approval. Any paid edition is a separate scope with its own maintenance and recovery contract.

Completed: 2026-12-09T22:09:35-05:00
