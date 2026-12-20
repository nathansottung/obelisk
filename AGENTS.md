# Working rules for agents

These rules apply to every agent session in this repository.

## Files and drives

- Work only on the C: drive and in temp folders (test temp: `%USERPROFILE%\obelisk-test-tmp`;
  set `TMP` and `TEMP` to it for test runs). The write guard refuses folders that other
  users can change, which a folder made at the drive root is.
  Never touch a NAS, network share, mapped drive or external drive unless the
  owner says so.
- Never delete user data.
- Never `git checkout`, `git restore`, `git reset` or `git stash` files that have
  uncommitted changes. Commit work in progress first.

## Commits and PRs

- Write commit and PR messages in generic terms. Leave out private review IDs.
- The `Prompt: OBK-P###`, `Started`, `Committed` and `Tool` trailers are allowed. A prompt ID
  is not a review ID.

## Tests

- Write tests that fail first, then make them pass.
- Run the full suite on both catalog engines (the default, the catalog database,
  and `OBELISK_CATALOG_ENGINE=json`), plus the known-failure gate:
  `go test -json ./... > out.jsonl` then `node scripts/ci/go-known-failures.mjs out.jsonl`,
  run from the repo folder.
- Frozen fixtures of old catalog and app-backup formats (`testdata/frozen`) are never
  edited or rebuilt. A schema change adds a new frozen fixture made by the old code.
  Tests must not fake an old format by stripping fields from a new one.

## Flow for each change

1. Open a PR and wait for CI.
2. Have the change reviewed fresh.
3. Fix every High and Medium, and re-check each fix.
4. Leave the merge to the owner, who merges with a merge commit once CI is
   green and every High and Medium is fixed. Agents never merge, never tag and never push to main.
5. Post the Lows to issue #6.
6. Update `docs/STATUS.md`, and `docs/KNOWN_ISSUES.md` for a fix. Put the update in the
   same PR, or in a follow-up PR once the change has merged.

## Design

- Follow `docs/ROADMAP.md`.
- Keep the restore doctrine: what goes on the media must always be restorable by
  hand with `par2`, `gpg` and `tar`. `docs/CONTRIBUTING.md` lists it with the
  other house rules.

## Shared task workflow

The C: drive rule above applies to local runs. Cloud runs use the system temp
folder for tests and the existing checkout at `/workspace/obelisk`. Each cloud
task already has an isolated environment, so in cloud create a separate Git worktree
only when the user asks for one. Steps that use a prompt ID apply only to a task that
was given one.

1. Source `/workspace/.obelisk-dev/env.sh` in cloud, record Started with
   `TZ=America/New_York date -Iseconds`, and check Go, PAR2 and GnuPG.
2. Confirm the working directory, repository remote and branch. Read this
   file, the top block of [STATUS.md](docs/STATUS.md) and the newest handoff.
3. Use the prompt ID `OBK-P###` and branch from main as `obk-p###-<name>`.
4. Use the checks above for both catalog engines, with the known-failure gate.
   A cloud overlay root blocks destination-write integration tests. Record
   these in the handoff as “not run here; left to CI” and report any attempted
   runs accurately. Keep the write guard intact.
5. Update STATUS, add a RUNLOG row and write `docs/handoff/OBK-P###.md`.
   Record the completion time with the Eastern-time command. Use a generic
   commit subject and the `Prompt`, `Started`, `Committed` and `Tool` trailers.
6. Push only the task branch and open a PR against main. Record the branch,
   SHA, PR and check results in the final report. Then follow "Flow for each
   change" above; CI means GitHub's Linux and Windows jobs.

### Cloud validation

From the checkout after sourcing the environment script, run:

```sh
go vet -mod=readonly ./...
go test -mod=readonly -timeout 50m -json ./... > /tmp/out-db.jsonl
node scripts/ci/go-known-failures.mjs /tmp/out-db.jsonl
OBELISK_CATALOG_ENGINE=json go test -mod=readonly -timeout 50m -json ./... > /tmp/out-json.jsonl
node scripts/ci/go-known-failures.mjs /tmp/out-json.jsonl
```

Record both the test and gate results for each engine. When a task needs the app,
build it with `CGO_ENABLED=0 go build -mod=readonly -o /workspace/.obelisk-dev/obelisk .`.
Generate a temporary token with `export OBELISK_AUTH_TOKEN=$(openssl rand -hex 32)`.
Start the binary with `-listen 127.0.0.1:7821 -data /workspace/.obelisk-dev/data -init-config`.

Use the bearer token and `X-Requested-By: obelisk-ui` for HTTP checks.
Require HTTP 200 and JSON `ok: true` from `/api/health`, and verify that
`/api/media` lists the presets. Keep the token out of commits, logs, PRs and
handoffs. Stop the process before ending the task.
