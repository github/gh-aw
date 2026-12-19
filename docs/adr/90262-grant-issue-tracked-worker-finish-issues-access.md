# ADR-90262: Grant Issues Write to Work Queue Finish Only When Issue Tracking Is Enabled

**Date**: 2026-12-19
**Status**: Draft
**Deciders**: gh-aw maintainers (review pending)

---

### Context

When work-queue issue mode is enabled (`work_queue.issues: true`), a finished claim is projected onto its tracked GitHub Issue: the projector comments on the Issue and closes it. The projection runs in the `work_queue_finish` step of the worker's `safe_outputs` job, and that step authenticates with `${{ github.token }}`.

`safeOutputsJobPermissions` granted Actions and Contents write to queue participants but not Issues write. A noop-only worker therefore could complete its claim while the finish projection's Issue writes were denied. The projection is best-effort, so the job still succeeds, and the Issue stays open until a later maintenance or dispatcher projection retries it. Reported in issue #90229.

The only token the finish step has is the job's `github.token`. Its permissions come from the job's `permissions` block, which this change adjusts.

### Decision

When a worker uses work-queue assignment (`workQueueRequiresAssignment`) and issue tracking is configured (`workQueueIssuesConfig != nil`), the compiler sets `issues: write` on the `safe_outputs` job. The finish step keeps using `${{ github.token }}`.

- Workers without issue tracking gain no Issues permission.
- The agent job's permissions are unchanged.
- No new secret or credential is introduced.
- Denied Issue writes still produce a warning and do not fail the claim.

Tests check the compiled `safe_outputs` permissions with tracking on and off. A permission-enforcing fake Issues API checks that the finish step comments on and closes the tracked Issue when the write is allowed, and that a denied write only warns. The compile test disables `create-issue` and `report-incomplete` so that the queue is the only source of Issues write in that test.

### Alternatives Considered

#### Grant Issues write to the `safe_outputs` job for all queue workers

Rejected: this would give every queue worker Issues write, including workers with tracking off. The linked issue's acceptance check forbids unnecessary Issues access.

#### Give the finish projector a separately scoped Issues-capable credential

Suggested as a possible approach in issue #90229, when issue mode is enabled. Not chosen in this change: it needs a new operator-provisioned credential, and this diff adds no such secret or provisioning path.

#### Leave permissions unchanged and rely on later retry

Rejected: the Issue remains open until a later maintenance or dispatcher projection runs. That delay is the reported bug.

### Consequences

#### Positive

- Tracked Issues close during finish instead of waiting for a later retry.
- Issues write applies only to workers with assignment and issue tracking enabled.
- No new credential is needed; the existing finish token is reused.

#### Negative

- When issue tracking is on, the `safe_outputs` job token carries Issues write in addition to its existing permissions.
- Verification is compile-time permission checks plus a simulated Issues API. Enforcement by live GitHub token scopes is not verified by this diff.
- Denied projection writes still only warn, so a misconfigured permission can leave an Issue open without failing the job.
</content>
