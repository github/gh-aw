# Separate GitHub CLI execution from the workflow compiler

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90538](https://github.com/github/gh-aw/pull/90538)
- **Issue:** [#90348](https://github.com/github/gh-aw/issues/90348)

## Context

Action pin lookups, compiler validation and CLI commands need the same host
and credential rules. Keeping those rules in the compiler meant that moving
pin lookups into a separate package would create a dependency back on the
compiler.

## Decision

Move command execution, host binding, public GitHub token selection and the
existing WASM stubs into `pkg/workflow/ghcli`. Keep the CLI responsible for
registering its git origin detector. The compiler still decides when workers
share a terminal and need to suppress progress spinners.

An explicit `GH_HOST` takes precedence over the request default, which takes
precedence over the CLI default. Both the compiler and its action resolver bind
the request default even when it is empty. Otherwise a public lookup could
inherit a later enterprise default and discard its public token.

## Alternatives Considered

Keeping the helpers in the compiler leaves the dependency in place. Copying
host selection into the resolver creates two places to maintain credential
policy. Migrating all CLI callers at once would broaden the change without
helping separate pin lookups from the compiler.

## Consequences

The helpers can build and run their tests independently. Pin lookups still
live in the compiler, but can now use the same helpers after they move.
Existing CLI callers need no changes, at the cost of maintaining forwarding
functions in `pkg/workflow` until callers migrate.

Reviewed by the PR author.
