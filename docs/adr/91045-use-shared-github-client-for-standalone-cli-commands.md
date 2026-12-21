# Use the shared GitHub client for standalone CLI commands

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-21
- **PR:** [#91045](https://github.com/github/gh-aw/pull/91045)
- **Issue:** [#91039](https://github.com/github/gh-aw/issues/91039)

## Context

[ADR-90538](./90538-move-gh-cli-helpers-to-ghcli-package.md) separated GitHub
command execution from compilation. Standalone commands still imported the
compiler solely to reach the shared client through forwarding functions.

## Decision

Use `pkg/workflow/ghcli` directly in standalone CLI callers. The CLI still
registers its Git origin detector. The client owns host and credential selection,
and each caller keeps its existing command, context and output handling.

## Alternatives Considered

Keeping the forwarding calls or adding another wrapper would retain the
unnecessary compiler dependency. Removing the public helpers would break
compatibility for other callers.

## Consequences

Repository setup still uses the detected host unless explicitly overridden.
A request bound to public GitHub cannot inherit a later enterprise default.
The compiler helpers remain available. This decision does not migrate mixed
callers, workflow content downloads or the run log API reader.

Reviewed by the PR author.
