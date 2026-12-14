# ADR-88249: Read Compiler Memory and Ledger Config Only from the Memory Slice and Remove the Legacy Fields

**Date**: 2026-12-14\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88249](https://github.com/github/gh-aw/pull/88249), [Issue #88232](https://github.com/github/gh-aw/issues/88232), [ADR-87097: Introduce Feature Slices with Pre-Activation Skip Conditions](87097-introduce-feature-slices-with-pre-activation-skip-conditions.md), [ADR-88200: Read mcp-scripts Only from the MCP Scripts Slice](88200-switch-mcp-scripts-readers-to-slice.md)

## Context

The memory and ledger settings (cache-memory, drive-memory, repo-memory, comment-memory, and standalone ledgers) are resolved into `WorkflowData.Slices.Memory` (`memory.Config`). This follows the feature-slice pattern from ADR-87097 and the reader migrations in ADR-88200.

Before this PR, the resolved value was also mirrored into five compatibility fields on `WorkflowData`: `CacheMemoryConfig`, `DriveMemoryConfig`, `RepoMemoryConfig`, `CommentMemoryConfig`, and `LedgerConfig`. Helpers such as `syncMemoryCompatFields`, `applyDryRunMemory`, and the `*ConfigFromSlice` converters kept those fields in step with the slice. Many compiler readers still checked the mirror fields. These readers include cache and drive restore and save steps, repo-memory push and clone jobs, comment-memory helpers, ledger job wiring, custom-job restore steps, activation and pre-activation checks, safe outputs, conclusion helpers, prompts, and the daily AI credits backend.

Issue #88232 asks for every compiler reader to use the slice and for the five fields to be deleted.

Forces:

- Two representations of the same settings must not drift. The mirror fields and the slice must stay in sync on every code path, including dry-run.
- Compiled workflow output and the authored frontmatter syntax must not change.
- The `WorkflowData` field-count ratchet (`maxWorkflowDataFields`) should go down as fields are removed. The diff lowers it from 133 to 128.

## Decision

1. **Delete the compatibility fields.** Remove the five memory and ledger fields from `WorkflowData`. Remove the mirror helpers `syncMemoryCompatFields`, `applyDryRunMemory`, `commentMemoryConfigFromSlice`, `repoMemoryConfigFromSlice`, and `ledgerToolConfigFromSlice`. Lower `maxWorkflowDataFields` from 133 to 128.
2. **Read from one place.** Every compiler reader reads `data.Slices.Memory.Cache`, `.Drive`, `.Repo`, `.Comment`, or `.Ledger` directly. Presence checks use the slice value.
3. **Apply dry-run through the slice.** Dry-run compilation calls `Slices.Memory.DryRun()` directly instead of a mirror-syncing helper.
4. **Keep the output unchanged.** Compiled lock files and frontmatter syntax must not change. The PR states that all 379 repository workflows compile to byte-identical lock files. This gate did not re-run that check.

## Alternatives Considered

- **Keep the mirror fields until every reader has moved.** Rejected. The mirror keeps the drift risk that ADR-87097 accepted only as a temporary cost, and the ratchet cannot go down while the fields remain.
- **Add accessor methods on `WorkflowData` that proxy to the slice.** Rejected. An accessor gives the same value a second name and does not remove the fields. ADR-88200 rejected the same approach.
- **Split the reader migration across several PRs by builder group.** Rejected. Issue #88232 scopes this as one change. Splitting it would extend the period in which the mirror and the slice must stay in sync.

## Consequences

**Positive**

- `Slices.Memory` is the only place memory and ledger settings live on workflow data.
- A missed reader fails at compile time, because the fields no longer exist.
- The `WorkflowData` field-count ratchet drops from 133 to 128.

**Negative**

- The change is wide: 112 files, including many mechanical test updates. Reviewers must check each reader migration across the compiler.
- Subtle regressions could slip through in code paths that the tests do not cover. The byte-identical lock-file recompile claimed in the PR body is the main check for this, and it has not been re-run by this gate.
- Dry-run behavior now depends on the slice's `DryRun()` method. Any caller that builds `WorkflowData` by hand must populate `Slices.Memory`.
