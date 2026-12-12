# ADR-87487: Make the Resolved Observability Slice the Only Source for Observability Readers

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87483](https://github.com/github/gh-aw/issues/87483), [PR #87487](https://github.com/github/gh-aw/pull/87487), [PR #87408](https://github.com/github/gh-aw/pull/87408), [ADR-87346](./87346-resolve-observability-settings-in-observability-slice.md), [ADR-87408](./87408-switch-observability-auth-readers-to-slice-adapter.md)

## Context

ADR-87346 made the observability slice (`pkg/workflow/feature/observability`) the resolver of observability settings, and ADR-87408 moved the auth, permission, and job-level telemetry readers onto the slice through the compiler adapter `resolvedObservability(data)`.

The adapter still contained a fallback. When `Slices.Observability` was not resolved, `resolvedObservability` re-decoded `RawFrontmatter["observability"]` and `RawFrontmatter["metadata"]` on demand through `resolveObservabilityFromData`. That path:

- read raw frontmatter from inside the observability adapter, which the decode-once rule forbids;
- logged and swallowed decode errors, returning a zero-value slice, so a caller that skipped the resolve phase got silently different behavior;
- handled dry runs through a separate `DryRun` branch, duplicating the slice's own dry-run state;
- was duplicated by a validation check in `validateWorkflowData`, and `injectOTLPConfig` wrote the lazily resolved value back into `Slices.Observability`.

Issue #87483 asks for the fallback to be removed so the resolved slice is the single source of truth and later slice migrations do not copy the pattern. The PR author's stated forces are the decode-once rule and avoiding a workaround that coding agents might copy into future migrations.

Not verified by this gate: whether workflow lock files and Wasm golden outputs are unchanged, which the linked issue lists as acceptance criteria.

## Decision

1. `resolvedObservability(data)` returns `data.Slices.Observability`, or the zero value when `data` is nil. It no longer re-decodes raw frontmatter, and `resolveObservabilityFromData` is removed.
2. An unset (zero-value) observability slice means observability is not configured. Readers ignore `RawFrontmatter["observability"]` in that state.
3. The duplicate raw-frontmatter fallback check is removed from `validateWorkflowData` in `pkg/workflow/compiler.go`. Compilation resolves observability once, during parsing.
4. `injectOTLPConfig` no longer writes a lazily resolved value back into `workflowData.Slices.Observability`. Validation and injection do not mutate the slice.
5. Tests that build `WorkflowData` by hand populate `Slices.Observability` directly, using `observability.Resolved{...}` or the `resolveTestObservability` helper. Tests that need a resolved slice from raw frontmatter call `compiler.resolveObservability` explicitly first. A regression test, `TestObservabilityReadersIgnoreRawFrontmatterWhenSliceUnset`, verifies that an unset slice ignores raw frontmatter and that `CompileToYAML` does not re-decode invalid raw observability settings.

## Alternatives Considered

- **Keep the lazy fallback for hand-built test structs.** Rejected: it keeps raw map reads inside the adapter, keeps swallowing decode errors, and gives future migrations a pattern to copy.
- **Keep the fallback but propagate decode errors instead of swallowing them.** Rejected: this fixes only the error-handling gap. Raw frontmatter reads would stay in the reader path, leaving two read paths for the same settings, which ADR-87346 and ADR-87408 were written to remove.
- **Have validation or injection populate `Slices.Observability` when it is unset.** Rejected: ADR-87408 requires validation not to mutate the slice. Writing a resolved value back from a reader makes the slice's state depend on call order.

## Consequences

**Positive**
- Observability readers have one read path, the resolved slice, which matches the pattern used by the environment, domain, and auth readers in ADR-87393 and ADR-87408.
- Decode errors surface during parsing, not as silent zero values inside readers.
- The regression test makes the "unset means not configured" rule explicit, so the lazy pattern is less likely to return in later migrations.

**Negative**
- Hand-built `WorkflowData` values that set only `RawFrontmatter` now get no observability behavior. Programmatic callers must go through parsing or call `compiler.resolveObservability` first.
- Dry-run suppression now depends on the slice already being in its `DryRun()` state. Code that bypasses parsing must set that state itself, as the telemetry dry-run test now does explicitly.
- Several unit tests were rewritten to populate the slice directly, so they exercise the reader and no longer the raw-to-slice decode path.

---

*Drafted by the Design Decision Gate for PR #87487. Requires author review before merge.*
