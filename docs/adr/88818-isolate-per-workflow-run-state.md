# Isolate per-workflow run state and workflow-local engine catalog

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-15
- **PR:** [#88818](https://github.com/github/gh-aw/pull/88818)
- **Issue:** [#88799](https://github.com/github/gh-aw/issues/88799)

## Context

The workflow compiler keeps long-lived caches, batch accumulators, and immutable options on one mutable `Compiler` struct. Per-workflow state was reset in three separate places (parse, compile, and job building), each through an overlapping subset of fields. Workflow-local engine registrations were also stored on the shared compiler.

Problems, as described in issue #88799:

- A parsed workflow retained its selected engine definition, but some lookups during compilation still read the compiler's most recent catalog. Parsing a second workflow could change which engine the first one used. Retrying a workflow could also change its sandboxed step numbers.
- Compile-run scratch (activation-omission flag, sandboxed step counter, resolved agent-job dependencies, and lint deduplication flag) lived on `WorkflowData` or `Compiler`. A failed compile could leave partial state that affected the next compile.

Constraints:

- Lock-file output does not change. The PR reports all 381 repository workflows recompiled with zero lock-file changes.
- Compiler option setters, batch getters, and process globals are out of scope (issue non-goals).
- Batch reporting is unchanged, so long-lived caches and batch accumulators must keep their current behavior.

## Decision

Create a fresh per-workflow run object (`workflowRun`) for each parse and compile, and keep only long-lived services on `Compiler`.

- `workflowRun` holds the engine registry and catalog, job manager, step-order tracker, artifact manager, schedule metadata, wildcard app-token steps, sandboxed-step expansion state, and `compileState`.
- Parsing starts from a fresh run. The parsed `WorkflowData` keeps an `engineCatalog` snapshot, so compilation uses that workflow's own engine definitions. `newWorkflowRun` copies the snapshot and sets the offline flag for the consuming host.
- Each public entry point (`CompileWorkflow`, `CompileWorkflowDataWithResult`, `CompileToYAML`, `ParseWorkflowFile`, `ParseWorkflowString`, and `CompileAuthorizationSnapshot`) defers `finishRun`, which discards the run when the call ends. A failed attempt keeps only the workflow read recorder, which the worker outcome needs.
- Phase-specific values move to their owners. `activationJobOmitted`, `agentJobNeeds`, and `pullRequestTargetWarned` move to `compileState`. The sandboxed step counter moves to `sandboxedStepExpansion`, and the parsed count is carried on `WorkflowData` as `sandboxedAgentStepCount`.

## Alternatives Considered

1. **Keep resetting overlapping fields on the long-lived compiler.** Rejected. This is the current pattern. Reset logic is spread across three phases, every new field needs the correct reset point, and a failed compile must clean up the right subset. The PR removes this pattern.
2. **Create a new `Compiler` for each workflow.** Rejected for this change. It would also discard the shared caches and batch accumulators (warnings, feature usage, diagnostics) that batch reporting depends on, and the PR keeps batch reporting unchanged. *Rationale inferred from the PR's constraints; the PR does not record this option.*
3. **Key a shared engine catalog by workflow path.** Not chosen. The catalog would remain shared mutable state, and every lookup would need the correct key. A snapshot stored on the parsed workflow prevents interleaved parses from affecting each other. *Inferred; not recorded in the PR.*

## Consequences

**Positive**

- Interleaved parses no longer change another workflow's engine resolution. `TestCompilerInterleavedEngineCatalog` covers this.
- A failed compile leaves no state for the next compile. `TestCompilerFailedRunIsolation` covers this.
- Lock-file output is unchanged across all repository workflows.
- Pointer-keyed per-compile caches can be retired because the run bounds their lifetime to one compile.

**Negative**

- Public Go API change: `WorkflowData.AgentJobNeeds` is removed. Callers must read `jobs.agent.needs` from the generated YAML instead.
- Every entry point must defer `finishRun`. A missed call would leak state, and the tests cover only the paths listed above.
- Each compile allocates new job, step-order, and artifact trackers and copies the engine catalog. The PR does not measure the cost.
- Per-parse state and per-compile state now live in different owners. Contributors must choose the right one for each new field.
