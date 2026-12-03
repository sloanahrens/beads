# CLAUDE.md

Architecture orientation for Claude Code (claude.ai/code) working in this
repository. Workflow, build and test commands are not repeated here: read
[AGENTS.md](../AGENTS.md) first, then
[AGENT_INSTRUCTIONS.md](../AGENT_INSTRUCTIONS.md) (including "Adding a New
Command" and "Adding Storage Features") and [TESTING.md](TESTING.md).

## Project

**beads** (command: `bd`) is a Dolt-powered issue tracker for AI-supervised
coding workflows. Git integration is optional (see `BEADS_DIR` and `--stealth`
for git-free operation). The project tracks its own work with `bd`.

> Do not use `go build -o bd` or `go install` directly: they leave stale
> binaries that shadow `~/.local/bin/bd`. Use `make install`.

## Layers

1. **Storage** (`internal/storage/`): the Dolt backend is `storage/dolt/`;
   shared interfaces are in `storage.go`; `domain/`, `issueops/` and `uow/` hold
   the domain layer and the shared SQL operations.
2. **Server runtime**: `internal/doltserver/` starts and manages the Dolt SQL
   server. There is no embedded (in-process) Dolt: that package was deleted
   (`c542ebe3b`).
3. **CLI** (`cmd/bd/`): Cobra commands, roughly one file per command, all with
   `--json`. Entry point `main.go`.

## Data flow

```
Dolt database (.beads/dolt/)
    ↕ a Dolt commit per write
    ↕ bd dolt push / bd dolt pull
Remote (DoltHub, S3, GCS, ...)
```

Writes go CLI to Dolt and are committed to Dolt history; reads are SQL against
Dolt; sync is Dolt's own push and pull (`cmd/bd/dolt*.go`). IDs are
hash-based, so concurrent creators do not collide
([collision math](COLLISION_MATH.md)).

## Key types

`internal/types/types.go`: `Issue`, `Dependency` (many types: `blocks`,
`parent-child`, `related`, `discovered-from`, `relates-to`, `duplicates`,
`supersedes` and more; the `DependencyType` constants list them), `Label`,
`Comment`, `Event` (the audit trail).

## Where to look

- [README.md](../README.md): user-facing overview
- [docs/core-concepts/labels.md](../docs/core-concepts/labels.md): labels
- [docs/reference/configuration.md](../docs/reference/configuration.md):
  configuration
