# Reviews

A review is a dated record of what someone found in the code on one day. This folder keeps the ones that still hold an open finding, a decision with its reasons, or evidence the build plan and release notes will need. Each file starts with a box (when it was written, from which pull request, its state today, what is overruled) and a table of marks. The marks were added on 2026-12-21, on main at `21338fd`. The review text under the marks is as written.

Marks: **Open** means still true on main. **Fixed** means fixed on main. **Changed** means the code or text moved. **Not checked** means not re-checked. "Read" means checked by reading the code, not by running it.

Some open security findings are left out of this folder on purpose. The owner has them, and they will be published when they are fixed.

Known issues that users can meet are in [KNOWN_ISSUES.md](../KNOWN_ISSUES.md). Lows go to issue [#6](https://github.com/nathansottung/obelisk/issues/6). Rulings are in [DECISIONS.md](../DECISIONS.md).

| Document | What it is about | State | From |
|---|---|---|---|
| [R01-restore.md](R01-restore.md) | Restore and integrity; a stock-tool restore of public, private and spanned packages | Evidence stands. One finding fixed; whole-set check for spans open ([#38](https://github.com/nathansottung/obelisk/issues/38)) | [#55](https://github.com/nathansottung/obelisk/pull/55) |
| [R02-safety.md](R02-safety.md) | Source safety and deletion | No data-loss defect; two test gaps | [#59](https://github.com/nathansottung/obelisk/pull/59) |
| [R03-keys.md](R03-keys.md) | Keys and encryption; where secrets are handled | Two Highs open; they are M5 work | [#60](https://github.com/nathansottung/obelisk/pull/60) |
| [R04-catalog.md](R04-catalog.md) | Catalog, scale, migration, crash behaviour | Event delete fixed; commit-boundary, retention and fixture findings open; kill test matrix not done | [#56](https://github.com/nathansottung/obelisk/pull/56) |
| [R05-security.md](R05-security.md) | The local server, child processes and toolchain | Toolchain fixed (with a govulncheck job); no second-account CI job | [#58](https://github.com/nathansottung/obelisk/pull/58) |
| [R06-wording.md](R06-wording.md) | Wording and what each screen's count means | Three fixed, four open, one not checked | [#63](https://github.com/nathansottung/obelisk/pull/63) |
| [R07-build.md](R07-build.md) | Release builds, reproducibility, CI gate, signing | Gate fixed; no signing, no version command | [#61](https://github.com/nathansottung/obelisk/pull/61) (closed) |
| [R08-tests.md](R08-tests.md) | Documentation claims against the code | One High fixed, one changed, one open; several Mediums open; the rest not checked | [#62](https://github.com/nathansottung/obelisk/pull/62) |
| [AUDIT-2026-12-hazards.md](AUDIT-2026-12-hazards.md) | Hazards from the December audit that still matter | Mixed; the cache read-back is open | [#71](https://github.com/nathansottung/obelisk/pull/71) |
| [AUDIT-2026-12-open-questions.md](AUDIT-2026-12-open-questions.md) | Catalog privacy and size, retention, reporting gaps, questions still to rule, smaller hazards | Not re-checked unless a line says so | [#71](https://github.com/nathansottung/obelisk/pull/71) |
| [AUDIT-2026-12-restore-drill.md](AUDIT-2026-12-restore-drill.md) | A hand restore of three package kinds on Windows | Evidence for the release notes | [#71](https://github.com/nathansottung/obelisk/pull/71) |
| [AUDIT-2026-12-deferred-checks.md](AUDIT-2026-12-deferred-checks.md) | Checks that need real drives, discs, tape or another OS | None run | [#71](https://github.com/nathansottung/obelisk/pull/71) |

## Left out

- **Feature inventory ([#73](https://github.com/nathansottung/obelisk/pull/73)).** A table of requests and the pull requests that carried them, checked on 2026-12-17. Left out because most rows only point at an open pull request, and the rows for copy-missing, offload and cloud no longer match the code or the rulings (offload now never removes files; cloud is parked). The tables in the scope [README](../scope/README.md) take its place as the index.
- **Capacity change ([#65](https://github.com/nathansottung/obelisk/pull/65)).** Code only, so there is nothing to copy. It stays open.
- **Key readiness ([#45](https://github.com/nathansottung/obelisk/pull/45)).** Code. It stays open.
- **Rest of the December audit ([#71](https://github.com/nathansottung/obelisk/pull/71)).** The compliance mapping, the dependency audit, the catalog table dump, the full question list and the per-PR verdicts stay on the branch `audit/claude`.
