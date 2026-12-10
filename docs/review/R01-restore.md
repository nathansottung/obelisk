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

Steps 2–4: NOT DONE
