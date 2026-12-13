# ADR-87928: Route All Go Node.js Invocations Through pkg/nodejs

**Date**: 2026-12-13\
**Status**: Draft\
**Deciders**: elefthei (PR author, to confirm)\
**Related**: [PR #87928](https://github.com/github/gh-aw/pull/87928). Stacked on the PR base branch `workqueue-js-dedupe` and builds on [ADR-87850](87850-deduplicate-workqueue-engine-into-js-workqueue.md).

## Context

Go code in gh-aw runs JavaScript through Node.js from several unrelated places. The PR migrates these call sites: the work queue (`pkg/workqueue/runtime.go`), session parsing (`pkg/cli/session_parser.go`), firewall log summaries (`pkg/cli/logs_parsing_firewall.go`), the taint TypeScript bridge (`pkg/workflow/taint/javascript_native.go`), connector conformance (`pkg/cli/connector_development_node.go`), graders (`pkg/cli/graders_run.go`), and the MCP scripts server (`pkg/cli/mcp_inspect_mcp_scripts_server.go`). Many Go test files also invoked Node directly.

The PR body does not state the motivation. The drivers below are inferred from the diff and the PR verification notes:

- Each caller needed its own logic to locate `node`, pass the environment, check permission-model flags, and report errors.
- The JavaScript boundary needed validated request and response shapes, and those shapes were otherwise maintained by hand on each side.
- Test code needed a consistent way to run Node with static fixtures.

## Decision

1. **One package owns Node.js discovery and execution.** `pkg/nodejs` provides `Executable`, `Default`/`New` runtimes, `Bind`, `Call`, `Dispatch`, `Program`/`Command`, and permission-flag probing. No Go code outside this package calls `exec` on `node`. The PR verifies this with a discovery `rg` check that found 0 matches, and 106 Go files import `pkg/nodejs`.
2. **Each task runs in a fresh `worker_threads` isolate** inside the runtime's Node.js host process (`pkg/nodejs/host.cjs` and `pkg/nodejs/worker.cjs`).
3. **Request and response shapes are closed and inferred from Go `json` tags** through `pkg/wireshape`.
4. **Calls run in both directions.** JavaScript calls Go through `host.call`. Go calls JavaScript through `Dispatch` and `Wait`.
5. **Three usage modes:**
   - A shared `nodejs.Default()` singleton for the work queue, session parser, and firewall summary.
   - Dedicated `nodejs.New` runtimes for the taint bridge and connector conformance.
   - `nodejs.Program` and `nodejs.Command` for graders and the MCP scripts server.
6. **`Call` and `Dispatch` are package functions, not generic methods,** because system `gofmt` before Go 1.27 rejects generic methods.
7. **Tests use `pkg/nodejs/nodejstest` with static fixtures** under `pkg/nodejs/testdata/nodejs/`.

## Alternatives Considered

- **Keep per-caller `exec.Command("node", ...)` invocations (status quo).** Each caller would keep its own lookup, environment, and error handling. This PR removes those call sites, so the status quo is rejected.
- **Reuse one long-lived isolate for all tasks.** This would reduce per-task startup cost. It is not chosen, because a fresh isolate per task keeps state from leaking between tasks. The PR does not discuss this trade-off, so this reasoning is inferred.
- **Port the JavaScript logic to Go.** This would remove the Node.js dependency for these paths. It is not discussed in the PR and is inferred as a realistic option. It is not chosen, because the JavaScript implementations, including the work queue CLI adapter from ADR-87850, are kept.

## Consequences

**Positive**

- Node discovery, permission-flag probing, environment handling, and errors (`ErrUnavailable`, `ErrPermissionsUnsupported`, `ErrClosed`) live in one place.
- Fresh isolates per task keep task state from leaking between runs.
- Shapes are derived from Go `json` tags, so the Go and JavaScript sides share one declaration instead of two hand-maintained copies.
- Test suites share one Node fixture mechanism.

**Negative**

- Node.js is a hard requirement for these Go paths. Without it, `nodejs.ErrUnavailable` is returned. Permission-model flags require Node 20 or newer (`ErrPermissionsUnsupported`).
- Fresh per-task isolates add startup latency. The PR reports no benchmark, so this cost is inferred.
- The blast radius is large: 271 changed files, 260 under `pkg/`, and 8,188 added lines in business-logic directories. Most of the additions are the new `pkg/nodejs` package and its tests.
- The change depends on the stacked base branch `workqueue-js-dedupe`. It should be reviewed after or together with that base.
