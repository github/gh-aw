# ADR-89409: Add telemetry defaults through the workflow environment

**Date**: 2026-12-16\
**Status**: Draft\
**Deciders**: rabeckett (PR author)

---

### Context

Telemetry adds OTLP and metrics settings to a compiled workflow's `env:` block. Before this change, two paths did this separately: local metrics (`injectLocalOTLPMetricsDefault`) and configured exporters (`buildOTLPConfigEnvLines`, with its header, payload, and attribute helpers). Each path checked for existing keys and appended text to `WorkflowData.Env.YAML`.

[Issue #89407](https://github.com/github/gh-aw/issues/89407) asks for telemetry to declare the defaults it wants and for the workflow environment to decide how to add them. Authored names come from the main workflow or its imports, and `WorkflowEnv.Sources` credits each one to its origin in the lock header. Generated defaults must not be credited to any author. Repeated preparation must not duplicate them, and suppressed telemetry must stay suppressed.

### Decision

Telemetry returns an ordered list of `workflowEnvDefault{name, yamlValue}` entries. `withWorkflowEnvDefaults` applies that list to the workflow environment.

- `otlpEnvDefaults` builds the list for both paths. Local metrics produce only `GH_AW_OTEL_METRICS`. Configured exporters produce the existing OTLP settings in their existing order.
- `withWorkflowEnvDefaults` skips any name already present in the authored YAML, as matched by `workflowEnvHasKey`, and appends the rest in list order.
- Authored YAML is never rewritten. Generated entries are not added to `Sources`, so they get no source annotation in the lock header.
- Suppressed telemetry (from `DryRun`) yields no defaults, because `PrimaryEndpoint` returns the zero value for suppressed or disabled state.
- The work-queue dispatcher uses the same operation through `buildWorkQueueDispatcherOTLPEnv`.

### Alternatives Considered

- **Keep separate injection paths.** Local metrics and configured exporters keep their own key checks and text edits. This was the previous state, and the diff removes it because it duplicates the add-if-missing rule.
- **Credit generated defaults to a source.** Generated entries could be annotated as telemetry or as the main workflow. The lock header would then show settings the author never wrote, which [Issue #89407](https://github.com/github/gh-aw/issues/89407) rules out.

### Consequences

**Positive**

- One operation checks names and adds missing defaults for both paths, so names, generated YAML, and source annotations agree.
- Authored lines are kept exactly, and repeated calls leave the YAML unchanged. The new test runs the operation twice and compares the result.
- Generated settings stay separate from authored sources, so lock headers credit only what the author declared.

**Negative**

- Name detection still runs a regex over raw YAML text. A key-like line inside a multi-line value can suppress a default, and the helper matches such lines on purpose.
- Defaults are still assembled as YAML text. Escaping of values such as the JSON payloads stays the caller's responsibility through `escapeYAMLSingleQuoted`.
- Generated entries carry no source annotation, so a reader of the lock header cannot tell that a telemetry default was applied.
