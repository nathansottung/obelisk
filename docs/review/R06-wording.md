Status: IN PROGRESS

# Wording and UX review

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D73/D104 | Yes in examined wording | API fixture passed on SQLite and JSON | Handbook describes copy counts and dates | Search found no affirmative format, reuse, wipe, or erase verdict in UI, handbook, README, and non-test Go string candidates. | None observed | `ui/index.html:3661`; `cardcheck_copies_test.go:96` |
| D50 | Partly | UI glyph scan | Pictograph policy permits check and cross | Card Check’s incomplete banner uses U+2715 instead of U+2717. | Low | `ui/index.html:3705` |
| D53/D118 | Partly | Text search | Handbook and product screen name Archives | User-visible buttons and navigation guidance still say Vault. README also uses “archive the originals” as a verb. | Low | `README.md:756`; `ui/index.html:1302`; `ui/index.html:1322`; `ui/index.html:2027`; `ui/index.html:2237`; `ui/index.html:2932` |

| D54/D97 | Yes for examined destination and replacement dialogs | Destination and removal UI harnesses | Handbook requires an explicit action | Named risk and action appear in checked paths. | None observed | `destchoice.go:396`; `ui/index.html:1876`; `ui/index.html:2378` |
| D54/D78/D79 | Partly | Existing key placement tests cover the gate | Known issues explain missing keys | Shared, disconnected and unidentified storage use the same “key would sit beside” heading. | Medium | `key_placement.go:55`; `ui/index.html:2370` |

| D02/D100 | Partly | Confirmed by code trace | Copy credit rules distinguish byte proof from catalog credit | Both single-medium actions display “Medium verified” when the API reports matching bytes but no copy credited. | Medium | `writer.go:628`; `writer.go:653`; `ui/index.html:2385`; `ui/index.html:2399` |

| D53/D54 | Partly | Export fields confirmed by code trace | Structure-export guidance describes no content bytes | “Safe to email” treats catalogue metadata as harmless even though paths and locations can be sensitive. | Medium | `ui/index.html:1550`; `exports.go:44` |

| D28/D53 | Partly | In-process API fixture on SQLite and JSON | Home and package guidance describe different units | The same archive can show files under-protected in Home and zero packages below the global copy target, with no inline explanation on the two package summaries. | Medium | `home.go:266`; `dock.go:921`; `ui/index.html:1540`; `ui/index.html:2247` |

| Package planning requirement | Partly | Ran the actual count predicates in Node with threshold two and three | Handbook describes PLANNED rows | Planned-only packages stay out of both under-protected counts and are labeled in their own lifecycle rows. There is no separate planned-only summary total. | Low | `ui/index.html:1540`; `ui/index.html:2247`; `ui/index.html:2263` |

## Step 1. Wording search

Searched UI, README, handbook, and non-test Go for literal and nearby variants such as “safe to format,” “ready to erase,” “can safely reuse,” and archive followed by an object. `Archive to adopt into` labels a destination and uses Archive as a noun. The README phrase above is an actual imperative. User-facing Archive, Package, Volume and Copy appear throughout, but “Go to Vault,” “Back to Vault,” and guidance such as “Vault → Create archive” disagree with the canonical Archives screen.

## Step 2. Risk and acknowledgement

| Action | Risk shown and action required |
| --- | --- |
| Shared or unchecked write location | Destination notices name the finding and loss example: another account could change or delete copies, or an untracked file swap could go unnoticed. The dialog starts with no selected option. Use anyway requires typing Continue. Making private previews the exact ACL change and explicitly asks before applying it. `destchoice.go:396`; `ui/index.html:1876`. |
| Keystore and placement override | The API explains co-location, an unplugged keystore, or an unidentified destination. The offer shows the loss scenario and provides Cancel and Write here anyway. Its common title asserts co-location even when the actual issue is uncertainty. Selecting the affirmative action explicitly retries with the override. `key_placement.go:55`; `ui/index.html:2362`. |
| Rebuild with existing copies | No warning by design in current main. The UI test explicitly expects rebuild without asking because the existing media retain their recorded values. Build size and scratch are shown before Build now. This matches the per-copy model in current known issues. `rebuild_warning_test.go:285`; `ui/index.html:2324`; `docs/KNOWN_ISSUES.md:88`. |
| Write over existing files | The offer names the current state, lists paths, offers Verify for an intact copy and requires a second typed destructive confirmation for overwriting. Cancel leaves files untouched. `ui/index.html:2376`; `ui/index.html:458`. |

## Step 3. Compare screen evidence

Read the existing API contracts and ran a three-file in-process fixture on the main product code using a test file outside the checkout. The fixture has one file with two verified copies, one planned-only file, and one file in neither. The Card inventory represents the same content on a third device.

Both SQLite and JSON produced the same responses. Home returned three known and three under-protected files. On this hash-only fixture Home classified all three as `NOT_BACKED_UP`, whereas Dock credited one content match and reported one covered and two uncovered. Card Check's job completed and reported one backed-up file, two without a copy, and two copies for the covered file, with the oldest proof at 2026-11-20T10:00:00Z. Archives returned three files and two packages. Packages returned two verified copies dated 2026-11-20 and 2026-11-21 for the written package and zero current copies for the planned package. The configured package threshold was two. The fixture's package uses content hashes without file IDs, as supported by the test factory, so the evidence applies to that identity distinction. It does not claim that Home omits a current catalog-linked copy.

| Screen | API behind it | What its count means |
| --- | --- | --- |
| Card Check | `POST /api/card-check` and durable job result | Hash-matched eligible backup copies on another physical device, excluding unknown devices and reporting the oldest proof date. |
| Home | `GET /api/home` | Current files below their resolved protection profiles. Its global health count combines missing, partial and out-of-policy files. |
| Dock | `POST /api/dock/sessions`, `GET /api/dock/session/{id}` | Files in selected archives with at least one verified copy by ID or content hash, independent of the Home profile. |
| Archives | `GET /api/collections`, `GET /api/chunks`, `GET /api/config` | Archive totals plus the browser’s count of active written packages below the global copy target. |
| Packages | `GET /api/chunks`, `GET /api/config`, `GET /api/volumes` | Browser’s package-level count below the global copy target and per-copy timestamps, including an explicit superseded history. |

Card Check and Packages retain the actual dates from the same copy records. The Card summary selects the oldest proof. Dock is a presence count and returns no aggregate verified date. Home checks protection policy and does not give that count a proof-as-of date. The differences in counts can be valid, but a package reaching its copy target does not mean its files meet the Home policy. Use the count units and policy names together in navigation and status text.

## Step 4. Planned-only packages

The API preserves the planned row with zero current copies. Both browser counts require at least one current copy before comparing against the global target. In Node the extracted UI expressions returned zero under-protected packages at a threshold of two and one at a threshold of three, with a two-copy existing package plus the planned-only package. The planned row never enters either under-protected count. It is listed under its lifecycle but neither summary displays a separate planned-only aggregate.

## Step 5

NOT DONE. Pending prose lint inventory.
