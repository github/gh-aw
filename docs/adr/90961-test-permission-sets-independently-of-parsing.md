# Test permission sets independently of parsing

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-21
- **PR:** [#90961](https://github.com/github/gh-aw/pull/90961)
- **Issue:** [#90959](https://github.com/github/gh-aw/issues/90959)

## Context

Permission values, scope membership, set operations, and rendering live in `pkg/workflow/model/permission`. Most tests for those behaviors sat in `pkg/workflow/permissions` next to the parser. A change confined to `pkg/workflow/model/permission` therefore found no local tests, even though the parser suite covered the same rules (issue #90959).

Two forces matter here:

- Tests for permission values should run in their own package, without importing the parser, the full workflow model, or the compiler.
- Construction and interpretation of authored permissions still need parser coverage. Examples from the issue: inferred access must not replace an explicit read grant with write, and job permissions must omit GitHub App-only scopes.

The issue's non-goals rule out production code changes, permission default changes, generated workflow changes, and changes to how tests are selected. Test names, assertions, and build coverage must be preserved.

## Decision

Split permission tests by responsibility:

- Move value-level tests into `pkg/workflow/model/permission/operations_test.go`. This covers `TestPermissionsSet`, `TestPermissionsSetPreservesShorthandPermissions`, `TestPermissionsScopeExpansion`, `TestPermissionsGet`, `TestPermissionsMerge`, the `TestPermissions_*` tests, and the four `TestMergeInferredPermissions_*` tests. These tests use value fixtures and import only `strings`, `testing`, and testify.
- Rename `pkg/workflow/permissions/rendering_test.go` to `pkg/workflow/model/permission/rendering_test.go`.
- Keep parser-facing construction and interpretation tests in `pkg/workflow/permissions`.
- Document the boundary in `.github/skills/developer-code-organization/SKILL.md`: test parsing in `pkg/workflow/permissions`, and test values, scope membership, set operations, and rendering in `pkg/workflow/model/permission`.

## Alternatives Considered

- **Keep all permission tests in `pkg/workflow/permissions` (status quo).** Rejected: changes to `pkg/workflow/model/permission` still have no local tests, which is the problem issue #90959 describes.
- **Move every permission test, including parser-dependent cases, into `pkg/workflow/model/permission`.** Rejected: the value package's tests would then depend on the parser, which the issue forbids, and authored-permission parsing would lose its parser-level coverage.

## Consequences

Positive:

- Changes to permission values are tested in their own package, without loading the parser, workflow model, or compiler.
- Parser tests still cover authored-permission behavior, including explicit read grants and App-only scope omission.
- The developer guide states which package owns which kind of permission test.

Negative:

- The diff is large (about 1,000 added lines and about 700 removed lines). Rename detection is partial: `rendering_test.go` is only 71% similar to its original. Blame history for moved tests is harder to follow.
- Contributors must know which package to test in. The developer guide is the only written guidance.
- Unverified in this gate: that every moved assertion still runs and that build coverage is unchanged. The issue's acceptance criteria require this, and CI or review must confirm it.
