# ADR-91647: Choose the Default GitHub Token After Step Placement

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91647, issue #91638, ADR-91554 (construction-time approach for generated step settings), ADR-91532 (built-in pre-step placement)

## Context

gh-aw's own generated steps (the MCP gateway, the checkout manifest, and log redaction) default to the GitHub token `${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}`. When an author creates an App token with the reserved `create-token` step earlier in the same job, those generated steps should use the minted token instead.

Before this change, the compiler wrote the default into each step, then parsed the finished job's YAML and edited its text in `wireCreateTokenJobs` and `wireCreateTokenEnv` when a mint came earlier in the job. Issue #91638 and PR #91647 describe the problems this causes:

- The result depends on text layout and on the finished job, not on the order in which steps run.
- Hooks added late (for example, the reserved `create-token` step added to `jobs.agent.pre-steps`) and steps removed for a dry run are not reflected correctly.
- Steps are identified by name or ID, which is brittle.

Issue #91638 requires that the same steps keep using the reserved token in the same jobs, that no other step starts using it, that author-set tokens are never replaced, that both permission rules stay unchanged, that no finished job is parsed or edited, and that lock files are unchanged.

The PR touches 23 files, including `compiler_create_token.go`, `checkout_step_generator.go`, `compiler_main_job.go`, `compiler_safe_outputs_job_preamble.go`, `compiler_yaml_artifacts.go`, `actions_ast.go`, and `DEVGUIDE.md`.

## Decision

Record the default token when the generated step is emitted, and resolve it once after the job's final step order is known.

- When a generated step uses the default token (MCP gateway env, checkout manifest env, and log redaction env), it records a `tokenField`: the fragment index, byte offset, fallback text, and combined minted-token expression. The `Job` carries these in `tokenFields`.
- Reserved `create-token` mints are accepted into the job as `tokenMints` when their step fragments enter the job. `acceptedTokenMints` decodes only candidate action-step fragments, never the assembled job.
- `wireCreateTokenJobs` runs once, after late hooks and typed contributions are placed and dry-run jobs are made inert. For each job, it finds the first accepted reserved mint (or federated mint). It rewrites recorded fields after that position, working from the end so earlier offsets stay valid. Each rewrite checks that the fallback text is at the recorded offset, and returns an error if it is not. Then it clears `tokenFields`.
- Author-set tokens (for example, an engine `GITHUB_MCP_SERVER_TOKEN` override or a custom MCP server's named secret) are never registered and keep their value.
- The official App token action with the reserved ID still adds `id-token: write` in any job, including custom jobs. Workload identity checks are unchanged.
- `insertLegacySteps` now returns an error, so a failed insertion is reported instead of ignored.
- `DEVGUIDE.md` explains how a generated step asks for the default token.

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
- Callers of `insertLegacySteps` must now handle its error. Several test files are updated for this.

Validation: the PR body reports that local validation passed, including workflow drift and integration compilation. This draft did not re-run those checks.

Drafted by the Design Decision Gate from PR #91647 and issue #91638. Review and complete it before merging.
