# Retire legacy safe-outputs compiler dispatch

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88634](https://github.com/github/gh-aw/pull/88634)
- **Issue:** [#88618](https://github.com/github/gh-aw/issues/88618)

## Context

[ADR 88606](./88606-use-typed-handlers-for-remaining-builtin-safe-outputs.md) moved the remaining built-in safe-output handlers onto the typed table in `pkg/workflow/safe_output_handlers.go`. It explicitly left retiring the legacy scaffolding as a separate decision.

Before this PR, built-in safe outputs were still described in several places:

- a reflection-based field lookup (`safeOutputPointerFieldValue`, `safeOutputHandlerStaged`, `templatableBoolFromReflectValue`) that read config fields by name;
- a duplicate runtime `handlerRegistry` map consulted alongside the table;
- manual per-field helpers (for example `buildSafeOutputFieldMapping` and `mergeSafeOutputFieldIfNil`) for extraction, enablement, and merge.

Issue #88618 asks for this scaffolding to be deleted once every built-in handler runs through the typed table. It also asks for a test that fails when a built-in config field has no table row or a static built-in tool does not match the embedded MCP schemas. Before this change, a new built-in could be added to the config without being registered everywhere.

Custom safe jobs, inline scripts, and per-target dispatch and call tools have dynamic schemas. They stay outside the static table, as the issue's non-goals require.

## Decision

Make `safeOutputHandlers`, built by `builtinSafeOutputHandlers()` in `pkg/workflow/safe_output_handlers.go`, the single authoritative registry for built-in safe outputs.

- Each built-in handler is one row. The row owns config decoding, enablement, merge, runtime config build, constraints, and permissions.
- Ordering that previously lived in per-field cascades is recorded explicitly on each row as two ranks, `maxOrder` (max-validation order) and `promptOrder` (prompt-section order), set with `orderedSafeOutput`.
- Runtime config generation uses `runtimeSafeOutputBuilders` to iterate the typed builders, or invokes a row's `typed.build` directly. The duplicate `handlerRegistry` map is removed.
- Production lookup no longer uses reflection. Field access goes through the typed bindings in `pkg/workflow/safe_output_bindings.go`.
- Custom safe jobs, inline scripts, memory schemas, and per-target dispatch and call tools stay outside static tool matching. Dispatch and call handlers keep their runtime configuration builders in the table. The secondary `create_report_incomplete_issue` builder remains runtime-only.
- Tests check built-in config field coverage and match static built-in tools against the embedded MCP schemas in both directions. Reflection is confined to test coverage, not production field lookup.
- Keep imported authorization decoding separate from config mutation. Threat detection remains a policy, not a tool handler, and is still covered by conformance checks.

## Alternatives considered

- **Keep the reflection descriptors and `handlerRegistry`, and add only a sync test.** The test would catch drift, but production code would keep reflection and two registries. A new built-in would still need edits in several places, which is the ownership problem issue #88618 describes.
- **Put per-target dispatch and call tools in the static table.** Their tools are generated from each target's configuration, so static enablement and schema matching cannot describe them correctly.
- **Move custom safe jobs and inline scripts into the table.** Their schemas are dynamic, and the issue lists them as a non-goal.

## Consequences

**Positive**

- Each built-in handler has one typed row. Adding a built-in config field without a row fails the exhaustiveness test.
- Production code no longer uses reflection to look up handler fields. The `reflect` import is removed from `safe_output_handlers.go`.
- The duplicate runtime registry and its call sites are removed without changing runtime wire shapes or JavaScript behavior.
- All 381 workflows recompiled with no lock-file changes.

**Negative**

- Ordering is now a hand-maintained number on each row (`maxOrder`, `promptOrder`). A wrong rank changes validation or prompt order, and only tests catch the mistake.
- The table is still not the only mechanism. Custom jobs, inline scripts, and per-target dispatch and call tools keep separate paths, so contributors must know which path applies to a given handler.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
