# ADR-88699: Check Workflow Field Ownership Instead of Counting Fields

**Date:** 2026-12-14
**Status:** Draft
**Deciders:** rabeckett (PR author)
**Pull Request:** #88699
**Related Issue:** #88696 (closed by this PR)
**Related ADR:** ADR-87484 (numeric field-count ratchets; `WorkflowData` moves off this model)

## Context

ADR-87484 guards the shared compiler hub structs with numeric root-field caps. `WorkflowData` was capped at 99 fields in `pkg/workflow/hub_field_ratchet_test.go`. Issue #88696 describes two weaknesses in that approach:

- A count cannot distinguish a legitimate workflow setting from an accidental host flag or compile-time scratch field. Removing one field can make room for an unrelated flag, and the count still passes.
- Retiring the temporary `Slices` wrapper promotes feature values back to the root struct, which raises the root count even though the struct is getting cleaner. The cap would have to move upward during cleanup.

Threat detection also needs an explicit decision for each execution setting it could receive from the main workflow: inherit, override, or exclude. Some settings share a slice (for example, blocked domains are kept while allowed domains are not), so the decision has to be made per key, not per slice.

PR #88685 changes six outgoing role fields on the same struct. Classification applies only to fields present when this PR merges.

## Decision

Replace the `WorkflowData` root-count cap with a test-only ownership manifest. The numeric cap stays for `FrontmatterConfig` and the other non-`WorkflowData` hub structs, which this change does not touch.

1. **`TestWorkflowDataFieldOwnership`** (`pkg/workflow/hub_field_ratchet_test.go`) requires every `WorkflowData` field to be classified exactly once as one of:
   - an authored setting, with a domain (`identity`, `source`, `actions`, `execution`, or `policy`) and the schema keys it owns; fields inside the `Slices` wrapper are classified one by one;
   - a provenance or derived field; or
   - an awaiting-eviction entry (`host`, `agentrun`, `run`, or `result`). The set starts with 26 names and may only shrink. The baseline is frozen, so reclassifying a field as derived or replacing it with a new flag does not clear its debt.
2. **`TestWorkflowDataAuthoredKeys`** checks that the root of each claimed schema key exists in `main_workflow_schema.json` and that no key has two owners.
3. **`TestDetectionExecutionSettingCoverage`** (`pkg/workflow/threat_detection_job_runtime_test.go`) requires every execution-domain key, plus `docker-image-pull-policy`, to appear in exactly one of the `inherit`, `override`, or `exclude` lists.

No struct tags are added to production types. No CI workflow, linter, or dependency changes are included. `DEVGUIDE.md` documents the new rules.

## Alternatives Considered

- **Keep the numeric cap and lower it on each removal.** This is the ADR-87484 status quo. It cannot catch a host or scratch field added in the same PR that removes another field, and it pushes the cap upward when the `Slices` wrapper is retired.
- **Add ownership struct tags to production types.** Tags would sit next to each field and be easy to read. They would also add metadata to production definitions, which issue #88696 rules out.
- **Add a custom static analyzer or CI check.** An analyzer could enforce ownership outside `go test`. Issue #88696 excludes new analyzers and CI tooling for this guardrail.

## Consequences

**Positive**

- Every `WorkflowData` field must be justified in the manifest or on the shrinking eviction list, so misplaced host or scratch fields fail regardless of total field count.
- A new execution setting fails `TestDetectionExecutionSettingCoverage` until someone records whether detection inherits, overrides, or excludes it, even before the `Slices` wrapper is removed.
- The eviction list gives a measurable target for the upcoming slice-wrapper retirement.

**Negative**

- Each new `WorkflowData` field needs a manifest entry in the same PR. This is intended friction, but it adds maintenance work for contributors.
- The manifest repeats schema-key knowledge by hand. `TestWorkflowDataAuthoredKeys` checks only root keys, so a typo in a nested key (for example, `on.skip-if-match`) is not caught.
- Domain placement is a manual review judgment. A field in the wrong domain still passes if its keys exist in the schema.
- The manifest must be reconciled with PR #88685 at merge time. Merge order may require reclassifying the role fields.

**References:** issue #88696, ADR-87484, `DEVGUIDE.md` (field-ownership section).
