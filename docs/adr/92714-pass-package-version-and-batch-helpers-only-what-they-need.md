# ADR-92714: Pass Package, Version and Batch Helpers Only What They Need

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author), pending review\
**Related**: PR #92714, issue #92711

## Context

Helpers that write Dependabot manifests, choose action versions, read repository settings, and run several compiles at once still received broad state: the whole compiler, a `WorkflowData`, a build, or a file context. Many of them needed only a few collected packages, a path, a version or feature tag, a pins service, or a reporter. Earlier narrowing work in this stack did not reach these helpers because they were not part of a job. Broad inputs make each helper's dependencies implicit and force tests to construct unrelated compiler state. The linked issue (#92711) sets acceptance criteria: no helper in this area takes a compiler, file, build, or workflow when it needs less; unused inputs are removed; public functions keep working; output and warning order are unchanged.

## Decision

Pass each helper in this area only the inputs it reads. Examples from the diff:

- `warnIfOutdatedActionVersion` takes an `actionPinServices` value instead of `*WorkflowData`. The nil-data guard moves to its caller, `applyActionPinToTypedStepWithPins`.
- `convertToRemoteActionRef` is a `buildSettings` method that takes the feature tag as a string, so it no longer reads the compiler or `WorkflowData`.
- `validateUvPackages` and the other package validators take a diagnostic sink rather than a compiler.
- Deferred diagnostics are reported through a reporter, and the `emitCountedWarning` wrapper is replaced by `report.Warning`.
- Unused parameters and their scope exceptions are removed.

Public compiler calls and version choices do not change. Generated lock, Dependabot, and other output stays byte-for-byte identical, and warnings keep their order. Workers still replay warnings in input order.

## Alternatives Considered

1. **Keep the existing receivers and parameters.** This avoids signature churn at call sites and in tests. It keeps hidden dependencies on compiler and workflow state, so a helper can read or change state it does not need.
2. **Move the helpers into separate packages.** This moves the same dependencies across a package boundary without reducing them. Issue #92711 lists splitting packages as a non-goal.

## Consequences

**Positive**

- Each helper's dependencies are visible in its signature. Tests can supply only the packages, paths, or reporters they need.
- Helpers cannot reach unrelated compiler or build state, which narrows the surface a future change can affect.

**Negative**

- The change touches 137 files, mostly signatures and call sites, including many test call sites. This increases review load.
- Callers now choose inputs, so changing a helper's dependencies requires updating its callers. Guards such as the nil-data check move to callers and must stay correct there.
