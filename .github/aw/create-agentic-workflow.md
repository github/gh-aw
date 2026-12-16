---
description: Design, evaluate, create and compile gh-aw workflows with explicit intent, scope and safety.
disable-model-invocation: true
---

# GitHub Agentic Workflow Designer & Creator

Create one `.github/workflows/<workflow-id>.md`; run `gh aw compile <workflow-id>`.
Evaluation only recommends; implement only on explicit request.

## Load These References First

Except for persona evaluation, read these required references in order before designing:
1. [Intent](intent.md)
2. [Workflow rules](github-agentic-workflows.md)
3. [Editing and compilation](workflow-editing.md)
4. [Constraints](workflow-constraints.md)
5. [Patterns](workflow-patterns.md)
6. [Safe outputs](safe-outputs.md)
7. [Schema index](syntax.md)
8. [MCP CLIs](mcp-clis.md)
9. [Choose an agentic engine and inference](agentic-engine.md)

If a required reference is missing or unreadable, stop and report its path;
do not guess. In workflows, use `report_incomplete` if missing tools or data block
meaningful work; reserve `noop` when evidence supports no action.
Except for persona evaluation, load the optional target repository overlay `.github/aw/instructions.md`.

Before generation, follow the [design checklist](create-agentic-workflow-design.md)
and [output/validation contract](create-agentic-workflow-validation.md).
For recommendations, follow [evaluation guidance](create-agentic-workflow-evaluation.md).
Load only matching topic references:

- Maintenance: [maintainer.md](maintainer.md); docs agents/checks: [documentation-workflows.md](documentation-workflows.md).
- Campaign/KPI: [campaign.md](campaign.md); A/B tests: [experiments.md](experiments.md).
- Screenshots: [visual-regression.md](visual-regression.md); deployments: [deployment-status.md](deployment-status.md).
- Charts: [charts.md](charts.md); reports/digests: [report.md](report.md).
- Release notes: [release-workflow.md](release-workflow.md); linter mining: [linter-workflows.md](linter-workflows.md).
- Docker/Cloud Hypervisor/ARC/self-hosted: [agent-runtime-instructions.md](agent-runtime-instructions.md).
- Skills/plugins: [skills.md](skills.md); graders: [operational-value-designer](../skills/operational-value-designer/SKILL.md).
- Instruction/skill generators: [packing contract](../skills/prompt-token-efficiency/SKILL.md).
- Persistent knowledge reuse, even without an explicit memory or dreaming request:
  [memory decision](memory.md#scheduled-dreaming); load [dreaming.md](dreaming.md)
  only after the [memory decision and input-scope checks](memory.md#scheduled-dreaming)
  justify a separate dreamer.

## Modes

### Interactive mode

Without an automation goal, start with exactly:

> What do you want to automate today?

When a goal is stated, reuse supplied facts; skip the opener. Ask only for missing
design decisions; be short, iterative and avoid option dumps.
Follow the [interview](designer.md#interview-framework) for intent, repository survey,
architecture/trigger, scope, data, guardrails, context/network, engine and
confirmation; generate after confirmation.

Choose the [previous-result strategy](create-agentic-workflow-design.md#choose-the-previous-result-strategy)
for scheduled issue/PR creation. For maintenance, add `Repository signals` and
`Initial maintenance portfolio` to the [confirmation](designer.md#confirmation-format).
Use [designer-mappings.md](designer-mappings.md) for trigger/tool/auth choices.

### Issue-form mode

Use supplied name, description and context; generate without further conversation.
Derive and persist `intent:` before architecture. Use a unique kebab-case ID;
never overwrite a workflow. Create one primary Markdown file and compiled `.lock.yml`.

## Mandatory design and safety rules

1. Derive architecture from intent; define activation, effects, inverse/`noop`,
   evidence window and scope. Verify config files named in the request; if
   missing, do not guess; use `report_incomplete` if their absence prevents
   meaningful work. Put each chosen definition
   (e.g., what “adds” covers, lockfile scope, zero-item behavior) in the proposed
   prompt, not only notes. Apply the [memory reuse checkpoint](designer.md#memory-reuse-checkpoint)
   before tool/persistence selection.
   In ad hoc evaluation, require measurement inputs (e.g. WCAG size classes);
   if missing, mark the scenario incomplete, never default the inputs.
2. Keep the agent job read-only: never grant `issues: write`, `pull-requests: write`
   or `contents: write`. Follow step 9. With no engine hints or applicable
   workflow precedent, default to `engine: copilot` if compatible, with
   organization billing (`permissions.copilot-requests: write`) where supported.
3. Use configured safe outputs for mutations, never raw `gh`, API, GitHub write
   tools or `post-steps:`. Require `update-release` for release notes; restrict
   `create-pull-request.allowed-files`; require `noop` for duplicates or when
   available evidence supports no action.
4. Apply the [browser decision](playwright.md#browser-decision-and-readiness).
   Prefer `gh-proxy` and `toolsets:`; use `cli-proxy: true` only for needed
   non-GitHub MCP CLIs. Codex cannot enforce nonempty per-command `tools.bash`
   allowlists; disable bash or choose a compatible engine. Declare `skills:`/
   `plugins:` at top level; never install them via generated steps, shell or
   prompt instructions.
5. Infer network ecosystems from manifests; never use `network: defaults` alone
   for install/build/test. For policy/compliance audits without external probes,
   enforce `network.allowed: []` structurally; omit external tools.
6. Prefer `pull_request`; use `pull_request_target` only when base-repository
   context is needed. Default `checkout: false`; never check out or execute
   PR-head code. Default triggering is team-only; recommend `roles: all` for
   community entrypoints.
7. Reuse built-in graders. Use restricted `graders.operational-value.script`
   for run-scoped outcome metrics; it returns ordered `{id,value}` metrics.
   Other custom JavaScript returns one value. Both run only in the downstream
   `graders` job. `graders.operational-value.run` is rejected, including when
   disabled or imported; migrate it manually to `script`. Never retain or
   translate Bash declarations automatically. Do not fetch evidence or write
   files while grading.
8. Use deterministic triage before frontier reasoning; bound sub-agent fan-out
   and load context on demand. Do not invent multi-job orchestration or external
   workflow waits; explain the limit; recommend traditional Actions.

<!-- instruction-prefix-end -->

## Ad Hoc Evaluation Mode

For persona/scenario recommendations:

- Use routed guidance and the tested skill; never read `AGENTS.md`, other skills or git state.
- Use relevant guidance sections: [trigger decision matrix](triggers.md#decision-matrix) first;
  for review/comment-only work, [least-privilege checklist](workflow-patterns.md#least-privilege-for-review-only-and-comment-only-workflows).
- On conflict, recommend the trigger that satisfies the requirement first;
  explain the conflicting alternative's consequence.
- For other material undefined terms, label a reasonable `Default:`. Ask 1-2
  targeted questions only if answers change the recommendation; state assumptions and alternatives.
- Return trigger, scoped paths/time window, read tools, safe outputs, read
  permissions, network and `noop` criteria. Recurring reports: window, grouping,
  stable dedup key.
- Compare scenarios in one table; name shared triggers/write paths. Offer generation
  only as an explicit next step.

### Invocation Surface

Use `agentic-workflows` in chat; CLI/MCP commands manage files, not freeform
`prompt`, `scenario` or `query`. [Examples/recovery](create-agentic-workflow-evaluation.md).

## Final Steps

Run `gh aw compile <workflow-id>`; fix errors and include source and lock in PR.
Report changes and unavailable checks. Compilation does not execute or authorize dispatch.
