Status: IN PROGRESS

# Scope: beta-finish

Baseline: `dd271ca` (main). Decision ledger: `009deeb` (PR #46).

## 1. What it does

The beta should help someone pick a tested copy destination, bring back an existing encryption key, see whether a restore will fit, and tell how many packages are plans rather than usable copies. The release shows the largest archive size actually tested and the work and hardware used to measure it. Features outside that evidence stay visible as unqualified.

## 2. Rulings

- D01, D42, D96 and D97 apply to exFAT. Users must see which checks the filesystem cannot support. Source overlap and replacement remain guarded, typed confirmation stays required, and a successful copy still needs read-back evidence under D02 and D100.
- D06 requires proof at 3 million files and 115 TB. Publish a lower beta ceiling only as the measured limit for the tested configuration. D32 keeps the qualification run on copies.
- D77–D81 and D113 govern guided key import. A conflict or incomplete publication blocks use of that key. Retain D75 and D76 privacy guarantees and keep known keystore placement limits visible under D114.
- D05, D40, D41 and D119 require restore guidance grounded in evidence. D18 and D20 allow credit only for verified copies. D45, D48 and D53–D55 apply to the interface.

