# ADR-84758: Inherit workflow_call Model Input Default from Imported Fragment

**Date:** 2026-12-05\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR authored by pelikhan)\
**Pull Request:** [#84758](https://github.com/github/gh-aw/pull/84758)

## Context

Shared fragments can set `model:` as the fleet-wide default agent model. Workflows that offer a runtime override bind `engine.model: ${{ inputs.model }}` and declare a `workflow_call` input. GitHub Actions applies an input's `default:` only when the caller omits the input, so each compiled lock needs a literal default.

Before this PR, that literal default had to be copied into every reusable workflow. Changing the fleet model meant editing many workflow sources instead of one fragment and recompiling. Issue #80687 requests compile-time inheritance from the fragment, and the PR body states `Fixes #80687`.

Forces:

- The imported fragment should remain the single source of truth for the default model.
- Runtime override through `inputs.<name>` must keep working.
- Authors may already set an explicit input default, which must not be overwritten.
- Dynamic or compound model values have no literal value to inherit at compile time.
- Several imports may define `model`, so the winner must be deterministic.

## Decision

At compile time, when the resolved agent model is exactly one `${{ inputs.<name> }}` or `${{ inputs['<name>'] }}` reference, and `<name>` is a declared `workflow_call` input of type `string` with no `default` key, fill that input's `default` with the imported model preference.

- The candidate is the first nonempty imported model preference in discovery order: direct imports before nested imports, and top-level `model` before preference-only `engine.model` within a fragment. If that candidate is blank or dynamic, inheritance is skipped rather than trying later imports.
- Any explicit `default` key wins, including `""` and `null`.
- Input matching is case-insensitive; ambiguous names differing only by case do not match. Inheritance is skipped for dynamic or interpolated imported models, compound or prefixed references, undeclared inputs, non-string inputs, and `workflow_dispatch` triggers.
- Inheritance never creates inputs, changes the runtime `inputs` binding, or affects caller-side expressions.
- The step runs in `setupEngineAndImports` after the engine model is resolved and merged.

## Alternatives Considered

1. **Keep duplicating the model default in every workflow (status quo).** Rejected. Changing the fleet default still requires editing every workflow source, which is the problem issue #80687 describes.
2. **Inherit only for an input literally named `model`.** Rejected in this PR, which accepts any input name, including bracket references such as `${{ inputs['agent-model'] }}`. Issue #80687 left this as an open question. A narrower rule is simpler to document, but it does not support fleets that use a different input name.
3. **Document a manual convention or use caller-side expressions such as `fromJSON(...).model || '...'`.** Rejected. Caller-side expressions cannot read fragments at expression time, and issue #80687 places them out of scope.
4. **Also fill `workflow_dispatch` input defaults.** Rejected in this PR, which leaves dispatch defaults unchanged. Dispatch defaults are not tied to the reusable-workflow override path that the issue targets.

## Consequences

Positive:

- One fragment edit and a recompile update the compiled `workflow_call` default for every workflow that binds `engine.model` to an input.
- Explicit defaults and runtime overrides are preserved. The PR adds unit coverage for direct, bracket, explicit, empty, null, dispatch, and dynamic cases, plus end-to-end compilation that checks the source file is not rewritten.

Negative:

- The lock's input default can come from an imported file that the workflow source does not show, which may surprise authors who read only the workflow.
- Precedence across several imports is first-nonempty in discovery order, so reordering imports can change the inherited default.
- Dynamic model preferences do not inherit, so those workflows still need an explicit default.
- The rule adds compile-time behavior that must be documented in `docs/src/content/docs/reference/imports.md` to remain discoverable.
