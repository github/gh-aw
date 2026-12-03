---
"gh-aw": patch
---

Add a work-queue variant of Issue Monster alongside the existing one. The legacy `issue-monster` workflow is unchanged and still assigns cookie issues to Copilot directly every 15 minutes. The new hourly `issue-monster-dispatcher` workflow runs the same cookie-issue search and gates, then admits up to three of the highest-scored issues into a dedicated `issue-monster` pool (concurrency 3, a single attempt, dispatched every hour). An assignment-only `issue-monster-worker` re-checks one issue per Claim and assigns the Copilot coding agent to it, skipping any issue that is already assigned. In the work-queue variant, topic separation between selected issues is exact normalized-title deduplication, and an issue with two finished attempts is not re-admitted.
