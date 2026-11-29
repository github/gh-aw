# ADR-82210: Complete Steering Issues for Work-Queue Runs

**Date:** 2026-11-29
**Status:** Draft
**Pull Request:** [#82210](https://github.com/github/gh-aw/pull/82210)

## Context

Workflows that participate in a work queue (workers and dispatchers) create an activation-time steering issue. The conclusion job is the only job that completes that issue after a run. For work-queue participants, `buildConclusionJobSteps` (`pkg/workflow/notify_comment.go`) returned early after the detection-runs step, so the "Complete steering issue" step was never emitted. Steering issues could therefore stay open after successful runs.

A second force applies. The conclusion job's `if:` skips the job when `needs.add_comment.outputs.comment_id` is set, so a run that posted a comment also skipped steering completion.

Constraints that shape the fix:

- Completion must happen only after the agent and safe-output jobs succeed. Workers that require assignment must also pass `steps.worker_termination`.
- Work-queue failure handling is owned by the trusted claim pass. The code notes that native job failure is "diagnostic, not authority for anonymous follow-up writes," so the non-queue failure path (`handle_agent_failure`, `GH_AW_FAILURE_ISSUE_NUMBER`) must not be reused for participants.
- Completing the issue needs `issues: write` on the conclusion job.

## Decision

1. Emit the "Complete steering issue" step in the conclusion job for work-queue participants, in addition to the existing non-queue path.
2. Gate that step on success: `always() && job.status == 'success' && needs.<main>.result == 'success' && needs.safe_outputs.result == 'success'`. For queues that require assignment (worker role), also require `steps.worker_termination.outcome == 'success'`. Participants do not receive `GH_AW_FAILURE_ISSUE_NUMBER`, and failed runs leave the steering issue open.
3. Keep the conclusion job runnable when a steering issue exists by adding `needs.activation.outputs.steering_issue_number != ''` as an alternative to the `add_comment` no-comment condition (`buildConclusionCommentCondition`).
4. Grant `issues: write` to the conclusion job whenever steering is enabled.
5. Regenerate the affected worker lock files. This PR regenerates `code-scanning-fixer-worker.lock.yml` and `eslint-miner.lock.yml`.

## Alternatives Considered

### Alternative 1: Keep `always()` and check job results inside `complete_steering_issue.cjs`

The step already receives `GH_AW_NEEDS` (`toJSON(needs)`), so the script could read job results at runtime and skip the `if:` gating. This was not chosen. The gate is then hidden inside JavaScript and absent from the compiled workflow YAML. The compiler tests (`TestWorkQueueParticipantCompletesSteeringIssue`) assert the exact `if:` expressions, so reviewers can see the policy in the lock file.

### Alternative 2: Complete the steering issue from the agent job's termination step

The worker already has a `worker_termination` step, so completion could run there and avoid widening conclusion permissions. This was not chosen. The agent job runs before `safe_outputs`, so the final outcome of the run would not be known when the issue is closed. The conclusion job runs after both upstream jobs and can check their results.

## Consequences

### Positive

- Steering issues for successful work-queue runs are closed, as the PR requires.
- A run that posts a comment no longer skips the conclusion job when a steering issue exists, so steering completion is not lost.
- Completion uses the same success signals as the rest of the conclusion job (agent, safe outputs, worker termination).

### Negative

- Failed work-queue runs leave their steering issue open. No failure-path completion or update is wired for participants.
- The conclusion job of every steering-enabled workflow gains `issues: write`, a broader token scope.
- Steering-enabled workflows need their lock files regenerated. Missing a recompile would leave the old conclusion behavior in place.
