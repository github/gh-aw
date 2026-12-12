# ADR-87737: Resolve `lsp` Settings Only in the LSP Feature Slice

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87725](https://github.com/github/gh-aw/issues/87725), [PR #87737](https://github.com/github/gh-aw/pull/87737), [ADR-87583](docs/adr/87583-move-workflow-policy-into-feature-slice.md)

## Context

Language-server settings for the workflow are declared under either the legacy top-level `lsp` key or `tools.lsp`. Before this change, the compiler decoded those raw maps directly inside the `workflow` package. The same settings were spread across nine `WorkflowData` LSP fields and nearly thirty compiler files, per Issue #87725. The pre-change code had three problems:

- Built-in server capabilities were duplicated alongside install metadata.
- Structural-diff analysis commands and arguments, such as the isolated C# Roslyn launch arguments, were defined in more than one place.
- `tools.lsp.agent` was checked against raw map values in the tools orchestrator, outside any owning code.

Forces on the design:

- Precedence and validation rules for `lsp` and `tools.lsp` (single declaration only, server-command and file-extension requirements, MCP runner constraints, structural-diff glob syntax) must stay byte-for-byte compatible. Existing error messages are asserted in tests.
- Install-step generation, action pinning, and compiler-service checks need file and network-adjacent services. The issue requires these to stay in the compiler adapter.
- Downstream builders still read the nine existing compatibility fields. The follow-up reader cutover is out of scope for this PR.
- The repository's 379 workflows must recompile with no lock-file drift.

## Decision

Create `pkg/workflow/feature/lsp` as a standalone feature slice that owns LSP configuration decoding and resolution:

- `Decode(Section) (Config, error)` decodes either legacy top-level `lsp` or `tools.lsp`, rejects both being declared together, and rejects null values.
- `Resolve(Config) (Resolved, error)` and `ResolveToolConfig(ToolConfig) (Resolved, error)` validate the configuration and produce the resolved agent servers, analysis servers, MCP extensions and backends, structural-diff settings, and the agent config path.
- The slice holds the built-in server table (`builtInSpecs`) and exposes `BuiltIn`, `BuiltInKeys`, and `SupportedLanguages`. It has no file or network I/O. Its imports are limited to `encoding/json`, `errors`, `fmt`, `maps`, `regexp`, `slices`, `strings`, the project logger, `sliceutil`, and `validationerror`.
- `InstallPins.Validate` checks pin syntax and that each pin targets an active consumer. It does not resolve pins to install steps.
- The compiler adapter (`resolveWorkflowLSP` and the `lsp_*.go` files) calls `lsp.Decode` and `lsp.Resolve` once, stores the result in `toolsProcessingResult.lsp` and `mergedToolsData.lsp`, and populates the existing `WorkflowData` compatibility fields (`LSP`, `lspAgentConfigPath`, and the rest) from it. The adapter keeps install-step generation, action pinning, and compiler-service checks. Legacy raw `lsp` decoding outside the slice is removed.

## Alternatives Considered

1. **Keep decoding in the `workflow` package and add accessor helpers.** This is the smallest diff. It leaves decoding, validation, and built-in capabilities split across the compiler, which is the problem Issue #87725 describes.
2. **Migrate all nine fields and every reader in one PR.** This reaches the end state in one step, but it touches nearly thirty files and widens the risk to compiled output. The issue splits the work so each PR stays reviewable. This PR is the first step of that split.
3. **Have each consumer decode raw `lsp` frontmatter.** This removes the shared state, but it repeats the single-declaration, validation, and MCP runner rules at each call site and risks drift in error messages.

## Consequences

**Positive**

- One decoder and one resolver now own `lsp` and `tools.lsp`. The slice has unit tests (`lsp_test.go`, 515 lines) for server configs, analysis servers, structural diffs, MCP backend selection, and validation errors.
- The built-in server table lives in one place. Structural-diff analysis commands and the isolated C# arguments are defined once and reused by the slice and its tests.
- The slice performs no I/O, so its behavior can be tested without a compiler or network.
- Existing workflow data stays populated identically, so downstream builders need no changes in this PR.

**Negative**

- During the transition, the nine `WorkflowData` LSP compatibility fields duplicate `resolved` slice state. Readers must stay in sync until the follow-up PR removes them.
- Install pins and action-pinning checks remain in the compiler adapter. Pin syntax is validated in the slice, but pin resolution is not, so the logic is still split in two places.
- Error messages are asserted by tests. Any future wording change in the slice requires updating those tests and any user-facing docs that quote them.
- Until the reader cutover lands, the slice and the compatibility fields can drift if a future change updates one but not the other.

---

*ADR drafted by the Design Decision Gate and pending review by the PR author.*
