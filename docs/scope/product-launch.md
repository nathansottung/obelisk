Status: IN PROGRESS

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

NOT DONE: sections 5 through 9.
