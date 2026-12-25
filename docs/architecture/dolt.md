---
title: Dolt Backend for Beads
description: "How beads uses Dolt for versioned issue storage: server mode, remotes, sync, and backups"
---

Beads uses Dolt as its only storage backend: a version-controlled SQL database with cell-level merge and native branching. `bd` talks to a `dolt sql-server`; embedded (in-process) Dolt was removed, so server mode is the only mode.

## Why Dolt?

- **Native version control**: cell-level diffs and merges, not line-based
- **Multi-writer**: the server accepts concurrent agents
- **Built-in history**: every write creates a Dolt commit
- **Native branching**: Dolt branches are independent of git branches

## Getting Started

### Install Dolt

The standalone `dolt` CLI runs the server and lets you work on the database with `dolt sql`. Install a specific version, not `releases/latest`; see [Which Dolt version to install](#which-dolt-version-to-install) for the version and why it is pinned.

```bash
DOLT_VERSION=2.7.5   # see "Which Dolt version to install" below

os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m | sed -e 's/^x86_64$/amd64/' -e 's/^aarch64$/arm64/')
curl -fsSL "https://github.com/dolthub/dolt/releases/download/v${DOLT_VERSION}/dolt-${os}-${arch}.tar.gz" \
  | tar -xz -C /tmp
sudo install -m 0755 "/tmp/dolt-${os}-${arch}/bin/dolt" /usr/local/bin/dolt

# Verify you got the version you asked for
dolt version
```

`brew install dolt` installs whatever version the Homebrew formula currently
points at, which is not pinned. If you install that way, check `dolt version`
against the pin below.

### Which Dolt version to install

Beads pins Dolt to **2.7.5**. CI installs that same pin with
`scripts/ci/install-dolt.sh`, which records the per-version measurements and
the criterion for raising it; raise the pin here and in that script together.

Dolt 2.3.0 (released 2026-08-13) regressed `CALL DOLT_RESET('--hard')`. A few
percent of freshly created databases come up with that procedure unusable —
every call answers `Error 1105 (HY000): context canceled`, from any session
and any new connection, for the life of that server process. Nothing else
about the database looks wrong: `SELECT 1`, `CALL DOLT_CLEAN()`,
`CALL DOLT_CHECKOUT('.')`, `CALL DOLT_COMMIT()` and soft resets all work
normally, so the damage is invisible until something needs a hard reset.

Measured by creating fresh databases and immediately calling the procedure:

| Dolt version | Fresh databases with `DOLT_RESET('--hard')` broken |
|--------------|----------------------------------------------------|
| 2.1.8        | 0 / 40                                             |
| 2.2.0        | 0 / 60                                             |
| 2.3.0        | 3 / 60                                             |
| 2.3.1        | 3 / 100                                            |
| 2.3.1        | 14 / 100 (2026-12-24 control)                      |
| 2.7.5        | 0 / 300 (2026-12-24)                               |

Re-measured 2026-12-24 with the same recipe: the 2.3.1 control still
reproduces the defect at 14 / 100, while 2.7.5 was clean at 0 / 300 (and
0 / 100 in an earlier run). 2.7.5 is the pin. Raise the pin only once a newer
release is confirmed clean by that same measurement — not because it is
newer.

Pin rather than track `latest` for a second, independent reason: the upstream
`releases/latest` URL resolves to the most recently *created* release, not the
highest version, so it can move backwards — v1.88.2 was created on
2026-08-17, after both v2.2.4 and v2.3.0.

#### If you are already running 2.3.x

Whether a database is affected is decided per database, when it is created —
two databases on the same server can differ — so check each one you care
about, against the server that is actually serving it:

```bash
# 1. The working set must be clean first: on a dirty working set a hard
#    reset discards uncommitted changes. If this returns any rows, commit
#    or clean up before step 3.
dolt sql -q "SELECT * FROM dolt_status"

# 2. Control — this must succeed. If it does not, you have a different
#    problem and step 3 proves nothing.
dolt sql -q "SELECT 1"

# 3. On a clean working set this is a no-op on a healthy database.
dolt sql -q "CALL DOLT_RESET('--hard')"
```

Step 2 succeeding while step 3 answers `Error 1105 (HY000): context canceled`
is the discriminating result — that database is affected. Both succeeding
means it is not.

The breakage lives in the running server process, not on disk, so restarting
`dolt sql-server` clears it — verified by re-running the check on an affected
database after a restart, with a healthy database on the same server as the
control. A restart re-rolls the dice for every database, though, so the
durable fix is to move to the pinned version.

This matters because `bd flatten` finishes by hard-resetting `main` onto a temporary
branch, and the merge-settle path behind `bd dolt pull` falls back to a hard
reset when it has to abandon a merge. See
[Maintenance](#maintenance).

### New Project

```bash
bd init                  # server mode; --server is accepted for compatibility
```

`bd` starts the server on demand and `bd dolt start`, `bd dolt stop` and `bd dolt status` manage it by hand. To use a server you run yourself, pass `--server-host`, `--server-port` and `--server-user` to `bd init`, or set the `BEADS_DOLT_SERVER_*` variables below.

## Connecting to a Server

```yaml
# .beads/config.yaml
dolt:
  host: 127.0.0.1
  port: 3307
  user: root
```

| Flag | Env Var | Default |
|------|---------|---------|
| `--server-host` | `BEADS_DOLT_SERVER_HOST` | `127.0.0.1` |
| `--server-port` | `BEADS_DOLT_SERVER_PORT` | `3307` |
| `--server-socket` | `BEADS_DOLT_SERVER_SOCKET` | (none; uses TCP) |
| `--server-user` | `BEADS_DOLT_SERVER_USER` | `root` |
| | `BEADS_DOLT_PASSWORD` | (none) |

**Unix domain sockets:** `--server-socket` connects through a Unix socket instead of TCP. This avoids port conflicts between concurrent projects and suits sandboxed environments. The Dolt server must be started with `dolt sql-server --socket <path>`. Auto-start is not supported in socket mode.

## Maintenance

`bd purge` permanently deletes closed ephemeral beads (wisps, transient molecules) to reclaim storage; it needs `--force` to execute and skips pinned beads.

```bash
bd purge                       # Preview
bd purge --older-than 7d --force
bd purge --dry-run             # Detailed preview with stats
```

After deleting many rows, `bd flatten` squashes all Dolt history into one commit and runs Dolt GC so old chunks are reclaimed. It is destructive: history is gone afterwards.

**On Dolt 2.3.x, `bd flatten` can fail partway.** It builds a temporary branch and then hard-resets `main` onto it; on an affected database that returns `Error 1105 (HY000): context canceled` and `bd flatten` stops at that step. An abandoned merge in `bd dolt pull` is likewise left without its rollback. See [Which Dolt version to install](#which-dolt-version-to-install) for the check and the fix.

## Backups

`bd backup` makes a full Dolt backup that keeps commit history; restoring it recreates the database.

```bash
bd backup init /path/to/backup-dir   # filesystem path or DoltHub URL
bd backup sync                       # push the database to the destination
bd backup status                     # configuration and last sync time
bd backup restore --force [path]     # overwrite the database from a backup
bd backup remove                     # unregister the destination
```

`bd export` is not a substitute: JSONL holds issue records only, not Dolt branches, commit history, working-set state or non-issue tables. A restore updates `metadata.json` to the restored project identity and registers the backup directory for future `bd backup sync`. To move a project to a new machine, restore into a fresh `bd init`, or use a shared Dolt remote with `bd dolt push` and `bd dolt pull`.

## Federation (Peer-to-Peer Sync)

Federation lets independent Dolt-backed workspaces ("towns") sync issues
directly with each other through a shared Dolt remote, without a central hub:
each town registers the remote with `bd dolt remote add`, then runs
`bd dolt pull` and `bd dolt push`.

See [Federation Setup Guide](/multi-agent/federation) for the full setup guide,
including remote configuration, sovereignty tiers, topologies, and
troubleshooting.

## Dolt Remotes

Use `bd dolt remote add` to configure remotes. This ensures the running Dolt SQL
server sees the remote immediately. Remotes added directly with the `dolt` CLI
are written to filesystem config and may not be visible to the server until
restart.

```bash
# DoltHub (public or private)
bd dolt remote add origin https://doltremoteapi.dolthub.com/org/beads

# S3
bd dolt remote add origin aws://[bucket]/path/to/repo

# GCS
bd dolt remote add origin gs://[bucket]/path/to/repo

# Git SSH (GitHub, GitLab, etc.)
bd dolt remote add origin git+ssh://git@github.com/org/repo.git

# Local file system
bd dolt remote add origin file:///path/to/remote
```

### Push/Pull

```bash
bd dolt push
bd dolt pull
```

`bd dolt remote add` registers the remote through the Dolt store API. SQL
remotes are the source of truth for `bd dolt remote list`, `bd dolt push`, and
`bd dolt pull`.

For git-protocol remotes, credentialed external-server remotes, and cloud
remotes whose credentials are only present in the current shell, `bd dolt push`
and `bd dolt pull` automatically materialize a matching local CLI remote before
using the `dolt` CLI transport. The CLI remote is a local transport mirror, not
a separate configuration source.

If you are upgrading from an older beads version and previously added remotes
with raw `dolt remote add`, re-register them with `bd dolt remote add <name>
<url>` so they are visible through SQL. `bd doctor` reports legacy CLI-only or
mismatched CLI remotes under `Dolt Remote Migration`.

> **Sharing a Git repo**: Dolt stores data under `refs/dolt/data`, separate
> from standard Git refs (`refs/heads/`, `refs/tags/`). You can safely point a
> `git+ssh://` remote at the same repository as your project source code. See
> [Dolt Git Remotes](https://docs.dolthub.com/concepts/dolt/git/remotes).

### List/Remove Remotes

```bash
bd dolt remote list            # Shows SQL-configured remotes
bd dolt remote remove origin   # Removes the remote
```

## Contributor Onboarding (Clone Bootstrap)

When someone clones a repository that uses Dolt backend:

1. Run `bd bootstrap` in the clone
2. If the git remote has `refs/dolt/data` (pushed via `bd dolt push`),
   `bd bootstrap` auto-detects it and clones the database from the remote
3. Work continues normally — all existing issues are available

**No manual steps required** beyond `bd bootstrap`. The auto-detect:
- Probes `origin` for `refs/dolt/data`
- Clones the Dolt database from the remote (instead of creating a fresh one)
- Configures the Dolt remote for future `bd dolt push`/`pull`

If `sync.remote` is set in `.beads/config.yaml`, that takes precedence
over auto-detection. Any Dolt-compatible remote URL is supported (DoltHub,
S3, GCS, file, or git). On brand-new projects, `bd init` auto-detects
`git origin` and persists it as `sync.remote`, so the first `bd dolt push`
publishes Dolt history to `refs/dolt/data` on the same git remote.

### Verifying Bootstrap Worked

```bash
bd list              # Should show issues
bd vc status         # Should show the current branch, no uncommitted changes
```


## Troubleshooting

### Server not running

**Symptom:** `dial tcp 127.0.0.1:3307: connect: connection refused`.

```bash
bd dolt status       # is it running?
bd dolt start
```

### Fresh clone shows nothing

Run `bd bootstrap` (`--dry-run` shows the plan). It is non-destructive: it never deletes existing issues, and it reports status when a database already exists.

### Database corruption

```bash
bd doctor                  # basic checks
bd doctor --deep           # full graph integrity validation
bd doctor --server         # server connectivity, version, schema
bd doctor --fix            # repair what is fixable (back up first)
```

If the database cannot be repaired, restore from a backup (`bd backup restore`) or pull from a Dolt remote. Do not delete `.beads/dolt/` by hand: it is the only copy of any change you have not pushed or backed up.

### Already committed `.beads/dolt/` to git

1. Update gitignore: `bd doctor --fix`
2. Remove it from tracking: `git rm --cached -r .beads/dolt/`
3. Commit the removal.
4. To purge it from history, use [BFG Repo-Cleaner](https://rtyley.github.io/bfg-repo-cleaner/) or `git filter-repo`.

## Configuration Reference

```yaml
# .beads/config.yaml
dolt:
  # Auto-commit Dolt history after writes (default: on)
  auto-commit: on        # on | off | batch

  host: 127.0.0.1
  port: 3307
  user: root
  # Password: env var or credentials file (see below)

  # Shared server: all projects share one Dolt server at ~/.beads/shared-server/,
  # each with its own database (prefix-based).
  shared-server: false   # true | false
```

### Environment Variables

| Variable | Purpose |
|----------|---------|
| `BEADS_DOLT_PASSWORD` | Server password (highest priority) |
| `BEADS_CREDENTIALS_FILE` | Path to credentials file (overrides default location) |
| `BEADS_DOLT_SERVER_MODE` | Treat `bd init` / `bd bootstrap` as server mode (set to "1"; already the default) |
| `BEADS_DOLT_SERVER_HOST` | Server host (default: 127.0.0.1) |
| `BEADS_DOLT_SERVER_PORT` | Server port (default: 3307, or 3308 in shared mode) |
| `BEADS_DOLT_SERVER_TLS` | Enable TLS (set to "1" or "true") |
| `BEADS_DOLT_SERVER_USER` | MySQL connection user |
| `BEADS_DOLT_SHARED_SERVER` | Enable shared server mode (set to "1" or "true") |
| `DOLT_REMOTE_USER` | Clone/push/pull auth user |
| `DOLT_REMOTE_PASSWORD` | Clone/push/pull auth password |

### Credentials File

For multi-server setups, you can store passwords in an INI-style credentials file
instead of juggling environment variables per project. Passwords are looked up by
`[host:port]` section, so each project automatically gets the right password based
on its configured server.

**Password resolution order:**
1. `BEADS_DOLT_PASSWORD` env var (highest priority, existing behavior)
2. Credentials file lookup by `[host:port]` (using the resolved runtime port)
3. Empty string (no password)

**Port resolution note:** The `[host:port]` used for credential lookup matches the
resolved runtime port (from the port file, env var, or config — in that priority
order), not necessarily the port stored in `metadata.json`. This matters when using
IAP tunnels: if your tunnel maps remote:3307 to localhost:3308, store your password
under `[127.0.0.1:3308]` and the credentials file will match the actual connection.

**Default location:** `~/.config/beads/credentials` (Linux/macOS), `%APPDATA%\beads\credentials` (Windows)

**Override location:** Set `BEADS_CREDENTIALS_FILE` env var.

**File format:**

```ini
# ~/.config/beads/credentials
[127.0.0.1:3307]
password=localDevPassword

[beads.company.com:3307]
password=teamServerPassword

[10.0.1.50:3308]
password=officePassword
```

**Permissions:** On Linux/macOS, a warning is printed to stderr if the file is
readable by group or others (mirrors ssh behavior). Set permissions with:

```bash
chmod 600 ~/.config/beads/credentials
```


## Dolt Version Control

Dolt keeps its own history, separate from git:

```bash
bd history bd-42                      # an issue's history across Dolt commits
bd vc status                          # current branch and uncommitted changes
bd vc commit -m "Checkpoint"          # manual checkpoint
```

### Auto-commit

By default each `bd` write creates a Dolt commit (`on`). `--dolt-auto-commit off` (or `dolt.auto-commit` in `config.yaml`) stops that; `batch` defers commits until `bd dolt commit` or `bd vc commit`.

```bash
bd --dolt-auto-commit batch create "Issue 1"
bd --dolt-auto-commit batch create "Issue 2"
bd vc commit -m "Batch: created issues"
```

### Shared Server Mode
On machines with multiple beads projects, each project normally starts its own Dolt server.
Shared server mode runs a single Dolt server at `~/.beads/shared-server/` that serves all projects:

```bash
# Enable for this project (config.yaml key)
bd config set dolt.shared-server true

# Or enable machine-wide via environment variable
export BEADS_DOLT_SHARED_SERVER=1

# Or enable during init
bd init --prefix myproject --shared-server
```

**Benefits:**
- No port conflicts between projects (one server on port 3308 instead of 3307)
- Reduced resource usage (one process instead of many)
- Automatic database isolation (each project uses its own database name)

**How it works:**
- Server state files (PID, port, lock, log) live in `~/.beads/shared-server/`
- Dolt data directory: `~/.beads/shared-server/dolt/`
- Each project's database is stored as a subdirectory (e.g., `~/.beads/shared-server/dolt/myproject/`)
- The file lock mechanism ensures safe concurrent access from multiple projects
- Default port is 3308 (not 3307) so it does not collide with a per-project server on 3307. Override with `BEADS_DOLT_SERVER_PORT` or `dolt.port` in config.yaml

**Important:** Each project on a shared server **must have a unique prefix** (database name).
Two projects with the same prefix share the same database — if this happens accidentally,
the project identity check will detect the mismatch and refuse to connect, preventing
silent data corruption. Always use distinct prefixes when running `bd init --shared-server`.

```bash
# Check shared server status from any project
bd dolt status

# Show full configuration including shared mode
bd dolt show
```

### Central Dolt Server (macOS LaunchAgent)

To keep one persistent Dolt server for several projects on macOS, run a custom `LaunchAgent` rather than `brew services start dolt`: the Homebrew formula runs `dolt sql-server` without `--config`, and Dolt does not auto-discover `config.yaml` from its working directory.

Install Dolt and initialize its data directory. Check the installed version
against [the pin](#which-dolt-version-to-install) — Homebrew's formula is not
pinned:

```bash
brew install dolt
dolt version
cd /opt/homebrew/var/dolt && dolt init
```

Configure Dolt for port 3307:

```yaml
# /opt/homebrew/var/dolt/config.yaml
log_level: info

listener:
  host: 127.0.0.1
  port: 3307
  max_connections: 100

behavior:
  autocommit: true
```

Create the LaunchAgent plist:

```bash
cat > ~/Library/LaunchAgents/com.local.dolt-server.plist << 'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
  "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.local.dolt-server</string>
    <key>ProgramArguments</key>
    <array>
        <string>/opt/homebrew/bin/dolt</string>
        <string>sql-server</string>
        <string>--config</string>
        <string>/opt/homebrew/var/dolt/config.yaml</string>
    </array>
    <key>WorkingDirectory</key>
    <string>/opt/homebrew/var/dolt</string>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>StandardOutPath</key>
    <string>/opt/homebrew/var/log/dolt.log</string>
    <key>StandardErrorPath</key>
    <string>/opt/homebrew/var/log/dolt-error.log</string>
</dict>
</plist>
EOF
```

Load and verify the service:

```bash
launchctl load ~/Library/LaunchAgents/com.local.dolt-server.plist
mysql -h 127.0.0.1 -P 3307 -u root -e "SELECT 1"
```

Point beads at the central server:

```bash
export BEADS_DOLT_SERVER_PORT=3307
```

Manage the service:

```bash
# Stop
launchctl unload ~/Library/LaunchAgents/com.local.dolt-server.plist

# Restart
launchctl unload ~/Library/LaunchAgents/com.local.dolt-server.plist
launchctl load ~/Library/LaunchAgents/com.local.dolt-server.plist

# Check logs
tail -f /opt/homebrew/var/log/dolt.log
```

## Advanced Dolt Usage

The `dolt` CLI can operate on the database directly (data directory `.beads/dolt/`):

```bash
cd .beads/dolt
dolt branch feature-x && dolt checkout feature-x   # branching
dolt log                                           # time travel
dolt diff main feature-x                           # diff
dolt blame issues
```

## See Also

- [Sync Concepts](/core-concepts/sync-concepts) - the model behind cross-machine sync
- [Sync Setup Guide](/getting-started/sync-setup) - sync across multiple computers
- [Federation Setup Guide](/multi-agent/federation) - peer-to-peer federation
- [Configuration](/reference/configuration) - full configuration reference
- [Git Integration](/reference/git-integration) - git worktrees and protected branches
- [Troubleshooting](/reference/troubleshooting) - general troubleshooting
