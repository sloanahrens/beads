# Architecture

This page names the parts of this fork and how they fit together. It is written
from the code: where a rule lives in a comment or a test, the file that holds it
is named. Storage details that are easy to get wrong are in
[INTERNALS.md](INTERNALS.md).

## What bd is here

`bd` is a command-line issue tracker whose only database is Dolt. The CLI starts
or reaches a `dolt sql-server`, runs SQL against it, and commits each regular
write to Dolt history. `bd dolt push` and `bd dolt pull` sync that history
between clones. `bd` opens only Dolt. The `backend` package lets an out-of-tree
module implement the storage contract, but nothing registers such a backend with
`bd` (`backend/backend.go`).

## The parts

| Part | Where | What it does |
|------|-------|--------------|
| CLI | `cmd/bd` | Cobra commands, one file per command, each with `--json`. `main.go` is the entry point. |
| Store chain | `cmd/bd/storage_chain.go` | Wraps the raw store in telemetry, the external-dependency policy and the hook layer. |
| Role packages | `issueops`, `memoryops`, `journalops`, `samplesops`, `beadserrors` | Public contract packages at the repo root. `issueops` declares the guarded mutation values and errors; `memoryops` is the persistent memory plane; `journalops` is the durable mutation journal; `samplesops` is the generic samples plane; `beadserrors` holds the errors shared by the role packages. |
| Out-of-tree surface | `backend`, `backend/conformance` | Type aliases of the storage contract, and the suite an external implementation runs against. |
| Storage contract | `internal/storage/storage.go` | `DoltStorage`, composed of the core `Storage` interface and capability sub-interfaces. |
| Hook decorators | `internal/storage/hook_*.go` | Wrap each role. `HookFiringStore` (`hook_decorator.go`) runs user hooks after a successful mutation. |
| Domain | `internal/storage/domain`, `internal/storage/domain/db` | Use cases such as `DependencyUseCase` and `CommentUseCase`, and the `db` repositories behind them. |
| Shared SQL | `internal/storage/issueops` | Transaction-scoped operations that the Dolt store and the domain repositories both call. |
| Unit of work | `internal/storage/uow` | Providers that begin a transaction and hand out role accessors. `dolt_sql_provider.go` is the SQL-server provider. |
| Dolt store | `internal/storage/dolt` | `DoltStore`, the concrete store. `transaction.go`, `issues.go`, `queries.go`, `ephemeral_routing.go`. |
| Schema | `internal/storage/schema` | Two migration series and a baseline. See [Migrations](#migrations). |
| Work queries | `internal/workapi` | Filter construction, defaults, validation and page shaping for every frontend. It may not import cobra or net/http. |
| Workspace gate | `internal/workspacegate` | Cross-process fence held by store-opening commands. |
| Event journal | `internal/eventsjournal` | `Record`, the published envelope for one journal row. |
| Server runtime | `internal/doltserver` | Starts and manages `dolt sql-server`. Server mode only. |

## One write and one read

### Write: `bd create`

1. `cmd/bd/create.go` builds the input and opens the store through the chain in
   `cmd/bd/storage_chain.go`: telemetry, then the external-dependency policy,
   then `HookFiringStore`, then the raw `DoltStore`.
2. The create method in `internal/storage/dolt/issues.go` opens one SQL
   transaction and calls `issueops.CreateIssueInTxWithResult`.
3. An issue that is neither ephemeral nor no-history is committed in that same
   transaction. `doltAddAndCommitInTx` (`internal/storage/dolt/ephemeral_routing.go`)
   stages the changed tables and runs `CALL DOLT_COMMIT`, so the SQL rows and the
   Dolt commit succeed or fail together. Wisps and no-history issues skip the commit.
4. When the provider has the events journal enabled (`SetEventsJournalEnabled` in
   `internal/storage/uow/dolt_sql_provider.go`), the `issueops` seam emits a journal
   row bound to that transaction.
5. `HookFiringStore` runs the user hooks only after the commit succeeds. A rolled-back
   transaction fires none (`internal/storage/hook_decorator.go`).

### Read: `bd list` and `bd ready`

1. `cmd/bd/list.go` loads the list configuration with `workapi.LoadStoreListConfig`
   and builds the filter with `workapi.BuildListFilter`.
2. The store method runs inside a read transaction. For ready work,
   `DoltStore.GetReadyWork` (`internal/storage/dolt/queries.go`) calls
   `issueops.GetReadyWorkInTx`.
3. Blocked state comes from the stored `is_blocked` column. The write path keeps it
   current through `issueops.RecomputeIsBlockedInTx`, so reads do not walk the
   dependency graph.
4. `workapi.FinishPage` shapes the page that the list command returns.

## Where state lives

- **Issue data.** The Dolt database is in `.beads/dolt` by default. `dolt_data_dir`
  in `metadata.json` or `BEADS_DOLT_DATA_DIR` moves it (`internal/configfile/configfile.go`).
- **Versioned tables.** The main migration series creates the tables Dolt versions:
  `issues`, `dependencies`, `labels`, `comments`, `config`, `metadata`,
  `custom_types`, `custom_statuses`, `samples`, `provenance_events`, `routes`,
  `federation_peers`. The `events` table moves onto the clone-local plane at a
  version-gated migration (`versionGatedDoltIgnorePatterns`).
- **Clone-local tables.** Tables matching `doltIgnorePatterns` in
  `internal/storage/schema/schema.go` are listed in `dolt_ignore`, so Dolt does not
  version them. The list includes `wisps`, `wisp_%` (the wisp side tables),
  `leases`, `local_metadata`, `repo_mtimes`, `bd_events_journal` and `bd_events_seq`.
- **Server runtime files.** `dolt-server.pid` and `dolt-server.port` sit in `.beads/`
  (`internal/doltserver/doltserver.go`).
- **Gate locks.** `.beads.gate.lock` sits beside `.beads`, and `dolt.gate.lock` sits
  beside the Dolt root. Neither lives inside the directory a gated operation may replace
  (`internal/workspacegate/gate.go`).

## Migrations

`internal/storage/schema` runs two series:

- **main**: `migrations/*.up.sql`, with the cursor in `schema_migrations`. It creates the versioned tables.
- **ignored**: `migrations/ignored/*.up.sql`, with the cursor in `ignored_schema_migrations`. It creates the clone-local tables, including the wisp tables.

Each series names sentinel tables. A cursor is trusted only while they exist, and the
comments on `migrationSource` forbid any later migration from dropping or renaming one.
`CheckForwardDrift` refuses a database whose schema is ahead of the binary (`schema.go`).
`baseline/baseline.sql` and `baseline/manifest.json` build an empty database in one step
(`baseline_apply.go`). The manifest records content hashes, so drift fails the check
(`baseline_manifest.go`).

## What runs where

- **The `bd` process** runs one command, opens the store, and holds the shared
  workspace gate for the store's lifetime (`cmd/bd/workspace_gate.go`). Maintenance
  operations take the gate exclusively.
- **`dolt sql-server`** is the only database process. `internal/doltserver` resolves
  one of three modes (`servermode.go`): owned, where `bd` starts and stops the server;
  external, where the user manages it, selected by an explicit port or
  `BEADS_DOLT_SHARED_SERVER`; and embedded, a legacy value still read by
  `cmd/bd/bootstrap.go`.
- **User hook scripts** run as subprocesses after a committed mutation, through `HookFiringStore`.
- **Journal consumers** read `journalops` records through `bd events tail` and
  `bd events export` (`cmd/bd/events.go`). Both print the `eventsjournal.Record` envelope.
- **Out-of-tree backends** import `backend` and prove themselves with `backend/conformance`.

## Build, gate and release

- **Build.** `go build -tags gms_pure_go ./...`. The Makefile sets `BUILD_TAGS := gms_pure_go`,
  and `make build` writes `bd` into `BUILD_DIR`, the repo root.
- **Local check.** `make presubmit` runs `scripts/presubmit.sh`: lint, a build, and the
  tests of the changed packages. It uses no container and no Dolt server.
- **Gate.** `.forgejo/workflows/gate.yml` runs `make gate` as the `ci / gate (push)`
  status. `make gate` runs `gate-lint` (`ci-pr-lint` and `go vet`, including the
  `integration` tag), then `gate-test` (`make test`, then `scripts/test.sh` on
  `cmd/bd`, `cmd/bd/doctor` and `cmd/bd/doctor/fix`), then `gate-storage`
  (`go run ./scripts/ci/storage-tests`, the Dolt store tests the diff selects).
- **Post-land.** `.forgejo/workflows/post-land.yml` runs `make gate` on `main` after each landing.
- **Docs checks.** `test/docsync` checks the `docs/` navigation and links. Links in
  `engdocs/` must be exact file paths.
- **Conventions.** Test conventions are in [TESTING.md](TESTING.md). The steps to add a
  storage role are in [ADDING_AN_ISSUEOPS_ROLE.md](ADDING_AN_ISSUEOPS_ROLE.md).
- **Release.** Nothing is published from this fork: there is no release, package or
  Pages publishing, and the gate uses no secrets. GitHub `main` is a read-only mirror
  of the Forgejo `main`. See [forgejo-gate.md](forgejo-gate.md).
