# Obelisk feature inventory

Use this index to find each request, its current state and the work that advances it. This is a snapshot of the repo and open PRs checked on 2026-12-17. Update a row with the PR that changes it. Move branch work into the baseline only after it lands on main. A completed test on one platform does not qualify a device class.

## Where decisions and work live

- [Roadmap](ROADMAP.md) is the product direction. [Status](STATUS.md) records delivered changes and [Known issues](KNOWN_ISSUES.md) records limitations.
- The decision ledger and contributor handoff are in [PR #46](https://github.com/nathansottung/obelisk/pull/46). The consolidated product plan is in [PR #64](https://github.com/nathansottung/obelisk/pull/64).
- Review findings and deferred checks are in the [December audit](https://github.com/nathansottung/obelisk/pull/71). The durability change in [PR #72](https://github.com/nathansottung/obelisk/pull/72) is open. Its physical drive pull checks are still pending.

## Requests and current state

| Area | Request and current state | Work or proof |
| --- | --- | --- |
| Catalog recovery | Portable JSON export is on main. Command-line clean-machine recovery and its real-binary CI drill are open. | [Recovery #69](https://github.com/nathansottung/obelisk/pull/69), [automation #70](https://github.com/nathansottung/obelisk/pull/70) |
| Drive snapshots | Requested. Each eligible drive holds a full, dated catalog as of its last successful sync, including known copies on other drives. A snapshot locates bytes on the media that hold them. | [Product plan #64](https://github.com/nathansottung/obelisk/pull/64) |
| Reconnect and resync | Requested. Compare against the drive's previous generation, preview changes, keep divergent versions, resume safely and publish a new complete snapshot. | [Drive scope #50](https://github.com/nathansottung/obelisk/pull/50), [product plan #64](https://github.com/nathansottung/obelisk/pull/64) |
| Inventory and adoption | Drive inventory, compare and adoption exist. Disparate-drive reconciliation, copy-missing and conflict review need a unified flow. | [Drive scope #50](https://github.com/nathansottung/obelisk/pull/50) |
| Search and versions | Search, capture-date filters and version locators exist. Richer metadata, saved searches, offline-only discovery and cross-media version lookup are requested. | [Space and search scope #52](https://github.com/nathansottung/obelisk/pull/52), [product plan #64](https://github.com/nathansottung/obelisk/pull/64) |
| Batch retrieval | Requested. Select exact versions across plain copies and packages, queue by media, and resume as drives arrive. | [Restore scope #53](https://github.com/nathansottung/obelisk/pull/53), [product plan #64](https://github.com/nathansottung/obelisk/pull/64) |
| Array offload | Requested. Preview reclaimed bytes, verify independent copies and keep an offline-only record after explicit removal. Minimum-copy policy is proposed. | [Product plan #64](https://github.com/nathansottung/obelisk/pull/64) |
| HDD, SSD and tape | Folder writers, LTFS workflows, spanned packages and bounded RAM-ring copy exist. Real-device read-back, crash, pull and tape-throughput evidence are pending. | [Shakedown #49](https://github.com/nathansottung/obelisk/pull/49), [durability #72](https://github.com/nathansottung/obelisk/pull/72) |
| Verification and repair | SHA-256 package checks and stock-tool recovery exist. Whole-set tape rechecks and explicit source-to-medium proof need work. Clearer copy-credit messages are open. | [Restore review #55](https://github.com/nathansottung/obelisk/pull/55), [copy credit #68](https://github.com/nathansottung/obelisk/pull/68) |
| Space and sizing | Free-space advice exists. Restore peak-space estimates and per-volume reserves remain. Mounted-span capacity validation is open. | [Capacity #65](https://github.com/nathansottung/obelisk/pull/65), [restore scope #53](https://github.com/nathansottung/obelisk/pull/53) |
| Media and asset management | Barcode and volume labels exist. Barcode-guided locate, mount, verify and restore are requested. | [Product plan #64](https://github.com/nathansottung/obelisk/pull/64) |
| Protection policy | 3-2-1 and custom profiles exist. Add explicit file-kind precedence, independent-media checks for offload, and explanations of effective policy. | [Beta scope #47](https://github.com/nathansottung/obelisk/pull/47), [product plan #64](https://github.com/nathansottung/obelisk/pull/64) |
| Encryption and credentials | Encrypted private packages exist. Key readiness is open. Encrypted catalog snapshots, spare and offline YubiKey recovery, password-manager records, WebAuthn passkeys and a reviewed post-quantum archive profile are scoped. | [Key readiness #45](https://github.com/nathansottung/obelisk/pull/45), [key roadmap #51](https://github.com/nathansottung/obelisk/pull/51), [product plan #64](https://github.com/nathansottung/obelisk/pull/64) |
| Browse and reporting | Treemap, paged trees and comparisons exist. Faster browsing at target scale, settings organization, duplicate detection, dashboard exports and a year-in-review are requested. Storage-level deduplication needs a restore-compatible design. | [Space scope #52](https://github.com/nathansottung/obelisk/pull/52), [product plan #64](https://github.com/nathansottung/obelisk/pull/64) |
| Digital legacy and resilience | Recovery Kits and escrow exist. Succession handoff, blank-machine drills and ransomware alerts are scoped. Catalog WAL already exists. Physical-media crash behavior still needs qualification. | [Resilience #54](https://github.com/nathansottung/obelisk/pull/54), [durability #72](https://github.com/nathansottung/obelisk/pull/72) |
| Platforms and launch | macOS qualification, TrueNAS change watching, cloud destinations, TL2000 support, alerts and launch choices are scoped. Blu-ray and LTO commissioning need hardware. | [Platforms #48](https://github.com/nathansottung/obelisk/pull/48), [shakedown #49](https://github.com/nathansottung/obelisk/pull/49), [launch #57](https://github.com/nathansottung/obelisk/pull/57) |
| Quality and audit | Review and scope PRs are open. CI stream completeness and refused SQLite event deletion changes are open. The audit and follow-up durability PR track additional findings. | [CI #66](https://github.com/nathansottung/obelisk/pull/66), [SQLite #67](https://github.com/nathansottung/obelisk/pull/67), [audit #71](https://github.com/nathansottung/obelisk/pull/71) |

## Implementation sequence

1. Make portable catalog recovery reproducible and add a read-only check so a snapshot can be verified before deciding to recover it.
2. Define the snapshot generation and publication format. Build explicit export to an approved volume and verify the published bytes. Prove the previous generation survives interruption before connecting it to automatic sync.
3. Preview reconnect conflicts from the last successful generation and a read-only inventory. Add safe apply and resume. Keep sync evidence separate from full media verification.
4. Expose offline search and file versions, then build the resumable retrieval queue. Add offload preview and policy checks before enabling source removal.
5. Run the physical HDD, SSD and LTO drills in parallel with software work. Require compatible offline recovery tools and an independent review before publishing claims about a new cryptographic format.
