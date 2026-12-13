# ADR-87928: Route All Go Node.js Invocations Through pkg/nodejs

**Date**: 2026-12-13\
**Status**: Accepted\
**Deciders**: elefthei\
**Related**: [PR #87928](https://github.com/github/gh-aw/pull/87928). Stacked on `workqueue-js-dedupe` and builds on [ADR-87850](87850-deduplicate-workqueue-engine-into-js-workqueue.md).

## Context

Go code in `gh-aw` previously executed `node` directly from 129 files (7 production files and 122 test files), with 89 files passing inline JavaScript via `-e`/`--eval`. Each caller duplicated binary lookup, environment sanitization, Node permission-model flag probing, temp-directory staging, and error handling, while request/response schemas were either hand-duplicated or unchecked.

We needed a single reusable Go SDK for Node.js that:
- loads JavaScript only from files (embedded or on-disk),
- enforces closed request/response schemas derived from Go struct `json` tags,
- runs one singleton Node.js process per Go process for trusted modules,
- supports bidirectional asynchronous calls (Go awaits async JS; JS awaits async Go handlers), and
- provides a single helper layer for standalone Node.js programs and Go tests.

## Decision

1. **One package owns Node.js discovery and execution.** `pkg/nodejs` provides `Executable`, `Default`/`New` runtimes, `Bind`, `Call`, `Dispatch`, `Library`/`Module`, `Program`/`Command`, and permission-flag probing. No Go code outside `pkg/nodejs` executes or looks up `node`.
2. **Each task runs in a fresh `worker_threads` isolate** inside the runtime's Node.js host process (`pkg/nodejs/host.cjs` and `pkg/nodejs/worker.cjs`). Each isolate gets its own module cache, globals, and `process.env`, runs in parallel, and can be terminated on context cancellation without affecting sibling tasks.
3. **Request and response shapes are closed and inferred from Go `json` tags** via `pkg/wireshape.Infer` at `Bind` time and enforced by `worker.cjs` in both directions.
4. **Bidirectional async execution.** Go starts non-blocking tasks via `nodejs.Dispatch` (`*Task[Res]` with `Done()`/`Wait()`) or awaits via `nodejs.Call`; exported JS functions may be `async`; JS awaits Go callbacks via `await host.call(name, args)`.
5. **Three usage modes:**
   - `nodejs.Default()` singleton for trusted embedded modules (work queue, session parser, firewall summary).
   - Dedicated `nodejs.New(Options{...})` runtimes for function-shaped code needing a private environment or executable (taint TypeScript bridge, connector conformance).
   - `nodejs.Program` / `nodejs.Command` for standalone program files, long-lived servers, and code relying on the Node.js permission model (graders, MCP scripts server, Go tests), because `worker_threads` are outside `--permission` enforcement.
6. **`Call` and `Dispatch` are package functions, not generic methods,** because system `gofmt` (< Go 1.27) rejects generic methods.
7. **Tests use `pkg/nodejs/nodejstest`** (`Command`, `Program`, `Fixture`, `Script`, `Inline`) with static fixtures under `<pkg>/testdata/nodejs/`.

## Alternatives Considered

- **Keep per-caller `exec.Command("node", ...)` invocations (status quo).** Rejected: duplicates lookup, environment stripping, permission probing, and error mapping across 129 files and leaves inline `-e` scripts scattered across Go sources.
- **Reuse one long-lived isolate for all tasks.** Rejected: shared module caches, globals, and `process.env` would leak state across concurrent calls and break per-call temp-dir/env isolation.
- **Run graders inside `worker_threads` under `--permission`.** Rejected: verified on Node v24.21.0 that worker threads bypass main-thread `--allow-fs-read` restrictions, and `graders_run.cjs` bytes are part of the replay implementation digest.
- **Port all JavaScript runtimes to Go.** Rejected: the JavaScript implementations are shared with GitHub Actions runtime steps (including the work queue engine from ADR-87850 and session/firewall parsers).

## Consequences

**Positive**

- Node discovery, permission-flag probing, environment sanitization (`NODE_OPTIONS`/`NODE_PATH`), process-group cleanup, and errors (`ErrUnavailable`, `ErrPermissionsUnsupported`, `ErrClosed`) live in one package.
- Trusted callers share one singleton Node.js process while preserving per-task isolation.
- Closed wire shapes are derived from Go `json` tags without maintaining duplicate schemas per bridge call.
- Every Go test uses `nodejstest` and static `.cjs` fixtures instead of ad hoc `exec.Command("node", "-e", ...)`.

**Negative**

- Node.js remains a runtime requirement for these Go paths (`ErrUnavailable` when missing; Node 20+ for `Program` permissions).
- `worker.terminate()` cannot interrupt a synchronous child process (`execFileSync`); the Go call returns `ctx.Err()` immediately while the child finishes on its own timeout or on `Close()`.
- Stacked on `workqueue-js-dedupe` (PR #87850) because `pkg/workqueue/runtime.go` exists only there.
