---
"gh-aw": major
---

Run the work queue Actions runtime in JavaScript. Compiled queue jobs no longer install, build or mount the `gh-aw` binary.

**⚠️ Breaking Change**: `gh aw work-queue step`, `rpc`, `mcp-server`, `plan`, `snapshot` and `memory` are removed.

**Migration guide:**
- Recompile queue workflows with `gh aw compile`.
- In workflow scripts, replace calls to `"${RUNNER_TEMP}/gh-aw/gh-aw" work-queue …` with `require(path.join(process.env.RUNNER_TEMP, "gh-aw/actions/work_queue_scripts.cjs"))`: `plan stage --file F` → `stagePlan(F)`; `snapshot show` → `showSnapshot()`; `memory restore …` → `await restoreMemory({ repository, repositoryId, legacyRef, legacyBase, snapshotPrefix, file })`; `replay --json` → `await replayQueue()`.
