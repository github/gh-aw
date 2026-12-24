# ADR-92449: Build the Maintenance Workflow as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author), pending review\
**Related**: PR #92449, issue #92447, ADR-92419 (build shared workflow steps from named fields)

## Context

The generated maintenance workflow is still written largely as long YAML strings. Its jobs (ledger planning, ledger application, work queue compaction, label, cleanup, and activity report jobs) each repeat checkout and setup steps, and the generator runs a final pass that reformats steps after the file is written. Other agentic workflows already build their jobs and steps from structured fields, so they receive shared checkout and setup changes and the same checks. The maintenance workflow does not (issue #92447).

The main forces are:

- Shared setup changes (CLI install, checkout) should reach maintenance jobs without copying text.
- Ledger planning must remain read-only, and only the separate apply job may write changes (PR body).
- Generated output must stay byte-for-byte unchanged; the PR author reports that all 384 workflows compile with no changes to generated files.
- Text allowlist exceptions in `pkg/linters/stepyaml/` and `pkg/linters/broadparam/` exist for these builders and must be removed.
- Out of scope per the issue: converting other supporting workflows, adding maintenance operations, and changing schedules, permissions, or triggers.

## Decision

Build every job in the maintenance workflow from structured fields, and render them through the shared step renderer described in ADR-92419.

- Each maintenance job is a structured job value (`maintenanceJob`) with an ID, runner, timeout, condition, permissions, and steps.
- Steps are typed `actions.RunStep` and `actions.ActionStep` values. Shared pieces come from common builders: `setupCLI` and `installCLISteps` for CLI installation, and the same checkout and setup builders used by other jobs.
- Multi-line environment values that must stay readable use an explicit block-style option (`SetBlockEnv`). The default double-quoted form is unchanged.
- Helpers that build OTLP configuration take only the fields they use (workflow ID, display name, engine ID, resolved settings) instead of the whole `WorkflowData`. Their exceptions are removed from the broad-parameter allowlist.
- Generated maintenance output no longer needs a post-write formatting pass.

## Alternatives Considered

- **Keep YAML string templates and reformat the output afterward.** This is the current approach. It requires a final formatting pass, keeps checkout and setup duplicated in each job, and keeps the allowlist entries that the issue asks to remove.
- **Convert only the new or changed jobs and leave ledger and work queue compaction as strings.** This shrinks the change, but the issue requires every job to use structured steps, and two representations would remain in one workflow.

## Consequences

**Positive**

- Shared checkout and setup builders reach all maintenance jobs, so a change to setup applies everywhere.
- The final reformat pass is no longer needed, and the step-YAML allowlist entries for maintenance jobs are removed.
- OTLP helpers depend only on the values they use, which narrows the scope of the code.

**Negative**

- Scripts and multi-line run bodies (for example, the activity report and forecast scripts) are still stored as text constants. Only the job and step structure moves to data.
- `SetBlockEnv` adds a renderer option that differs from the default environment-value quoting. Renderer changes must keep this option working.
- `installCLISteps` now has separate dev-mode (build from source) and release-mode (setup-cli) branches that maintainers must keep aligned.
- Generated-output equality (384 workflows unchanged) is the author's reported result. It is not verified by this ADR.

Drafted by the Design Decision Gate from PR #92449 and issue #92447. Review and complete before merging.
