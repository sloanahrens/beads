# Dolt Concurrency Model: shared main with transaction discipline

All beads live on one Dolt branch, `main`. Writers share it through SQL
transactions that include their own `DOLT_COMMIT`. There are no per-worker
branches. (Designed 2026-02-22 with input from the Dolt team, implemented
2026-02-24; the store sets `store.branch = "main"` in
`internal/storage/dolt/store.go`.)

## Why not branch-per-worker

The earlier scheme gave each worker a Dolt branch, wrote in isolation and merged
at the end. It removed lock contention (50 concurrent writers, 250 commits, no
failure in tests), but beads is the coordination layer for every agent, and
isolation is the opposite of what a shared data plane needs:

1. Agents cannot see each other's beads until a branch merges, which breaks
   dispatch, dependency tracking and status queries.
2. Merge-at-done is a batch reconciliation, so long-running agents drift.
3. Branches proliferate and orphans accumulate; the `BD_BRANCH` safety analysis
   added code across the codebase.

Dolt's guidance was that one branch is far simpler and handles hundreds of
transactions per second.

## Dolt's two concurrency layers

**SQL transactions.** Conflict detection is a three-way merge against the branch
head, not row locking. Different cells changed concurrently, or one cell set to
the same value, do not conflict; one cell set to two values does. Isolation is
repeatable read, so a read-then-write of the same cell can lose an update.

**The commit graph.** `DOLT_COMMIT`, `DOLT_MERGE` and `DOLT_BRANCH` take a global
lock, run atomically and release it; merge work happens outside the lock.
Throughput is hundreds of graph operations per second.

## The rules

The core hazard: without an explicit transaction, auto-commit lets any
connection's `DOLT_COMMIT` include another connection's uncommitted working-set
changes.

1. **Every logical write group is one transaction that ends in `DOLT_COMMIT`.**
   `BEGIN`, the writes, then the commit. A write group that goes through `withRetryTx`
   (label and dependency add/remove, comment writes, single and batch issue create)
   stages its named tables and runs `DOLT_COMMIT` with `-m` inside the transaction, so
   no other connection can take its rows. `RunInTransaction` commits the SQL first and
   publishes after, so its callers and the split publishers (`RecordProvenanceEvent`,
   federation peer add, blocked-flag recompute) can have staged rows taken by another
   writer's commit; this affects commit attribution only. Role bodies are `…InTx`
   functions (see [adding a role](../ADDING_AN_ISSUEOPS_ROLE.md)).
2. **Reads need no transaction.** A bare connection sees the latest committed
   state; inside a transaction the snapshot is consistent.
3. **A batch is one long transaction** with a single `DOLT_COMMIT` at the end.
4. **A write that stages nothing makes no commit.** `DOLT_COMMIT` fails with
   "nothing to commit" on an ephemeral-only write; callers skip it
   (`internal/storage/dolt/ephemeral_routing.go`). `cmd/bd/dolt_autocommit.go`
   remains as a safety net for bare writes that escape the pattern.
5. **Connection pooling is allowed**, since every connection shares one branch.
   The pool defaults to 10 and is set by `BEADS_DOLT_MAX_CONNS`, then
   `dolt.max-conns` in config.yaml; pool gauges are registered for OTel.

## Conflicts

| Scenario | Conflict? | Result |
|---|---|---|
| Two agents create or update different beads | No | Different rows, auto-merged |
| Two agents update different fields of one bead | No | Different cells, auto-merged |
| Two agents update the same field of one bead | Yes | The later write wins |
| One agent writes while another reads | No | The read sees committed state |

The same-field case is rare because a bead is usually owned by one agent at a
time. Where it matters, use a guarded write that checks the expected status
(`update --if-status`, `close --if-status`, the `ExpectedStatus` option on the
checked store methods).

## Ephemeral beads

Wisps live in ignored tables: their writes stage nothing for Dolt, so they take
no part in the commit graph. Rule 4 is the consequence.

## Performance

A rig of a few dozen agents is on the order of tens of writes per second at
most, far below a single branch's ceiling. Per-operation commits keep every
change auditable; the cost is a larger commit graph, which `bd flatten` collapses when
it matters.

## Open questions

- **Commit granularity:** per operation (the current behaviour) or batched per
  molecule or formula step?
- **Lost updates:** repeatable read does not prevent them; whether more fields
  than `status` need an application-level check is undecided.

Not verified: the throughput figures above are the design-time estimates, not
fresh measurements.
