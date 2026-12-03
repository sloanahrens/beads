---
title: Hash-based IDs
description: Why beads uses collision-resistant hash IDs like bd-a1b2 so agents and branches never clash
---

Sequential IDs (`#1`, `#2`) collide when several agents create issues at once, when branches number independently, and when forks diverge and merge. Beads derives IDs from content instead, so creators need no coordination and merges never renumber work.

```mermaid
flowchart TD
    subgraph seq["Sequential IDs — collision on merge"]
        a1["agent A creates #7"] --> m1["merge: two different #7s ✗"]
        b1["agent B creates #7"] --> m1
    end
    subgraph hash["Hash IDs — no coordination needed"]
        a2["agent A creates bd-a1b2"] --> m2["merge: both IDs survive ✓"]
        b2["agent B creates bd-f14c"] --> m2
    end
```

## How an ID is made

An ID is `<prefix>-<hash>`, where the hash is a base36 string (`0-9a-z`) taken from a SHA-256 over the issue's title, description, creator, creation time (nanoseconds) and a collision nonce. The hash length is chosen from the database size (see [Adaptive ID Length](/core-concepts/adaptive-ids)): short in a small database, longer as it grows.

```bash
bd create "Fix authentication bug"
# Returns: bd-7x2f
```

## Hierarchical IDs

Children of an epic get the parent's ID plus a counter:

```bash
bd create "Auth System" -t epic                # bd-a3f8e9
bd create "Design UI" --parent bd-a3f8e9       # bd-a3f8e9.1
bd create "Backend"   --parent bd-a3f8e9       # bd-a3f8e9.2
```

The parent hash is unique, so child IDs cannot collide. Nesting is limited to 3 levels by default (`hierarchy.max-depth`).

## The prefix

`bd init --prefix myproject` sets the prefix (default: the directory name); `bd rename-prefix` changes it later. The hash length is not a setting you pick per project; tune it with the adaptive-length keys in [Adaptive ID Length](/core-concepts/adaptive-ids).

## Collisions

Before an ID is used, beads checks that it is free. If it is taken, it tries nine more nonces at the same length, then the next length, up to 8 characters, and fails only if every candidate is taken.

## Working with IDs

```bash
bd show a1b2           # a unique partial ID resolves to bd-a1b2...
bd show bd-a1b2c3d4    # use the full ID when a partial one is ambiguous
```

Use `--json` in scripts to read the full ID, and reference the ID in commit messages (`Fixed bd-a1b2`).

Projects that prefer sequential numbers can switch to counter mode with `bd config set issue_id_mode counter`; see [Configuration](/reference/configuration).
