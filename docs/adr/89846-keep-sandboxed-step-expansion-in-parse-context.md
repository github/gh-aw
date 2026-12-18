# Keep sandboxed step expansion in the parse context

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89846](https://github.com/github/gh-aw/pull/89846)
- **Issue:** [#89838](https://github.com/github/gh-aw/issues/89838)

## Context

Parsing a workflow numbers sandboxed steps and records which sections need the firewall. The parser uses those sections to install the firewall before the earliest sandboxed step. Compilation needs only the count to continue numbering custom job steps.

Each parse already used a fresh resolver, so numbering was isolated. But the resolver used the reusable `Compiler` type, making temporary state appear to belong to every compiler. Parallel workers had to account for a field they never inherited.

## Decision

Keep the count and section set in `workflowBuildContext` alongside the other inputs and results of one parse. All imported and authored step sections use that context. After firewall setup, save only `SandboxedAgentStepCount` on the resolved workflow.

## Alternatives Considered

- **Keep the field on `Compiler`.** Fresh resolvers preserve isolation, but the type still exposes parse-only state to workers and other compiler operations.
- **Pass a separate expansion object to every step function.** This would give the state the right lifetime but add another argument alongside the frontmatter, imports and workflow data already grouped in the parse context.

## Consequences

Workers no longer need to classify parser scratch. Tests that call step processing directly now need a populated parse context.

After parsing four sandboxed steps, a different workflow starts at one. Compiling the first workflow later still starts custom job steps at five, even if an intervening parse failed.

This decision does not change sandboxed step syntax, numbering order, firewall installation rules, or how custom job steps are expanded.

---

*Drafted by the Design Decision Gate and reviewed by the PR author.*
