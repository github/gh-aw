# ADR-88198: Switch Compiler `lsp` Readers to the LSP Slice

**Date**: 2026-12-13\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #88196](https://github.com/github/gh-aw/issues/88196), [PR #88198](https://github.com/github/gh-aw/pull/88198), [ADR-87737](87737-resolve-lsp-settings-in-feature-slice.md), [shared feature-slice pattern](87097-introduce-feature-slices-with-pre-activation-skip-conditions.md)

## Context

ADR-87737 moved `lsp` settings decoding and resolution into `pkg/workflow/feature/lsp`. The resolved value is stored at `WorkflowData.Slices.LSP` as an `lsp.Resolved`. That change kept nine flattened LSP fields on `WorkflowData` as compatibility mirrors and explicitly deferred the reader cutover to a follow-up.

Before this PR, compiler readers still used the mirrors:

- `LSP` (agent server configs)
- `LSPAnalysisServers`
- `LSPStructuralDiffs`
- `lspPins`
- `lspMCPExtensions`
- `lspMCPBackends`
- `lspMCPRefactor`
- `lspStructuralDiffFiles`
- `lspAgentConfigPath`

The readers cover agent LSP config rendering, install steps, isolated structural-diff analysis jobs, MCP backend wiring, container image pinning, runtime detection, conclusion-job usage steps, and validators. Issue #88196 asks that every reader use the slice and that the nine fields be deleted.

Forces:

- Two representations of the same settings can drift. The removed assertions in `lsp_config_test.go` compared each mirror with its slice counterpart, so the duplication was being kept in sync by hand.
- `hub_field_ratchet_test.go` caps the number of `WorkflowData` fields. The cleanup needs a lower cap so the fields do not return.
- Recompiled workflows must not change. The PR body states that LSP, MCP refactoring, and structural-diff workflows compile to byte-identical lock files. This draft does not verify that claim, and no `.lock.yml` file appears in the PR's changed-file list.

## Decision

1. **Readers consume only the slice.** Every compiler, engine, MCP, Docker, runtime-detection, and validator reader of LSP settings reads `data.Slices.LSP` (`lsp.Resolved`) or its methods (`Enabled()`, `MCPEnabled()`).
2. **Delete the nine mirror fields** from `WorkflowData`. Test fixtures construct `FeatureSlices{LSP: lsp.Resolved{...}}` directly.
3. **Tighten the field ratchet.** `maxWorkflowDataFields` drops from 171 to 159 in `hub_field_ratchet_test.go`.

This decision does not change LSP semantics, validation messages, or the shape of `lsp.Resolved`.

## Alternatives Considered

- **Keep the nine mirror fields and sync them from the slice.** Rejected. This keeps two representations of the same data, which is the drift risk ADR-87737 was meant to remove. It also leaves the ratchet unable to block new flattened LSP fields.
- **Defer the reader cutover to a later PR.** Rejected. ADR-87737 already deferred it once, and issue #88196 scopes this PR as the cutover. Deferring again would keep the mirrors with no owner responsible for removing them.

## Consequences

**Positive**

- One owner for LSP state: the `lsp` slice. Compiler readers and test fixtures use the same value.
- The nine fields and their mirror-equality assertions are removed. The `WorkflowData` field cap drops to 159, so regrowth fails the ratchet test.
- A reader that still expects a removed field fails to compile instead of silently reading a stale mirror.

**Negative**

- The change is broad: 47 files, +154/−155 lines across compiler, engine, MCP, Docker, and test code. The review is mechanical but large.
- Every LSP consumer now depends on the `lsp.Resolved` shape, so changing that shape affects all readers.
- Byte-identical lock output is asserted in the PR body but is not verified by this draft. Verification depends on recompiling the repository's workflows and running the tests, and neither was run for this draft.

Drafted by the Design Decision Gate from PR evidence: the PR body, linked issue #88196, the changed-file list, and the diff. The PR author should review and complete it before merge.
