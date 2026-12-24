# ADR-92829: Run Whole-Workflow Checks After the Workflow Is Assembled

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92829, issue #92825

## Context

The compiler runs more than a dozen engine, model, and tool checks before the workflow is complete. In `resolveWorkflow` (`pkg/workflow/compiler_orchestrator_workflow.go`), these run before jobs, safe outputs, triggers, and defaults are added. Some checks need those sections. For example, the unsupported language-server check (`validateLSPSupport`) receives a workflow with no jobs or safe outputs. If it ever needed either one, it would find nothing and stay silent.

Forces, taken from issue #92825 and the PR diff:

- Whole-workflow checks must receive a finished workflow.
- A warning shown today must still appear when a later setting is invalid and compilation fails. The PR body's example is the unpinned engine version warning, which could be lost when an earlier telemetry error stops compilation.
- Model checks must see the model as the author wrote it, not as routing or experiments change it later.
- Tool checks must distinguish what the author wrote from what defaults added.
- No warning or error may be lost or reworded, and warnings keep their order. The first error shown may change.
- Lock files must stay byte-for-byte unchanged.

Not inferable from PR evidence: whether external engines registered from outside this repository depend on the current check order. The diff keeps a partial-workflow adapter for them, but it does not show their behavior.

## Decision

Split workflow validation into two phases.

1. **Authored-settings phase (early, in `resolveWorkflow`).** Checks that read only what the author wrote run first. They use the authored `EngineRun` view (`workflowEngineSettings(source)`). This phase covers the model alias map, Codex and Copilot model compatibility, engine alias resolution, Copilot integration model availability, the Claude-on-Copilot settings override, unknown configured models, routed sub-agent warnings, the engine setup checks in `validateAuthoredEngine` (including run-install-scripts, engine version, fallback models, and Pi sub-agents), the inlined-imports check, and the tool configuration checks.
2. **Whole-workflow phase (late, in `populateWorkflowBuildContext`).** After `assembleWorkflow` builds the candidate workflow, `validateWorkflowEngineSettings` runs the checks that need the finished workflow, including durable execution, LSP support, harness script, driver, MCP timeouts, and the Copilot SDK checks. Durable validation takes the authored concurrency value as an explicit argument.

Narrower inputs:

- Early checks take only the values they read: `validateEngineVersion(*EngineRun)`, `validatePiSubagents(*EngineRun)`, `validateWorkflowToolConfigurations(path, tools, name, features, gateway)`, and `routingModels{run, agents}` for sub-agent model warnings.
- Built-in engines (Claude, Codex, Gemini, Copilot, Pi, Agy, and behavior-defined) decide the web fetch fallback from `agentrun.WebFetchSettings(...)`. Other engines keep the partial `WorkflowData` adapter.

## Alternatives Considered

1. **Keep every check before assembly, as today.** Rejected. Whole-workflow checks see no jobs, safe outputs, triggers, or defaults, so they can miss problems (issue #92825).
2. **Move every check after assembly.** Rejected. A later compile error would hide warnings the author needs, which the issue forbids. Model checks would also see a rewritten model instead of the one the author wrote.
3. **Build a partial workflow for every engine to answer the web fetch question.** Rejected for built-in engines. The issue asks that they decide from the values they need. The partial workflow remains only for engines registered from outside.

## Consequences

**Positive**

- Whole-workflow checks, such as LSP support, see the finished workflow and can react to jobs and safe outputs.
- Authored-setting warnings still print before any later error, and model checks see the model as written.
- Built-in engines no longer build a partial workflow just to answer the web fetch question.

**Negative**

- When a workflow has several errors, the first one shown can change. The issue accepts this, but users comparing old and new output will see different first errors.
- Checks are now split between `resolveWorkflow` and `populateWorkflowBuildContext`, with narrower input types (`routingModels` and `*EngineRun` views). Future checks must be placed in the correct phase.
- External engines still use the partial-workflow adapter, so the original hazard remains for them.
- Lock files must stay byte-for-byte unchanged. The PR diff does not show a lock-file comparison, so this must be verified before merge.
