# ADR-91647: Choose the Default GitHub Token After Step Placement

**Date**: 2026-12-22\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91647, issue #91638, ADR-91554 (construction-time approach for generated step settings), ADR-91532 (built-in pre-step placement)

## Context

The MCP gateway and checkout manifest have separate GitHub token fallbacks. When the official App token action runs with the reserved `create-token` ID earlier in the same job, the compiler should prefer its output for those defaults and include it in log redaction.

The previous implementation parsed the finished job and identified recipients by name or ID. That could mistake an author's explicit credential for a generated default. Choosing the token during step construction would be too early: hooks can still insert a mint and dry run can discard one.

## Decision

Record the default token when the generated step is emitted, and resolve it once after the job's final step order is known.

- When a generated step uses the default token (MCP gateway env, checkout manifest env, and log redaction env), it records a `tokenField`: the fragment index, byte offset, fallback text, and combined minted-token expression. The `Job` carries these in `tokenFields`.
- Record mints as their steps enter the job. Inspect candidate syntax without resolving aliases, since an anchor can belong to an earlier step.
- After late hooks, typed contributions and dry-run replacement, fill only fields after the first reserved mint in the job. Work backwards so earlier offsets remain valid.
- Author-set tokens (for example, an engine `GITHUB_MCP_SERVER_TOKEN` override or a custom MCP server's named secret) are never registered and keep their value.
- The reserved action requests `id-token: write` subject to existing restrictions, including in custom jobs. Federation has separate pin, permission and sandbox checks. Federation alone does not select a default token.

## Alternatives Considered

1. **Keep the post-assembly YAML rewrite and make it more robust.** Rejected: it still parses and edits the finished job, which issue #91638 forbids, and it still depends on text layout.
2. **Emit the minted token whenever the job has a reserved mint.** Rejected: a step that runs before the mint must keep the default, dry-run removals would be wrong, and author-set tokens would be overwritten.
3. **Keep identifying consumers by step name or ID.** Rejected: name and ID matching is brittle, and the new design marks generated steps where they are built.

## Consequences

Positive:

- The token choice follows the final order in which steps run, including late hooks and dry-run removals, without reading the finished job.
- Author-set tokens are never overwritten because they are never registered.
- A recorded fallback that no longer matches its offset produces an error instead of editing the wrong text.

Negative:

- A generated step that needs the default token must record a field when it is emitted. `DEVGUIDE.md` documents this requirement.
- Offset bookkeeping couples emitted text to recorded positions, which adds maintenance cost.
- Callers must propagate errors when inserting steps.

Drafted by the Design Decision Gate and reviewed by the PR author.
