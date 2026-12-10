Status: IN PROGRESS

# Wording and UX review

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D73/D104 | Yes in examined wording | Runtime API check pending | Handbook describes copy counts and dates | Search found no affirmative format, reuse, wipe, or erase verdict in UI, handbook, README, and non-test Go string candidates. | None observed | `ui/index.html:3661`; `cardcheck_copies_test.go:96` |
| D50 | Partly | UI glyph scan | Pictograph policy permits check and cross | The remove-row button uses U+2715 instead of U+2717. | Low | `ui/index.html:3705` |
| D53/D118 | Partly | Text search | Handbook and product screen name Archives | User-visible buttons and navigation guidance still say Vault. README also uses “archive the originals” as a verb. | Low | `README.md:756`; `ui/index.html:1302`; `ui/index.html:1322`; `ui/index.html:2027`; `ui/index.html:2237`; `ui/index.html:2932` |

## Step 1. Wording search

Searched UI, README, handbook, and non-test Go for literal and nearby variants such as “safe to format,” “ready to erase,” “can safely reuse,” and archive followed by an object. `Archive to adopt into` labels a destination and uses Archive as a noun. The README phrase above is an actual imperative. User-facing Archive, Package, Volume and Copy appear throughout, but “Go to Vault,” “Back to Vault,” and guidance such as “Vault → Create archive” disagree with the canonical Archives screen.

## Steps 2–5

NOT DONE. Pending warning and API checks, planned-only count, and lint inventory.
