Status: IN PROGRESS

# Scope: shakedown

Baseline: `dd271ca` (main). Decision ledger: `009deeb` (PR #46).

## 1. What it does

The pilot lets an operator use scratch data to prove that a write-once Blu-ray disc can be read and restored with stock tools, and then commission an LTO drive and restore a verified tape set on another machine. The pilot records what worked, what failed and what remains unqualified. Originals and production media are outside the pilot.

## 2. Rulings

- D32 requires proof on copies, then Blu-ray, then LTO, before originals.
- D02 and D100 require actual read-back and durable verification records. D95 requires whole-set verification before tape qualifies. D91–D94 and D101 guard copy and partition identity and prevent duplicate credit.
- D03–D05, D40, D41, D66 and D119 require portable hand restore with current instructions, including verification of the restored bytes and names.
- D75, D76, D79 and D107 cover private media and key separation. D01, D42, D96 and D97 guard the chosen scratch and write destinations.

