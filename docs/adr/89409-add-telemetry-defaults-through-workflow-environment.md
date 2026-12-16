# ADR-89409: Add telemetry defaults through the workflow environment

**Date**: 2026-12-16\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)

---

### Context

Local metrics and configured exporters separately checked for existing keys and appended text to the workflow's `env:` block. Both need to respect values from the main workflow and its imports.

[Issue #89407](https://github.com/github/gh-aw/issues/89407) asks for telemetry to declare the defaults it wants and for the workflow environment to decide how to add them. Authored names come from the main workflow or its imports, and `WorkflowEnv.Sources` credits each one to its origin in the lock header. Generated defaults must not be credited to any author. Repeated preparation must not duplicate them, and suppressed telemetry must stay suppressed.

### Decision

Telemetry returns an ordered list of `workflowEnvDefault{name, yamlValue}` entries. `withWorkflowEnvDefaults` applies that list to the workflow environment.

- `otlpEnvDefaults` builds the list for both paths. Local metrics produce only `GH_AW_OTEL_METRICS`. Configured exporters produce the existing OTLP settings in their existing order.
- `withWorkflowEnvDefaults` skips names already present in the current YAML, including defaults from an earlier call, and appends the rest in list order.
- Authored YAML is never rewritten. Generated entries are not added to `Sources`, so they get no source annotation in the lock header.
- Suppressed telemetry yields no defaults. This differs from `otlp: false`, which disables export but keeps the local metrics default. Dry-run filtering of an already prepared environment is unchanged.
- The work-queue dispatcher uses the same operation through `buildWorkQueueDispatcherOTLPEnv`.

### Alternatives Considered

- **Keep separate injection paths.** Local metrics and configured exporters keep their own key checks and text edits. This was the previous state, and the diff removes it because it duplicates the add-if-missing rule.
- **Decode, merge and re-encode the mapping.** This would simplify key lookup but could change quoting, order, multiline values and the handling of unusual input. The existing lock bytes must stay stable.

### Consequences

**Positive**

- One operation checks names and adds missing defaults for both paths, so names, generated YAML, and source annotations agree.
- Authored lines are kept exactly, and repeated calls leave the YAML unchanged. The new test runs the operation twice and compares the result.
- Generated settings stay separate from authored sources, so lock headers credit only what the author declared.

**Negative**

- Name detection still runs a regex over raw YAML text. A key-like line inside a multi-line value can suppress a default, and the helper matches such lines on purpose.
- Defaults are still assembled as YAML text. Escaping of values such as the JSON payloads stays the caller's responsibility through `escapeYAMLSingleQuoted`.

---

*Reviewed by the PR author.*
