# Key issues to fix before planning (step 11)

Issues serious enough to fix before the planning call builds on them: a false "verified", a copy that can vanish, a key that can be lost, a broken restore, or a security hole. Each has a proposed fix written as one small prompt. **None was fixed by this audit.**

Prompt IDs are placeholders (`OBK-P0xx`); Nathan assigns real ones. Each prompt follows the house format, so the time and SHA fields are left for the agent to fill from the clock and the repo. Every prompt carries the same rules, stated once here:

Wording follows Nathan's ruling of 2026-12-11: no blanket rules; wording rules apply only to UI, CLI and job messages, and docs may quote a phrase to explain a rule. No prompt below adds a phrase ban. Where a prompt changes a doc, it is because the doc says something false about the code.

> Rules for each prompt: branch from main as `obk-p0xx-<name>`; write the failing test first; run the full suite on both catalog engines with the known-failure gate; never merge, tag or push to main; C: drive and test temp folders only; open a PR and stop. Frozen fixtures are never edited.

## 1. "Verified" at write time reads the cache, not the medium

**Why it matters.** A drive that drops writes, or a fake-capacity stick, can be credited as a verified copy, the exact failure Obelisk exists to prevent (vision §2). Evidence: HAZARDS.md High 1 (`outfolder.go:277-299`, `destroot_stage.go:159-172`, `writer.go:519-521`). D02 says verification is credited only for bytes read from the medium.

> Prompt OBK-P0xx written {time}
> Insert into: obelisk · local · %USERPROFILE%\src\obelisk
>
> Repo check, then: stop crediting a copy as verified from the write-time read-back, which hashes the same open handle after Sync and so reads the OS cache. Record that read-back as "written, read back (cache)" and leave `VerifiedAt` unset until a read that bypasses the cache: reopen the file after close, with `FILE_FLAG_NO_BUFFERING` on Windows and `O_DIRECT` (or `posix_fadvise(DONTNEED)` after fsync) on Linux. Correct the comment at `mirror.go:66` and README.md:484 and :545 so they state what is actually read (an accuracy fix, not a wording rule). Test first: a write whose bytes change on the medium after the write-time hash must not end VERIFIED. Update RESTORE.txt only if its wording changes.
>
> Prompt completed {time} · obelisk · {branch} @ {sha}

## 2. A recorded copy can vanish after a power cut

**Why it matters.** The catalog commits the copy durably, but the publish rename that gives the file its name is not made durable on Unix, and Windows has no equivalent step (HAZARDS.md High 2: `deststage_unix.go:111-115`, `dirsync_windows.go`). After a power cut the catalog can claim a copy that is not on the medium.

> Prompt OBK-P0xx written {time}
> Insert into: obelisk · local · %USERPROFILE%\src\obelisk
>
> Repo check, then: make every publish durable before the catalog records it. On Unix, fsync the destination folder after the rename in `publishDestStage` (`deststage_unix.go`). On Windows, use `MoveFileExW` with `MOVEFILE_WRITE_THROUGH` for the publish, and flush the file before it. Keep the catalog commit after both. Test first with a seam that fails the folder sync: the job must not record the copy. Document in KNOWN_ISSUES.md that exFAT has no journal and a pulled drive can still lose the last file; list the real-drive pull test in the deferred checks.
>
> Prompt completed {time} · obelisk · {branch} @ {sha}

## 3. On main, encrypted builds use keys that have no offline copy

**Why it matters.** Lose the keystore drives and every package made since is unreadable. Doctrine §4: a key is ready only when it is in both keystores and typed back from an offline copy. Main makes and uses a new key in every encrypted build (`pipeline.go:1500-1508`). PR #45 fixes most of it but awaits two rulings (QUESTIONS.md A1, A2).

> Prompt OBK-P0xx written {time}
> Insert into: obelisk · local · %USERPROFILE%\src\obelisk (branch feat/key-ready, PR #45)
>
> Repo check, then: apply Nathan's rulings on QUESTIONS.md A1 and A2 to PR #45. If A1 is "two proven copies for the first key", require two typed-back proofs on different media before the first encrypted write, and change `docs/handbook/02-set-up-safely.md:62` from "at least one" to match. Resolve the conflict with PR #66 in `ci.yml`, `scripts/ci/go-known-failures.mjs` and its test by keeping both changes. Push the PR branch only; do not merge.
>
> Prompt completed {time} · obelisk · {branch} @ {sha}

Until #45 lands: do not encrypt real data with the beta builds (D70 already says to use copies).

## 4. Package names that clash on Windows

**Why it matters.** A TrueNAS source can hold `IMG_1.CR3` and `img_1.cr3`. Packaged together, an in-app restore on Windows stops partway, and a hand restore with Windows tar can overwrite one with the other (HAZARDS.md High 4, `tarpkg.go:196`, `:233-238`).

> Prompt OBK-P0xx written {time}
> Insert into: obelisk · local · %USERPROFILE%\src\obelisk
>
> Repo check, then: refuse to build a package whose members include two names that are equal when compared case-insensitively (Unicode simple folding), or a name Windows cannot create (reserved names such as CON, NUL, COM1; trailing dot or space; `<>:"|?*`). Name every clashing pair in the error, and offer to put each in its own package. Reuse the checks in `classify.go:259-278`. Test first with a source holding `A.txt` and `a.txt`, and one holding `CON.txt`.
>
> Prompt completed {time} · obelisk · {branch} @ {sha}

## 5. Releases are unsigned, and the downloadable ones predate the safety work

**Why it matters.** A tampered download cannot be detected; the checksum file sits beside the files it covers. The two public pre-releases (v0.9.0, v0.9.1) predate the November safety fixes (HAZARDS.md High 5, BEST_IN_CLASS.md item 9). Doctrine §4 says releases are signed by the workflow.

> Prompt OBK-P0xx written {time}
> Insert into: obelisk · local · %USERPROFILE%\src\obelisk
>
> Repo check, then: add keyless signing to `.github/workflows/release.yml` with GitHub artifact attestations (`actions/attest-build-provenance`, pinned by SHA), covering every release archive and `SHA-256SUMS.txt`, with `id-token: write` and `attestations: write` only on that job. Add a "Check a download" section to the README with the `gh attestation verify` command. Do not tag or publish. Separately, draft (do not post) a one-line note for the v0.9.0 and v0.9.1 release pages saying they are superseded and unsigned, for Nathan to post.
>
> Prompt completed {time} · obelisk · {branch} @ {sha}

## 6. A passphrase is served on a GET without `no-store`

**Why it matters.** The key QR route returns the passphrase as an image on a GET, which a browser may keep in its cache on disk (`main.go:2574-2588`, HAZARDS.md "Added by the lead auditor"). PR #45 removes the route; until then main has it.

> Prompt OBK-P0xx written {time}
> Insert into: obelisk · local · %USERPROFILE%\src\obelisk
>
> Repo check, then: if PR #45 is not merged, set `Cache-Control: no-store` on `GET /api/keys/{ref}/qr.png` and on `POST /api/keys`, and add a test that both carry it. If #45 is merged, add a test that no route returns a passphrase, and close this prompt.
>
> Prompt completed {time} · obelisk · {branch} @ {sha}

## 7. Docker: root, `:latest`, an out-of-support base image

**Why it matters.** Anyone running the container on a NAS today runs it as root on Alpine 3.20 (out of support, gnupg 2.4.9, par2 0.8.1), pulled by `:latest` (HAZARDS.md High 7, DEPENDENCIES.md). The vision asks for a pinned version and a real health check (§3).

> Prompt OBK-P0xx written {time}
> Insert into: obelisk · local · %USERPROFILE%\src\obelisk
>
> Repo check, then: in the Dockerfile, move to a supported Alpine pinned by digest, add a non-root `USER` with a fixed UID, and fix the comment that says /data holds catalog.json. In docker-compose.yml, replace `:latest` with a version tag and make the `:ro` source mount an actual example line. Make `/api/health` report whether the catalog opens for writing and whether tar, gpg and par2 are found, and point the image's HEALTHCHECK at it with the token. Add a CI job that builds the image and checks the health endpoint. Do not push an image.
>
> Prompt completed {time} · obelisk · {branch} @ {sha}

## 8. Agents are told to merge, and GitHub requires no review

**Why it matters.** 26 PRs are open with no review, and the written instruction to merge on green CI is still in main's CLAUDE.md (HAZARDS.md High 6). One unreviewed merge could carry PR #64's source-removal flow or a wrong ruling into main.

> Prompt OBK-P0xx written {time}
> Insert into: obelisk · local · %USERPROFILE%\src\obelisk
>
> Repo check, then: in CLAUDE.md (and AGENTS.md if PR #46 is merged), replace "When CI is green, merge with a merge commit" with "Nathan merges on green CI; agents never merge, tag or push to main." Docs only. Separately, tell Nathan the one setting to change himself: branch protection on main, "Require a pull request before merging", 1 approval.
>
> Prompt completed {time} · obelisk · {branch} @ {sha}

## Not key issues, but quick

- **Structure Exports say "Safe to email or print" and list private file names** (`exports.go:31`, no private handling in exports.go; UI at `ui/index.html:1550`). Raised in step 9. Fix prompt, one line: "Repo check, then: drop 'Safe to email' from the Structure Export header and the Exports screen, and when an archive has private packages, warn before export that the file lists every name the media hide; test first." Decision on what exports may hold: QUESTIONS.md K2.

- **Prose lint scope vs the Dec 11 wording ruling:** `scripts/prose-lint` scans README.md and the handbook (docs, which the ruling exempts) and does not scan CLI or job messages (which it covers). `TestREADME_DeleteGateClaimIsAccurate` bans four phrases in one README section. Flagged in HAZARDS.md hazard 15; the enforcement choice is QUESTIONS.md section I. Not changed.

- PR #67 fails CI on Windows `go vet -tags guionly`: its new test file lacks `//go:build !guionly` (PRS.md).
- The spanned RESTORE.txt says "SPANNED across 3 media" and then "tape-4-of-4"; PR #65 fixes the count.
