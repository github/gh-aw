# ADR-89323: Go-Only Work Queue in `pkg/workqueue`

**Date**: 2026-12-15\
**Status**: Accepted\
**Deciders**: elefthei\
**Supersedes**: [ADR-87850](87850-deduplicate-workqueue-engine-into-js-workqueue.md) decisions 1, 2 and 5

## Context

ADR-87850 made JavaScript the only work queue engine (`actions/setup/js/work_queue.cjs` and about 12,000 lines of queue modules) and reduced Go to a client that spawned Node. Its reason for rejecting a Go engine was that Actions steps run JavaScript without shipping the `gh-aw` binary. That no longer holds: queue jobs can install the pinned binary with `setup-cli`, or build it in dev mode, and the agentic-workflows MCP server already runs that binary in a container. With the engine in JavaScript, operator commands needed Node, and protocol logic was spread over 15 step entry points.

## Decision

1. **One protocol engine, in Go.** `pkg/workqueue` holds the engine (canonical JSON, validation, replay, projection, checkpoint, scheduling), the Git store with compare-and-swap publication, the control plane (intents, receipts, dependency observations, worker launch), the worker lifecycle (snapshot, finish, continuation, termination, maintenance), Issue projection and rendering, step summaries, OTLP spans, the claim scope, the effect gate and adapters, and work queue memory. This replaces ADR-87850 decision 1.
2. **Runtime steps and the MCP server are `gh aw work-queue` subcommands.** Every compiled queue step is a `run:` step calling `"${RUNNER_TEMP}/gh-aw/gh-aw" work-queue step <name>`. `gh aw work-queue mcp-server` is the work queue MCP server, and `plan`, `snapshot` and `memory` serve workflow-authored scripts. Operator commands call the engine directly and need no Node. This replaces ADR-87850 decision 2.
3. **One JavaScript client with an rpc seam.** `actions/setup/js/work_queue_client.cjs` is the only queue-named JavaScript file the safe-outputs runtime uses. It keeps the per-Claim async state and the Octokit proxy, and sends every queue decision to `gh aw work-queue rpc <op>` as one JSON request on stdin and one `{"ok":…}` response on stdout. Error codes and messages are those of the Go functions.
4. **One Go→JS hook.** Continuation admission under global safe-output authorization stays in JavaScript (`continuation_admission_authorizer.cjs`) because it belongs to the non-queue `safe_output_authorization.cjs` protocol. `step finish` invokes it only when that authorization is configured.
5. **Binary delivery.** In release, action and script modes, queue jobs install the binary with the pinned `setup-cli` step and copy it to `${RUNNER_TEMP}/gh-aw/gh-aw`. In dev mode they sparse-check out `actions`, `cmd` and `pkg` and run the local `actions/setup-cli/dev` composite action, which sets up Go and runs `go build ./cmd/gh-aw`. The work queue MCP server runs the mounted static binary in `alpine:latest`.
6. **Parity was checked by differential tests; goldens now pin Go behavior.** Go and JavaScript were compared byte for byte while both existed, and the results were committed under `pkg/workqueue/specs/work-queue/fixtures/golden/`. The specification, not the former JavaScript bytes, is the contract: the protocol goldens (`replay/`, `renderPool/`) and the static fixtures in `specs/work-queue/fixtures/`, which no generator rewrites, change only with a specification change; the other goldens are regenerated from Go with `go test ./pkg/workqueue -update` and the diff is reviewed. This replaces ADR-87850 decision 5.

ADR-87850 decisions 3 (wire records declared once in Go) and 4 (deduplicated catalogs) stand. The engine's closed field sets are derived from the struct tags in `pkg/workqueue/types.go` through `wireshape.Infer`, so those tags are the single schema source.

## Accepted differences

- **Sanitizer.** Issue cards and the MCP read view use a strict Go sanitizer (`pkg/workqueue/sanitize.go`). It matches `sanitize_content.cjs` on benign text but not byte for byte on other input. A card whose text changes under it is rewritten once, because its render digest changes.
- **Fallback explanation.** The fallback control-error explanation names `DEBUG=workqueue:*`.
- **No ledger conversion.** The Go engine converts no version 3, 4 or 5 ledger. Such a head fails with `unsupported_protocol` for every role until an operator archives and deletes the queue branch. Ledgers already converted, including their `migrate` commits, still replay.
- **Issue rendering.** Cards, boards and comments are written by a fixed-shape Markdown writer (`pkg/workqueue/report.go`) instead of the general report tree of `report_ast.cjs`. Ledger text is hardened, redacted, escaped and its mentions neutralized; the projector's markers come last. Bodies are unchanged, except that the card render digest now hashes the rendered card, so every card is rewritten once. A body over 65,536 UTF-16 units loses its last ledger-origin section first (attempts, then steering, the handoff and the intent).

## Alternatives Considered

- **Keep the JavaScript engine (ADR-87850).** Every operator command would keep its Node dependency, and the queue would keep 15 JavaScript entry points. Rejected.
- **Move the safe-outputs runtime to Go as well.** That runtime is shared with non-queue safe outputs, so moving it is far larger than the queue. Rejected. The rpc seam keeps the JavaScript side to one client file.

## Consequences

**Positive**

- One protocol implementation. Operator commands, steps and the MCP server share it, and none needs Node except the optional admission hook.
- Queue behavior is covered by Go unit tests, goldens and the shared fixtures.

**Negative**

- Every queue job installs or builds the `gh-aw` binary, which adds setup time. In dev mode this includes a Go build.
- The safe-outputs runtime starts a process for each queue rpc call.
- Issue text sanitization differs from `sanitize_content.cjs` on non-benign input.
