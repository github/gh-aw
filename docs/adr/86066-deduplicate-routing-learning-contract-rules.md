# ADR-86066: Deduplicate Routing-Learning Contract Rules

**Date**: 2026-12-08
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**Related**: [Issue #86060](https://github.com/github/gh-aw/issues/86060), [PR #86066](https://github.com/github/gh-aw/pull/86066), [ADR-85626](85626-simplify-adaptive-routing-history.md), [ADR-85798](85798-keep-routing-history-across-tier-and-learning-edits.md)

## Context

Adaptive routing learning grew over several iterations, and the rules that define it were repeated in several places. The `gh aw routing` CLI kept its own workflow-ID regex, length and suffix checks, and history branch prefix, even though it already imports the `workflow` package, which had the same regex. Inside the compiler, the rule for when routing learning needs `contents: read` and `actions: read`, and when an empty `permissions: {}` block blocks learning, was implemented separately in permission validation and permission augmentation. Prepare and history-push step builders repeated the same core routing environment lines and hand-written script-loading code. Evals steps rebuilt the Decisions configuration several times and hard-coded the reserved judge question IDs (`routing_quality`, `routing_environment`). The gate that controls the history-writing job, evals job, and evals state push was still named `routingJudgeEnabled`, although it also gates post-run learning.

Duplicated copies of these rules can drift without any compile error. The issue asks for one source of truth without changing compiled output.

## Decision

Make the `workflow` package the single source of truth for routing-learning contract rules:

- Share `RoutingHistoryBranchPrefix` and `RoutingHistoryBranchName(workflowID)` with the CLI. The helper applies the workflow-ID pattern, the 100-byte limit, and the `.lock` suffix rule. The compiler's existing rules for expressions are unchanged.
- Use one `routingLearningRequiredReads` helper for both permission validation and permission augmentation.
- Share the byte-identical core routing environment lines (`writeRoutingLearningCoreEnv`) between the prepare and push steps. Each step keeps its own level variables. Use the existing `generateGitHubScriptWithRequire` helper for the routing judge and push scripts.
- Rename the gate to `routingLearningActive`.
- Build the evals Decisions configuration once per evals job (`buildEvalsDecisionData`) and pass it into the steps.
- Name the reserved judge IDs in the Go constants package so the compiler's validation identifies them as part of the routing contract. The JavaScript implementation keeps its own definitions; this change does not introduce a cross-language source of truth.

Compiled workflow lockfiles must stay byte-for-byte identical, and `gh aw routing status` and `gh aw routing reset` must keep the same output, errors, and commits.

## Alternatives Considered

1. **Keep the duplicated copies and rely on tests to catch drift.** This needs no code movement, but the compiler and CLI can still disagree about which workflow IDs have history branches, and each new rule has to be copied again.
2. **Move all routing-history logic into a new shared package.** This gives the CLI and compiler a neutral home, but it adds package churn and goes beyond the rules that actually duplicate. The `workflow` package already has the shared pattern, and the CLI already depends on it.
3. **Unify all step environment blocks, including the level variables.** The prepare and history-writing steps intentionally receive different level metadata. Sharing only their identical lines preserves those differences and avoids lockfile changes.

## Consequences

- **Positive**: The compiler and CLI apply the same workflow-ID and branch rules, so `gh aw routing` cannot accept or reject a workflow ID differently from the compiler. Permission requirements, reserved judge IDs, and core routing environment lines each have one definition. The renamed gate states what it controls.
- **Positive**: The evals job builds its Decisions configuration once, so the job and its steps use the same provider and model values.
- **Negative**: The byte-identical constraint keeps some duplication, such as the level-specific environment variables in each step. Evals step builders now take a precomputed `decisionsData` argument, so callers and tests must pass it consistently.
- **Negative**: Sharing the branch helper and prefix with the CLI widens the exported API of the `workflow` package. Go and JavaScript still need to agree on the reserved judge IDs.

*ADR drafted by the Design Decision Gate and reviewed by the PR author.*
