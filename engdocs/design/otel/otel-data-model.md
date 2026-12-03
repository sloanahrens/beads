# OpenTelemetry Data Model

Last reviewed: 2026-12-02

Freshness source: `internal/telemetry/`, `internal/storage/dolt/store.go`, and
hook execution code under `internal/hooks/`.

Complete schema of all telemetry events emitted by Beads. Each event consists of:

1. **Span** (→ stdout/console only, when `OTEL_TRACES_EXPORTER=console`; the legacy `BD_OTEL_STDOUT=true` translates to that — no remote/OTLP trace backend is wired) with full structured attributes
2. **Metric counter/histogram** (→ any OTLP/HTTP backend; sent only when `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` is set) for aggregation

Telemetry is hard opt-in: nothing is emitted unless `BD_OTEL_ENABLED=true` is set (a legacy `BD_OTEL_*` variable also activates it); standard `OTEL_*` variables on their own do not.

All command spans automatically carry `bd.command`, `bd.version`, `bd.args` from startup context; `bd.actor` is added after actor resolution.

---

## Metric Naming Convention

OTel SDK names use **dot notation** internally. Prometheus-compatible backends (VictoriaMetrics, Prometheus) export these as **underscore-separated** names, appending type suffixes:

| Code name (SDK) | Exported name (Prometheus/VM) |
|-----------------|-------------------------------|
| `bd.storage.operations` | `bd_storage_operations_total` |
| `bd.storage.operation.duration` | `bd_storage_operation_duration_ms` |
| `bd.storage.errors` | `bd_storage_errors_total` |
| `bd.issue.count` | `bd_issue_count` |
| `bd.db.retry_count` | `bd_db_retry_count_total` |
| `bd.db.lock_wait_ms` | `bd_db_lock_wait_ms` |
| `bd.db.circuit_trips` | `bd_db_circuit_trips_total` |
| `bd.db.circuit_rejected` | `bd_db_circuit_rejected_total` |

---

## Event Index

| Event | Category | Status |
|-------|----------|--------|
| `bd.command` | CLI | ✅ Implemented |
| `storage.<Method>` | Storage (direct) | ✅ Implemented |
| `storage.<Role>.<Method>` | Storage (issueops surface) | ✅ Implemented |
| `dolt.*` | Dolt Backend | ✅ Implemented |
| `doltserver.*` | Server Lifecycle | not implemented |
| `hook.exec` | Hooks | ✅ Implemented (span only) |

---

## 1. Identity Hierarchy

### 1.1 Instance

The outermost grouping. Derived at command startup time from the machine hostname and the working directory.

| Attribute | Type | Description |
|---|---|---|
| `host` | string | System hostname |
| `os` | string | System OS information |

### 1.2 Command

Each `bd` command execution generates a span with full context.

| Attribute | Type | Source |
|---|---|---|
| `bd.command` | string | Subcommand name (`create`, `list`, `show`, etc.) |
| `bd.version` | string | Current bd version string |
| `bd.args` | string | Full argument list |
| `bd.actor` | string | Actor identity — set after actor resolution (may lag span start) |

---

## 2. CLI Command Events

### `bd.command.<name>`

Emitted once per `bd` subcommand execution. Anchors all subsequent events for that command. The span name is `bd.command.` + command name (e.g. `bd.command.create`).

| Attribute | Type | Description |
|---|---|---|
| `bd.command` | string | Subcommand name |
| `bd.version` | string | bd version |
| `bd.args` | string | Full arguments passed to command, scrubbed via `scrubArgsForTelemetry` (secret-flag values and DSN userinfo redacted) |
| `bd.actor` | string | Actor identity (set after actor resolution) |

---

## 3. Storage Events

Every `storage.DoltStorage` method AND every issueops role method is instrumented: the facade wave's role decorators in `internal/telemetry/` emit `storage.<Method>` and `storage.<Role>.<Method>` spans (e.g. `storage.IssueReader.Ready`, `storage.ReadyClaimer.ClaimNext`, `storage.Sweeper.Sweep`), all feeding the same `bd.storage.*` metrics with `db.operation` as the label. The tables below are representative examples, not an exhaustive enumeration.

### `storage.CreateIssue`

Emitted when an issue is created.

| Attribute | Type | Description |
|---|---|---|
| `db.operation` | string | `"CreateIssue"` |
| `bd.issue.type` | string | Issue type (`task`, `epic`, `merge-request`, etc.) |
| `bd.actor` | string | Actor creating the issue |

### `storage.UpdateIssue`

Emitted when an issue is updated.

| Attribute | Type | Description |
|---|---|---|
| `db.operation` | string | `"UpdateIssue"` |
| `bd.issue.id` | string | Issue ID being updated |
| `bd.update.count` | int | Number of fields being updated |
| `bd.actor` | string | Actor updating the issue |

### `storage.GetIssue`

Emitted when an issue is retrieved.

| Attribute | Type | Description |
|---|---|---|
| `db.operation` | string | `"GetIssue"` |
| `bd.issue.id` | string | Issue ID being retrieved |

### `storage.SearchIssues`

Emitted when searching for issues.

| Attribute | Type | Description |
|---|---|---|
| `db.operation` | string | `"SearchIssues"` |
| `bd.query` | string | Search query string |
| `bd.result.count` | int | Number of results returned |

### `storage.GetReadyWork`

Emitted when querying for ready work.

| Attribute | Type | Description |
|---|---|---|
| `db.operation` | string | `"GetReadyWork"` |
| `bd.result.count` | int | Number of ready issues returned |

### `storage.GetBlockedIssues`

Emitted when querying for blocked issues.

| Attribute | Type | Description |
|---|---|---|
| `db.operation` | string | `"GetBlockedIssues"` |
| `bd.result.count` | int | Number of blocked issues returned |

### `storage.RunInTransaction`

Emitted when executing a transaction.

| Attribute | Type | Description |
|---|---|---|
| `db.operation` | string | `"RunInTransaction"` |
| `db.commit_msg` | string | Commit message |

### Naming rule

Every storage span is `storage.` + the operation name, with the same bare name
in `db.operation` (`InstrumentedStorage.op` in `internal/telemetry/storage.go`).
Two families exist: direct methods (`storage.<Method>`) and issueops role
methods (`storage.<Role>.<Method>`, from the role decorators in
`internal/telemetry/`). They do not double-count: the role decorators wrap the
uninstrumented store, so one operation emits one span. The sections above are
examples; the code is the inventory (`git grep -n 'op(ctx, "'
internal/telemetry`).

---

## 4. Dolt Backend Events

**Shared attributes**: every `dolt.*` SQL span carries the fixed attribute set from `doltSpanAttrs()` — `db.system` (string, `"dolt"`), `db.readonly` (bool, whether the store is read-only), and `db.server_mode` (bool, currently always `true`). The tables below list only each span's additional attributes.

### `dolt.query`

Emitted for each SQL read query via `queryContext()`.

| Attribute | Type | Description |
|---|---|---|
| `db.operation` | string | `"query"` |
| `db.statement` | string | SQL statement (truncated to 300 chars) |

### `dolt.exec`

Emitted for each SQL write statement via `execContext()`.

| Attribute | Type | Description |
|---|---|---|
| `db.operation` | string | `"exec"` |
| `db.statement` | string | SQL statement (truncated to 300 chars) |

### `dolt.query_row`

Emitted for single-row queries via `queryRowContext()`.

| Attribute | Type | Description |
|---|---|---|
| `db.operation` | string | `"query_row"` |
| `db.statement` | string | SQL statement (truncated to 300 chars) |

### `dolt.commit`

Emitted for DOLT_COMMIT operations. Carries only the shared `doltSpanAttrs()` (see the note at the top of this section) — the commit message no longer appears on this span. It survives only as `db.commit_msg` on the `storage.RunInTransaction` / `storage.RunInIssueLifecycleTransaction` spans (`internal/telemetry/storage.go`).

### `dolt.push`

Emitted for DOLT_PUSH operations. The span name is `dolt.push`, or `dolt.force_push` for force pushes.

| Attribute | Type | Description |
|---|---|---|
| `dolt.remote` | string | Remote being pushed to |
| `dolt.branch` | string | Branch being pushed |

### `dolt.pull`

Emitted for DOLT_PULL operations.

| Attribute | Type | Description |
|---|---|---|
| `dolt.remote` | string | Remote being pulled from |
| `dolt.branch` | string | Branch being pulled |

### `dolt.merge`

Emitted for DOLT_MERGE operations.

| Attribute | Type | Description |
|---|---|---|
| `dolt.merge_branch` | string | Branch being merged |
| `dolt.conflicts` | int | Conflict count (set when conflicts are detected) |

### `dolt.merge_with_strategy`

Emitted for `bd vc merge --strategy` merges (pinned-connection merge/resolve/commit sequence).

| Attribute | Type | Description |
|---|---|---|
| `dolt.merge_branch` | string | Branch being merged |
| `dolt.merge_strategy` | string | Conflict-resolution strategy |

### `dolt.branch`

Emitted for DOLT_BRANCH operations.

| Attribute | Type | Description |
|---|---|---|
| `dolt.branch` | string | Branch name |

### `dolt.checkout`

Emitted for DOLT_CHECKOUT operations.

| Attribute | Type | Description |
|---|---|---|
| `dolt.branch` | string | Branch being checked out |

---

## 5. Dolt Server Events

None. `internal/doltserver/` has no OTel imports.

---

## 6. Hooks Events

### `hook.exec`

Emitted for hook execution. **Span only** — no metric counters or histograms exist for hooks. There is no duration metric.

| Attribute | Type | Description |
|---|---|---|
| `hook.event` | string | Event type (`create`, `update`, `close`, `delete`, etc.) |
| `hook.path` | string | Absolute path to hook script |
| `bd.issue_id` | string | ID of triggering issue |

Stdout/stderr are added as span **events** (not attributes):
- `hook.stdout` event: `output` (string, truncated), `bytes` (int, original size)
- `hook.stderr` event: `output` (string, truncated), `bytes` (int, original size)

---

## 7. Metrics Reference

| Metric (code name) | Type | Labels | Status |
|--------|------|--------|--------|
| `bd.storage.operations` | Counter | `db.operation` | ✅ Implemented |
| `bd.storage.operation.duration` | Histogram (ms) | `db.operation` | ✅ Implemented |
| `bd.storage.errors` | Counter | `db.operation` | ✅ Implemented |
| `bd.issue.count` | Gauge | `status` | ✅ Implemented |
| `bd.db.retry_count` | Counter | — | ✅ Implemented |
| `bd.db.lock_wait_ms` | Histogram | — | 🔲 Registered, not recorded |
| `bd.db.circuit_trips` | Counter | — | ✅ Implemented |
| `bd.db.circuit_rejected` | Counter | — | ✅ Implemented |
| `bd.db.serialization_errors` | Counter | — | ✅ Implemented |
| `bd.write_retries_total` | Counter | `type` (`serialization` \| `connection`) | ✅ Implemented |
| `bd.db.conn_acquire_ms` | Histogram | — | ✅ Implemented |
| `bd.db.pool_wait_count` | Counter | — | ✅ Implemented |
| `bd.db.pool_wait_ms` | Histogram | — | ✅ Implemented |
| `bd.claim_verify_lost_total` | Counter | `op` | ✅ Implemented |
| `bd.claim_verify_recovered_total` | Counter | `op`, `outcome` | 🔲 Registered, not recorded |
| `bd.db.ignored_tx_fresh_pool` | Counter | — | ✅ Implemented |
| `bd.db.pool_open`, `bd.db.pool_in_use`, `bd.db.pool_idle`, `bd.db.pool_max_open` | Observable gauge | — | ✅ Implemented |

---

## 8. Recommended Indexed Attributes

```
host, os, bd.command, bd.version, bd.actor, db.operation, db.statement,
bd.issue.id, bd.issue.type, hook.event, hook.path
```

---

## 9. Configuration and Backend

Environment variables, backends and the list of what is not instrumented are documented in [otel-architecture.md](otel-architecture.md) to avoid duplication.

Key variables: `BD_OTEL_ENABLED=true` (master switch) plus the standard SDK vars — `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT`, `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT`, `OTEL_TRACES_EXPORTER`/`OTEL_METRICS_EXPORTER=console`, `OTEL_SDK_DISABLED`. The legacy `BD_OTEL_METRICS_URL`/`BD_OTEL_LOGS_URL`/`BD_OTEL_STDOUT` trio is deprecated but still honored: each is translated to its `OTEL_*` equivalent with a stderr deprecation warning (commit `1cf7490c7`, #3859).

---
