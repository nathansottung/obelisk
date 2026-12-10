Status: IN PROGRESS

# Scope: restore-keystore

Baseline: `dd271ca` (main). Decision ledger: `009deeb` (PR #46).

## 1. What it does

Restore to a smaller replacement array by showing what fits in the free space you choose to make available. Select files or complete packages and review what will remain unrestored before writing. Also let Obelisk recognize a keystore drive you put away by a stable disk identity, so a safe write of an existing encrypted package can distinguish that known disk from the destination during a later session.

