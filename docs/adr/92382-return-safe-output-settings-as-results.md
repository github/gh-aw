# ADR-92382: Return safe output settings as results

**Date**: 2026-12-23
**Status**: Draft
**Deciders**: rabeckett (PR author)
**PR**: #92382 (fixes #92377)

## Context

Safe-output settings were built up in several stages that all wrote to the same `WorkflowData`. `extractAdditionalConfigurations` assigned `workflowData.SafeOutputs` first, then merged imported and included safe-outputs, then applied defaults, draft-status handling, repository authorization, and workflow authorization resolution. Each stage could read values that an earlier stage had not finished setting.

Forces:
- Issue #92377 asks for one complete safe-output result. The default `create-issue` decision was made before the imported settings were final. For example, a workflow that imports `create-pull-request` and declares `add-comment` locally should get one complete list, and nothing should read the list before the default decision.
- `MergeSafeOutputs` (`pkg/workflow/imports.go`) validated the token broker by building a temporary `&WorkflowData{SafeOutputs: importedConfig}`. The issue asks that merging imports not create a temporary workflow.
- Defaults, limits, staged mode, and import precedence must stay the same. The PR reports that all 384 workflows recompile without lock file changes.
- The linter allowlists (`pkg/linters/broadparam/exceptions.txt`, `pkg/linters/workflowwrite/writes.txt`) list the old `resolve*` and `apply*` shapes that wrote to `WorkflowData`.
- The sibling ADRs `docs/adr/92319-return-source-engine-and-settings-as-results.md`, `docs/adr/92336-return-job-checkout-memory-and-sandbox-settings-as-results.md`, and `docs/adr/92344-return-triggers-and-activation-rules-as-results.md` use the same pattern for other sections.
- The issue's non-goals exclude adding output types, changing limits, and resolving credentials shared across sections.

## Decision

Safe-output settings are resolved into one `*SafeOutputsConfig` value, and `WorkflowData` is written once.

- `resolveSafeOutputs` (`pkg/workflow/compiler_orchestrator_workflow.go`) returns a `*safeOutputResult` that holds the finished config. Its inputs are the workflow data, the markdown directory, the markdown body, the imports result, and the top-level safe-outputs config.
- `mergeSafeOutputSettings` merges safe-jobs, the GitHub App, and imported/included safe-outputs. It returns the merged config.
- The helpers take explicit inputs and return values instead of writing to `WorkflowData`:
  - `attachConnectorInputSchemas(outputs, connectors)`
  - `applyDefaultCreateIssue(outputs, workflowID, tools) *SafeOutputsConfig`, which runs after the imported settings are merged
  - `resolveDraftIssueStatus(outputs, mainFeatures)`
  - `applyRepoSafeOutputAuthorization(outputs)`
  - `resolveWorkflowSafeOutputAuthorizationsForMode(outputs, tools, dryRun)`
- `validateSafeOutputTokenBroker(outputs)` replaces the temporary `WorkflowData` in `MergeSafeOutputs`.
- `applyResolutionResults` copies the finished config into `WorkflowData` in one place.

## Alternatives Considered

1. **Keep writing to `WorkflowData` and move `applyDefaultCreateIssue` after the import merge.** Rejected. This fixes the reported case, but the stages still share mutable state, so a later stage can read or change a partial value. The issue asks that nothing read the settings before the default decision is made, and reordering alone does not guarantee that for future stages.
2. **Keep the temporary `WorkflowData` used to validate imported settings.** Rejected. The issue explicitly asks that merging imports not create a temporary workflow.
3. **Convert every compiler section (jobs, steps, triggers, safe outputs) in one pass.** Rejected for this change. The sibling ADRs convert one section at a time, and the issue's non-goals keep the scope limited to safe outputs.

## Consequences

Positive:
- The default `create-issue` decision is made on the merged config. `TestResolveSafeOutputsBeforeAssembly` covers an import that adds `create-pull-request` (no default issue) and the no-import case (default issue with prefix `[triage]`).
- The helpers' inputs are explicit, and no temporary `WorkflowData` is built to validate imports.
- The PR reports no lock file changes across 384 recompiled workflows, so defaults, limits, and staged mode are unchanged.
- Old `resolve*` and `apply*` allowlist entries are removed from the two linter files.

Negative:
- `applyResolutionResults` returns early when `safeOutputs` is set. A `resolutionResults` value that sets both `safeOutputs` and other fields silently skips those other fields.
- `applyDefaultCreateIssue` now returns the config. A caller that drops the return value would silently lose the default issue output.
- The pipeline still mixes value-returning and mutating stages. For example, `applyTopLevelGitHubAppFallbacks` still writes to `WorkflowData`.
- For workflows with several errors, the first reported diagnostic may change. Issue #92377 accepts this.

Drafted by the Design Decision Gate from the PR body, the linked issue #92377, and the PR diff. The PR author should review the Context and Alternatives sections before merging.
