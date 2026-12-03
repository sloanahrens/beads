# Release Stability Gate

A release MUST NOT ship until the upgrade smoke tests pass. They guard against
silent upgrade regressions: a mode flip, a cleared role, a missing config.
The person cutting the release checks the gate (see
[RELEASING.md](../RELEASING.md)); a failure blocks the release until the bug
is fixed or the breaking change is documented with migration steps.

## Running it

```bash
make test-upgrade                                    # builds bd, then runs the script
./scripts/upgrade-smoke-test.sh v0.62.0              # a specific starting version
SMOKE_VERSIONS="v0.62.0 v0.61.0" ./scripts/upgrade-smoke-test.sh   # several
```

With no version the script takes the latest release tag before the current
version (N-1). A release also runs the one before it (N-2) through
`SMOKE_VERSIONS`. It downloads that binary once (cached in `~/.cache/beads-regression/`),
creates an isolated workspace per scenario, initialises it with the old binary,
upgrades with the candidate (`CANDIDATE_BIN`, default the worktree build) and
verifies the result.

## Scenarios

1. Embedded maintainer: init, create issues, upgrade; data and role survive and
   `bd doctor quick` passes.
2. Contributor: `bd init --contributor`, upgrade; the role is preserved.
3. Mode preservation: an embedded init never becomes shared-server.
4. Non-interactive init sets `beads.role`.
5. Mutation: `bd update` after the upgrade persists. Skipped when the old binary
   could not write issues at all (an old init bug, not a regression).
6. Dependency blocker paths: ready, blocked and close still work on
   dependencies migrated by the upgrade.

Every scenario also checks that the upgrade prints no unexpected warning or
error. The scenario list in the script is authoritative.

## Release checklist

Besides the smoke tests, a release needs breaking changes in `CHANGELOG.md`
with migration steps, recovery steps when config or schema migrates, and a
passing `make test-regression` (baseline versus candidate binary).
