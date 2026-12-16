# Select threat detection settings by execution role

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88627](https://github.com/github/gh-aw/pull/88627)
- **Issue:** [#88610](https://github.com/github/gh-aw/issues/88610)

## Context

Threat detection runs as a separate engine invocation. It reuses the engine and AWF firewall builders that the main agent uses, so it needs its own settings for model, network, budgets, retries, and mounts.

Before this change, the detection role was inferred in two ways:

- `isDetectionRun` (`pkg/workflow/run_phase.go`) returned true when `WorkflowData.IsDetectionRun` was set, or when `SafeOutputs == nil` and the run was not an evals run. A main agent without safe outputs was therefore classified as detection.
- Engine helpers for Claude, Codex, and Copilot chose their model environment variable from that inference.

Detection settings were also built in two places. `buildThreatDetectionWorkflowDataWithPins` cloned a partial `WorkflowData`, and the inline path (`buildDetectionEngineExecutionStep`) and the bundled path (`buildExternalDetectorExecutionStep`) each overwrote fields on that clone. Budgets, harness retries, network grants, model resolution, API target inheritance, and Pi model-prefix stripping were duplicated. A sandbox, network, or budget field added to one path could be missed in the other, and the clone could drop new policy fields without a compile error.

Constraints from the linked issue (#88610):

- Detection YAML, firewall configuration, and environment variables must stay the same for every supported detection engine.
- Main-agent execution and the remaining mode flags stay on their current paths. They are follow-up work.

## Decision

1. **Use the explicit run phase as the only role check.** `workflowRunPhase` returns `agent`, `detection`, or `evals`. The `isDetectionRun` helper and its `SafeOutputs == nil` fallback are removed. Engine helpers switch on the phase, for example `getClaudeModelEnvVar` and `getCopilotModelEnvVar`.
2. **Build every detection run through one constructor.** `Compiler.newDetectionEngineRun(data, engine, path)` builds an `EngineRun` for both `inlineDetection` and `bundledDetection`. The `EngineRun` type gains a `phase`, a `detectorPath`, and detector-only fields. Shared renderers still receive a `WorkflowData`, but it is projected from the run by `detectionSetupData` and `detectionRenderData` and is not cloned from the main workflow.
3. **List inherited and overridden settings explicitly.**
   - Inherited: the selected AWF sandbox baseline, cache-miss guardrails, default AI-credit pricing, and blocked domains from the resolved network policy. Model aliases, API target, and engine environment overrides are inherited only when the detector uses the same engine. The legacy bundled path retains the sandbox version without emitting legacy firewall arguments.
   - Overridden: fixed detector egress, detector-specific tools (`bash` and, for bundled Gemini, `edit`), no main-agent mounts or MCP servers, detector-specific retry and model settings, and Pi provider-prefix stripping. The detector's prepared environment bindings determine Gemini's run-step allowlist.

## Alternatives Considered

1. **Keep the cloned partial `WorkflowData` and add fields by hand.** Rejected. Each new sandbox, network, or budget setting must be remembered in two places, and a missed field silently changes the detector's policy.
2. **Keep `SafeOutputs == nil` as the detection signal and add an explicit flag only where needed.** Rejected. This leaves two sources of truth and makes the role depend on unrelated configuration. A main agent without safe outputs would keep resolving detection model variables.
3. **Inherit the full main `WorkflowData` and deny-list the fields the detector must not use.** Rejected. A deny-list fails open for any new main-agent grant, such as a new network allowance or MCP server, that is not yet on the list. That is the failure mode this change is meant to prevent.

## Consequences

**Positive**

- Inline and bundled detection share one constructor. Duplicated setup for budgets, harness retries, network grants, model resolution, and API target inheritance is removed from both execution paths.
- The detection role is explicit. Role selection no longer depends on whether safe outputs are configured.
- Tests state the role directly (`IsDetectionRun: true`) and cover a main agent with no safe outputs. Environment bindings are copied at the render boundary so setup cannot change either the authored overrides or the next projection of the same run.
- Recompiling repository workflows produced zero lock-file changes.

**Negative**

- **Behavior change:** a main-agent run presented to a renderer without safe outputs now selects the agent model variable (`GH_AW_MODEL_AGENT_*`) instead of the detection variable. Tests exercise that case directly; checked-in workflow output is unchanged.
- Inheritance is now an allow-list. A new setting that detection should inherit must be added to `newDetectionBase` or `newDetectorSetup`. A missed field under-inherits instead of over-inheriting. The inherit-list tests are the guard.
- Shared renderers still need a projected `WorkflowData`. The `IsDetectionRun` input flag remains until the follow-up migration.

Reviewed by the PR author.
