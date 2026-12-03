---
"gh-aw": patch
---

Add Scooby Doo, a work-queue issue dispatcher that runs alongside Issue Monster. The `issue-monster` workflow is unchanged and still assigns `cookie` issues to Copilot directly every 15 minutes. The hourly `scooby-doo-dispatcher` workflow applies the same gates to issues labelled `scooby-snack`, then admits up to three of the highest-scored issues into a dedicated `scooby-doo` pool (concurrency 3, a single attempt, dispatched every hour). An assignment-only `scooby-doo-worker` re-checks one issue per Claim and assigns the Copilot coding agent to it, skipping any issue that is already assigned. Topic separation between selected issues is exact normalized-title deduplication, and an issue with two finished attempts is not re-admitted.
