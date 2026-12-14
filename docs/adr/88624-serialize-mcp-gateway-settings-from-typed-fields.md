# ADR-88624: Serialize MCP Gateway Settings from Typed Fields

**Date**: 2026-12-14
**Status**: Draft
**PR**: [#88624](https://github.com/github/gh-aw/pull/88624)
**Related issue**: #88609

## Context

Custom MCP servers and gateway settings were rendered into the lock-file shell template by hand-concatenating JSON fragments. Property order and trailing commas were tracked manually through `determineMCPPropertyOrder`, `shouldRenderMCPProperty`, and per-property render functions in `pkg/workflow/mcp_config_custom.go`. Gateway fields were appended separately in `RenderJSONMCPConfig` in `pkg/workflow/mcp_renderer.go`.

Issue #88609 identifies two costs: adding a server or gateway field requires manual comma tracking across nested string builders, and no test checks that the shell-expanded JSON matches the gateway consumer contract.

Forces in play:

- The gateway config is emitted inside an unquoted bash heredoc. The port is a shell variable (`$MCP_GATEWAY_PORT`) that only becomes a valid JSON integer after expansion, so it cannot be a typed value at render time.
- CLI-mounted servers must remain in the gateway payload.
- Lock-file output must stay byte-identical. The PR description reports that all 381 workflows recompile with no lock-file changes.

## Decision

Build JSON-ready MCP gateway fragments from typed Go structs and serialize them with `encoding/json`.

- `mcpGatewayServer` and `mcpGatewayAuth` in `pkg/workflow/mcp_config_custom.go` define gateway field names and their order in one place. `customGatewayServer` maps the frontmatter config onto them. Each string value goes through `mcpGatewayValue`, which applies the existing expression and heredoc normalization.
- `marshalMCPFields` in `pkg/workflow/mcp_renderer_section_helpers.go` serializes these structs. `escapeMCPHeredocJSON` then escapes the result for the expanding heredoc.
- `renderGatewayTemplate` in `pkg/workflow/mcp_renderer.go` serializes optional gateway settings (timeouts, `forcePublicRepos`, OpenTelemetry) from a typed struct. It keeps explicit template text for the unquoted `"port": $MCP_GATEWAY_PORT` line and for the compact `agentIds`, `trustedBots`, and `sinkVisibilityExemptServers` lists, because those bytes are hashed into the lock-file delimiter.
- Guard policies are still rendered as separate JSON.
- `TestMCPGatewayExpandedPayload` in `pkg/workflow/mcp_gateway_config_schema_test.go` expands the generated shell step and validates the payload against the gateway JSON schema. It covers literal values, GitHub Actions expressions, a CLI-mounted server, and a custom HTTP server.

## Alternatives Considered

1. **Keep the hand-written builder and add only the contract test.** This keeps the property-order tables and manual comma handling that the PR removes. The test would catch regressions, but each new field would still need manual ordering and comma changes. Rejected because it leaves the root cause in place.
2. **Serialize the entire gateway block, including the port, as typed JSON.** The port is chosen at runtime by the shell, so a typed struct cannot hold it as a value. It would have to be a placeholder string, which is the custom-serializer-for-shell-placeholders approach that issue #88609 rules out. Rejected.

## Consequences

### Positive

- Field order and comma placement come from struct definitions, not manual tracking. In `mcp_config_custom.go`, the PR has 107 additions and 253 deletions.
- The contract test validates the expanded payload end to end, including CLI-mounted servers. Payload regressions fail in the unit test suite rather than at gateway runtime.

### Negative

- The gateway block is now a hybrid. Some fields come from typed structs, while the port, identity lists, and guard policies are still explicit template text. Contributors must know which path a field takes.
- Output bytes depend on `encoding/json` indentation, which `marshalMCPFields` reformats. Lock-file byte parity constrains future changes to the encoder output and to the inline list formatting.
- Escaping now runs after serialization. A new string field that bypasses `mcpGatewayValue` would skip expression and heredoc normalization.
