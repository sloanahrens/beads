# OpenTelemetry Architecture

How bd emits telemetry and what it does not cover. Event and attribute
schemas are in [otel-data-model.md](otel-data-model.md); operator setup is in
[observability.md](../../../docs/reference/observability.md).

## Design

- **Opt-in.** Nothing is emitted unless `BD_OTEL_ENABLED=true` (or a legacy
  `BD_OTEL_*` variable) is set and `OTEL_SDK_DISABLED` is not `true`. A
  machine-global `OTEL_*` variable set for another tool never turns bd
  telemetry on. When off, `Init` installs no-op providers and
  `WrapStorage` returns the store unchanged: zero overhead.
- **Best effort.** `telemetry.Init` returns an error, and the caller only logs
  it (`initTelemetry` in `cmd/bd/command_telemetry.go`). A failing exporter
  never fails a `bd` command.
- **Standard OTLP.** Any OTLP/HTTP backend works. VictoriaMetrics on
  `localhost:8428` is only the documented local default.
- **Traces are console only.** `OTEL_TRACES_EXPORTER=console` writes spans to
  stdout; there is no remote trace backend. Metrics go to the OTLP endpoint
  (`OTEL_EXPORTER_OTLP_METRICS_ENDPOINT`, or `OTEL_EXPORTER_OTLP_ENDPOINT`),
  to the console (`OTEL_METRICS_EXPORTER=console`), or both; `none` turns
  metric export off. The console reader flushes every 15 s, the OTLP reader
  every 30 s.

## Environment variables

| Variable | Effect |
|---|---|
| `BD_OTEL_ENABLED` | Master switch. |
| `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` | Metrics push URL (`OTEL_EXPORTER_OTLP_ENDPOINT` also works). |
| `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` | Reserved; no logs are exported yet. |
| `OTEL_TRACES_EXPORTER`, `OTEL_METRICS_EXPORTER` | `console`; the metrics one is a comma list of `otlp`, `console`, `none` (unset means `otlp`). |
| `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES` | Override or extend resource attributes. |
| `OTEL_SDK_DISABLED` | Forces telemetry off. |
| `BD_OTEL_METRICS_URL`, `BD_OTEL_LOGS_URL`, `BD_OTEL_STDOUT` | Deprecated. Each is copied over its `OTEL_*` equivalent at startup (a legacy value wins) with a stderr warning. |

Resource attributes: `service.name` (`bd`), `service.version`, host and
process detectors, then whatever the `OTEL_*` variables add.

## Components

| Part | Where | What it does |
|---|---|---|
| Provider setup | `internal/telemetry/telemetry.go` | `Init`, `Shutdown`, `Tracer`, `Meter`. |
| Command span | `cmd/bd/command_telemetry.go` | Root span `bd.command.<name>`; `bd.args` is scrubbed of secret-flag values and DSN credentials. `bd.actor` is added after the actor is resolved. |
| Storage wrapper | `internal/telemetry/storage.go` and the role decorators beside it | A span per storage method (`storage.<Method>`, `storage.<Role>.<Method>`) plus the `bd.storage.*` and `bd.issue.count` metrics. Applied in `cmd/bd/storage_chain.go`. |
| Dolt backend | `internal/storage/dolt/store.go` | SQL and version-control spans; retry, circuit-breaker and connection-pool metrics. |
| Hooks | `internal/hooks/` | One `hook.exec` span per hook run; stdout and stderr become span events. No metrics. |

The command span is the root, so SQL and storage spans nest under it. `Init`
must run before any database access for that reason.

## Not instrumented

- `internal/doltserver/` (server start, stop, restarts) has no OTel imports.
- `internal/storage/dolt/versioned.go` (history, as-of, diff, branch listing)
  has no OTel imports.
- `bd.db.lock_wait_ms` and `bd.claim_verify_recovered_total` are registered
  but never recorded.
- Hooks have spans but no duration metric.
- Git, query and validation code have no spans.
- Dolt has no native OTLP export. Server-side numbers (working set, branches,
  conflicts) come from SQL on its system tables (`dolt_status`,
  `dolt_branches`, `dolt_conflicts`, `dolt_log`); `cmd/bd/doctor/perf_dolt.go`
  does this for `bd doctor`, not for telemetry.
- The AI compaction and duplicate-detection spans are gone with
  `internal/compact` and `bd find-duplicates`.

## Metric names

Code names use dots. Prometheus-style backends export them with underscores
and a type suffix (`_total` on counters, `_ms` on the duration histograms):
`bd.storage.operations` becomes `bd_storage_operations_total`,
`bd.storage.operation.duration` becomes `bd_storage_operation_duration_ms`,
`bd.db.retry_count` becomes `bd_db_retry_count_total`. The full list with
types and labels is in the data model.

## Related

- [OTel data model](otel-data-model.md)
- [Observability reference](../../../docs/reference/observability.md)
- [Dolt backend](../../../docs/architecture/dolt.md)
- [Dolt concurrency](../dolt-concurrency.md)
