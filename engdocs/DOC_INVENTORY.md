# Documentation Disposition Inventory

Reviewed: 2026-07-07 (paths updated 2026-07-10 for the Mintlify port: user docs now live in the docs/ site tree; this ledger and other internal docs live in engdocs/)

CI cleanup entry added: 2026-05-28

Scope: every Markdown file under `docs/`, including `adr/`, `design/`,
`design/otel/`.

Paths: names under `engdocs/` and `docs/` are written without that prefix (look in `engdocs/`, then in `docs/`); a path beginning `plugins/` is from the repository root.

Evidence bar: retained factual claims must be backed by current CLI behaviour,
current tests, or code that is used by the product. Reference-shaped docs either
need generated/checkable maintenance, or an explicit `Last reviewed:` marker and
freshness source.

## Canonical Seams

| Seam | Canonical docs | Rule |
|---|---|---|
| Architecture | `ARCHITECTURE.md`, `INTERNALS.md`, `architecture/index.md`, `architecture/dolt.md`, `adr/`, `design/` | Durable structure, package boundaries, storage model, and invariants live here. |
| Behaviour/reference | `CLI_REFERENCE.md`, `reference/configuration.md`, `getting-started/ide-setup.md`, `reference/json-schema.md`, `recovery/init-safety.md`, `ERROR_HANDLING.md`, `reference/troubleshooting.md` | CLI/config/runtime contracts live here and need generation or freshness review. |
| User-facing workflow | `getting-started/installation.md`, `getting-started/quickstart.md`, `reference/faq.md`, `getting-started/sync-setup.md`, integration guides, `reference/worktrees.md`, `recovery/uninstalling.md` | Task-oriented user docs live here; avoid duplicating implementation tables unless linked to reference docs. |
| Maintainer/operator | root `RELEASING.md`, `RELEASE-STABILITY-GATE.md`, `LINTING.md`, `PERFORMANCE_TESTING.md`, `CI_TEST_SURFACE_AUDIT.md`, `CI_CLEANUP_PLAN.md` | Maintainer process docs stay active only when tied to current scripts/checks. |

## Reference Freshness

| Doc | Freshness path |
|---|---|
| `CLI_REFERENCE.md` | Generated from `bd help --all`. |
| `plugins/beads/skills/beads/resources/CLI_REFERENCE.md` | Pointer-only doc: must link to live CLI help and canonical generated `docs/CLI_REFERENCE.md`; do not duplicate generated command tables. |
| `reference/configuration.md` | `Last reviewed:` marker tied to `cmd/bd/main.go`, `cmd/bd/config.go`, and `internal/configfile/`. (Mintlify port: absorbed `CONFIG.md`.) |
| `getting-started/ide-setup.md` | `Last reviewed:` marker tied to the `bd init` agent-instructions code, `bd prime`, the AGENTS.md templates, and the Claude Code plugin. (Mintlify port: absorbed `SETUP.md`.) |
| `reference/json-schema.md` | `Last reviewed:` marker tied to `cmd/bd/output.go`, `cmd/bd/errors.go`, and protocol tests. (Mintlify port: was `JSON_SCHEMA.md`.) |
| `recovery/init-safety.md` | `Last reviewed:` marker tied to `cmd/bd/init*.go` safety code and tests. (Mintlify port: was `RECOVERY.md`.) |
| `ERROR_HANDLING.md` | `Last reviewed:` marker tied to current command error exits and JSON error helpers. |
| `LINTING.md` | `Last reviewed:` marker tied to `.golangci.yml`, `scripts/ci/pr-lint.sh`, the `Makefile` wrapper, and CI workflow wiring. |
| `CI_CLEANUP_PLAN.md` | `Last reviewed:` marker tied to the CI audit, workflow files, wrapper scripts, `Makefile`, package manifests, and maintainer decision review. |
| `design/otel/otel-data-model.md` | `Last reviewed:` marker tied to telemetry, Dolt storage, hooks, and AI call sites. |

Follow-up automation should replace marker-only checks with generated or
`--check` blocks where a clean code source exists.

## Active Docs

| File | Disposition | Rationale and evidence |
|---|---|---|
| `core-concepts/adaptive-ids.md` | Keep | Behaviour doc for hash ID scaling; verify against ID generation code before changing numeric claims. |
| `AGENT_SIGNING.md` | Keep | Maintainer/operator convention for agent comment and commit signatures. |
| `adr/0001-multi-remote-approach.md` | Keep | ADR; historical decision record, not a live reference table. |
| `adr/0002-init-safety-invariants.md` | Keep | ADR backing `recovery/init-safety.md` and init safety code. |
| `adr/0003-provenance-event-log.md` | Keep | ADR; historical decision record for the `provenance_events` table and `bd provenance` command group. Status: Proposed pending a maintainer post on issue 4460. |
| `reference/advanced.md` | Keep/revise as needed | User-facing advanced workflows; mixed command examples should defer to generated CLI reference when expanded. |
| `integrations/aider.md` | Keep | User-facing integration guide; evidence is setup/integration behaviour. |
| `reference/antivirus.md` | Keep | User-facing operational note; review vendor/version claims when touched. |
| `ARCHITECTURE.md` | Keep | Primary architecture overview; evidence is current package layout and Dolt-only storage path. |
| `architecture/index.md` | Keep | User-facing architecture overview; the maintainer page is `ARCHITECTURE.md`. |
| `integrations/claude-code.md` | Keep | Design/user guide for Claude setup; paired with `getting-started/ide-setup.md`. |
| `CLAUDE.md` | Revise | Kept as architecture orientation only; command/workflow duplication was reduced in favour of root `AGENTS.md` and `AGENT_INSTRUCTIONS.md`. |
| `CLI_REFERENCE.md` | Keep/generated | Generated command reference from live help output. |
| `CI_CLEANUP_PLAN.md` | Keep as maintainer context | Dated CI policy, measurements, and implementation roadmap; current commands live in workflows and the `Makefile`. |
| `CI_REQUIRED_CHECK_TOPOLOGY.md` | Keep as maintainer context | Implemented workflow design record for aggregate-gate policy; branch-protection and ruleset adoption remain pending. Live job membership and display names come from `.github/workflows/*.yml` and their structural tests; copied wiring and rollout steps are historical snapshots. |
| `CI_TEST_SURFACE_AUDIT.md` | Keep as historical snapshot | Dated test-surface inventory; current commands live in workflows and the `Makefile`. |
| `plugins/beads/skills/beads/resources/CLI_REFERENCE.md` | Keep pointer | Plugin skill resource intentionally points at live CLI sources to avoid duplicate generated command snapshots. |
| `integrations/codex.md` | Keep | User-facing Codex integration guide. |
| `COLLISION_MATH.md` | Keep | Mathematical background; low product drift. |
| `community-tools.md` | Keep | Curated external tools list; external links need periodic review. |
| `reference/configuration.md` | Keep with freshness | Reference doc; reviewed against config and env-var code. |
| `CONTRIBUTOR_NAMESPACE_ISOLATION.md` | Keep | Design/user guide for contributor routing and `BEADS_DIR` behaviour. |
| `integrations/copilot-cli.md` | Keep | Design doc for GitHub Copilot CLI integration; paired with `integrations/github-copilot.md` (VS Code + MCP). |
| `integrations/github-copilot.md` | Keep | User-facing integration guide. |
| `core-concepts/dependencies.md` | Keep | Behaviour doc for graph semantics. |
| `design/dolt-concurrency.md` | Keep | Design note for Dolt concurrency. |
| `design/kv-store.md` | Keep | Draft design note; retain as design seam, not user reference. |
| `design/otel/otel-architecture.md` | Keep | Architecture/design doc for telemetry; reference tables should defer to data model. |
| `design/otel/otel-data-model.md` | Keep with freshness | Reference schema; reviewed against telemetry and emission code. |
| `DOC_INVENTORY.md` | Keep | This disposition and seam inventory. |
| `architecture/dolt.md` | Keep/canonical | Canonical Dolt backend guide. |
| `ERROR_HANDLING.md` | Keep with freshness | Pattern guide with code-linked examples; marker added. |
| `reference/faq.md` | Revise | Opening wording now describes beads as Dolt-powered; stale pre-1.0 status removed. |
| `multi-agent/federation.md` | Keep/canonical | Canonical federation (peer-to-peer sync) guide; moved from root `FEDERATION-SETUP.md`, which is now a stable pointer. Absorbed the duplicate federation section previously in `architecture/dolt.md`. |
| `reference/git-integration.md` | Keep | User-facing git/worktree/hook behaviour. |
| `core-concepts/graph-links.md` | Keep | Behaviour/design doc for graph links. |
| `ICU-POLICY.md` | Revise | Link updated to canonical Dolt doc. |
| `getting-started/installation.md` | Keep | User-facing installation guide; install matrix needs periodic link/version review. |
| `INTERNALS.md` | Keep | Internal architecture/runtime deep dive. |
| `reference/json-schema.md` | Keep with freshness | JSON contract; marker tied to schema constant and tests. |
| `core-concepts/labels.md` | Keep | User-facing label philosophy plus examples; generated CLI handles command reference. |
| `LINTING.md` | Revise with freshness | Zero-issue wrapper contract and CI pin reviewed; marker tied to lint configuration, wrapper, and workflow wiring. |
| `messaging.md` | Keep | Design doc for messaging issue types. |
| `core-concepts/metadata.md` | Keep | Behaviour doc for metadata field semantics. |
| `workflows/molecules.md` | Keep | User-facing workflow concept doc. |
| `multi-agent/coordination.md` | Keep | Agent workflow guide. |
| `multi-agent/multi-repo-migration.md` | Keep | Human migration guide. |
| `reference/observability.md` | Keep | User-facing OTel guide; data-model reference owns schema tables. |
| `PERFORMANCE_TESTING.md` | Keep | Maintainer testing guide. |
| `integrations/claude-code-plugin.md` | Keep | User-facing plugin guide. |
| `PROJECT_CHARTER.md` | Keep | Canonical product scope and boundary policy. |
| `reference/protected-branches.md` | Keep | User-facing protected-branch workflow. |
| `getting-started/quickstart.md` | Keep pointer | Short pointer to website quickstart; low drift. |
| `RECOVERY.md` | Keep with freshness | Runtime recovery playbooks; marker tied to init safety constants/tests. |
| `related-projects.md` | Keep | Curated list of adjacent, non-integration projects; companion to `community-tools.md`. |
| `RELEASE-STABILITY-GATE.md` | Keep | Maintainer release gate policy. |
| `REPO_CONTEXT.md` | Keep | Architecture/behaviour doc for repo context. |
| `multi-agent/routing.md` | Keep | Multi-repo auto-routing design. |
| `getting-started/ide-setup.md` | Keep with freshness | Setup reference; marker tied to setup commands and recipes. |
| `core-concepts/sync-concepts.md` | Keep/canonical | Sync conceptual model (Dolt source of truth, wire format, JSONL export, anti-patterns); linked from `AGENTS.md`, `README.md`, `architecture/dolt.md`, `reference/faq.md`, and `reference/git-integration.md`. |
| `getting-started/sync-setup.md` | Revise | Links now point at canonical `architecture/dolt.md`. |
| `TESTING.md` | Keep/canonical | Sole authority for test commands, test design, and PR-readiness guidance. |
| `workflows/todo.md` | Keep | Behaviour/user guide for `bd todo`. |
| `reference/troubleshooting.md` | Keep | User-facing recovery guide; debug/env tables need freshness review when edited. |
| `UI_PHILOSOPHY.md` | Keep | Design philosophy. |
| `recovery/uninstalling.md` | Keep | User-facing uninstall guide. |
| `reference/worktrees.md` | Keep | User-facing worktree guide. |
