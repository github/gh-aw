# ADR-87850: Deduplicate Workqueue Engine into a JS WorkQueue Class and Unify Wire Shapes

**Date**: 2026-12-13\
**Status**: Draft\
**Deciders**: elefthei (PR author, to confirm)\
**Related**: [PR #87850](https://github.com/github/gh-aw/pull/87850)

## Context

The work-queue protocol was implemented twice. A Go engine lived in `pkg/workqueue/` (12 engine files plus parity and engine tests), and a JavaScript implementation lived in `actions/setup/js/work_queue*.cjs`. Keeping the two in agreement required differential parity scaffolding (`work_queue_conformance_checks.cjs` and a `workqueue` benchmark shard). Closed wire records that Go encodes and JavaScript validates were also hand-copied into JavaScript field lists. The safe-output tool catalog and the MCP gateway config were each duplicated.

The PR body does not state the motivation explicitly. The drivers above are inferred from the diff.

## Decision

1. **One protocol engine, in JavaScript.** `actions/setup/js/work_queue.cjs` defines the `WorkQueue` class. `actions/setup/js/work_queue_cli.cjs` is its CLI adapter, embedded for Go through `actions/setup/session_parsers.go`.
2. **Go is a thin client.** `pkg/workqueue/runtime.go` starts Node with the CLI adapter, and `pkg/workqueue/strict_json.go` decodes its output. The Go engine files, parity tests, and differential harnesses are deleted. If Node is not on `PATH`, the client returns `ErrRuntimeUnavailable`.
3. **Closed wire records are declared once in Go.** Structs registered in each package's `WireTypes()` are turned into `actions/setup/js/wire_shapes.schema.json` by `scripts/generate_wire_shapes` (`make sync-wire-shapes`, run as part of `make build`). JavaScript reads field sets through `actions/setup/js/wire_shapes.cjs`. `TestWireShapesSchemaIsCurrent` checks freshness.
4. **Shared catalogs and schemas are deduplicated.** The MCP gateway config schema and the safe-output tool catalog are each deduplicated, and docs and workflow references now point to `actions/setup/js/safe_outputs_tools.json` (per the PR body and diff).
5. **Parity scaffolding is removed.** The conformance checks and the `workqueue` benchmark shard are deleted.

## Alternatives Considered

- **Keep both engines and the parity harness (status quo).** Every protocol change must be made twice and then checked by differential tests. This PR rejects it by deleting the duplicated engine and the parity scaffolding.
- **Port the JavaScript runtime to Go and keep Go as the only engine.** Not discussed in the PR. Inferred as a realistic option because the Go side already owns wire-type generation. Not chosen, since the JavaScript runtime is kept and Go calls it.
- **Keep hand-maintained wire field lists in both languages, guarded by a lint check.** This keeps two copies and only detects drift. The PR instead generates the JavaScript schema from Go struct tags, as recorded in the updated `developer-internals` skill.

## Consequences

**Positive**

- There is a single protocol implementation. The PR reports 126 files changed, +5,036 / −10,447 lines against `origin/main`.
- Closed wire field sets are generated from Go struct tags and freshness-checked, not hand-copied.
- The parity tests and the `workqueue` benchmark shard no longer need to be maintained.

**Negative**

- Node.js becomes a hard runtime requirement for Go work-queue operations. Without it, `ErrRuntimeUnavailable` is returned.
- Each Go call starts a Node subprocess (inferred from `exec.CommandContext(node, ...)`), which adds per-call latency. The PR removes the `workqueue` benchmark shard and reports no replacement measurements.
- Go-native engine tests are removed. Engine correctness now rests on the JavaScript suites listed in the PR body and on Go tests that run through Node.
