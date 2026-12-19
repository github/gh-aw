# Separate action pin lookups from the workflow compiler

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90589](https://github.com/github/gh-aw/pull/90589)
- **Issue:** [#90573](https://github.com/github/gh-aw/issues/90573)

## Context

The compiler and CLI both resolve action references, check advisories and
read cached pins. [ADR 90550](./90550-explicit-action-pin-lookup-api.md)
established the lookup API before changing its package. With those operations
in place, checking an advisory range no longer needs to build the compiler.

## Decision

Move the cache, resolver, commit reachability checks and advisory queries to
`pkg/workflow/actioncache`. Neither the package nor its tests import
`pkg/workflow`. Both CLI and compiler callers use the new package directly.
Host binding still belongs to `ghcli`.

The compiler owns pin services, engine interfaces, per-build evidence,
retention of generated actions, runtime pruning policy and lock validation.
It accepts usage and warnings only for attempts it keeps. Cross-package tests
can inject lookups, failures and reachability responses on individual
resolvers before sharing them. There is no global verifier override.

## Alternatives considered

Putting these lookups in `pkg/actionpins` would create a cycle because lint
uses the pin records and the lookup code uses lint results. Forwarding every
operation through the compiler would retain two public entry points and hide
which callers need the compiler.

## Consequences

This supersedes the package location in ADR 90550. Go callers must import
`github.com/github/gh-aw/pkg/workflow/actioncache` for the moved types,
constructors and lookup helpers. Replace `cache.PruneOrphanedEntries(keys)`
with `workflow.PruneOrphanedEntries(cache, keys)` to retain compiler defaults.
This is a Go source migration, not a change to CLI flags, action cache files,
generated workflows or advisory behavior.

*Decision recorded and reviewed by the PR author.*
