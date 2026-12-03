# Key-Value Store (`bd kv`)

A small store for lightweight metadata that does not fit the issue model:
feature flags, project settings, workflow state across sessions. Code:
`cmd/bd/kv.go`, key rules in `internal/storage/kvkeys`.

## Commands

```
bd kv set <key> <value>
bd kv get <key>
bd kv clear <key>
bd kv list
```

All support `--json`. They need direct database access.

## How it is stored

There is no `kv` table. A key is a row in the existing **config** table with the
prefix `kv.` (`kvkeys.Prefix`), so `bd kv set entry_point x` stores
`kv.entry_point`, and `bd kv list` filters the config rows by that prefix. It
therefore syncs and merges as part of the database, with no separate JSONL file
and no per-key attribution.

Key validation (`validateKVKey`) refuses an empty or whitespace key, a key that
starts with `kv.` (it would nest), a key under `kv.memory.` (owned by `bd
remember` and `bd forget`; the merge resolver auto-resolves `kv.memory.*`
conflicts with `--theirs`, so a generic value there could be silently
overridden), and keys whose first segment is a reserved internal prefix (`sync.`,
`conflict.`, `federation.`, `jira.`, `linear.`, `export.`, `import.`).

## Why not the alternatives

- **Separate table:** was the original 2026-01 draft (with `set_at`, `set_by`, a
  `.beads/kv.jsonl` export and RPC operations). The shipped version reuses the
  config table and its sync, so none of those exist.
- **Issues:** too heavy (title, status, priority) and a different lifecycle; they
  would also pollute `bd list`.
- **Plain config keys:** user data would collide with internal settings, which is
  why the `kv.` prefix and the reserved-prefix list exist.

## Not built

Local-only keys, expiry, namespaces and typed values were listed as future
possibilities in the draft; none exist.

The design came from PR #1164, which proposed top-level `bd set/get/clear`; the
commands were grouped under `bd kv` instead.
