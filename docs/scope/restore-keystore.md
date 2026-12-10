Status: IN PROGRESS

# Scope: restore-keystore

Baseline: `dd271ca` (main). Decision ledger: `009deeb` (PR #46).

## 1. What it does

Restore to a smaller replacement array by showing what fits in the free space you choose to make available. Select files or complete packages and review what will remain unrestored before writing. Also let Obelisk recognize a keystore drive you put away by a stable disk identity, so a safe write of an existing encrypted package can distinguish that known disk from the destination during a later session.

## 2. Rulings

- D01, D42, D43, D45, D48, D96 and D97 govern restore output and compatibility. Do not delete, overwrite, move or trim existing files to fit.
- D02, D05, D40, D41, D66, D88, D89, D92 and D100 require reading and verifying the selected copy against its own evidence. Older and private packages keep the stock hand-restore path.
- D77–D81, D113 and D114 govern key custody. A known offline disk can establish destination separation only when the destination's identity is trusted. It cannot supply a missing key or satisfy the existing rule that a key change be written and read back from each participating keystore.
- Using an unavailable disk as placement evidence would modify the current offline refusal under D78. A narrow, explicit ruling should permit this only for fully identified and still-valid records. Unknown, stale, cloned, ambiguous or changed identities retain the current refusal and existing logged override, subject to Nathan's decision. This work must not make creating or changing keys possible while a required keystore is absent.

