# Linting Policy

Last reviewed: 2026-12-02

Freshness source: `.golangci.yml`, `scripts/ci/pr-lint.sh`, `Makefile`,
`.github/workflows/pr.yml`, and `.github/workflows/main.yml`.

This document explains the required Go lint gate for this codebase.

## Current Status

Lint is a required gate with zero tolerated issues, pinned to golangci-lint
v2.10.1 and one `.golangci.yml`.

- **Here (Forgejo):** the landing gate runs `make gate`, whose first stage is
  `make ci-pr-lint` (see [forgejo-gate.md](forgejo-gate.md)). With
  `BD_LINT_NEW_FROM_MERGE_BASE` unset the wrapper sweeps the whole tree.
- **Upstream (GitHub Actions, not run in this fork):** `.github/workflows/pr.yml`
  scopes lint to the diff against the merge base (`only-new-issues`, and the
  wrapper with `BD_LINT_NEW_FROM_MERGE_BASE`); `.github/workflows/main.yml`
  sweeps the whole tree on every push to `main`.

Run the wrapper locally with:

```bash
make ci-pr-lint
```

A tree-wide sweep is stricter than a diff-scoped gate, so it can report
findings you did not introduce.

The wrapper runs:

- the gofmt check (`scripts/ci/fmt-check.sh`);
- golangci-lint with `.golangci.yml`, a five-minute timeout, the `gms_pure_go`
  build tag, and `--new-from-merge-base` when `BD_LINT_NEW_FROM_MERGE_BASE`
  names a ref; and
- a second non-CGO Windows cross-lint pass on the same scope, when the native
  host is not already that target.

## Policy

Treat new lint findings as defects to fix before merge. Do not add a tolerated
failing baseline, and do not configure CI with `--issues-exit-code=0`.

When a linter reports an intentional or false-positive pattern:

- Prefer a narrow `.golangci.yml` exclusion tied to a path, linter, and message.
- Use `//nolint:<linter>` only when the reason is local to a specific line and
  the comment explains why the warning is not actionable.
- Keep broad linter disables as a last resort.

The current configuration already encodes accepted exclusions for intentional
patterns such as deferred cleanup errors, controlled subprocess execution,
test-fixture file reads, and documented security false positives.

## Where it lives

The repository-owned wrapper is `scripts/ci/pr-lint.sh`, exposed as
`make ci-pr-lint`. See [`CI_CLEANUP_PLAN.md`](CI_CLEANUP_PLAN.md) for the CI
tier policy.
