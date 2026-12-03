# Hash ID Collision Mathematics

The collision probability behind beads' adaptive hash IDs and the thresholds
that pick an ID length. Configuration and usage are in
[adaptive IDs](../docs/core-concepts/adaptive-ids.md) and the
[configuration reference](../docs/reference/configuration.md).

## Formula

Birthday paradox: `P(collision) ≈ 1 - e^(-n²/2N)`, with `n` the number of
issues and `N = 36^length` the ID space (`[a-z0-9]`). The implementation is
`ComputeAdaptiveLength` in `internal/storage/domain/adaptive.go` (a copy in
`internal/storage/issueops/helpers.go` must agree): it returns the shortest
length from `MinLength` to `MaxLength` whose probability is at or below
`MaxCollisionProbability`, or `MaxLength` if none is.

Defaults: `max_collision_prob` 0.25, `min_hash_length` 3, `max_hash_length` 8
(all settable with `bd config set`).

## Probability by database size

| Issues | 3-char | 4-char | 5-char | 6-char | 7-char | 8-char |
|---|---|---|---|---|---|---|
| 50 | 2.64% | 0.07% | 0.00% | 0.00% | 0.00% | 0.00% |
| 100 | 10.16% | 0.30% | 0.01% | 0.00% | 0.00% | 0.00% |
| 200 | 34.86% | 1.18% | 0.03% | 0.00% | 0.00% | 0.00% |
| 500 | 93.14% | 7.17% | 0.21% | 0.01% | 0.00% | 0.00% |
| 1,000 | 100% | 25.75% | 0.82% | 0.02% | 0.00% | 0.00% |
| 2,000 | 100% | 69.60% | 3.25% | 0.09% | 0.00% | 0.00% |
| 5,000 | 100% | 99.94% | 18.68% | 0.57% | 0.02% | 0.00% |
| 10,000 | 100% | 100% | 56.26% | 2.27% | 0.06% | 0.00% |

The expected number of colliding pairs is `n²/2N`; for example 5,000 issues in
4-char IDs give about 7 collisions, each retried automatically (below).

## Length thresholds

The largest database each length serves before the next length is chosen,
`n = sqrt(-2N ln(1-p))`:

| Threshold `p` | 3-char | 4-char | 5-char | 6-char | 7-char | 8-char |
|---|---|---|---|---|---|---|
| 10% | 99 | 594 | 3,569 | 21,417 | 128,502 | 771,016 |
| 25% (default) | 163 | 983 | 5,898 | 35,389 | 212,339 | 1,274,035 |
| 50% | 254 | 1,525 | 9,155 | 54,933 | 329,599 | 1,977,596 |

At the default, a database up to 163 issues gets 3-char IDs, up to 983 gets 4,
and so on; past the 8-char limit the length stays 8. Even at 25% probability the
expected number of collisions stays low, and a collision only costs a retry.

## Collision resolution

When a generated ID already exists, creation tries nonces 0 to 9 at the adaptive
length, then at each longer length up to 8 (10 attempts per length, so at most
`10 × (9 - length)` attempts), and fails only after all of them. If the length
lookup itself fails, creation starts at 6 characters. The nonce is part of the
hash input (`idgen.GenerateHashID`); the code is `generateIssueIDAvoiding` in
`internal/storage/issueops/helpers.go`. Counter mode (`issue_id_mode=counter`) assigns sequential IDs to the `issues`
table and skips hashing there; wisps still use hashed IDs.

## ID space

| Length | IDs |
|---|---|
| 3 | 46,656 |
| 4 | 1,679,616 |
| 5 | 60,466,176 |
| 6 | 2,176,782,336 |
| 7 | 78,364,164,096 |
| 8 | 2,821,109,907,456 |

Base 36 beats hex for the same readability: a 4-char alphanumeric ID holds about
as much as a 6-char hex one.
