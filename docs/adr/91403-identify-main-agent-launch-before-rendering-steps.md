# ADR-91403: Identify the Main Agent Launch Before Rendering Steps

**Date**: 2026-12-21\
**Status**: Draft\
**Author**: rabeckett (PR author)\
**Related**: PR #91403, issue #91401

## Context

Engine execution steps were built as generic YAML line slices. Before the main job was written, the compiler scanned every returned step for the text `id: agentic_execution`. On the first match it inserted the `agent` execution-start evidence and added launch-only environment entries (Azure connector private directories and system prompt settings).

The scan cannot tell a launch from a step that only mentions the same text. Gemini's settings step runs before the agent starts, and a harness script can contain the string. Durable Copilot session capture runs after execution. Issue #91401 reports that setup text resembling a launch can receive the execution marker or launch-only bindings, and that a failed setup can be recorded as a started agent. Retries depend on the exit trap staying ahead of the evidence export.

Forces: step order, selected versions, durable capture, sample replay, and output from existing Go integrations must not change. Public `GetExecutionSteps` output used by detection must stay the same.

## Decision

1. **Engines return a structured launch.** `prepareExecution` returns `engineExecution`, which holds optional `setup` steps and the launch `header`, `command`, and filtered `env`. Only the launch has a command and bindings.
2. **The main job decorates the launch, not the YAML.** `mainLaunch`, built from the workflow data, supplies the execution-start evidence and launch-only bindings. `engineExecution.steps(main)` inserts the evidence after the exit-trap and pipefail lines and before `GH_AW_AWF_ENGINE_NAME`, and adds the bindings to the launch `env`.
3. **Public and durable output stay unchanged.** `GetExecutionSteps` renders with `steps(nil)`, so it adds no markers or bindings. Durable plans receive `main` and append their capture steps after the launch.
4. **Step-only adapters keep the marker path.** Adapters that implement only `GetExecutionSteps` go through `legacySteps`, which still matches `id: agentic_execution`, until they implement `prepareExecution`.

## Alternatives Considered

1. **Keep scanning rendered YAML for `id: agentic_execution`.** Rejected. This is the behavior behind #91401. Any step that mentions the ID can be treated as the launch, and setup can be recorded as started.
2. **Attach launch metadata to each rendered step.** Rejected for this change. `GitHubActionStep` is used as a slice of YAML lines with no place for metadata. Adding it would change the step type and every caller that reads steps.
3. **Let each engine insert its own markers and bindings.** Rejected. The same marker and binding logic would be repeated in each built-in engine and in the behavior-defined engine, and the copies could drift.

## Consequences

**Positive**

- The launch is identified from structure, so setup and durable capture steps cannot receive the execution marker or launch-only bindings.
- A failed setup step leaves the agent marked as not started, and the exit trap stays ahead of the evidence export so retries still work.
- One rendering path (`engineExecution.steps`) serves the main job, durable plans, and public output.

**Negative**

- Each built-in and behavior-defined engine must return `engineExecution`. Step-only adapters still rely on marker matching in `legacySteps` until they are migrated.
- `GetExecutionSteps` (`steps(nil)`) and the main job render the same launch differently, so contributors must pick the correct path.
- The `mainLaunch` argument must be threaded through the durable plan builders.
