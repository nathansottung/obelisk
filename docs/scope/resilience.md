Status: IN PROGRESS

# Scope: resilience

Started: 2026-12-09T22:06:47-05:00

Based on main at `dd271ca`. Decision IDs refer to the [ledger on the open workflow branch](https://github.com/nathansottung/obelisk/blob/009deebed96f1a9f41658b48855a622a0320230e/docs/DECISIONS.md). Proposed behavior and tests require a later implementation prompt.

## 1. What it does

Obelisk warns when a scan sees unusual changes, such as many files suddenly becoming unreadable, renamed or replaced. The warning points to the scan and the earlier evidence you can compare. A separate succession tool prepares a recovery bundle someone else can check and use without the original installation. It explains which media and separately held keys they need, which restores have been tested, and where protection is still missing.

NOT DONE: sections 2 through 9.
