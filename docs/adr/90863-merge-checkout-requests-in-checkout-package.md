# ADR-90863: Merge checkout requests in the checkout package

- **Status**: Draft
- **Date**: 2026-12-20
- **Pull request**: #90863
- **Related issue**: #90856

## Context

Checkout requests from the main workflow and its imports were combined inside `CheckoutManager` in `pkg/workflow/checkout_manager.go`. That type held the grouping index, the first-seen ordering, and the merge rules for ref, auth, fetch depth, sparse patterns, LFS, submodules, fetch refs, and repository allowlists.

Contributors could not easily see which requests become one checkout without generating a job (issue #90856). The merge rules had to be read from compiler code and were tied to the manager's private fields.

The forces in play:

- Output order must stay deterministic, using first-seen positions for token steps, manifests, and replay.
- A regular checkout and a wiki checkout of the same repository and path must stay separate.
- A default workspace checkout (empty path and repository) must keep its current selection rules, with a regular root taking precedence over a wiki root.
- The first ref and first credentials must win, and the deepest fetch depth must be kept.
- Validation and trust checks need the original declarations, so the compiler must not collapse them before validation.
- Import precedence, checkout trust, permission-based suppression, credential lifetimes, and job generation are out of scope and must not change.

## Decision

Give `pkg/workflow/feature/checkout` ownership of combining checkout requests that target the same key: repository, path, wiki mode, and repository-list (multi) mode.

- `checkout.Merge(entries)` returns `Merged{Ordered []*Effective, DefaultIndex int}`. Positions follow first occurrence, and `DefaultIndex` is `-1` when no workspace override was requested.
- `CheckoutManager` stores `merged checkout.Merged` and renders steps from it. Its `add` and `index` logic is removed.
- The compiler applies applicable GitHub App fallbacks and derives missing cross-repository paths on compile-local entries before calling `Merge`. Validation continues to use the original declarations.
- The package README (`pkg/workflow/feature/checkout/README.md`) records this decision.

The package owns this rule because it depends only on effective requests. The compiler still decides which steps to emit, how to mint and retain credentials, and which revisions to replay for each job.

## Alternatives Considered

1. **Keep merging inside `CheckoutManager`** (the previous state). This keeps the rules hidden behind the compiler and private fields. Contributors still cannot check the merge result without generating a job, which the issue asks us to fix.
2. **Merge in the compiler before constructing `CheckoutManager`**. This would separate the grouping step from the manager, but the merge rules would still live in compiler code. It would also leave no standalone place to test the grouping and ordering rules.

> Note: these alternatives are inferred from the PR diff and linked issue. No alternatives section was written by the PR author.

## Consequences

### Positive

- The merge rules have one owner, and `merge_test.go` (94 lines) can test grouping, ordering, and wiki separation without rendering workflow steps.
- Contributors can inspect the effective checkouts without generating a job.
- About 278 lines of merge logic leave `checkout_manager.go`, which now focuses on rendering.

### Negative

- The compiler and the package now share an ordering contract: defaults must be applied before `Merge` is called. This is documented in the README but is not enforced by the type system.
- Type aliases (`checkoutKey = checkout.Target`, `resolvedCheckout = checkout.Effective`) and the renamed exported fields add indirection and widen the package's exported surface.
- Callers must read `merged.Ordered` and `merged.DefaultIndex` instead of the former private fields. Any code outside this diff that used those fields needs updating.

## Unknowns

- Not inferable from PR evidence: whether any code outside this PR's diff depended on the former private fields of `CheckoutManager` or `resolvedCheckout`.
- Not inferable from PR evidence: whether the author considered alternatives beyond those listed above.
