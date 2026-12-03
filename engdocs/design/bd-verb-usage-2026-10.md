# bd verb usage, 31 days to 2026-11-05

The evidence behind the be-xu2.6 verb deletions (bead be-xu2.22, read-only
research; the deleted-verb tests in `cmd/bd/unused_verbs_removed_test.go` and
`unused_verbs_slice_b_removed_test.go` cite this file). The commands and
transcripts that produced the counts are not kept; the method and the result are.

## Question

The deep review's inventory marked 36 commands class D ("no evidence of use"),
plus `internal/audit`, the writer of `interactions.jsonl`. The operator held them
until a usage count existed.

## Method

Window: 31 days ending 2026-11-05. Sources:

- **T and O**: Bash tool calls in agent transcripts (polecats and town seats; the
  overseer, birds and crew), selected by file modification time, so counts are an
  upper bound. Calls were deduplicated on the verb plus the next 45 characters,
  then classed as execution, `--help` probe or prose by the token after the verb.
- **G**: `git grep` of the gastown repository for `bd <verb>` in code, formulas,
  templates, plugins and scripts. Only the golden recorder (`cmd/bdshim-record`,
  a gastown program) runs verbs through an argv, against a scratch database;
  that is test tooling, not use.
- **D**: the daemon log. **A**: the audit files of the town and three rigs.

## Result

Of the 36 verbs: 25 had no execution, no program call site and no daemon-log hit
(delete), 6 were in daily use and stay (`defer`, `undefer`, `unclaim`,
`supersede`, `heartbeat`, `statuses`), and 5 needed the operator's decision
(`audit`, `comment`, `flatten`, `import`, `provenance`). The audit writer
recorded 34 entries in the window, all from the test actor, and no real entry
since 2026-09-10.

Per verb (`exec` = distinct executed commands over T and O, `help` = `--help`
probes, `prose` = mentions; G, D and A found nothing for any delete verb except
the recorder rows noted under Method). The table records the 2026-11-05
evidence, not the current command set.

| Verb | exec | help | prose | Verdict |
|---|---|---|---|---|
| admin | 0 | 1 | 1 | delete |
| assign | 0 | 0 | 0 | delete |
| audit | 0 | 1 | 3 | ask |
| batch | 0 | 0 | 0 | delete |
| comment | 1 | 3 | 11 | ask |
| conflicts | 0 | 0 | 0 | delete |
| defer | 25 | 4 | 3 | keep |
| diff | 0 | 0 | 0 | delete |
| duplicate | 0 | 0 | 0 | delete |
| duplicates | 0 | 0 | 0 | delete |
| find-duplicates | 0 | 1 | 0 | delete |
| flatten | 0 | 0 | 1 | ask |
| graph | 0 | 0 | 0 | delete |
| heartbeat | 3 | 1 | 1 | keep |
| import | 0 | 0 | 2 | ask |
| link | 0 | 0 | 1 | delete |
| lint | 0 | 0 | 0 | delete |
| orphans | 0 | 0 | 0 | delete |
| ping | 0 | 0 | 0 | delete |
| preflight | 0 | 0 | 0 | delete |
| promote | 0 | 0 | 0 | delete |
| provenance | 1 | 0 | 0 | ask |
| prune | 0 | 0 | 0 | delete |
| recompute-blocked | 0 | 0 | 0 | delete |
| restore | 0 | 0 | 0 | delete |
| rules | 0 | 0 | 1 | delete |
| setup | 0 | 0 | 5 | delete |
| ship | 0 | 0 | 0 | delete |
| stale | 0 | 1 | 0 | delete |
| statuses | 4 | 0 | 0 | keep |
| supersede | 4 | 1 | 0 | keep |
| swarm | 0 | 0 | 0 | delete |
| tag | 0 | 0 | 0 | delete |
| types | 0 | 0 | 0 | delete |
| unclaim | 28 | 3 | 4 | keep |
| undefer | 7 | 4 | 6 | keep |

## Operator decisions, 2026-11-05

- `audit` and the `internal/audit` writer: delete (be-xu2.6.2).
- `comment`: delete (be-xu2.6.3), after the gastown shim change gt-p85pw.131.
- `provenance`: delete (be-xu2.6.4).
- `flatten`: keep until the last Dolt rig flips off Dolt.
- `import`: keep while the golden recorder exists.

## Not verified

A delete verdict means no evidence of use, not proof of none. Invisible to this
count: a human typing in a terminal outside an agent session, a verb run by a
script an agent did not type, transcripts pruned or older than the window, and
audit files inside polecat worktrees.
