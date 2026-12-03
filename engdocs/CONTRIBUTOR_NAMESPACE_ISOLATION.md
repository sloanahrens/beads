# Contributor Namespace Isolation

Why contributors' personal issues are routed to a separate planning database,
and how that works now. Usage is in
[routing](../docs/multi-agent/routing.md) and
[multi-repo migration](../docs/multi-agent/multi-repo-migration.md).

## Problem

Beads tracks its own development, so a contributor who forks the repository and
runs `bd create` for their own to-do list writes it into the project database
that their PR then carries. The result is noise in the diff, merge conflicts with
upstream issue changes, leaked personal notes, and unrelated history. Only a
project that tracks itself with its own tool has this problem.

## Choice

| Approach | Why not (or why) |
|---|---|
| Per-contributor ID prefix, gitignored | The prefix is permanent, so an issue cannot be promoted; needs gitignore entries; can collide with the project prefix |
| Manual `BEADS_DIR` to another database | Works, but needs setup and makes cross-linking awkward |
| A local-only flag on each issue | Easy to forget; complicates export; the default is the hard part |
| **Auto-routing by role** | Chosen: no per-command friction; the personal database is separate by construction |

## How it works

- **Role.** `routing.DetectUserRole` (`internal/routing/routing.go`) reads
  `git config beads.role` (`maintainer` or `contributor`). With none set it warns
  (GH#2950) and falls back to a URL heuristic: a repository with no `origin` is a
  maintainer; `origin` and a different `upstream` mean contributor; an SSH URL or
  one with credentials means maintainer; plain HTTPS means contributor. The
  heuristic is deprecated because fork contributors often use SSH. Set the role
  explicitly in CI and on shared machines.
- **Target.** `DetermineTargetRepo` picks the repository for a new issue: an
  explicit `--repo` first; then, when `routing.mode` is `auto`, `routing.maintainer`
  or `routing.contributor` by role; then `routing.default`; else `.`. Defaults:
  `routing.mode` empty (off), `routing.default` `.`, `routing.maintainer` `.`,
  `routing.contributor` `~/.beads-planning`.
- **Create.** `bd create` resolves the route in `cmd/bd/create.go` and writes to
  the target repository. The legacy keys `contributor.auto_route` and
  `contributor.planning_repo` are still read when the `routing.*` keys are empty.
- **Setup.** `bd init --contributor` (`cmd/bd/init_contributor.go`) creates the
  planning repository and sets `routing.mode=auto` and `routing.contributor`.
  It warns when `BEADS_DIR` is set, because `BEADS_DIR` takes precedence over
  routing.
- **Recovery.** `bd migrate-personal` moves the issues your git identity created
  in the project database into the planning repository.

The planning repository is an independent beads workspace: it does not inherit
the project's sync settings and keeps its own prefix (set it with
`bd config set db.prefix plan` inside that repository).

## Not built

- A check that a PR diff carries personal issues. The `bd preflight` command this
  design assumed does not exist in this tree, and `bd doctor --check=pollution`
  is a different check (test-created issues).
- A first-run prompt when a contributor creates an issue without routing set up.
- Promoting a personal issue to a project issue; `bd migrate-personal` goes only
  from the project database to the planning repository.

Open question that stays open: whether a missing planning repository should be
created automatically (no friction, but unrequested files).
