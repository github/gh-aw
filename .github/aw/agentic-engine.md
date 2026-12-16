---
description: Select an existing agentic engine, inference provider, and model or routing policy.
---

# Choose an Agentic Engine and Inference

Decide separately: **agentic engine** (`engine` or `engine.id`), **provider**, and
**model or routing policy**. Verify the combination can run with approved credentials
and data handling. Preserve engine and inference on unrelated updates; revisit
only requested or newly incompatible settings. Stop if required guidance is
unavailable.

## 1. Gather explicit choices

- Honor an engine explicitly requested by the user or recorded in repository-root
  `preferences.md`. Do not infer or recommend an engine from repository signals,
  task conventions, similar workflows, examples, or the current assistant.
- Inspect only repository-owned, non-secret settings needed to validate an
  explicit choice. Do not execute scripts, install tools, or inspect home
  directories, credentials, sessions, or unrelated repos.

## 2. Select the agentic engine

If neither the user nor repository `preferences.md` specifies an engine, do not
recommend or infer one. Omit `engine` and let the compiler apply its default.
If an explicit engine cannot meet a task requirement or policy, explain the
blocker and ask for a decision; do not silently substitute another engine.

Check [engine syntax](syntax-engine.md) and [skills/plugins](skills.md) for
required native instructions, skills, plugins, tools, and transports. Shared
skill format does not imply identical behavior. Native `tools.lsp` servers and
`engine.agent` require Copilot; on other engines, set `tools.lsp.agent: false`
for MCP or structural diffs. Pi lacks `plugins:`. Codex cannot enforce nonempty Bash command
allowlists: disable Bash if feasible or choose another engine. Never weaken
required security controls.

Verify built-in IDs in the engine syntax reference; no import is needed.
For import-based engines, verify the ID and required import in
[engines.json](engines.json). Never invent IDs or capabilities. If no compatible
definition exists, [define a custom engine](custom-declarative-agentic-engine.md)
only on explicit request.

## 3. Select inference

- Honor explicit inference choices and policy. Verify provider compatibility,
  endpoint approval, data handling, and auth for this deployment. Use
  `engine.model-provider` where supported; see engine syntax for qualified
  model IDs or routing. Choose for quality, latency, and cost.
- In the authoring session, if already authorized, list Actions secret names
  only for the target repo and selected environment (`gh secret list --repo
  OWNER/REPO --app actions --json name`; add `--env` for the environment).
  Match documented provider names; never read or log values or report the
  inventory. Matches hint at setup, not access. If listing fails, mark
  availability unknown; do not seek broader access.
- With no clearer inference choice, default to GitHub Copilot inference via
  `permissions.copilot-requests: write` if the engine supports it and the
  organization-owned repo has centralized Copilot billing and Actions token
  access. No PAT or Copilot engine required. Personal repos are ineligible.
  Otherwise omit the permission; use approved inference, including
  `COPILOT_GITHUB_TOKEN` only if PAT-based auth is approved. See
  [authentication](https://github.github.com/gh-aw/reference/auth/#copilot-requests-write-permission).
- If the preferred pair fails a requirement, explain why and identify an
  approved compatible alternative. Never silently switch providers or send
  repo data to an unapproved endpoint. Stop and report if none qualifies.

## 4. Report, record, verify

Report an explicitly selected engine, or that the compiler default applies;
also report provider, model or routing, auth mode, compatibility, and exceptions.
Propose preference changes only when asked. During authorized setup or authoring,
record only explicit preferences in repository-root `preferences.md`, separate
durable preferences from task overrides, and store no credentials, personal
information, or session data. Never persist preferences from a running workflow
or bypass safe outputs.

For implementation, follow creator/updater safety and compile rules. Verify
explicit engine for new workflows, inference configuration, and imports.
Compilation neither proves live access nor authorizes a run.

<!-- instruction-prefix-end -->

## Examples

Same engine, different inference:
[Auto Triage Issues](../workflows/auto-triage-issues.md) uses Codex with GitHub;
[Daily Cache Strategy Analyzer](../workflows/daily-cache-strategy-analyzer.md)
uses Codex with OpenAI.
