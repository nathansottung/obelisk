Status: IN PROGRESS

# Keys and encryption review

Source: main at `dd271ca66b47b0b0284de2241aa24b193dcd2274`. Rules and decisions were read from `obk-p001-ledger` at `009deebed96f1a9f41658b48855a622a0320230e`.

Steps 2 through 5: NOT DONE.

## 1. Rule grades

| ID | Implemented | Test | Docs | Gaps | Severity | Source |
| --- | --- | --- | --- | --- | --- | --- |
| D77, D113 | yes for replica acknowledgement | `TestKeystoreValidation_FirstUseCompatibility` and key-lock tests | KNOWN_ISSUES, STATUS | Generation locks, writes and reads back every configured store before returning a key; sync does not enroll a missing store. | None established | `pipeline.go:401–499`, `keystore_lock.go:188–274` |
| D77, D78 and the prompt's offline proof rule | partly | Existing tests prove synchronized storage, not offline proof as a build prerequisite | KNOWN_ISSUES | A build generates a new key and immediately encrypts. The sheet checker does not establish durable readiness. The Keys UI shows a sync button but no first-use generation control. The added offline-proof requirement is not itself a decision ledger row. | High | `pipeline.go:1495–1510`, `main.go:2558,2648`, `ui/index.html:2967–2985` |
| D78, D79, D114 | partly | Key-placement and missing-keystore tests | KNOWN_ISSUES, STATUS | Action-needed override is logged. A detached device remains unknown. The in-use set check can warn and fall back to volume identity when physical-disk identity is unavailable. | Medium | `key_placement.go:91–133`, `keystore_rules.go:105–163` |
| D80, D81 | yes | Keystore validation and interruption tests | KNOWN_ISSUES | Current and previous generations are read for recovery, conflicting material is rejected, and sync writes the union. | None established | `keystore_lock.go:139–166,188–274`, `keystore_validation.go:131–162`, `pipeline.go:603` |
| D75, D76, D107 | yes in inspected emit paths | `TestRebuild_StaysPrivateWithOnlyASupersededCopy`, `TestAdopt_PrivateMediumStaysPrivateWhenSealed` | KNOWN_ISSUES | Media writers filter local intermediate tar and file listings. Build keeps a previous private flag; adoption reads an existing manifest and preserves observed privacy. | None established | `pipeline.go:1582–1597`, `burn_manifest.go:20–33`, `adopt.go:336`, `finalize.go:355–365` |
| D18, D33, D66 and adoption non-mutation | yes by inspected paths | `TestPerCopy_RestoreUsesEachCopysOwnKey`, private restore tests | ROADMAP, CONTRIBUTING | An encrypted package can be inspected and adopted in its existing form. Adoption does not add encryption to existing plaintext files. | None established | `adopt.go:75–105,167–336`, `writer.go:596–662` |
| D98 | partly | GPG pinning and redaction tests | STATUS | Normal no-secret surfaces and intentionally secret-bearing artifacts are traced in step 3. | Pending | `gpgpin.go:49–103`, `recoverykit.go:164–204` |
