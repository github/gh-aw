# ADR-90262: Grant Issues Write to Work Queue Finish Only When Issue Tracking Is Enabled

**Date**: 2026-12-19
**Status**: Draft
**Deciders**: gh-aw maintainers (review pending)

---

### Context

When work-queue issue mode is enabled (`work_queue.issues: true`), a finished claim is projected onto its tracked GitHub Issue: the projector comments on the Issue and closes it. The projection runs in the `work_queue_finish` step of the worker's `safe_outputs` job.

`safeOutputsJobPermissions` granted Actions and Contents write to queue participants but not Issues write. A noop-only worker therefore could complete its claim while the finish projection's Issue writes were denied. The projection is best-effort, so the job still succeeds, and the Issue stays open until a later maintenance or dispatcher projection retries it. Reported in issue #90229.

### Decision

Controls and finish use the same projector credential, separate from finish's queue credential (`github.token`). When configured, a GitHub App supplies a projector token scoped to the workflow repository with Issues write. A failed projector mint warns and skips projection without switching identities or blocking queue completion. An optional App falls back only when its credentials are absent. Otherwise the safe-output token is used, falling back to `GITHUB_TOKEN`. For workers with issue tracking, the compiler grants the `safe_outputs` job `issues: write` when that fallback is possible. Statically staged and trial runs do not need this grant.

- Workers without issue tracking gain no Issues permission.
- The agent job's permissions are unchanged.
- No new operator-provisioned secret is required.
- Denied Issue writes still produce a warning and do not fail the claim.

Tests check the compiled `safe_outputs` permissions with tracking on and off. A permission-enforcing fake Issues API checks that the finish step comments on and closes the tracked Issue when the write is allowed, and that a denied write only warns. The compile test disables `create-issue` and `report-incomplete` so that the queue is the only source of Issues write in that test.

### Alternatives Considered

#### Grant Issues write to the `safe_outputs` job for all queue workers

Rejected: this would give every queue worker Issues write, including workers with tracking off. The linked issue's acceptance check forbids unnecessary Issues access.

#### Leave permissions unchanged and rely on later retry

Rejected: the Issue remains open until a later maintenance or dispatcher projection runs. That delay is the reported bug.

### Consequences

#### Positive

- Tracked Issues close during finish instead of waiting for a later retry.
- The projector uses a scoped App token when available, without changing the queue token.
- The queue-specific job permission is limited to non-staged workers with issue tracking and a possible `GITHUB_TOKEN` fallback.

#### Negative

- Without a mandatory App or broker credential, the whole `safe_outputs` job receives Issues write because Actions permissions cannot be scoped to a step.
- Verification is compile-time permission checks plus a simulated Issues API. Enforcement by live GitHub token scopes is not verified by this diff.
- Denied projection writes still only warn, so a misconfigured permission can leave an Issue open without failing the job.
