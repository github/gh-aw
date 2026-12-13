# ADR-88201: Switch Compiler Checkout Readers to the Checkout Slice

**Date**: 2026-12-13\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88201](https://github.com/github/gh-aw/pull/88201), [Issue #88194](https://github.com/github/gh-aw/issues/88194), [feature-slice pattern](87097-introduce-feature-slices-with-pre-activation-skip-conditions.md), [skills slice precedent](88183-resolve-skills-settings-only-in-skills-slice.md)

## Context

Checkout settings from the `checkout:` frontmatter are resolved into `WorkflowData.Slices.Checkout` (`pkg/workflow/feature/checkout`) during compilation. `resolveCheckout` in `pkg/workflow/feature_checkout.go` also mirrored the result onto four compatibility fields on `WorkflowData`: `CheckoutConfigs`, `CheckoutDisabled`, `CheckoutExplicitlyDisabled`, and `CheckoutSkipDefault`. The mirror was documented as temporary until downstream readers moved to the slice.

Those readers include checkout step builders, pull request checkout helpers, `pull_request_target` validation, ledger checks, LSP workspace checks, threat-detection checkout replay, and side-repo maintenance. Issue #88194 scopes this as the second of two PRs: resolution first, then reader migration.

Forces:

- Two representations of the same checkout data can drift, and a reader on the mirror could disagree with the slice.
- Checkout behavior should not change. Recompiling the repository's workflows checks for lock-file drift, but byte-for-byte identity is not a new compiler contract.
- The compatibility fields can only be removed once all their readers and test fixtures move to the slice.

## Decision

1. **Every compiler reader takes checkout state from `workflowData.Slices.Checkout`.** Readers use `Entries`, `Disabled`, `ExplicitlyDisabled`, and `SkipDefault` directly, or pass `Slices.Checkout.Entries` to `NewCheckoutManager`.
2. **Delete the four compatibility fields** from `WorkflowData`, along with their assignments in `resolveCheckout`. Keep the `CheckoutConfig` alias for `checkout.Entry` and the exported `ParseCheckoutConfigs` adapter, which delegates to `checkout.DecodeEntries`.
3. **Only the checkout slice decodes `checkout`.** Compiler paths do not read raw checkout frontmatter after resolution.
4. **Lower the workflow data field-count ratchet** to match the removed fields, so the count cannot grow back unnoticed.
5. **Preserve existing checkout behavior.** This migration does not change schemas, runtime behavior, authored-document lint rules, CLI codemods, or token diagnostics.

## Alternatives Considered

- **Keep the mirror fields and sync them from the slice.** Rejected. The mirror is the drift risk this work removes. Keeping it leaves two sources of truth in the compiler indefinitely.
- **Keep the field names as accessor methods on `WorkflowData` that read the slice.** This would reduce call-site edits. Rejected because it keeps the legacy names as a compatibility surface, and the issue requires that workflow data hold no checkout-specific fields.
- **Migrate readers in the same PR that introduced the slice.** Rejected. The issue separates resolution from reader migration, which keeps each review focused. ADR-88183 used the same split for `skills`.

## Consequences

**Positive**

- The compiler has one resolved checkout representation, so readers cannot disagree with it.
- `WorkflowData` loses four fields, and the lowered ratchet blocks their re-introduction.
- Pre-push validation compiled all repository workflows without lock-file drift.

**Negative**

- The migration touches many readers and test fixtures at once. Fixtures that need checkout state now populate the slice explicitly.
- The workflow rebuild only checks workflows in this repository. Focused checkout tests cover additional configurations.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
