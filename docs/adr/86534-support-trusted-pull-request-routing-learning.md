# ADR-86534: Support Routing Learning on Trusted Pull Requests

**Date**: 2026-12-09
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**Related**: [Issue #86517](https://github.com/github/gh-aw/issues/86517), [PR #86534](https://github.com/github/gh-aw/pull/86534), [ADR-86459](86459-support-routing-learning-for-pi-engine.md)

> **Current terminology:** Routing learning has since been renamed adaptive routing. Its current compatibility gate is `constants.AWFAdaptiveRoutingMinVersion` and a compatible apiProxy image; the decision below describes the original implementation.

## Context

Routing learning (`model-routing.learning: observe` or `true`) records adaptive-routing outcomes for a workflow in a history branch. Until now, `pull_request` runs were excluded from it:

- `routing_save_guard.cjs` matched `/^pull_request(?!_target)/` and treated those runs as ineligible.
- `routingLearningIneligibility` in `pkg/workflow/routing_learning.go` rejected workflows whose only triggers were `pull_request`, and mixed workflows warned and skipped every `pull_request` run.

The stated reason is that `pull_request` runs execute from the pull request's merge ref rather than the default branch. Issue #86517 reports that high-volume pull request review workflows therefore cannot learn from their primary traffic.

Forces:

- A `pull_request` run is safe to learn from only when it uses writable repository credentials and executes the same compiled workflow lockfile as the default branch. Fork PRs, bot-triggered or bot-authored PRs (for example Dependabot), re-runs, and PRs targeting other branches do not meet that bar.
- Whether a run may explore and whether it may record its outcome are separate questions. Observe mode, or an exploration turn that is already occupied, should not stop a trusted run from recording its outcome.
- Runs with a read-only `GITHUB_TOKEN` must not fail the PR check when they cannot write history.
- Save coverage and reconciliation must not raise false `unsaved` strikes for fork, bot, or non-default-base PR runs.

## Decision

Accept `pull_request` triggers for routing learning (`observe`, `true`, and repository defaults). A run records history only when it is trusted at prepare time and re-verified before writing:

1. **Trust check.** `verifyPullRequestTrust` in `routing_save_guard.cjs` requires a first-attempt, same-repository, non-bot run whose base is the live default branch, and whose executing lockfile blob SHA equals the default-branch lockfile blob SHA. Any mismatch or API error fails closed to ordinary routing.
2. **Separate trust output.** Prepare emits `routing_learning_trusted` separately from `routing_learning_explore_allowed`. A trusted run in observe mode, or while an exploration turn is occupied, still records its outcome.
3. **Writer re-verification.** `push_routing_history.cjs` re-runs the trust check before downloading artifacts, when entering the writer, before initializing a missing history branch, and before each push attempt. It never records a run whose prepare step denied or did not report trust. A read-only token write error on a `pull_request` run logs a warning and skips the write.
4. **Workflow conditions.** The prepare step, routing judge, and history writer skip re-runs, fork PRs, bot PRs, non-default-base PRs, and `pull_request` runs using `on.activation-context: current`, whose activation inputs come from the PR commit.
5. **Reconciliation.** Fork, bot, and non-default-base `pull_request` runs are excluded from save coverage. The original actor determines eligibility, even if somebody else requested a re-run. A skipped writer job on a `pull_request` run counts as settled.
6. **Unchanged exclusions.** `pull_request_review` and `pull_request_review_comment` stay excluded. The original implementation required a minimum AWF version and a matching apiProxy image; older pins produced a compile-time error (pull_request-only) or warning (mixed).

## Alternatives Considered

1. **Keep excluding `pull_request` and direct authors to `pull_request_target`.** Rejected. `pull_request_target` already runs from the default branch and is already eligible, but the workflows in #86517 are `pull_request`-triggered. Changing the trigger changes the execution context and permissions of those workflows, which is outside a learning change.
2. **Trust the PR's own lockfile without comparing it to the default branch.** Rejected. A PR that edits the workflow could record history for behavior the default branch never ran. Comparing against the default-branch lockfile keeps recorded history tied to the reviewed workflow.
3. **Writer-only path for older AWF pins.** Rejected. The issue asks for a single path that requires the pre-run prepare step, rather than a second writer-only path to maintain.
4. **Fold trust into the existing exploration flag.** Rejected. Trusted runs in observe mode, or while a turn is occupied, would lose their outcomes, which is the case the issue calls out.

## Consequences

**Positive**

- High-volume pull request review workflows can learn from their primary traffic (#86517).
- Trusted outcomes are recorded even when exploration is off or occupied.
- Fail-closed verification: mismatches and verification errors fall back to ordinary routing without resetting generations.
- Read-only tokens skip history writes instead of failing PR checks.

**Negative**

- Each eligible PR run adds GitHub API calls: a default-branch lookup and two content reads per verification. These calls are separate from the run-list reconciliation budget.
- A narrow case (a same-repository PR that edits the workflow lockfile and also fails an unrelated job) pauses live exploration until the next normal save clears it.
- More branching to maintain across AWF version gates, the prepare step, and writer-job conditions.
- If default-branch lockfile verification fails, that run contributes no history.

Reviewed by the PR author.
