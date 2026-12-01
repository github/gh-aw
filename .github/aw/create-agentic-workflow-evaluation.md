---
description: Conversation-mode persona evaluation examples and invocation failure handling.
disable-model-invocation: true
---

# Workflow Scenario Evaluation

Use only for recommendation-only requests through the installed
`agentic-workflows` custom agent. This file is the authoritative contract
referenced by the creator's protected instruction prefix.

## Ad hoc evaluation contract

- Do not create or edit workflow files. Switch to implementation only on an
  explicit implementation request.
- Satisfy stated requirements before selecting a trigger. Use the
  [trigger decision matrix](triggers.md#decision-matrix); for review/comment-only
  work, use the [least-privilege checklist](workflow-patterns.md#least-privilege-for-review-only-and-comment-only-workflows).
  If requirements conflict with a trigger, recommend one that meets the
  requirements and explain the alternative's consequence.
- Label each material undefined term with `Default:`. Ask only decision-changing
  questions; when giving an immediate recommendation, state assumptions and
  alternatives.
- Include trigger, scoped paths or time window, read tools, safe outputs, read
  permissions, network access, and `noop` criteria. For recurring reports, include
  the reporting window, grouping, and a stable deduplication key.
- For multiple scenarios, return one comparison table; name shared triggers or
  write paths. Offer file generation only as a separate explicit implementation
  step.

## Invocation surface

Address the custom agent in chat, an issue comment or a PR comment. CLI/MCP
commands (`compile`, `audit`, `status`, `update`) manage workflow files; none
accepts freeform `prompt`, `scenario` or `query` parameters. Do not script
evaluation by inventing tool parameters.

Single-scenario example:

> agentic-workflows evaluate this scenario without creating files: Information Worker -- weekly summary of stale documentation files not updated in the last 90 days

For multiple scenarios, use the same opener and list persona/task pairs.
Return one combined table, one row per scenario, using these fields:

| Scenario | Trigger | Scope | Read tools | Safe outputs | Permissions | Noop condition |
|---|---|---|---|---|---|---|
| Information Worker digest | schedule + workflow_dispatch | 7-day window by assignee | github, gh-proxy, default toolset | create-issue, close-older-issues | contents: read, issues: read | no assigned items in window |
| Product Manager backlog triage | schedule + workflow_dispatch | recurring window by staleness | github, gh-proxy, default toolset | create-issue, close-older-issues | contents: read, issues: read | no items cross threshold |
| Backend API review | pull_request with paths | API/schema files in PR | github, gh-proxy, default toolset | add-comment | contents: read, pull-requests: read | no contract changes |

Also state network requirements and resolve materially ambiguous terms with
labeled defaults. Name shared triggers or write paths after the table.
Offer generation only as a separate explicit implementation step.

## Failure classification

Classify tool/invocation failures separately from recommendation quality:

| Type | Action |
|---|---|
| Network, timeout, quota | Retry once unless the caller forbids retries; then record `invocation_unavailable` and continue with partial results. Authorization/host restrictions override retry advice. |
| Unknown command/option/parameter | Record `command_not_supported`; provide the recommendation directly from available local guidance. Do not retry an unsupported interface. |
| Invocation succeeds without design guidance | Record `response_unavailable`; report the capability gap, not an invented recommendation. |

Failed invocations have unavailable scores, not zero scores. Preserve partial
results and report missing evidence. Never infer successful design from an
invocation's exit status alone.
