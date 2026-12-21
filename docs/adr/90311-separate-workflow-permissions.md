# Separate workflow permission parsing from the compiler

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90311](https://github.com/github/gh-aw/pull/90311)
- **Issue:** [#90298](https://github.com/github/gh-aw/issues/90298)

## Context

Reading a permission block and building a permission set need no compiler state. Keeping those helpers in the compiler meant even a test of merging two sets had to build the compiler. The CLI also needs to interpret the same shorthand and scope names.

## Decision

Use `pkg/workflow/permissions` for parsing, constructors and scope lookups. It returns the existing `model.Permissions` values, whose methods still own merging, access checks and rendering. The compiler imports the new package, never the reverse.

Keep validation and diagnostics, the engine-dependent Copilot check, permission comments and the GitHub toolset table in `pkg/workflow`. The table is also read by path outside Go.

## Alternatives Considered

Keeping the helpers in the compiler would avoid migrating callers but leave the dependency in place. Putting the parser in the model would make every consumer of the permission types depend on parsing policy.

## Consequences

Tests of parsing and merging now run independently of the compiler. Go callers of the moved functions must import the new package. Existing type aliases still work, and workflows need no changes. When reading decoded frontmatter, omitting permissions and explicitly denying them with an empty map remain distinct.

## Follow-up: shared permission values

The aggregate model brings every workflow feature into parser tests. Use `pkg/workflow/model/permission` for levels, scopes, layouts and sets, including job filtering and rendering. The parser and its tests depend on these values directly. Activation overrides stay with parsing, and job construction stays with the compiler.

Both `workflow` and `model` alias the shared types directly. Go requires separate constant declarations and four forwarding functions in `model` to preserve existing calls. Assignments and methods still work, but reflection reports the defining package `model/permission` rather than `model`. The serialized form is unchanged.

Reviewed by the PR author.
