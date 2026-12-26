# Questions for Nathan (step 10)

Every decision this audit found that is Nathan's to make. Each has options and a recommendation. Sources: the scope specs in PRs #47–#54 and #57 (cited `pr/N:file:line`), the vision and rulings file (`vision §N`), the decision ledger in PR #46 (`D##`), and the audit's own findings (HAZARDS.md, DIAGNOSTICS.md, PRS.md).

Where an earlier ruling already answers a question a PR re-asks, the item says so and recommends closing it. Those are not new decisions.

## A. Decisions that block the most work

### A1. When is a key "ready"? (PR #45)
PR #45 makes a key ready after **one** offline copy is proven by typing it back (`pr/45:keys_ready.go:180-183`); its handbook says "Make at least one" (`pr/45:docs/handbook/02-set-up-safely.md:62`). The Nov 25 ruling asks for a full first-key backup with several copies (vision §4).
- Options: (a) one proven copy, others suggested; (b) two proven copies on different media before the first encrypted write; (c) one proven copy plus a printed card, both recorded.
- **Recommendation: (b)** for the first key, (a) for later keys. It matches the ruling and costs one extra typed-back check once.

- **Also (raised in step 9):** PR #45's proof route accepts whatever text the request sends (`pr/45:main.go:2618-2625`), so pasting back the key just revealed on screen counts as proof of an offline copy. Options: (a) accept it, the proof is the user's word; (b) require the reveal screen to be closed and the key typed, not pasted; (c) a proof per copy kind (printed card: type it; password manager: an import check). **Recommendation: (b)**, and record which kind each proof was.
- **Also (raised in step 9):** PR #45 adds key fields (`ProvenAt`, `Proofs`, `Purpose`, `PackageID`) without raising the schema version (stays 9, `pr/45:store.go:977`). An older binary that rewrites the catalog would drop the proofs, and going back to v0.9.1 is part of the beta ruling. Options: (a) bump to 10 with a frozen fixture; (b) keep 9 and document. **Recommendation: (a).**

### A2. One shared key for every package, or a new key per package? (PR #45)
On main each encrypted build makes its own key (`pipeline.go:1500-1508`). PR #45 switches to one current key for all packages (`pr/45:keys_ready.go:11-16`). There is no ruling either way.
- Options: (a) one current key, rotated by choice; (b) a key per package (today); (c) a key per archive.
- **Recommendation: (a)**, with rotation recorded per package. A key per package makes the typed-back proof impractical: nobody types back a hundred keys. The trade-off, one leaked key exposes everything made with it, should be stated in the handbook. A second trade-off, raised by COMPLIANCE.md: with one shared key, deleting a key can never erase a single package (crypto-erasure), so a GDPR erasure request could not be met that way. Keep #45's separate key per package as a supported path so an opt-in "erasable archive" stays possible (L1–L3).

### A3. Agents and merging
Main's `CLAUDE.md` and PR #46's `AGENTS.md:36` say "When CI is green, merge with a merge commit"; the vision says agents never merge (§10). Branch protection requires 0 approvals.
- Options: (a) remove the merge step from agent instructions and require one approving review in branch protection; (b) keep the text and rely on the later "never merge" line; (c) let agents merge docs-only PRs.
- **Recommendation: (a).** It turns a written rule into one GitHub enforces.

### A4. PR #64's "confirmed" items
PR #64 says "Nathan confirmed on 2026-12-10" a full catalog on each synced drive and reconcile on reconnect (`pr/64:docs/scope/product-plan.md:33-41`), marks the post-quantum design "Confirmed", lists a year-in-review report (a Cue item, out of scope, `:13`, `:107`), and proposes a "Free up array space" flow that removes source files (`:58`), against "the tool never modifies source data" (vision §4).
- Options: (a) confirm the two items and close #64 for a clean re-file; (b) reject them; (c) keep #64 open and edit it.
- **Recommendation:** answer the two items yes or no now; close #64 and re-file it as a proposal without the Cue item. Decide separately whether "offline only" (removing a source file after verified copies exist) can ever be allowed — see A5.

### A5. May Obelisk ever remove a source file?
PR #64's offload flow would. The doctrine says never (vision §4: "The tool never modifies source data").
- Options: (a) never — the user deletes sources themselves, Obelisk only reports "backed up as of … with N copies"; (b) allow it behind a separate typed word after two verified copies on distinct devices.
- **Recommendation: (a)** for v1.0. It keeps the first promise absolute and the code simpler to audit.

### A6. What does the beta promise about scale?
D06 (`pr/46:docs/DECISIONS.md:12`) says prove 3 million files and 115 TB. The vision (§4, Nov 23 "yes to all") says the beta publishes a measured size limit and 3M waits for v1.0. PR #47 treats 3M as a beta gate (`pr/47:docs/scope/beta-finish.md:14`) and re-asks how much to claim (`:63`). CI proves 1M today (STEP2_RESULTS.md).
- **Recommendation:** the Nov 23 ruling stands: edit D06 to match, close Q47-2. Measure on your own NAS (read-only) to set the beta number.

### A7. "No secret ever in a response or URL" vs showing a new key
`POST /api/keys` returns the new passphrase, and `GET /api/keys/{ref}/qr.png` serves it as a QR image without `no-store` (`main.go:2558-2588`). The key card needs the passphrase shown once. PR #45 removes both routes.
- Options: (a) the rule allows exactly one display at creation, in a POST response marked `no-store`, never on a GET; (b) the passphrase is only ever shown inside a printed card generated in the page.
- **Recommendation: (a)**, written into the rule so later work has a clear test.

## B. Release, signing and announcement

### B1. Release signing (PR #57 Q57-6, PR #61)
Already ruled: signed by the workflow, no personal key (vision §4). The workflow does not sign today (HAZARDS.md High 5).
- **Recommendation:** close Q57-6 as answered. Choose the mechanism: GitHub artifact attestations (Sigstore, keyless) are the closest fit to "no key held by a person"; Windows Authenticode needs a certificate and is a separate decision.

### B2. Announcement timing (Q57-4) and the r/DataHoarder post
Already ruled: announcements wait for a real restore drill (vision §4). PR #57 drafts a beta post (`pr/57:docs/scope/product-launch.md:29,70`).
- **Recommendation:** close Q57-4 as answered; keep the draft but mark it "after the Blu-ray pilot and the tape drill".

### B3. Funding, domain, support (Q57-1, Q57-2, Q57-3, Q57-5)
- Funding: (a) donations only; (b) paid edition with business features (FreeFileSync model, vision §7); (c) decide after v1.0. **Recommendation: (c).**
- Domain: the vision names obeliskarchive.net. **Recommendation:** confirm you own it; no other decision needed.
- Support surface: (a) GitHub issues only; (b) issues plus a discussion board. **Recommendation: (a)** until v1.0, with the support bundle (C3) so reports are useful.

### B4. The old pre-releases
v0.9.0 and v0.9.1 are still downloadable, unsigned, and predate the November safety work (BEST_IN_CLASS.md).
- Options: (a) leave them; (b) mark them "superseded, do not use" in their notes; (c) delete them.
- **Recommendation: (b).** Deleting removes history; a note costs nothing.

## C. Truth and diagnostics

### C1. What counts as "verified" right after a write?
The write-time read-back reads the OS cache (HAZARDS.md High 1).
- Options: (a) reopen with caching off (Windows `FILE_FLAG_NO_BUFFERING`, Linux `O_DIRECT` or drop the cache) and keep "verified at write"; (b) record the write as "written, read back from cache" and credit "verified" only after a later read from the medium; (c) both.
- **Recommendation: (c)**: (b) now, because it only changes what is credited; (a) as the follow-up.

### C2. Throughput history and per-file errors for jobs
DIAGNOSTICS.md: only the current rate is kept; errors are one string per job.
- **Recommendation:** keep a sample every few seconds for byte-moving jobs, and a per-file error list. It adds data, so it needs a schema change with a new frozen fixture.

### C3. A support bundle
Missing (DIAGNOSTICS.md).
- Options: (a) build it before the beta; (b) after.
- **Recommendation: (a).** Beta testers will need it on the first bug.

### C4. Weaker identity for bridged drives
Bridge caveats are text only (DIAGNOSTICS.md); issue #43 is open; D114 requires stable identity for put-away keystore drives before the beta.
- **Recommendation:** treat an identity reported through a USB bridge as "weak" in every credit and placement decision, and keep #43 as a beta gate.

## D. Restore and media

### D1. Windows hand restore and non-Latin names
RESTORE.txt says Windows' tar can refuse names outside the code page and points to 7-Zip (RESTORE_DRILL.md).
- Options: (a) accept 7-Zip as part of the Windows restore path and name a minimum version (26.06 tested); (b) refuse non-ASCII names in packages; (c) keep a name map in the package and rename after extraction.
- **Recommendation: (a).** It keeps every name, and 7-Zip is widely available; say so in the doctrine wording.

### D2. Names that clash on Windows inside one package
A case-only pair (`IMG_1.CR3` and `img_1.cr3`) can be packaged; Windows tar may overwrite one with the other (HAZARDS.md High 4).
- Options: (a) refuse such a package with a clear message; (b) package them and warn in RESTORE.txt; (c) put each member of a clashing pair in its own package.
- **Recommendation: (a)** with an offer of (c).

### D3. Where the spanned par2 set lives
The drill's par2 set was on one medium alone (RESTORE_DRILL.md).
- **Recommendation:** put a copy of the par2 set on the last data medium as well when it fits, and say in RESTORE.txt which media carry it.

### D4. Restore when space is unknown (Q47-4)
- Options: (a) allow a reviewed trial; (b) require known bounds. **Recommendation: (b)** for the beta; the vision puts restore sizing basics in the beta.

### D5. exFAT in the beta (Q47-1)
Already ruled: exFAT is supported alongside NTFS in the beta (vision §4). The open part is what proves it. **Recommendation:** the step 3 drill on a real exFAT USB drive (DEFERRED.md B), plus `TestMirrorKeep_OnExFAT` in CI (already there).

### D6. Shakedown pilot (Q49-1 to Q49-4)
- Q49-1, fixtures: already ruled — one real event folder (vision §4). **Recommendation:** edit #49 to say so.
- Q49-2, drives and hosts: **Recommendation:** spare drives only, never an only copy (D70), the laptop and the workstation; TrueNAS read-only.
- Q49-3, the tape check that permits release: **Recommendation:** one full tape written, unloaded, re-read and restored by hand, with MB/s recorded.
- Q49-4, what to publish: **Recommendation:** the RESTORE.txt, the hashes before and after, and the MB/s, with paths removed.

### D7. Restore and keystore (Q53-1 to Q53-5)
- Q53-1, a narrow change to D78 so offline placement evidence can stand in for a present keystore: **Recommendation:** yes, only after #43 (stable disk ID) lands, and only for reads, never to create keys.
- Q53-2, which restore selection ships first: **Recommendation:** whole package, then single files.
- Q53-3, resume after restart: **Recommendation:** yes, with each restored file re-hashed on resume.
- Q53-4 and Q53-5: **Recommendation:** defer until #43 is designed.

## E. Platforms and integrations (PR #48)

- Q48-1 and Q48-4, cloud and TL2000: already parked (D36). **Recommendation:** keep parked until after v1.0.
- Q48-2, Mac support floor: **Recommendation:** Apple Silicon, the two newest macOS versions, qualified only after D12.
- Q48-3, TrueNAS source: (a) read-only SMB/NFS mount; (b) privileged ZFS access for diffs and scrubs. **Recommendation: (a)** first; (b) as a separate, opt-in feature (D14).
- Q48-5, ntfy: **Recommendation:** after v1.0.
- Q48-6, release order: already answered: "Each ships alone, proven, one at a time" (vision §3). Close.

## F. Drive intelligence and the space map (PRs #50, #52)

- Q50-1, Q50-3, the NAS map's encoding: **Recommendation:** uncompressed, encrypted JSON (no codec to keep in 2050; compression is ruled out on media, vision §4).
- Q50-2, refresh on every scan or selected targets: **Recommendation:** every sync to an eligible drive; this ties to A4's first item.
- Q50-4, credit a unique orphan at once or after review: **Recommendation:** after review.
- Q50-5, same-name clash: **Recommendation:** leave alone and report; never rename the user's files.
- Q52-1, what "WizTree-fast" promises: **Recommendation:** a measured number on your NAS catalog (for example, the map opens in under two seconds at 1M files), not the word.
- Q52-2, Lightroom vs XMP favourites: **Recommendation:** the catalog wins and the difference is shown.
- Q52-3, "seen before" across renames: **Recommendation:** match by hash.
- Q52-4, raw paths in exports: **Recommendation:** off by default.

## G. Keys roadmap (PR #51) and post-quantum

- **Post-quantum rule (proposed, vision §4; Q51-5):** keep payloads symmetric AES-256; any public-key feature must be post-quantum or not ship; record the cipher on every package; offer a re-encrypt path. **Recommendation:** rule it as written. The drill confirmed today's packages are AES-256 symmetric (RESTORE_DRILL.md), which is already the post-quantum-safe part.
- Q51-1, hardware custody rule: **Recommendation:** two hardware keys, kept in different places, each enrolled and proven.
- Q51-2, separate key pairs per hardware key or one pair on both: **Recommendation:** separate pairs, both recipients on every package.
- Q51-3, does a vault copy count as one of the two keystores: **Recommendation:** no.
- Q51-4, automatic rewrite of past media after revocation: **Recommendation:** no; report which media used the revoked key.
- Q51-6, unattended verification when a touch is required: **Recommendation:** verification needs no key (par2 and hashes cover ciphertext); only decryption needs the touch.
- Password-manager export: PR #51 puts it after the beta; the Nov 25 ruling asks for Bitwarden import on the first key. **Recommendation:** honor Nov 25 — a plain-text export the user imports by hand is enough for the beta.

## H. Resilience (PR #54)

- Q54-2, Q54-3, ransomware tripwire: (a) advisory; (b) optional job pause. **Recommendation: (b)**, as the vision's wish says ("pause on suspicious activity"), with advisory as the default.
- Q54-1, Q54-4, Q54-5, Q54-6, succession: parked by D36. **Recommendation:** park; revisit after v1.0.

## I. Small rulings the audit found

- **Wording rules — ruled by Nathan on 2026-12-11, during this audit:** no blanket rules. Wording rules apply only where the words can mislead a user (UI, CLI and job messages), never as a repo-wide ban; docs may quote a phrase to explain the rule. What is left to decide is how to enforce it:
  - Options: (a) re-scope `scripts/prose-lint` to the UI plus the Go strings that reach users (CLI output, job labels and messages, error text), drop README and the handbook from it, and make it blocking; (b) keep it advisory with that new scope; (c) replace it with targeted Go tests per screen and message, as `cardcheck_ui_test.go` already does for Card Check.
  - **Recommendation: (c), with (b) as a backstop.** Targeted tests check the words in the place they can mislead, which is the ruling's test; a scoped advisory lint catches new strings. Rewrite `TestREADME_DeleteGateClaimIsAccurate` to check that the README lists the actions outside the gate rather than banning words in a doc (HAZARDS.md hazard 15).
  - "Safe to format": guard it in UI, CLI and job text (Card Check already is), not in docs.
- **The one-disk keystore rule** has no override (`keystore_rules.go:151`). **Recommendation:** keep the rule; say in first-run setup, before encryption is chosen, that a second device is needed.
- **Docker image pinning:** `:latest` in compose. Already ruled ("pinned by version", vision §3). Close; it is a fix, not a question.
- **Base image:** Alpine 3.20 is out of support and ships gnupg 2.4.9 and par2 0.8.1 (DEPENDENCIES.md). **Recommendation:** move to a supported Alpine pinned by digest; record the tool versions in the image's label.

## K. The catalog (from DATABASE.md, added at Nathan's request on 2026-12-11)

Full options and evidence are in DATABASE.md section 8. Short form:

- **K1. Encrypt the catalog at rest?** It is plain SQLite or JSON, not owner-only on Linux or macOS (`store.go:1498`, `:1899`). Options: (a) owner-only files now; (b) encrypt copies that leave the data folder; (c) encrypt `catalog.db` itself. **Recommendation: (a) now, (b) before PR #64 ships.**
- **K2. Private packages' file names in the catalog.** Private media hide names on the medium (`pipeline.go:1580-1595`); the catalog, its backups and exports keep them all (`catalogdb_rows.go:337-344`). This is in tension with "once private, always private" (vision §4). Options: (a) keep as is; (b) keep, and say so on the Private media setting; (c) encrypt the path columns for private packages. **Recommendation: (b) with K1 (a).**
- **K3. Retention defaults.** Versions, jobs, audit and verify events are never pruned. **Recommendation:** versions and audit kept forever; job rows capped.
- **K4. Kept copies** (`pre-restore-*` folders holding keystores, `catalog.json.pre-sqlite-*`, `pre-schema-*`, automatic app backups) are never pruned. **Recommendation:** list them as leftovers for the user to remove with the typed confirmation; prune automatic app backups by count.
- **K5. Catalog snapshots on synced drives (PR #64).** **Recommendation:** encrypt with a separate catalog key held in the keystores.
- **K6. Plain sidecars on media.** `catalog_snapshot.json` carries the whole drive record, including notes, location and the drive-key note (`mirror.go:656`, `finalize.go:393`). **Recommendation:** write identity fields only, and leave archive names out for private packages.
- **K7. Support bundle redaction.** **Recommendation:** replace every path, name, serial, barcode, label, event name and note with a stable hash.
- **K8. Schema-bump rule.** **Recommendation:** bump for any field an older build would drop on save (this settles A1's PR #45 schema point).

## L. Compliance (from COMPLIANCE.md, added at Nathan's request on 2026-12-11)

COMPLIANCE.md maps Obelisk against HIPAA, GDPR, SOC 2, OAIS / ISO 16363 and supply-chain checks. These frameworks certify organizations, not tools. The missing features are in FEATURE_MAP.md. Item A2 (one shared key) decides whether crypto-erasure of a single package is possible at all.

Each is a decision. QUESTIONS.md uses A–K; these continue as L.

**L1. Is Obelisk ever meant to erase an archive?**
- (a) No: archives are permanent; the handbook says so and warns against packaging data subject to erasure. (b) Yes, through an opt-in "erasable archive" class (§6.2 option b). (c) Physical erasure only.
- **Recommendation: (a) for the beta and v1.0, with (b) kept possible.** It keeps the rulings intact today and does not close the door.

**L2. Can a key ever be destroyed?** Keystores are add-only (`keystore_lock.go:19-20`); PR #45 says no key is ever removed.
- (a) Never. (b) Only for a key marked "erasable" at creation, behind a typed word, with a tombstone and a certificate. (c) Any key, behind a typed word.
- **Recommendation: (a) until L1 is answered; then (b) if L1 is (b).** Removing a key loses data forever; it should exist only for keys made for that purpose.

**L3. Shared key and erasure (ties A2).**
- (a) Shared key only. (b) Shared key by default, plus PR #45's separate key per package kept as a supported path. (c) A key per archive.
- **Recommendation: (b).** It keeps A2's recommendation and leaves crypto-erasure possible for the packages that need it.

**L4. Should the audit log be exportable and tamper-evident?**
- (a) As now. (b) A hash chain over entries, an export with the chain head, and the head written into each daily backup. (c) As (b), plus the head printed on each sealed medium's INVENTORY.md.
- **Recommendation: (b).** It turns the log into evidence at low cost. (c) can follow.

**L5. Which reads should be audited?**
- (a) None. (b) Key reveals and QR views, exports, restores (already), sign-ins and sign-in failures. (c) Every API read.
- **Recommendation: (b).** These are the reads an auditor asks about; (c) would flood the log.

**L6. Session timeout and sign-out.**
- (a) As now (24 h, no sign-out). (b) A sign-out button now, and an idle timeout setting: off by default on loopback, on (for example 15 minutes) when bound off loopback. (c) An idle timeout always on.
- **Recommendation: (b).**

**L7. Who did it?**
- (a) No operator field. (b) Record the OS account name and the sign-in kind (link, `-signin`, token) on each audit entry. (c) Multi-user accounts.
- **Recommendation: (b) now; (c) after v1.0 if a business edition needs it.**

**L8. Non-loopback use.**
- (a) Document a reverse proxy with TLS (for example Caddy) as the only supported LAN setup, and warn at start when bound off loopback. (b) Built-in TLS. (c) Refuse non-loopback outside the container.
- **Recommendation: (a)**, with KEY_ISSUES.md 7's Docker fixes.

**L9. Retention settings.**
- (a) Keep all forever. (b) Keep audit and versions forever; cap job rows (K3); add a per-archive "review by" date that reports only and never deletes. (c) Age-based pruning of everything.
- **Recommendation: (b).** It answers storage limitation with a review, not an automatic delete.

**L10. Private media by default for encrypted packages.**
- (a) As now (off). (b) On by default whenever a package is encrypted. (c) Always on, no setting.
- **Recommendation: (b).** An encrypted package with a plain list of names beside it surprises users; this ties to K2 and K6.

**L11. How the project describes itself in regulated settings.**
- (a) Say nothing. (b) A handbook page, "Using Obelisk where HIPAA or GDPR applies", listing what it supports and what it does not, never the word "compliant". (c) Leave it to this audit file.
- **Recommendation: (b).** Users will ask; a plain page stops a false claim.

**L12. Supply-chain set before the beta.**
- (a) Signing only (B1). (b) Attestations, an SBOM per release (CycloneDX or SPDX from the module list), govulncheck blocking in CI, and `SECURITY.md`. (c) As (b), plus the Scorecard workflow, CodeQL and fuzz tests for the tar and manifest parsers.
- **Recommendation: (b) before the beta, (c) before v1.0.**

**L13. FIPS 140.**
- (a) State plainly that Obelisk uses GnuPG, which is not, as a rule, FIPS-validated. (b) Document how to point Obelisk at a validated OpenPGP build. (c) Ship a validated module.
- **Recommendation: (a).** (c) conflicts with stock-tool restore.

**L14. A disposal record for media.**
- (a) None. (b) A "disposed" volume state with date, method and a typed reason, kept in the audit; Obelisk still never wipes. (c) Obelisk wipes media.
- **Recommendation: (b).** (c) would break the "never delete without the app and a typed word" spirit and add risk.

---

## Added by Nathan during the audit (2026-12-11)

### J1. Whole-machine backup for moving to a new PC
Nathan's note, as given: "Whole-machine backup for moving to a new PC (Windows, macOS, Linux). Needs a separate imaging step, since Obelisk can't image its own running disk. Archive the image as a package, plus a file-level handoff. Conflicts with hand restore by stock tools. Scope after v1.0.0?"

- Options:
  - (a) **After v1.0.0**, as Nathan suggests: Obelisk archives an image made by another tool (Windows Backup/wbadmin VHDX, macOS Time Machine or `asr`, Linux `dd`/Clonezilla) as an ordinary package, and records which tool and version made it. The package restores by hand with par2, gpg and tar back to the image file; turning the image into a running machine needs the imaging tool, and RESTORE.txt says so plainly.
  - (b) **A file-level handoff only**, at any time: a "moving to a new computer" export of the user's files and Obelisk's own data folder, restorable by hand. The handbook already has a page for moving Obelisk itself (`docs/handbook/12-moving-to-a-new-computer.md`).
  - (c) **Never image**: leave whole-machine backup to the OS and to imaging tools, and say so in COMPARISON.md.
- **Recommendation: (b) now, (a) after v1.0.0.** The file-level handoff fits the doctrine fully. An image fits only if the doctrine is read as "the package restores by hand to the image file", with a second, named tool for the last step. Rule that reading before scoping (a). Imaging the running disk stays out of Obelisk.
