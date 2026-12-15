# ADR-89100: Keep Conclusion Reports With Their Inputs and Results

**Date**: 2026-12-15
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**Linked issue**: [#89098](https://github.com/github/gh-aw/issues/89098)
**Related**: [ADR-89093](89093-group-feature-outputs-with-typed-producers.md)

---

### Context

The conclusion job runs the post-agent reports for a workflow: continuation requests, no-op messages, detection-run logging, missing-tool and incomplete reporting, agent failure handling, failed-job reporting, the optional status-comment update, steering-issue handling, and usage steps.

Before this change, one report was spread across several places in `pkg/workflow/notify_comment_conclusion_helpers.go`. Its script step came from its own `buildConclusion*Step` function, its environment variables and status-comment references came from `buildConclusionScriptEnvVars`, and its exported job outputs came from `buildConclusionJobOutputs`. Changing a no-op report therefore meant editing its step, its exported results, and its completion comment in separate places. Work-queue participants skipped the same reports, and that exclusion was repeated in the output builder and the step builders.

Issue #89098 asks for each report to own the inputs it needs and the results it publishes, while the conclusion builder keeps job dependencies, step order, and shared notification rules. The offline compiler compatibility checks, Wasm golden tests, and full workflow drift check passed with no lock-file changes.

Constraints from #89098: no dynamic plugin registry, and no per-feature render packages. Rendering stays in `pkg/workflow`.

### Decision

Each conclusion report is described by a small concrete value, `conclusionReport`, with three fields:

- `step`: the script step the report renders, or `nil` when the report is not configured;
- `outputs`: the job outputs the report publishes;
- `commentEnv`: the environment lines the status-comment step needs to reference the report's results.

Report producers (`continuationConclusion`, `noopConclusion`, `detectionConclusion`, `missingToolConclusion`, and `incompleteConclusion`) build these values from their own configuration and explicit facts. Memory persistence contributes its job environment and failure-step environment through `memoryConclusion`. Failure and status-comment steps receive explicit input structs (`conclusionFailureInputs`, `conclusionCommentInputs`) rather than positional arguments.

The conclusion builder (`buildConclusionContent`) keeps the cross-report policy:

- it decides which reports run and places them at named boundaries keyed by their legacy step IDs, without replacing the existing script renderer;
- work-queue participants receive only the detection report, under `always()`, and publish no other report outputs;
- non-participants receive the continuation, no-op, detection, missing-tool, and incomplete reports in that order. Detection keeps its own gate and records status evidence even when issue reporting is disabled;
- it still owns job dependencies, the failure, failed-jobs, status-comment, steering, and usage steps, and final `Job` assembly.

Reports merge their outputs into the job outputs with `maps.Copy`, so a report that is not configured publishes nothing.

Memory contributes trusted save metadata to the job environment. Validation errors are scoped to the failure step rather than exposed to every step.

### Alternatives Considered

1. **Keep the split assembly (status quo).** Each report's environment, outputs, and step stay in separate functions. Rejected. This is the problem described in #89098. A change to one report touches three places, and the work-queue exclusions must be kept in sync by hand.
2. **Use a generic plugin registry or an untyped contribution bag.** Rejected. #89098 lists this as a non-goal. Dynamic dispatch hides ordering, and untyped maps lose the compile-time shape of step, outputs, and comment references.
3. **Move each report's rendering into its own package.** Rejected. #89098 lists per-feature render packages as a non-goal. Keeping rendering in `pkg/workflow` lets reports reuse the compiler's existing step builders.

### Consequences

**Positive**

- A report's script inputs, published outputs, and status-comment references are defined together. `TestConclusionReportContributions` tests each producer directly, and `TestConclusionReportSlots` checks their placement order.
- Work-queue participation is enforced in one place, the conclusion builder, rather than in each report.

**Negative**

- Step order still depends on the call order in `buildConclusionContent`, not on the type system. A reorder compiles, and only `TestConclusionReportSlots` and the lock-file comparison catch it.
- `step` remains a pre-built `GitHubScriptStepConfig` and `commentEnv` holds rendered YAML lines. Reports still need Actions expression syntax and the status-comment environment contract, so the separation between data and rendering is partial.

---

Reviewed by the PR author: @rabeckett.
