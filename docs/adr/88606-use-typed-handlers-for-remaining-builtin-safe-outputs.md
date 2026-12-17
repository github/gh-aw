# Use typed handlers for the remaining built-in safe outputs

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88606](https://github.com/github/gh-aw/pull/88606)
- **Issue:** [#88601](https://github.com/github/gh-aw/issues/88601)

## Context

[ADR 88578](./88578-migrate-core-github-safe-outputs-to-typed-table.md) moved the core issue, discussion, pull request, comment, label, milestone, and assignment handlers onto the typed table. It explicitly left the project, release, dispatch, advisory, diagnostic, and agent-session handlers on their legacy paths until a later migration.

Those families still spread their behavior across reflection descriptors in `pkg/workflow/safe_output_handlers.go`, a merged runtime registry in `pkg/workflow/safe_outputs_handler_registry.go`, and hand-written field extraction in `pkg/workflow/safe_outputs_config_extraction.go`. Permissions, authorization, staging, and implicit defaults are computed in separate places, so changing one handler means touching several files. Issue #88601 asks for one ownership model for every built-in handler.

## Decision

Register the remaining built-in handlers as typed `staticSafeOutput[T]` bindings in the same table. This covers project, project status update, release update, code scanning alert, autofix, check run, security advisory and advisory comment, agent session, asset, artifact and coverage uploads, `dispatch-workflow`, `dispatch-repository`, `call-workflow`, `noop`, `report-missing-tool`, `report-missing-data`, `report-incomplete`, and `request-continuation`.

Delete each migrated handler's legacy descriptor, runtime registry entry, and manual extraction branch. Keep the derived `create_report_incomplete_issue` builder in the legacy registry. Extend the binding so enablement, authorization, and implicit defaults come from the same row. Keep the isolated pre-mutation authorization decode intact.

Keep workflow dispatch, repository dispatch, and workflow calls on typed runtime config builders while leaving their per-target MCP tools outside static enablement and schema matching. Keep custom jobs, inline scripts, and JavaScript handlers unchanged, as issue #88601 requires. Retiring the remaining legacy scaffolding is a separate decision.

## Alternatives considered

- **Keep the legacy descriptors and registries for these families.** This avoids churn, but keeps the duplicate ownership that ADR 88578 and issue #88601 set out to remove.
- **Move per-target dispatch tools into the static table.** This would give one mechanism, but those tools are generated per target from configuration, so static enablement and schema matching would not describe them correctly.
- **Move custom jobs, inline scripts, and dynamic custom tools into the table.** This would make the table universal, but their schemas are dynamic, and the issue excludes them as a non-goal.

## Consequences

**Positive**

- Each built-in handler's aliases, parsing, permissions, runtime config, and validation sit in one typed row.
- The duplicate registry entries and manual extraction branches for these families are removed.
- The PR author reports that all 381 workflows recompile with no lock-file changes.

**Negative**

- The generic binding gains more hooks, which makes `staticSafeOutput[T]` harder to read.
- Repository dispatch and custom outputs still use separate paths, so the table is not the only mechanism.
- Decode, validation, and prompt order depend on ordered handler lists that must keep their historical sequences. Regressions in that order show up in tests, not in the structure.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
