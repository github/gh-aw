---
"gh-aw": patch
---

Move Issue Monster onto the native work queue. The hourly `issue-monster` producer keeps its cookie-issue search, rate-limit and retry-block gates, and admits up to three of the highest-scored issues into a dedicated `issue-monster` pool (concurrency 3, a single attempt, dispatched every hour); an assignment-only `issue-monster-worker` re-checks one issue per Claim and assigns the Copilot coding agent to it. Topic separation between selected issues is now exact normalized-title deduplication instead of the agent's judgment, an issue with two finished attempts is no longer re-admitted, and the retry-blocked checkpoint comments are no longer posted (retry-blocked issues stay excluded and are listed in the producer's summary).
