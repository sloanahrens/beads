# Build and Version Infrastructure

How a `bd` binary learns its version, commit and branch, and where each build path sets them.

## The variables

`cmd/bd/version.go` declares four package variables that `-X` ldflags overwrite:

| Variable | Set by | Meaning |
|----------|--------|---------|
| `main.Version` | goreleaser | release version (the source default is the current line) |
| `main.Build` | Makefile, goreleaser | short commit hash |
| `main.Commit` | Makefile, goreleaser | full commit hash |
| `main.Branch` | goreleaser only | branch name |

## Build paths

- **`make build`, `make install`, `make safe-install`**: the Makefile passes `-X main.Build=$(GIT_BUILD) -X main.Commit=$(GIT_COMMIT)` (it does not set Branch). `make install` first runs `check-up-to-date`, which refuses to build when the local branch differs from `origin/main`; `make install-force` skips that. `make safe-install` also requires the `main` branch and a commit that descends from the installed binary's commit (`check-on-main`, `check-forward-only`). The Makefile injects the commit explicitly because Go's automatic VCS stamp can go stale in a git-worktree layout.
- **Releases**: `.goreleaser.yml` builds linux, android, windows and freebsd targets with `-s -w` and the four `-X` flags (`{{.Version}}`, `{{.ShortCommit}}`, `{{.Commit}}`, `{{.Branch}}`). The two darwin targets are built by a separate macOS CI job (see the comment in `.goreleaser.yml`). The process is in [RELEASING.md](RELEASING.md).
- **`go install` and `go build` by hand**: do not use them for a working binary (see the warning in [AGENT_INSTRUCTIONS.md](AGENT_INSTRUCTIONS.md#building)); they skip the Makefile's ldflags and build tags.

## Reading the values back

`bd version` resolves them in `cmd/bd/version.go`:

- `resolveCommitHash()` returns `Commit` if set, else the `vcs.revision` build setting, else an empty string.
- `resolveBranch()` returns `Branch` if set, else the `vcs.branch` build setting, else `git symbolic-ref --short HEAD` in the current directory, else an empty string.

A binary built without ldflags therefore reports whatever Go stamped, and a runtime branch from the directory where you run it, which can differ from the branch it was built on.

## Tests

`cmd/bd/version_test.go` covers the chain: `TestResolveCommitHash` and `TestResolveBranch` check that the ldflag values win, and `TestVersionOutputWithCommitAndBranch` checks the output format.
