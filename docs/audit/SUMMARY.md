# Audit: December 2026 — summary

Prompt OBK-A001, run 2026-12-11 on Nathan's Windows 10 laptop, branch `audit/claude` from main `dd271ca`. Documents only: no product code, test, CI or dependency was changed. Inputs: everything in `obelisk-inputs` (vision and rulings, saved 2026-12-11 notes), and AGENTS.md, CLAUDE.md and docs/DECISIONS.md from PR #46.

## Where Obelisk stands

The core promise holds where it was tested. Six release targets build with CGO off. The full suite passes on both catalog engines with the known-failure gate (SQLite 1,068 pass, 0 fail, 41 skip; catalog.json 1,090 pass, 0 fail, 19 skip). Public, private and spanned packages made by the shipping pipeline restore by hand from RESTORE.txt with Windows tar, par2 and gpg, byte for byte, and par2 repairs a damaged block. Every open PR's tests pass here; one PR (#67) fails a vet check for a missing build tag.

The weak points are what the app *credits* rather than what it *writes*: a "verified" read-back that can come from the cache, a publish that is not made durable before the catalog records it, keys used before they are proven on main, and package names that clash on Windows. Releases are unsigned, the Docker image runs as root on an out-of-support base, and agents are told to merge with no review required.

## Read in this order

1. **KEY_ISSUES.md** — eight issues to fix before planning, each with a one-prompt fix. None was fixed.
2. **QUESTIONS.md** — every decision for Nathan, with options and a recommendation (sections A–L, and J1: Nathan's whole-machine backup item).
3. **CALL_BRIEF.md** — the same, written to be heard.
4. **PRS.md** — all 26 PRs: 10 merge, 2 merge after a CI re-run, 1 merge after #69 (retargeted by hand), 6 fix, 6 hold, 1 close (#64).

Evidence: FEATURES.md and SURFACES.md (step 1); STEP2_RESULTS.md and DEFERRED.md (step 2); RESTORE_DRILL.md (step 3); HAZARDS.md (step 4); DIAGNOSTICS.md (step 5); DEPENDENCIES.md (step 6); BEST_IN_CLASS.md (step 7). Added at Nathan's request: DATABASE.md (the catalog), COMPLIANCE.md and FEATURE_MAP.md (compliance mapping and the features it implies). Helper working notes: `_hazard-notes.md`, `_pr-notes.md`; the final files supersede them.

## The second opinion (step 9)

codex was not connected in this session (`claude mcp list`: "Pending approval"). As Nathan asked, the second opinion came from **a fresh Claude subagent that had not seen the audit work**, given the exact instruction from the prompt. It checked FEATURES, HAZARDS, DIAGNOSTICS, DEPENDENCIES and PRS against the repository. Each point it raised is logged in the matching file under "Second review (step 9)", marked "Raised by: independent Claude subagent (step 9)", with the lead auditor's response; every point marked agreed was re-checked at the cited lines. It is a second Claude, not a second tool: the vision's "review by the other tool" (§10) is not met by this audit.

## Rulings Nathan gave during the audit

- Wording rules apply only where words can mislead a user (UI, CLI, job messages), never repo-wide; docs may quote a phrase. Given in chat on 2026-12-11; not yet in the rulings file. Applied to HAZARDS.md hazard 15, KEY_ISSUES.md and QUESTIONS.md I; two existing checks with a wider scope are flagged, not changed.

## What could not be proven here

One internal disk, no external, optical or tape drive, no Docker, no Linux or Mac. Every drill and test that needs them is in DEFERRED.md with the command to run it. **A skipped test is not a passed test.**

## Housekeeping

Commits use Nathan's GitHub no-reply address as the author, passed per command; no git config was changed. Test temp files are in `%USERPROFILE%\obelisk-test-tmp2`. Nothing was merged, tagged or pushed to main.
