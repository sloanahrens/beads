---
title: Architecture Overview
description: "How Beads stores, queries, and syncs issue data with Dolt"
---

This document explains how Beads' architecture works with Dolt as its storage backend: the storage layout, the data model, and the sync paths. For the concept model — beads, dependencies, ready work, molecules — see [How Beads Works](/core-concepts/index).

## Architecture

Beads stores everything in **Dolt**, a version-controlled SQL database with git-like semantics (branch, merge, diff, push, pull) at the database level. Dolt is the only backend, and it runs as a `dolt sql-server`: embedded (in-process) mode was removed, so server mode is the only mode. `bd init` with no flags gives server mode; `--server` is accepted for compatibility. See [Dolt Backend](/architecture/dolt) for connection settings, the shared server, and backups.

```mermaid
flowchart TD
    subgraph DOLT["Dolt sql-server"]
        D[("data: .beads/dolt/<br/><i>Version-Controlled SQL</i>")]
    end

    subgraph REMOTE["Dolt remotes"]
        R[("DoltHub / S3 / GCS / git remote<br/><i>Sync & Backup</i>")]
    end

    D <-->|"bd dolt push/pull"| R

    U((User)) -->|"bd create<br/>bd update"| D
    D -->|"bd list<br/>bd show"| U
```

<Info>
**Source of Truth**
**Dolt** is the source of truth. Every write auto-commits to Dolt history. Recovery is a pull from a Dolt remote (`bd dolt pull`) or a restore from a Dolt-native backup (`bd backup restore`).
</Info>

### Why Dolt?

- **Version-controlled SQL**: full SQL queries with native version control
- **Cell-level merge**: concurrent changes merge at the field level
- **Multi-writer**: the server accepts concurrent agents
- **Native branching**: Dolt branches are independent of git branches
- **Portable**: `bd export` produces JSONL for migration and interchange

## Data Model

The database stores five kinds of records: issues (the beads themselves), dependencies (typed edges such as `blocks`, `parent-child`, `related`, and `discovered-from`), labels, comments, and events (the audit trail). What each means — and how `bd ready` computes the claimable frontier from them — is covered in [How Beads Works](/core-concepts/index).

Issue IDs are content-derived hashes (`bd-a1b2`) so that concurrent writers never collide and no central ID coordination is needed. See [Hash-based IDs](/core-concepts/hash-ids) for the design and [COLLISION_MATH](https://github.com/gastownhall/beads/blob/main/engdocs/COLLISION_MATH.md) for the birthday-paradox analysis of hash length vs collision probability.

### Issue Schema

Core fields on every issue, as stored in Dolt and emitted in `bd export` JSONL. Optional fields are omitted when empty.

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique hash ID (e.g., `bd-a1b2`) |
| `title` | string | Issue title (required) |
| `description` | string | Detailed description (optional) |
| `design` | string | Design notes (optional) |
| `acceptance_criteria` | string | Acceptance criteria (optional) |
| `notes` | string | Additional notes (optional) |
| `status` | string | `open`, `in_progress`, `blocked`, `deferred`, `closed`, `pinned`, `hooked` (defaults to `open`; extendable via the `status.custom` config key) |
| `priority` | int | 0–4, where 0 = critical and 4 = backlog |
| `issue_type` | string | `bug`, `feature`, `task`, `epic`, `chore`, `decision`, `message`, `molecule`, `gate`, `spike`, `story`, `milestone` (defaults to `task`) |
| `assignee` | string | Assigned user/agent (optional) |
| `estimated_minutes` | int | Time estimate in minutes (optional) |
| `created_at` / `updated_at` | RFC3339 | Creation and last-modification times |
| `created_by` | string | Who created the issue (optional) |
| `closed_at` / `close_reason` | RFC3339 / string | Set when the issue is closed (optional) |
| `external_ref` | string | External reference such as `gh-9` or `jira-ABC` (optional) |
| `metadata` | JSON | Arbitrary extension data — see [Issue Metadata](/core-concepts/metadata) |
| `labels` | []string | Tags attached to the issue (optional) |
| `dependencies` | []Dependency | Typed edges to other issues (optional) |
| `comments` | []Comment | Discussion thread (optional) |

Issues also carry workflow-layer field groups, among others: scheduling (`due_at`, `defer_until`), claim leasing (`lease_expires_at`, `heartbeat_at`), gates (`await_type`, `await_id`, `timeout`), and molecule/wisp fields (`ephemeral`, `mol_type`, `bonded_from`).

Internal fields — `content_hash` (a SHA-256 of the issue's canonical content, used for change detection), `source_repo`, and `id_prefix` — never appear in exports.

The schema is stable by default: prefer the `metadata` field for integration-, orchestrator-, or team-specific data before proposing new first-class fields. See the [Project Charter's schema boundary](https://github.com/gastownhall/beads/blob/main/engdocs/PROJECT_CHARTER.md#schema-boundary).

## Data Flow

- **Write**: `bd create` updates the database and auto-commits to Dolt history.
- **Read**: `bd list` runs a SQL query against the local database.
- **Sync**: `bd dolt push` sends commits to a Dolt remote; `bd dolt pull` fetches and merges them.

Dolt remotes can be DoltHub, S3, GCS, a filesystem path, or your git remote, where issue history rides under `refs/dolt/data`, separate from code branches. See [Sync Concepts](/core-concepts/sync-concepts) for the wire format and setup.

Cross-repo setups can also exchange beads peer-to-peer via [federation](/multi-agent/federation). Ephemeral [wisps](/workflows/wisps) are excluded from federation push by default, so execution traces never enter shared history.

### Working across machines or clones

1. Run `bd dolt push` before you leave a machine.
2. Run `bd dolt pull` before you create issues on another one.
3. If two machines create issues without syncing, Dolt's cell-level merge resolves most conflicts.

Sync commands run from several clones at once can race. Stop the server (`bd dolt stop`) before you switch clones. See [Sync Failures Recovery](/recovery/sync-failures) for the race and data-loss patterns (A5, B2, C3).

## Dolt Server

The server holds the database and serves concurrent agents. `bd` starts it on demand; `bd dolt start`, `bd dolt stop` and `bd dolt status` manage it by hand, and `bd doctor --server` checks connectivity, version and schema. An opt-in *shared server* runs one server at `~/.beads/shared-server/` for all projects (`dolt.shared-server: true` in `config.yaml`, or `BEADS_DOLT_SHARED_SERVER=1`); see [Dolt Backend](/architecture/dolt#shared-server-mode).

## Directory Layout

```text
.beads/
├── dolt/               # Dolt database — gitignored
├── dolt-server.*       # Server runtime files: .pid, .log, .lock, .port, .activity — gitignored
├── ephemeral.sqlite3   # Ephemeral store for wisps and molecules, not versioned — gitignored
├── issues.jsonl        # Passive JSONL export for viewers and interchange
├── metadata.json       # Backend config — tracked in git
└── config.yaml         # Project config (optional) — tracked in git
```

`.beads/dolt/` holds the issue data (the location can be overridden with `BEADS_DOLT_DATA_DIR` or `dolt_data_dir` in `metadata.json`). Everything else is configuration, runtime state, or a derived export. `bd init` writes a `.beads/.gitignore` that keeps the database and runtime files out of git.

## Recovery Model

1. **Lost database?** Pull from a Dolt remote: `bd dolt pull`.
2. **Have a backup?** Restore it: `bd backup restore [path] --force`.
3. **Merge conflicts?** Dolt merges at the cell level.

Create backups with `bd backup init` (a filesystem path or DoltHub destination) and push them with `bd backup sync`. Dolt-native backups keep full commit history; a JSONL export does not.

The sequence below resolves most reported issues. Detailed procedures are in [Recovery Runbooks](/recovery/index).

```bash
bd dolt stop                 # stop the server (prevents races)
git worktree prune           # clean orphaned worktrees
bd dolt pull                 # pull from the Dolt remote
bd dolt start                # restart the server
```

<Warning>
**Use `bd doctor --fix` with care.** Back up first (`cp -r .beads .beads.backup`), preview with `bd doctor --dry-run`, and read the plain `bd doctor` diagnostics before running `bd doctor --fix` (or `bd doctor --fix -i` to confirm each fix). The fix may remove dependencies it flags as circular, including valid parent-child ones; use `--fix-child-parent` only if you are sure the flagged deps are invalid. `bd blocked` and `bd show <issue-id>` help inspect state.
</Warning>

See [Database Corruption Recovery](/recovery/database-corruption) for Dolt recovery steps.

## Design Decisions

Dolt gives fast SQL queries and real merge semantics, which plain SQLite (binary merge conflicts) and JSONL (slow queries) do not. Beads is local-first: the server runs on your machine, with no cloud dependency.

| Benefit | Trade-off |
|---------|-----------|
| Works offline | No real-time collaboration |
| Version-controlled database | A running server process |
| Cell-level merge | Initial setup |
| Local-first speed | Manual sync to remotes |
| SQL queries | Dolt storage engine dependency |

Beads is a poor fit for very large teams (git-style sync does not suit high-frequency concurrent edits), for non-developers (it needs the command line), and for real-time collaboration or rich media attachments. For those, consider GitHub Issues, Linear, or Jira.

## Related Documentation

- [How Beads Works](/core-concepts/index) — beads, dependencies, ready work, molecules
- [Sync Concepts](/core-concepts/sync-concepts) — cross-machine sync, wire format, anti-patterns
- [Dolt Backend](/architecture/dolt) — connection settings, shared server, migration
- [Recovery Runbooks](/recovery/index) — step-by-step procedures
- [CLI Reference](/cli-reference/index) — command documentation
- [Getting Started](/index) — installation and first steps
- [Project Charter](https://github.com/gastownhall/beads/blob/main/engdocs/PROJECT_CHARTER.md) and [Internals](https://github.com/gastownhall/beads/blob/main/engdocs/INTERNALS.md) — contributor docs
