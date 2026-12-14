# ADR-87097: Introduce Feature Slices Starting with Pre-Activation Skip Conditions

**Date**: 2026-12-11\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87067](https://github.com/github/gh-aw/issues/87067), [PR #87097](https://github.com/github/gh-aw/pull/87097)

## Context

Compiler features spread their settings across the shared `WorkflowData` struct, the import resolver, the orchestrator, and the job builders. New features copy this pattern, so each one makes the shared compiler structures larger.

The pre-activation skip conditions (`on.skip-if-match`, `on.skip-if-no-match`, `on.skip-if-check-failing`, `on.skip-roles`, `on.skip-bots`, and `on.skip-author-associations`) show the problem concretely. They are stored as six flattened fields on `WorkflowData`, decoded in several places from raw trigger settings, and read directly by the pre-activation job and permission builders. Copilot bot alias expansion is shared by `on.bots` and `on.skip-bots`.

The change must preserve behavior. Compiled workflow output, existing error messages, and import merging stay the same, and the Wasm golden tests must pass.

## Decision

1. Create the standalone package `pkg/workflow/feature/skipconditions`. It owns one `Config` type whose zero value means "not configured", `Decode(on)` for the main workflow's skip keys, and defaults and validation. The decoder rejects malformed filter types even when called without schema validation. It must not import `pkg/workflow` or `pkg/parser`, so its unit tests run without constructing a compiler.
2. Move Copilot bot alias expansion into the leaf package `pkg/workflow/botalias`, so `on.bots` and the skip conditions share one implementation.
3. Replace the six flattened skip fields on `WorkflowData` with one plain value container, `Slices FeatureSlices`. Zero values mean "not configured". Separate exported slice fields with blank lines so parallel slice PRs in Stages 4 to 7 do not conflict when `gofmt` realigns columns.
4. Add one compiler adapter and call its resolve function directly from the orchestrator. The pre-activation job and permission builders read resolved skip conditions through plain adapter helpers. Do not add a generic registration list or plugin table.
5. Keep import merging unchanged in this PR. The slice uses the values the import resolver already merges. A follow-up issue will move import merging into the slice and document the complete pattern.
6. Leave `skip-if-decision` unchanged, because it works through a separate agent-side mechanism.
7. As each migration finishes, remove its compatibility field so the slice is the only source of truth. When extending a resolved config that may be shared by shallow workflow-data copies, copy the affected state before updating it. For example, sandbox mount and gateway default helpers return a new config rather than mutating the caller's config.

## Alternatives Considered

- **Keep the flattened fields and extend them per feature (status quo).** Every feature adds fields to `WorkflowData` and edits the extractor, orchestrator, and job builders. This is the growth pattern the issue describes, so it was rejected.
- **Use a generic feature registration list or plugin table.** This would let the orchestrator discover features automatically. It was rejected because the issue asks for directly called adapters, which keep the wiring explicit and easy to review.
- **Move import merging into the slice in this PR.** This would give a complete pattern in one change. It was deferred to a follow-up so this PR can keep existing merge behavior and compiled output unchanged.

## Consequences

**Positive**

- Skip-condition decoding, defaults, and validation live in one package whose unit tests run without constructing a compiler.
- `WorkflowData` keeps a single `FeatureSlices` container instead of six skip fields, so a new feature adds one container entry rather than new top-level fields.
- Compiled output is unchanged, so the lock-file and Wasm golden tests act as a regression check.

**Negative**

- Import merging for skip settings stays split between the import resolver and the slice until the follow-up lands, so the pattern is only partly demonstrated.
- Each new feature still needs an explicit adapter call in the orchestrator, so the wiring is not automatic.
- The adapter layer adds indirection for readers tracing skip-condition behavior from the job builders back to the slice.

---

*Drafted by the Design Decision Gate from PR #87097 and issue #87067; reviewed by the PR author.*
