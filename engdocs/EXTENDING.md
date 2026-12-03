# Extending bd

This file documents contracts that callers of the storage API must honor.
It is not user-facing; it is for code that embeds bd or talks to the
storage layer directly.

## Lite SELECT shape — `IssueFilter.Lite`

`store.SearchIssues(ctx, query, filter)` accepts an `IssueFilter` value.
When `filter.Lite == true`, the storage layer issues a narrower SELECT
that omits these heavy TEXT columns:

- `description`
- `design`
- `acceptance_criteria`
- `notes`
- `waiters`
- `payload`

### Contract for callers

Code that calls `store.SearchIssues` with `IssueFilter.Lite == true`:

- **MUST NOT** read `Description`, `Design`, `AcceptanceCriteria`,
  `Notes`, `Payload`, or `Waiters` from any returned `*types.Issue`.
  These fields are zero-valued after a lite scan; they did not come from
  the row. Reading them yields no signal.
- **MAY** read every other field — identity, status, priority,
  timestamps, labels, dependencies, metadata, etc. Lite preserves them.
- **MUST** detect lite-fetched records via `issue.IsLitePartial` if
  branching behavior on hydration depth is required. The field is
  internal-only (`json:"-"`) — it never crosses the wire.

To recover the full body for a specific issue after a lite listing,
call `store.GetIssue(ctx, id)` — `GetIssue` always returns the full row.

### Default behavior

`IssueFilter.Lite` defaults to `false`. Every existing call site that
does not opt in retains today's behavior: heavy columns are fully
hydrated, and `Issue.IsLitePartial` is `false`.

### Where the contract is enforced

- Column lists and scan helpers: `internal/storage/issueops/scan.go`
  (`IssueSelectColumns`, `IssueSelectColumnsLite`, `HeavyDropList`,
  `ScanIssueFrom`, `ScanIssueLiteFrom`, which sets `IsLitePartial`).
- SELECT dispatch: `SearchIssuesInTx` in `internal/storage/issueops/search.go`
  picks `issueProjection` or `issueLiteProjection` on `filter.Lite`.
- Schema-parity guard: `TestIssueSelectColumns_LitePlusHeavyEqualsFull`
  (`internal/storage/issueops/scan_test.go`) fails if a column is added to
  `IssueSelectColumns` without being classified as lite or heavy.

### Backend coverage

Both storage stacks (`internal/storage/issueops` and
`internal/storage/domain/db`) honor `filter.Lite` on the counted paths
(`SearchIssuesWithCounts`, `GetReadyWorkWithCounts`, through
`CountsHydration.Lite`) and on the uncounted ones (`SearchIssues`,
`GetReadyWork`).

The text renderings (`bd list --watch`, the `--parent` tree walk, `bd ready`
without `--json`) print none of the six dropped fields, so they use the lite
projection; `--json` keeps whole rows unless `--brief` is passed.
