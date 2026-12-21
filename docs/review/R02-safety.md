# Safety and deletion review

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #59](https://github.com/nathansottung/obelisk/pull/59).
> - **State today (checked 2026-12-21, main at `21338fd`):** no defect that loses user data was found. Two test gaps remain.
> - **Overruled or superseded:** the call-site inventory (about 160 rows, by line number) and the run log were left out; the line numbers had already moved.

**Marks (added 2026-12-21; the review below is unchanged).** Open = still true on main. Fixed = fixed on main. Changed = the code or text changed so the finding no longer reads as written. Not checked = not re-checked.

| Finding | Mark | Where |
|---|---|---|
| Medium: writable opens exceed the static guard’s symbol list | Open | `removal_rule_test.go:23-60` lists removal and replace calls, not every writable open |
| Low: native alias and read-only catalog cases lack evidence | Not checked | Needs a native Windows run |

## Rule grades

| ID | Implemented | Test | Docs | Gaps | Severity | Source |
| --- | --- | --- | --- | --- | --- | --- |
| D01, D96 | partly | `TestSourcePaths_EveryAdditionGoesThroughTheGate` | ROADMAP, STATUS | Opened-object and source-generation checks are present. Combined platform alias coverage is incomplete. | Low | `source_gate.go:92,183,339,387` |
| D42, D43, D97 | partly | `TestRemovals_OnlyTheHelperAndTheGateRemoveFiles` | CONTRIBUTING, STATUS | A static list of removal and replacement operations checks call placement. It does not prove all writable opens and wrapper inputs. | Low | `removal_rule_test.go:140` |
| D82, D83, D84 | partly | `TestMirrorKeep_KeepsTheOlderVersion` | KNOWN_ISSUES | Runtime mirror, export and overwrite publication still require supported destinations. | Low | `mirror_previous.go:7`, `destructive_ops.go:17` |

## 3. Windows grants and catalog destinations

- `destpolicy_windows.go:149–181,196–245` refuses mutation grants for Everyone, Guests and untrusted principals with rights outside the admitted cases. Matching built-in Users and Authenticated Users grants become findings. The system's narrow drive-root default becomes a separate finding. The policy distinguishes an inherited grant from a direct one and refuses untrusted ownership and a NULL DACL.
- `destchoice.go:136–151,395` converts findings into a destination decision. `TestDestChoice_NoWriteBeforeChoice`, `TestDestChoice_UseAnywayNeedsTypedWord` and `TestDestChoice_ReaskWhenPermissionsChange` exercise that behavior on Windows and require Windows CI.
- `catalogdb.go:123–205,380` checks locality, exclusively publishes newly created catalogs and opens a newer catalog through the SQLite read-only DSN. Writable opens use WAL, which propagates an error if the filesystem refuses the required operation. `catalogdb_fs_linux.go:37` and `catalogdb_fs_windows.go:17` check platform filesystem locality. Existing tests check the newer-schema and network decisions. A clean refusal on ACLs or a read-only mount needs an explicit platform test to distinguish write denial from a fallback or sidecar creation.

## 4. Mirror, export and overwrite

`mirror_previous.go:118,189,265,294` plans old-version retention, checks room for it, keeps the earlier bytes under `_obelisk-previous` and publishes the replacement after the keep succeeds. Hard-link publication and the fallback for filesystems without hard links have distinct code paths. `TestMirrorKeep_KeepsTheOlderVersion` and `TestMirrorKeep_OnExFAT` are the runtime proofs on an admitted filesystem.

`export_names.go:44–57` chooses a timestamped unused name and adds a numeric suffix on a collision. Individual export writers use exclusive creation/guarded publication. `TestExports_OrderedByWhenMade` and `TestExports_BagNames` cover sorting and format, alongside dedicated export writer tests.

`destructive.go:187` binds execution to the prepared action, checks the typed word and compares the checked target again. `destructive_ops.go:17,85,340,407` declares the Overwrite operations. `outfolder.go:58` selects replacement publication only for called overwrite flows. The basic gate is covered by `TestDestructive_PrepareThenExecute`; medium publication and overwrite recovery need native destination CI.

## 5. Alias and concurrent-source coverage

| Path feature | Reviewed behavior | Test or remaining evidence |
| --- | --- | --- |
| Symlinks and junctions | Destination and source comparison uses opened handles and registered ancestry. Nested reparse points are a separate Windows destination case. | `TestDestAuth_SymlinkAliasOfSourceRefused`, `TestDestAuth_JunctionAliasOfSourceRefused`, `TestDestAuth_NestedJunctionLeafRefused`. |
| Windows short names | The destination uses the object reached by the handle; lookup does not depend only on the typed folder string. | `TestDestAuth_ShortNameSpellingRefused`, `TestQuarantine_ShortNamesAreTheSameFolder`. |
| Unicode normalization and case | Mirror classification normalizes Unicode for collision keys. Source comparison cleans paths and folds Windows case, then checks canonical/object ancestry. A mirror collision test is not evidence for the source-boundary policy under every mounted filesystem. | `classify.go:76–99,257`, `store.go:33`, `source_gate.go:92–175`. Add a platform case that exercises a real equivalent spelling where the file system supports it. |
| Trailing dots, blanks and device names | Windows rejects ambiguous names before destination-relative publication. Linux's policy and exact whitespace handling differ. | `destpolicy_windows.go:29–57`, `TestDestRel_RejectsDeviceNames`, `TestDestAuth_ExactWhitespaceNames`. |
| Source added during a job | Generation checks detect sources added while permission is decided. A live reservation then blocks overlapping registrations until the writer releases it. | `TestAuthorize_SeesASourceRegisteredSinceItsCheck` passed in all four cases. `TestLiveOutput_RefusedSourceAddsNothingAndWorksAfterRelease` reached the overlay refusal locally. |

The removal rule resolves typed references and checks exact operation symbols and callers. The folder-list rule checks text for direct assignments. Neither alone proves authority for all writable opens. “The inventory” below is the call-site list left out of this copy; it is in [PR #59](https://github.com/nathansottung/obelisk/pull/59).

## Findings, highest severity first

**Medium — writable-open coverage exceeds the static guard's symbol list.**
The inventory includes write-capable descriptor opens in addition to truncation and
rename operations. The AST test identifies named destructive primitives and selected
wrapper callers, but an allowed helper's ownership assumptions and write-capable
descriptor lifetime still need review. The audit did not establish an unguarded
write to existing user data. Proposed test `TestWritableFileOpensRequireOwnership`
should cover write-capable opens and delegate each admitted case to an ownership
or destination-gate test. A harmless, uncalled fixture can prove the analyzer
notices unsupported work without touching user data.

**Low — native alias and read-only catalog combinations lack local evidence.**
Add `TestSourceBoundary_EquivalentNamesAndLiveRegistration` on native Windows
and `TestCatalogOpen_ReadOnlyFolderLeavesNoSidecars` with a supported read-only
folder. Assert an unchanged source tree and an actionable refusal. The Linux
overlay run cannot prove native acceptance cases.
