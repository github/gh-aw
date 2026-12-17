# Finish the generated document without retaining a compiler

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89777](https://github.com/github/gh-aw/pull/89777)
- **Issue:** [#89772](https://github.com/github/gh-aw/issues/89772)

## Context

[ADR-89607](./89607-assemble-optional-jobs-on-the-build-graph.md) and [ADR-89767](./89767-complete-and-check-one-explicit-job-graph.md) gave the job graph a single owner. The rendered document still depended on the host compiler. `yamlFinalization` held a `*Compiler` and looked things up on it during finalization: the structural snapshot upload step, dry-run effects, header inputs, pin services, and trial-mode issue detection. `generateAndValidateYAML` also passed a `validate` callback that closed over the compiler to run schema, taint, lint, and checkout provenance checks on the finished bytes.

The body, header, and safe-update inventories must describe the final body, not the header itself. Dry run, trial mode, reusable workflows that gain secret declarations, and invalid documents must keep the same transformation and error order. Cancellation while resolving action references must still stop the work.

## Decision

Finalization owns only the rendered body and the inputs it needs. Its inputs are captured as values when rendering starts. The caller validates the exact bytes that finalization returns.

1. `prepareWorkflowYAML` captures what finalization needs into `yamlFinalization` fields: `headerInputs`, the structural snapshot upload step, telemetry-stripping and read-only cache flags, trial mode, and the action pin context from `finalPinContext()`. `yamlFinalization` no longer holds a `*Compiler`.
2. `finalize(markdownPath)` takes no callback. It applies retention, strips dry-run telemetry, maps pins and collects actions, collects secrets and assembles triggers, prepends the header, and applies trial-mode issue references. It returns the content, secrets, and actions.
3. `generateAndValidateYAML` validates the returned bytes with the schema, taint, and checkout checks, then runs lint on the same bytes. Validation is not part of finalization.
4. Helpers that need no host state become free functions: `generateWorkflowPreamble`, `injectWorkflowCallOutputs`, `hasIssueTrigger`, `replaceIssueNumberReferences`, `generateManifestHeader`, and `generateApprovalHeader`.
5. The body is rendered once. The preamble is rebuilt only when secret declarations change the triggers.

## Alternatives Considered

- **Keep the compiler and the validation callback.** This is the previous shape. The closure still gives finalization hidden access to the host, and the issue rules this out.
- **Pass a host interface into `finalize`.** This narrows the surface, but finalization would still make live lookups, so results would depend on call timing. It would also leave the validation step inside the transformation.
- **Move schema and lint checks into `finalize`.** Finalization would then need the validators, and the checks would no longer run on exactly the bytes returned to the caller.

## Consequences

**Positive**

- `yamlFinalization` no longer retains the compiler. Standalone tests build it from explicit inputs, and the body-render count is asserted directly.
- The caller validates the exact bytes returned, so schema, taint, lint, and checkout checks cannot see a different document.
- The header, manifest, and safe-update inventories are computed from the body, not from the header.
- [`pkg/workflow/README.md`](../../pkg/workflow/README.md) documents the difference between examining the body for inventories and checking the final document.

**Negative**

- Inputs are snapshotted when rendering starts. The pin resolver context and the dry-run and trial flags are fixed at that point, so later changes to the compiler are not seen by finalization. Any new host-dependent input must be added to the capture rather than read on demand.
- `yamlFinalization` has about ten fields that must stay in sync with compiler setup, and the change touches several test files.
- The intent is that emitted YAML, diagnostics, and error order do not change. Confirming that depends on the comparison tests for dry run, trial, reusable, and invalid documents.

---

*Drafted by the Design Decision Gate for review by the PR author.*
