# Keep imported engine registrations local to resolution

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-16
- **PR:** [#89498](https://github.com/github/gh-aw/pull/89498)
- **Issue:** [#89492](https://github.com/github/gh-aw/issues/89492)

## Context

Parsing used to install a temporary engine catalog on the reusable compiler
and restore it on return. During validation, a callback could see an engine
imported by the current source as if it belonged to the host. The resolved
workflow already carries its own declarations, so the host need not change.

## Decision

File parsing, in-memory parsing and engine inspection each start with private
indexes over the host's base catalog. Registration and engine validation use
those indexes. A failed resolution simply discards them.

The workflow retains imported and inline definitions and a detached copy of
the selected definition. It carries no executable adapters. At compilation,
the rendering host binds those declarations to its own implementations and
applies its own lookup policy, as described in [ADR-89221](./89221-separate-resolved-workflows-from-compilation.md).

## Alternatives Considered

- Restoring registrations on return still exposes them during validation.
- Saving the entire catalog on the workflow would bind it to the parser's
  adapters and prevent a second host from supplying its own.

## Consequences

Two sources can use the same engine name with different versions. Compiling
the first after parsing the second still uses the first version, as does
dependency reporting after the batch. New engine checks must use the source's
registrations during resolution. Import precedence, validation order and
offline lookup rules are unchanged.

*Reviewed by the PR author.*
