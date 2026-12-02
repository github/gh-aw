---
# Shared contract for dispatchers with trusted, pre-staged work-queue plans.
---

The trusted preparation step stages exactly one `submit`.
Do not submit, dispatch, edit intent files, reconstruct the plan, or call
ordinary safe outputs such as `noop` or `report_incomplete`. Read and explain
the snapshot only. Trusted processing verifies the exact batch before
admission. This workflow only admits Work: the pool's scheduled
`work_queue_dispatch_<pool>` job in `agentics-maintenance.yml` claims it and
launches workers.
