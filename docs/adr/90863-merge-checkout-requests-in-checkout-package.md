# ADR-90863: Merge checkout requests in the checkout package

- **Status**: Accepted
- **Deciders**: rabeckett (PR author)
- **Date**: 2026-12-20
- **Pull request**: #90863
- **Related issue**: #90856

## Context

Checkout requests from the main workflow and its imports were combined inside `CheckoutManager` in `pkg/workflow/checkout_manager.go`. That type held the grouping index, the first-seen ordering, and the merge rules for ref, auth, fetch depth, sparse patterns, LFS, submodules, fetch refs, and repository allowlists.

The merge rules were tied to the compiler's private fields. Moving them must preserve these constraints:

- Output order must stay deterministic, using first-seen positions for token steps, manifests, and replay.
- A regular checkout and a wiki checkout of the same repository and path must stay separate.
- A default workspace checkout (empty path and repository) must keep its current selection rules, with a regular root taking precedence over a wiki root.
- The first non-empty ref and first applicable credentials for each job must win, and the deepest fetch depth must be kept.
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

1. **Keep merging inside `CheckoutManager`**. Testing grouping and ordering would still require the compiler.
2. **Merge while decoding**. This could miss duplicates that only match after path defaults apply and would discard individual declarations needed for trust checks.

## Consequences

Contributors can now test grouping, ordering and wiki separation without importing the compiler. The package exposes the effective settings to renderers, and callers must apply the relevant defaults before merging. The type system does not enforce this ordering.

Reviewed by the PR author.
