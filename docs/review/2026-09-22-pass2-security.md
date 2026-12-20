# Pass 2 — Security (summary)

- **Date:** 2026-09-22.
- **Status:** AI review, not a security certification.
- **Source:** the owner wrote this summary from the Claude Code session results, and Claude corrected it. A safety classifier blocked the full report. This file keeps to findings level: no attack sequences or payloads.

## Tool delta

- **Tools resolved in PowerShell:** par2 1.4.0, GnuPG 2.5.22, System32 bsdtar 3.5.2.
- **Tools resolved in Git Bash:** MSYS GNU tar 1.35 and MSYS gpg 2.4.9 come first on PATH.
- **Tool-gated rerun:** 36 tests. 29 pass, 7 fail, 0 skip.
  - All 7 failures are OBX-006 Unicode failures.
  - Two of the 7 are the OB-008 hostile-name tests. They fail on the Unicode name in their fixture before reaching the other cases, so OB-008 has no passing Windows evidence.
- **Packet format:** SKESK v4, AES-256, SEIPDv1 with MDC, no AEAD, no compression packet.

## Findings

Verified-by values:
- **Me:** checked directly in the session.
- **Sub:** traced by a sub-review and not re-read.

| ID | Severity / priority | Issue | Anchor | Verified | Fix direction |
|---|---|---|---|---|---|
| S-1 | Critical / P0 | The legacy API guard never checks that Host is loopback. Its comment claims DNS rebinding is covered. | main.go:198, 250-270 | Me, executed | Refuse `/api` when Host ≠ the bound loopback address (as server.mjs:30-31 does) |
| S-2 | High / P0 | bsdtar error text carried bytes from its environment block. Those bytes are stored in package and job records and served over HTTP. The observed variable was non-secret process metadata (an editor process ID, not PATH); its value is not recorded. Helpers inherit the full environment, which can hold the auth token (main.go:120-123). | pipeline.go:1091 (tar `--null -T`); pipeline.go:1023 (error → `Chunk.Error`); OBX-006 | Me, observed | Give helpers a minimal environment; cap and sanitize stored tool errors |
| S-3 | High | The legacy UI escape helper `esc` does not escape `'` or `\`. 44 inline handlers depend on it. | ui/index.html:431; e.g. :2458, :2462 | Me, string-level only | Replace inline handlers with `data-*` attributes and `addEventListener` (entity-escaping alone is not enough in handler attributes); add tests |
| S-4 | High | Config fields can run commands: `burn_command` through the shell, and tool paths run on preflight. The fields are not validated. | burner.go:183-185, 310-316; pipeline.go:162-173, 186; config.go:167-223 | Me, executed (harmless echo) | Allowlist or remove; no shell |
| S-5 | High | App-backup restore imports those fields unchanged. The bundle's token also replaces the current token. | appbackup.go:426-447, 500-503; 431-433 | Me, read | Validate or drop on restore |
| S-6 | High | Private mode still puts plaintext file names and hashes on media. Burn copies the whole staging folder, including `filelist.txt`, although the comment says the list never ships. | writer.go:383-397; burner.go:174-184; pipeline.go:1029; bagit.go:282-299 and finalize.go:280-341 (Sub) | Me (write, burn); Sub (BagIt, seal) | Encrypt or omit in private mode; use one sidecar allowlist per mode |
| S-7 | Medium | gpg arguments are not pinned, and the S2K differs by gpg build. There is no `--homedir`, so the user's own gpg.conf applies. | pipeline.go:1135-1137 | Me, executed | Pin cipher, S2K and SEIPD version; isolate the gpg homedir |
| S-8 | Medium | Restore does no tar member validation; it relies on external tar defaults (OB-008). | writer.go:696-720 | Sub + Record | Validate members before extraction |
| S-9 | Medium | There is no System32 tar pin, and a missing configured tool falls back silently to PATH (M-6). Git Bash precedence makes this real. | pipeline.go:162-173 | Me (PATH order); Sub (code) | Pin native helpers; fail when a configured path is missing |
| S-10 | Medium | Secrets at rest: there is no ACL code. Files the product writes carry only inherited ACEs, so 0644 and 0600 have no effect on Windows. | appbackup.go:458, 469 | Me (icacls) | Set explicit owner-only ACLs on secret files |
| S-11 | Medium | Escrow `git archive` runs in the process working directory. | escrow.go:184-195 | Sub | Set an explicit working directory, or embed the source |
| S-12 | Medium | Release workflow: actions are pinned by tag, not SHA, and `SHA-256SUMS.txt` is unsigned. | release.yml:19-95, 52 | Me (grep) | Pin actions by SHA; sign checksums or add provenance |
| S-13 | Low | `GET /api/config` returns `auth_token`. | main.go:763-769 | Me | Redact it from responses |
| S-14 | Low | There is no TLS in token mode. | main.go:146 | Me | Document it, or require a TLS proxy for non-loopback binds |
| S-15 | Low | The navigation exception ignores `Sec-Fetch-Site`. | main.go:236 | Me, executed | Require `Sec-Fetch-Site` of `same-origin` or `none` |
| S-16 | Low | `atoiLoose("")` panics. | tape_parsers.go:24 | Me (scratch copy) | Guard the empty case; add a test |
| S-17 | Low | `parseTarTOC` misreads bsdtar listings. | adopt.go:136-166 | Sub | List contents with Go `archive/tar` instead |

## Pass 1 residue

- **Confirmed:** H-2, H-5, H-6, H-9, H-10.
- **Revised, still High:** H-7. Compile blocks only stored content conflicts.

## Refuted

- **JSON depth exhaustion:** Go 1.27 caps the nesting depth.
- **AEAD by default:** neither installed gpg emits it.
