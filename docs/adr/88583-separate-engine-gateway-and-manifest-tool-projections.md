# ADR-88583: Separate Engine, Gateway-Setup, and Manifest Tool Projections

- **Date**: 2026-12-14
- **Status**: Accepted
- **Deciders**: rabeckett (PR author)
- **Related**: [PR #88583](https://github.com/github/gh-aw/pull/88583), [Issue #88574](https://github.com/github/gh-aw/issues/88574)

## Context

Engine permission builders, MCP gateway setup, and manifest generation need different views of the same tools. Filtering the raw tools map separately makes it easy to advertise a setup helper as a server or remove a server before its CLI wrapper exists.

## Decision

- Derive three named, read-only views from the resolved tool configuration. The engine view preserves grants and explicit refusals, including dry-run work-queue suppression.
- Keep CLI-mounted MCP backends in the gateway configuration until the runtime converters create their wrappers and remove their native entries from the agent configuration. Keep cache-memory bootstrap separate from the gateway server list. Neither the `gh` proxy nor the agent-side web-fetch fallback is a gateway backend.
- Keep normalized manifest inventory distinct from the connection settings used by MCP inspection. Preserve opaque custom server settings, including custom servers that use built-in names.

## Alternatives Considered

- Continue filtering the raw map at each call site. This keeps individual changes small but leaves consumers to maintain separate rules for the same distinctions.
- Share one filtered server list across engines, setup, and inspection. This cannot express the different lifetimes of CLI-mounted backends or the distinction between inventory and connection settings.

## Consequences

Consumers can request only the information they need, and tests can verify where the views differ. The change preserves engine CLI flags, gateway payloads, and manifest schema. Gateway JSON serialization and removal of the raw tools map remain separate changes.

*ADR reviewed on behalf of the PR author.*
