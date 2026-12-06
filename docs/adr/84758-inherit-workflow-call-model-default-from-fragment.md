# ADR-84758: Inherit workflow_call Model Input Default from Imported Fragment

**Date:** 2026-12-05\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR authored by pelikhan)\
**Pull Request:** [#84758](https://github.com/github/gh-aw/pull/84758)

## Context

Shared fragments can set `model:` as the fleet-wide default agent model. Workflows that offer a runtime override bind `engine.model: ${{ inputs.model }}` and declare a `workflow_call` input. GitHub Actions applies an input's `default:` only when the caller omits the input, so each compiled lock needs a literal default. The workflow source should make the fragment-to-input relationship explicit.

Before this PR, that literal default had to be copied into every reusable workflow. Changing the fleet model meant editing many workflow sources instead of one fragment and recompiling. Issue #80687 requests compile-time model defaults from fragments, and the PR body states `Fixes #80687`.

Forces:

- The imported fragment should remain the single source of truth for the default model.
- Runtime override through `inputs.<name>` must keep working.
- Authors may already set an explicit input default, which must not be overwritten.
- Dynamic or compound model values have no literal value to inherit at compile time.
- Several imports may define `model`, so the winner must be deterministic.

## Decision

At compile time, resolve an explicitly authored `default: ${{ imports.model }}` in a `workflow_call` input declaration to the selected imported model preference.

- The candidate is the first nonempty imported model preference in discovery order: direct imports before nested imports, and top-level `model` before preference-only `engine.model` within a fragment.
- The target input must be declared with type `string`. Missing, blank, or dynamic imported values cause compilation to fail when the expression is used.
- Only the exact expression in a `workflow_call` input default is resolved. Other input defaults, runtime input bindings, caller-side expressions, and `workflow_dispatch` inputs are unchanged.
- The step runs in `setupEngineAndImports` after imported model preferences are resolved.

## Alternatives Considered

1. **Keep duplicating the model default in every workflow (status quo).** Rejected. Changing the fleet default still requires editing every workflow source, which is the problem issue #80687 describes.
2. **Infer a default whenever `engine.model` references an input with no default.** Rejected. This is implicit and makes generated defaults difficult to discover from workflow source.
3. **Use caller-side expressions such as `fromJSON(...).model || '...'`.** Rejected. Caller-side expressions cannot read imported fragment values at compile time, and issue #80687 places them out of scope.
4. **Also fill `workflow_dispatch` input defaults.** Rejected in this PR, which leaves dispatch defaults unchanged. Dispatch defaults are not tied to the reusable-workflow override path that the issue targets.

## Consequences

Positive:

- The workflow source explicitly marks defaults that should resolve from imported model preferences.
- One fragment edit and a recompile update each marked `workflow_call` default; runtime callers can still provide an override.
- The PR adds unit coverage for exact expression resolution, no implicit behavior, explicit defaults, unsupported input types, missing/dynamic preferences, dispatch triggers, and end-to-end compilation that checks the source file is not rewritten.

Negative:

- The resolved lock's input default comes from an imported file, though the workflow source explicitly identifies the dependency.
- Precedence across several imports is first-nonempty in discovery order, so reordering imports can change the inherited default.
- Dynamic model preferences cannot be resolved as defaults, so using the expression with such a preference fails compilation.
- The new compile-time expression must be documented as a specialized compiler feature.
