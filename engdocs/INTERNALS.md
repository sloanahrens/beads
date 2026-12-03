# Internals

Implementation details that are easy to get wrong. For the overall architecture
(data model, sync, components) see [ARCHITECTURE.md](../docs/architecture/index.md).

## Blocked state (`issues.is_blocked`)

`bd ready` and the blocked counts must not walk the dependency graph on every
read, so each issue carries a denormalized flag, `is_blocked`
(`TINYINT(1) NOT NULL DEFAULT 0`, added by migration `0046`, indexed by
`idx_issues_is_blocked (is_blocked, status)`). The ready query and the
statistics read the flag; they never compute it.

### Meaning

An issue is blocked when it is not `closed` or `pinned` and either:

1. **Directly:** it has a dependency of type `blocks`, `conditional-blocks` or
   `waits-for` on an issue that is not `closed` or `pinned`; a `waits-for` edge
   follows its gate (`any-children`, or the all-children default when the edge
   carries no gate metadata: migration `0059` fixed a NULL gate that made such
   a waiter look unblocked as soon as one child closed); or
2. **Transitively:** it is a `parent-child` descendant of a blocked issue.

Closed and pinned issues are never blocked. `related` and `discovered-from`
edges do not affect it. The `blocked_issues` view (`0018`, `0026`, `0045`)
exposes the same notion for reads that need the blockers.

### Who keeps it true

- **Local writes** call `issueops.RecomputeIsBlockedInTx` for the affected
  issues and wisps in the transaction that changes a status or a blocking edge
  (callers in `internal/storage/domain/db/` and `internal/storage/dolt/wisps.go`),
  so a reader never sees a flag out of step with the graph.
- **A pull or merge** can bring in another clone's status and edge changes
  without touching the flag. `recomputeBlockedAfterPull` (`store.go`) recomputes
  it for the rows the merge changed (`issueops.RecomputeIsBlockedAfterMergeInTx`,
  scoped by the pre-pull commit) and commits the result. With no usable
  pre-pull commit it falls back to a full recompute; a pull that merged nothing
  is a no-op.
- **A failed recompute** is not lost: the merge is already committed, so a plain
  retry would skip as "nothing merged". `MarkIsBlockedRecomputePendingInTx`
  leaves a marker and the next recompute widens its window to cover it.
- **A full recompute** (`RecomputeAllIsBlockedInTx`) first calls
  `GuardBlockedRecomputeWorkingSet`, which refuses when `issues` or
  `dependencies` hold uncommitted changes: the recompute stages only `issues`,
  so running it dirty would sweep unrelated edits into the repair commit.
- The recompute runs on a long-timeout pinned connection on the store's active
  branch, because a heavy merge scopes it over a large diff.

Tests: `internal/storage/dolt/blocked_merge_test.go` (recompute after a merge:
blocker closed remotely, edge added remotely, no merge, unknown commit, pending
marker) and `internal/storage/issueops/blocked_consistency_test.go`.

## Auto-flush and the old blocked cache

The JSONL auto-flush manager and the `blocked_issues_cache` table that an
earlier version of this page described no longer exist: Dolt commits are the
write path, and `is_blocked` replaced the cache table.
