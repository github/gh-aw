---
"gh-aw": minor
---

Add `work_queue.pools.<name>.frequency` to `aw.json`. Each pool that sets it gets a `work_queue_dispatch_<pool>` job in `agentics-maintenance.yml` that claims up to the pool's `concurrency` Work and launches workers on a schedule, without an agent and without creating Issues. Frequencies round up to the nearest exact GitHub schedule (5 minutes to 12 hours, 1 day, or 7 days) with a compile warning. Adds `actions/setup/js/workqueue.cjs`, a typed API to read, add, remove, and dispatch queue tasks.
