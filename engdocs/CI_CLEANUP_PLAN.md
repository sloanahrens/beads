# CI Tier Policy

Last reviewed: 2026-12-02

Freshness source: `engdocs/CI_TEST_SURFACE_AUDIT.md`, `.github/workflows/*.yml`,
`.buildflags`, `.golangci.yml`, `scripts/ci/pr-lint.sh`, `Makefile`, package test
manifests, and maintainer decision review.

The policy behind the GitHub Actions workflows in `.github/workflows/`. **This
fork does not run them**: its landing gate is Forgejo's `make gate` (lint, then
unit tests; see [forgejo-gate.md](forgejo-gate.md)). The workflows stay in the
tree because they are upstream's and the wrappers they call are shared. The
inventory of what runs where is in
[`CI_TEST_SURFACE_AUDIT.md`](CI_TEST_SURFACE_AUDIT.md); the required-check
design is in [`CI_REQUIRED_CHECK_TOPOLOGY.md`](CI_REQUIRED_CHECK_TOPOLOGY.md).

## Principles

- Every important tier is reproducible through a repository-owned command.
- PR checks are fast, required and Linux-only unless risk justifies more.
- Expensive platform and integration coverage runs on `main`, on a schedule or
  on manual dispatch, after its wall-clock cost is measured.
- Release jobs re-run release-critical checks themselves, whatever `main` did.
- `.test-skip` is a local human optimization and never part of CI. Codecov
  upload success never blocks a PR or `main`. `pull_request_target` is not
  broadened for package validation.

## Tiers and where they live

| Tier | Workflow | Required | What it runs |
|---|---|---|---|
| PR core | `pr.yml` | yes | `scripts/ci/pr-core.sh`: `go test -race -short -skip '^TestEmbedded' ./...` |
| PR policy | `pr.yml` | yes | `scripts/ci/pr-policy.sh` (below) |
| PR lint | `pr.yml` | yes | `scripts/ci/pr-lint.sh` (see [LINTING.md](LINTING.md)) |
| PR risk | `pr-risk.yml`, `regression.yml` | when applicable | Proxied and server Dolt suites, Nix; a detector job reports not-applicable as success. Regression runs on the `run-regression` label. |
| Main | `main.yml` | branch health | The PR checks again, Linux no-short integration (6 package shards and 8 `cmd/bd` shards), proxied suites, macOS short tests, Windows smoke (build, `version`, `help`) |
| Scheduled | `nightly.yml`, `ci-measurements.yml` | no, failures need triage | Full suite; one measured suite per manual dispatch |
| Release | `release.yml` | before publish | MCP and npm package gates, then GoReleaser and publishing |

Each of `pr.yml` and `pr-risk.yml` ends in an aggregate `CI Gate / Required`
job (`.github/scripts/ci-gate.sh`) so branch protection names one check per
workflow. A merge-queue run counts as a PR run: Linux only.

## Wrapper conventions

Scripts under `scripts/ci/` are the source of truth; Make targets (`ci-pr-core`,
`ci-pr-policy`, `ci-pr-lint`, `ci-package-mcp`, `ci-package-npm`,
`ci-complexity*`) only alias them. A wrapper finds the repository root from its
own path, sources `.buildflags` (so `gms_pure_go` stays the default shipped
path) unless it tests a special mode such as no-CGO, never needs a clean
worktree, removes its temporary files, and times its commands with
`scripts/ci/lib/timing.sh`. Reporting tools such as `gotestsum` (pinned) and
JUnit stay in the workflow layer.

`pr-policy.sh` runs: build-tag policy, `go install` guidance, version
consistency, doc flags and doc freshness (against a bd built for the check),
the `testing.Short()` allowlist, the workapi frontend boundary, and a guard
against `.beads/issues.jsonl` changes.

## Build artifact stage

The `Build Artifacts` job runs the policy and lint wrappers, builds the Linux
`bd-linux-gms-pure` binary, and uploads it with `SHA256SUMS` and a build
manifest as a run-scoped artifact. Downstream jobs verify the checksum and pass
the binary to subprocess tests through `BEADS_TEST_BD_BINARY` instead of
rebuilding. Linux artifacts are not shared with macOS or Windows jobs, and an
artifact from an untrusted PR is never used in a privileged release workflow.

## `testing.Short()`

`-short` may skip only runtime, stress and large-fixture tests. Integration,
e2e, Docker and external-dependency boundaries use build tags, environment
checks or named wrappers. `scripts/check-testing-short.sh` enforces an
allowlist of test names (`make check-testing-short`, part of policy).

## Package and release gates

`scripts/ci/package-mcp.sh` (uv sync, ruff, mypy, pytest, `uv build` in
`integrations/beads-mcp`) and `scripts/ci/package-npm.sh` (build the native
binary into `npm-package/bin/bd`, `npm install` with `CI=1`, `npm run
test:all`, `npm pack --dry-run`) run only when `detect-package-gates.sh` says
package, release, workflow or wrapper paths changed. Release jobs reuse both;
GoReleaser and publishing wait for them, and PyPI publishes the `dist/*` the MCP
gate built.

## Main-branch rules

A suite is promoted to every `main` push only when measured; the working target
is about 25 minutes wall clock in total, and slower suites stay scheduled until
sharded. Coverage is collected on `main` only, with no threshold. A `main`
failure is fixed forward or reverted promptly.

## Leftover embedded-Dolt wiring

`internal/storage/embeddeddolt` was deleted (`c542ebe3b`, be-xu2.2) and no
`TestEmbedded*` function remains in `cmd/bd`, but `pr-risk.yml`, `main.yml` and
`.github/scripts/` still carry embedded build and shard jobs, shard manifests
and `ci-embedded-tier.sh`. They reference paths that no longer exist, so treat
them as dead upstream wiring until a workflow cleanup removes them (not
verified: whether those jobs are skipped or red upstream).

## Deferred

Branch-protection rollout for the aggregate check names; whether no-CGO becomes
a full gate; coverage thresholds; the final sharding of macOS and integration jobs; a precompiled `cmd/bd` test binary; an npm lockfile.
