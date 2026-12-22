# ADR-91689: Choose Build Settings Once Before Creating Jobs

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91689, issue #91685

## Context

The compiler kept host options (strict mode, force-staged, dry run, trial mode, samples, split, GHES artifact compatibility, environment override) in the same `compilerInputs` struct as caches, warnings, and per-file state. Some code changed shared values during a check. `withStrictMode` set `c.strictMode`, ran the check, and restored the previous value with `defer`. A separate `compilePolicy` in `compileState` held `Strict` and `UseSamples` for each compile run.

Issue #91685 asks for these constraints:

- Trial, dry-run, samples, staged-output, strictness, split, GHES compatibility, and environment settings are fixed before the first job is built.
- Checking one file must not switch a shared setting and switch it back.
- Parallel, watch-mode, repeated, and retried compilations must match compiling each file alone.
- Command-line, repository, and workflow precedence, defaults, warnings, and lock files must not change.

Forces that constrain the design:

- Parallel workers each clone the compiler (`CloneForWorker`) and must not share mutable settings.
- Source checks run before all imports are available, so they cannot always use the final workflow strictness.

## Decision

Group host build settings in a `buildSettings` value embedded in `compilerInputs`.

- `NewFileCompiler` sets host defaults from `CompilerOptions` into `buildSettings`.
- `beginCompilation` calls `bindBuildSettings(workflowData, file)` once for each workflow. It applies the file's inherited split flag, resolves workflow strictness and samples, and marks the value as bound.
- Job builders read the bound value. Narrow helpers such as `effectiveTrial()` and `dryRunEffects()` return only what a job needs.
- Validation that needs different strictness uses `forValidation(strict)`, which returns a copy of the compiler with that strictness. `withStrictMode` save-and-restore is removed.
- The `compilePolicy` struct is removed from `compileState`.
- `CloneForWorker` copies `buildSettings` by value.
- The field ownership tests (`TestCompilerResolverFieldOwnership`, `TestCompilerWorkerFieldOwnership`) treat the embedded settings as compiler fields.

## Alternatives Considered

1. **Keep save-and-restore toggling (status quo).** `withStrictMode` restores the previous value with `defer`. The code path stays the same, but the shared compiler changes during each check, and any concurrent or re-entrant reader can see the temporary value. Not chosen.
2. **Keep a per-compile policy beside the host options (the removed `compilePolicy`).** Strictness and samples would be resolved per compile, but trial, dry-run, staged-output, and environment settings would stay in the shared struct. Build choices would then live in two places. Not chosen.
3. **Pass every setting as an explicit parameter to every job builder.** Dependencies would be visible at each call, but many compiler and test signatures would change. The chosen design binds one value per workflow and passes narrow values only where a helper needs them. Not chosen.

## Consequences

Positive:

- Build choices are fixed before the first job is built. Checking a file cannot leave strictness changed.
- Workers and validation copies receive the same settings by value, so no restore step is needed.
- A new host setting has one declaration point, and the field ownership tests enforce its classification.

Negative:

- `workflowStrict` and `effectiveUseSamples` now have bound and unbound paths. Code that calls them before binding gets the older behavior, so contributors must know when binding occurs.
- Each validation copy duplicates the compiler struct. Pointer fields such as the diagnostic destination and lookup services stay shared.
- Many tests now construct `buildSettings{...}` explicitly. This enlarges the diff but does not change behavior.
