Status: IN PROGRESS

# Scope: platforms

Started: 2026-12-09T22:05:17-05:00

Based on main at `dd271ca`. Decision IDs refer to the [ledger on the open workflow branch](https://github.com/nathansottung/obelisk/blob/009deebed96f1a9f41658b48855a622a0320230e/docs/DECISIONS.md). Proposed behavior and tests require a later implementation prompt.

## 1. What it does

Obelisk stays usable on a Mac and can watch a read-only TrueNAS source for changes. A user can see which destinations Obelisk can safely write to, including future remote or automated tape targets if approved. A user who opts into notifications receives a short message when an archive unexpectedly changes or loses protection. Each capability gets its own readiness check and an explanation when it is unavailable.

## 2. Rulings and tensions

- **D01, D12, D35, D96, D117.** Mac write support needs real-location and device checks on a qualified Go build. The new-folder restore fallback is the current limit until native qualification passes.
- **D13, D14, D24, D99.** TrueNAS reads a mount marked read-only. A ZFS difference or scrub result is evidence about the source, not evidence that a backup copy verifies. Fall back to an explicit reconciliation when incremental evidence is incomplete.
- **D02, D18, D40, D41, D95, D100.** A remote upload or tape load is insufficient to credit a copy. A read-back must tie the bytes to the exact authenticated target and recorded copy. The tape qualification gate covers a whole spanned set and uses hand-restorable package artifacts.
- **D36.** Cloud destinations and TL2000 support are parked. Keep both as scope options pending Nathan's ruling. Give macOS, TrueNAS and alert work independent exits.
- **D45, D53, D54, D57–D61, D98, D106.** Preserve existing routes and fields, make disabled capabilities the safe defaults, protect credentials outside the catalog, and require the current signed-in session for setup changes.

NOT DONE: sections 3 through 9.
