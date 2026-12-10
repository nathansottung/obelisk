Status: IN PROGRESS

# Keys and encryption review

Source: main at `dd271ca66b47b0b0284de2241aa24b193dcd2274`. Rules and decisions were read from `obk-p001-ledger` at `009deebed96f1a9f41658b48855a622a0320230e`.

Step 5: NOT DONE. The Step 2 package build and hand restore are in progress.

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

## 2. First-use API, offline copy and restore

An in-process API route test used a disposable catalog and an isolated source tree.
The test assigned each fixture folder a distinct logical device through the existing
test seam. It did not prove placement on two physical disks or bypass destination
guards. A full production HTTP session was outside this handler probe.

- With two configured, missing fixture stores, `POST /api/keys` returned HTTP 200,
  and both newly created stores held the same generated key. The response exposed
  the generated secret only to the authorized key creation flow by design.
- The metadata list contained no raw key material. `GET /api/keys/{ref}/qr.png`
  returned PNG bytes. The QR output is a deliberate key copy, so treat it as a secret.
- A generated sheet passed `POST /api/keysheet/verify` with its known reference.
  Removing a full line failed with the known reference. The same incomplete sheet
  passed without a reference and with an unknown reference.
- The Keys page offers sync, QR printing for existing keys and a sheet verifier.
  No page action calls the first-use generation endpoint. The build calls generation
  itself and consumes the returned key without an intervening paper-copy proof.
- The encrypted staging and stock-tool restore portion is pending at this checkpoint.
  Native destination-write tests require an admitted filesystem. They are not run
  here; proven by CI.

## 3. Where secret material is handled

| Surface | Expected contents | Evidence and limits |
| --- | --- | --- |
| Configured keystores and previous generations | Raw passphrases. Lock, owner-restricted publication and read-back are part of the save. | `pipeline.go:401–499`, `keystore_lock.go:188–274`. |
| Catalog and normal key-list response | Key reference, fingerprint, note and time. | `store.go:767–775`, `main.go:2555`. The key-list probe did not contain the synthetic passphrase. |
| Key generation response and QR download | Raw passphrase in the generation response and encoded in the QR. | `main.go:2558–2587`. Deliberately sensitive responses. The generic key-list response has a different contract. |
| Paper sheet, kit QR and printable HTML | An intentional copy of the secret; card metadata text without the passphrase is separate. | `recoverykit.go:164–205`, `paperkey.go:106–138`. A safe storage warning is shown. |
| App backup and pre-restore | Application token is removed from exported config. Default backup excludes keystores. Opt-in archives carry their bytes verbatim. A pre-restore safety copy of configured stores is sensitive. | `appbackup.go:150–196,972–1030`. Archive export to native destination was not proved here. |
| Finalized media and snapshots | Private package names are withheld from file lists. Secret key bytes are not added to manifest metadata. | `finalize.go:350–376`, `pipeline.go:1788–1835`. This does not establish that user notes omit sensitive input. |
| Local staging and temporary GPG home | Plain tar exists before encryption and private file listing is present in local stage. GPG home is isolated and cleaned by identity; cache is disabled. | `pipeline.go:1455–1541,1582–1597`, `gpgpin.go:34–85`. Raw-marker check of the completed stage is still running. Crash-time artifacts were not measured. |
| Process arguments, environment and helper output | GPG receives the passphrase through stdin. Helper environment is allowlisted, and app-specific prefixes are withheld. Error output is returned as a bounded tool-output excerpt. | `gpgpin.go:49–65`, `hardening.go:77–120,167`, `pipeline.go:1723–1732`. A runtime crash or hostile helper was not exercised. |
| Sheet-verify responses and logs | Verification returns line results and a SHA-256 fingerprint rather than raw input. | `main.go:2648–2674`. All exercised sheet response bodies lacked the marker. Catalog and stage scan results remain pending. |

## 4. Cipher, media metadata and public-key proposal

- `gpgpin.go:25,49–65` sets symmetric AES-256; S2K is iterated salted mode 3,
  AES-256 with SHA-512 and a count of 65,011,712. Compression is disabled. A
  temporary home, no options file, no symmetric-key caching and loopback stdin
  keep caller settings and command-line passphrases out of the invocation.
- `pipeline.go:1811–1817` sets a `cipher` field on both newly generated manifest
  formats. Encrypted manifests say GnuPG symmetric AES-256 with no compression,
  and plaintext manifests say the payload is a plain POSIX tar. That description
  records the build policy rather than an independent packet inspection. It
  does not add metadata to an existing package adopted from another writer.
- Distributed package encryption is symmetric in the inspected paths. The
  post-beta public-key and YubiKey material in `docs/ROADMAP.md:245–273` is a
  proposal. It is not an implemented public-key or post-quantum policy.
