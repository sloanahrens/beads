# Security Policy

## Reporting Security Issues

If you discover a security vulnerability in bd, report it privately to the operator by running `gt escalate -s HIGH`. Do not open a public issue.

This route works only for someone with town access, because `gt escalate` is a town command. The operator can revisit it if outside reporters matter.

A report about upstream beads code goes to upstream's security advisory page at github.com/gastownhall/beads (Security tab).

Please include:
- Description of the vulnerability
- Steps to reproduce
- Potential impact
- Suggested fix (if any)

We will respond as soon as the operator sees the escalation.

## Malicious "fix" attachments in issues, PRs, and discussions

Automated spam accounts have been posting on newly-opened issues across GitHub —
including in this project — with a friendly, issue-specific message and an
attached archive (for example a file named like `*_fix.zip`, `fix_win.zip`, or a
"patched build") that claims to solve your problem. **These files are malware. Do
not download or run them.**

How to stay safe:

- **Official builds and releases come only from this repository's
  [Releases](https://github.com/gastownhall/beads/releases) page** and the project's documented install
  instructions. Maintainers will never ask you to download a zip or executable
  posted in an issue, pull request, or discussion comment.
- A link that points to `github.com/user-attachments/files/...` is a file
  someone attached to a comment — it is **not** a vetted release asset, even
  though the URL is hosted on `github.com`.
- Be especially wary of a brand-new account offering a "fix" as a download
  within minutes of your post, or telling you to run an install command for a
  package or module that is not an official project source.

If you see one of these comments, please **report it** (the comment's `...` menu
→ *Report content*) and do not click the attachment. Note that deleting the
comment does not remove the uploaded file from GitHub's servers, so also report
the attachment to GitHub Support so it can be taken down.

## Security Considerations

### Database Security

bd stores issue data locally in a Dolt database (`.beads/dolt/`), which is gitignored.

**Important**:
- Do not store sensitive information (passwords, API keys, secrets) in issue descriptions or metadata
- Issue data is gitignored, but `bd dolt push` publishes it to your Dolt remote (for a git remote, under `refs/dolt/data`), where it is visible to anyone with access to that remote
- bd does not encrypt data at rest (it's a local development tool)
- The `.beads/` directory contains server state files (PID, port) and should have restrictive permissions (0700) to prevent other local users from tampering with process lifecycle

### Git Workflow Security

- bd uses standard git operations (no custom protocols)
- Export/import operations read and write local files only
- No network communication except through git and the Dolt dependency (see Network & Privacy below)
- Git hooks (if used) run with your local user permissions

### Network & Privacy

Beads is local-first — the beads codebase itself contains no telemetry,
analytics, or outbound network calls.

However, the **Dolt** database engine (a beads dependency) collects usage
metrics by default, contacting `doltremoteapi.dolthub.com` even when no
remotes are configured.

To disable Dolt metrics collection, use either method:

```sh
# Method 1: Dolt config (persistent)
dolt config --global --add metrics.disabled true

# Method 2: Environment variable (per-session or export in shell profile)
export DOLT_DISABLE_EVENT_FLUSH=1
```

To verify, block `doltremoteapi.dolthub.com` in your firewall or DNS — beads
continues working normally with no degradation.

### Issue Content and AI Agents

- Issue titles and descriptions may contain arbitrary content, including ANSI escape sequences, control characters, or prompt injection payloads aimed at AI agents
- Consuming agents should treat all issue content as untrusted input
- The `--json` output flag provides structured data that separates metadata from free-text content
- beads does not execute or interpret issue content; it is stored and displayed only
- Sync is user-initiated (`bd dolt push`, `bd dolt pull`); bd sends nothing to a remote unless you run a sync command

### Command Injection Protection

bd uses parameterized SQL queries to prevent SQL injection. However:
- Do not pass untrusted input directly to `bd` commands
- File paths are validated before reading/writing

### Dependency Security

bd has minimal dependencies:
- Go standard library
- Dolt (version-controlled SQL database)
- Cobra CLI framework

All dependencies are pinned via `go.sum` and verified with `go mod verify`. Renovate (or Dependabot) monitors for known vulnerabilities. Run `go mod verify` locally to check integrity.

## Supported Versions

We provide security updates for:

| Version | Supported          |
| ------- | ------------------ |
| main    | :white_check_mark: |
| < 1.0   | :x:                |

## Best Practices

1. **Don't commit secrets** - Never put API keys, passwords, or credentials in issue descriptions
2. **Review before sharing** - Check issue content before sharing project details
3. **Use private repos** - If your issues contain proprietary information, use private git repositories
4. **Validate git hooks** - If using automated export/import hooks, review them for safety
5. **Regular updates** - Keep bd updated with your package manager, or re-run the install script from [docs/getting-started/installation.md](docs/getting-started/installation.md).

## Known Limitations

- bd is designed for **development/internal use**, not production secret management
- Issue data is stored in plain text in the Dolt database
- No built-in encryption or access control (relies on filesystem permissions)
- No audit logging beyond git history

For sensitive workflows, consider using bd only for non-sensitive task tracking.

## Security Updates

Security updates will be announced via:
- GitHub Security Advisories
- Release notes on GitHub
- Git commit messages (tagged with `[security]`)

Subscribe to the repository for notifications.
