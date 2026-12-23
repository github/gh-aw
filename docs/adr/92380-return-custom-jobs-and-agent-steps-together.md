# ADR-92380: Return Custom Jobs and Agent Steps Together

**Date**: 2026-12-23\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92380, issue #92376, ADR-92336

## Context

Custom jobs (`jobs:`) and the agent step groups (`steps`, `pre-steps`, `pre-agent-steps`, `post-steps`) were merged into `WorkflowData` one group at a time. Each `processAndMerge*` method wrote its result into a shared target field. A check that needs the finished lists could therefore run while later groups were still being filled in.

Issue #92376 gives the example of a scan for exposed credentials. That scan must include steps added by an agent's hooks, so it cannot take the finished steps as input if it runs before those hooks are merged.

Imported steps (from shared markdown and `copilot-setup-steps` YAML) are merged with main-workflow steps in a fixed order. Pinned action versions and sandboxed run-step setup must stay the same. Lock files must stay byte-for-byte unchanged. The PR reports that all 384 workflows recompile without lock-file changes.

## Decision

Resolve custom jobs and all agent step groups in one function that returns a value. Apply that value to `WorkflowData` in one place.

- `mergeAgentSection(ctx, name)` returns `(stepList, error)` instead of writing into a target pointer.
- `resolveAgentSteps(ctx)` builds a `resolvedAgentSteps` value. It holds the merged jobs, `steps`, `pre-steps`, engine prerequisites (with pinned `pre-agent-steps`), `pre-agent-steps`, `post-steps`, and the sandboxed-step state. It runs `validateAgentCheckoutCompletion` on the finished `steps` list before returning.
- `applyResolutionResults` copies a `resolvedAgentSteps` value into `WorkflowData`.
- `resolveEnginePrerequisites` clones the engine prerequisite map and returns the updated copy instead of editing it in place.
- The four `processAndMerge*` methods and the `frontmatter` parameter of `extractAdditionalConfigurations` are removed.

Non-goals from the issue still hold: no change to where steps run, how hooks work, or which imports are allowed.

## Alternatives Considered

- **Keep the in-place writes and run checks after the last write.** This is the smallest change. Correctness would depend on call order, and every new check or group would have to remember to run after every writer. This is the ordering problem that issue #92376 reports.
- **Return each group from its own function and assign it at each call site, with checks in each caller.** This removes the shared target pointers. The checks would still run per group, so no single point would see every group complete. Sandboxed-step state would still be shared across groups.

## Consequences

**Positive**

- Checkout completion is checked on the merged `steps` list. Checks that inspect the assembled agent job see imported hooks alongside the authored sections. Source-specific validation still identifies the offending import.
- The resolution result is a single value, so later checks can take the finished lists without depending on call order.
- Tests call `mergeAgentSection` or `resolveAgentSteps` directly and assert on returned values instead of `WorkflowData` fields.
- Lock files do not change, per the PR body (384 workflows recompiled).

**Negative**

- `applyResolutionResults` returns early when `agentSteps` is set, so other fields in the same `resolutionResults` value are skipped. Callers must not combine agent steps with other resolution fields in one call. The compiler does not enforce this.
- A workflow with several errors may report a different one first because jobs now merge before the agent step groups.

Drafted by the Design Decision Gate and reviewed by the PR author.
