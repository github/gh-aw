# Resolve model policy settings in a feature slice

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-12
- **PR:** [#87798](https://github.com/github/gh-aw/pull/87798)
- **Issue:** [#87771](https://github.com/github/gh-aw/issues/87771)

## Context

Model aliases, pricing, request policy, and routing were decoded and merged across the parser and compiler. The feature-slice migration needs one owner for these settings without changing compiled workflows.

## Decision

Use a standalone `modelpolicy` slice to decode and resolve `models`, `model-routing`, and top-level `model`. It consumes imports in breadth-first order, preserves existing precedence and diagnostics, and owns dry-run adaptive routing suppression. The compiler adapter passes in engine and repository defaults and populates the existing compatibility fields.

## Alternatives Considered

Keep model settings in the generic import accumulator, which would preserve multiple owners. Moving the downstream readers and the combined engine-model import fold in the same PR would widen the change and make it harder to check for regressions.

## Consequences

Model policy has one implementation to test. The compiler still carries compatibility fields and the existing engine import fold until the reader and engine migrations. Ordered import facts are available to that follow-up, and compiled lock files stay unchanged.

Reviewed by the PR author.
