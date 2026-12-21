# Keys and encryption review

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #60](https://github.com/nathansottung/obelisk/pull/60).
> - **State today (checked 2026-12-21, main at `21338fd`):** the keys work is now milestone M5 Encryption. Key writes and key placement were fixed in [#42](https://github.com/nathansottung/obelisk/pull/42); the rest waits for [#45](https://github.com/nathansottung/obelisk/pull/45) and [#43](https://github.com/nathansottung/obelisk/issues/43).
> - **Overruled or superseded:** encryption comes last (D120). “One offline copy proves a key” is replaced by the key test; several copies of the first key are still required.

**Marks (added 2026-12-21; the review below is unchanged).** Open = still true on main. Fixed = fixed on main. Changed = the code or text changed so the finding no longer reads as written. Not checked = not re-checked.

| Finding | Mark | Where |
|---|---|---|
| High: an incomplete paper copy can read as verified (no reference or an unknown reference) | Open | `main.go:2721`; the route still accepts a sheet with no key reference |
| High: the build makes and uses a key with no offline proof | Open | `pipeline.go:1600`; belongs to #45 and the key test |
| Medium: the manual fingerprint command can leave the key in shell history | Open | `paperkey.go:126` |
| Medium: a volume fallback cannot prove physical separation | Open | `keystore_rules.go:138-142` and `:162` fall back to the volume and only warn; see #43 |

## 1. Rule grades

| ID | Implemented | Test | Docs | Gaps | Severity | Source |
| --- | --- | --- | --- | --- | --- | --- |
| D77, D113 | yes for replica acknowledgement | `TestKeystoreValidation_FirstUseCompatibility` and key-lock tests | KNOWN_ISSUES, STATUS | Generation locks, writes and reads back every configured store before returning a key; sync does not enroll a missing store. | None established | `pipeline.go:401–499`, `keystore_lock.go:188–274` |
| D77, D78 and the prompt's offline proof rule | partly | Existing tests prove synchronized storage, not offline proof as a build prerequisite | KNOWN_ISSUES | A build generates a new key and immediately encrypts. The sheet checker does not establish durable readiness. The Keys UI shows a sync button but no first-use generation control. The added offline-proof requirement is not itself a decision ledger row. | High | `pipeline.go:1495–1510`, `main.go:2558,2648`, `ui/index.html:2967–2985` |
| D78, D79, D114 | partly | Key-placement and missing-keystore tests | KNOWN_ISSUES, STATUS | Action-needed override is logged. A detached device remains unknown. The in-use set check can warn and fall back to volume identity when physical-disk identity is unavailable. | Medium | `key_placement.go:91–133`, `keystore_rules.go:105–163` |
| D80, D81 | yes | Keystore validation and interruption tests | KNOWN_ISSUES | Current and previous generations are read for recovery, conflicting material is rejected, and sync writes the union. | None established | `keystore_lock.go:139–166,188–274`, `keystore_validation.go:131–162`, `pipeline.go:603` |
| D75, D76, D107 | yes in inspected emit paths | `TestRebuild_StaysPrivateWithOnlyASupersededCopy`, `TestAdopt_PrivateMediumStaysPrivateWhenSealed` | KNOWN_ISSUES | Media writers filter local intermediate tar and file listings. Build keeps a previous private flag; adoption reads an existing manifest and preserves observed privacy. | None established | `pipeline.go:1582–1597`, `burn_manifest.go:20–33`, `adopt.go:336`, `finalize.go:355–365` |
| D18, D33, D66 and adoption non-mutation | yes by inspected paths | `TestPerCopy_RestoreUsesEachCopysOwnKey`, private restore tests | ROADMAP, CONTRIBUTING | An encrypted package can be inspected and adopted in its existing form. Adoption does not add encryption to existing plaintext files. | None established | `adopt.go:75–105,167–336`, `writer.go:596–662` |
| D98 | partly | GPG pinning and redaction tests | STATUS | Normal no-secret surfaces and intentionally secret-bearing artifacts are traced in step 3. | Medium | `gpgpin.go:49–103`, `recoverykit.go:164–204` |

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
- A subsequent private build issued a distinct key without an offline-proof state.
  Stock GnuPG decrypted the staged payload and stock tar extracted every source
  file byte-for-byte (Linux, 82.2 seconds including key creation and parity).
  This was a hand restore from staging, so native destination-write tests are
  not run here; proven by CI.

## 3. Where secret material is handled

| Surface | Expected contents | Evidence and limits |
| --- | --- | --- |
| Configured keystores and previous generations | Raw passphrases. Lock, owner-restricted publication and read-back are part of the save. | `pipeline.go:401–499`, `keystore_lock.go:188–274`. |
| Catalog and normal key-list response | Key reference, fingerprint, note and time. | `store.go:767–775`, `main.go:2555`. The key-list probe did not contain the synthetic passphrase. |
| Key generation response and QR download | Raw passphrase in the generation response and encoded in the QR. | `main.go:2558–2587`. Deliberately sensitive responses. The generic key-list response has a different contract. |
| Paper sheet, kit QR and printable HTML | An intentional copy of the secret; card metadata text without the passphrase is separate. | `recoverykit.go:164–205`, `paperkey.go:106–138`. A safe storage warning is shown. |
| App backup and pre-restore | Application token is removed from exported config. Default backup excludes keystores. Opt-in archives carry their bytes verbatim. A pre-restore safety copy of configured stores is sensitive. | `appbackup.go:150–196,972–1030`. Archive export to native destination was not proved here. |
| Finalized media and snapshots | Private package names are withheld from file lists. Secret key bytes are not added to manifest metadata. | `finalize.go:350–376`, `pipeline.go:1788–1835`. This does not establish that user notes omit sensitive input. |
| Local staging and temporary GPG home | Plain tar exists before encryption and private file listing is present in local stage. GPG home is isolated and cleaned by identity; cache is disabled. | `pipeline.go:1455–1541,1582–1597`, `gpgpin.go:34–85`. The completed stage scan found neither raw marker. Crash-time artifacts were not measured. |
| Process arguments, environment and helper output | GPG receives the passphrase through stdin. Helper environment is allowlisted, and app-specific prefixes are withheld. Error output is returned as a bounded tool-output excerpt. | `gpgpin.go:49–65`, `hardening.go:77–120,167`, `pipeline.go:1723–1732`. A runtime crash or hostile helper was not exercised. |
| Sheet-verify responses and logs | Verification returns line results and a SHA-256 fingerprint rather than raw input. | `main.go:2648–2674`. All exercised sheet response bodies lacked the marker. The data-directory and stage scans found neither raw marker. |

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

## 5. Paper copy and shell history

The generated sheet provides per-line CRC and a whole-key SHA-256 fingerprint.
The parser validates the submitted lines and does not require their original
count or sequence. The handler requires the full fingerprint only if a supplied
reference matches a catalog key. The UI renders the resulting pass as a complete
success even in a line-only check. The fixture probe reproduced all three
reference cases without printing any key material.

`paperkey.go:129–132` documents a shell hash check by substituting the secret into
a command line. In an interactive shell that records input, substituting the
secret can retain it in history. That concern applies to the documented manual
path and is separate from Obelisk's GPG subprocess, which receives the secret on
stdin. The report includes no command containing a passphrase.

## Findings, highest severity first

**High — an incomplete paper copy can read as verified.** With a synthetic
generated sheet and one whole line omitted, the in-process key-sheet API returned
success with no reference and with an unknown reference. The known reference
correctly failed on fingerprint mismatch. The positive UI text does not make
this distinction. An incomplete copy cannot restore the package if the
keystores are lost. Add `TestKeySheetProof_RejectsMissingLineOrUnknownReference`
that checks the real handler and the distinction between line checks and proof
against a known fingerprint.

**High — the prompt's offline proof is absent from the build lifecycle.**
The synthetic first-use run created both logical replicas, then the build
generated and used a different key. The build carries no durable evidence of a
typable offline copy for that key, and the Keys page cannot initiate first-use
generation. Add `TestEncryptedBuild_WaitsForReadBackOfflineProof` once the exact
required workflow is recorded in the decision ledger. Review the result
alongside the separate key readiness PR.

**Medium — the manual fingerprint line can leave a secret in shell history.**
Replace the instruction with a compatible manual flow using non-echoed input or
an explicitly protected file. Add `TestPaperKeyGuide_KeepsSecretOutOfInvocation`
to keep the printed instruction free of a command with a secret placeholder in
its argument text.

**Medium — a volume fallback cannot prove physical separation.** Configured
stores with an unreported disk can be compared by separate volumes at in-use
validation and surface a warning. Brand-new unknown-device placements are
stricter. Add `TestKeystorePlacement_UnknownPhysicalDiskNeedsDecision` for an
in-use set to fix the expected behavior at the physical-disk boundary after the
owner decides how to handle legacy deployments.
