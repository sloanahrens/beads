# CI Test Surface

Last reviewed: 2026-12-02

Freshness source: `Makefile`, `scripts/test.sh`, `.buildflags`, `.test-skip`,
`.github/workflows/*.yml`, and the `//go:build` lines of the test files.

What the repository can validate, the command for each surface, and which
workflow runs it. The tier policy is [`CI_CLEANUP_PLAN.md`](CI_CLEANUP_PLAN.md).
The GitHub workflows are upstream's; this fork's landing gate is `make gate`
([forgejo-gate.md](forgejo-gate.md)). Counts of packages, files and tests are
left out on purpose: they go stale in a week (`go list ./...` and `git grep`
give today's).

## Local commands

| Command | Does |
|---|---|
| `make test` | `TEST_COVER=1 ./scripts/test.sh`: sources `.buildflags`, applies the `-skip` regex built from `.test-skip` (comments only today), `go test ./...` with a 25m per-package timeout (`TEST_TIMEOUT`); `BEADS_TEST_SHARED_SERVER=1` starts one shared Dolt test server |
| `make test-integration` | Integration-tagged tests |
| `make test-icu-path` | Opt-in ICU regex path (`make test-full-cgo` is a deprecated alias) |
| `make test-regression` | `tests/regression/...` against the baseline release |
| `make test-upgrade` | `scripts/upgrade-smoke-test.sh`, see [RELEASE-STABILITY-GATE.md](RELEASE-STABILITY-GATE.md) |
| `make test-cross-version` | `scripts/cross-version-smoke-test.sh`: data written by older releases stays readable |
| `make test-migration` | `scripts/migration-test/run.sh`: migration fidelity across storage eras |
| `make bench`, `make bench-quick` | Dolt benchmarks (manual only; no workflow runs them) |
| `make fmt-check`, `make check-docs` | gofmt; CLI-doc flag freshness |

`make test` is not what PR CI runs: `scripts/ci/pr-core.sh` calls `go test
-race -short -skip '^TestEmbedded'` directly. `-short` is part of that
contract, which is why [`testing.Short()` is allowlisted](CI_CLEANUP_PLAN.md).

## Build tags

`.buildflags` defaults `CGO_ENABLED=1` and adds `gms_pure_go`; that is the
shipped path. Test files select modes with `//go:build`: `cgo` (the bulk),
`cgo && integration`, `integration`, `!cgo`, `regression`, `e2e` and a few
platform constraints. Only some modes have a routine gate: the focused
CGO-disabled `cmd/bd` job covers part of `!cgo`, and `e2e` has none.

## Embedded Dolt

Gone from the code (be-xu2.2), still present in CI wiring: see
[CI_CLEANUP_PLAN.md](CI_CLEANUP_PLAN.md). The core job's `-skip '^TestEmbedded'`
matches nothing today.

## Workflows

| Workflow | Runs |
|---|---|
| `pr.yml`, `pr-risk.yml` | PR and merge-queue baseline and risk jobs, each ending in a `CI Gate / Required` aggregate |
| `main.yml` | Push to `main`: baseline again, macOS short, Windows smoke (build, `version`, `help`), proxied Dolt, Linux no-short integration shards |
| `regression.yml` | Push to `main`, PRs, manual; on PRs only with the `run-regression` label or risky paths |
| `cross-version-smoke.yml` | PRs and manual: latest 5 releases; tag pushes: latest 30 |
| `migration-test.yml` | PRs (docs-only paths ignored), tags, manual: the migration harness |
| `nightly.yml`, `ci-measurements.yml` | Daily `go test -race -tags=integration,gms_pure_go ./...` with `BEADS_TEST_SKIP=dolt` and a 30% coverage floor; one measured suite per manual dispatch |
| `nix-build.yml` | `nix build .#default` on PRs and pushes touching Nix or Go module files |
| `release.yml`, `test-pypi.yml` | Package gates, GoReleaser and native macOS builds, attestations, PyPI and npm publishing; TestPyPI by hand |
| `docs-mintlify.yml`, `docs-autofix.yml`, `deploy-pages-redirect.yml` | Docs site checks; the autofix patches stale generated CLI docs on PRs; the legacy Pages redirect |
| `update-flake-lock.yml`, `update-vendor-hash.yml` | Weekly `flake.lock` PR; vendor-hash fix on Dependabot Go bumps |

## Known gaps

- Windows has no Go test run, only the smoke build.
- Docker-backed Dolt integration suites run in the PR risk tier but are skipped
  by the nightly sweep (`BEADS_TEST_SKIP=dolt`).
- The MCP and npm packages run their own tests in the package gates only when
  package, release, workflow or wrapper paths change.
- No benchmark artifact is captured anywhere.
