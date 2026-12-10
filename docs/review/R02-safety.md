Status: COMPLETE

# Safety and deletion review

Source: main at `dd271ca66b47b0b0284de2241aa24b193dcd2274`. Rules and decisions were read from `obk-p001-ledger` at `009deebed96f1a9f41658b48855a622a0320230e`.

Started: 2026-12-09T22:04:44-05:00


## Rule grades

| ID | Implemented | Test | Docs | Gaps | Severity | Source |
| --- | --- | --- | --- | --- | --- | --- |
| D01, D96 | partly | `TestSourcePaths_EveryAdditionGoesThroughTheGate` | ROADMAP, STATUS | Opened-object and source-generation checks are present. Combined platform alias coverage is incomplete. | Low | `source_gate.go:92,183,339,387` |
| D42, D43, D97 | partly | `TestRemovals_OnlyTheHelperAndTheGateRemoveFiles` | CONTRIBUTING, STATUS | A static list of removal and replacement operations checks call placement. It does not prove all writable opens and wrapper inputs. | Low | `removal_rule_test.go:140` |
| D82, D83, D84 | partly | `TestMirrorKeep_KeepsTheOlderVersion` | KNOWN_ISSUES | Runtime mirror, export and overwrite publication still require supported destinations. | Low | `mirror_previous.go:7`, `destructive_ops.go:17` |

## 1. File mutation call sites

This inventory covers Go production call sites found through the OS entry points, the root and destination abstractions, and the project's mutation helpers. Each row shows the authority the call delegates to or must establish. The test suite contains its own scratch writers outside this table. In-memory writes, comments and ordinary read-only opens are omitted. Bulk SQL changes, commands run outside the process, and callers reached only through an interface require a separate call-graph pass.

| Source | Object being changed | Owner or creator | Authority or guard |
| --- | --- | --- | --- |
| `appbackup.go:287` | Backup export, export sidecar or restore stage | This backup or restore | Guarded output and checked staging |
| `appbackup.go:325` | Backup export, export sidecar or restore stage | This backup or restore | Guarded output and checked staging |
| `appbackup.go:766` | Backup export, export sidecar or restore stage | This backup or restore | Guarded output and checked staging |
| `bagit.go:190` | Package tags, manifest or BagIt output | This new package or export | Exclusive staging or guarded output |
| `bagit.go:195` | Package tags, manifest or BagIt output | This new package or export | Exclusive staging or guarded output |
| `bagit.go:267` | Package tags, manifest or BagIt output | This new package or export | Exclusive staging or guarded output |
| `bagit.go:335` | Package tags, manifest or BagIt output | This new package or export | Exclusive staging or guarded output |
| `bagit.go:340` | Package tags, manifest or BagIt output | This new package or export | Exclusive staging or guarded output |
| `burner.go:238` | Temporary optical copy ID | Burn staging area | Live source reservation, staged metadata and scratch cleanup |
| `burner.go:239` | Temporary optical copy ID | Burn staging area | Live source reservation, staged metadata and scratch cleanup |
| `catalog_export.go:41` | Catalog export staging output | This export | Guarded output and exclusive naming |
| `catalogdb_backup.go:76` | Catalog backup, staging database or live catalog | Obelisk data directory | Exclusive creation or catalog replacement under the data owner and restore gate |
| `catalogdb_backup.go:102` | Catalog backup, staging database or live catalog | Obelisk data directory | Exclusive creation or catalog replacement under the data owner and restore gate |
| `catalogdb_backup.go:369` | Catalog backup, staging database or live catalog | Obelisk data directory | Exclusive creation or catalog replacement under the data owner and restore gate |
| `catalogdb_backup.go:410` | Catalog backup, staging database or live catalog | Obelisk data directory | Exclusive creation or catalog replacement under the data owner and restore gate |
| `catalogdb_backup.go:411` | Catalog backup, staging database or live catalog | Obelisk data directory | Exclusive creation or catalog replacement under the data owner and restore gate |
| `catalogdb_backup.go:546` | Catalog backup, staging database or live catalog | Obelisk data directory | Exclusive creation or catalog replacement under the data owner and restore gate |
| `catalogdb_copy_values.go:125` | Copy-values comparison staging file | This check | Exclusive temporary creation |
| `catalogdb_migrate.go:177` | Migration lock, staging data or catalog sidecars | Obelisk data directory | Migration and data-owner locks, staging identity and catalog validation |
| `catalogdb_migrate.go:189` | Migration lock, staging data or catalog sidecars | Obelisk data directory | Migration and data-owner locks, staging identity and catalog validation |
| `catalogdb_migrate.go:199` | Migration lock, staging data or catalog sidecars | Obelisk data directory | Migration and data-owner locks, staging identity and catalog validation |
| `catalogdb_migrate.go:207` | Migration lock, staging data or catalog sidecars | Obelisk data directory | Migration and data-owner locks, staging identity and catalog validation |
| `catalogdb_migrate.go:214` | Migration lock, staging data or catalog sidecars | Obelisk data directory | Migration and data-owner locks, staging identity and catalog validation |
| `catalogdb_migrate.go:319` | Migration lock, staging data or catalog sidecars | Obelisk data directory | Migration and data-owner locks, staging identity and catalog validation |
| `catalogdb_migrate.go:830` | Migration lock, staging data or catalog sidecars | Obelisk data directory | Migration and data-owner locks, staging identity and catalog validation |
| `catalogdb_migrate.go:851` | Migration lock, staging data or catalog sidecars | Obelisk data directory | Migration and data-owner locks, staging identity and catalog validation |
| `catalogdb_migrate.go:852` | Migration lock, staging data or catalog sidecars | Obelisk data directory | Migration and data-owner locks, staging identity and catalog validation |
| `compare.go:264` | Comparison staging file | This comparison | Staged save cleanup |
| `compare.go:269` | Comparison staging file | This comparison | Staged save cleanup |
| `copy_id.go:91` | Copy identity sidecar | Current package write | Guarded output handle |
| `dataowner.go:140` | Data-folder owner lock and diagnostic text | Obelisk data folder | OS lock before updating the lock record |
| `dataowner.go:155` | Data-folder owner lock and diagnostic text | Obelisk data folder | OS lock before updating the lock record |
| `destructive.go:315` | Selected user files and empty directories | User data | Typed gate and checked root-relative removal |
| `destructive.go:344` | Selected user files and empty directories | User data | Typed gate and checked root-relative removal |
| `deststage_noreplace_linux.go:15` | Fresh Linux publication | Current guarded stage | RENAME_NOREPLACE |
| `deststage_noreplace_unix.go:14` | Stage name after a successful hard-link publish | Current guarded stage | No-replace link and owned-stage unlink |
| `deststage_unix.go:56` | Guarded scratch and final destination | Current guarded write, possibly existing authorized file | Validated handles, fresh stage, publication mode and cleanup |
| `deststage_unix.go:112` | Guarded scratch and final destination | Current guarded write, possibly existing authorized file | Validated handles, fresh stage, publication mode and cleanup |
| `deststage_unix.go:168` | Guarded scratch and final destination | Current guarded write, possibly existing authorized file | Validated handles, fresh stage, publication mode and cleanup |
| `dvdisaster.go:152` | Optical ECC stage or output sidecar | Current optical operation | Staging authority checked at caller |
| `escrow.go:362` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:423` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:429` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:444` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:575` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:581` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:598` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:602` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:606` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:607` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:644` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `escrow.go:645` | Bundle docs, exported component, download stage or download record | Obelisk bundle or cache | Guarded export; current stage cleanup; cache validation |
| `finalize.go:388` | Volume seal and inventory or its stage | Obelisk seal or new output | Destination authority and checks for own prior sidecars |
| `finalize.go:395` | Volume seal and inventory or its stage | Obelisk seal or new output | Destination authority and checks for own prior sidecars |
| `finalize.go:441` | Volume seal and inventory or its stage | Obelisk seal or new output | Destination authority and checks for own prior sidecars |
| `gpgpin.go:80` | GnuPG session temporary folder | This invocation | Recorded scratch identity |
| `gui_inventory.go:388` | Inventory export stage | Current inventory write | Exclusive stage in validated parent |
| `heldsettings.go:69` | Held settings stage or app settings | Obelisk data directory | Settings lock and staged save |
| `heldsettings.go:70` | Held settings stage or app settings | Obelisk data directory | Settings lock and staged save |
| `keystore_lock.go:106` | Key locks, previous gen, live keystore or stage | Configured key store, app stage | Key write lock, validated distinct locations and read-back |
| `keystore_lock.go:221` | Key locks, previous gen, live keystore or stage | Configured key store, app stage | Key write lock, validated distinct locations and read-back |
| `keystore_lock.go:222` | Key locks, previous gen, live keystore or stage | Configured key store, app stage | Key write lock, validated distinct locations and read-back |
| `keystore_lock.go:244` | Key locks, previous gen, live keystore or stage | Configured key store, app stage | Key write lock, validated distinct locations and read-back |
| `keystore_lock.go:245` | Key locks, previous gen, live keystore or stage | Configured key store, app stage | Key write lock, validated distinct locations and read-back |
| `keystore_lock.go:260` | Key locks, previous gen, live keystore or stage | Configured key store, app stage | Key write lock, validated distinct locations and read-back |
| `keystore_lock.go:261` | Key locks, previous gen, live keystore or stage | Configured key store, app stage | Key write lock, validated distinct locations and read-back |
| `keystore_lock.go:305` | Key locks, previous gen, live keystore or stage | Configured key store, app stage | Key write lock, validated distinct locations and read-back |
| `mirror.go:89` | Mirror temporary or replacement publication | Mirror destination and this run’s scratch | Stage cleanup; keep-old publication and source gate at callers |
| `mirror.go:532` | Mirror temporary or replacement publication | Mirror destination and this run’s scratch | Stage cleanup; keep-old publication and source gate at callers |
| `outfolder.go:245` | Destination temporary and final names | This write or existing destination | Opened root; exclusive stage and guarded publication for destination mode |
| `outfolder.go:353` | Destination temporary and final names | This write or existing destination | Opened root; exclusive stage and guarded publication for destination mode |
| `outfolder.go:429` | Destination temporary and final names | This write or existing destination | Opened root; exclusive stage and guarded publication for destination mode |
| `outfolder.go:449` | Destination temporary and final names | This write or existing destination | Opened root; exclusive stage and guarded publication for destination mode |
| `ownerfile_other.go:10` | Owner-only stage | Current operation | Exclusive temp creation and scratch cleanup |
| `ownerfile_other.go:17` | Owner-only stage | Current operation | Exclusive temp creation and scratch cleanup |
| `per_copy.go:273` | Refill staging or prior build | Obelisk package stage | Scratch identity and record-before-cleanup |
| `per_copy.go:297` | Refill staging or prior build | Obelisk package stage | Scratch identity and record-before-cleanup |
| `per_copy.go:363` | Refill staging or prior build | Obelisk package stage | Scratch identity and record-before-cleanup |
| `pipeline.go:373` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `pipeline.go:375` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `pipeline.go:1370` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `pipeline.go:1459` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `pipeline.go:1541` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `pipeline.go:1645` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `pipeline.go:1665` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `pipeline.go:1678` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `pipeline.go:1833` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `pipeline.go:1913` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `pipeline.go:1968` | Keystore save, TAR manifest, staged tar, old build or restore note | Obelisk package or key stage | Key lock, exclusive package creation and scratch identity |
| `publish_absent_windows.go:40` | Fresh Windows publication | Calling operation | MoveFileEx without replace flag |
| `quarantine.go:955` | File selected for quarantine or return | User source or app quarantine | Opened-root move and validated quarantine paths |
| `recoverykit.go:73` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:91` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:94` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:99` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:110` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:128` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:135` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:140` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:174` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:187` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:191` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `recoverykit.go:203` | Kit notes, inventory, key cards and exports | This recovery kit | Guarded output, timestamped folder, owner-only modes for key files |
| `removal.go:53` | Output text or checked deletion target | App-produced note or user file | Output handle or delete-gate plan |
| `rename_retry.go:25` | Atomic save stage and final name | Calling publisher | Exclusive stage; replacing helper depends on caller authority |
| `rename_retry.go:52` | Atomic save stage and final name | Calling publisher | Exclusive stage; replacing helper depends on caller authority |
| `rename_retry.go:73` | Atomic save stage and final name | Calling publisher | Exclusive stage; replacing helper depends on caller authority |
| `rename_retry.go:87` | Atomic save stage and final name | Calling publisher | Exclusive stage; replacing helper depends on caller authority |
| `rename_retry.go:88` | Atomic save stage and final name | Calling publisher | Exclusive stage; replacing helper depends on caller authority |
| `scanhistory.go:117` | Scan-history staging file | Current scan | Project staging cleanup |
| `scratch.go:200` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:215` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:251` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:276` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:315` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:356` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:360` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:453` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:458` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:511` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:519` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:562` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:566` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:697` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:709` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:720` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:721` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:784` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch.go:787` | App scratch, stage, or owned object | Obelisk operation | Identity and no-follow checks; dedicated helper contract for fresh stage |
| `scratch_unix.go:10` | A name already proved owned | Calling operation | Descriptor-relative unlink; caller proves identity |
| `session_signin.go:141` | Owner sign-in token or temporary sign-in page | Obelisk session publisher | Owner-only publication and scratch stage cleanup |
| `session_signin.go:144` | Owner sign-in token or temporary sign-in page | Obelisk session publisher | Owner-only publication and scratch stage cleanup |
| `session_signin.go:249` | Owner sign-in token or temporary sign-in page | Obelisk session publisher | Owner-only publication and scratch stage cleanup |
| `session_signin.go:279` | Owner sign-in token or temporary sign-in page | Obelisk session publisher | Owner-only publication and scratch stage cleanup |
| `span.go:261` | Segment output or joined payload stage | Current span write or restore | Guarded destination and scratch lifetime |
| `span.go:547` | Segment output or joined payload stage | Current span write or restore | Guarded destination and scratch lifetime |
| `staged_swap.go:35` | Package staging directories | Existing and new Obelisk builders | Build lock and stage identity at callers |
| `store.go:1755` | Catalog, job file, backup or save stage | Obelisk data directory | Store save and atomic publication, exclusive creation for backups |
| `store.go:1906` | Catalog, job file, backup or save stage | Obelisk data directory | Store save and atomic publication, exclusive creation for backups |
| `store.go:1911` | Catalog, job file, backup or save stage | Obelisk data directory | Store save and atomic publication, exclusive creation for backups |
| `store.go:1915` | Catalog, job file, backup or save stage | Obelisk data directory | Store save and atomic publication, exclusive creation for backups |
| `store.go:1918` | Catalog, job file, backup or save stage | Obelisk data directory | Store save and atomic publication, exclusive creation for backups |
| `store.go:1920` | Catalog, job file, backup or save stage | Obelisk data directory | Store save and atomic publication, exclusive creation for backups |
| `store.go:2082` | Catalog, job file, backup or save stage | Obelisk data directory | Store save and atomic publication, exclusive creation for backups |
| `store.go:4134` | Catalog, job file, backup or save stage | Obelisk data directory | Store save and atomic publication, exclusive creation for backups |
| `store.go:4135` | Catalog, job file, backup or save stage | Obelisk data directory | Store save and atomic publication, exclusive creation for backups |
| `tarpkg.go:32` | New tar or one archive member being extracted | Current build or restore | Exclusive creation; extraction beneath an opened root |
| `tarpkg.go:234` | New tar or one archive member being extracted | Current build or restore | Exclusive creation; extraction beneath an opened root |
| `writecheck.go:243` | Synthetic permission-probe file | Current probe owns temporary name | Exclusive probe creation and bounded cleanup |
| `writecheck.go:256` | Synthetic permission-probe file | Current probe owns temporary name | Exclusive probe creation and bounded cleanup |
| `writecheck.go:272` | Synthetic permission-probe file | Current probe owns temporary name | Exclusive probe creation and bounded cleanup |
| `writecheck.go:296` | Synthetic permission-probe file | Current probe owns temporary name | Exclusive probe creation and bounded cleanup |
| `writecheck.go:317` | Synthetic permission-probe file | Current probe owns temporary name | Exclusive probe creation and bounded cleanup |
| `writecheck.go:327` | Synthetic permission-probe file | Current probe owns temporary name | Exclusive probe creation and bounded cleanup |
| `writer.go:69` | Media payload, generic helper destination or copy stage | Current package write or helper caller | Output handle and publish with digest; generic helper depends on caller |
| `writer.go:433` | Media payload, generic helper destination or copy stage | Current package write or helper caller | Output handle and publish with digest; generic helper depends on caller |
| `writer.go:1079` | Media payload, generic helper destination or copy stage | Current package write or helper caller | Output handle and publish with digest; generic helper depends on caller |
| `writer.go:1086` | Media payload, generic helper destination or copy stage | Current package write or helper caller | Output handle and publish with digest; generic helper depends on caller |

## 2. Rule-test baseline and scratch mutations

The Linux archive copy passed `TestRemovals_OnlyTheHelperAndTheGateRemoveFiles`, `TestSourcePaths_EveryAdditionGoesThroughTheGate` and `TestAuthorize_SeesASourceRegisteredSinceItsCheck` (24.4 seconds in the package). The archive needed `GOFLAGS=-buildvcs=false` for the subprocesses that collect Go export data. An attempted live-output integration case stopped at the cloud overlay destination check. Destination-write integration checks that require a supported filesystem are not run here; proven by CI.

An uncalled synthetic removal reference and an uncalled assignment to a synthetic folder-list field were placed in the archive copy only. They exercise the static tests without performing a filesystem write or deletion. Both tests rejected their synthetic mutation and the test process exited 1. The removal test reported the uncalled OS reference and the folder-list test reported the new assignment. The fixture was removed from the archive source after the run.

The removal rule resolves typed references and checks exact operation symbols and callers. The folder-list rule checks text for direct assignments and the internal append method. Neither alone proves authority for all writable opens, nor does it establish the identity of data passed into an allowed wrapper. The remaining confidence comes from the real-object, source-generation and destination integration tests.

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

## Validation and handoff

The report is the only repository file changed by this review. Baseline static
tests passed and the synthetic checks failed as intended. Native Windows checks,
supported-media tests and the full Linux/Windows matrix remain to be verified on
this branch. Destination-write checks are not run here; proven by CI. No code
change, merge, tag or push to main was performed.

Next prompt: OBK-R03 for keys and encryption. Consolidate findings separately in OBK-R09.

Completed: 2026-12-09T22:10:39-05:00
