# Separate workflow conditions from the compiler

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90536](https://github.com/github/gh-aw/pull/90536)
- **Issue:** [#90347](https://github.com/github/gh-aw/issues/90347)

## Context

Parsing and simplifying an `if:` expression does not need workflow settings or job state. Keeping those operations in the compiler meant even a test of boolean simplification had to build the entire compiler.

## Decision

Put the condition tree, adapter to the Actions expression parser, optimizer, shared matchers and expression validators in `pkg/workflow/conditions`. The compiler imports this package, never the reverse.

Keep workflow-specific builders, YAML rendering, expression extraction, runtime import preprocessing and secret serialization checks in the compiler. Convert structured expression errors to workflow validation errors there so callers still receive the same diagnostics.

## Alternatives Considered

Keeping the code in the compiler would not enforce independence. Adding workflow policy to the Actions language service would mix compiler rules with the upstream expression grammar.

## Consequences

Condition tests can run independently. Go callers now import the conditions package directly. Workflow authors need no changes: for example, a job-only context in a top-level environment value still produces the same error.

Reviewed by the PR author.
