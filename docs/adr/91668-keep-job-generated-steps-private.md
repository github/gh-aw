# ADR-91668: Keep a Job's Generated Steps Private

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91668, issue #91664, ADR-91647 (choose the default GitHub token after step placement)

## Context

A compiled job held its steps in exported fields: `Steps []string` plus a parallel `stepSlots []jobStepSlot`. Any code in `pkg/workflow` could read or rewrite step text by index. Later checks found steps by searching the rendered job for step names, IDs, `id-token` settings, and token references.

That design makes a permission depend on how a step is named. A new sign-in step can need `id-token: write`, but if the grant is found by searching rendered YAML, renaming the step can silently change the grant.

Issue #91664 asks for generated steps to move into a small package outside the job graph. Code outside that package should add complete steps, reserve a position and fill it later, mark a checkout as generated, and write the job. It should not read or replace step text. Lock files, step order, checkout tracking, and error messages must not change. The issue's non-goals are moving the job graph, introducing a new step format, and changing how Windows adaptation works.

ADR-91647 already records default-token positions when a step is emitted and resolves them after the final step order is known. Steps inserted around reserved slots must keep those recorded positions valid.

## Decision

Hold a job's generated steps in `pkg/workflow/jobsteps`. `jobsteps.List` is the only owner of ordered step fragments and reserved slots.

- Callers append complete steps (`Append`), reserve named positions (`Reserve`), fill them later (`Fill`, `FillEnv`, `Insert`), mark generated checkouts (`AppendCheckout`, `MarkCheckouts`), and write the job (`WriteYAML`). They cannot read or replace step text.
- Facts needed later are recorded when a step is added. Token uses are recorded as `TokenField` values, and a reserved `create-token` mint is recorded as a `tokenMint`. A permission that a step needs is declared in the same setup result, for example `telemetryOIDC`, so the job receives `id-token: write` even if the step is renamed.
- Checks that need finished steps, such as duplicate names and references to an author's token, use recorded facts or read the final file inside `jobsteps`. They do not search rendered text by step name.
- A golangci `depguard` rule (`workflow-jobsteps`) stops `jobsteps` from importing `pkg/parser` and `pkg/workflow/feature/`. The package gets complete steps and positions, not feature settings.

## Alternatives Considered

1. **Keep exported `Steps` and `stepSlots` and rely on review conventions.** Rejected: issue #91664 requires that code outside the package cannot search or edit existing steps. Conventions do not enforce that.
2. **Derive permissions and checks by searching the rendered job for step names, IDs, or token references.** Rejected: a rename changes the result. Removing that failure mode is the purpose of this change.
3. **Introduce a new typed step format for all generated steps before rendering.** Rejected for this change: the issue lists a new step format as a non-goal.

## Consequences

Positive:

- Code outside `jobsteps` cannot read or rewrite generated step text. The boundary is enforced by unexported fields and the `depguard` rule.
- A permission or token fact is recorded with the step that needs it, so renaming the step does not change the grant.
- The PR body reports byte-identical lock files in all four action modes on Ubuntu and Windows. This is the author's report and was not independently re-run in this review.

Negative:

- The diff touches 146 files, mostly test call sites that move from `job.Steps` to `job.stepFragments()`. Review and rebase cost is high.
- Callers must handle the errors returned by slot and index operations.
- Contributors must learn a new API (slots, reservations, recorded fields). A missed `Reserve` or `Fill` appears only when the job is compiled.

Drafted by the Design Decision Gate from PR evidence. The PR author should review and complete it before merging.
