# ADR-92591: Build Threat Detection Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92591, issue #92565, ADR-92419 (build shared workflow steps from named fields), ADR-92511 (build activation steps as data)

## Context

Threat detection runs as a separate job after the agent. Its steps are built in `pkg/workflow/threat_detection_steps.go`, `threat_detection_external.go`, `threat_detection_arc_dind.go`, and `threat_detection_job.go`. Most of these builders return `[]string` YAML lines. The external detector path also reads parts of the engine step back from that text: `extractStepEnvLines` searches the generated lines for the step's `env:` entries. A setup script that mentions the same step ID can therefore be picked up by mistake.

The text builders are tracked by allowlists in `pkg/linters/stepyaml/steps.txt` and `pkg/linters/broadparam/exceptions.txt`. Each new builder needs a new allowlist entry.

Constraints from issue #92565 and the PR body: detection keeps its permissions, mounts, network limits, time limits, and verdict rules; scanning and model choice do not change; lock files should be unchanged. The lock-file claim is the author's statement and was not verified by the gate.

## Decision

Build threat detection steps from named fields as `actions.RunStep` or `actions.ActionStep` values instead of YAML text lines.

- Builders take typed inputs, for example `buildPublishDetectionCandidateStep(outputs *SafeOutputsConfig)` and `buildResetDetectionResultsStep(arcDind, hasSetup bool)`. They set name, ID, `if`, `continue-on-error`, and `env` as typed fields.
- The external detector takes its environment from the execution step's `env` field (`registeredDetectorEnv`) instead of searching text.
- The execution step is built as `[]actions.Step`. Custom detection steps from workflow configuration are typed too (`buildCustomThreatDetectionSteps`).
- Authored mappings (`actions.RawStep`) remain accepted by `jobsteps.List.Reserve`. Generated slots reject them in `LowerSlot`, and `renderGeneratedStep` renders them through `ConvertStepToYAML`.
- Remove allowlist entries for replaced builders. Do not add entries for typed builders.

## Alternatives Considered

- **Keep text builders and grow the allowlists.** No new renderer is needed. Each builder adds an allowlist entry, and the external detector still copies env from text.
- **Convert all detection, token, and runtime steps in one change.** This would give one representation everywhere, but it is wider than issue #92565 and makes review and lock-file verification harder.
- **Keep text builders and parse the rendered YAML for env values.** This is the current external-detector behavior. Its step-ID matching is the bug this change removes, so it is rejected.

## Consequences

**Positive**

- The external detector reads the execution step's env from a field. Setup scripts that mention the same step ID no longer affect it.
- Detection builders are typed and share the step renderer, so quoting and escaping follow one path.
- Many `steps.txt` entries and several `exceptions.txt` entries are removed. Future detection builders do not need new allowlist entries.

**Negative**

- During the transition, detection has two representations: typed steps and legacy text or `RawStep`. `jobsteps` and `renderGeneratedStep` each gain a special case.
- The stepyaml linter gains two owner-based exemptions (`renderGeneratedStep` and `buildCustomThreatDetectionSteps`). Issue #92565 asks for exceptions to be removed, so these need reviewer attention.
- Several test assertions now expect quoted env values (for example `GH_AW_LLM_PROVIDER: "anthropic"` and `GH_AW_HARNESS_MAX_RETRIES: "0"`). The rendered step text for these values therefore changed. The PR states that no generated workflows change, but the diff does not prove it. Compare the compiled lock files before merge.

Drafted by the Design Decision Gate from PR #92591 evidence. Tests and compilation were not run by the gate.
