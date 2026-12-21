# ADR-91099: JavaScript Work Queue Runtime, Go Protocol Engine and Operator Commands

**Date**: 2026-12-20\
**Status**: Accepted\
**Deciders**: elefthei\
**Supersedes**: [ADR-89323](89323-go-only-work-queue.md) decisions 2, 3 and 5; narrows decisions 1 and 6

## Context

ADR-89323 moved the work queue runtime into the `gh-aw` binary. As a result, every queue job installed or built `gh-aw`, and the work queue MCP server needed the binary mounted. Go also re-implemented JavaScript helpers that the rest of the Actions runtime already shares: OTLP spans, the aw context, reports, execution provenance, content sanitizing and redaction. A change to one of those helpers had to be made in both languages.

## Decision

1. **The Actions runtime is JavaScript.** Every compiled queue step is an `actions/github-script` step that calls `main("<step>", options)` of `actions/setup/js/work_queue_step.cjs`. The work queue MCP server is `node work_queue_mcp_server.cjs` in the gh-aw node image. `work_queue_client.cjs` calls the runtime modules in process; the `rpc` seam is gone. No queue job installs, builds or mounts the binary. This replaces ADR-89323 decisions 2, 3 and 5.
2. **Go keeps the protocol engine and operator commands.** `pkg/workqueue/protocol`, the Git ledger store, the operator `gh aw work-queue` commands, compile-time validation and the hidden `work-queue oracle` stay in Go. Operator commands still need no Node. This narrows ADR-89323 decision 1.
3. **One declaration of runtime datatypes.** `specs/work-queue/runtime.tsp` declares the runtime records, enums, bounds and patterns. `specs/otel/generate_work_queue.mjs` emits the full tables for JavaScript, and only the declarations Go reads to `pkg/workqueue/runtime_schema_generated.go`.
4. **Behavior is pinned by fixtures.** The goldens captured from the Go runtime and 23 step scenarios under `specs/work-queue/fixtures/` pin the runtime's behavior, and the JavaScript tests check against them. This narrows ADR-89323 decision 6: runtime goldens can no longer be regenerated from Go.
5. **Refinement leg.** Spec triangulation replays every TLA+ action through the JavaScript runtime and validates the resulting artifacts against the declared records.
6. **Workflow scripts** use `work_queue_scripts.cjs` (`stagePlan`, `showSnapshot`, `restoreMemory`, `replayQueue`) in place of the removed `plan`, `snapshot` and `memory` subcommands.

## Accepted differences

- MCP tool-call argument errors and server log lines come from `mcp_server_core.cjs`, not the Go SDK.
- Issue cards, boards and comments are built with `report_ast.cjs`, `execution_provenance.cjs`, `messages_footer.cjs` and `sanitize_content.cjs`. They reproduce every golden. On text the goldens do not cover they may differ from Go; a card whose rendering changes is rewritten once.
- `sanitizeContinuationMessage` sanitizes continuation text in the MCP read view.
- Issue API error text is Octokit's message.
- Effect gate: a `baseUrl` override is compared ignoring host case and a default port, IPv6 brackets are not stripped, and `.` inside a GraphQL string follows ECMAScript.
- SARIF and coverage reports are compressed by Node `gzipSync`.
- An asset swapped while it is being opened fails as `Asset must be an isolated regular file`; there is no separate "changed while opening" message.
- Go debug logging of runtime steps is not ported.

## Alternatives Considered

- **Keep the Go runtime and repair binary delivery** (#90851): every queue job would keep provisioning the binary, and the duplicated helpers would stay.
- **Move the operator commands to JavaScript too** (ADR-87850): operator commands would need Node.
- **Read the ledger through REST in JavaScript** instead of the Git store: every read would spend REST rate limit.

## Consequences

**Positive**
- Queue jobs carry no binary, and the MCP server needs no mount.
- Shared helpers have one implementation.
- The runtime is checked against the TLA+ specification.

**Negative**
- The protocol exists in Go and in JavaScript. The shared fixtures and the differential leg keep them equal.
- Runtime goldens can no longer be regenerated from Go, so new behavior needs hand-written expected values.
- Six `gh aw work-queue` subcommands are removed: `step`, `rpc` and `mcp-server`, which compiled workflows called, and `plan`, `snapshot` and `memory`, which workflow scripts called.

## Recovery readiness

The primary owner for the queue compiler, runtime, and parity checks is
[@elefthei](https://github.com/elefthei); the backup is
[@dsyme](https://github.com/dsyme). The root `CODEOWNERS` file assigns both to
the affected paths. The `Compile queue phases` check in
`Work Queue Compilation Integration` covers JavaScript runtime parity,
ledger recovery and idempotent intent scenarios, and representative generated
dispatcher and worker callers. Repository branch protection must
require this check; workflow source alone cannot enforce that setting.

For rollback, pause queue dispatch and wait for in-flight workers to finish.
Use one immutable compiler/runtime revision for both workflow generation and
the runtime files. The pre-cutover reference is the base of PR #91099,
`5873e07137729b3f6f227e2379acf1852ee9dce5`; verify its release and caller
compatibility before selecting it as the known-good target. Restore source
workflows and generated locks from that same revision, recompile with its
compiler, then run representative dispatcher and worker callers in a
disposable repository before resuming writes.

Reconcile the ledger before resuming: compare its recorded head and Claim
states, confirm all in-flight Claims are either completed or safely released,
and verify effects are not duplicated. Record the test repository, compiler
and runtime revisions, caller workflows, ledger head before and after,
observed effects, and elapsed time from pausing dispatch to restored service.
Any parity or caller mismatch, inconsistent ledger state, duplicate effect,
or failed rollback requires stopping the rollout and escalating to a
maintainer. Unit tests and this procedure are not evidence that a live
disposable-repository rollback has been exercised; record that evidence
separately before declaring recovery readiness.
