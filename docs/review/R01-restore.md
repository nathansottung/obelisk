Status: IN PROGRESS

# Restore and integrity review

Reviewed main at `dd271ca66b47b0b0284de2241aa24b193dcd2274`. Ruling IDs come from the decision ledger at `009deeb`.

## 1. What goes on the medium

| Path | Artifacts | Source |
| --- | --- | --- |
| Package build | Uncompressed tar with the source tree and its SHA-256 member manifest. Encryption wraps the tar in OpenPGP. PAR2 is generated over the resulting payload. Staging can retain the intermediate tar and plaintext manifest. | `tarpkg.go:31`, `pipeline.go:1450–1630`, `gpgpin.go:61` |
| Single-medium write | Package directory with `NAME.tar` or `NAME.tar.gpg`, PAR2 index and recovery volumes, `RESTORE.txt`, one public or encrypted manifest, `COPY-ID.txt`, and any public BagIt tags present in staging. An encrypted write excludes the intermediate plaintext tar and staging-only listings. | `writer.go:450–526`, `burn_manifest.go:20` |
| Optical burn | Burn program receives staging with intermediate and staging-only files held aside and a temporary copy ID. Read-back is conditional on the configured verification mount. | `burner.go:209–310`, `burn_manifest.go:41` |
| Spanned media | One numbered byte-range file per data medium. PAR2 goes on the last data medium or its own final medium. Each medium carries its manifest, restore note and set ID. | `span.go:245–323,405–450` |
| Volume seal | Optional seal files include `FINALIZATION.json`, `catalog_snapshot.json`, `INVENTORY.md`, checksum list and optional escrow. Private entries omit plaintext file listings. | `finalize.go:325–478` |
| Recovery Kit export | Separate export with inventory, recovery README, runbook, format census, structure reports and optional key cards/sheets. Kit output is separate from package media. | `recoverykit.go:31–203` |
| Escrow export or seal attachment | Selected source, binaries, tools and reader components, with `ESCROW_README.md`, `LICENSES.md`, `MANIFEST.json` and `SHA-256SUMS`. Available components depend on the plan and cache. | `escrow.go:298–442` |

## 2. Stock-tool restore in system temp

Go 1.27.0, PAR2 0.8.1, GnuPG 2.4.7 and GNU tar. The normal `TestHandRestore_*` run built the fixtures and stopped at the real destination writer for public, encrypted and spanned output. The cloud overlay root is refused by the write guard. Destination-write integration checks are not run here; proven by CI when green.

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

## 3. Restore instructions and sizing

- The package-specific note chooses plaintext or encrypted payload commands and names the actual manifest. The span note calls out where to gather the parity set and gives Windows and Unix rejoin commands. The generic runbook illustrates only the encrypted single-medium sequence, omits the span example, and says media may record BLAKE3 even though package plans use SHA-256. See D03–D05, D40–D41 and D95.
- The hand steps extract into the current directory. A reader must gather files into a writable scratch area before running them. The in-app restore authorizes a destination and stages there before publishing without replacing files. Neither the note nor this in-app entry point checks the destination's available space against the expected output plus scratch requirements. The runbook offers a streaming option to avoid storing the decrypted tar. Its implicit tar stdin worked on this GNU tar; spell it out with `tar -xf -` for portability.
- Windows filename handling is documented in the generated note. The existing Windows hand test allows explicit rejection of names the platform tar cannot represent. This run demonstrated Linux filenames only. It did not demonstrate the Windows fallback or another OpenPGP implementation.

Step 4: NOT DONE
