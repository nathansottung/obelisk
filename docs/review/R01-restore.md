# Restore and integrity review

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #55](https://github.com/nathansottung/obelisk/pull/55).
> - **State today (checked 2026-12-21, main at `21338fd`):** the findings below are mostly closed or tracked. The restore-by-hand proof still stands (it is repeated each push in CI).
> - **Overruled or superseded:** the “What goes on the medium” inventory and the run log were left out. Rulings D03 to D05, D40, D41 and D95 are in [DECISIONS.md](../DECISIONS.md).

**Marks (added 2026-12-21; the review below is unchanged).** Open = still true on main. Fixed = fixed on main. Changed = the code or text changed so the finding no longer reads as written. Not checked = not re-checked.

| Finding | Mark | Where |
|---|---|---|
| 1. A copy with missing recovery data can still be credited | Fixed | [#82](https://github.com/nathansottung/obelisk/pull/82) |
| 2. Restore starts with no space estimate | Open | Repair checks space first ([#102](https://github.com/nathansottung/obelisk/pull/102); `writer.go:1074`, `restore_guard.go:217`), but plain, encrypted and rejoin restores have no check |
| 3. Whole-set check for a spanned set is missing | Open | Issue [#38](https://github.com/nathansottung/obelisk/issues/38); KNOWN_ISSUES.md |
| 4. Generic runbook differs from the package notes | Open | docs/RESTORE_RUNBOOK.md lines 66, 69 and 78 (BLAKE3, `keystore.json`, an API route) |
| Follow-up: a parity-only volume can exceed the custom target | Open | `span.go:89` adds it with no fit check |
| Follow-up: heading counts data media as all media | Open | `pipeline.go:2144` |

## 2. Stock-tool restore in system temp

Go 1.27.0, PAR2 0.8.1, GnuPG 2.4.7 and GNU tar 1.35. The normal `TestHandRestore_*` run built the fixtures and stopped at the real destination writer for public, encrypted and spanned output. The cloud overlay root is refused by the write guard. Destination-write integration checks are not run here; proven by CI when green.

For the proof below, a scratch Go overlay invoked `BuildChunk` on a six-file fixture with nested and Unicode names, once unencrypted and once encrypted with a private manifest. The harness copied staged artifacts into disposable folders using the writer's staging-only filter. This exercises actual build output and generated notes. It does not test destination publication, burning or a physical span. The private passphrase went to an isolated GnuPG process on standard input. Tar extracted into an empty sibling directory with `-C` so package files stayed separate.

| Command or operation | Output |
| --- | --- |
| `go test -vet=off -mod=readonly -overlay … -run '^TestR01ScratchFixture$' -count=1 -v .` | PUBLIC and PRIVATE subtests passed. Only the encrypted manifest shipped in the private fixture. |
| `par2 verify PUBLIC.tar.par2` | All files are correct, repair is not required. |
| `sha256sum PUBLIC.tar` | `612bd3f1406365b92b8600c7da64ceb0f9c398930ce4938474a3e06295446e55`, matched the printed payload hash. |
| `tar -xf PUBLIC.tar -C ../restored` | Exit 0. |
| `diff -r --exclude=manifest-sha256.txt ../source ../restored` | Exit 0. The excluded file is the expected embedded package metadata. |
| `par2 verify PRIVATE.tar.gpg.par2` | All files are correct, repair is not required. |
| Flip one byte at offset 4096 of the disposable `PRIVATE.tar.gpg`. | One data block damaged. |
| `par2 verify PRIVATE.tar.gpg.par2` | Exit 1. 1828 of 1829 data blocks and 183 recovery blocks available. Repair is possible. |
| `par2 repair PRIVATE.tar.gpg.par2` | Repair complete. |
| `par2 verify PRIVATE.tar.gpg.par2` | All files are correct, repair is not required. |
| `gpg -d -o PRIVATE.tar PRIVATE.tar.gpg` with batch loopback input | Exit 0. AES256.CFB encrypted data. |
| `sha256sum PRIVATE.tar.gpg` | `beb990f5717ef776768001b374691114ca136e9f519632886c47a64952209b40`, matched the printed ciphertext hash after repair. |
| `tar -xf PRIVATE.tar -C ../restored` | Exit 0. |
| `diff -r --exclude=manifest-sha256.txt ../source ../restored` | Exit 0. |
| `gpg -d PRIVATE.manifest.json.gpg` with batch loopback input | Exit 0. The decrypted JSON parsed with 19 top-level fields. |
| `tar -xf PUBLIC.tar -C ../one 'sub/notes.txt'` and `cmp` with the source member | Exit 0 for both commands. |

## 3. Restore instructions and sizing

- The package-specific note chooses plaintext or encrypted payload commands and names the actual manifest. The span note calls out where to gather the parity set and gives Windows and Unix rejoin commands. The generic runbook illustrates only the encrypted single-medium sequence, omits the span example, and says media may record BLAKE3 even though package plans use SHA-256. See D03–D05, D40–D41 and D95.
- The hand steps extract into the current directory. A reader must gather files into a writable scratch area before running them. The in-app restore authorizes a destination and stages there before publishing without replacing files. Neither the note nor this in-app entry point checks the destination's available space against the expected output plus scratch requirements. The runbook offers a streaming option to avoid storing the decrypted tar. Its implicit tar stdin worked on this GNU tar; spell it out with `tar -xf -` for portability.
- Windows filename handling is documented in the generated note. The existing Windows hand test allows explicit rejection of names the platform tar cannot represent. This run demonstrated Linux filenames only. It did not demonstrate the Windows fallback or another OpenPGP implementation.

## 4. Ruling grades and verification paths

| ID | Implemented | Test | Docs | Gaps | Severity | file:line |
| --- | --- | --- | --- | --- | --- | --- |
| D02 — verification belongs to the copy read | partly | `TestVerify_CreditsOnlyTheCopyItRead`, `TestSidecars_RequiredAndChecked` | ROADMAP, KNOWN_ISSUES | Read-back hashes the payload, but some credited copies have incomplete recovery-artifact checks. | Medium | `writer.go:596`, `per_copy.go:27`, `burner.go:270` |
| D03 — preserve Unicode names | partly | Linux scratch restore passed. `TestHandRestore_FromRESTORE_txt` allows refusal of names outside the Windows ANSI code page. | Package note describes the limitation. | Stock Windows tar still cannot extract all names. | Medium | `tarpkg.go:74`, `hand_restore_test.go:103`, `pipeline.go:1974` |
| D04 — pinned GnuPG and cross-tool decrypt proof | partly | Encrypted scratch fixture decrypted on stock GnuPG 2.4.7. | RESTORE_RUNBOOK | Other OpenPGP implementations were not tested in this review. | Low | `gpgpin.go:29` |
| D05, D40 — stock restore, parity over payload, no payload compression | yes | Both scratch restores and one-block ciphertext repair passed. | RESTORE.txt and RESTORE_RUNBOOK | Physical-media and other-platform validation are outside this cloud run. | — | `tarpkg.go:31`, `gpgpin.go:61`, `pipeline.go:1564` |
| D41 — accurate media restore notes | partly | Public and private command sequences worked in temp. Existing span test reached the cloud write guard. | RESTORE.txt, RESTORE_RUNBOOK | Generic instructions omit span collection and leave workspace sizes unclear. BLAKE3 is listed as an alternative despite new packages specifying SHA-256. | Medium | `pipeline.go:1906,2009`, `docs/RESTORE_RUNBOOK.md:44,78` |
| D75, D76 — plaintext excluded as required | yes | Staged-output filter issued only an encrypted manifest for the private fixture. | KNOWN_ISSUES | End-to-end burn and physical-media output were not exercised here. | — | `pipeline.go:1586`, `burn_manifest.go:20`, `writer.go:493` |
| D95 — whole-set check before qualifying tape | no | Span write and hand-restore coverage exists, but reads each segment or restores a gathered set. | KNOWN_ISSUES links #38. | Reading back each new segment proves that segment at write time. There is no independent whole-set recheck that renews verification for an existing set. | Medium | `span.go:277–323`, `docs/KNOWN_ISSUES.md:100` |

Normal write credit follows a digest check against bytes read back from the destination's staged file. Manual Verify hashes the payload, applies identity and recorded copy values, and logs an advisory when it cannot credit a copy. Campaign checks use a full content hash for package payloads. Mirror levels A and C do not grant COMPLETE credit. Optical burning without a verification mount records the disc as written without granting verification, and configured read-back matches both payload hash and freshly issued ID. Span writing checks each written range before marking that segment verified.

### Findings

1. **Medium — A copy with missing recovery data can still receive verification credit.** Required sidecar hashes cover the manifest and note, but omit PAR2 volumes. The optical verification path checks payload and copy ID without checking the manifest or note, and ordinary Verify skips sidecar validation for flat copies. On a supported test filesystem, verify a built copy with a missing recovery volume and observe whether it still counts as a verified full package. Add `TestVerifyCopy_DistinguishesPayloadMatchFromRecoverablePackage`, covering a missing recovery volume, bad manifest and optical/flat copies.
2. **Medium — Restore starts without a space estimate for the chosen destination.** A reader can follow the note without knowing how much free space is needed for the copied payload, plaintext tar, repair workspace and output. In-app restore opens the target and creates scratch before any sizing check. Exercise a restore whose output fits but whose repair working set does not. Add `TestRestore_ReportsPeakWorkspaceBeforeExtraction` for plain, encrypted and repaired restores. See `writer.go:847–929`.
3. **Medium — Whole-set verification remains an open tape prerequisite.** Build and write a multi-medium set and check that there is no supported operation to reverify all original media as one set. Add `TestSpanVerify_RequiresEverySegmentAndOriginalPayloadHash` with an omitted and a corrupted segment. See `span.go:303–323` and issue #38.
4. **Low — Generic runbook drifts from package notes.** Compare a plaintext or spanned package note with the generic commands and verify the actual hash field. Add `TestRestoreRunbook_MatchesMediaFormats` for SHA-256, the plaintext path, span gathering, and an explicit scratch-directory example. See `docs/RESTORE_RUNBOOK.md:44–90`.

The findings describe data integrity and recovery coverage. No High finding was confirmed in this bounded review.

## Follow-up — encrypted spans and missing media

A scratch harness built two private encrypted packages with the actual `BuildChunk` and span planner. It materialized the planned ciphertext byte ranges and staged sidecars in separate folders, leaving guarded destination publication to CI. The stock PAR2, GnuPG and tar commands in the generated notes restored all six source files byte-for-byte. Both ciphertext SHA-256 hashes matched their restore notes.

| Layout | Planned volumes | Incomplete set | Complete set |
| --- | --- | --- | --- |
| Parity alongside the last segment | Two data volumes, with PAR2 on volume 2 | Omit the first segment and PAR2 exits 2 | Rejoin, verify, decrypt and extract passed |
| Dedicated parity volume | Two data volumes plus parity on volume 3 | Omit the first segment and PAR2 exits 2 | Rejoin, verify, decrypt and extract passed |

- **Medium — A parity-only volume can exceed the custom target.** A 262,144-byte target produced a planned dedicated parity segment of 512,380 bytes before its restore note and manifest. The planner appends it without checking that it fits. The Plan entry point accepts a positive custom target. Add a boundary test requiring the planner to report the minimum needed capacity before writing any volumes. See `pipeline.go:879–892` and `span.go:84–97`.
- **Low — The heading counts data volumes as all media.** The dedicated case says “SPANNED across 2 media,” then correctly points to tape 3-of-3. The rejoin commands correctly need two segments. Add a generated-note test requiring distinct data and total media counts. See `pipeline.go:2009–2032`.
