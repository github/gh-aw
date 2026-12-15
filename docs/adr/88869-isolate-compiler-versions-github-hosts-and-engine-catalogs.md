# ADR-88869: Isolate compiler versions, GitHub hosts and engine catalogs per instance

- **Status:** Draft
- **Date:** 2026-12-15
- **Pull request:** #88869
- **Linked issue:** #88843

## Context

The workflow compiler read three process-wide values while compiling:

1. The compiler version and release flag (`SetVersion`, `SetIsRelease`, read through `GetVersion` and `IsRelease`).
2. The default GitHub host (`SetDefaultGHHost`, read through `getDefaultGHHost`).
3. The base engine registry (`GetGlobalEngineRegistry()`).

Callers and tests overwrite these globals, so two compilers with different settings in one process can affect each other. Issue #88843 reports that changing CLI defaults can change which version an existing compiler writes into a workflow, and which GitHub host it uses for lookups. It also asks for no shared mutable globals on the compile path.

Constraints from the issue and PR body:

- CLI flags, remote import routing, and the defaults for standalone callers must not change.
- Wasm build-tag stubs stay unless injection clearly simplifies them.
- Compiled lock-file output must not change. The PR reports that all 381 repository workflows recompile without lock changes, and that race and Wasm golden tests pass. This ADR does not independently verify those results.

## Decision

Each `Compiler` owns the values it needs for one compilation, captured at construction:

1. **Build identity.** `NewCompiler` snapshots the CLI defaults into `compilerBuild{version, release}` before applying options. `WithVersion` overrides the version. Emitted `GH_AW_VERSION` and `GH_AW_COMPILED_VERSION` values come from this snapshot through `emittedVersion()`.
2. **Default host.** `WithDefaultGHHost` sets the host used when `GH_HOST` is unset. The CLI passes in the host it detected for this run.
3. **Engine catalog.** `WithEngineCatalog` stores a clone of the base catalog. Each workflow starts from its own copy of those base registrations, including worker clones from `CloneForWorker`. Registered engines and definitions must be immutable after construction.
4. **Request scope.** `requestContext()` carries the compiler's default host into GitHub CLI subprocesses and the action resolver. The empty host is an explicit value, so a public-host request does not inherit a later CLI default.
5. **Built-in policy.** Built-in policy lookups use `builtinRegistry()`, a `sync.OnceValue`. Registrations made through the public singleton do not affect them.

Process-wide setters and `GetGlobalEngineRegistry()` remain. They supply CLI defaults and serve standalone callers. The compiler does not read the singleton during compilation.

## Alternatives Considered

The issue and PR do not record alternatives. The options below are inferred from the diff and the issue's non-goals, and the author should confirm or correct them.

1. **Serialize compilations and swap globals per run.** This would avoid concurrent interference, but compilers would still share mutable globals. It also cannot satisfy the issue's goal of concurrent compilers with distinct settings.
2. **Thread version, host and catalog as explicit parameters through every helper.** This avoids compiler fields, but it changes many signatures across the compile path. The diff instead stores the values on the compiler and reads them through `requestContext`.
3. **Remove the process-wide defaults and require explicit options everywhere.** This gives the cleanest contract, but it breaks standalone callers and CLI defaults. The PR lists those defaults as non-goals.

## Consequences

**Positive**

- Compilers with different versions, GitHub hosts and engine catalogs can run side by side without sharing state. A compiler's emitted version and pin host are fixed at construction.
- Engine definitions registered while one workflow compiles do not leak into other workflows or into built-in policy lookups.
- The change is covered by a host-contract test and a worker field-ownership test, which should catch drift between compiler fields and worker clones.

**Negative**

- The process-wide globals remain. The issue's goal of zero shared mutable globals is only partly met, and new code that reads the global instead of the compiler field would reintroduce the problem.
- Two sources of defaults now exist (CLI globals and per-compiler fields). Developers must know which one applies at each call site.
- Cloning the base catalog for each workflow adds allocation and copy work during compilation. The cost has not been measured.
- Every new compiler field must be kept in sync with `CloneForWorker` and the worker ownership test.
