# What runs — December 2026 audit (step 2)

Run 2026-12-11, 14:30–14:56 Eastern, on the laptop described in DEFERRED.md. Commit: main `dd271ca`. Go 1.27.4 (`GOTOOLCHAIN=local`, `GOFLAGS=-mod=readonly`; go.mod asks for toolchain go1.27.0 or newer). `TMP` and `TEMP` were `%USERPROFILE%\obelisk-test-tmp2`. Tools on PATH: `C:\Windows\system32\tar.exe`, `C:\Program Files\GnuPG\bin\gpg.exe` (2.5.24), `C:\Tools\par2\par2.exe` (1.4.0). Script and raw output: `%USERPROFILE%\obelisk-test-tmp2\audit-run\` (`run.log`, `test-sqlite.jsonl`, `test-json.jsonl`, `gate-*.txt`, `hand-restore.txt`, `vet.txt`).

## Builds — all six targets, CGO off

`CGO_ENABLED=0 GOOS=… GOARCH=… go build -o <file> .`, then the same with `-tags guionly`.

| Target | Full build | `guionly` build |
| --- | --- | --- |
| windows/amd64 | ✓ 25,131,008 bytes | ✓ 8,586,752 bytes |
| windows/arm64 | ✓ 23,203,840 | ✓ 7,834,112 |
| linux/amd64 | ✓ 24,862,803 | ✓ 8,352,186 |
| linux/arm64 | ✓ 23,280,141 | ✓ 7,766,185 |
| darwin/arm64 | ✓ 23,517,410 | ✓ 7,856,146 |
| darwin/amd64 | ✓ 24,918,064 | ✓ 8,443,040 |

`go vet ./...`: exit 0, no output.

## Full suite on both catalog engines, with the known-failure gate

Commands, from the repository folder:

```
$env:OBELISK_CATALOG_ENGINE='sqlite'; go test -json -count=1 -timeout 50m ./... > test-sqlite.jsonl
node scripts/ci/go-known-failures.mjs test-sqlite.jsonl
$env:OBELISK_CATALOG_ENGINE='json';   go test -json -count=1 -timeout 50m ./... > test-json.jsonl
node scripts/ci/go-known-failures.mjs test-json.jsonl
```

| Engine | Top-level tests passed | Failed | **Skipped (not passes)** | Subtests passed | Package time | Gate |
| --- | --- | --- | --- | --- | --- | --- |
| SQLite (the default) | 1,068 | 0 | **41** | 4,116 | 750.9 s | ✓ passed: 0 known failures, 7 of 7 must-pass tests passed |
| catalog.json | 1,090 | 0 | **19** | 4,154 | 533.0 s | ✓ passed: 0 known failures, 7 of 7 must-pass tests passed |

`go test` exited 0 on both engines; stderr was empty on both. The known-failure list (`scripts/ci/go-known-failures.mjs`) is empty, so the gate requires zero failures.

Slowest tests on SQLite: `TestCatalogUpgrade_EndToEndOnARealV8DataFolder` 39.7 s, `TestGUIOnlyBinary` 19.6 s, `TestFrozenCatalogs_MigrateAndOldCopiesKeepWorking` 17.9 s, `TestFrozenBackups_RestoreOnBothEngines` 17.4 s, `TestOwner_TwoInstancesOneDataFolder` 14.8 s.

## Hand-restore gate

`node scripts/ci/hand-restore.mjs` exited 0: `TestHandRestore_FromRESTORE_txt` (both `encrypted=false` and `encrypted=true`), `TestHandRestore_SpannedFromRESTORE_txt` and `TestBuildChunk_GpgOutputIsPinned` passed, none skipped.

## Every skipped test, and why

Reasons are the tests' own skip messages. None of these counts as passed. Tests that need a real drive are also in DEFERRED.md, section A.

| Test | SQLite | catalog.json | Reason given |
| --- | --- | --- | --- |
| `TestCardCheck_UnlistableDirMakesItIncomplete` | skip | skip | POSIX directory permissions |
| `TestCatalogCurrentRoundTrip` | skip | pass | catalog.json behaviour; on the database engine: the move refuses the fixtures' placeholder hashes; catalogdb_migrate_test.go moves corrected copies |
| `TestCatalogDBEngineScale` | skip | skip | set OBELISK_SCALE=1 to run the SQLite engine benchmark |
| `TestCatalogDBRoundTrip1M` | skip | skip | set OBELISK_SCALE=1 to run the million-file move |
| `TestCatalogDB_PermissionDeniedIsRefused` | skip | skip | permission bits do not deny the owner on Windows; see the hold tests |
| `TestCatalogDB_QuestionMarkPathIsRefused` | skip | skip | Windows file names cannot contain ? |
| `TestCatalogEngineScale1M` | skip | skip | set OBELISK_SCALE=1 to run the million-file store benchmark |
| `TestCatalogLegacyMigratesAndBacksUp` | skip | pass | catalog.json behaviour; on the database engine: the move refuses the fixtures' placeholder hashes; catalogdb_migrate_test.go moves corrected copies |
| `TestCatalogMigrateV1ToV2` | skip | pass | catalog.json behaviour; on the database engine: the move refuses the fixtures' placeholder hashes; catalogdb_migrate_test.go moves corrected copies |
| `TestCatalogNewerSchemaIsReadOnly` | skip | pass | catalog.json behaviour; on the database engine: the move refuses the fixtures' placeholder hashes; catalogdb_migrate_test.go moves corrected copies |
| `TestCatalogScale` | skip | skip | set OBELISK_SCALE=1 to run the large-catalog benchmark |
| `TestDriveCompareScale1M` | skip | skip | set OBELISK_SCALE=1 to run the million-file drive benchmark |
| `TestGUICatalogCorrectionFixtures` | skip | skip | explicit correction fixture output not selected |
| `TestGUICatalogGenerateFixtures` | skip | skip | explicit fixture setup output not selected |
| `TestGUIComparisonFixtures` | skip | skip | explicit comparison fixture output required |
| `TestGUIMultiSnapshotFixtures` | skip | skip | explicit multi fixture output required |
| `TestJobLoadCLI_StartupGate` | skip | pass | the job board is in the catalog database; jobs.json is read only when it is moved |
| `TestJobLoad_MigrationCaller` | skip | pass | the job board is in the catalog database; jobs.json is read only when it is moved |
| `TestJobLoad_ReadFailures` | skip | pass | the job board is in the catalog database; jobs.json is read only when it is moved |
| `TestJobLoad_RejectExisting` | skip | pass | the job board is in the catalog database; jobs.json is read only when it is moved |
| `TestJobLoad_RestoreCaller` | skip | pass | the job board is in the catalog database; jobs.json is read only when it is moved |
| `TestJobLoad_ValidAndReconcile` | skip | pass | the job board is in the catalog database; jobs.json is read only when it is moved |
| `TestKeystoreLockHelperProcess` | skip | skip | helper process for the keystore lock tests |
| `TestManual_FolderMountedDrive` | skip | skip | manual: set OBELISK_MANUAL_MOUNT to a folder a drive is mounted in |
| `TestMirrorKeep_OnExFAT` | skip | skip | SKIP (NOT TESTED): no exFAT volume here (set OBELISK_EXFAT_TEST_DIR); the no-link path is tested on NTFS by TestMirrorKeep_KeepsTheOlderVersion |
| `TestOpenStore_ExistingCatalogReopensIntact` | skip | pass | catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| `TestOpenStore_FailsWhenLockOutlastsTheLimit` | skip | pass | catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| `TestOpenStore_FreshDirectoryStillInitializes` | skip | pass | catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| `TestOpenStore_NewerSchemaStillOpensReadOnly` | skip | pass | catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| `TestOpenStore_NotExistShapesAllInitialize` | skip | pass | catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| `TestOpenStore_RetriesWhileFileIsBrieflyLocked` | skip | pass | catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| `TestOpenStore_UnreadableCatalogFailsClosed` | skip | pass | catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| `TestOpenStore_ZeroLengthCatalogIsDamagedNotNew` | skip | pass | catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| `TestPersistObserver_SeesBackupPrune` | skip | pass | catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| `TestPersistObserver_SeesRealMutations` | skip | pass | catalog.json behaviour; on the database engine: the database's own open, fault and retry tests are in catalogdb_open_test.go |
| `TestPlan_PlacedFilesKeepTheSourceMode` | skip | skip | SKIP (NOT TESTED): permission bits are a Unix property |
| `TestRestoreAppBackup_FailedPublishPreservesExistingFile` | skip | pass | catalog.json behaviour; on the database engine: the catalog database is swapped in by one rename; the TestAppBackupDB_ tests cover a refused swap |
| `TestSigninFile_SecondAccountCannotRead` | skip | skip | needs root on Linux to run as a second account; Windows is covered by the ACL checks |
| `TestStageFiles_AreUniqueAndExclusive` | skip | pass | catalog.json behaviour; on the database engine: the catalog database is published by catalogdb.go, not staged as catalog.json |
| `TestTreeExpansionBudget` | skip | skip | set OBELISK_PERF=1 to run the tree-expansion budget test |
| `TestVolumeHealth_SystemDisk` | skip | skip | smartctl not installed — feature hides behind the install hint (expected) |

Grouped:
- **Needs a real drive or device (3):** `TestMirrorKeep_OnExFAT` (exFAT volume), `TestManual_FolderMountedDrive` (a USB drive mounted in a folder), `TestVolumeHealth_SystemDisk` (smartctl). See DEFERRED.md.
- **Belongs to the other engine (22, SQLite run only):** `TestOpenStore_*`, `TestPersistObserver_*`, `TestJobLoad*`, `TestCatalogCurrentRoundTrip`, `TestCatalogMigrateV1ToV2`, `TestCatalogLegacyMigratesAndBacksUp`, `TestCatalogNewerSchemaIsReadOnly`, `TestRestoreAppBackup_FailedPublishPreservesExistingFile`, `TestStageFiles_AreUniqueAndExclusive`. Each runs and passes on the catalog.json engine.
- **Belongs to another platform (5):** POSIX directory permissions, Unix file mode bits and a second Unix account (CI's Linux job runs these), plus two catalog-database checks that cannot happen on Windows (permission bits that deny the owner; a `?` in a file name).
- **Scale and performance gates (6):** `OBELISK_SCALE=1` and `OBELISK_PERF=1`. CI runs `TestTreeExpansionBudget`, `TestCatalogDBRoundTrip1M` and `TestCatalogEngineScale1M` on Linux on every push; `TestCatalogScale`, `TestCatalogDBEngineScale` and `TestDriveCompareScale1M` are not run by CI either.
- **Fixture generators and a helper process (5):** GUI preview fixture writers and `TestKeystoreLockHelperProcess`, which is the child process the keystore lock tests start.

## Drive-letter note

Tests that start a dock session list mounted volumes (`enumerateMounts`, `dock_mounts_windows.go:13`), which reads each volume's label and size, including D: on this laptop. No test writes to any drive other than C:; the temp folders and every write were under `%USERPROFILE%\obelisk-test-tmp2`.

## The native app and Docker

- Native app: the `windows/amd64` build was started and checked (sign-in guard, health, a scan). Results in SURFACES.md, "Live check of the native binary".
- Docker: **not run.** Docker Desktop is not installed. The image build, sign-in with a token, a scan and the health check are listed in DEFERRED.md, section D.
