# Keep action, image and step evidence with the build

- **Status**: Draft
- **Date**: 2026-12-17
- **PR**: #89518
- **Issue**: #89511
- **Related**: ADR 87476 (per-compile scratch state), ADR 66039 (trusting compiler-generated wildcard App token steps)

## Context

Action pinning, container-image pinning and the manifest are fed by a compile-time cache and resolver that can be shared across workflows. Before this change, pin services were built from `Compiler` methods (`recordGeneratedActionRef`, `recordActionResolutionFailure`, `recordDockerImages`). Those methods wrote into whatever compiler-level state was current when the callback ran. Evidence therefore depended on the compiler's current job state rather than on the build that requested the lookup.

Concrete failure modes from the PR and its tests:

- A lookup that finishes after a retry has started can add its image or action reference to the new build's manifest.
- A discarded attempt can contribute accepted action usage, which affects cache pruning.
- Compiler-generated GitHub App token steps were recorded in a compiler-level map keyed by job, step ID, client ID and private key. A lookalike authored step in the same job, or in a later build, could inherit the wildcard repository exemption.

ADR 87476 moved per-compile scratch data into `compileState` and explicitly deferred post-compile results to a follow-up. This change is that follow-up for action, image and step evidence. The PR does not change permissions, pin choice, fallback handling, persistence, image validation, reachability checks or warning rules (per issue #89511 non-goals).

## Decision

1. **Collect pin evidence per build.** A `pinEvidence` value (`generatedActionRefs`, `actionResolutionFailures`, `dockerImages`, `dockerImagePins`) is allocated by `startCompile` and held as `compileState.pins`. `pinServices()` binds its record callbacks to that allocation, not to `Compiler` methods. When `pins` is nil, recording is a no-op. Standalone header and lint calls read through `pinInventory()`, which returns an empty inventory when no build is active.
2. **Keep shared resources shared.** The action cache, resolver and warning history stay shared across workflows. Only the evidence each build collects is per-build. Source lookup failures remain with the parsed workflow until reporting.
3. **Track generated GitHub App step origins at construction.** `compileState.wildcardAppTokenSteps` is an `appTokenOrigins` map written by `record(...)` when the compiler builds a token step, and in the plugin installation path. Validation clones the map for each pass, and `consume` removes an origin when it exempts a step. Each generated step can exempt at most one authored step, and an authored lookalike cannot reuse the exemption.
4. **Bind services to their build.** Pin warnings capture the diagnostic sink at service construction. The build value is copied into the services struct, so later changes to `compilerBuild` do not affect an in-flight build.
5. **Document the boundary.** `pkg/workflow/README.md` states what is shared across workflows and what is collected anew for each build.

## Alternatives Considered

> Alternatives are inferred from the diff. The author should confirm which were actually evaluated.

1. **Keep compiler-level fields and reset them in `resetForCompile`.** Rejected because a service closure captured before a reset (a failed build, or a retry) can still write into the next build's state. The `TestPinServicesKeepEvidenceWithRequestingBuild` test covers this case.
2. **Return evidence from each resolver call.** This would make evidence explicit, but it changes the shared resolver's signatures and every caller. Binding a per-build collector at service construction keeps existing signatures and still gives each build its own inventory.
3. **Keep the per-validation `seen` map for App steps.** This does not stop a compiler-level origin from being reused by a lookalike in a later build. Per-pass cloning with consume-on-use closes that gap.

## Consequences

### Positive

- Manifest contents (actions, containers, resolution failures) come only from the requesting build. Discarded attempts do not contribute accepted action usage.
- Each generated GitHub App step exempts at most one step, and lookalike authored steps keep their own repository-scope requirement.
- Shared cache and resolver behaviour is preserved, so cached and uncached results can be compared directly.

### Negative

- A missing `pins` value silently drops evidence rather than failing. The nil guards in `pinServices` prevent a crash but make the loss easy to miss.
- Tests that inspect internal fields (`compileState.pins.dockerImages`, `compileState.wildcardAppTokenSteps`) are coupled to the new layout.
- Two evidence paths now exist: per-build `pinEvidence` and the shared resolver cache. A future change could move shared mutable state back into per-build data, or the reverse.
