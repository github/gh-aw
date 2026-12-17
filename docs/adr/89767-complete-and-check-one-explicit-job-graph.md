# Complete and check one explicit job graph

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89767](https://github.com/github/gh-aw/pull/89767)
- **Issue:** [#89761](https://github.com/github/gh-aw/issues/89761)

## Context

Job assembly now builds the job graph explicitly. [ADR-89543](./89543-assemble-activation-and-agent-on-build-graph.md) and [ADR-89607](./89607-assemble-optional-jobs-on-the-build-graph.md) pass a `*JobManager` to each producer. The final stage still reads the graph through the compiler. Graph-wide guards, late wiring, runner-limit computation, and the app-token and checkout lint passes read `c.jobManager` or `c.compileState` directly. Those reads can observe a different state from the jobs that are finally emitted.

Checkout lint previously derived checkout paths from the parsed graph alone. App-token validation read the compiler's wildcard app-token step record. Issue #89761 asks that the final checks use the supplied graph, that a failed contribution leave no partly updated jobs, and that final validation receive the checkout positions, action origins, and generated GitHub App step evidence for the current build.

## Decision

Final checks take the build's graph and evidence as explicit inputs.

- Graph-wide checks and late wiring become `JobManager` methods or take a `*JobManager` argument. This covers `wireCreateTokenJobs`, `guardCustomJobDetection`, `guardGatewayProvenanceJobs`, `annotateGeneratedJobs`, `ensureConclusionIsLastJob`, `applyBuiltinJobAugmentations`, `disableDryRunCustomJobs`, and `applyEnvironmentOverride`.
- `buildJobs` and `finalizeBuiltJobs` take the `*JobManager` they assemble.
- Runner limits and checkout indexing use the graph's deterministic traversal (`GetAllJobs`), not its storage.
- Final YAML validation receives `appTokenOrigins` for the generated GitHub App steps of this build. Lint receives `lintOrigins{actions, checkouts}`, so checkout positions come from the rendered document.
- Completion runs after augmentation and dependency checks. The graph is complete before `conclusion` needs and guards are evaluated.

The emitted bytes, permissions, diagnostic order, and reported step positions are unchanged. The PR reports byte-identical locks for all 385 workflows on this branch and on `main`.

## Alternatives Considered

- **Keep reading the compiler's graph in the final checks.** This is the current behavior and the problem the issue describes. The final stage would stay the one place where checks read a different state from the one emitted, after [ADR-89543](./89543-assemble-activation-and-agent-on-build-graph.md) and [ADR-89607](./89607-assemble-optional-jobs-on-the-build-graph.md) moved producers off it.
- **Snapshot the graph, positions, and origins before validation.** A copy is simple to reason about. The issue requires the final runner limits and checkout positions, not an earlier snapshot. A copy would go stale once completion adds `needs` or overrides.
- **Read the graph's storage map directly in each check.** This removes the traversal helper. Runner-limit and checkout indexing would then depend on map iteration rather than the deterministic order used for emission.
- **Pass one shared mutable build context to every check.** This hides which inputs each check uses. It is the trade-off rejected in [ADR-89543](./89543-assemble-activation-and-agent-on-build-graph.md). Explicit parameters (`*JobManager`, `appTokenOrigins`, `lintOrigins`) keep each dependency in the signature.

## Consequences

Positive:

- Guards, late wiring, runner limits, and final lint read the same graph the emitter uses, so they reflect the final jobs.
- Each check's inputs are visible in its signature. The compiler no longer supplies hidden graph state to these functions.
- A failed contribution does not leave partly updated jobs in the graph, as the issue requires.
- Tests can assert on emitted YAML (`lockJobs`, `extractJobSection`) rather than graph internals, so they check what is shipped.

Negative:

- Many function signatures change across `pkg/workflow`. The mechanical diff is large and harder to review.
- The compiler still holds the graph for completion and rendering. This change isolates the final checks, not the whole compilation (the same limit as [ADR-89607](./89607-assemble-optional-jobs-on-the-build-graph.md)).
- Checkout positions and action origins must be recorded when YAML is rendered. A producer that adds steps without recording them would not be seen by lint. This is a new point of synchronization between the graph and its records.
- Graph-level tests now go through the rendered YAML, which is slower and ties them to the rendered format.

---

*Drafted by the Design Decision Gate from PR #89767 evidence. The PR author should review and complete it before merge.*
