# Tests and documentation review

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #62](https://github.com/nathansottung/obelisk/pull/62).
> - **State today (checked 2026-12-21, main at `21338fd`):** the suite could not finish where it was run (a cloud folder that the write guard refused), so the coverage tables were left out. The documentation findings in Step 5 are what is kept. Several handbook pages have changed since.
> - **Overruled or superseded:** the sampled coverage figures, the rule-to-test map and the repeated-run comparison were left out. Go 1.25 in the README is fixed.

**Marks (added 2026-12-21; the review below is unchanged).** Open = still true on main. Fixed = fixed on main. Changed = the code or text changed so the finding no longer reads as written. Not checked = not re-checked.

| Finding | Mark | Where |
|---|---|---|
| High: handbook treats an adoption hash as proof of integrity | Fixed | [#81](https://github.com/nathansottung/obelisk/pull/81); handbook 08 step 5. Loose files adopted from a folder still count from that day’s hash (KNOWN_ISSUES.md). |
| High: README says a campaign checks everything on one tape | Open | `README.md:497`; segments of a spanned set are not looked for (`writer.go:773-830`, issue [#38](https://github.com/nathansottung/obelisk/issues/38)) |
| High: handbook says a retry checks what reached the drive | Changed | Failed copies no longer count ([#80](https://github.com/nathansottung/obelisk/pull/80); `incremental.go:92-125`), but a file recorded as copied and later lost from the drive is not noticed, and handbook 11 still says otherwise |
| Medium: README intro says the stock-tool restore test is pending | Open | `README.md:22`; CI runs it on every push |
| Medium: README and handbook say there is no delete action / the app never deletes | Open | `README.md:981`, `docs/handbook/00-what-is-this.md:52`; the delete gate exists |
| Medium: “writes an inventory file onto each adopted drive” and “each medium carries a catalog snapshot” | Open | `docs/handbook/06-discs-and-drives.md:116` (inventory file on each adopted drive) and `08-getting-files-back.md:155` (a snapshot on each medium); neither is true of every medium |
| Medium: restore needs an empty output folder in all cases | Open | `docs/handbook/08-getting-files-back.md:17` |
| Low: README build guide says Go 1.25 | Fixed | README now says Go 1.27.2 |
| Low: handbook says the app never sends anything over the internet | Open | `docs/handbook/04-the-3-2-1-setup.md:5`; the escrow fetch does |
| Medium: two devices shown as advice, keystore paths shown as ready | Open | `docs/handbook/02-set-up-safely.md:48` |
| Medium: settings come back by themselves on a new computer | Open | handbook 12; `appbackup.go` holds the settings that choose what runs |
| Medium: a newer app version is always refused | Open | `appbackup.go:458` checks the schema number |
| Medium: spanned parity on the last tape only | Open | `KNOWN_ISSUES.md:81`, `span.go:89` |
| Low: one guard for every write path | Open | `docs/handbook/10-where-your-data-lives.md:72` |
| The remaining rows | Not checked |  |

## Step 3. Test sensitivity and timing

A scratch Go overlay replaced five isolated behaviors together. The selected baseline used the unmodified source and JSON engine, then the same command ran against the overlay. All five baseline tests passed. All five overlay tests failed with the expected assertions. No source change or fixture was committed.

| Test | Scratch change | Failure observed |
| --- | --- | --- |
| `TestCardCheck_UnhashableFileMakesItIncomplete` | Force the incomplete flag false. | The unreadable file must make the result incomplete. |
| `TestCatalogLegacyMigratesAndBacksUp` | Place the migration copy under an unexpected scratch prefix. | The test finds no required pre-schema backup. |
| `TestParseSmart_AtaBadSectorsAdvises` | Clear the SMART advisory flag. | Reallocated or pending sectors must raise the advisory. |
| `TestParseTapeinfo` | Clear the cleaning recommendation. | Clean Now flag must set the cleaning recommendation. |
| `TestFolderTreePaginationWindow` | Remove the upper page-size clamp. | An oversized request returns 450 rows instead of 200. |

- [Compare UI wiring](../../compare_test.go#L202) tests source substring presence. It can pass when the live event-handler path is broken. Exercise the view and verify a rendered difference row and export result under a browser harness.
- [Batch commit interval](../../store_engine_test.go#L108) sleeps 400 ms to cross a 300 ms threshold. An injected clock would make the timing boundary deterministic and faster.
- [Windows database-open hold tests](../../catalogdb_open_windows_test.go#L43) release their lock after a fixed 400 ms delay. Add an explicit signal that the opener entered the blocked state before allowing release.
- [Seeing what happened wait helper](../../seeing_what_happened_test.go#L70) uses bounded polling with explicit job states. Its sleep is a polling interval and is not evidence of a weak assertion.

## Step 5. Documentation findings

The following statements conflict with the reviewed code or need a narrower description. Roadmap items explicitly framed as goals, including 3M/115 TB, are future checks rather than claims of completed proof.

| Severity | Claim | What the reviewed code shows | Test to add or extend |
| --- | --- | --- | --- |
| High | [Handbook restore guidance](../handbook/08-getting-files-back.md#L145) treats the adoption hash as proof of integrity. | Adoption can establish the copy’s first baseline from bytes now present and mark it adopted-verified. With no independent earlier digest, matching a newly computed hash proves later consistency only. See [adopt.go:283](../../adopt.go#L283) and [adopt.go:328](../../adopt.go#L328). | Compare import of one artifact with a trusted expected digest to one with no baseline. The result and wording should distinguish independent match, mismatch and newly established baseline. |
| High | [README tape campaign](../../README.md#L497) says the job checks everything on one tape. [STATUS](../STATUS.md#L20) refers to whole-set span checks without the write-time qualifier. | Campaign discovery selects whole payload files, not individual segment files. The span writer verifies initial writes and reconciles segment hashes at completion. Post-write whole-set verification remains tracked in issue #38. See [writer.go:686](../../writer.go#L686) and [span.go:326](../../span.go#L326). | Campaign with a whole package alongside a spanned segment must show precisely what received credit. Add separate remount/reassemble coverage for a whole set. |
| Medium | [README introduction](../../README.md#L22) describes stock-tool restore as pending, then promises encryption and read-back for each copy. | Single and spanned hand restore run in CI. Build supports a nonencrypted payload and burn verification requires a configured mount. See [hand_restore_test.go:245](../../hand_restore_test.go#L245), [pipeline.go:1484](../../pipeline.go#L1484) and [burner.go:269](../../burner.go#L269). | Update the intro and assert burn without a read-back mount never receives verified-copy credit. |
| Medium | [README quarantine section](../../README.md#L980) says there is no delete action. The [handbook introduction](../handbook/00-what-is-this.md#L52) says the app never deletes user data. | Kept-version and other output removal can permanently remove user-selected files after confirmation. See [ui/index.html:3153](../../ui/index.html#L3153). Originals, removable outputs and app-owned temporary files need separate descriptions. | Confirmed output deletion changes exactly the authorized target, while canceled deletion preserves it. |
| Medium | [Handbook setup](../handbook/02-set-up-safely.md#L48) presents two physical devices as a recommendation and implies selected paths are ready. | Validation rejects same physical disk and requires readable keystores before encrypted build. Setup currently cannot create the initial files. See [keystore_rules.go:105](../../keystore_rules.go#L105), [pipeline.go:1292](../../pipeline.go#L1292) and [KNOWN_ISSUES](../KNOWN_ISSUES.md#L26). | Fresh-install walkthrough exercises same-disk refusal, missing first keystore and readiness after creation. |
| Medium | [Handbook old drives](../handbook/06-discs-and-drives.md#L116) promises an inventory file on each adopted drive. | Catalog remembers adoption snapshots without writing a sidecar to the old drive. Mirrors have a separate write path. See [dock.go:553](../../dock.go#L553) and [dock.go:989](../../dock.go#L989). | Read-only adoption must leave a before/after medium hash unchanged and show the catalog-backed inventory. |
| Medium | [Handbook restore guidance](../handbook/08-getting-files-back.md#L151) says each medium carries a catalog snapshot. | Finalization writes this snapshot as an optional seal sidecar. Adoption does not add it. See [finalize.go:388](../../finalize.go#L388) and [dock.go:553](../../dock.go#L553). | Recover on fresh installation from a medium with only its package artifacts, then from a sealed medium. |
| Medium | [Handbook new-computer guide](../handbook/12-moving-to-a-new-computer.md#L80) says settings return automatically. | Restore can hold program settings until subsequent confirmation and preserve current key path selections. See [appbackup.go:633](../../appbackup.go#L633). | New-machine app backup import with unavailable saved paths shows the staged settings and preserves current settings until confirmed. |
| Medium | [Known issues](../KNOWN_ISSUES.md#L73) says a written package cannot be rebuilt and places spanned parity on the last tape only. | Rebuild can publish a new staged generation while old copies remain unchanged. Spanning can place parity alongside final data or on its own final medium. See [pipeline.go:1230](../../pipeline.go#L1230) and [span.go:81](../../span.go#L81). | Rebuild with an earlier readable copy, plus a restore drill with a dedicated parity tape. |
| High | [Handbook incremental retry](../handbook/11-keeping-a-backup-current.md#L32) promises checking what reached the drive. | Hash selection comes from non-superseded copy records for the volume, without re-reading the bytes or checking the copy verification status. See [incremental.go:90](../../incremental.go#L90). | A cataloged failed copy and a later-deleted file each need a retry fixture that checks the promised behavior. |
| Medium | [Handbook restore guidance](../handbook/08-getting-files-back.md#L17) requires an empty output folder in all cases. | Guarded systems allow existing output with noncolliding paths, while unguarded systems require a new folder. See [restore_guard.go:227](../../restore_guard.go#L227). | Check empty, existing noncolliding and existing colliding outputs on both path types. |
| Medium | [Handbook new-computer guide](../handbook/12-moving-to-a-new-computer.md#L76) says backups from a newer app build are always refused. | The refusal checks a newer backup schema number. See [appbackup.go:457](../../appbackup.go#L457). | Future app version with current schema and future schema with current version should exercise both sides. |
| Low | [Data locations guide](../handbook/10-where-your-data-lives.md#L72) names a single guard for every write path. | That helper is pathname preflight. Restore uses descriptor-based authorization through the destination guard. See [store.go:2460](../../store.go#L2460) and [restore_guard.go:227](../../restore_guard.go#L227). | Document both stages with existing real-location regression evidence. |
| Low | [README build guide](../../README.md#L1369) specifies Go 1.25+. | Module minimum is Go 1.26.0 and pinned toolchain is 1.27.0. See [go.mod:3](../../go.mod#L3) and [go.mod:9](../../go.mod#L9). | A doc check compares the build guide with the module minimum and toolchain. |
| Low | Handbook setup and troubleshooting describe the app as never sending anything over the internet. | User-triggered escrow fetch opens outbound requests for tool downloads. This is distinct from uploading archive contents. See [main.go:2705](../../main.go#L2705) and [escrow.go:454](../../escrow.go#L454). | Test the ordinary offline path and verify that fetch asks for a user action and requests only the documented artifacts. |

Rulings with no test that proves them on 2026-12-09: D09, D10 (schedule), D11, D13, D14, D16, D21 (since replaced by D123), D28 (3-2-1 end to end), D30, D31, D47, D48 and D72. Not re-checked.
