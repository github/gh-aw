# ADR-91539: Generate Maintenance Workflows from a Summary of Each Workflow

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91539, issue #91530

## Context

Maintenance generation (`GenerateMaintenanceWorkflow`) received every fully resolved `*WorkflowData` and read many fields from it directly: safe-output expiry hours, no-op and failure-reporting settings, work-queue and memory tools, steering, side-repository checkouts, and the engine and permissions used to decide Copilot billing. As issue #91530 notes, this made it unclear which settings can change the generated maintenance file. Tests also had to build and compile whole workflows to exercise maintenance behavior.

Issue expiration has two consumers with different needs. Maintenance needs it to generate the cleanup schedule. The compiled lock files also need the same expiry setting, which must be adjusted when maintenance is disabled or unnecessary. Both must keep working after the refactor.

## Decision

Maintenance generation now consumes a per-workflow summary instead of full workflow data:

- A new `maintenanceInput` struct holds only the facts maintenance uses: display name and workflow ID, discussion, issue, and pull-request expiry hours, no-op and failure-reporting flags, cache-memory, work-queue, and steering flags, ledgers, side repositories, and Copilot billing mode.
- `summarizeMaintenance` in `pkg/workflow/compiler_maintenance.go` derives these summaries from `WorkflowData`. It is the only place that reads workflow data for maintenance.
- The internal `generateMaintenanceWorkflow` accepts `maintenanceOptions` containing `[]maintenanceInput` and returns `(skipped bool, err error)`. The exported `GenerateMaintenanceWorkflow` adapts its inputs and, when maintenance is skipped, calls `disableDefaultActionFailureExpiryMarkers` so compiled lock files stop advertising an expiry nothing will enforce.
- The exported `GenerateMaintenanceWorkflowOptions` keeps its `WorkflowDataList` field, so callers and the compile pipeline are unchanged.

Maintenance behavior is unchanged. This refactor only narrows the input.

## Alternatives Considered

1. **Keep passing `[]*WorkflowData` and add accessor helpers.** This keeps one data source, but tests would still need whole workflows, and any new field could still be read from anywhere in the generator. Rejected because it does not remove the implicit coupling described in issue #91530.
2. **Change the exported `GenerateMaintenanceWorkflowOptions` to accept summaries and move summarization into callers.** This would make the boundary explicit at the public API. Not taken in this PR: the exported options type still takes full workflows, so the boundary is internal. Callers keep working without changes, and the public API can move later if needed.

## Consequences

### Positive

- Tests can describe a maintenance scenario with a `maintenanceInput` literal, for example the `TestMaintenanceFromSummary` case, without compiling a workflow.
- Maintenance output depends only on the summary fields. A change to a prompt or model has no path into maintenance by construction.
- The skipped result makes the lock-file expiry adjustment explicit instead of spread across each early return.

### Negative

- A new maintenance-relevant setting must be added in two places: the `maintenanceInput` struct and `summarizeMaintenance`. Forgetting the second step would silently drop the setting. Contributor documentation in `pkg/workflow/README.md` explains the steps.
- The exported options type still takes full workflow data, so the summary boundary is internal only.
- Summaries are built for every workflow even when maintenance is disabled or unnecessary.
