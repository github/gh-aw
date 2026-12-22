# ADR-91539: Generate Maintenance Workflows from a Summary of Each Workflow

**Date**: 2026-12-22\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91539, issue #91530

## Context

Maintenance generation read from fully resolved workflows, making it hard to tell which settings could affect the generated file. Even a test of a single setting had to construct workflow data.

Expiration settings determine the cleanup schedule. When maintenance is disabled or unnecessary, the compiler must also remove the default action-failure issue expiration from compiled lock files.

## Decision

Maintenance generation now consumes a per-workflow summary instead of full workflow data:

- A new `maintenanceInput` struct holds only the facts maintenance uses: display name and workflow ID, discussion, issue, and pull-request expiry hours, no-op and failure-reporting flags, cache-memory, work-queue, and steering flags, ledgers, side repositories, and Copilot billing mode.
- `summarizeMaintenance` in `pkg/workflow/compiler_maintenance.go` derives these summaries from `WorkflowData`.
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

This decision was reviewed by the PR author.
