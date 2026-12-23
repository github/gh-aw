# ADR-92344: Return triggers and activation rules as results

**Date**: 2026-12-23
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**PR**: #92344 (fixes #92328)

## Context

Several helpers used to edit the same trigger settings and workflow condition. It was hard to tell which values a later helper would see. For example, a command can add an event that changes which label filters apply.

Forces:
- A slash command must keep command concurrency. A pull request with draft and fork filters must still check them in that order. All 384 workflows recompiled without lock file changes.
- Trigger settings are one input to the activation job. Their effect depends on whether a command created them (`commandGenerated`), because concurrency defaults differ.
- The sibling ADR `docs/adr/92319-return-source-engine-and-settings-as-results.md` converted source, engine, and settings resolvers. It explicitly left triggers in the current flow.
- The linter allowlists (`pkg/linters/broadparam/exceptions.txt`, `pkg/linters/workflowwrite/writes.txt`) list the old `resolve*` and `apply*` shapes that write to `WorkflowData`.

## Decision

Trigger, command, filter, and activation settings are returned as one value and combined in one place.

- `processOnSectionAndFilters` returns a `*triggerResult` with the trigger summary, the combined `if` condition, webhook subscriptions, and `commandGenerated`. It no longer writes to `WorkflowData`.
- `processWebhookTriggers` returns its subscriptions. `parseOnSection` takes and returns the trigger summary.
- `combineTriggerConditions` extends the author's condition in evaluation order: command, draft, fork, stack, then label filters.
- `resolveActivationChecks`, `resolveActivationCredentials`, `resolveRunGating`, `resolveTriggerAccess`, and `resolveSkipConditions` take explicit inputs and return values.
- `applyResolutionResults` is the single place where a trigger result is copied into `WorkflowData`. `applyDefaults` receives `commandGenerated` as an input.
- `DEVGUIDE.md` documents how to add an `on:` option: return the typed value, then combine conditions with `combineTriggerConditions`.

## Alternatives Considered

1. **Keep writing to `WorkflowData` and reorder the calls.** Rejected. Reordering does not stop a later function from reading or editing a value before it is final. The filters each change the condition in place, so the outcome still depends on order.
2. **Convert triggers together with jobs, steps, and safe outputs in one pass.** Rejected for this PR. Issue #92328 and ADR 92319 keep triggers separate. Jobs and steps combine several inputs, so one pass would make the diff and review much larger.

## Consequences

Positive:
- Imported activation settings are available before credential fallbacks, while activation hooks are pinned after the workflow steps.
- Condition order is explicit at the calls to `combineTriggerConditions` and tested by `TestTriggerResultPreservesSourceAndConditionOrder`.
- The command-generated concurrency default is an explicit input (`commandGenerated`), not a side effect of earlier writes.
- Allowlist entries for the old shapes are removed from the two linter files.

Negative:
- `applyResolutionResults` copies trigger fields by hand. A field added to `triggerResult` but not copied is silently dropped.
- The trigger branch of `applyResolutionResults` returns early. A `resolutionResults` value that sets both `triggers` and other fields would silently skip the other fields.
- During the migration, `applyDefaults` and later stages still write to `WorkflowData`, so the pipeline mixes value-returning and mutating stages.
- For a workflow with several errors, the first diagnostic may change. Issue #92328 accepts this.

Drafted by the Design Decision Gate and reviewed by the PR author.
