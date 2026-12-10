Status: IN PROGRESS

# Wording and UX review

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D73/D104 | Yes in examined wording | Runtime API check pending | Handbook describes copy counts and dates | Search found no affirmative format, reuse, wipe, or erase verdict in UI, handbook, README, and non-test Go string candidates. | None observed | `ui/index.html:3661`; `cardcheck_copies_test.go:96` |
| D50 | Partly | UI glyph scan | Pictograph policy permits check and cross | The remove-row button uses U+2715 instead of U+2717. | Low | `ui/index.html:3705` |
| D53/D118 | Partly | Text search | Handbook and product screen name Archives | User-visible buttons and navigation guidance still say Vault. README also uses “archive the originals” as a verb. | Low | `README.md:756`; `ui/index.html:1302`; `ui/index.html:1322`; `ui/index.html:2027`; `ui/index.html:2237`; `ui/index.html:2932` |

| D54/D97 | Yes for examined destination and replacement dialogs | Destination and removal UI harnesses | Handbook requires an explicit action | Named risk and action appear in checked paths. | None observed | `destchoice.go:396`; `ui/index.html:1876`; `ui/index.html:2378` |
| D54/D78/D79 | Partly | Existing key placement tests cover the gate | Known issues explain missing keys | Shared, disconnected and unidentified storage use the same “key would sit beside” heading. | Medium | `key_placement.go:55`; `ui/index.html:2370` |

## Step 1. Wording search

Searched UI, README, handbook, and non-test Go for literal and nearby variants such as “safe to format,” “ready to erase,” “can safely reuse,” and archive followed by an object. `Archive to adopt into` labels a destination and uses Archive as a noun. The README phrase above is an actual imperative. User-facing Archive, Package, Volume and Copy appear throughout, but “Go to Vault,” “Back to Vault,” and guidance such as “Vault → Create archive” disagree with the canonical Archives screen.

## Step 2. Risk and acknowledgement

| Action | Risk shown and action required |
| --- | --- |
| Shared or unchecked write location | Destination notices name the finding and loss example: another account could change or delete copies, or an untracked file swap could go unnoticed. The dialog starts with no selected option. Use anyway requires typing Continue. Making private previews the exact ACL change and explicitly asks before applying it. `destchoice.go:396`; `ui/index.html:1876`. |
| Keystore and placement override | The API explains co-location, an unplugged keystore, or an unidentified destination. The offer shows the loss scenario and provides Cancel and Write here anyway. Its common title asserts co-location even when the actual issue is uncertainty. Selecting the affirmative action explicitly retries with the override. `key_placement.go:55`; `ui/index.html:2362`. |
| Rebuild with existing copies | No warning by design in current main. The UI test explicitly expects rebuild without asking because the existing media retain their recorded values. Build size and scratch are shown before Build now. This matches the per-copy model in current known issues. `rebuild_warning_test.go:285`; `ui/index.html:2324`; `docs/KNOWN_ISSUES.md:90`. |
| Write over existing files | The offer names the current state, lists paths, offers Verify for an intact copy and requires a second typed destructive confirmation for overwriting. Cancel leaves files untouched. `ui/index.html:2376`; `ui/index.html:458`. |

## Steps 3–5

NOT DONE. Pending API comparison, planned-only check, and full documentation inventory.
