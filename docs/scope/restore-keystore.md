# Scope: restore-keystore

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #53](https://github.com/nathansottung/obelisk/pull/53).
> - **State today (checked 2026-12-21, main at `21338fd`):** a plan. Its restore half (restore to a smaller array) is not built apart from the repair space check ([#102](https://github.com/nathansottung/obelisk/pull/102)). Its keystore half is the open issue [#43](https://github.com/nathansottung/obelisk/issues/43), the last step of M5 Encryption.
> - **Overruled:** none. It mixes work for the beta with later work; read each half on its own.

## 1. What it does

Restore to a smaller replacement array by showing what fits in the free space you choose to make available. Select files or complete packages and review what will remain unrestored before writing. Also let Obelisk recognize a keystore drive you put away by a stable disk identity, so a safe write of an existing encrypted package can distinguish that known disk from the destination during a later session.

## 2. Rulings

- D01, D42, D43, D45, D48, D96 and D97 govern restore output and compatibility. Do not delete, overwrite, move or trim existing files to fit.
- D02, D05, D40, D41, D66, D88, D89, D92 and D100 require reading and verifying the selected copy against its own evidence. Older and private packages keep the stock hand-restore path.
- D77–D81, D113 and D114 govern key custody. A known offline disk can establish destination separation only when the destination's identity is trusted. It cannot supply a missing key or satisfy the existing rule that a key change be written and read back from each participating keystore.
- Using an unavailable disk as placement evidence would modify the current offline refusal under D78. A narrow, explicit ruling should permit this only for fully identified and still-valid records. Unknown, stale, cloned, ambiguous or changed identities retain the current refusal and existing logged override, subject to the owner's decision. This work must not make creating or changing keys possible while a required keystore is absent.

## 3. User flow and screen copy

1. In **Restore**, choose a copy or imported manifest, then **Choose files to restore** and **Choose a destination folder**. Existing package/file actions feed the same estimator.
2. **Restore space** displays “Your selected files need …”, “Temporary files may use …” and “This folder currently has … free”. Let the operator reserve a minimum amount of free space or lower the ceiling. Show “Obelisk won't delete or move any existing files.” Compute fit from the smaller of observed free space and the user budget, after subtracting the reserve exactly once.
3. When the selection cannot fit, offer **Change selection** and **Choose another folder**. Show selected, excluded and missing-source items separately, with the bytes that would remain unrestored. Refuse an unknown upper bound and never silently drop files. No system array changes are part of this feature.
4. **Start restore** repeats the estimates and says what will be restored. Revalidate the original source snapshot, opened destination identity and live free space at confirmation. On a shortage mid-run, stop with “Restore paused: more space is needed.” Show which selected groups were already published and which can be retried. A retry confirms current source and destination again. Retain the current no-overwrite rule for populated directories.
5. In **Keys**, with the keystore attached, use **Recognize this drive**. Show the keystore label, disk model/identifier hint, matched partition if relevant and status. “Known drive, put away” means verified ID saved, key file currently absent. “Drive cannot be identified” keeps the current refusal for affected writes. **Replace drive record** requires the actual validated keystore and fresh confirmation. A drive letter is only a display hint.

## 4. Catalog and schema

Use the existing copy hashes and package listings to calculate conservative output and temporary sizes. Preserve legacy behavior when no restore budget is provided to an existing API endpoint. Add optional request fields and a read-only estimate endpoint, or extend `/api/space-advice` with optional restore inputs. The first slice may store a nonsecret user-selected plan and receipts in job details; if cross-restart continuation is approved, add a versioned plan record with copy ID/hash, destination identity, ordered file groups and committed receipts. A missing record leaves a retry uncredited.

Store keystore disk enrollment as an optional config record linked to the validated keystore entry. Include identity kind, normalized physical identity set, enrollment generation, and state; preserve `keystore_paths`. Older configs have no trusted enrollment. Use existing configuration replacement and keystore locks. Never infer enrollment from a copied configuration, model/size alone, serial of a USB bridge without independent evidence, partition ID alone, removable drive letter, or Windows disk number. Reject inconsistent duplicate IDs. If enrollment is moved to catalog tables, require a safe additive schema change on both engines, with portable JSON round-trip and restore equivalence tests.

## 5. Existing code

| Area | Current entry point |
| --- | --- |
| Package and file restore routes | `main.go:2463`, `main.go:2519` |
| Guarded package and version restore | `writer.go:847`, `restore_guard.go:227`, `restore_guard.go:255`, `versions.go:351` |
| Existing advisory/preflight sizes | `space.go:75`, `pipeline.go:1377`, `writer.go:1110` |
| Current placement policy and disk comparison | `key_placement.go:91`, `key_placement.go:139`, `key_placement.go:150` |
| Physical disk and partition discovery | `deviceid_windows.go:19`, `deviceid_windows.go:45`, `physdisk_windows.go:52`, `physdisk_linux.go:52` |
| Valid keystore sets and config publication | `keystore_rules.go:105`, `keystore_validation.go:18`, `keystore_lock.go:71`, `config.go:167`, `config.go:338` |

## 6. Acceptance tests

| Proposed test | Failing-first case |
| --- | --- |
| `TestRestoreLowerBudgetRefusesWithoutMutation` | Free bytes suffice, but the user-selected available budget cannot hold the selected payload plus peak scratch bytes. Assert that nothing is published or removed. |
| `TestRestoreRecheckChangedDestinationOrAvailableSpace` | Swap the destination identity or lower live free bytes after preview. Confirmation and retry must revalidate and fail safely. |
| `TestRestoreSelectedFilesReportsExcludedAndUnknown` | Supply mixed availability, sparse members and incomplete sizes. The preview distinguishes selected, excluded and unavailable, uses conservative bounds and never silently drops a file. |
| `TestRestoreRetryReusesOnlyMatchingPublishedReceipts` | Interrupt after publishing one group. The next confirmed run hashes matching planned output and refuses mismatched or unowned files, without counting either twice. |
| `TestKnownOfflineKeystoreDoesNotFollowDriveLetter` | Enroll a disk, then change its disk number/drive letter and give its old letter to another disk. Writes sharing any member of the enrolled physical set still refuse; writes to a fully proven separate disk may pass placement for an existing encrypted package. |
| `TestKeystoreEnrollmentRejectsCollisionAndDoesNotAuthorizeKeyChange` | Reuse an identifier, clone the registered partition and attempt a generated-key write while one participant is absent. Refuse ambiguous placement and keep key change blocked. |

Prove the cases in matching Linux and Windows CI and validate disk recognition with approved physical devices.

## 7. User-data risks

Insufficient space could leave partial output or make an archive unavailable. Keep the source untouched, reserve conservative scratch, publish only verified output and record the partial result honestly. Path aliases and mount swaps require rechecking the opened destination. Multiple partitions on one disk never count as separate custody. Device serials can be missing, reused or supplied by an enclosure, so use only approved stable identity evidence. Never equate offline placement evidence with decryption availability, and never discard the only known good keystore or expose its secrets to the catalog.

## 8. Questions for the owner

| Question | Options and recommendation |
| --- | --- |
| What restore selection ships first? | Explicit files/packages or automatic optimization across drives. Recommend explicit selections with a preview and a reserve, then evaluate a multi-drive planner. |
| May a run resume after restart? | Report what completed and let the operator rerun selections, or persist exact receipts. Recommend same-version resumable plans only when receipt identity and verified bytes can be proved. |
| What disk evidence warrants offline trust? | Disk serial alone, multiple matching stable signals, or approved hardware identifiers with strict conflict handling. Recommend the last option and keep refusal when there is any ambiguity. |
| Which operation may use the offline check? | Existing encrypted package placement only, or builds and key changes too. Recommend placement only. Keep missing-key generation/sync limits and expose the remaining restriction in UI. |

## 9. Size and order of work

L, split into five steps: shared restore estimator, selected restore and storage reserve checks, restart receipts if approved, stable disk enrollment and remount qualification, then guarded offline placement for existing packages. Coordinate the estimator with the beta-finish scope. Each step should start with failing tests for both engines or the relevant physical-device CI.
