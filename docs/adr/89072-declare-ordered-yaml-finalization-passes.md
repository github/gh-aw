# ADR-89072: Declare workflow YAML finalization as one ordered pass list

- **Status:** Draft
- **Date:** 2026-12-15
- **Deciders:** rabeckett (PR author)
- **Pull request:** #89072
- **Linked issue:** #89069

## Context

After a workflow body is rendered, the compiler applies several whole-document transformations: artifact retention, dry-run telemetry stripping, pin mapping, secret and action inventory, header and trigger assembly, trial-mode issue-number rewriting, runner-temp rewriting, permission comments, and whitespace normalization. Before this change these steps were spread across `generateYAML` and `generateAndValidateYAML` in `pkg/workflow`, so their order was implicit in the callers. Each step also repeated the full error-return tuple, which made the sequence hard to read.

The order matters for three reasons visible in the diff:

- The secret and action inventories used for the header and for safe-update checks must come from the body after retention, telemetry stripping, and pin mapping, but before the header is prepended.
- Schema, taint, lint, and checkout-provenance checks must see exactly the bytes returned to the caller.
- Header metadata and final security gates can break silently if a new rewrite lands in the wrong place.

Issue #89069 asks for one declared, ordered sequence with these stage boundaries and no change to emitted bytes.

## Decision

Introduce a `yamlFinalization` value in `pkg/workflow/compiler_yaml.go`. `prepareWorkflowYAML` renders the jobs body and returns it as a `yamlFinalization`. Its `finalize` method runs one declared list of passes, in this order:

1. **Body stage:** `applyRetention`, `stripDryRunTelemetry`, `collectSecretsAndAssembleTriggers`, `mapPinsAndCollectActions`.
2. **Document stage:** `prependHeader`, `adjustTrialMode`, `rewriteRunnerTemp`, `documentPermissions`, `normalizeWhitespace`.
3. **Verification:** a `validate` callback receives the finished string. `generateAndValidateYAML` supplies `validateFinalYAML`, which only inspects the YAML and returns an error. The bytes it checked are the bytes returned.

The secret and action inventories are stored on the `yamlFinalization` value during the body stage and reused by the header in the document stage. They are collected from the transformed body, not from the manifest that describes it.

## Alternatives Considered

1. **Keep the helpers and document the order in comments.** Rejected. The order stays implicit across callers, and a new rewrite can still land after a security gate or ahead of the header inventory without any compile error.
2. **Use a plain list of `func(string) string` transforms.** Rejected for this change. The header and safe-update checks need the secret and action inventories produced mid-sequence. A stateless string pipeline would have to re-scan the document or return extra values from each step. The chosen struct keeps those inventories as named fields.
3. **Run validation as one more pass in the same list.** Rejected. Issue #89069 requires read-only verification to run strictly last, over the exact returned bytes. A separate callback keeps validators out of the mutation list and makes that boundary visible in code.

These alternatives are reconstructed from the diff and the linked issue, not from a recorded design discussion. The author should confirm or replace them.

## Consequences

**Positive**

- The full pass order is visible in one slice literal inside `finalize`.
- Verification runs over the same bytes returned to the caller. The new test asserts that the verified string equals the returned content.
- The PR body reports that recompiling the repository produced no lock-file changes, which matches the zero-diff requirement in #89069.

**Negative**

- Order is enforced by convention. Reordering entries in the slice still compiles, so ordering invariants depend on tests.
- The PR adds one finalization test. It covers secret and action inventories, the workflow_call secret declarations, and verified bytes. It does not cover the wider ordering invariants listed in #89069, such as gateway provenance and dry-run telemetry stripping before verification.
- A test-only `generateYAML` replacement in `compiler_yaml_finalization_test.go` skips validation, so generation-only tests do not exercise the production verification path.
