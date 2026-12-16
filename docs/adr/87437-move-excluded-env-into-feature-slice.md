# ADR-87437: Move `excluded-env` into a Feature Slice

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87433](https://github.com/github/gh-aw/issues/87433), [PR #87437](https://github.com/github/gh-aw/pull/87437), [ADR-87097](./87097-introduce-feature-slices-with-pre-activation-skip-conditions.md), [ADR-87346](./87346-resolve-observability-settings-in-observability-slice.md)

## Context

The `excluded-env` frontmatter list names environment variables that must be excluded from the agent container through AWF's `--exclude-env` flag. Before this change it was decoded by the central typed frontmatter (`FrontmatterConfig.ExcludedEnv`), unioned with imported workflows by the import resolver (`ImportsResult.MergedExcludedEnv`) and the workflow builder (`mergeExcludedEnvVarNames`), and stored in the flattened `WorkflowData.ExcludedEnv` field.

Three consumers read the result: AWF agent exclusions (`ComputeAWFExcludeEnvVarNames`), Codex shell environment filtering (`codexShellEnvironmentVars`), and bundled threat detection, which also adds its own OTLP telemetry exclusions. Legacy detection adds only the telemetry exclusions. Issue #87433 asks for this setting to move into its own feature slice as the first agent-side migration, so later migrations have a small example to copy. The earlier slices (ADR-87097, ADR-87346) follow the same pattern.

## Decision

- The `pkg/workflow/feature/excludedenv` package owns the setting.
  - `Decode` parses one document's section. A nil or empty section returns the zero `Config`. Non-string items and empty strings are rejected.
  - `Resolve(main, imports)` unions the import and main names, deduplicates them, and sorts the result.
- `resolveExcludedEnv` (in `pkg/workflow/feature_excluded_env.go`, called from `resolveSettingsFeatures`) decodes the main workflow and each ordered import, then stores the result in `WorkflowData.Slices.ExcludedEnv`.
- Consumers access the resolved list through the compiler adapter. Threat detection adds its OTLP exclusions with `appendExcludedEnvNames`, and only the bundled detector inherits the source policy with `inheritExcludedEnvNames`. Neither operation shares a backing array with the source workflow.
- Removed: `FrontmatterConfig.ExcludedEnv`, `WorkflowData.ExcludedEnv`, `ImportsResult.MergedExcludedEnv`, the import accumulator's excluded-env merge, and `mergeExcludedEnvVarNames`.

## Alternatives Considered

- **Keep the central typed field and the builder merge (status quo).** Rejected: decoding and merging stay split across the frontmatter types, the import resolver, and the workflow builder, so the slice pattern has no concrete example to copy.
- **Let each consumer decode `excluded-env` from frontmatter and imports.** Rejected: the three consumers would repeat the decode and union rules, and any drift would change which variables are excluded for the agent, Codex, or threat detection.
- **Keep the flattened `WorkflowData.ExcludedEnv` field and move only the merge.** Rejected: two sources of truth would remain, and consumers would still read the field directly instead of the slice adapter.

## Consequences

**Positive**
- One decoder and one resolver own `excluded-env`, with unit tests for decoding, union, deduplication, sorting, and non-aliasing.
- All three consumers read through one adapter.
- Malformed imported values fail compilation with the import path, even in plain Markdown includes. Previously, a scalar exclusion in such an include could be silently dropped.
- The change gives later agent-side migrations a small, concrete template.

**Negative**
- Tests and code that built `WorkflowData{ExcludedEnv: ...}` move to `Slices: FeatureSlices{ExcludedEnv: ...}`. Any remaining use of the removed field fails to compile, which is intended.
- Threat detection must keep its exclusion slice separate from the source workflow's. This depends on the explicit copy helpers (`appendExcludedEnvNames`, `inheritExcludedEnvNames`), not on the type system.
- Compiled `--exclude-env` behavior remains unchanged. Focused compiled-output tests cover authored and telemetry exclusions for bundled and legacy detection, with telemetry enabled and disabled.

---

*Drafted by the Design Decision Gate for PR #87437 and reviewed by the PR author.*
