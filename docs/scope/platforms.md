# Scope: platforms

> **About this document**
> - **Written:** 2026-12-09, on main at `dd271ca`.
> - **From:** [PR #48](https://github.com/nathansottung/obelisk/pull/48).
> - **State today (checked 2026-12-21, main at `21338fd`):** a plan; nothing in it is built. Nothing here is scheduled; cloud and library support are parked (D36).
> - **Overruled:** none. Cloud destinations and library changers stay parked (D36).

## 1. What it does

Obelisk stays usable on a Mac and can watch a read-only TrueNAS source for changes. A user can see which destinations Obelisk can safely write to, including future remote or automated tape targets if approved. A user who opts into notifications receives a short message when an archive unexpectedly changes or loses protection. Each capability gets its own readiness check and an explanation when it is unavailable.

## 2. Rulings and tensions

- **D01, D12, D35, D96, D117.** Mac write support needs real-location and device checks on a qualified Go build. The new-folder restore fallback is the current limit until native qualification passes.
- **D13, D14, D24, D99.** TrueNAS reads a mount marked read-only. A ZFS difference or scrub result is evidence about the source, not evidence that a backup copy verifies. Fall back to an explicit reconciliation when incremental evidence is incomplete.
- **D02, D18, D40, D41, D95, D100.** A remote upload or tape load is insufficient to credit a copy. A read-back must tie the bytes to the exact authenticated target and recorded copy. The tape qualification gate covers a whole spanned set and uses hand-restorable package artifacts.
- **D36.** Cloud destinations and TL2000 support are parked. Keep both as scope options pending the owner's ruling. Give macOS, TrueNAS and alert work independent exits.
- **D45, D53, D54, D57–D61, D98, D106.** Preserve existing routes and fields, make disabled capabilities the safe defaults, protect credentials outside the catalog, and require the current signed-in session for setup changes.

## 3. User flow and screen text

| Screen or step | Copy and behavior |
| --- | --- |
| Settings → Platform checks | “Check this Mac.” Report supported source/destination checks and filesystems. If the write guard is unavailable, show “Writes are unavailable on this filesystem. Restore can use a new folder.” Retain the existing fallback. |
| Settings → TrueNAS source | “Add read-only dataset.” Choose the observed dataset and its mount. Show “Obelisk reads this dataset. It stores its catalog and staging separately.” Refuse a misconfigured read/write mount for this connector. |
| Archive → Changes | “Check changes since last snapshot.” Show the source checkpoint time and the scrub summary with its own timestamp. On missing or inconsistent ZFS evidence, show “Obelisk could not prove which files changed. Run a full scan.” |
| Settings → Alerts | “Send archive alerts.” Start off. Offer a topic endpoint and a “Send test alert” button. Show exactly which fields leave the machine and the last delivery result. Use copy such as “Protection changed for 1 archive. Open Obelisk to review.” |
| Future Volumes → Remote | “Check remote destination.” Offer a read-only connection test first. If later approved, use explicit “Upload new copy” and separate “Verify uploaded copy.” Display “Uploaded. Verification has not run.” |
| Future Tape → Library | “Read library inventory.” Show slots, barcodes and the drive after the operator confirms the map. Separate “Load selected tape” from package write, and require a deliberate physical-media check before writing. An uncertain barcode or drive stops the job. |

## 4. Catalog and schema

- macOS needs no catalog change. Track capabilities at runtime and preserve existing file, volume and package representations.
- TrueNAS needs a per-source connector record with dataset identifier, snapshot identifier, last completed scan ID, and observed scrub timestamp/status. Commit the checkpoint in the same transaction as the completed scan. Older catalogs get no connector binding by default.
- Alerts need a bounded delivery journal and a durable idempotency key per event/endpoint. Store connector settings and an opaque credential reference outside exported catalog secrets. Persist a retry result without embedding endpoint credentials or payload bodies.
- Future remote and library adapters may need additive volume and copy-backend identity fields. Keep an existing copy ID and media-format contract. Do not reuse a local path as a remote-object identifier. Keep remote configuration and slot observations live until a concrete need for persistence is proven.
- Start with runtime capability and notification prototypes that require no database bump. If new tables land, use an additive schema migration for SQLite and append-only portable JSON fields with absent defaults. Preserve D57–D61 and exercise both engines. Design the actual version only once this proposal is approved.

## 5. Code touchpoints

| Capability | Current entry points | Proposed seam |
| --- | --- | --- |
| macOS | [destpolicy_other.go:19](../../destpolicy_other.go#L19), [restore_guard.go:227](../../restore_guard.go#L227), [.github/workflows/release.yml:84](../../.github/workflows/release.yml#L84) | Native filesystem capability and identity checks. Native CI and documented real-device evidence precede support claims. |
| TrueNAS | [Dockerfile:24](../../Dockerfile#L24), [docker-compose.yml:29](../../docker-compose.yml#L29), [dock.go:606](../../dock.go#L606), [scanhistory.go:85](../../scanhistory.go#L85) | Keep catalog and staging out of source mounts. Feed validated changed paths to the existing scanner and persist a completed-scan checkpoint. |
| rclone | [writer.go:300](../../writer.go#L300), [writer.go:596](../../writer.go#L596) | A distinct backend contract with explicit upload and read-back, avoiding writable FUSE mounts as local authority. |
| TL2000 | [tape.go:144](../../tape.go#L144), [main.go:3131](../../main.go#L3131) | Keep diagnostics separate from an opt-in changer adapter and model inventory before movement. |
| ntfy | [drift.go:66](../../drift.go#L66), [main.go:596](../../main.go#L596), [store.go:953](../../store.go#L953) | Emit a bounded event after persistence. Send through a narrowly scoped notifier. Apply existing migration conventions to any durable delivery state. |

## 6. Acceptance tests

Write each test to fail against the current behavior, then use it to qualify the feature.

- **TestDarwinDestinationGuardRejectsSourceAlias** exercises a real APFS fixture with case variants, a symlink and distinct volumes. It proves allowed writes and read-back alongside rejected source aliases. Add a real-Mac restore smoke test and exercise the fallback on an unsupported filesystem.
- **TestTrueNASSourceMountRemainsReadOnly** runs in an integration container with read-only sources and separately writable data/staging, then compares source fingerprints.
- **TestTrueNASDiffCheckpointSurvivesInterruptedScan** uses saved difference records, including rename and delete. Killing the scan before transaction commit must leave the old checkpoint. A missing base snapshot must cause a full-scan choice. Compare the final catalog with a full baseline.
- **TestAlertDeliveryRedactsAndDeduplicates** uses a loopback fake receiver and a private sentinel filename. It expects one logical event across retries and restart, a separate transport status, and no path, filename or credential in messages or logs.
- **TestRemoteUploadRequiresIndependentReadback** is conditional on approval of D36 changes. Fake backend reports write success and read-back mismatch. Expected result is a visible failed or unverified copy and no protection credit.
- **TestLibraryUncertainBarcodeStopsBeforeWrite** is conditional on D36 changes. Fake changer transcript returns an unknown or duplicate barcode. It must not request a writer action. Release requires scripted-inventory evidence plus an owner-run scratch-tape drill.

## 7. Data risks and controls

- A Mac alias or mount remap can lead to source overwrite. Validate the live destination before each guarded commit and fail closed when filesystem guarantees are absent.
- TrueNAS source metadata can go stale or refer to another dataset. Bind the exact dataset/checkpoint and reconcile with a complete scan when provenance breaks. Keep source mounts read-only even when the connector reports stale state.
- An upload may be incomplete or received at a different target. Publish only a fresh copy ID, retain existing copies and count the remote copy only after reading matching bytes back from the identified endpoint.
- A changer can load the wrong tape. Require a stable identity and explicit operator action, keep valuable tapes out of drills, and stop before sending write operations if status is uncertain.
- Notifications can expose private filenames, credentials or a user's activity. Use a generic event by default, redact all diagnostic output, bound retries, require explicit opt-in and disclose the destination.
- The connector's control plane must not mount remote write access or inherit broad NAS credentials. Prefer narrow capabilities and separate local jobs for configuration and publication.

## 8. Questions for the owner

| Question | Options | Recommendation |
| --- | --- | --- |
| Mac support floor | Current and previous macOS releases, or one current OS first | One current release on Apple Silicon first. Add Intel and older versions only with hardware or credible native CI evidence. |
| TrueNAS data source | Narrow read-only snapshot provider, or privileged in-container ZFS commands | Narrow read-only provider. Avoid privileged containers and keep changed-path fallback. |
| Cloud and TL2000 roadmap | Continue parking both, or commission specific adapters | Keep parked until tape and three-copy workflows are independently qualified. Scope any later pilot to one backend/model. |
| ntfy deployment | Self-hosted, generic remote service, or both | Self-hosted first with a test endpoint and record-free message. Permit a remote endpoint only by explicit opt-in. |
| Release order | Bundle all platforms or publish one qualified capability at a time | One capability at a time with its own DoD and evidence. |

## 9. Size and order of work

**L.** Proposed steps: macOS capability and qualification; container read-only proof and TrueNAS installation; incremental scan and scrub status; local event journal and ntfy adapter. After a ruling changes D36, add separate steps for remote write/read-back and for TL2000 inventory and hardware proof. Keep every platform marked experimental until its acceptance criteria pass.
