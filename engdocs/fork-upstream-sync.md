# Fork and Upstream Sync

This repository is a fork of upstream beads
([github.com/gastownhall/beads](https://github.com/gastownhall/beads), formerly
`steveyegge/beads`). The town runs it pinned to its own commit while upstream
keeps moving, and the two have drifted far enough that merging upstream main is
not a routine operation.

## The stance

The town stays pinned to its fork commit. An upstream change arrives one at a
time, as a cherry-pick of a named fix onto a branch, with a test that shows the
fix. Upstream main is never merged in. Only the operator may change this stance
(recorded 2026-11-18).

A move to upstream must carry the local publication patch: label, dependency,
comment and issue-create writes publish with `doltAddAndCommitInTx` inside their
own transaction (beads be-utrk, be-luot, be-am4w, be-ot7q, be-v4zt). Upstream
main as of 2026-11-18 still publishes these writes after the SQL commit, and
internal/storage/dolt/commit_publication_test.go is the check.

## How far apart

A snapshot from 2026-11-18, merge base `c0d8da42de5f` (2026-09-02): the fork has
576 commits upstream lacks and upstream 879 the fork lacks. The fork is mostly
subtractive (921 files deleted against 265 added, concentrated in `cmd/bd`,
`internal/storage` and `internal/httpapi`), and a trial merge of upstream main
left 790 conflicted files, 495 of them files the fork deleted and upstream
changed. The shape is stable; the counts are not, and nothing here refreshes
them (not verified since). The commands to reproduce them are at the end.

## The schema collision

Each side numbers its database migrations, and the number is what a database
records: the runner reads the cursor's `MAX(version)` and applies the files
numbered above it, and it never matches a pending file by name. Two sides that
give the same number to different SQL therefore collide at the database, and
whichever binary applies its version first decides what that number means there.

| Series | Cursor table | Files |
|---|---|---|
| main | `schema_migrations` | `internal/storage/schema/migrations/` |
| ignored (clone-local repairs, Dolt-ignored like the work it records) | `ignored_schema_migrations` | `internal/storage/schema/migrations/ignored/` |

As of the 2026-11-18 snapshot the sides already disagreed at these numbers (both
fork files are in this tree):

| Number | This fork | Upstream |
|---|---|---|
| main 0067 | `0067_create_samples` | `0067_add_versioned_beads_schema` |
| ignored 0026 | `0026_add_wisp_dependency_target_indexes` | `0026_dep_rekey_dedup_marker` |

Upstream's series ran further (main to 0074, ignored to 0031), so these are the
first disagreements, not the last.

What follows from the cursor model (derived, not observed in a runner): a binary
carrying the other side's file at a number the database already claims treats
its own file as done and never runs it, with no error. A fork binary on a
database that took upstream's 0067 never creates the samples table; an upstream
binary never applies the fork's 0067. Each migration is correct under a number
the other side had already used.

### The rule

- Never swap a fork binary for an upstream build.
- Never take an upstream migration file under a number the fork already used.
- A merge that takes upstream migrations first renumbers or re-bases the fork's
  own migrations out of upstream's numbers, rehearsed on a restored backup in an
  attended window, never against a live database.

## Reproducing the numbers

The upstream remote is local to your clone and not committed. These commands
leave the working tree alone:

```bash
git remote add upstream https://github.com/gastownhall/beads.git
git fetch upstream --no-tags
git merge-tree --write-tree --name-only --no-messages origin/main upstream/main
```

`git remote add` reports that the remote exists if you ran it before.
`merge-tree` prints the conflicting paths and exits non-zero when there are any;
it reads `upstream/main` from your local refs, so fetch first.
