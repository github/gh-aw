# ADR-92591: Build Threat Detection Steps as Data

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92591, issue #92565, ADR-92419 (build shared workflow steps from named fields), ADR-92511 (build activation steps as data)

## Context

Threat detection runs as a separate job after the agent. The compiler used to assemble its steps as YAML lines. For engines registered through the public Go interface, the detector searched those lines for the execution step ID and copied its environment. A setup script mentioning the same ID could be mistaken for that step.

Keep the detector's permissions, mounts, network limits, time limits and verdict rules separate from the agent's. Scanning, model choice and compiled workflows must not change.

## Decision

Build threat detection steps from named fields as `actions.RunStep` or `actions.ActionStep` values instead of YAML text lines.

- Builders take typed inputs, for example `buildPublishDetectionCandidateStep(outputs *SafeOutputsConfig)` and `buildResetDetectionResultsStep(arcDind, hasSetup bool)`. They set name, ID, `if`, `continue-on-error`, and `env` as typed fields.
- Built-in engines supply their bindings directly. Decode registered engines' public output as step mappings and use only the environment of the step whose ID is `agentic_execution`.
- The execution step is built as `[]actions.Step`. Custom detection steps from workflow configuration are typed too (`buildCustomThreatDetectionSteps`).
- Use the same authored-step reader as the agent job. Reserve positions before and after detection and fill them with the guarded custom steps. Generated steps cannot use this representation.
- Pass expression-valued target settings to the host through step environment bindings. Write them as JSON values in the detector's own AWF configuration and unset the bindings before launching the engine.
- Remove allowlist entries for replaced builders. Do not add entries for typed builders.

## Alternatives Considered

- **Keep text builders.** This keeps the detector dependent on formatting and duplicates quoting rules.
- **Convert all detection, token, and runtime steps in one change.** This would give one representation everywhere, but it is wider than issue #92565 and makes review and lock-file verification harder.
- **Change the public engine interface.** Requiring structured output from all engines would break registered adapters.

## Consequences

**Positive**

- The external detector reads the execution step's env from a field. Setup scripts that mention the same step ID no longer affect it.
- Detection builders are typed and share the step renderer, so quoting and escaping follow one path.
- Many `steps.txt` entries and several `exceptions.txt` entries are removed. Future detection builders do not need new allowlist entries.

**Negative**

- During the transition, shared engine installation scripts can still arrive as text. They must stay in order with typed and authored steps.
- Tests of intermediate steps now see the final quoting earlier. Compiling all 384 repository workflows produced no file changes and the same 255 warnings.

Drafted by the Design Decision Gate and reviewed by the PR author.
