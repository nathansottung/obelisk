# Best in class? (step 7)

Measured against `docs/COMPARISON.md` and vision §1: four promises in order (never harm data; restore without Obelisk; tell the whole truth; a pleasure to use), and the bar "a feature ships when it beats what a paid tool does, or it waits."

What this audit could check is Obelisk's side. Claims about other products in `docs/COMPARISON.md` (restic, borg, Bacula, dar, Canister, YoYotta, P5) were not re-tested here; they are the project's own reading of those tools.

## Where Obelisk already beats the paid tools

1. **Restore without the product, proven.** The comparison's central claim (`docs/COMPARISON.md:21`, "par2 → gpg → tar by hand") held in this audit: public, private and spanned packages built by the shipping pipeline restored by hand from their RESTORE.txt with Windows' own tar, par2 1.4.0 and GnuPG 2.5.24, byte for byte, and par2 repaired a damaged block (RESTORE_DRILL.md). CI proves the same on every push with no skips (`scripts/ci/hand-restore.mjs`, `TestHandRestore_FromRESTORE_txt`, `TestHandRestore_SpannedFromRESTORE_txt`). Canister, YoYotta and P5 write their own formats (`docs/COMPARISON.md:79-88`).
2. **"Verified" means bytes were read.** D02 and D100 credit a check only to the copy that was read and only when matching bytes were read. This is the direct answer to the origin story (vision §2: fake verification hashes in a trial). Tests: `verify_credit_test.go`, `per_copy_test.go`, `copy_health_test.go`.
3. **No compression, plain formats, per-package encryption.** Confirmed in the drill: no compression packet; AES-256 with MDC; plain POSIX tar with pax headers for Unicode names (RESTORE_DRILL.md, packet check).
4. **Private media hide file names.** On the private drill medium no source file name appeared in any file (RESTORE_DRILL.md). Few paid tools offer this for tape.
5. **Hand-off and longevity features nobody else bundles:** BagIt manifest as the first tar member (drill: `manifest-sha256.txt` is member 1) plus a conformant-bag export; the format census with risk tiers (`formats.go:34`); the Recovery Kit; paper key sheets with per-line check codes (`POST /api/keysheet/verify`, `main.go:2648`).
6. **Safety gates that paid tools do not have:** writes checked against sources by the actual opened folder (D96), the typed "Delete" and "Overwrite" gate (D97), refusal of folders Everyone can change (vision §4). See HAZARDS.md for how far each is proven.
7. **Card Check reports copies and dates, never a verdict** (D73), the wording rule that replaces "safe to format" (vision §4).

## Where a user would be disappointed today

1. **One laptop, one disk, no encryption.** The app refuses two keystores on one physical disk with no override (`keystore_rules.go:151`). A user with one internal disk cannot make a private package until they plug in a second device. The rule is right; the first-run experience needs to say so before the user gets far.
2. **Windows tar and non-Latin names.** RESTORE.txt itself warns that Windows' built-in tar can refuse names outside the code page and sends the user to 7-Zip (RESTORE_DRILL.md). For a Japanese or emoji file name on a Western Windows system, "stock tar" is not enough.
3. **Not proven on the hardware it is for.** The Blu-ray pilot and the commissioned LTO tape drill (vision §4, release path) have not happened; exFAT and dock tests are gated on real drives (DEFERRED.md). Canister and P5 users expect proven LTO throughput; Obelisk has no recorded LTO-8 figure. The origin story is 83 MB/s; LTO-8's native rate is about 300 MB/s, and Obelisk should publish its own measured number before the launch post leans on that story.
4. **Scale is proven to 1 million files in CI**, not 3 million (the CI step "catalog database million-file move and store", `.github/workflows/ci.yml`). The vision says the beta publishes a measured size limit and 3M waits for v1.0; the decision ledger D06 says 3 million and 115 TB. Nathan's own NAS has over a million RAW files, so the beta limit matters on day one.
5. **No support bundle** (DIAGNOSTICS.md). When something goes wrong, a paid tool's "send logs" button is what users expect.
6. **No throughput history.** A slow patch in a long tape write cannot be seen afterwards (DIAGNOSTICS.md).
7. **No scheduler, no automation, no alerts** yet (ntfy alerts, TrueNAS watch, rclone volumes are on the roadmap, vision §7). Paid archive tools run unattended jobs.
8. **Docker is pinned to `:latest`** in `docker-compose.yml`, and the image's health check proves only that the server answers (SURFACES.md). An archive tool's container should pin a version.
9. **The only downloads are old and unsigned.** GitHub has two pre-releases, v0.9.0 (2026-08-19) and v0.9.1 (2026-09-03) (`gh release list`), both from before the November safety work (vision §6, B01–B06). v0.9.1's assets are six zips, a source tarball and `SHA-256SUMS.txt`, with no signature or attestation (`gh release view v0.9.1`), and `.github/workflows/release.yml` has no signing step (no match for cosign, attest, sigstore, gpg or sign). Vision §4 says releases are "signed by the GitHub workflow with no key held by a person". A user who downloads today gets pre-hardening code that cannot be checked beyond a checksum served from the same place.
10. **macOS is a target build, not a qualified platform** (D12: needs a destination guard, CI and real runs).

## Verdict

On promise 2 (restore without the app) and the honesty of "verified", Obelisk is already ahead of the paid tools it names, and this audit reproduced that. It does not yet meet "shocked it's free" on promise 4 (a pleasure to use) or on proof at real scale and on real hardware: the gaps above are mostly unproven-on-hardware and missing reporting, not broken design.
