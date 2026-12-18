# Snapshot compiler inputs for source resolution

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89911](https://github.com/github/gh-aw/pull/89911)
- **Issue:** [#89907](https://github.com/github/gh-aw/issues/89907)

## Context

Compilation snapshots the host's settings, but parsing and inspection copied them from two manual lists. A new option could disappear from source resolution without a failing test. Copying the entire host instead would carry over the previous file's reads and could count warnings twice when a parse returns.

## Decision

Copy `compilerInputs` by value and replace file identity and direct reads. Leave prior manifests, permission-warning history and allowed-domain caches on the host. Reuse the configured import handle: replacing it would lose worker include observations and protected verification's local root and dependencies.

- File and string parsing bind the file request and restore the host context on exit. They keep deferred worker output and share tip suppression, but merge their own counts and diagnostics exactly once, even on failure.
- Both inspections follow the request already bound to the cache. They keep the diagnostic destination without scheduling worker effects or forcing the inspected target into staged mode. Continuation inspection shares the enclosing report. Engine inspection shares only feature counts.

Inspection inherits configured strictness. Temporary validation overrides affect the disposable resolver, not the host. The host owns action-cache initialization and the one-time refresh. Inspections may see prepared lookup services but do not refresh them, approve updates or emit workflows.

## Alternatives Considered

Explicit lists with an ownership test could detect omissions but would still duplicate settings. An explicit copy remains appropriate for parallel workers: each attempt needs private mutable state and a separate import handle. A deep copy for resolution would break the active request's import tracking.

## Consequences

New settings reach resolution by default. A value copy still shares maps and pointers, so contributors must classify each field in both `TestCompilerResolverFieldOwnership` and `TestCompilerWorkerFieldOwnership`. The public API, validation order and generated locks stay unchanged.

Reviewed by the PR author.
