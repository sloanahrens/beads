---
title: Graph Links in Beads
description: "Non-blocking links between issues: replies-to threads, relates-to, duplicates, and supersedes chains"
---

Beads supports several types of links between issues to create a knowledge graph. These links enable rich querying and traversal beyond simple blocking dependencies.

## Link Types

### replies-to - Conversation Threading

Creates message threads, similar to email or chat conversations.

**Created by:**
- Orchestrator mail reply commands (orchestrator handles messaging)
- `bd dep add <new-id> <original-id> --type replies-to` (manual linking)

**Use cases:**
- Agent-to-agent message threads
- Discussion chains on issues
- Follow-up communications

**Example:**

```bash
# Original message (via orchestrator mail)
# orchestrator mail send worker/ -s "Review needed" -m "Please review issue-xyz"
# Creates: msg-a1b2

# Reply (automatically sets replies-to)
# orchestrator mail reply msg-a1b2 -m "Done! Approved with minor comments."
# Creates: msg-c3d4 with replies-to: msg-a1b2
```

**Viewing threads:**

```bash
bd show gt-a1b2 --thread
```

### relates-to - Loose Associations

Bidirectional "see also" links between related issues. Not blocking, not hierarchical - just related.

**Created by:**
- `bd dep relate <id1> <id2>` - Links both issues to each other

**Removed by:**
- `bd dep unrelate <id1> <id2>` - Removes link in both directions

**Use cases:**
- Cross-referencing related features
- Linking bugs to associated tasks
- Building knowledge graphs
- "See also" connections

**Example:**

```bash
# Link two related issues
bd dep relate bd-auth bd-security
# Result: bd-auth.relates-to includes bd-security
#         bd-security.relates-to includes bd-auth

# View related issues
bd show bd-auth
# Shows: Related: bd-security

# Remove the link
bd dep unrelate bd-auth bd-security
```

**Multiple links:**
An issue can have multiple relates-to links:

```bash
bd dep relate bd-api bd-auth
bd dep relate bd-api bd-docs
bd dep relate bd-api bd-tests
# bd-api now relates to 3 issues
```

### duplicates - Deduplication

Marks an issue as a duplicate of a canonical issue.

**Created by:**
- `bd dep add <duplicate-id> <canonical-id> --type duplicates` (the edge runs from the duplicate to the canonical issue)

**Use cases:**
- Consolidating duplicate bug reports
- Merging similar feature requests

**Example:**

```bash
# Two similar bug reports exist
bd show bd-bug1  # "Login fails on Safari"
bd show bd-bug2  # "Safari login broken"

# Mark bug2 as duplicate of bug1, then close it
bd dep add bd-bug2 bd-bug1 --type duplicates
bd close bd-bug2 --reason "Duplicate of bd-bug1"
```

**Behavior:**
- The link is a `duplicates` dependency edge; it does not close anything by itself
- The canonical issue is unaffected

### supersedes - Version Chains

Marks an issue as superseded by a newer version. The old issue is automatically closed.

**Created by:**
- `bd supersede <old-id> --with <new-id>`

**Use cases:**
- Design document versions
- Spec evolution
- Artifact versioning
- RFC chains

**Example:**

```bash
# Original design doc
bd create --title "Design Doc v1" --type task
# Creates: bd-doc1

# Later, create updated version
bd create --title "Design Doc v2" --type task
# Creates: bd-doc2

# Mark v1 as superseded
bd supersede bd-doc1 --with bd-doc2
# Result: bd-doc1 is closed and linked to bd-doc2 by a supersedes edge

# View shows the chain
bd show bd-doc1
# Status: closed
# Superseded by: bd-doc2
```

**Behavior:**
- Old issue is automatically closed
- New issue remains in its current state
- The link is a `supersedes` dependency edge from the old issue to its replacement

## Storage

Graph links are rows in the `dependencies` table with a type (`relates-to`, `replies-to`, `duplicates`, `supersedes`), not fields on the issue. List them with `bd dep list <id>`.

## Querying Links

### View Issue Details

```bash
bd show <id>
```

Shows all link types for an issue:

```
bd-auth: Implement authentication
Status: open
Priority: P1

Related to (3):
  bd-security: Security audit
  bd-users: User management
  bd-sessions: Session handling
```

### View Threads

```bash
bd show <id> --thread
```

Follows `replies-to` chain to show conversation history.

### JSON Output

`bd show <id> --json` returns the issue with its dependencies, graph links included.

## Comparison with Dependencies

| Link Type | Blocking? | Hierarchical? | Direction |
|-----------|-----------|---------------|-----------|
| `blocks` | Yes | No | One-way |
| `parent_id` | No | Yes | One-way |
| `relates-to` | No | No | Bidirectional |
| `replies-to` | No | No | One-way |
| `duplicates` | No | No | One-way |
| `supersedes` | No | No | One-way |

## Use Cases

### Knowledge Base

Link related documentation:

```bash
bd dep relate bd-api-ref bd-quickstart
bd dep relate bd-api-ref bd-examples
bd dep relate bd-quickstart bd-install
```

### Bug Triage

Consolidate duplicate reports:

```bash
# Find potential duplicates
bd search "login fails"

# Link duplicates to the canonical issue and close them
bd dep add bd-bug42 bd-bug17 --type duplicates
bd dep add bd-bug58 bd-bug17 --type duplicates
```

### Version History

Track document evolution:

```bash
bd supersede bd-rfc1 --with bd-rfc2
bd supersede bd-rfc2 --with bd-rfc3
# bd-rfc3 is now the current version
```

### Message Threading

Build conversation chains (via orchestrator mail):

```bash
# orchestrator mail send dev/ -s "Question" -m "How does X work?"
# orchestrator mail reply msg-q1 -m "X works by..."
# orchestrator mail reply msg-q1.reply -m "Thanks!"
```

## Best Practices

1. **Use relates-to sparingly** - Too many links become noise
2. **Prefer specific link types** - `duplicates` is clearer than generic relates-to
3. **Keep threads shallow** - Deep reply chains are hard to follow
4. **Document supersedes chains** - Note why version changed
5. **Query before creating duplicates** - `bd search` first

## See Also

- [Messaging](https://github.com/gastownhall/beads/blob/main/engdocs/messaging.md) - Mail commands and threading
- [Dependencies](/getting-started/quickstart#add-dependencies) - Blocking dependencies
- [CLI Reference](/cli-reference/index) - All commands
