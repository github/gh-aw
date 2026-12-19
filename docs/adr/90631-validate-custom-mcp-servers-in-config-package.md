# Validate custom MCP servers in the configuration package

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90631](https://github.com/github/gh-aw/pull/90631)
- **Issue:** [#90628](https://github.com/github/gh-aw/issues/90628)

## Context

Custom MCP server declarations under `tools:` were checked inside the workflow compiler (`pkg/workflow`). The checks covered reserved server names, unknown properties, connection requirements (`url`, `command`, `container`), mount syntax, and JSON schema validation. Testing these rules required importing the compiler, even when a test examined a single server declaration.

Forces:

- An HTTP server with a misplaced `mounts` field must report the mount error before a general schema error.
- An invalid second container mount must still point to `mounts[1]`.
- Issue #90628 asks for package-level tests of valid and invalid declarations, unchanged check order, unchanged error types and field names, and unchanged counted warnings and compiled output.
- Built-in tools (such as `github` and `playwright`) and workflow-wide policy (network, engine, and gateway compatibility) depend on the whole workflow and stay in the compiler.
- The earlier ADR for [#90618](./90618-share-mcp-expression-rules.md) already moved MCP expression interpretation into `pkg/workflow/mcpconfig`.

## Decision

Move validation of custom MCP servers into `pkg/workflow/mcpconfig`:

- `ValidateServerNames` checks merged server keys for reserved JavaScript property names. The compiler calls it before extracting tool timeouts.
- `ValidateServer(toolName, config)` checks the authored settings of each custom server in this order: unknown properties, connection requirements, mounts, JSON schema, then expression warnings. It runs on the authored settings, not on the normalized connection.
- The compiler converts `mcpconfig.ValidationError` into its existing validation error type, so error types and field names stay the same.

The compiler keeps the checks that need the whole workflow: built-in tool checks, counted warnings, network policy, engine and gateway compatibility, grants, image pinning, and rendering.

## Alternatives Considered

1. **Keep custom server checks in `pkg/workflow`.** Rejected. Tests remain coupled to the compiler, and check order can only be exercised through the full compile path.
2. **Copy the checks into `mcpconfig` and keep the compiler copies.** Rejected. Two copies of the rules drift, and error order or text can change without notice.
3. **Move built-in tool and workflow-wide checks into `mcpconfig` as well.** Rejected. Those checks need workflow, engine, or gateway context, and the issue's non-goals exclude changing them.

## Consequences

Positive:

- Valid and invalid custom server declarations, and their check order, can be tested without importing the compiler.
- Custom server rules have one owner. The compiler no longer maintains a separate copy.

Negative:

- The compiler needs an adapter (`wrapMCPValidationError`) to translate `mcpconfig` errors, and `mcpconfig` gains a public API that must stay stable.
- Compiler-level tests for these checks were moved. Wiring regressions in the compile path now depend on the remaining integration tests (not verified in this draft).
