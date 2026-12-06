# ADR-85095: Add Compile-Time Constants with Imported YAML Anchor References

**Date:** 2026-12-06\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR authored by pelikhan)\
**Pull Request:** [#85095](https://github.com/github/gh-aw/pull/85095)

## Context

Shared fleets keep a default agent model in an imported fragment (`model: …`). A consumer that exposes a runtime override binds `engine.model: ${{ inputs.model }}` and declares a `workflow_call` input `model`. GitHub Actions applies an input default only when the caller omits the input, so every compiled lock needs a literal `default:`. Before this PR, that literal could not come from the imported fragment, so each consumer copied the same model string. Changing the fleet default meant editing many workflow sources instead of one fragment followed by recompilation. Issue #80687 asks for this inheritance, and the PR body closes it with `Fixes #80687`.

Before this PR, YAML anchors in frontmatter were local to their own document. Imported files could not expose a named value to the importing workflow, and the compiler had no pass that resolved imported aliases before schema validation and workflow generation.

Forces:

- The fragment should be the single source of truth, with one edit and one recompile to update consumers.
- Inheritance must be explicit. Implicit coupling to input names or to `engine.model` bindings would change behavior silently.
- GitHub Actions expressions cannot read imported files at runtime, so the value must be a compile-time literal.
- Explicit `default:` values in the source must still win, so callers and authors keep control.
- The compiled lock must not gain a new `constants` field, and reparsing must work after aliases resolve.

## Decision

Add a top-level `constants:` frontmatter field. Its YAML anchors (`&name`) are exported to the importing workflow and to nested imports. Aliases (`*name`) are resolved at compile time, before schema validation and workflow generation.

- Only anchors declared under `constants` are exported. Other anchors stay file-local.
- Exported anchor names must be unique across the import graph. Duplicate names, missing references, cyclic definitions, and `${{ }}` expressions anywhere in constant values are compile errors.
- Constants may hold strings, numbers, booleans, nulls, arrays, or mappings. The compiler does not emit `constants` to the lock.
- Inheritance is requested only by writing an alias in a YAML value. No input name or model binding receives automatic inheritance, and an explicit `default:` is never replaced.
- The resolved frontmatter is kept in a separate `ResolvedYAML` field. Original lines remain authoritative for diagnostics and lock hashing, while consumers that reparse frontmatter use the resolved form.
- Imported constants are preserved when `aw` documents are edited. The emitter restores the original anchor names.

## Alternatives Considered

1. **Implicit inheritance from an imported `model:` into any `workflow_call` input named `model` or bound through `engine.model: ${{ inputs.<name> }}`.** This is the default the issue proposes. It requires no authoring change, but it couples behavior to input names and bindings, and the issue leaves the naming and precedence questions open. Rejected because inheritance would happen silently and would depend on names. The chosen design makes inheritance explicit.
2. **Export all YAML anchors from imported files.** This needs no new field, but it widens the cross-file surface of every fragment, including anchors used only inside one file. Rejected because the design keeps the exported set small and declared.
3. **Resolve the value at runtime with GitHub Actions expressions in the caller.** This is out of scope in the issue. Expressions cannot read fragments, and the lock must contain a literal default. Rejected as infeasible.

## Consequences

Positive:

- Changing only the fragment constant and recompiling updates each consumer's compiled `workflow_call` default. Callers can still override the input at runtime.
- Inheritance is explicit and independent of input names, so an accidental rename cannot silently change the model.
- Validation rejects runtime expressions in constants, so compiled output stays deterministic.
- The lock contains no `constants` field, so the generated workflow shape does not change for existing workflows.

Negative:

- The parser gains a pre-validation resolution pass, including an extra import graph walk, a `ResolvedYAML` side channel threaded through `FrontmatterResult`, `aw.Document`, and `WorkflowData`, and a re-marshal path for imports that depend on constants.
- Import paths that feed constant resolution must be literal, so constant-dependent imports cannot use `${{ }}` path expressions.
- Authors must learn YAML anchor and alias syntax, and exported anchor names must be unique across the whole import graph.
- The document emitter now has special handling to preserve anchors, which increases maintenance surface.

**Open questions (not resolved by PR evidence):** the issue asks which value wins when several imports set `model`. The PR states that the normal import precedence for fields such as `model` is unchanged, but it does not describe the multi-import case for constant inheritance explicitly.
