# Performance Testing Guide

Benchmarks for the Dolt storage layer, profiling, and the user-facing
`bd doctor --perf`. Performance problems show up at scale, so the benchmarks
use large generated databases.

## Running benchmarks

Benchmarks live in `internal/storage/dolt/dolt_benchmark_test.go` and talk to a
real Dolt server. They never run against the shared server: set
`BEADS_BENCH_DOLT_PORT` to a **dedicated, throwaway** `dolt sql-server`, or each
benchmark skips with that message (be-cfm3z).

```bash
BEADS_BENCH_DOLT_PORT=<port> make bench         # -benchtime=1s -benchmem, 30m timeout
BEADS_BENCH_DOLT_PORT=<port> make bench-quick   # -benchtime=100ms, 15m timeout
BEADS_BENCH_DOLT_PORT=<port> go test -tags gms_pure_go -bench=BenchmarkSearchIssues \
    -benchmem -run='^$' ./internal/storage/dolt/
```

(`make` passes the repository build tags; keep `-tags gms_pure_go` when you
call `go test` yourself.) Output is the standard Go format: iterations,
`ns/op`, `B/op`, `allocs/op`. The benchmarks cover create, get, update, bulk
create, search, dependencies, blocked checks, concurrent reads and writes,
commit, log, statistics and cold and warm start; `go test -list Benchmark
./internal/storage/dolt/` prints the current set.

There are no committed performance targets; compare against your own baseline.

## Profiling

Use the standard Go flags; nothing writes profiles for you during `make bench`:

```bash
BEADS_BENCH_DOLT_PORT=<port> go test -tags gms_pure_go -bench=BenchmarkSearchIssues \
    -run='^$' -cpuprofile=cpu.prof -memprofile=mem.prof ./internal/storage/dolt/
go tool pprof -http=:8080 cpu.prof
```

Wide flamegraph bars are CPU time. For memory, look at large and frequent
allocations and at retained memory that should have been freed. Typical
hotspots here are SQL execution, JSON encoding and allocations.

## Comparing runs

```bash
go install golang.org/x/perf/cmd/benchstat@latest
go test ... -bench=. -count=5 > old.txt     # before
go test ... -bench=. -count=5 > new.txt     # after
benchstat old.txt new.txt
```

Treat a change as real when the delta is above about 5%, `p < 0.05`, and it
holds over several runs.

## `bd doctor --perf` (user diagnostics)

Runs against a live Dolt server (it refuses an embedded setup) and prints the
backend and server status, platform, Go and Dolt versions, database statistics
(issues, open, closed, dependencies, size), timings for connect, ready work,
`list --status=open`, `show`, a complex filter and the `dolt_log` query, then a
performance assessment with `[WARN]` lines and recommendations. It also writes a
CPU profile and prints its path with the `go tool pprof` command. Ask a user
reporting slowness to attach that output and profile.

## Cleaning up

`make clean` removes `internal/storage/dolt/bench-cpu-*.prof` and
`beads-perf-*.prof`. Profiles you write yourself with `-cpuprofile` are yours to
delete.

## See also

- [TESTING.md](TESTING.md)
- [ARCHITECTURE.md](../docs/architecture/index.md)
- [INTERNALS.md](INTERNALS.md)
