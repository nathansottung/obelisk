Status: IN PROGRESS

# Scope: platforms

Started: 2026-12-09T22:05:17-05:00

Based on main at `dd271ca`. Decision IDs refer to the [ledger on the open workflow branch](https://github.com/nathansottung/obelisk/blob/009deebed96f1a9f41658b48855a622a0320230e/docs/DECISIONS.md). Proposed behavior and tests require a later implementation prompt.

## 1. What it does

Obelisk stays usable on a Mac and can watch a read-only TrueNAS source for changes. A user can see which destinations Obelisk can safely write to, including future remote or automated tape targets if approved. A user who opts into notifications receives a short message when an archive unexpectedly changes or loses protection. Each capability gets its own readiness check and an explanation when it is unavailable.

NOT DONE: sections 2 through 9.
