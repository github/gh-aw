---
"gh-aw": patch
---

Move the weekly Stale PR Cleanup workflow onto the work queue. The weekly `stale-pr-cleanup-producer` workflow admits up to 20 open pull requests without activity for 30 or more days into a dedicated `stale-pr-cleanup` pool (concurrency 20, two attempts, dispatched daily, 7-day deadline). A `stale-pr-cleanup-worker` re-checks one pull request per Claim, then closes it with a comment and label or warns it, with the original cleanup rules. Add a `migrate-to-work-queue` agent skill that migrates an existing workflow as an in-place scheduled worker or a producer plus worker split, and asks for each queue option the frontmatter does not determine.
