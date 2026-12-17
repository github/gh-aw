# ADR-89072: Declare workflow YAML finalization as one ordered pass list

- **Status:** Accepted
- **Date:** 2026-12-15
- **Deciders:** rabeckett (PR author)
- **Pull request:** #89072
- **Linked issue:** #89069

## Context

After a workflow body is rendered, the compiler applies several whole-document transformations: artifact retention, dry-run telemetry stripping, pin mapping, secret and action inventory, header and trigger assembly, trial-mode issue-number rewriting, runner-temp rewriting, permission comments, and whitespace normalization. Before this change these steps were spread across `generateYAML` and `generateAndValidateYAML` in `pkg/workflow`, so their order was implicit in the callers. Each step also repeated the full error-return tuple, which made the sequence hard to read.

The order preserves three compiler invariants:

- Secret inventory includes workflow-level `env` and is collected after retention and dry-run telemetry stripping. Reusable workflow secret declarations are assembled before pin mapping, which applies to the whole body. Action inventory is collected after pin mapping and before the header is prepended.
- Schema, taint, lint, and checkout-provenance checks must see exactly the bytes returned to the caller.
- The generated manifest describes the workflow and is not itself an input to the secret or action inventory.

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

## Consequences

**Positive**

- The full pass order is visible in one slice literal inside `finalize`.
- Focused tests cover post-pin header and safe-update inventory, dry-run telemetry stripping, and the exact bytes received by final verification. Gateway provenance and checkout cleanup checks remain in place, with tests for named slots, Windows rendering, and an authored checkout lookalike.
- The offline compatibility gate, Wasm golden tests, and full repository recompile passed with no lock-file changes.

**Negative**

- Order is enforced by convention. Reordering entries in the slice still compiles, so ordering invariants depend on tests.
- Generation-only tests intentionally exercise rendering without running the production verifier. Tests of final verification must use the finalization or full compilation path.

Reviewed by the PR author.
