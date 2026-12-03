# Release Process for Beads

This document describes the complete release process for beads, including GitHub releases, Homebrew, PyPI (MCP server), and npm packages.

## Table of Contents

- [Overview](#overview)
- [Prerequisites](#prerequisites)
- [Release Checklist](#release-checklist)
- [1. Prepare Release](#1-prepare-release)
- [2. GitHub Release](#2-github-release)
- [3. Homebrew Update](#3-homebrew-update)
- [4. PyPI Release (MCP Server)](#4-pypi-release-mcp-server)
- [5. npm Package Release](#5-npm-package-release)
- [6. Verify Release](#6-verify-release)
- [Prerelease / Release Candidate (RC) Workflow](#prerelease--release-candidate-rc-workflow)
- [Hotfix Releases](#hotfix-releases)
- [Rollback Procedure](#rollback-procedure)

## Overview

A beads release involves multiple distribution channels:

1. **GitHub Release** - Binary downloads for all platforms
2. **Homebrew** - macOS/Linux package manager
3. **PyPI** - Python MCP server (`beads-mcp`)
4. **npm** - Node.js package for Claude Code for Web (`@beads/bd`)

### The Easy Way (Recommended)

`./scripts/release.sh 0.22.0` is a gateway to the `beads-release` molecule (formula `.beads/formulas/beads-release.formula.toml`; `bd formula show beads-release`). It creates the release wisp and prints how to run it; `--dry-run` previews. The molecule covers preflight, the version bumps, the git push, a CI gate, verification of the GitHub, npm and PyPI releases, and the local install. You can also create it directly: `bd mol wisp beads-release --var version=X.Y.Z`. The rest of this document is the manual, step-by-step process, useful for understanding what the molecule does and for hotfixes, rollbacks and manual PyPI or npm publishes.

## Prerequisites

### Required Tools

- `git` with push access to gastownhall/beads
- `goreleaser` for building binaries
- `npm` with authentication (for npm releases)
- `python3` and `twine` (for PyPI releases)
- `gh` CLI (GitHub CLI, optional but recommended)

### Required Access

- GitHub: Write access to repository and ability to create releases
- GitHub: Ability to create protected `v*` release tags. The repository should
  restrict `refs/tags/v*` creation, updates, and deletion to trusted release
  maintainers.
- PyPI: Maintainer access to `beads-mcp` package
- npm: Member of `@beads` organization

### Verify Setup

```bash
# Check git
git remote -v  # Should show gastownhall/beads

# Check goreleaser
goreleaser --version

# Check GitHub CLI (optional)
gh auth status

# Check npm
npm whoami  # Should show your npm username

# Check Python/twine (for MCP releases)
python3 --version
twine --version
```

## Release Checklist

Before starting a release:

- [ ] All tests passing (`go test ./...`)
- [ ] npm package tests passing (`cd npm-package && npm run test:all`)
- [ ] **Upgrade smoke tests pass** (`make test-upgrade`) — see [Release Stability Gate](engdocs/RELEASE-STABILITY-GATE.md)
- [ ] **Regression tests pass** (`make test-regression`)
- [ ] **CHANGELOG.md updated with release notes** (see format below)
- [ ] **Breaking changes documented** with migration steps and recovery instructions
- [ ] No uncommitted changes
- [ ] On `main` branch and up to date with origin

## 1. Prepare Release

### Update CHANGELOG.md

**IMPORTANT: Do this FIRST, before bumping versions.**

Add release notes to CHANGELOG.md:

```markdown
## [0.22.0] - 2025-11-04

### Added
- New feature X
- New command Y

### Changed
- Improved performance of Z

### Fixed
- Bug in component A

### Breaking Changes
- Changed behavior of B (migration guide)
```

Commit the CHANGELOG changes:

```bash
git add CHANGELOG.md
git commit -m "docs: Add CHANGELOG entry for v0.22.0"
git push origin main
```

### Update Version and Create Release Tag

`scripts/bump-version.sh` is deprecated and exits with an error. Use `scripts/update-versions.sh`, which updates every version file and runs no git commands:

```bash
./scripts/update-versions.sh 0.22.0   # bump every version file
./scripts/check-versions.sh           # verify they agree
```

It updates `cmd/bd/version.go`, the plugin metadata, `integrations/beads-mcp/*` (and `uv.lock` when it can), `npm-package/package.json`, `README.md` and `default.nix`; read the script for the full list.

Commit, tag and push yourself:

```bash
git add -A && git commit -m "chore: release v0.22.0"
git tag -a v0.22.0 -m "Release v0.22.0"
git push origin main
git push origin v0.22.0
```

Pushing the tag triggers GitHub Actions to build the release artifacts. The release workflow is intentionally gated to `refs/tags/v*`: a manual dispatch from a branch skips the publishing jobs, and manual reruns must select the release tag.

The tag workflow re-runs release-critical package gates before publishing:

- `make ci-package-mcp` builds and validates the MCP package, then the PyPI job publishes the validated `dist/*` artifact from that gate.
- `make ci-package-npm` validates the npm wrapper package before npm publish.

The npm publish job also waits for the macOS release assets, because the npm `postinstall` script downloads platform-specific archives from the GitHub release.

## 2. GitHub Release

### Using GoReleaser (Recommended)

GoReleaser automates binary building and GitHub release creation:

```bash
# Clean any previous builds
rm -rf dist/

# Create release (requires GITHUB_TOKEN)
export GITHUB_TOKEN="your-github-token"
goreleaser release --clean

# Or use gh CLI for token
gh auth token | goreleaser release --clean
```

This will:
- Build binaries for all platforms (macOS, Linux, Windows - amd64/arm64)
- Create checksums
- Generate release notes from CHANGELOG.md
- Upload everything to GitHub releases
- Mark as latest release

### Manual Release (Alternative)

If goreleaser does not work, build the binaries yourself (`make build` per platform; darwin builds come from the macOS CI job) and upload them with `gh release create v0.22.0 --title "v0.22.0" dist/*`, with archives named `beads_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows) and a `checksums.txt`.

### Verify GitHub Release

1. Visit https://github.com/gastownhall/beads/releases
2. Verify v0.22.0 is marked as "Latest"
3. Check all platform binaries are present:
   - `beads_0.22.0_darwin_amd64.tar.gz`
   - `beads_0.22.0_darwin_arm64.tar.gz`
   - `beads_0.22.0_linux_amd64.tar.gz`
   - `beads_0.22.0_linux_arm64.tar.gz`
   - `beads_0.22.0_windows_amd64.zip`
   - `checksums.txt`

## 3. Homebrew Update

Homebrew uses the `beads` formula in homebrew-core. Do not publish or revive
the old `bd` formula in `gastownhall/homebrew-beads`; having two independently
updated Homebrew formulas causes version drift and installs the wrong binary for
some users.

Updates to the supported Homebrew formula are handled through Homebrew core
after GitHub Release artifacts are available.

### Verify Homebrew

After the GitHub Release is published, verify the Homebrew package:

```bash
# Update Homebrew
brew update

# Install/upgrade
brew upgrade beads  # or: brew install beads

# Verify
bd version  # Should show 0.22.0
```

## 4. PyPI Release (MCP Server)

The MCP server is a Python package published separately to PyPI.

### Prerequisites

```bash
# Install build tools
pip install build twine

# Verify PyPI credentials
cat ~/.pypirc  # Should have token or credentials
```

### Build and Publish

```bash
# Navigate to MCP server directory
cd integrations/mcp/server

# Verify version was updated
cat pyproject.toml | grep version

# Clean old builds
rm -rf dist/ build/ *.egg-info

# Build package
python -m build

# Verify contents
tar -tzf dist/beads-mcp-0.22.0.tar.gz

# Upload to PyPI (test first)
twine upload --repository testpypi dist/*

# Verify on test PyPI
pip install --index-url https://test.pypi.org/simple/ beads-mcp==0.22.0

# Upload to production PyPI
twine upload dist/*
```

### Verify PyPI Release

```bash
# Check package page
open https://pypi.org/project/beads-mcp/

# Install and test
pip install beads-mcp==0.22.0
python -m beads_mcp --version
```

## 5. Plugin Marketplace Update

Update the plugin marketplace metadata files:

```bash
# Update .claude-plugin/marketplace.json
# Change version to match current release
vim .claude-plugin/marketplace.json

# Update plugins/beads/.claude-plugin/plugin.json if needed
vim plugins/beads/.claude-plugin/plugin.json

# Update plugins/beads/.codex-plugin/plugin.json if needed
vim plugins/beads/.codex-plugin/plugin.json

# Commit changes
git add .claude-plugin/ plugins/beads/.claude-plugin/ plugins/beads/.codex-plugin/
git commit -m "chore: Update plugin marketplaces to v0.22.0"
```

**Note:** These files define how beads appears in Claude Code and Codex plugin marketplaces. Version should match the release version.

### Documentation Site (Mintlify)

The published docs are the Mintlify site rooted at `docs/`, deployed from
main via the Mintlify GitHub integration — no release-time docs snapshot is
needed. The site documents the current release line only (see
engdocs/decisions/2026-07-10-mintlify-docs-overhaul.md). Day to day, the
generated CLI reference is kept fresh by `scripts/generate-cli-docs.sh` and
its PR drift gate, not by the release process.

**But the release pin IS a release-time step.** `docs/cli-docs.pin` names
the release tag the docs corpus is generated from and validated against
(engdocs/decisions/2026-07-17-docs-release-pin.md); it lags `main` between
releases by design, so any command or flag added on `main` since the last
bump is invisible to `scripts/check-doc-flags.sh` Check 4 ("covers all live
top-level CLI commands" passes vacuously for it, e.g. wy-gx5rj for `bd
sync`). Bump it as part of THIS release, not a follow-up:

```bash
# After tagging (see "Update Version and Create Release Tag" above):
echo "v0.22.0" > docs/cli-docs.pin
./scripts/generate-cli-docs.sh
git add docs/cli-docs.pin docs/CLI_REFERENCE.md docs/cli-reference docs/docs.json
git commit -m "docs: bump CLI docs pin to v0.22.0"
git push origin main
```

Skipping this step doesn't fail fast — Check 4 stays green (it validates
against the *old* pin) until the next bump, at which point every command
added across the skipped releases shows up at once as a pile of "missing
from docs/CLI_REFERENCE.md" failures with no obvious release to blame.

## 6. npm Package Release

The npm package wraps the native binary for Node.js environments.

### Prerequisites

```bash
# Verify npm authentication
npm whoami  # Should show your username

# Verify you're in @beads org
npm org ls beads
```

### Update and Test

```bash
# Navigate to npm package
cd npm-package

# Version should already be updated by update-versions.sh
cat package.json | grep version

# Run all tests
npm run test:all

# Should see:
# ✅ All unit tests passed
# ✅ All integration tests passed
```

### Test Installation Locally

```bash
# Pack the package
npm pack

# Install globally from tarball
npm install -g ./beads-bd-0.22.0.tgz

# Verify binary downloads correctly
bd version  # Should show 0.22.0

# Test in a project
mkdir /tmp/test-npm-bd
cd /tmp/test-npm-bd
git init
bd init
bd create "Test issue" -p 1
bd list

# Cleanup
npm uninstall -g @beads/bd
rm -rf /tmp/test-npm-bd
cd -
rm beads-bd-0.22.0.tgz
```

### Publish to npm

```bash
# IMPORTANT: Ensure GitHub release with binaries is live first!
# The postinstall script downloads from GitHub releases

# Publish to npm (first time use --access public)
npm publish --access public

# Or for subsequent releases
npm publish
```

### Verify npm Release

```bash
# Check package page
open https://www.npmjs.com/package/@beads/bd

# Install and test
npm install -g @beads/bd
bd version  # Should show 0.22.0

# Test postinstall downloaded correct binary
which bd
bd --help
```

## 7. Verify Release

After all distribution channels are updated, verify each one:

### GitHub

```bash
# Download and test binary
wget https://github.com/gastownhall/beads/releases/download/v0.22.0/beads_0.22.0_darwin_arm64.tar.gz
tar -xzf beads_0.22.0_darwin_arm64.tar.gz
./bd version
```

### Homebrew

```bash
brew update
brew upgrade beads
bd version
```

### PyPI

```bash
pip install --upgrade beads-mcp
python -m beads_mcp --version
```

### npm

```bash
npm install -g @beads/bd
bd version
```

### Installation Script

```bash
# Test quick install script
curl -fsSL https://raw.githubusercontent.com/gastownhall/beads/main/scripts/install.sh | bash
bd version
```

### CLI Docs Pin

```bash
cat docs/cli-docs.pin  # should be the tag just released, not an older one
```

If it's stale, do the bump from the "Documentation Site (Mintlify)" step
above before calling the release done.

## Prerelease / Release Candidate (RC) Workflow

Release candidates let a build be validated through the full release pipeline
without promoting it to the stable channels. An RC carries a SemVer prerelease
identifier (e.g. `1.1.0-rc.1`); Python tooling normalizes this to PEP 440 form
(`1.1.0rc1`).

**How a prerelease tag differs from a stable release:**

- **GitHub release** is published and **marked as a prerelease** (goreleaser
  `release.prerelease: auto`), with binaries for all platforms.
- **Homebrew** is not updated (goreleaser `brews.skip_upload: true`; the core
  formula only tracks stable releases).
- **PyPI** and **npm** publish jobs are **skipped**. The `publish-pypi` and
  `publish-npm` jobs are gated with `!contains(github.ref_name, '-')`, so a tag
  containing a `-` never reaches the stable package channels.
- **Docs are unaffected.** The docs site publishes from `main` via the
  Mintlify GitHub integration; there is no release-time docs snapshot for
  either prereleases or stable releases.

### Cut an RC

```bash
# 1. Update CHANGELOG.md and cmd/bd/info.go with the RC notes (manual step),
#    same as a stable release. Date the CHANGELOG section.

# 2. Bump versions. update-versions.sh accepts a prerelease identifier and,
./scripts/update-versions.sh 1.1.0-rc.1
#    Windows PE numeric fields (winres file_version/product_version and the
#    manifest <assemblyIdentity> version) are set to the base version 1.1.0,
#    because PE versions must be purely numeric; gen-winres.sh strips the
#    prerelease suffix the same way at build time.

# 3. Keep the MCP lockfile in sync (PEP 440 normalizes to 1.1.0rc1), or the
#    Package Gate (MCP) check goes red:
(cd integrations/beads-mcp && uv lock)

# 4. Validate locally.
./scripts/check-versions.sh

# 5. Open a PR for the RC prep and have it reviewed. RC prep should land
#    through normal review, not auto-merge.
```

After the RC prep is merged to `main`, cut the tag from the merge commit:

```bash
git checkout main && git pull
git tag -a v1.1.0-rc.1 -m "Release candidate v1.1.0-rc.1"
git push origin v1.1.0-rc.1
```

Pushing the `v*` tag triggers the release workflow with the prerelease behavior
above. Tag creation is restricted to release maintainers; see
[Prerequisites](#prerequisites).

### Validate and promote

- Install the RC from the GitHub prerelease assets and exercise the changes it
  is gating before promoting.
- To promote to stable, bump to the base version with no suffix
  (`./scripts/update-versions.sh 1.1.0`). The stable release **does** publish
  to Homebrew/PyPI/npm, so follow the standard
  [Prepare Release](#1-prepare-release) steps from there.

## Hotfix Releases

For urgent bug fixes:

```bash
# Create hotfix branch from tag
git checkout -b hotfix/v0.22.1 v0.22.0

# Make fixes
# ... edit files ...

# Bump version to 0.22.1
./scripts/update-versions.sh 0.22.1 && git commit -am "chore: release v0.22.1"

# Tag and release
git tag -a v0.22.1 -m "Hotfix release v0.22.1"
git push origin hotfix/v0.22.1
git push origin v0.22.1

# Follow normal release process
goreleaser release --clean

# Merge back to main
git checkout main
git merge hotfix/v0.22.1
git push origin main
```

## Rollback Procedure

If a release has critical issues:

### 1. Mark GitHub Release as Pre-release

```bash
gh release edit v0.22.0 --prerelease
```

### 2. Create Hotfix Release

Follow hotfix procedure above to release 0.22.1.

### 3. Deprecate npm Package (If Needed)

```bash
npm deprecate @beads/bd@0.22.0 "Critical bug, please upgrade to 0.22.1"
```

### 4. Yank PyPI Release (If Needed)

```bash
# Can't delete, but can yank (hide from pip install)
# Contact PyPI support or use web interface
```

## Automation Opportunities

### GitHub Actions

Create `.github/workflows/release.yml`:

```yaml
name: Release
on:
  push:
    tags:
      - 'v*'

jobs:
  goreleaser:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - uses: actions/setup-go@v4
      - uses: goreleaser/goreleaser-action@v4
        with:
          version: latest
          args: release --clean
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}

  npm:
    needs: goreleaser
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - uses: actions/setup-node@v3
        with:
          node-version: '18'
          registry-url: 'https://registry.npmjs.org'
      - run: cd npm-package && npm publish --access public
        env:
          NODE_AUTH_TOKEN: ${{ secrets.NPM_TOKEN }}

  pypi:
    needs: goreleaser
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - uses: actions/setup-python@v4
      - run: |
          cd integrations/mcp/server
          pip install build twine
          python -m build
          twine upload dist/*
        env:
          TWINE_USERNAME: __token__
          TWINE_PASSWORD: ${{ secrets.PYPI_TOKEN }}
```

## Post-Release

After a successful release:

1. **Upgrade local beads-mcp installation** to the new version:
   ```bash
   pip install --upgrade beads-mcp      # if installed globally
   uv tool upgrade beads-mcp            # if installed as a tool
   pip show beads-mcp | grep Version    # verify; restart Claude Code or the MCP session
   ```

2. **Verify the upgraded CLI**:
   ```bash
   bd version
   bd doctor quick
   ```

3. **Announce** on relevant channels (Twitter, blog, etc.)
4. **Update documentation** if needed
5. **Close milestone** on GitHub if using milestones
6. **Update project board** if using project management
7. **Monitor** for issues in the first 24-48 hours

## Troubleshooting

### "Tag already exists"

```bash
# Delete tag locally and remotely
git tag -d v0.22.0
git push origin :refs/tags/v0.22.0

# Recreate
git tag -a v0.22.0 -m "Release v0.22.0"
git push origin v0.22.0
```

### "npm publish fails with EEXIST"

```bash
# Version already published, bump version
npm version patch
npm publish
```

### "Binary download fails in npm postinstall"

```bash
# Ensure GitHub release is published first
# Check binary URL is correct
# Verify version matches in package.json and GitHub release
```

### "GoReleaser build fails"

```bash
# Check .goreleaser.yml syntax
goreleaser check

# Test build locally
goreleaser build --snapshot --clean
```

## Version Numbering

Beads follows [Semantic Versioning](https://semver.org/):

- **MAJOR** (x.0.0): Breaking changes
- **MINOR** (0.x.0): New features, backwards compatible
- **PATCH** (0.0.x): Bug fixes, backwards compatible

Examples:
- `0.21.5` → `0.22.0`: New features (minor bump)
- `0.22.0` → `0.22.1`: Bug fix (patch bump)
- `0.22.1` → `1.0.0`: Stable release (major bump)

**Prereleases:** append a SemVer prerelease identifier for release candidates,
e.g. `1.1.0-rc.1`. Prerelease tags publish a GitHub prerelease only and stay
off the stable Homebrew/PyPI/npm channels — see
[Prerelease / Release Candidate (RC) Workflow](#prerelease--release-candidate-rc-workflow).

## Release Cadence

- **Minor releases**: Every 2-4 weeks (new features)
- **Patch releases**: As needed (bug fixes)
- **Major releases**: When breaking changes are necessary

## Questions?

- Open an issue: https://github.com/gastownhall/beads/issues
- Check existing releases: https://github.com/gastownhall/beads/releases
