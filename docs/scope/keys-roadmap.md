# Scope: keys-roadmap

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #51](https://github.com/nathansottung/obelisk/pull/51).
> - **State today (checked 2026-12-21, main at `21338fd`):** a plan for after the beta; nothing in it is built. Encryption comes last (M5).
> - **Overruled:** the password-manager copy is no longer a later extra. It is part of backing up the first key (M5, with [#45](https://github.com/nathansottung/obelisk/pull/45)). Only a link to the Bitwarden command line waits. The key test, not a pasted-back note, is the proof that a key is ready.

## 1. What it does

After beta, people can protect a new package with everyday and spare hardware keys plus an offline recovery key, or keep using passphrases. Obelisk shows what each package needs to restore, verifies a saved offsite recovery copy, and can make a newly encrypted copy without disturbing older media. A proposed future encryption policy would say which formats may be used for new packages and how older readable copies remain recoverable.

## 2. Rulings

D33 retains passphrase keystores, and D34 schedules hardware keys and password-manager features after beta. D77–D81 and D113 govern durable distinct-keystore custody for passphrase mode. D79, D98 and D114 apply placement, secret handling and stable device identity. D02, D40, D41, D75, D76, D88, D91 and D110 govern hand restore, privacy, read-back proof and per-copy cryptographic facts. Cipher-on-every-package and a post-quantum rule remain proposals. Hardware enrollment must meet a custody rule the owner approves. A password-manager copy or paper copy does not silently replace a required local keystore.

## 3. User flow

1. In **Keys**, select **Add hardware keys**. Enroll **Daily key**, **Spare key**, and **Offline recovery key**. Show each recipient fingerprint and **Prove this key**. Explain how to recover after a failed PIN without retrying automatically. Before enabling the profile, show **Test a hand restore from every enrolled key**.
2. Select **Export for password manager**. Show an explicit secret-reveal confirmation and **Copy for secure note** in a signed-in session with no persistent browser cache. Select **Check saved copy**, paste back the note, and show **Fingerprint matches** or **Saved copy did not match**. For a hardware profile export only material that can actually restore, never a non-exportable hardware private key.
3. Open a package copy and view **Encryption**, **Recovery keys** and **Format policy**. For unknown older media show **Encryption details not recorded**. Select **Make a new encrypted copy**, choose a profile and independent destination, and review the no-overwrite plan. Show success only after read-back and a documented restore proof.

## 4. Catalog

Add a versioned encryption descriptor per build and copy. Record mode, actual cipher or `none`, format/tool version, public recipient fingerprints, and policy generation. Use `unknown` for historical copies without evidence. Keep old copy descriptors immutable and add provenance links to re-encrypted copies. Manifest and catalog share the descriptor, keeping public recipient information subject to privacy review. Never store passphrases, PINs, or exported secure notes in the catalog.

Add enrollment metadata and proof state for each recipient, plus non-secret offsite export confirmation time and benchmark/documentation identifiers when relevant. Plan additive migration, SQLite/JSON parity, and portable manifests. Read older descriptors without guessing from current configuration. The decrypt pipeline must retain support for legacy media.

## 5. Code entry points

- `pipeline.go:401` creates keys and `keystore_lock.go:188` publishes keystore updates. `keystore_rules.go:105` validates participants and `key_placement.go:91` guards writes near keystores.
- `gpgpin.go:57` sets symmetric encryption command arguments. Public-key profiles and measured output metadata should use a bounded, validated interface.
- `pipeline.go:1240` builds a package. `writer.go:300` writes it and `writer.go:847` restores it. `per_copy.go:50` locates the per-copy values, so keep format dispatch with the actual copy.
- `main.go:2555` routes key operations and `main.go:2648` verifies key sheets. `ui/index.html:2968` loads the Keys page and `ui/index.html:3005` checks a sheet.
- `catalogdb_copy_values.go:211` backs up before copy-value migration. `recoverykit.go:487` generates hand-restore instructions.

## 6. Acceptance tests

Start with failing, deterministic contract tests and a real hardware acceptance drill.

| Test | Expected result |
| --- | --- |
| TestKeyProfileRequiresDistinctProvenRecipients | Missing or duplicate slots prevent hardware-mode publication. Existing passphrase setup still works. |
| TestHardwareRestoreEachRecipient | Each enrolled key independently restores a complete copy with stock tools on a separate restore machine. |
| TestKeyExportProofNoPersistence | Sentinel material never reaches logs, process arguments, catalog, job records, backups, or browser storage, and bad fingerprint proof fails. |
| TestCopyEncryptionDescriptorMatchesBytes | Cipher fields match actual output under each mode and older unspecified formats remain unknown. |
| TestReencryptRetainsOlderCopies | Source packages and old recipients still restore after failure or success. Failed read-back grants no new copy credit. |
| TestNewFormatPolicyDoesNotBlockExistingRestores | Policy blocks only new encryption choices and leaves legacy restore and verify usable. |

## 7. Risks

Lost cards, lockout and forgotten passphrases can make data unrecoverable. Prove daily, spare and recovery recipients before writes and rehearse recovery without Obelisk. Exported secrets can leak to logs or clipboard. Keep display explicit and transient, use fingerprint proof, avoid CLI arguments, and explain limits of clipboard clearing. Re-encrypt from a verified copy using a safe destination and no replacement, with space checks, a private scratch location or bounded stream, and independent read-back. Avoid implying a format is post-quantum secure before measured interoperability and documented policy exist.

## 8. Questions for the owner

- Separate key pairs on two hardware keys or one pair on both? Recommend separate recipients and independent offline recovery, with each proven before use.
- Does a vault copy count as one of the two keystores? Recommend third offsite copy only, and optional manual secure-note workflow before any Bitwarden integration.
- Should a revoked key trigger automatic rewrite of past media? Recommend a user-planned new copy with an unchanged old copy and a visible retirement decision.
- Should the future policy require particular algorithms now or begin by recording evidence and qualification criteria? Recommend record cipher and recipient details first, then adopt a policy only once approved interoperable options restore with stock tools.
- Should the format close unattended verification when touch is required? Recommend payload read-back remain unattended while clearly labeling separate decrypt proof as interactive.

## 9. Size and order of work

**L.** Four steps scoped after beta. First record per-copy encryption descriptors and migration. Second prove hardware enrollment and restores with each recipient. Third deliver secure-note export and proof. Fourth add verified re-encrypt and policy controls after the owner rules on approved formats. Validate both catalog engines and preserve stock-tool hand restore and legacy compatibility.
