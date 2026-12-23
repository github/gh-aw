# ADR-92319: Return source, engine and basic settings as results

**Date**: 2026-12-23
**Status**: Draft
**PR**: #92319

## Context

Workflow compilation reads frontmatter, imports, connectors, the engine, and independent settings (budgets, plugins, skills, experiments, observability, secret masking, ambient folders, and similar) into one shared, half-built `WorkflowData`. Several resolvers wrote their results straight onto that object. Later code could then read a setting before it was ready. Issue #92317 describes this: for example, plugin resolution wrote plugins onto the unfinished workflow.

Some checks also read engine, model, network, or sandbox values from the unfinished workflow. Those values could be guessed before they were final. Examples in the diff are `validateCopilotWebToolsSupport`, `validateProtectedSessionCaptureSandbox`, and `validateResolvedConnectorInference`.

Forces:
- Imports, precedence, and defaults must behave as they do now.
- All compiled lock files must stay byte-for-byte unchanged. The PR reports that all 384 workflows recompile without lock file changes.
- Issue #92317 excludes triggers, jobs, steps, safe outputs, and defaults that combine several sections. Those stay in the current flow.
- The linter allowlists (`pkg/linters/broadparam/exceptions.txt`, `pkg/linters/workflowwrite/writes.txt`) list functions that take broad inputs or write to `WorkflowData`. Those entries exist because of the old shape.

Not inferable from PR evidence: whether any out-of-tree caller depends on the removed `resolve*` methods on `compiler` or `resolver`.

## Decision

Resolve the source-only and independent settings in code that returns values and does not change the workflow.

- `resolveSourceSettings` runs the source, engine, connector, policy, prompt, metadata, pull policy, GitHub App, and tools steps. It returns a `*resolutionResults` value.
- `resolveSettingsFeatures` returns a `*settingsFeatures` value. Its fields include `Observability`, `Plugins`, `Experiments`, and `DailyAICredits`. `resolveObservability` and similar functions now return values instead of writing to a workflow.
- `resolveConnectorInferenceAuth` returns the inference auth provenance (or `nil`) instead of changing `data.Connectors`.
- `applyResolutionResults` is the single place where these results are copied into `WorkflowData`.
- Checks that run before the workflow is built take the values they need as explicit parameters. Examples are `validateCopilotWebToolsSupport(engine, cfg, model, tools)` and `validateProtectedSessionCaptureSandbox(engine, sandbox, network)`.
- Later stages receive results as inputs, so a stage that uses a result too early does not compile.

## Alternatives Considered

1. **Keep writing onto `WorkflowData` and only reorder the calls.** Rejected. Reordering does not stop a later function from reading a field early. The issue's problem is that the shared object is available before it is ready.
2. **Convert every stage in one pass, including triggers, jobs, steps, and safe outputs.** Rejected for this PR. Issue #92317 excludes those sections because they combine several inputs. Doing them together would make the diff and the review much larger.

## Consequences

Positive:
- A setting exists only after the code that resolves it returns it. A later stage that needs it must take it as an input.
- Validation takes explicit engine, model, network, and sandbox values. It no longer reads engine settings from a half-built workflow.
- Lock files do not change. The PR reports that all 384 workflows recompile unchanged.
- The linter allowlists lose entries for the old `resolve*` shapes, so the list of exceptions gets smaller.

Negative:
- `applyResolutionResults` copies each result field into `WorkflowData` by hand. A new setting that is added to `resolutionResults` but not to that function will be silently missing from the workflow.
- When several settings are invalid, the first diagnostic can change. The PR accepts this.
- During the migration, the pipeline mixes the new value-returning stages with the older stages that still mutate `WorkflowData`.
- Contributors must learn a new pattern for source-only settings. The PR adds a short guide to `DEVGUIDE.md` for this.
