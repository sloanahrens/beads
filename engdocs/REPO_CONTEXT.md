# Repository Context

How bd finds the repository that owns `.beads/` when a command runs from
somewhere else. The code is `internal/beads/context.go`.

## Problem

Git must run in the right repository, but `bd` may be invoked from another
repository (`BEADS_DIR`), from a git worktree (separate working directory,
shared `.beads/`), or from a subdirectory. Resolving that per command led to
bugs, so `RepoContext` is the single source of truth.

```go
rc, err := beads.GetRepoContext()
if err != nil {
    return err
}
cmd := rc.GitCmd(ctx, "status") // runs in the beads repository, not the CWD
```

## API

| Item | Use |
|---|---|
| `GitCmd(ctx, args...)` | Git for beads operations: `cmd.Dir` is `RepoRoot` |
| `GitCmdCWD(ctx, args...)` | Git for the user's working repo (their status, their uncommitted changes) |
| `GitOutput(ctx, args...)` | `GitCmd` with captured stdout |
| `RelPath(abs)` | Absolute path to repo-relative, for display |
| `Role()`, `IsContributor()`, `IsMaintainer()`, `RequireRole()` | `beads.role` from git config; a `BEADS_DIR` redirect implies contributor and never maintainer; `RequireRole` errors when none is configured |
| `Validate()` | Errors when `BeadsDir` or `RepoRoot` no longer exists |

| Field | Meaning |
|---|---|
| `BeadsDir` | The actual `.beads/` directory, after following redirects |
| `RepoRoot` | Repository root containing `BeadsDir` |
| `CWDRepoRoot` | Repository root containing the user's CWD (may differ) |
| `IsRedirected` | `BEADS_DIR` points to a different repository than the CWD |
| `IsWorktree` | The CWD is in a git worktree |

## Scenarios

| Where you run | `GitCmd()` runs in |
|---|---|
| Inside the repository, any subdirectory | the repository root |
| Repo A with `BEADS_DIR=/repo-b/.beads` (fork tracking, shared team database) | repo B |
| A worktree of the repository | the main repository, where `.beads/` lives |
| A worktree plus `BEADS_DIR` | the `BEADS_DIR` repository (it takes precedence) |

## Security

- **Hooks and templates off.** `GitCmd` runs `git -c core.hooksPath=` with
  `GIT_TEMPLATE_DIR=` empty, and pins `GIT_DIR` and `GIT_WORK_TREE` to the beads
  repository, so a hostile `BEADS_DIR` repository cannot run its hooks or
  templates and a worktree cannot redirect git elsewhere.
- **Path boundary.** `GetRepoContext` rejects a `BEADS_DIR` under system
  directories (`/etc`, `/usr`, `/var`, `/root`, `/System`, `/Library`, `/bin`,
  `/sbin`, `/opt`, `/private`) and under another user's home. The OS temp
  directory (for example `/var/folders` on macOS) is allowed for tests, after
  resolving symlinks. See `isPathInSafeBoundary`.

## Caching

`GetRepoContext()` caches its result with `sync.Once`: the CWD and `BEADS_DIR`
do not change during one command. `GetRepoContextForWorkspace(path)` resolves
fresh for an explicit workspace path, ignores `BEADS_DIR`, and resets the git
caches; use it where several workspaces or changing worktrees are in play.
Tests that depend on resolution call `beads.ResetCaches()` (and
`git.ResetCaches()`) in cleanup.

## Rules for code

Replace direct `exec.Command("git", ...)` and hand-rolled path resolution with
`rc.GitCmd()` or `rc.GitCmdCWD()`.

## See also

- [Worktrees](../docs/reference/worktrees.md)
- [Routing](../docs/multi-agent/routing.md)
- [Configuration](../docs/reference/configuration.md) (`BEADS_DIR`)
