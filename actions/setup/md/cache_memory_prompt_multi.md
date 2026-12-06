---
name: aw-cache-memory
description: "Cache lookup, missing or malformed cache"
---
<cache-memory>
__GH_AW_CACHE_LIST__
Persistent read/write storage across workflow runs via Actions cache. Last write wins.__GH_AW_ALLOWED_EXTENSIONS__
Examples:
__GH_AW_CACHE_EXAMPLES__
Cache files may be absent on first run, after eviction, or because of branch scoping. If the workflow defines initialization, a full analysis, or another fallback for absent state, follow that path and do **not** call `report_missing_data` for the expected absence. Save updated state in the cache directory for future runs.
If required cache input is missing, malformed or unreadable and the workflow provides no recovery, call `report_missing_data` with `data_type: "cache_memory"` and `reason: "cache_memory_miss"` if the tool is available. Otherwise, report the blocker in the final response. Do not invent or silently skip required input.
</cache-memory>
