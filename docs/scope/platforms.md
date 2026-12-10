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

## 3. User flow and screen text

| Screen or step | Copy and behavior |
| --- | --- |
| Settings → Platform checks | “Check this Mac.” Report supported source/destination checks and filesystems. If the write guard is unavailable, show “Writes are unavailable on this filesystem. Restore can use a new folder.” Retain the existing fallback. |
| Settings → TrueNAS source | “Add read-only dataset.” Choose the observed dataset and its mount. Show “Obelisk reads this dataset. It stores its catalog and staging separately.” Refuse a misconfigured read/write mount for this connector. |
| Archive → Changes | “Check changes since last snapshot.” Show the source checkpoint time and the scrub summary with its own timestamp. On missing or inconsistent ZFS evidence, show “Obelisk could not prove which files changed. Run a full scan.” |
| Settings → Alerts | “Send archive alerts.” Start off. Offer a topic endpoint and a “Send test alert” button. Show exactly which fields leave the machine and the last delivery result. Use copy such as “Protection changed for 1 archive. Open Obelisk to review.” |
| Future Volumes → Remote | “Check remote destination.” Offer a read-only connection test first. If later approved, use explicit “Upload new copy” and separate “Verify uploaded copy.” Display “Uploaded. Verification has not run.” |
| Future Tape → Library | “Read library inventory.” Show slots, barcodes and the drive after the operator confirms the map. Separate “Load selected tape” from package write, and require a deliberate physical-media check before writing. An uncertain barcode or drive stops the job. |

NOT DONE: sections 4 through 9.
