# Finish the generated document without retaining a compiler

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89777](https://github.com/github/gh-aw/pull/89777)
- **Issue:** [#89772](https://github.com/github/gh-aw/issues/89772)

## Context

[ADR-89767](./89767-complete-and-check-one-explicit-job-graph.md) gave the job graph a single owner. The rendered document still kept the compiler to look up settings and services, and called back into it for validation.

The inventory and validation steps need different views of the document. A secret mentioned only in a header must not enter the inventory. A trial-mode rewrite, on the other hand, must reach both the header and the jobs before validation.

## Decision

Render the jobs once. Give the document the bound workflow data, header settings and engine binding, retention inputs, dry-run and trial decisions, and action pin context. Keep validation with the calling build.

1. Apply retention and remove dry-run telemetry. Collect secrets from the preamble and body. If a reusable workflow needs new secret declarations, rebuild only its preamble.
2. Map action references and collect the mapped actions. Share the pre-header inventories with the manifest and safe updates, even when the host omits the header.
3. Add the header, apply trial and runner-temp rewrites, document permissions and normalize whitespace.
4. Validate the completed bytes, then lint those same bytes when enabled. The caller supplies generated step and action origins and decides where invalid output goes.

## Alternatives Considered

- **Pass a smaller host interface or callbacks.** The document would still depend on the compiler being in the right state when each pass runs.
- **Scan only the completed document.** This would count references introduced by the header and would be too late to populate reusable workflow declarations.

## Consequences

New host settings needed by a transformation must be passed explicitly. The pin context still shares the resolver, cancellation signal and warning history, so preparing the document neither performs new lookups nor detaches existing ones from cancellation. This decision does not change the YAML format, validation policy or publication behavior.

---

*Drafted by the Design Decision Gate and reviewed by the PR author.*
