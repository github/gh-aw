# ADR-88268: Decode `engine` Once from Main and Ordered Imported Frontmatter

**Date**: 2026-12-14\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #88250](https://github.com/github/gh-aw/issues/88250), [PR #88268](https://github.com/github/gh-aw/pull/88268)

## Context

The `engine` frontmatter key was read from the raw frontmatter map in several places. Compiler strict-mode env validation (`strict_mode_env_validation.go`), connector inference (`connector_inference.go`), model routing (`model_routing_*.go`), and CLI compile-time model validation (`pkg/cli/compile_model_validation.go`) each re-read `engine` maps directly. Each reader applied its own rules for string-versus-object forms and preference-only engine objects.

The import resolver (`pkg/parser`) also held five engine-specific merge fields: `MergedEngines` (JSON-encoded engine specs), `MergedEngineMCPToolTimeout`, `MergedEngineMCPSessionTimeout`, `MergedEngineModel`, and `EngineModelChoiceDeclared`. `extractEngineConfig` in `import_extract_engine.go` filled them during import traversal. That placed engine policy in code whose job is import traversal. `ImportsResult` and `importAccumulator` were also held to struct-size ratchets (`hub_field_ratchet_test.go`).

`gh aw doctor` secret scanning read the merged engine strings. Any change to their shape had to keep the reported secrets identical.

Forces:

- Breadth-first (BFS) import order sets first-wins precedence for imported engine specs, MCP timeouts, and model preferences. Opt-out-only imports (`model-routing: false`) count as explicit model choices.
- Single-engine conflict rules and declarative engine prerequisites must not change.
- Compiled lock files must not change.

## Decision

1. **One typed engine decoder.** The engine subsystem decodes the main workflow once (`decodeMainEngine` returns `decodedMainEngine`) and reads imported engine specs from the ordered `ImportedFrontmatter` list (`extractImportedEngineSummary`). It no longer reads merged strings from the resolver.
2. **Combined BFS fold for model choice.** `foldImportedEngineModelPreferences` combines each import's top-level `model` and `model-routing: false` facts, taken from the resolved model policy slice, with preference-only `engine` facts (`model`, `model-routing`, `fallback-models`). It folds them in original import order, so the first-wins model preference and the explicit model-choice flag come from one pass.
3. **Imported MCP timeouts** are read from ordered frontmatters by `extractImportedEngineMCPTimeouts`, replacing the resolver's first-wins fields.
4. **Typed readers only.** Strict-mode env validation (`validateEngineEnvSecrets(mainEngine decodedMainEngine, ...)`), connector inference (`applyConnectorInferenceToEngine`), and model routing consume typed engine state instead of the raw frontmatter map. CLI forecast metadata uses the exported `workflow.ExtractEngineNames`.
5. **Retire resolver fields.** `ImportsResult` and `importAccumulator` drop the five engine fields, and `import_extract_engine.go` is deleted. The ratchet constants fall from 29 to 24 (`ImportsResult`) and from 26 to 21 (`importAccumulator`).
6. **`gh aw doctor`** scans `engine` directly from each ordered imported frontmatter (`scanDoctorImportedTokens`), not from merged engine strings.

## Alternatives Considered

1. **Keep the resolver merge fields (status quo).** This keeps engine policy inside import traversal and keeps the struct ratchets tight. Rejected because the issue asks for the extraction to move out of the import resolver.
2. **Keep per-consumer raw `engine` re-reads.** Each consumer keeps decoding raw maps. Rejected because the readers can disagree on string-versus-object handling and preference-only objects. One typed decoder keeps those rules in one place.

## Consequences

### Positive

- `engine` is decoded in one subsystem. Compiler and CLI readers share one typed path.
- The import resolver loses five engine fields and one 92-line file, and its struct ratchets tighten.
- The PR body reports that all 379 repository workflows compile to byte-identical lock files. This is author-reported and was not re-verified by this gate.

### Negative

- `gh aw doctor` scans imported engine config through a different path than the compiler's typed state. The two can drift if either changes. `TestDoctorTokensDiscoverImportedEngine` covers the doctor path.
- The change is large (`engine.go` +393/−15, `compiler_orchestrator_engine.go` +76/−99) and touches first-wins precedence. Correctness depends on new tests such as `TestSetupEngineAndImports_CombinedBFSImportFoldAndMCPTimeouts`.
- `pkg/cli` now depends on the exported `workflow.ExtractEngineNames` for the `engine` key shape.
