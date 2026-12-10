Status: IN PROGRESS

# Scope: resilience

Started: 2026-12-09T22:06:47-05:00

Based on main at `dd271ca`. Decision IDs refer to the [ledger on the open workflow branch](https://github.com/nathansottung/obelisk/blob/009deebed96f1a9f41658b48855a622a0320230e/docs/DECISIONS.md). Proposed behavior and tests require a later implementation prompt.

## 1. What it does

Obelisk warns when a scan sees unusual changes, such as many files suddenly becoming unreadable, renamed or replaced. The warning points to the scan and the earlier evidence you can compare. A separate succession tool prepares a recovery bundle someone else can check and use without the original installation. It explains which media and separately held keys they need, which restores have been tested, and where protection is still missing.

## 2. Rulings and tensions

- **D01, D24, D35, D42–D44, D82, D96–D97, D111–D112.** Observe first. The tripwire must not modify sources, delete suspicious files, refresh mirror copies or replace a known-good baseline. An alert reports observed changes without certifying their cause.
- **D02, D22, D32, D40–D41, D70, D88–D95, D100–D101, D119.** Keep copy-level proof, use copies in rehearsals, and qualify succession by recovering through the package's own instructions. Record what was verified and when. Missing media or inaccessible keys block a restore claim.
- **D21, D33, D75–D81, D98, D107, D113–D114.** Keep inventory privacy and key separation. A media-adjacent bundle contains key references and custodian instructions. Verification does not ask to store a key or passphrase in the bundle.
- **D07–D09, D39, D45, D57–D61, D84.** Use a portable snapshot and a newly named bundle. Preserve schema and migration contracts. Use the catalog for workflow state and a versioned manifest for standalone reading.
- **D36.** Succession is parked. Keep it as a design for discussion. The tripwire can proceed independently under D24.

NOT DONE: sections 3 through 9.
