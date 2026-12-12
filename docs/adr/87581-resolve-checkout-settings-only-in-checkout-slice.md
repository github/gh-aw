# ADR-87581: Resolve `checkout` Settings Only in the Checkout Feature Slice

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87565](https://github.com/github/gh-aw/issues/87565), [PR #87581](https://github.com/github/gh-aw/pull/87581)

## Context

`checkout` accepts `false`, a single object, or an array of objects. Imported workflows can also declare `checkout`, and those entries must be merged with the main workflow's entries. Before this change:

- The import accumulator collected each imported `checkout` value as a JSON string and joined them into `ImportsResult.MergedCheckout` (newline-delimited JSON) in `pkg/parser`.
- The compiler decoded that string again during workflow assembly, while main-workflow `checkout` was decoded into central typed frontmatter settings. Checkout settings therefore had more than one owner.
- `gh aw doctor` scanned the serialized merged field to find imported checkout tokens.
- Checkout rules interact with other settings: `checkout: false` in the main workflow disables imported checkouts too, `permissions.contents: none` skips the default checkout (with a warning when no other checkouts exist), and `pull_request_target`-only workflows auto-disable checkout when the main workflow omits the setting and no imported entries exist.

Forces on the design:

- Issue #87565 asks for one owner that decodes and merges `checkout` during compilation. The feature-slice pattern expects a feature's settings to be decoded inside its own slice, not read from shared fields.
- Downstream builders still read the compatibility fields. Moving those readers is a separate follow-up.
- `gh aw doctor` must report the same imported checkout secrets as today. Its CLI package should not depend on compiler feature slices.
- Compiled output must not change. Issue #87565 requires that recompiling the repository's workflows produces no lock file changes.

## Decision

Make `pkg/workflow/feature/checkout` the only decoder and import merger for `checkout`:

- `checkout.Decode` handles `false`, a single object, or an array of objects for both the main workflow and each import. `CheckoutConfig` is now an alias of `checkout.Entry` for compatibility.
- `checkout.Resolve` merges entries in order, with main-workflow entries first. A main `checkout: false` suppresses all checkouts; an imported `checkout: false` contributes no entries and does not disable other checkouts. The slice determines the `permissions.contents: none` warning before applying `pull_request_target` auto-disable. The separate `checkoutpolicy` package retains the `pull_request_target` input predicates.
- `checkout.ValidateRuntimeEntries` and `checkout.ValidatePath` replace the former compiler-local validation helpers.
- The compiler adapter `resolveCheckout` runs immediately after `buildInitialWorkflowData` so LSP validation sees the resolved checkout state. It stores the result in `WorkflowData.Slices.Checkout` and populates the four existing compatibility fields (`CheckoutConfigs`, `CheckoutDisabled`, `CheckoutExplicitlyDisabled`, and `CheckoutSkipDefault`) for downstream builders.
- `ImportsResult.MergedCheckout`, the import accumulator's `checkouts` field, and `extractCheckoutField` are removed. Central typed frontmatter settings no longer hold checkout fields.
- `gh aw doctor` (`scanDoctorImportedTokens` in `pkg/cli/doctor_tokens.go`) scans `checkout` directly from each ordered imported frontmatter, in the same loop as `observability` and `secret-masking`. `pkg/cli` does not import the feature slice.

## Alternatives Considered

1. **Keep `MergedCheckout` and decode it in workflow assembly.** This is the smallest change. It leaves checkout settings split between the import resolver, central settings, and assembly, which is the problem issue #87565 describes.
2. **Have `pkg/cli` import the checkout slice for doctor.** This would give doctor one shared implementation. Issue #87565 says doctor should scan frontmatter without importing feature slices into the CLI, so this was rejected.
3. **Migrate every downstream checkout builder in this PR.** This would remove the compatibility fields sooner. Issue #87565 splits the migration into two PRs to keep this change reviewable, so the builders move in a follow-up PR.

## Consequences

**Positive**

- One decoder and one import-merge implementation handle `checkout` for main and imported workflows. Rules for ordering, explicit disable, `permissions.contents: none`, and `pull_request_target` auto-disable live in one package.
- The import resolver and central typed settings no longer carry checkout state.
- `gh aw doctor` reports imported checkout tokens from ordered frontmatter without the CLI depending on compiler feature slices.
- New tests cover single-object and array imported checkouts (`pkg/cli/doctor_tokens_test.go`), imported checkout with `pull_request_target` auto-disable prevented (`pkg/workflow/checkout_import_test.go`), and the slice's own test suite (`pkg/workflow/feature/checkout/checkout_test.go`).

**Negative**

- The compiler adapter populates two representations until the follow-up PR migrates the downstream readers.
- Doctor reads ordered imported frontmatters directly. Its token scan must continue to recognize the checkout forms covered by its tests, without applying compiler checkout policy.

_Reviewed by the PR author._
