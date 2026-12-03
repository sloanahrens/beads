# Beads Performance Benchmarks

The storage benchmarks live in `internal/storage/dolt/dolt_benchmark_test.go`. They run against a Dolt server, so they need Dolt installed and CGO.

## Running Benchmarks

```bash
make bench          # every benchmark, -benchtime=1s, 30 minute timeout
make bench-quick    # every benchmark, -benchtime=100ms, 15 minute timeout
```

One benchmark, with a CPU profile:

```bash
go test -tags gms_pure_go -run='^$' -bench=BenchmarkGetReadyWork -benchmem -cpuprofile=cpu.prof ./internal/storage/dolt/
go tool pprof -http=:8080 cpu.prof
```

## What They Cover

- **Issue operations**: `BenchmarkCreateIssue`, `BenchmarkGetIssue`, `BenchmarkUpdateIssue`, `BenchmarkBulkCreateIssues`, `BenchmarkBulkCreate1000Issues`
- **Search**: `BenchmarkSearchIssues`, `BenchmarkSearchWithFilter`
- **Dependencies and ready work**: `BenchmarkAddDependency`, `BenchmarkGetDependencies`, `BenchmarkIsBlocked`, `BenchmarkGetReadyWork`, `BenchmarkGetStatistics`
- **Labels and batch reads**: `BenchmarkAddLabel`, `BenchmarkGetLabels`, `BenchmarkGetLabelsForIssues_*`, `BenchmarkGetIssuesByIDs_*`
- **Concurrency**: `BenchmarkConcurrentReads`, `BenchmarkConcurrentWrites`, `BenchmarkConcurrentMixedWorkload`
- **Version control**: `BenchmarkCommit`, `BenchmarkLog`
- **Start-up**: `BenchmarkColdStart`, `BenchmarkWarmCache`, `BenchmarkCLIWorkflow`

### Perf regression set

The `BenchmarkPerf*` benchmarks pin the hot paths that earlier perf changes narrowed, so a later change can compare before and after on the same fixture shapes:

| Benchmark | Hot path |
|-----------|----------|
| `BenchmarkPerfAddDependencyCycleCheck_DiamondDAG` | recursive cycle check when adding a dependency |
| `BenchmarkPerfSearchTypedLabelFilter_5K` | label and type search |
| `BenchmarkPerfResolvePartialIDInvalidInput_5K` | invalid partial-ID rejection without a broad scan |
| `BenchmarkPerfReadyWorkLimited_LargeBlockedGraph` | limited ready work over a large blocked graph |
| `BenchmarkPerfReadyWorkDeferredParentExclusion_5K` | deferred-parent child filtering |
| `BenchmarkPerfBlockedIssues_ClosedDependencySkew` | blocked-dependency scan with many closed dependencies |
| `BenchmarkPerfGetIssuePrimaryFirst_PermanentWithWisps` | primary-table lookup before the wisp fallback |

Run the set:

```bash
go test -tags gms_pure_go -run='^$' -bench='BenchmarkPerf' -benchtime=1x -benchmem ./internal/storage/dolt/
```

Measure a change by running the same command on the base and on your branch, on the same host.

## Production-shaped experiments

```bash
go run ./scripts/repro-dolt-prod-timeouts --bd ./bd --scenario all
go run ./scripts/bench-ready-indexes --dsn '<mysql DSN of a Dolt server>'
```

`repro-dolt-prod-timeouts` starts a server-mode workspace, bulk-loads a graph with a production-like skew (large mostly-closed issue and dependency tables, a small active frontier), and runs real `bd` commands against it. With `--workspace` it defaults to `--seed-mode=none`; pass `--seed-mode=full` or `--seed-mode=dep-only` only when you mean to write and commit synthetic rows into that workspace.

`bench-ready-indexes` drops its candidate indexes again before it exits; pass `--keep-indexes` only when you mean to leave the final index set installed.

## Adding a Benchmark

Follow the existing functions in `dolt_benchmark_test.go`: open a store with `setupBenchStore`, call `b.ResetTimer()` and `b.ReportAllocs()`, then loop `b.N` times. Name a regression benchmark `BenchmarkPerf<Path>_<Fixture>` so the set above picks it up.
