---
"gh-aw": major
---

Support stateful work-queue planners, leaf workers, and Claim snapshot cleanup.

**⚠️ Breaking Change**: Recompiling pools that inherit scheduling defaults changes their concurrency from 1 to 16 and their maximum attempts from 1 to 3.

**Migration guide:**
- To preserve the previous scheduling behavior, set `work_queue.concurrency` and `work_queue.retry.max_attempts` to `1` in `.github/workflows/aw.json`.
