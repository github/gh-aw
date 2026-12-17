# Snapshot compiler inputs for source resolution

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89911](https://github.com/github/gh-aw/pull/89911)
- **Issue:** [#89907](https://github.com/github/gh-aw/issues/89907)

## Context

The compiler has three kinds of source resolution that build a short-lived `Compiler` from the host:

- Full workflow parsing (`workflowResolver` in `compiler_orchestrator_workflow.go`).
- Engine inspection (`resolveEffectiveEngineConfig` in `engine_resolution.go`).
- Continuation target inspection (`workQueueWorkerContinuationRoute` in `request_continuation.go`).

Before this change, each path copied host settings by hand. Full parsing used a shared `sourceResolver` field list and then assigned about fifteen more fields. Engine inspection used a separate, shorter field list. The two lists were not the same. For example, the engine list did not set `defaultGHHost`, `actionMode`, `repositoryPins`, or `dryRun`, which full parsing set separately. The PR evidence does not show whether these omissions were defects.

Compilation and parallel workers already had protection. `CloneForWorker()` copies fields explicitly, and `TestCompilerWorkerFieldOwnership` fails when a new `Compiler` field is not classified. Parsing and inspection had no equivalent guard, so a new host setting could reach compilation but be missing from inspection (the problem described in #89907).

Each resolution also has forces that a shared copy must not break:

- Each file needs fresh direct-read tracking and its own file identity and import-cache context.
- Full parses must accumulate their own totals and diagnostics, merge them on exit (including on failure), and share tip deduplication.
- Engine inspection must share batch feature-usage counts but keep its own totals.
- Continuation inspection must share the enclosing report and diagnostic destination.
- Worker output must be deferred only for full parses.
- The public compiler API and generated lock output must not change.

## Decision

Resolvers copy the host settings from one snapshot instead of listing fields by hand:

- `compilerInputs.sourceResolver(file)` copies the whole `compilerInputs` struct by value. It then sets the per-request state: file identity, a fresh `workflowReads` recorder, and empty prior-manifest, permission-warning, and allowed-domain caches.
- Three named constructors express each caller's contract on top of that snapshot:
  - `workflowResolver` (full parse) binds the request on the shared import cache, uses a fresh batch state, and shares tip deduplication. Its worker output stays deferred.
  - `engineResolver` (engine inspection) uses a fresh batch state, shares only feature-usage counts, and clears worker and action-pin-warning deferral.
  - `inspectionResolver` (continuation inspection) clears worker and action-pin-warning deferral and turns off `forceStaged`. It shares the enclosing batch state and diagnostic destination.
- Workers keep their explicit `CloneForWorker()` copy. That copy is still guarded by `TestCompilerWorkerFieldOwnership`.
- A shared `compilerFields` helper enumerates every `Compiler` field. `TestCompilerResolverFieldOwnership` requires each field to be classified for the parse, engine, and target resolvers, and its `default` case fails the test for any unclassified field.
- `pkg/workflow/README.md` documents the ownership rule: a new `Compiler` field must be classified in both ownership tests and exercised with a non-default value.

## Alternatives Considered

1. **Keep hand-maintained field lists per caller and rely on review.** This is the state before the PR. It already produced different lists for full parsing and engine inspection, and it gives no test signal when a new field is left out.
2. **Extend the explicit-copy pattern from `CloneForWorker()` to every resolver.** This would give each resolver its own copy list, with the ownership test as a backstop. It would still require every resolver to be edited when a field is added, and it keeps the duplicated lists that the change removes.

Splitting the shared settings struct into additional layers was excluded by the issue's non-goals, so it is not considered here.

## Consequences

Positive:

- A new `compilerInputs` field reaches full parsing, engine inspection, and continuation inspection by default. The ownership test fails until the field is classified for each resolver, so it cannot default to zero silently.
- The hand-copied field lists in `sourceResolver` and `workflowResolver` are replaced by one snapshot. The three resolvers differ only in their documented overrides.
- Test coverage now includes resolution as well as worker clones, using a fixture with non-default values.

Negative:

- Copying by value means that any new field holding mutable state is shared by every resolver unless `sourceResolver` resets it. Correctness depends on the ownership tests and review, not on the type system.
- Each new `Compiler` field must be classified in two ownership tests, which adds maintenance cost for every new setting.
- Workers still use their own explicit copy in `CloneForWorker()`. The snapshot pattern is not yet used for all four paths.
