# ADR-87850: Deduplicate Workqueue Engine into a JS WorkQueue Class and Unify Wire Shapes

**Date**: 2026-12-13\
**Status**: Accepted\
**Deciders**: elefthei\
**Related**: [PR #87850](https://github.com/github/gh-aw/pull/87850)

## Context

The work-queue protocol was implemented twice: a Go engine in `pkg/workqueue/` (12 engine files plus parity and engine tests) and a JavaScript implementation in `actions/setup/js/work_queue*.cjs`. Keeping both engines in agreement required differential parity scaffolding (`work_queue_conformance_checks.cjs` and a dedicated `workqueue` benchmark shard) and duplicated every protocol bug fix and feature.

In addition, closed wire records encoded by Go and validated by JavaScript were hand-copied into JavaScript field lists, and shared catalogs/schemas (the safe-output tool catalog, built-in grader catalog, and MCP gateway config schema) were duplicated between Go and JavaScript.

## Decision

1. **One protocol engine, in JavaScript.** `actions/setup/js/work_queue.cjs` defines the `WorkQueue` class. `actions/setup/js/work_queue_cli.cjs` is its CLI adapter, embedded for Go through `actions/setup/session_parsers.go`.
2. **Go is a thin client.** `pkg/workqueue/runtime.go` invokes Node with the embedded CLI adapter (staging `SessionParserSources` into a private per-call scratch directory that is also the process `workDir`/`TMPDIR` and is removed when the call returns, with process-group cancellation on Unix), and `pkg/workqueue/strict_json.go` decodes settings. The Go engine files, parity tests, and differential harnesses are deleted. If `node` is not on `PATH`, the client returns `ErrRuntimeUnavailable`.
3. **Closed wire records are declared once in Go.** Structs registered in each package's `WireTypes()` are generated into `actions/setup/js/wire_shapes.schema.json` by `scripts/generate_wire_shapes` (`make sync-wire-shapes`, wired into `make build`). JavaScript reads field sets through `actions/setup/js/wire_shapes.cjs`, and `TestWireShapesSchemaIsCurrent` checks freshness.
4. **Shared catalogs and schemas are deduplicated.** The MCP gateway config schema, safe-output tool catalog, built-in grader catalog, and OTLP workload-identity exchange scripts each live in one canonical location. `pkg/workflow/js/` is removed: the compiler embeds those files through the `actions/setup` Go package, and docs/workflow references point to `actions/setup/js/safe_outputs_tools.json`.
5. **Parity scaffolding is removed.** The Go/JS differential conformance harness and the `workqueue` benchmark shard are deleted.

## Alternatives Considered

- **Keep both engines and the parity harness (status quo).** Every protocol change must be implemented twice and kept in lockstep through differential tests. Rejected to eliminate maintenance burden and drift.
- **Port the JavaScript runtime to Go and keep Go as the only engine.** GitHub Actions steps execute JavaScript in Node directly without shipping the `gh-aw` Go binary, so the JS engine is required in Actions regardless.
- **Keep hand-maintained wire field lists in both languages, guarded by a lint check.** Retains duplicate declarations and only catches drift after the fact; generating `wire_shapes.schema.json` from Go struct tags gives one source of truth.

## Consequences

**Positive**

- Single protocol implementation in JavaScript, eliminating over 5,000 net lines of duplicated engine and parity code.
- Closed wire field sets are generated from Go struct tags and freshness-checked rather than hand-copied.
- Differential parity scaffolding and the `workqueue` benchmark shard no longer need to be maintained.

**Negative**

- Node.js becomes a hard runtime requirement for Go work-queue operations; without `node` on `PATH`, `ErrRuntimeUnavailable` is returned.
- Each Go work-queue operation spawns a Node subprocess (addressed further by follow-up PR #87928 / ADR-87928, which routes calls through a shared `pkg/nodejs` singleton runtime).
- Go-native engine unit tests are replaced by the JavaScript test suite (`work_queue*.test.cjs`) plus Go runtime integration tests.
