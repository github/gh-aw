# Decode runtime agent logs in a standalone package instead of the workflow compiler

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88344](https://github.com/github/gh-aw/pull/88344)
- **Issue:** [#88328](https://github.com/github/gh-aw/issues/88328)

## Context

`gh aw audit` and `gh aw logs` decode runtime agent logs for Copilot, Claude, Codex, Pi, Gemini, and generic JSONL stats. Before this PR, those decoders lived in `pkg/workflow` and were reached as `ParseLogMetrics` methods on the compiler's engine types, through the `LogParser` interface on the composite coding-agent engine. Decoding a log therefore required the full workflow compiler package and its engine execution interface. Changes to log-parsing heuristics also rebuilt and retested the compiler package.

Issue #88328 asks for runtime log decoding to move into a standalone package with a narrow lookup by engine identifier. The compiler keeps the compile-time script metadata that it uses to emit workflow log-parsing steps.

Constraints:

- Parsed metrics, output schemas, and the engine-inference tie-break order must not change. The PR body reports that the parser fixtures passed.
- Compiled workflow YAML and generated log-parsing step scripts must not change. The PR body reports no workflow lock-file changes. This draft does not re-run those checks.
- Workflow compilation engines stay in `pkg/workflow` (a non-goal in #88328).

## Decision

1. **Standalone decoder package.** Add `pkg/agentlogs` with a `Decoder` type (`func(logContent string, verbose bool) LogMetrics`). `Lookup(engineID)` returns the decoder from a map keyed by `claude`, `codex`, `copilot`, `gemini`, and `pi`. It returns nil for engines without a native decoder.
2. **Move the parsers.** Move the Claude, Codex, Copilot, Gemini, Pi, and JSONL-stats parsers into `pkg/agentlogs` as package-level functions (for example `parseClaude` and `parseCodex`). Their logic is unchanged. Their tests move with them and call `Lookup("<engine>")`.
3. **Keep the tie-break.** `EngineIDs()` returns the sorted decoder keys, so audit's engine inference keeps the alphabetical tie-break.
4. **Shrink the compiler interface.** Remove `ParseLogMetrics` from the `LogParser` interface, from `BaseEngine`, and from the engine types in `pkg/workflow`. `LogParser` keeps `GetLogParserScriptId()` and `GetLogFileForParsing()` for compile-time script metadata.
5. **Repoint callers.** `pkg/cli` (`gh aw audit`, `gh aw logs`, and their tests) uses `agentlogs.Lookup` and `agentlogs.EngineIDs`. The change touches 64 files (+874 / −1012, 24 renames).

## Alternatives Considered

1. **Keep `ParseLogMetrics` on the engine types and construct the compiler engine in audit and logs.** This is the smallest diff, and it was rejected. It keeps audit dependent on compilation types, and every parser change rebuilds and retests the compiler package (#88328).
2. **Keep the decoders in `pkg/workflow` and expose a small decoder interface that audit imports.** This was rejected for this change. It removes the engine dependency, but the parsers and their tests stay in the compiler package, so parser edits still rebuild and retest it.
3. **Move whole compilation engines into a shared package.** This was rejected. It is out of scope under #88328, and it would change every engine's compile path.

## Consequences

**Positive**

- `gh aw audit` and `gh aw logs` decode logs through `agentlogs.Lookup` without compilation types. The moved fixtures and tests run inside `pkg/agentlogs`.
- Parser changes no longer rebuild or retest the compiler package, and the compiler's `LogParser` interface is smaller.

**Negative**

- Engine registration is split across two places. A new engine with a native decoder must be added to the `agentlogs` map, and, if it has workflow log-parsing steps, to its compile-time script metadata.
- `Lookup` returns nil for unknown or decoder-less engines, so every caller must handle nil. Audit's inference also depends on the sorted order of `EngineIDs()`, which is an implicit contract.
- The change is large (64 files, 24 renames) and touches tests in both packages. Expect review load and merge conflicts with other log-parsing work.
