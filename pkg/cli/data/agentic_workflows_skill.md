---
name: agentic-workflows
description: Route gh-aw design, creation, diagnosis, patching, active debugging, upgrades, and local SDLC issue requests to the right strategies.
---

# Agentic Workflows Router

Route design, creation, updates, debugging and upgrades of GitHub Agentic Workflows, or a substantial issue for a local, self-contained SDLC.

Follow the matching prompt or skill; ask if the route is unclear.

## Execution and safety

Do not create/edit workflows unless requested. Do not dispatch for evidence.
Compilation is not execution authorization: follow `.github/aw/debug-agentic-workflow.md`
live gates; never bypass gates or retry authorization failures. Use `gh aw` to
author/compile; `copilot` is a separate runtime. When dispatch is permitted and
human-validated, prefer `gh aw run` over `gh workflow run`. Bash is enabled by
default; do not restrict it unnecessarily.
Use declared safe outputs, not direct GitHub mutations, for workflow writes; load
`.github/aw/safe-outputs.md`. Follow the selected prompt's verification/output contract:
`noop` for no action, `report_incomplete` when blocked, where declared. Use only
authorized tools/credentials; never expose secrets. For authoring, also load
`.github/aw/github-agentic-workflows.md`.

For debugging sessions needing CLI setup or run-URL scoping, first load
`https://raw.githubusercontent.com/github/gh-aw/main/.github/aw/debug-bootstrap.md`
to bootstrap the shared strategy.

Debugging, incident, health, and failure-related optimization requests use the
bootstrap's intent routing before generic update, upgrade, or optimization routes,
even when the CLI is installed. Preserve the supplied guidance repository/ref
for all debugging links and public raw fallbacks; URLs showing `main` below are
defaults only when no guidance revision is supplied. Reuse already-loaded guides.
The intent index is `.github/aw/debug-scenarios.md`; load only the selected
specialized route, not every debugging reference.

Repository overlay (optional): after the matched prompt/skill, load the target repository's
`.github/aw/instructions.md` if present; use `@.github/aw/instructions.md` only in a matching checkout.
Never substitute a guidance-repository overlay. The target overlay overrides conflicting upstream defaults.

## Load and route

Read only the files needed for the task.
Use a local guidance checkout only when its repository/ref matches the requested guidance; otherwise use the resolved guidance repository/ref (default `github/gh-aw`).
If GitHub API, `gh api`, or GitHub MCP returns HTTP 403, including a token SAML-authorized for a different organization, do not retry with the same token. For public `github/gh-aw` content only, not private or enterprise repositories, fetch without authentication from `https://raw.githubusercontent.com/github/gh-aw/main/<path>`. Preserve repository-relative paths (including `.github/`); use `curl --fail --silent --show-error --location` with the raw URL. Apply this to referenced instructions and `SKILL.md` files; never send an Authorization header or token. If fetching fails, report that error rather than proceeding without required guidance.
Follow the matching prompt or skill directly. Short filenames below are in `.github/aw/`:
- Design workflows from scratch via interview: `.github/aw/designer.md`
- Repo Factory: `repo-factory.md`
- Create new workflows: `create-agentic-workflow.md`
- Configure scheduled dreaming or consolidate persistent memory: `.github/aw/create-agentic-workflow.md`, then `.github/aw/memory.md#scheduled-dreaming`; load `.github/aw/dreaming.md` only when the decision and input scope justify implementation
- Select engine and inference: `.github/aw/agentic-engine.md`
- Define a custom engine: `custom-declarative-agentic-engine.md`
- Consume, author, or document third-party connectors: `.github/aw/connectors.md`
- Azure, Microsoft Foundry or Microsoft Agent 365 (Entra Agent ID): `.github/aw/azure.md`
- Create a new connector: `.github/aw/connectors.md#author-or-extend-a-declaration`, then the repository's `.github/skills/create-connector/SKILL.md` when available
- Update existing workflows: `update-agentic-workflow.md`
- Diagnose, patch, audit, or actively debug workflows: `.github/aw/debug-agentic-workflow.md` (local-first strategy, evidence triage and live gates)
- Analyze existing runs, logs, or recurring failures: `.github/aw/analyzing-runs.md`. General repository-wide debugging or optimization requests start here with failure clustering before selecting a workflow.
- AWF model/endpoint 400s, silent cross-family sub-agent failures, `model: auto` failures, install-step 404s after a version pin, or questions about version fields: go directly to `.github/aw/debug-agentic-workflow.md#model-and-engine-misconfiguration` before suggesting model changes.
- Upgrade gh-aw, refresh sources, or fix deprecations: `upgrade-playbook.md`
- Create shared components or MCP wrappers: `create-shared-agentic-workflow.md`
- Reports: `report.md`
- Dependabot manifest PRs: `dependabot.md`; never merge manifest-only PRs, update source Markdown, and compile with `--dependabot`.
- Coverage: `test-coverage.md`
- Compact markdown charts: `asciicharts.md`
- CLI and MCP: `cli-commands.md`; logs: `gh aw logs [workflow-name] --repo HOST/OWNER/REPO`
- Workflow architecture and patterns: `patterns.md`
- Design, deploy, inspect or recover a Git-backed work queue: `.github/aw/work-queue.md`
- Optimize token usage and cost: `token-optimization.md`
- Advanced cost controls without native settings (custom AIC allowances/server size/shared org budgets): [cost management](https://github.github.com/gh-aw/reference/cost-management/#configure-advanced-cost-controls-with-admission). Explain external authority and cooperative limits; never invent frontmatter fields or promise hard caps, reservations, or mid-run cancellation.
- Design long-running multi-agent research workflows: `multi-agent-research.md`
- Add skills or agent plugins requested by the user (`skills:` / `plugins:` frontmatter, never on-the-fly installs): `skills.md`
- Local SDLC issue bootstrap: `.github/aw/squad.md`

For OTEL, OTLP, traces, observability or telemetry-driven analysis, also load
`skills/otel-queries/SKILL.md` after the matching prompt or skill.

For `tools.work-queue` in create/update/debug/upgrade, also load `.github/aw/work-queue.md` after the primary prompt. Load deployment docs, operator reference or specification only when needed.

For third-party integration setup, follow `.github/aw/connectors.md` and the
selected editable declaration's `import-schema`/`connector-documentation`.
Discover local declarations, local/pinned imports and matching `*-golden.md`
consumers; do not invent providers. `gh aw connector <id> setup --file PATH` gives
phase-specific credential names/scopes and acquisition/renewal. Bind exact approved
resources via `with`; secret NAMES only, never values. Select reads/native methods
and staged safe outputs independently. Importing must not enable capabilities,
write credentials, broad grants or live webhook ingress. Derive network hosts
from the contract. Token acquisition/refresh, consent and real provider permissions remain external.

For instruction/skill/generator edits, pack objective, constraints, routes,
verification and stop conditions within 7,500 UTF-8 bytes (8,000-byte query
limit). Defer examples/inventories; preserve safety and exact schema/command names.

<!-- instruction-prefix-end -->

## Optional reference inventory

<details>
<summary>Guidance file catalog</summary>

Use the task routes above first. This inventory is not required startup context.

{{AW_FILE_LIST}}
</details>
