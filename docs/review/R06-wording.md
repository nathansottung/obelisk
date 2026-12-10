Status: COMPLETE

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

## Step 5. Prose lint

The shipped linter returned exit 1 with two matches. The README startup step says “Subsequent launches” at `README.md:371`. Rewrite it in plain sequence. `ui/index.html:3228` says “ADDITIONAL” in a JavaScript comment and has no rendered wording effect. No handbook line matched the configured rules.

The supplemental pass ran the same case-insensitive regular expressions against every tracked Markdown file at the main base and the UI file. It produced 160 pattern matches across 61 files. The extra 158 matches lie outside the shipped functional-prose scan, including examples and historical reports. These matches alone do not indicate user-facing defects. The documented glyph allowlist identified U+2715 in the UI, no unsupported glyph in the README or handbook, and broader matches in development sources and comments.

## Findings

No High finding was established in this wording review.

1. **Medium — Single-medium verify says “Medium verified” when a copy cannot be credited.** Review the successful hash-match branch with `credited=0`, such as a staged payload or an unmatched directory, and route the same response through direct Verify and Verify it. Both use `verify_ok` for the message and discard `not_credited`. Add a UI contract test with a matched uncredited API response. Require “Bytes match, no copy credited” and the supplied reason. Preserve the current verification accounting.
2. **Medium — Screens give valid but potentially conflicting protection signals.** Put one content item on two verified HDD copies with no offsite copy and leave two other files without copies. Open Home and Packages. Home applies the full file profile. Packages and Archives apply the global package copy threshold. Dock reports covered content, and Card Check reports eligible copies and proof dates. Add a cross-screen fixture with explicit labels for each unit and target. Do not change the underlying copy facts to make unrelated counts equal.
3. **Medium — The same key-placement title describes three different risks.** Request an encrypted copy while a configured keystore drive is unavailable and compare that heading with a known same-drive case. Add a dialog test for same-drive, offline and unknown-device API outcomes. Require an accurate reason, the loss example for the relevant scenario, a safe cancel action, and the existing explicit override.
4. **Medium — “Safe to email” understates structure export exposure.** Inspect an export for a small named archive. Its records include paths, labels, hashes, dates and locations. Add a copy test requiring the disclosure that it describes names and locations while leaving file contents out. Avoid an unconditional safety verdict.
5. **Low — A nonstandard cross appears on the incomplete Card Check banner.** Render a report with an unreadable item and assert that the glyph is U+2717. Keep “INCOMPLETE” visible.
6. **Low — Canonical navigation wording drifts.** Open the setup flow, an archive detail, or a plan result and compare “Vault” buttons with the “Archives” navigation label. Verify displayed labels without changing routes. Check the README imperative at line 756 and replace it with “back up.”
7. **Low — Planned packages have a lifecycle row and no separate count.** With one planned and one written package, check the summaries at copy targets two and three. Add an explicit planned-only total and assert that it never changes the under-protected count. Keep both units labeled.
8. **Low — Prose lint flags one README word and one non-rendered comment.** Reproduce with `bash scripts/prose-lint`. Update the README sentence and avoid treating a JavaScript comment as rendered UI.

## Validation

The local in-process HTTP fixture passed on both catalog engines. The extracted browser count checks passed under Node. Neither exercises real media. Destination-write integration checks were not run here. The cloud overlay rejects the guard and repository Linux and Windows CI provide that coverage. Repository code and existing tests were unchanged.

## All-document prose pattern inventory

Each line records the path, one-based line number and configured expression. This appendix includes false positives and out-of-scope references so each lint match can be replayed.

```text
README.md:371: \bsubsequent(ly)?\b
docs/development/CODEX_HANDOFF.md:133: \bsubsequent(ly)?\b
docs/development/CODEX_HANDOFF.md:149: \bsubsequent(ly)?\b
docs/development/CODEX_HANDOFF.md:297: \bsubsequent(ly)?\b
docs/development/NEXT_ACTIONS.md:707: \bsubsequent(ly)?\b
docs/development/NEXT_ACTIONS.md:777: \bsubsequent(ly)?\b
docs/development/NEXT_ACTIONS.md:793: \bsubsequent(ly)?\b
docs/development/OB_STATUS.md:1169: \bsubsequent(ly)?\b
docs/development/OB_STATUS.md:1200: \bsubsequent(ly)?\b
docs/development/OB_STATUS.md:1216: \bsubsequent(ly)?\b
docs/development/PERSISTENCE_REVIEW-2026-09-19.md:18: \bsubsequent(ly)?\b
docs/development/PERSISTENCE_REVIEW-2026-09-19.md:63: \bsubsequent(ly)?\b
docs/development/PERSISTENCE_REVIEW-2026-09-19.md:89: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-FOCUSED-RECHECK-2026-09-20.md:108: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-FOCUSED-RECHECK-2026-09-20.md:110: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-IMPLEMENTATION-2026-09-20.md:90: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-REVIEW-2026-09-20.md:61: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-REVIEW-2026-09-20.md:117: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-REVIEW-FOLLOWUP-2026-09-20.md:21: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-REVIEW-FOLLOWUP-2026-09-20.md:70: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-REVIEW-FOLLOWUP-2026-09-20.md:71: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-FOCUSED-RECHECK-2026-09-20.md:36: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-FOCUSED-RECHECK-2026-09-20.md:68: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-IMPLEMENTATION-2026-09-20.md:62: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-IMPLEMENTATION-2026-09-20.md:92: \bsubsequent(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-IMPLEMENTATION-2026-09-20.md:132: \bsubsequent(ly)?\b
docs/development/reviews/GUI-MULTI-SNAPSHOT-READONLY-FOCUSED-RECHECK-2026-09-21.md:30: \bsubsequent(ly)?\b
docs/development/reviews/GUI-MULTI-SNAPSHOT-READONLY-IMPLEMENTATION-2026-09-21.md:260: \bsubsequent(ly)?\b
docs/development/reviews/OB-006-KEYSTORE-VALIDATION-DETACHED-REVIEW-2026-09-19.md:90: \bsubsequent(ly)?\b
docs/development/reviews/OB-006-KEYSTORE-VALIDATION-FRESH-REVIEW-2026-09-19.md:106: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-DETACHED-REVIEW-2026-09-19.md:35: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-DETACHED-REVIEW-2026-09-19.md:83: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-DETACHED-REVIEW-2026-09-19.md:91: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-FOCUSED-RECHECK-2026-09-19.md:34: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-IMPLEMENTATION-2026-09-19.md:42: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-REVIEW-FOLLOWUP-2026-09-19.md:47: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-REVIEW-FOLLOWUP-2026-09-19.md:69: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-REVIEW-FOLLOWUP-2026-09-19.md:76: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-IMPLEMENTATION-2026-09-19.md:57: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-IMPLEMENTATION-2026-09-19.md:69: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-IMPLEMENTATION-2026-09-19.md:144: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-REVIEW-2026-09-19.md:17: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-REVIEW-2026-09-19.md:26: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-REVIEW-2026-09-19.md:33: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-REVIEW-FOLLOWUP-2026-09-19.md:47: \bsubsequent(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-REVIEW-FOLLOWUP-2026-09-19.md:66: \bsubsequent(ly)?\b
docs/development/reviews/PR02-OB-003-EXTERNAL-REVIEW-2026-09-07.md:29: \bsubsequent(ly)?\b
docs/development/reviews/PR02-OB-003-EXTERNAL-REVIEW-2026-09-07.md:40: \bsubsequent(ly)?\b
docs/development/reviews/PR02-OB-003-EXTERNAL-REVIEW-2026-09-07.md:113: \bsubsequent(ly)?\b
docs/development/reviews/PR03-OB-002-FRESH-REVIEW-2026-09-07.md:333: \bsubsequent(ly)?\b
docs/development/reviews/PR03-OB-002-IMPLEMENTATION-2026-09-07.md:347: \bsubsequent(ly)?\b
docs/development/reviews/PR04-OB-004-SLICE-A-CODEX-REVIEW-2026-09-08.md:413: \bsubsequent(ly)?\b
docs/development/reviews/PR04-OB-004-SLICE-A-F5-TRUST-DECISION-2026-09-08.md:216: \bsubsequent(ly)?\b
docs/development/reviews/PR04-OB-004-SLICE-A-IMPLEMENTATION-2026-09-07.md:453: \bsubsequent(ly)?\b
docs/development/reviews/PR04-OB-004-SLICE-A-REVIEW-RESPONSE-2026-09-08.md:144: \bsubsequent(ly)?\b
docs/development/reviews/WINDOWS-COMPARISON-ALPHA-PACKAGE-REVIEW-2026-09-21.md:171: \bsubsequent(ly)?\b
docs/development/reviews/WINDOWS-INVENTORY-ALPHA-PACKAGE-ACCEPTANCE-2026-09-21.md:22: \bsubsequent(ly)?\b
docs/development/reviews/WINDOWS-INVENTORY-ALPHA-PACKAGE-ACCEPTANCE-2026-09-21.md:40: \bsubsequent(ly)?\b
docs/development/reviews/WINDOWS-INVENTORY-ALPHA-PACKAGE-IMPLEMENTATION-2026-09-20.md:129: \bsubsequent(ly)?\b
docs/development/reviews/WINDOWS-INVENTORY-ALPHA-PACKAGE-REVIEW-2026-09-21.md:94: \bsubsequent(ly)?\b
docs/development/BASELINE-2026-09-06.md:48: \bapproximately\b
docs/development/CODEX_HANDOFF.md:137: \badditional(ly)?\b
docs/development/CODEX_HANDOFF.md:157: \badditional(ly)?\b
docs/development/NEW_DESKTOP_BASELINE-2026-09-19.md:103: \badditional(ly)?\b
docs/development/NEXT_ACTIONS.md:781: \badditional(ly)?\b
docs/development/NEXT_ACTIONS.md:801: \badditional(ly)?\b
docs/development/OB_STATUS.md:496: \badditional(ly)?\b
docs/development/OB_STATUS.md:1204: \badditional(ly)?\b
docs/development/OB_STATUS.md:1224: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-FOCUSED-RECHECK-2026-09-20.md:108: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-IMPLEMENTATION-2026-09-20.md:33: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-IMPLEMENTATION-2026-09-20.md:90: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-REVIEW-2026-09-20.md:73: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-REVIEW-2026-09-20.md:103: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-REVIEW-2026-09-20.md:115: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-FOCUSED-RECHECK-2026-09-20.md:54: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-FOCUSED-RECHECK-2026-09-20.md:118: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-IMPLEMENTATION-2026-09-20.md:110: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-REVIEW-2026-09-20.md:132: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-REVIEW-2026-09-20.md:134: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-REVIEW-FOLLOWUP-2026-09-20.md:40: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-REVIEW-FOLLOWUP-2026-09-20.md:122: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-SCOPE-S1-R1-FOCUSED-RECHECK-2026-09-20.md:32: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-SCOPE-S1-R1-FOCUSED-RECHECK-2026-09-20.md:104: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-SCOPE-S1-R1-FOLLOWUP-2026-09-20.md:26: \badditional(ly)?\b
docs/development/reviews/GUI-DISPOSABLE-INVENTORY-SCOPE-S1-R1-FOLLOWUP-2026-09-20.md:103: \badditional(ly)?\b
docs/development/reviews/GUI-MULTI-SNAPSHOT-READONLY-FOCUSED-RECHECK-2026-09-21.md:58: \badditional(ly)?\b
docs/development/reviews/GUI-MULTI-SNAPSHOT-READONLY-FOCUSED-RECHECK-2026-09-21.md:90: \badditional(ly)?\b
docs/development/reviews/GUI-MULTI-SNAPSHOT-READONLY-FOCUSED-RECHECK-2026-09-21.md:92: \badditional(ly)?\b
docs/development/reviews/GUI-MULTI-SNAPSHOT-READONLY-REVIEW-2026-09-21.md:115: \badditional(ly)?\b
docs/development/reviews/GUI-MULTI-SNAPSHOT-READONLY-REVIEW-2026-09-21.md:127: \badditional(ly)?\b
docs/development/reviews/GUI-MULTI-SNAPSHOT-READONLY-REVIEW-FOLLOWUP-2026-09-21.md:39: \badditional(ly)?\b
docs/development/reviews/GUI-MULTI-SNAPSHOT-READONLY-REVIEW-FOLLOWUP-2026-09-21.md:98: \badditional(ly)?\b
docs/development/reviews/GUI-RECORDED-SNAPSHOT-COMPARISON-REVIEW-2026-09-21.md:188: \badditional(ly)?\b
docs/development/reviews/GUI-RECORDED-SNAPSHOT-COMPARISON-REVIEW-2026-09-21.md:299: \badditional(ly)?\b
docs/development/reviews/GUI-REFERENCE-ALIGNMENT-FOCUSED-RECHECK-2026-09-20.md:28: \badditional(ly)?\b
docs/development/reviews/GUI-REFERENCE-ALIGNMENT-IMPLEMENTATION-2026-09-20.md:31: \badditional(ly)?\b
docs/development/reviews/GUI-REFERENCE-ALIGNMENT-IMPLEMENTATION-2026-09-20.md:51: \badditional(ly)?\b
docs/development/reviews/GUI-REFERENCE-ALIGNMENT-REVIEW-2026-09-20.md:18: \badditional(ly)?\b
docs/development/reviews/GUI-REFERENCE-ALIGNMENT-REVIEW-2026-09-20.md:41: \badditional(ly)?\b
docs/development/reviews/GUI-REFERENCE-ALIGNMENT-REVIEW-2026-09-20.md:84: \badditional(ly)?\b
docs/development/reviews/GUI-REFERENCE-ALIGNMENT-REVIEW-FOLLOWUP-2026-09-20.md:17: \badditional(ly)?\b
docs/development/reviews/GUI-REFERENCE-ALIGNMENT-REVIEW-FOLLOWUP-2026-09-20.md:29: \badditional(ly)?\b
docs/development/reviews/GUI-REFERENCE-ALIGNMENT-REVIEW-FOLLOWUP-2026-09-20.md:60: \badditional(ly)?\b
docs/development/reviews/OB-006-KEYSTORE-VALIDATION-FRESH-REVIEW-2026-09-19.md:13: \badditional(ly)?\b
docs/development/reviews/OB-006-KEYSTORE-VALIDATION-FRESH-REVIEW-2026-09-19.md:95: \badditional(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-DETACHED-REVIEW-2026-09-19.md:85: \badditional(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-FOCUSED-RECHECK-2026-09-19.md:34: \badditional(ly)?\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-FOCUSED-RECHECK-2026-09-19.md:106: \badditional(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-FOCUSED-RECHECK-2026-09-19.md:13: \badditional(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-FOCUSED-RECHECK-2026-09-19.md:34: \badditional(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-FOCUSED-RECHECK-2026-09-19.md:45: \badditional(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-FOCUSED-RECHECK-2026-09-19.md:81: \badditional(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-IMPLEMENTATION-2026-09-19.md:77: \badditional(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-REVIEW-2026-09-19.md:33: \badditional(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-REVIEW-FOLLOWUP-2026-09-19.md:36: \badditional(ly)?\b
docs/development/reviews/OBX-004-JOB-LOAD-SAFETY-REVIEW-FOLLOWUP-2026-09-19.md:74: \badditional(ly)?\b
docs/development/reviews/OBX-006-CONTAINMENT-REVIEW-2026-09-07.md:144: \badditional(ly)?\b
docs/development/reviews/PR01-OB-001-2026-09-06.md:226: \badditional(ly)?\b
docs/development/reviews/PR01-OB-001-2026-09-06.md:242: \badditional(ly)?\b
docs/development/reviews/PR01-OB-001-FOCUSED-RECHECK-2026-09-06.md:202: \badditional(ly)?\b
docs/development/reviews/PR01-OB-001-REVIEW-FOLLOWUP-2026-09-06.md:261: \badditional(ly)?\b
docs/development/reviews/PR02-OB-003-EXTERNAL-REVIEW-2026-09-07.md:17: \badditional(ly)?\b
docs/development/reviews/PR02-OB-003-EXTERNAL-REVIEW-2026-09-07.md:36: \badditional(ly)?\b
docs/development/reviews/PR02-OB-003-EXTERNAL-REVIEW-2026-09-07.md:50: \badditional(ly)?\b
docs/development/reviews/PR02-OB-003-EXTERNAL-REVIEW-2026-09-07.md:207: \badditional(ly)?\b
docs/development/reviews/PR03-OB-002-IMPLEMENTATION-2026-09-07.md:197: \badditional(ly)?\b
docs/development/reviews/PR03-OB-002-REVIEW-FOLLOWUP-2026-09-07.md:113: \badditional(ly)?\b
docs/development/reviews/PR03-OB-002-UI-PRECEDENCE-CLOSEOUT-2026-09-07.md:76: \badditional(ly)?\b
docs/development/reviews/PR03-OB-002-UI-PRECEDENCE-CLOSEOUT-2026-09-07.md:191: \badditional(ly)?\b
docs/development/reviews/PR03-OB-002-UI-PRECEDENCE-CLOSEOUT-2026-09-07.md:395: \badditional(ly)?\b
docs/development/reviews/PR03-OB-002-UI-TARGETED-RECHECK-2026-09-07.md:136: \badditional(ly)?\b
docs/development/reviews/PR04-OB-004-BOUNDARY-DECISION-2026-09-07.md:348: \badditional(ly)?\b
docs/development/reviews/PR04-OB-004-SLICE-A-CODEX-REVIEW-2026-09-08.md:3: \badditional(ly)?\b
docs/development/reviews/PR04-OB-004-SLICE-A-F5-TRUST-DECISION-2026-09-08.md:208: \badditional(ly)?\b
docs/development/reviews/PR04-OB-004-SLICE-A-REVIEW-RESPONSE-2026-09-08.md:17: \badditional(ly)?\b
docs/development/reviews/PR04-OB-004-SLICE-A-REVIEW-RESPONSE-2026-09-08.md:238: \badditional(ly)?\b
docs/development/reviews/WINDOWS-COMPARISON-ALPHA-PACKAGE-IMPLEMENTATION-2026-09-21.md:193: \badditional(ly)?\b
docs/development/reviews/WINDOWS-COMPARISON-ALPHA-PACKAGE-IMPLEMENTATION-2026-09-21.md:225: \badditional(ly)?\b
docs/development/reviews/WINDOWS-INVENTORY-ALPHA-PACKAGE-REVIEW-2026-09-21.md:61: \badditional(ly)?\b
docs/development/reviews/WINDOWS-INVENTORY-ALPHA-PACKAGE-REVIEW-2026-09-21.md:92: \badditional(ly)?\b
docs/development/reviews/WINDOWS-INVENTORY-ALPHA-PACKAGE-REVIEW-2026-09-21.md:112: \badditional(ly)?\b
scripts/gui-preview/README.md:129: \badditional(ly)?\b
scripts/gui-preview/README.md:147: \badditional(ly)?\b
scripts/gui-preview/README.md:255: \badditional(ly)?\b
scripts/gui-preview/README.md:269: \badditional(ly)?\b
scripts/windows-alpha/SUPPORTED.md:22: \badditional(ly)?\b
ui/index.html:3228: \badditional(ly)?\b
docs/development/reviews/PR01-OB-001-REVIEW-FOLLOWUP-2026-09-06.md:201: \brobust(ness)?\b
docs/CONTRIBUTING.md:205: \bwill be [a-z]+ed\b
docs/development/CODEX_HANDOFF.md:175: \bwill be [a-z]+ed\b
docs/development/NEXT_ACTIONS.md:819: \bwill be [a-z]+ed\b
docs/development/OB_STATUS.md:1242: \bwill be [a-z]+ed\b
docs/development/PERSISTENCE_REVIEW-2026-09-19.md:40: \bwill be [a-z]+ed\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-IMPLEMENTATION-2026-09-20.md:11: \bwill be [a-z]+ed\b
docs/development/reviews/GUI-DISPOSABLE-CATALOG-IMPLEMENTATION-2026-09-20.md:13: \bwill be [a-z]+ed\b
docs/development/reviews/OB-006-KEYSTORE-VALIDATION-DETACHED-REVIEW-2026-09-19.md:23: \bwill be [a-z]+ed\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-IMPLEMENTATION-2026-09-19.md:12: \bwill be [a-z]+ed\b
docs/development/reviews/OBX-004-CONFIG-READ-SAFETY-IMPLEMENTATION-2026-09-19.md:52: \bwill be [a-z]+ed\b
docs/development/reviews/OBX-006-WINDOWS-UNICODE-IMPLEMENTATION-2026-09-07.md:13: \bwill be [a-z]+ed\b
```

## Follow-up — feature regressions on both catalog engines

**34 tests passed per engine, with zero failures and zero skips.** The selection covers Card Check including incomplete results and device identity, Home for NAS and removable volumes, treemap rollups, folder pagination and saved comparisons, routes and export. The wording findings above remain open.

Command for each of `sqlite` and `json`:

```sh
OBELISK_CATALOG_ENGINE=<engine> go test -mod=readonly -count=1 -json -run '^(TestCardCheck|TestHome_|TestTreemap|TestFolderTree|TestCompare_)' .
```
