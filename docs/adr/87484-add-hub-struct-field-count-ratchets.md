# ADR-87484: Enforce Hub Struct Field Counts with Unit-Test Ratchets

**Date:** 2026-12-12
**Status:** Accepted
**Deciders:** rabeckett (PR author)
**Pull Request:** #87484
**Related Issue:** #87481 (closed by this PR)

## Context

Feature migrations are moving per-feature fields out of the shared compiler and parser hub structs and into standalone slices under `pkg/workflow/feature/<name>/` (for example `secretmasking`, `reactions`, and `ambientfolders`). The hubs are `WorkflowData`, `FrontmatterConfig`, `ImportsResult`, and `importAccumulator`. Migrations only delete fields from these structs, so the hubs should only shrink.

Nothing mechanically prevents a contributor or coding agent from adding a new flattened field to a hub. Such a change can pass every existing test and quietly undo cleanup that is still in progress. Issue #87481 asks for a check that stays compatible with in-progress cleanups. Its acceptance criteria rule out new CI workflows, external linters, and build tools.

## Decision

Add ordinary unit tests in `pkg/workflow` and `pkg/parser`. The tests use `reflect.Type.NumField()` to count each hub's root fields and assert that the count is less than or equal to its recorded cap:

- `WorkflowData`: 222
- `FrontmatterConfig`: 64
- `ImportsResult`: 69
- `importAccumulator`: 69

A failure message points contributors to a standalone feature slice (see `DEVGUIDE.md`) and asks them to lower the cap as migrations remove fields.

The check is an upper bound, not an equality check. Deleting a field always passes, so parallel cleanup PRs are not blocked. Each cap constant is separated by a blank line to reduce rebase conflicts when different migration PRs tighten different caps. No production code, CI workflow, or dependency changes.

## Alternatives Considered

- **Documentation and code review only.** Keep the feature-slice guidance in `DEVGUIDE.md` and rely on reviewers. This adds no tooling, but it depends on reviewers catching flattened fields in large diffs. It is the status quo that issue #87481 is trying to improve.
- **Exact-count assertion.** Assert that each hub has exactly its recorded field count. This also catches additions, but it fails whenever a migration deletes a field, which forces every cleanup PR to edit the test and blocks parallel migrations. Rejected.
- **External linter or CI job.** Run a static analysis step that counts fields in CI. This would give stronger checks across the repo, but issue #87481 explicitly excludes new CI workflows, external linters, and build tools. Rejected for this change.

## Consequences

**Positive**

- Accidental growth of a shared hub fails `go test` immediately, with a message that names the feature-slice pattern.
- Field deletions pass without changes to the test, so migrations can proceed in parallel without editing a shared check.

**Negative**

- The caps are hand-maintained. Each migration that removes fields should lower the matching cap, or the unused headroom allows regressions that the ratchet would otherwise block.
- The check counts only root struct fields. It does not detect growth through nested structs, maps, or helper fields that carry feature state.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
