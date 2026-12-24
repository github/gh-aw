# ADR-92592: Build Supporting Workflows as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92592, issue #92585, ADR-92414 (build shared steps as data), ADR-92419 (build shared workflow steps from named fields), ADR-92449 (build maintenance workflow as data), ADR-92511 (build activation steps as data), ADR-92513 (build drive memory and ledger steps as data)

## Context

The compiler generates several supporting workflows: side repository maintenance, automatic workflow update, the central slash-command router, and the work queue dispatcher and event workflows. Most of their YAML is written as text. Each builder decides its own indentation, quoting, and field order, and the result is checked only when the lock file is written.

Side repository maintenance builds its own sign-in and checkout steps as text instead of using the shared ones. Lint allowlists in `pkg/linters/stepyaml/jobs.txt`, `pkg/linters/stepyaml/steps.txt`, and `pkg/linters/broadparam/exceptions.txt` record exceptions for these builders.

Constraints from issue #92585:

- Each of these workflows uses structured jobs and steps.
- Repository names, schedules, labels, and runner settings are written safely.
- Side repository maintenance uses the same credentials as before.
- Generated files stay byte-for-byte unchanged. Recompiled output was not verified from the PR evidence in this draft.
- The main maintenance workflow, its compaction jobs, schedules, permissions, and triggers are out of scope.

## Decision

Build the four supporting workflow families from typed jobs and steps instead of YAML text:

- **Central slash-command router**: the route step is an `actions.ActionStep`, and the job is a `workflowyaml.CompanionJob`. The generator takes `CommandWorkflowInput` values built by `CommandWorkflowInputs`, not full `WorkflowData`.
- **Side repository maintenance and auto-update**: the app-token mint steps come from `maintenance.SideRepoAppTokenMintSteps`, and shared checkout and setup steps come from `workflowyaml`.
- **Work queue dispatcher and event workflows**: built from typed steps in `pkg/workflow/workflowyaml`.
- Remove the matching exceptions from the stepyaml and broadparam allowlists.

The main maintenance workflow and its compaction jobs keep their current builders, and schedules, permissions, and triggers do not change.

## Alternatives Considered

1. **Keep the text builders and extend the lint allowlists.** This keeps indentation and quoting in each builder, and the exception lists keep growing. The issue's acceptance criteria require the exceptions to be removed. Rejected.
2. **Convert the main maintenance workflow and its compaction jobs in the same change.** This would widen the change. Issue #92585 excludes it. Rejected for this PR.
3. **Convert only side repository maintenance.** This leaves the router, auto-update, and work-queue workflows in the old style, although the issue asks for all of them. Rejected.

## Consequences

### Positive

- Shared checkout, sign-in, and setup steps come from one definition, so side repository maintenance uses the same steps as the other workflows.
- The lint exception lists shrink: 121 lines are removed from `stepyaml/jobs.txt`, `stepyaml/steps.txt`, and `broadparam/exceptions.txt`.
- Builders take only the settings they use, for example `CommandWorkflowInputs` for the command router.

### Negative

- The main maintenance workflow stays on text builders, so the text and typed styles coexist in `pkg/workflow/maintenance` until it is converted. `buildMaintenanceWorkflowCallYAML` remains in the stepyaml allowlist.
- The byte-for-byte guarantee depends on recompiling and comparing lock files. This draft does not verify that, and no lock file appears in the PR's changed-file list.
