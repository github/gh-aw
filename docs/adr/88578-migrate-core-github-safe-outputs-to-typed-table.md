# Migrate core GitHub safe-output handlers to the typed table

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88578](https://github.com/github/gh-aw/pull/88578)
- **Issue:** [#88576](https://github.com/github/gh-aw/issues/88576)

## Context

[ADR 88383](./88383-use-typed-handler-bindings-for-pr-readiness-and-approval.md) piloted typed bindings for two safe outputs. The core issue, discussion, pull request, comment, label, milestone, and assignment handlers still spread their configuration across reflection descriptors, runtime registries, and hand-written dispatch code. These paths can drift independently when a handler changes.

## Decision

Move the core GitHub entity handlers to the pilot's typed bindings and remove their legacy entries and branches. Each handler owns its aliases, config parsing, permissions, runtime config, and tool and prompt metadata. Keep config builders in their domain files and reuse the same bindings in each consumer. Where consumers interleave typed and legacy handlers in different orders, use separate ordered references so decode, first-error, and prompt order stay unchanged.

Preserve the isolated pre-mutation import authorization decode, token generation, staged read-only previews, and existing runtime-only handler behavior. For example, staged issue status still gets `issues: read`, and merge decisions still run through the handler manager without becoming an agent tool.

Project, release, dispatch, advisory, diagnostic, and agent-session handlers stay on their existing paths in this change. Custom outputs and per-target dynamic tools remain outside the static table, and the remaining legacy scaffolding stays until the next migration is complete.

## Alternatives considered

- **Keep the existing registries and dispatchers.** This avoids migration effort but leaves multiple sources of truth for each handler.
- **Migrate all handlers and remove the legacy scaffolding together.** This removes the transitional code sooner, but makes ordering and parity changes harder to isolate across handler families.
- **Use one order for every consumer.** This is shorter but would change either precedence or generated guidance where the existing orders differ.

## Consequences

The migrated handlers have one typed binding each. Handler config compatibility is checked against the real JavaScript consumer, and focused tests cover staging, aliases, and error precedence. The repository workflows recompiled without lock-file changes. Typed and legacy paths still coexist for the remaining families; the ordered references can only be simplified once parity is preserved without the interleaving.

Reviewed by the PR author.
