# Resolve built-in safe-output settings and limits through the handler catalog

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90630](https://github.com/github/gh-aw/pull/90630)
- **Issue:** [#90629](https://github.com/github/gh-aw/issues/90629)

## Context

Built-in safe-output settings from imported workflows were merged by hand-written branches in `pkg/workflow/imports.go`. The code had one block for shadowing and conflict detection, a separate per-type block for `protected-files.exclude` on `create-pull-request`, `push-to-pull-request-branch`, and `merge-pull-request`, a separate map in `preserveImportedSystemHandlers` for the four mandatory system handlers, and a `mergeAutoDefaultedSafeOutput` helper for their defaults. Imported `false` on a report handler was normalized in a way that could disable the reporting tool itself, not only its issue creation. Limit checks were split between `safe_outputs_max_validation.go` and the handler catalog.

Issue #90629 asks that the compiler combine supplied settings without knowing how each handler treats an explicit choice, an import, or a default. It requires that an imported `false` disabling issue creation not remove the reporting tool, that an explicit main-workflow choice still win, and that imported authorization and protected-file exclusions survive an implementation override.

## Decision

Move built-in selection, merge, and limit rules behind the existing handler catalog, with shared helpers in `pkg/workflow/safeoutputs`:

- `staticSafeOutput` gains an `issueField` for the four system handlers (`create-issue` or `report-as-issue`) and an optional `exclusions` accessor for `protected-files.exclude`. The binding's `merge` receives the set of explicitly authored keys, so each handler decides whether an import may replace a default.
- `safeoutputs.SelectImport` removes shadowed implementations from a normalized import, checking keys in schema order. An explicit main choice, including `false`, wins. Two unshadowed imports that supply the same handler are a conflict. Shadowed entries still contribute protected-file exclusions and the `create-pull-request` `expires` and `draft` defaults.
- `safeoutputs.NormalizeMissingReportKeys` and `safeoutputs.Authored` capture authored keys after alias normalization and before defaults are applied.
- `MergeSafeOutputs` applies accumulated exclusions through each handler's `mergeExclusions` hook instead of per-type branches.
- Limit rules (`CheckMaxField`, `ValidateRequestContinuationMax`, `ValidateDispatchRepositoryMax`) move to `pkg/workflow/safeoutputs/limits.go`. Catalog order decides which rule runs and which error is reported first.
- An imported `false` on a system handler is rewritten to `{<issueField>: false}`, so it disables only issue creation or `report-as-issue`.

## Alternatives Considered

- **Keep the per-type merge branches in `imports.go`.** This is the status quo. Each new handler with protected-file exclusions or a mandatory default would need another hand-written branch, and the compiler would have to know how every handler treats explicit choices, imports, and defaults. This is the structure that produced the behavior issue #90629 reports.
- **Keep a separate list of mandatory system handlers.** The removed `preserveImportedSystemHandlers` map and the `mergeAutoDefaultedSafeOutput` calls duplicate handler identity and issue-field knowledge outside the catalog. This PR instead declares `issueField` on each binding, so the catalog is the single source of truth. A second list would be able to drift from the catalog.

## Consequences

**Positive**

- An imported `false` on report-missing-tool, report-missing-data, noop, or report-incomplete disables only issue creation (or `report-as-issue`) and keeps the handler available.
- Protected-file exclusions for the three handlers are merged through one `exclusions` accessor and one `mergeExclusions` hook.
- Compilation and the CLI's workflow checks use the same selection and limit decisions, without a separate list of built-in handlers.
- Limit validation has one home, and catalog order defines which invalid-limit error is reported first.

**Negative**

- Behavior now depends on binding fields (`issueField`, `exclusions`, `implicit`). A new handler that omits or misdeclares one of them changes import behavior silently, so each new handler needs test coverage.
- The `merge` signature gains an explicit-key set, and function-valued hooks add indirection that is harder to follow than the removed explicit branches.
- Import discovery order and precedence are unchanged by design, so the merged result still depends on the order supplied to `MergeSafeOutputs`.

## Verification

`pkg/workflow/safeoutputs/selection_test.go` adds `TestSelectImport`, which covers alias normalization, shadowing by an explicit main choice, and the duplicate-import conflict in schema order, and `TestContinuationLimitIsStricter`. This PR's added tests do not cover protected-file exclusion merging, imported authorization requirements, or the implicit-default paths through `MergeSafeOutputs`. Issue #90629 lists these as acceptance criteria, so they remain unverified by the added tests.

_Generated by the Design Decision Gate as a Draft. Pending review by the PR author._
