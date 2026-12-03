# Required Check Topology

How the GitHub Actions workflows keep branch protection pointed at stable
checks. This describes upstream's workflows; this fork's landing gate is
Forgejo's `make gate` ([forgejo-gate.md](forgejo-gate.md)). Branch-protection
and ruleset adoption of the aggregate checks is still pending, and the live job
list in `.github/workflows/*.yml` is authoritative for membership and display
names.

## Problem

Branch protection should require one stable gate per workflow while CI skips
expensive risk checks on low-risk pull requests. GitHub leaves a required check
pending when the whole workflow is skipped by path or branch filters, but a
skipped job inside a running workflow reports success. A required aggregate
that depends on other jobs must therefore run `always()`, or an upstream failure
would skip it. Any required check used with merge queue must run on
`merge_group`.

## Contract

- Require only the aggregate jobs, from unfiltered workflows:
  `PR / CI Gate / Required` (`pr.yml`) and `PR Risk / CI Gate / Required`
  (`pr-risk.yml`). There is one aggregate per workflow because an aggregate
  can only wait on jobs of its own workflow.
- Do not require leaf checks (`Lint`, `Test (...)`, `Detect CI tier`, the
  Dolt shards, `Test Nix Flake`, regression and
  cross-version jobs): they stay visible for diagnosis only.
- `pr.yml` and `pr-risk.yml` keep unfiltered `pull_request` (branches `main`)
  and `merge_group` triggers. No `paths`, `paths-ignore` or narrower branch
  filters; path and risk decisions live in detector jobs and job-level `if`.
- Other workflows are not required and must not become so directly:
  `regression.yml` and `cross-version-smoke.yml` do not run on `merge_group`;
  `nix-build.yml` has workflow-level `paths` filters;
  `update-vendor-hash.yml` runs on `pull_request_target` and mutates Dependabot
  branches. To make one of them matter for mergeability, move it behind a
  detector in a required workflow and teach the aggregate when a skip is
  acceptable.

## Aggregate gate

Each aggregate lists every job of its workflow in `needs`, runs
`if: always()`, and calls `.github/scripts/ci-gate.sh` with each job's result.
The script fails on `failure` or `cancelled`, accepts `skipped` only for jobs
named in `CI_GATE_SKIPPED_OK`, and treats everything else as success only when
it is `success`. The workflows set the skip list per event or tier: on
`merge_group` the PR-only `CHECK_NO_BEADS_CHANGES` may be skipped; in the risk
aggregate the Dolt jobs may be skipped when the detector did not call for them.

## Risk decisions at job level

```yaml
detect-risk:                         # always runs, outputs run_risk
risk-check:
  needs: detect-risk
  if: needs.detect-risk.outputs.run_risk == 'true'
ci-gate:
  needs: [detect-risk, risk-check]
  if: ${{ always() }}
```

The aggregate treats a skipped `risk-check` as success only when the detector
said it was not needed; if the detector wanted it and it skipped, failed or was
cancelled, the aggregate fails.
The detector (`detect-ci-tier`, with `.github/scripts/ci-embedded-tier.sh`)
runs the full risk matrix for `push`, `merge_group`, unavailable diff bounds
and risky paths, so docs-only PRs skip it without leaving the gate pending.
Its embedded-Dolt jobs are dead wiring: see
[CI_CLEANUP_PLAN.md](CI_CLEANUP_PLAN.md).

## Dolt storage shards

`test-server-storage-full` shards the server-mode storage tests.
`.github/scripts/server-storage-test-shard.sh` discovers top-level `Test*`
functions in `internal/storage/dolt/*_test.go` (not `TestConformance`, which has
its own job), places the heavy ones from
`.github/scripts/server-storage-test-shards.txt`, and hash-distributes the rest.
`fail-fast` is off, as in every other matrix here, so one slow shard does not
cancel its siblings.
