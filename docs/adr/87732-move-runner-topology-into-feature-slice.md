# ADR-87732: Move Runner Topology Configuration into a Feature Slice

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87731](https://github.com/github/gh-aw/issues/87731), [PR #87732](https://github.com/github/gh-aw/pull/87732), [ADR-87583](87583-move-workflow-policy-into-feature-slice.md) (feature-slice pattern), [ADR-75445](75445-decouple-cli-installation-privilege-from-runner-topology.md) (`runner.installation` policy)

## Context

The top-level `runner` key sets the execution topology (`topology: arc-dind`) and the Copilot CLI installation privilege (`installation: rootless | privileged`). Before this change:

- `extractRunnerConfig` in `pkg/workflow/runner_config.go` read the raw frontmatter map and stored the result in the flattened `WorkflowData.RunnerConfig` field.
- Validation (`validateRunnerConfig`), the installation policy (`useRootlessCLIInstallation`), and topology queries (`isArcDindTopology`, `getRunnerTopology`) were package-level helpers that read that flattened field.
- `installation` was an untyped string, while `topology` had its own `RunnerTopology` type.
- `buildThreatDetectionWorkflowDataWithPins` copied `RunnerConfig` by hand to the detection job.

Issue #87731 asks for this setting to move into its own feature slice, following the pattern in ADR-87583, and for the workflow-data field to be removed.

Forces on the design:

- AWF uses the topology value as its single runner-detection signal, so the supported values and error messages must not change.
- Compiled output for existing workflows must not change. Local validation found no workflow lock-file drift.
- The `WorkflowData` field count is ratcheted (`maxWorkflowDataFields`), so removing a field must be an explicit change.

## Decision

Create `pkg/workflow/feature/runner` to own the top-level `runner` section:

- `Decode(section any) (Config, error)` decodes the raw section. An absent or null section returns the zero `Config`. `topology` and `installation` must be strings.
- `Config` holds typed `Topology` and `Installation` values, with these methods:
  - `Validate()` accepts the supported topology and installation values and rejects `installation: privileged` with `arc-dind`.
  - `IsArcDind()` reports whether the topology is `arc-dind`.
  - `UseRootlessCLIInstallation()` returns the explicit installation choice when one is set. Otherwise it returns true only for ARC/DinD.
- `buildInitialWorkflowData` populates `FeatureSlices.Runner` through `decodeSection`. Compatibility checks run during compilation, not during decoding, so parse-only callers can still inspect workflows and incompatible settings retain the `compilation_error` classification.
- `WorkflowData.RunnerConfig`, `runner_config.go`, and the old extractor and validator are removed. `isArcDindTopology` and `getRunnerTopology` remain as thin wrappers over the slice.

## Alternatives Considered

1. **Keep `RunnerConfig` on `WorkflowData` and move only the decoder.** This is a smaller change, but the flattened field and the slice would both hold the setting and could drift. Issue #87731 asks for the field to be removed.
2. **Keep the raw extractor and add typed accessors.** This leaves raw `runner` reads outside the decoder, which the issue's acceptance criteria prohibit, and keeps `installation` as an untyped string.
3. **Stage the migration over several PRs.** Staging would keep the field alive longer. The runner settings can move together, so this PR removes the field in one step.

## Consequences

**Positive**

- One decoder, one validator, and one installation policy now live in `runner.Config`. The new package has unit tests, and compiler tests cover propagation and the `arc-dind` + `privileged` rejection.
- `WorkflowData` loses a field (the ratchet drops from 178 to 177). Threat detection receives the runner setting through slice state instead of a hand-copied field.
- `Installation` is a typed value, so the type checker covers its uses.

**Negative**

- The old extractor silently ignored malformed types. The decoder now rejects them even when schema validation is bypassed. The unchanged workflow schema already requires an object with string values for `topology` and `installation`, so valid workflow syntax is unaffected.
- Tests that constructed the old flattened field now use slice state.

---

*ADR drafted by the Design Decision Gate and reviewed by the PR author.*
