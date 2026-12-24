# ADR-92786: Separate Workflow and Engine Run Settings for Model and Sign-In Checks

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92786, issue #92781, ADR-92761 (firewall and sandbox checks), ADR-92765 (engine run and workflow settings)

## Context

Compiler checks for models, providers, fallback models, API targets, and sign-in each have two possible subjects. The subject is either the workflow as a whole (its `WorkflowData` sections) or one engine run, such as the main agent or the threat detector. The two can legitimately differ. For example, the threat detector can use a different inference provider from the main agent.

Before this change, many helpers accepted either a workflow or a run. A workflow argument silently resolved to the main agent's settings. A check meant for the detector could therefore accept the workflow while validating the agent's provider, fallback, or sign-in state.

Forces:

- A detector or sub-agent question must get the same answer logic as the main agent when it asks the same question, but for its own run.
- Existing engine extension points (exported hooks such as `GetCopilotAllowlistTargets`, `ResolveEngineID`, `GetGeminiAPITarget`, and `ComputeAWFExcludeEnvVarNames`) must keep working, according to issue #92781.
- Lock files, warnings, errors, and model routing rules must not change.
- Firewall, sandbox, and tool questions are out of scope.

## Decision

Model, provider, fallback, API-target, and sign-in questions take exactly one subject:

- **Questions about one engine run take that run** (`*EngineRun`). A check about the threat detector receives the detector's run, not the workflow.
- **Questions about the workflow take only the section they read.** For example, a model catalogue check takes the engine section. Where a caller intends the main agent, it converts explicitly (`NewMainEngineRun`, `workflowEngineSettings`) so the choice is visible at the call site.
- **Checks take only what they need.** Validation projects the main agent's run only when the check actually needs the main agent's settings.
- **Exported extension points keep a compatibility layer.** Exported hooks accept either a workflow or a run (`engineInput`, `extensionSettings`) and resolve to a run at the boundary, so existing callers keep compiling and behaving as before.
- **Behaviour is unchanged.** Model routing rules, the generated workflow format, and warnings and errors are not changed by this decision.

Engine-author guidance in `.github/agents/custom-engine-implementation.agent.md` and `pkg/workflow/README.md` is updated to say which subject to pass.

## Alternatives Considered

1. **Keep implicit main-agent resolution.** Helpers that accept a workflow keep choosing the main agent's settings. Rejected because this is the failure described in the PR: a detector check can silently validate the agent's provider.
2. **Require `*EngineRun` everywhere and remove the workflow overloads.** Every helper takes a run, and the workflow overloads are deleted. Rejected because it breaks exported extension points that the issue requires to keep working. Workflow-level checks, such as a model catalogue setting, also have no single run to pass.

## Consequences

### Positive

- A detector question gets the detector's answer. Checks no longer accept a workflow while validating the main agent's provider, fallback, or sign-in state.
- Each check's inputs are visible in its signature, and checks receive only the section they read.
- Engine authors get explicit guidance on which subject to pass, and 25 broad-parameter linter exceptions are removed for functions that now take narrower inputs.

### Negative

- The change is wide: 152 files (687 lines added, 762 removed), including about 200 added test lines, mostly in `pkg/workflow`.
- Two input forms remain at the exported boundary (`engineInput` and the extension wrappers). This compatibility layer must be maintained until extensions migrate.

### Verification status

The PR description reports that focused unit and integration tests passed. This draft does not re-run tests. The acceptance criteria that lock files and warnings and errors are unchanged come from issue #92781 and are not independently verified here.
