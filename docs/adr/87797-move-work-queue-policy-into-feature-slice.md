# ADR-87797: Move `tools.work-queue` Policy and Backoff into a Feature Slice

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87774](https://github.com/github/gh-aw/issues/87774), [PR #87797](https://github.com/github/gh-aw/pull/87797)

## Context

`tools.work-queue` configures queue workers, observers, producer backoff, and schedule pools. Before this change, the rules for it were spread across the compiler:

- Helpers such as `isWorkQueueEnabled`, `isWorkQueueWorker`, and `workQueueRequiresAssignment` read the raw `tools["work-queue"]` value directly. `mdHasWorkQueueTools` and `mdHasWorkQueueWorker` in `dispatch_workflow_file_resolver.go` re-read the same declaration from source frontmatter.
- Compiled policy, repo-issues state, and backoff were stored in three separate `WorkflowData` fields.
- Policy validation read `run-name`, `if`, and `on` directly from the raw frontmatter map at validation time.
- The central dry-run helper (`dryRunWorkflowData`) rewrote the cloned tools map to set `work-queue` to `false`, and cleared a worker `run-name` in the conclusion path.

The issue reports that this logic touches nine compiler files.

Forces on the design:

- Work-queue rules (roles, schedule-pool requirements, backoff, policy validation, dry-run suppression) need one typed owner so that a change does not have to be repeated across readers.
- Existing validation errors must still fire for the same inputs, and valid workers and observers must keep producing the same lock files. The issue states this as the acceptance bar.
- Dry-run behavior must not depend on rewriting a shared map that downstream readers then interpret.
- The work-queue change is scoped to one feature. Earlier feature-slice work (for example [ADR-87583](87583-move-workflow-policy-into-feature-slice.md)) established a `FeatureSlices` field plus a compiler adapter that captures parse-time facts.

## Decision

Create `pkg/workflow/feature/workqueue` as the single owner of `tools.work-queue`:

- **Decoding**: `Decode`, `DecodeFromTools`, and `DecodeIssues` decode `tools.work-queue` from the merged tools section. `InspectToolsDeclaration` reports the enabled and worker flags for dispatch-target validation.
- **Resolution**: `Resolve` and `FromConfig` derive worker and observer roles, schedule-pool requirements, and producer backoff. `Resolved` exposes `Enabled`, `IsWorker`, `RequiresAssignment`, `RuntimeRole`, `IsParticipant`, `HasPolicy`, and `EffectiveSchedulePool`.
- **Validation**: the slice validates the reserved worker `run-name`, disallowed scheduled-worker `if` conditions, required `workflow_dispatch` triggers, status-comment conflicts, and claim-adapter rules. It validates against `ParseFacts` captured at the parse boundary, not the raw frontmatter map.
- **Dry-run**: `Resolved.DryRun()` disables work-queue execution, and `SuppressWorkerRunName` clears the worker `run-name`. The slice owns this rule, and the central helper no longer edits the tools map.
- **Storage**: `FeatureSlices.WorkQueue` (type `workqueueslice.Resolved`) is the only work-queue state on `WorkflowData`. The three legacy work-queue fields are removed.
- **Compiler adapter**: `decodeWorkQueue` in `pkg/workflow` builds the resolved slice from frontmatter and parse facts. Job builders and safe-outputs validation read the resolved slice.

## Alternatives Considered

1. **Keep the three `WorkflowData` fields and move only validation.** This is the smallest diff. It leaves ownership split between the slice and the compiler, and readers keep reaching into `WorkflowData` for work-queue state.
2. **Keep dry-run suppression in the central `dryRunWorkflowData` helper.** This keeps dry-run handling in one place. However, the helper has to know work-queue internals, and it works by rewriting the tools map so that later readers see a synthetic `work-queue: false`.
3. **Have each reader decode `tools.work-queue` from the raw map.** This avoids a new package. However, the role, backoff, and validation rules would be repeated across readers, and they could drift apart.

## Consequences

**Positive**

- One decoder, resolver, and validator now serve `tools.work-queue`. The new package `pkg/workflow/feature/workqueue` has unit tests for roles, backoff, schedule pools, validation errors, and dry-run suppression.
- Work-queue validation no longer reads raw frontmatter, so parse-time facts are its only input.
- Dry-run no longer rewrites the tools map, so the central helper no longer needs work-queue special cases.
- The two raw-frontmatter reads in dispatch-target validation are merged into one `mdWorkQueueDeclaration` call.

**Negative**

- The Claude engine now removes `work-queue` from its allowed-tools input itself when the slice reports work-queue as disabled. Before, dry-run's tools-map rewrite handled this implicitly. Future readers must keep this check in place.
- Many existing tests were updated to set `FeatureSlices.WorkQueue` directly instead of `Tools["work-queue"]`. Test setup now depends on the slice constructors.
- The issue's acceptance criteria (no lock-file drift when recompiling the repository's workflows, and passing Wasm golden tests) are not verified by this draft. The author must confirm them before merge.

<!-- Draft generated by the Design Decision Gate from PR #87797 evidence. The author should confirm the rationale and the alternatives before changing status to Accepted. -->
