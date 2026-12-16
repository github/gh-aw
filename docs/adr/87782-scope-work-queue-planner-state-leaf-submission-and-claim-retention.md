# ADR-87782: Scope Work-Queue Planner State, Leaf Submission, and Claim Retention by Role

**Date**: 2026-12-12
**Status**: Draft
**Deciders**: Not stated in PR evidence; pending maintainer review

---

### Context

Issue [#87781](https://github.com/github/gh-aw/issues/87781), which this PR closes (`Fixes #87781`), reports five limitations in `tools.work-queue` for finite planner/controller workflows. A planner keeps evolving state across runs, submits bounded batches of Work, and validates Claim-scoped JSON from workers.

1. **No planner state store.** `validateWorkQueueSafeOutputs` rejected `RepoMemoryConfig` for every non-observer participant, and `tools.work-queue.memory` was limited to workers. A dispatcher had no supported persistent store.
2. **Every worker gets `work_queue_submit`.** Child Work inherits the parent's `graph_id`, `pool`, `priority`, and `worker_profile`, so a worker can bypass planner-enforced budgets and admission rules.
3. **Full-tree validation for a one-file snapshot.** `tools.work-queue.memory` requires a literal `base-revision`. Delivery reads that commit's full recursive tree and fails above 4,096 entries, so large repositories hardcode an empty orphan commit.
4. **Claim branches are never pruned.** Each Claim delivery creates an immutable `<branch-prefix>/claims/<artifact>` branch. Maintenance checkpoints drop completed Work but leave those branches behind.
5. **Default mismatch.** `.github/aw/work-queue.md` documents `concurrency` 16 and `retry.max_attempts` 3. `pkg/workqueue/settings.go` defaulted to 1 and 1.

Constraints that carry forward: Claims stay immutable and authority-bound, ledger publication stays Git CAS, and existing compiled workers and explicit settings keep working.

### Decision

Scope each capability to the role that needs it, and make new non-default behavior opt-in:

1. **Dispatchers may use `tools.repo-memory`** for planner state across runs. Other `work-queue` roles still cannot use `LedgerConfig` or `DriveMemoryConfig`. Workers keep Claim-scoped memory. Planner memory writes stay separate from queue submissions.
2. **Workers may opt out of child submission** with `tools.work-queue.allow-submit: false`, which requires `worker: true`. The worker MCP server omits `work_queue_submit`, and trusted ingestion rejects worker `submit` intents (`work_queue_worker_submit_disabled`). The default stays `true`.
3. **A single-file memory snapshot may omit `base-revision`** when `orphan-memory-path` names a fixed `.json` file. Delivery publishes a parentless commit that contains only that file, then verifies the root commit, the tree, and the ref. Explicit `base-revision` values keep full tree validation.
4. **Claim branch cleanup is opt-in.** `work_queue.prune_claim_branches` (default `false`) lets maintenance delete completed Claim branches after a successful checkpoint drops their Work. Deletion requires a same-repository `claim_ref` in the Claim namespace and a recorded commit that is still the branch tip. The deletion is leased against that commit. Retained Claims, pull-request deliveries, and receipts without a ref are skipped.
5. **Scheduling defaults match the documentation:** `concurrency` 16 and `retry.max_attempts` 3, where 3 includes the first attempt. Explicit settings still take precedence.

Decision 5 changes behavior for pools that inherit defaults after recompilation.

### Alternatives Considered

#### Planner state: dedicated planner memory or a first-class state store

The issue lists a planner-scoped memory option or a first-class state mechanism as alternatives to allowing `repo-memory`. This PR chose reuse. Reuse adds no new configuration surface and keeps planner writes separate from queue submissions. The PR text gives no further rationale; the trade-off is inferred.

#### Worker submission: default-deny leaf workers

Making leaf-only the default would break workers that rely on child submission today. This PR keeps submission on by default and makes the opt-out explicit.

#### Memory snapshots: keep `base-revision` and raise or page the tree limit

This would keep full-tree validation but still read an entire repository to write one file. Not chosen; the PR removes that read for orphan snapshots and keeps full validation for explicit revisions.

#### Claim cleanup: age-based TTL, or no cleanup

The issue suggests TTL or retention-based pruning. This PR instead ties deletion to checkpoint eviction and to the recorded commit. The intent, inferred from the diff, is to avoid deleting a Claim that retained Work still depends on. Age-based TTL was not chosen. Leaving branches in place remains the status quo.

#### Defaults: align the documentation to the implementation

The issue allows aligning either way. Keeping the implementation at 1 concurrency and no retries would avoid a behavior change, but it would contradict the documented default. This PR changes the code to match the documentation.

### Consequences

#### Positive

- Dispatchers can keep planner state across runs through an existing, documented mechanism.
- Operators can lock workers to leaf execution so planner-enforced budgets hold, without changing default behavior.
- Single-file Claim snapshots work on large repositories without a hardcoded empty commit.
- Branch growth is bounded for operators who opt in, and the code and documentation agree on defaults.

#### Negative

- Pools that inherit defaults after recompilation allow 16 concurrent Dispatches and up to 3 attempts per Work instead of 1. This raises run volume, API usage, and retry cost. Operators can restore the old behavior by setting both values to `1` in `aw.json`.
- `allow-submit` is opt-in, so workers keep child submission unless they set it to `false`.
- Claim branch pruning is irreversible and best effort. Operators must archive any snapshot they need before enabling it.
- Parentless snapshot commits carry no Git history; each commit holds one file state.

#### Verification

- The PR reports passing focused Go tests, the dispatcher compilation integration test, 269 JavaScript tests, and the repository validation gate (lint, impacted tests, and workflow drift).
- CodeQL skipped Go analysis because the database exceeded its size limit, so Go code has no CodeQL coverage for this PR.

### Related

- [64955: Git-backed work queue coordination](64955-git-backed-work-queue-coordination.md)
- [76718: Durable Claim delivery evidence](76718-durable-claim-delivery-evidence.md)
- [83116: Scheduled per-pool work-queue dispatchers](83116-scheduled-per-pool-work-queue-dispatchers.md)
