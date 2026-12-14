# Use narrow role-specific execution inputs for standalone Decisions and custom graders

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88379](https://github.com/github/gh-aw/pull/88379)
- **Issue:** [#88376](https://github.com/github/gh-aw/issues/88376)

## Context

Compiler helpers that emit workflow steps receive a full `*WorkflowData` even when a step should see only a small part of the workflow. Two execution paths show the problem:

- **Standalone evals Decisions and the routing judge** used `buildEvalsDecisionData`, which fabricated a partial `WorkflowData` (with `IsEvalsRun`, the workflow's `Permissions`, and a `TokenBroker` slice). This kept engine and firewall helpers from inheriting the main agent's tools, MCP servers, or harness settings. The credential choice was then re-derived from that fabricated object.
- **Deterministic JavaScript custom graders** run downstream of conclusion without write credentials. `buildCustomGradersJob` took full workflow data and omitted authentication and OTLP configuration by convention, with a comment as the only guard. Its setup step also used a hand-built `WorkflowData{Name, ParsedFrontmatter}`.

Both paths depend on callers remembering what to leave out. A single shared struct with optional fields would still let a caller populate a forbidden field by accident (issue #88376).

Constraints:

- Generated workflow YAML must not change.
- Main-agent execution, threat detection, and `skip-if-decision` stay on their current paths in this PR. Issue #88376 lists them as follow-up work.

## Decision

1. **Three narrow input types.**
   - `DecisionsInput` (`pkg/workflow/evals_steps.go`) holds `model`, `questions`, `provider`, `baseURL`, and `apiKey` only. It has no tool, MCP, or harness fields. `buildEvalsDecisionData` returns it and selects the credential once.
   - `GraderJobInput` (`pkg/workflow/compiler_custom_graders.go`) holds the workflow name, action tag, setup reference, artifact prefix, and manifest env. It has no authentication or telemetry fields. `newGraderJobInput` builds it, and `buildCustomGradersJob` takes it instead of `*WorkflowData`.
   - `EngineRun` (`pkg/workflow/engine_run.go`) describes one engine invocation. `newMainEngineRun` projects it from `WorkflowData`. This establishes the contract for follow-up migrations without changing main-agent or threat-detection execution in this PR.
2. **Remove synthetic workflow construction.** Standalone Decisions and custom graders no longer build a partial `WorkflowData`. Setup-step rendering is split into a `setupStep` value and `renderSetupStep`. `setupWorkflowEnv` emits the workflow name and ref env lines.
3. **Pass pins explicitly.** Helpers that need only an action pin (`buildEvalsDecisionSteps`, `buildParseEvalsResultsStep`, `buildRoutingJudgeStep`, `renderTokenBrokerRequestStep`, `renderBrokerInvalidationStep`) take a resolved `scriptPin` and the input, not `*Compiler` plus `*WorkflowData`.
4. **Test exclusion.** `TestStandaloneInputsExcludeAgentCapabilities` configures agent tools, MCP servers, custom harness retries, extra network and sandbox mounts, budgets, skip-if-decision questions, telemetry, and workflow authentication. It then asserts that the Decisions and grader inputs are unchanged by those settings.

## Alternatives Considered

1. **Keep the synthetic `WorkflowData` for Decisions and filter inside helpers.** This was the previous pattern. Rejected because callers must remember which fields to omit, and the type does not prevent later changes from passing agent settings.
2. **One shared execution struct with optional fields for all roles.** Rejected because optional fields let any caller set a forbidden field, such as tools or workflow auth on a grader (issue #88376).
3. **Pass full `*WorkflowData` to graders and omit auth and telemetry at the call site.** This is the previous grader behavior, guarded only by a comment. Rejected for the same reason: the guard is a convention, not a type.

## Consequences

**Positive**

- Standalone Decisions receives only the chosen provider credential, model, and questions. Custom graders have no fields for workflow authentication or telemetry.
- Decisions credential selection lives in one constructor. YAML-emitting helpers take plain values and are easier to test without a compiler instance.
- Repository recompilation confirmed no workflow lock-file drift.

**Negative**

- `EngineRun` lands before its consumers. Until main-agent and threat-detection execution migrate, it is exercised only by tests, and two engine-input shapes coexist.
- Setup rendering now takes explicit values for script, development, and release modes. The full workflow and minimal grader call sites must supply the same name and ref values as before.
- A new setting that graders or Decisions need must be added as an explicit field on the narrow type. This is intended, but it adds a step to future changes.

Reviewed by the PR author.
