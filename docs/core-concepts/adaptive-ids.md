---
title: Adaptive ID Length
description: How hash ID length scales with database size to stay short while avoiding collisions
---

Hash IDs get longer as the database grows, so small databases keep short, readable IDs and large ones stay collision-safe. The length is picked when an ID is created and an existing ID never changes.

## How the length is chosen

Beads counts the top-level issues that share the prefix (children such as `bd-a3f8.1` are not counted) and picks the shortest length, from the minimum up to the maximum, whose birthday-paradox collision probability stays at or under the limit:

```
P(collision) ≈ 1 - e^(-n²/2N)      n = issues, N = 36^length
```

With the defaults (limit 25%, minimum 3, maximum 8) that gives:

| Issues in the database | ID length |
|------------------------|-----------|
| up to about 160 | 3 |
| up to about 980 | 4 |
| up to about 5,900 | 5 |
| up to about 35,000 | 6 |
| up to about 212,000 | 7 |
| more | 8 |

(The thresholds are computed from the formula above; the code is `ComputeAdaptiveLength` in `internal/storage/issueops/helpers.go`.)

Deleting old issues therefore keeps new IDs shorter.

## Collision resolution

If the chosen ID is already taken, beads tries 10 nonces at that length, then 10 at the next length, up to the maximum, and fails only if every candidate is taken. ID generation itself is `GenerateHashID` in `internal/idgen/hash.go`.

## Configuration

Three keys in the `config` table tune the choice. Unset keys use the defaults above.

```bash
bd config set max_collision_prob "0.01"   # stricter: only 1% collision probability
bd config set min_hash_length "5"         # every new ID has at least 5 characters
bd config set max_hash_length "8"         # longest ID to try
```

## Sequential counter IDs

Beads can also number issues sequentially (`bd-1`, `bd-2`) with `bd config set issue_id_mode counter` (back to hash IDs with `hash`). Hash IDs never collide across parallel branches and agents; counters are easier to read but can diverge across branches. See [Configuration](/reference/configuration).

## Related

- [Hash-based IDs](/core-concepts/hash-ids)
- [Configuration](/reference/configuration) - all configuration options
