# ADR-88722: Give Resolved Language-Server Settings One Owner Under Tools

**Date**: 2026-12-14\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #88718](https://github.com/github/gh-aw/issues/88718), [PR #88722](https://github.com/github/gh-aw/pull/88722), [ADR-87737](./87737-resolve-lsp-settings-in-feature-slice.md)

## Context

ADR-87737 moved `lsp` and `tools.lsp` decoding and resolution into `pkg/workflow/feature/lsp` and deferred the reader cutover. The resolved settings were still held in `FeatureSlices.LSP`.

The typed tools migration (PR #88668) removed the writable tools map. The authored language-server declaration still belongs to the tools model, but the resolved settings lived in a separate feature slice. Issue #88718 warns that moving the slice without reconciling these two meanings could change which tools an engine sees. The concrete case is a custom MCP server named `lsp`: it must keep working alongside native language-server setup, and enabling built-in LSP over MCP alongside it must still report the existing name conflict.

Forces:

- Declaration decoding and validation stay in the existing LSP feature (ADR-87737).
- Native agent setup, structural diffs, MCP setup and inventory, and execution-role isolation must not change behavior. Detection must not inherit agent-only servers (issue #88718).
- Workflow syntax, defaults, diagnostics, and compiled output must not change. Recompiling the repository's workflows must produce no lock-file changes (issue #88718).

## Decision

Give resolved LSP settings a single owner on `ToolsConfig` and retire the `FeatureSlices.LSP` slice:

- Rename the authored declaration field to `ToolsConfig.LSPDeclaration`. It keeps the `lsp` YAML and JSON key and still appears in `ToMap()`.
- Add `ToolsConfig.LSP lsp.Resolved`, tagged `yaml:"-" json:"-"`. Resolved settings are never treated as a tool declaration and are never serialized.
- Remove `FeatureSlices.LSP` and the matching `engineRunSlices.LSP`. Readers obtain resolved settings through `effectiveTools().LSP`.
- Keep decoding and resolution in the LSP feature package. Keep install-step generation and pinning in the compiler adapter (`lsp_*.go`).
- Record `Tools` as the owner of `tools.lsp` and `lsp` in the ownership manifest (`hub_field_ratchet_test.go`), and drop the `Slices.LSP` entry.

This keeps the decoding boundary from ADR-87737. The compiler builds workflow data through `buildInitialWorkflowData`, which calls `buildEffectiveTools` to populate `ToolsConfig.LSP` from the resolved settings. Main execution reads those typed tools; the detection projection does not inherit agent-only servers.

## Alternatives Considered

1. **Keep resolved settings in `FeatureSlices.LSP`.** This is the smallest change and matches ADR-87737 as written. It was rejected because issue #88718 asks for one owner under typed tools, and the split between the slice and tools is the risk the issue describes.
2. **Use the authored `tools.lsp` declaration as the resolved carrier.** This avoids a second field. It was rejected because the declaration is raw authored input. The issue requires resolved settings to stay separate from compatibility views, and detection must not inherit agent-only servers.
3. **Also move memory, work queue, or the whole slice wrapper into tools.** This would widen the change. It was rejected because the issue's non-goals exclude moving memory or work queue and removing the slice wrapper.

## Consequences

**Positive**

- There is one resolved owner for LSP state, `ToolsConfig.LSP`. A custom MCP server named `lsp` is no longer confused with resolved settings. New tests assert that the resolved settings are not serialized and that the `lsp` declaration does not enter MCP configuration.
- `FeatureSlices` loses its `LSP` field, and the ownership manifest records a single owner.

**Negative**

- Consumers that construct tools outside compiler assembly must supply resolved LSP settings explicitly if they need them. Unset or nil tools enable no language servers.

---

*Drafted by the Design Decision Gate from PR #88722 and issue #88718; reviewed by the PR author.*
