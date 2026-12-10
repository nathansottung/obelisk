# OBK-P001 handoff

## Asked

Set up the shared workflow and decision ledger on a branch from main. Open a PR for review. Nathan deferred the fix-plan import and asked that STATUS supply decisions in its place.

## Done

Moved the original rules verbatim into AGENTS.md, added the task workflow, set up the decision ledger and run log, and retired the old handoff. The ledger draws from ROADMAP.md, CONTRIBUTING.md, KNOWN_ISSUES.md and STATUS.md. Proposed items await rulings.

## Left

Commit the original fix plan and add its batch status and rulings once the file is available. Review the PR and wait for green Linux and Windows CI.

## Questions for Nathan

Please provide the original fix plan when it is available.

## Files changed

- `AGENTS.md`, `CLAUDE.md`
- `docs/DECISIONS.md`, `docs/RUNLOG.md`, `docs/STATUS.md`
- `docs/development/CODEX_HANDOFF.md`, `docs/handoff/TEMPLATE.md`, `docs/handoff/OBK-P001.md`

## Tests and results

- `go vet -mod=readonly ./...` passed.
- Destination-write integration checks are not run here; proven by CI. The cloud overlay root blocks valid runs of those checks.
- Prose lint passed on all eight changed files.
- SQLite and JSON test commands and known-failure gates exited 1. The gates reported 72 and 73 failures respectively. Both runs hit the overlay-root write refusal and stopped at a panic in the destination test's error-reporting path. Seven required tests did not run in each suite.
- This docs-only task did not require an app smoke test.

## Next prompt

OBK-P002, finish PR #45.

## Started

2026-12-09T21:09:48-05:00

## Completed

2026-12-09T21:16:14-05:00
