---
"gh-aw": major
---

The work queue no longer has fairness keys or per-account limits. Scheduling inside a pool is priority, then FIFO, capped by the pool's `concurrency`; nothing is balanced across pools.

**⚠️ Breaking Change**: `Work` records, staged submissions, `dispatch_next` requests and the compiled pool policy no longer accept `fairness_key` or `per_account_limit`, and the protocol stays at version 5.

**Migration guide:**
- Remove `per_account_limit` from every `work_queue.pools.<name>` entry in `.github/workflows/aw.json`; compilation now rejects it as an unknown scheduling property. A pool that needs its own cap becomes its own pool.
- Drop `--fairness-key` from `gh aw work-queue submit-work` invocations.
- Drop `fairness_key` from staged `work_queue_submit` nodes and from Work built by portfolio scripts.
- `gh aw work-queue inspect --json` and the logs/audit JSON no longer include `fairness_key`; the run summary's Work table shows `Pool` in that column.
- An existing `work-queue` ledger that holds Work with `fairness_key` fails replay with `request_invalid` or `checkpoint_invalid`. Reset it as described under "Version 5 ledgers with fairness_key" in the work-queue reference: pause every queue writer first, and restage any pending Work you need, because a reset discards it and producers do not always resubmit it.
