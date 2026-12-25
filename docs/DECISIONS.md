# Decision ledger

The last-edit column shows when the source file was last edited on main when this ledger was drafted. It is not the date the rule was decided. For a row whose source is "Owner ruling" only, it is the ruling date.

A rule that starts with "Goal:" is a [roadmap](ROADMAP.md) item that is not built yet, or is built only in part. It does not describe what Obelisk does today.

| ID | Rule | Source last edited | Source |
| --- | --- | --- | --- |
| D01 | Check every writer against source locations and refuse writes through aliases of a source. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D02 | Credit verification only when Obelisk reads matching bytes from the medium and records the result. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D03 | Preserve Unicode filenames in tar across supported platforms. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D04 | Pin GnuPG settings. Goal: record the GnuPG version used and prove decryption with other OpenPGP tools. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D05 | Prove hand restore from the written runbook using stock tools. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D06 | Goal: publish a measured size limit with the beta. Prove cataloging, packaging and verification at 3 million files and 115 TB, with a responsive UI, for v1.0. | 2026-11-23 | [ROADMAP.md](ROADMAP.md), owner ruling |
| D07 | Use embedded pure-Go SQLite by default and retain portable JSON export. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D08 | Migrate by proving record equality and keep the catalog stable during restore or move. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D09 | Goal: resume interrupted scans without rehashing files already scanned. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D10 | Goal: reread stored copies on a schedule and record each result against its copy. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D11 | Goal: report version and commit consistently in the CLI, UI and package metadata. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D12 | Goal: qualify macOS with a destination guard, CI and real backup, verify and restore runs. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D13 | Goal: publish versioned Docker images and prove read-only source mounts stay unchanged. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D14 | Goal: mount TrueNAS datasets read-only and use ZFS differences and scrub results. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D15 | Goal: show one catalog-backed coverage map with file type, copy, drive and offsite filters. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D16 | Goal: prove the fast NTFS scan matches the parallel file walk. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D17 | Goal: adopt copies from any backup tool by reading and verifying each file without modifying the backup. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D18 | Count an encrypted copy after it verifies and remove its credit when it fails a check. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D19 | Goal: copy missing files one way, verify each copy, and surface clashes without replacing or removing files. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D20 | Goal: fill protection gaps with new packages and count the copies after verification. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D21 | Goal: keep a refreshed, encrypted map of NAS paths, sizes and SHA-256 hashes on each drive. Replaced by D123: each drive carries the full catalog instead. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D22 | Goal: report exactly which files are missing when only some drives are recovered. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D23 | Goal: classify orphaned files as unique, older versions or duplicates. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D24 | Goal: alert when files change unexpectedly or protection falls below profile requirements. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D25 | Compare archives against a designated reference set. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D26 | Goal: export dashboard views to CSV and JSON. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D27 | Goal: show SMART, disc and tape health together. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D28 | Report which files meet the three-copy, two-media, one-offsite rule. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D29 | Goal: report duplicate files and their space use. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D30 | Flag file formats at risk of becoming hard to open. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D31 | Goal: use Lightroom and XMP ratings and flags for favorites. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D32 | Goal: prove recovery in sequence on copies, Blu-ray and LTO before using originals and announcing. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D33 | Keep passphrase keystores supported after beta. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D34 | Keep hardware-key design after beta. A password-manager copy is part of the first key's backup and does not wait; only a command-line link to a password manager waits until after beta. Not built yet. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D35 | Copy one way and leave source files intact. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D36 | Park cloud destinations, TL2000 library support and archive succession tools. | 2026-11-23 | [ROADMAP.md](ROADMAP.md) |
| D37 | Use the repository-pinned Go version and the documented build and check commands. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D38 | Run tests on both catalog engines and use the known-failure gate. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D39 | Use Store accessors for catalog data and changes, and leave direct mutation to the Store. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D40 | Keep media restorable by hand with PAR2, GnuPG and tar, with parity over the payload and no payload compression. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D41 | Keep RESTORE.txt accurate when build, write or restore behavior changes. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D42 | Require a typed confirmation through the delete gate before removing or overwriting user data. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D43 | Remove Obelisk scratch by identity through the scratch helper and follow no links. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D44 | List leftovers from earlier runs for the user. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D45 | Preserve persisted JSON tags and API routes and add compatible fields or aliases. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D46 | Keep the UI in one vanilla JavaScript HTML file without a build step. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D47 | Show or open each artifact when the action that produced it finishes. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D48 | Give every filesystem path input a folder picker and keep the field editable. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D49 | Show protection status with the fixed color, CSS shape and text label. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D50 | Use only check and cross pictographs and use amber text and shape for warnings. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D51 | Normalize line endings with .gitattributes. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D52 | Load one level of navigation at a time and page wide folders within the payload and compute limits. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D53 | Use plain, short, active wording in text a person acts on while using the app, and gloss necessary technical terms. Other docs need not follow this. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D54 | State what happened, what it means and what the user can do in an error message. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D55 | Pair each setting label with one plain help sentence. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D56 | Give each navigation item a one-line description on hover and narrow-screen tap hold. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D57 | Give persisted files a schema version and allow read-only viewing of newer versions. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D58 | Make exact-byte backups before replaying ordered idempotent migrations from the central registry. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D59 | Keep persisted fields append-only and document safe defaults for absent fields. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D60 | Use a migration and major schema bump to remove a field or change its meaning. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D61 | Add round-trip fixture coverage for schema changes. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D62 | Update the task-based handbook when a user-facing flow changes. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D63 | Define terms at first use and in the handbook glossary. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D64 | State expected results for handbook steps and include the prescribed check and troubleshooting sections. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D65 | List screenshot placeholders and verify handbook controls against current UI labels. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D66 | Show byte-identical restore evidence for pipeline changes and exercise affected encryption, spanning or privacy paths. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D67 | Use the release workflow for cross-built binaries, release archives and SHA-256 checksums. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D68 | Keep each PR focused, explain why, and report the relevant build, vet, formatting and smoke checks. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D69 | Keep behavior changes visible in PRs and update affected documentation, including the runbook for media layout changes. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D70 | Use copies for pre-release testing until a beta is published. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D71 | Require a signed-in local session and recognize that the current OS account and administrators remain trusted. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D72 | Open download links by clicking them. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D73 | Have Card Check report counts and dates for verified copies without a format verdict. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D74 | Allow only one Obelisk process to own each data folder. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D75 | Keep plaintext payloads and filelist.txt off encrypted media. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D76 | Keep private filenames off private media and name only present files in restore notes. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D77 | Create keystores through key generation, and issue a key only when every keystore holds it. A key is ready for an encrypted build only after it passes the key test (D122); that step is not built yet. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md), owner ruling |
| D78 | Refuse encrypted builds and writes while a keystore is disconnected, unless the user confirms an override. Writes honor the override; builds do not yet. Telling a stored-away keystore drive apart by a stable ID is required before beta. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md), owner ruling |
| D79 | Treat partitions on one disk as one drive and require a logged override before writing near a keystore or to an unknown disk. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D80 | Keep the previous keystore generation next to the current one. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D81 | Sync the union of keys and report each keystore's missing keys. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D82 | Preserve replaced mirror versions in _obelisk-previous and exclude them from copy credit. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D83 | Offer verification before asking for a typed overwrite on existing package copies. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D84 | Use new timestamped export folders with EXPORT-INFO.txt and leave older exports intact. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D85 | Ask users to remove untracked stale escrow cache files and leave leftovers alone during jobs. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D86 | Check older media read-only for plain payloads and filenames, and keep exposed media physically secure. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D87 | Verify and decrypt a clean replacement by hand before deciding what to do with older media. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D88 | Keep key and hash records per copy so rebuilds leave earlier copies usable. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D89 | Restore formerly superseded copies by hand using the key named on their medium. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D90 | Refill staging from a verified copy using its own hash and show repairable copies separately. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D91 | Write a format version and random copy ID to each new medium and leave existing media unchanged. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D92 | Restore copy credit for older media only after a full verification. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D93 | Rewrite older spanned sets to recover credit until whole-set verification is available. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D94 | Withhold credit for duplicate copy IDs until the user resolves the conflict. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D95 | Require whole-set verification before qualifying tape and stable disk identification before beta. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D96 | Guard writers using the actual opened folder and live source and device identity. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D97 | Prepare destructive actions, require typed confirmation and recount before changing files. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D98 | Validate tools and keystores, run burn commands without a shell and protect secrets with owner-only access. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D99 | Record what each scan could not read, retain scan history and make cross-drive comparison report-only. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D100 | Credit checks only to the copy read and require clean builds, sidecars and durable job results. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D101 | Use on-media identities to avoid credit between partitions, and prove portable hand restore in CI. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D102 | Commit job completion and its pending catalog changes in one transaction. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D103 | Check and rotate SQLite backups and hold the catalog closed to writes during restore or data-folder move. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D104 | Mark Card Check incomplete when items cannot be read and count only verified copies on another physical device. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D105 | Take an operating-system lock before opening a data folder and keep it until exit. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D106 | Bind sessions to a host and port, and use single-use download tickets with no token in URLs. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D107 | Hide private file names in manifests and inventories, and list only present artifacts in restore notes. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D108 | Publish Windows settings and database files atomically without replacing an unexpected existing name. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D109 | Require both Linux CI jobs to pass and give Windows test jobs time to finish on slow runners. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D110 | Keep per-copy keys, hashes and tapes so older copies remain verifiable after a rebuild. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D111 | Protect the newest good copy and copies made within the last day from retention. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D112 | Keep an earlier build until the replacement is recorded. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D113 | Serialize keystore changes with an operating-system lock and flush and read back each write. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D114 | Require stable identity for put-away keystore drives before beta. | 2026-11-26 | [STATUS.md](STATUS.md) |
| D115 | Prefer the standard library and justify each dependency while keeping release targets free of CGO. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D116 | Keep Go code flat and match the surrounding naming and comment style. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D117 | Build with a Go version that contains the Unix os.Root symlink-handling fix. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D118 | Keep the handbook grounded in current controls and flag mismatches in the PR. | 2026-11-24 | [CONTRIBUTING.md](CONTRIBUTING.md) |
| D119 | Prove restore before relying on a copy and keep recovery instructions current. | 2026-11-26 | [KNOWN_ISSUES.md](KNOWN_ISSUES.md) |
| D120 | Owner ruling, 2026-12-19, milestone order: M1 Catalog, M2 Core loop unencrypted (inventory, archive, hash check, find, full restore, every screen reading one copy record), M3 Dogfood on several machines, M4 Tape (user-set RAM buffer, refill at each wrap if LTFS allows, else at a low-buffer mark), M5 Encryption (#45, then the key test, then #43). Which milestone ships as the beta is not decided. The order is changed by D124: the release candidate comes before M4 and M5. | 2026-12-19 | Owner ruling |
| D121 | Owner ruling, 2026-12-19, offload, after the beta: Obelisk never deletes source files. For a chosen folder it re-checks and shows which files are backed up, how many verified copies, where, and as of when, and lists any file that is not. "Open folder" unlocks only when every file there has two verified copies on separate media. It never says "safe to delete"; the user deletes by hand. On the next scan it asks whether missing files were removed on purpose; if so they are marked "offline only" and stay searchable. Not built yet. | 2026-12-19 | Owner ruling |
| D122 | Owner ruling, 2026-12-19, key test, once per key, after #45: after the user creates and backs up a key, Obelisk writes a small encrypted package, in a folder they choose (the Desktop by default), holding one text file with a random 6-digit code. They open it outside Obelisk with their own copy of the key, by the same steps as a real restore, and enter the code. No encrypted build runs until it matches. Five wrong tries make a new file and code. The code is never logged or stored in plain text. Not built yet. | 2026-12-19 | Owner ruling |
| D123 | Owner ruling, 2026-12-19, catalog on each drive: each eligible drive carries the full catalog as of its last sync and reconciles on reconnect. Replaces D21. Not built yet. | 2026-12-19 | Owner ruling |
| D124 | Owner ruling, 2026-12-23, release candidate first: a release candidate that backs up to, checks and restores from hard drives, flash drives and optical discs, unencrypted, on Windows, comes before M4 Tape and M5 Encryption. It changes the order in D120. The plan is in [handoff/RC1.md](handoff/RC1.md). | 2026-12-23 | Owner ruling |
| D125 | Owner ruling, 2026-12-23, a drive Obelisk cannot identify: when a write cannot tell whether the drive is the chosen volume, Obelisk asks once per run, and shows the copy as "drive not confirmed". Built in [#132](https://github.com/nathansottung/obelisk/pull/132). | 2026-12-23 | Owner ruling |
| D126 | Owner ruling, 2026-12-23, credit for a copy shown as "drive not confirmed": it counts as a copy, but not toward separate devices, a second kind of media or offsite, until its drive is confirmed by reading its copy ID on the drive. Then it counts in full. Built in [#132](https://github.com/nathansottung/obelisk/pull/132). | 2026-12-23 | Owner ruling |
| D127 | Owner ruling, 2026-12-24, a disc burned and not read back: it is recorded on the new volume the user named for it, unverified, and does not count as a good copy. A burn that failed or never started makes no volume, and the drive rules still apply. Built in [#137](https://github.com/nathansottung/obelisk/pull/137). A choice made there, not part of the ruling: a volume made for a disc then found bad, or not recorded after the wait, stays and is left empty, because Obelisk never deletes a volume by itself. | 2026-12-24 | Owner ruling |
| D128 | Owner ruling, 2026-12-24, what a burn with no verify folder says: "This burn was not read back, so it is not counted. Set the verify folder in Settings, then check this disc." Built in [#137](https://github.com/nathansottung/obelisk/pull/137). | 2026-12-24 | Owner ruling |
| D129 | Owner ruling, 2026-12-24, learning a volume's drive: a normal Verify may record a volume's drive from copies marked "drive not confirmed", once every current copy on the volume is found on that drive by its copy ID. Built in [#132](https://github.com/nathansottung/obelisk/pull/132). | 2026-12-24 | Owner ruling |
| D130 | Owner ruling, 2026-12-25, the suggested burner: ImgBurn on Windows, xorriso elsewhere, chosen by the computer Obelisk runs on. A saved burn command is never changed. Built in #142. A choice made there, not part of the ruling: the ImgBurn command writes UDF 2.50, not yet tried on a real disc. | 2026-12-25 | Owner ruling |
| D131 | Disc labels (our choice, not an owner ruling): a package name of up to 32 printable ASCII characters is the disc label as it is. A longer name, or one with other characters, becomes a readable start, the package number and a short hash of the whole name, up to 32 of A-Z, 0-9 and `_`. Files on the disc keep their full names, up to 64 characters. Windows may show only the first 16 characters of a label on a Joliet (xorriso) disc; the Burn page shows the label where it differs from the package name. Built in #142. | 2026-12-25 | Build choice |

## Proposed

- Define a post-quantum rule.
- Store which cipher was used with each package.
