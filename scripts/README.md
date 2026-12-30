# Beads Scripts

Utility scripts for maintaining the beads project.

## ci/

Repository-owned CI command wrappers. These scripts are the source of truth for
the target CI tiers; Make targets are aliases for local discoverability.

```bash
make ci-pr-core
make ci-pr-policy
make ci-pr-lint
make ci-package-mcp
make ci-package-npm
```

Each wrapper auto-detects the repository root, sources `.buildflags` when it
invokes Go in the default build mode, and records per-command timing through
`scripts/ci/lib/timing.sh`.

Broad Go test wrappers also source `scripts/ci/lib/test-env.sh`, which creates a
temporary HOME/XDG/Dolt root, isolates Git global/system config, clears runtime
Beads/Dolt environment variables, and sets `BEADS_TEST_SKIP=dolt` before tests
run. This keeps local `make test` and `make ci-pr-core` results comparable to
the fast PR-core contract even on shared agent hosts. Set
`BEADS_TEST_ENV_RUN_DOLT=1` only when intentionally running the Dolt-dependent
tests through these broad wrappers, or `BEADS_TEST_ENV_DISABLE=1` when debugging
against your real local configuration.

The broad Go wrappers also cap package and test parallelism to `4` by default
(`GO_TEST_PKG_PARALLEL` and `GO_TEST_PARALLEL`). This avoids turning high-core
shared hosts into a different test topology than GitHub Actions.

`make ci-pr-policy` includes `scripts/check-testing-short.sh`, which enforces
that `testing.Short()` is only used for runtime, stress, or large-fixture skips.
Use build tags, environment checks, or named wrappers for integration/e2e/API
boundaries.

Package gate wrappers validate publishable/package-adjacent surfaces:

- `make ci-package-mcp` builds or consumes a `bd` binary, puts it on `PATH` as
  `bd`, then runs locked MCP package `uv sync`, Ruff, mypy, pytest, and build
  checks.
- `make ci-package-npm` builds or consumes the native binary expected by
  `npm-package/bin/bd`, runs the npm package test suite, and checks
  `npm pack --dry-run`.

Set `BEADS_TEST_BD_BINARY=/path/to/bd` for MCP and npm package gates to reuse a
prebuilt candidate binary instead of rebuilding it inside the wrapper.

## pr-preflight.sh

Read-only PR safety check for agents and maintainers.

```bash
# Before implementing or opening a related PR
./scripts/pr-preflight.sh --search "topic keywords" --repo gastownhall/beads

# Before changing, closing, or merging an existing PR
./scripts/pr-preflight.sh 123 --repo gastownhall/beads
```

It reports contributor/fork status, draft/review/merge/check state, risky diff
signals such as `.beads/` changes or missing tests, and the required
contributor-protection next steps. It does not replace code review or local
validation.

Base-branch health is supplemented by a warn-only PR-gate sample: the last 60
completed `pull_request`-event runs, grouped per workflow. A single workflow
whose decisive runs (>= 5, across >= 3 distinct head branches) are all
failure-class is reported as a broken PR gate — the case where a job that
exists only in the PR workflow is red for every PR while the base branch shows
green. This detector never blocks (deliberately: automation classifies
unrecognized `[block]` lines as genuine merge blockers and would park merge
lanes on a false positive); it is skipped entirely while the base branch is
red.

## gh-body-lint

Lint Markdown files before posting them with `gh ... --body-file`.

```bash
./scripts/gh-body-lint body.md
./scripts/gh-body-lint --fix body.md
```

The lint catches literal `\n` sequences, which render poorly on GitHub, and
`GH#123` references, which do not auto-link like `#123` or `owner/repo#123`.

## sign-windows.sh

Signs Windows executables with an Authenticode certificate using osslsigncode.

### Usage

```bash
# Sign a Windows executable
./scripts/sign-windows.sh path/to/bd.exe

# Environment variables required for signing:
export WINDOWS_SIGNING_CERT_PFX_BASE64="<base64-encoded-pfx>"
export WINDOWS_SIGNING_CERT_PASSWORD="<certificate-password>"
```

### What It Does

This script is called automatically by GoReleaser during the release process:

1. **Decodes** the PFX certificate from base64
2. **Signs** the Windows executable using osslsigncode
3. **Timestamps** the signature using DigiCert's RFC3161 server
4. **Replaces** the original binary with the signed version
5. **Verifies** the signature was applied correctly

### Prerequisites

- `osslsigncode` installed (`apt install osslsigncode` or `brew install osslsigncode`)
- EV code signing certificate exported as PFX file
- GitHub secrets configured:
  - `WINDOWS_SIGNING_CERT_PFX_BASE64` - base64-encoded PFX file
  - `WINDOWS_SIGNING_CERT_PASSWORD` - certificate password

### Graceful Degradation

If the signing secrets are not configured:
- The script prints a warning and exits successfully
- GoReleaser continues without signing
- The release proceeds with unsigned Windows binaries

This allows releases to work before a certificate is acquired.

### Why This Script Exists

Windows code signing helps reduce antivirus false positives that affect Go binaries.
Kaspersky and other AV software commonly flag unsigned Go executables as potentially
malicious due to heuristic detection. See `docs/reference/antivirus.md` for details.

---

## Future Scripts

Additional maintenance scripts may be added here as needed.
