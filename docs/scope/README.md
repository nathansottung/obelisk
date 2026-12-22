# Scope documents

A scope document says what a feature does, what it touches and how it would be proved, before anyone builds it. Each one starts with a short box: when it was written, from which pull request, what its state is today, and which parts later rulings overruled.

Read them with these rulings in mind. They are in [DECISIONS.md](../DECISIONS.md) and [ROADMAP.md](../ROADMAP.md):

- Obelisk never deletes or modifies source files. Any idea of freeing space by removing sources is overruled.
- The beta publishes a measured size limit. Three million files waits for v1.0.
- Agents never merge.
- Encryption comes last (M5).
- A public announcement waits for a real restore drill.

The text was edited when it was copied. Names, prompt numbers and run notes were removed, and passages that a later ruling overruled were replaced. The box in each file says which. The original is on the pull request.

Decision numbers (D01, D96 and so on) are the rows of [DECISIONS.md](../DECISIONS.md). Code line numbers in the documents are from main at `dd271ca` (2026-12-09) and have since moved. State was last checked on 2026-12-21, on main at `21338fd`.

| Document | What it is about | State | From |
|---|---|---|---|
| [beta-finish.md](beta-finish.md) | Pick a tested destination (exFAT), bring back an existing key, see whether a restore fits, count planned packages, publish the tested size | Plan. Only the repair space check is built ([#102](https://github.com/nathansottung/obelisk/pull/102)). Its D06 text is overruled | [#47](https://github.com/nathansottung/obelisk/pull/47) |
| [shakedown.md](shakedown.md) | Prove Blu-ray, then LTO, on scratch data; restore on a second PC | Not started; needs hardware | [#49](https://github.com/nathansottung/obelisk/pull/49) |
| [restore-keystore.md](restore-keystore.md) | Restore to a smaller array; recognise a put-away keystore drive | Plan. The keystore half is issue [#43](https://github.com/nathansottung/obelisk/issues/43), last in M5 | [#53](https://github.com/nathansottung/obelisk/pull/53) |
| [drive-intelligence.md](drive-intelligence.md) | Compare a drive to a reference, adopt copies, copy missing files, keep a recovery map | Compare and adopt are built; the rest is a plan. The map became "each drive carries the full catalog" | [#50](https://github.com/nathansottung/obelisk/pull/50) |
| [product-plan.md](product-plan.md) | The whole product plan: the owner's request list, the rulings on drive catalogs, reconcile on reconnect, search and offload, and encryption | Plan with rulings. Source removal and the year-in-review report are dropped | [#64](https://github.com/nathansottung/obelisk/pull/64) |
| [rule-files.md](rule-files.md) | Rule files in source folders that line up protection jobs | Draft with rulings of 2026-12-21; after M3 | [#99](https://github.com/nathansottung/obelisk/pull/99) |
| [keys-roadmap.md](keys-roadmap.md) | Hardware keys, a recovery key, password-manager export, per-copy encryption records | After the beta; M5 covers the first key backup | [#51](https://github.com/nathansottung/obelisk/pull/51) |
| [space-map.md](space-map.md) | One map of where space goes and what lacks a copy, with favorites and exports | After v1.0 | [#52](https://github.com/nathansottung/obelisk/pull/52) |
| [resilience.md](resilience.md) | A warning when many files change at once; a handover bundle for someone else | After v1.0; the handover bundle is parked (D36) | [#54](https://github.com/nathansottung/obelisk/pull/54) |
| [platforms.md](platforms.md) | Mac, a read-only NAS source, change alerts; cloud and tape-library support | Not scheduled; cloud and library are parked (D36) | [#48](https://github.com/nathansottung/obelisk/pull/48) |
| [product-launch.md](product-launch.md) | A small public site, a funding page, and what an announcement may say | Plan for v1.0. The announcement waits for a restore drill | [#57](https://github.com/nathansottung/obelisk/pull/57) |

Reviews of the code are in [../review/README.md](../review/README.md).
