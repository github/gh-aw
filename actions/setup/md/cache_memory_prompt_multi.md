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
If the workflow requires cached input and provides no fallback, call `report_missing_data` with `data_type: "cache_memory"` and `reason: "cache_memory_miss"` when the input is missing. Do not invent required input or silently skip malformed or unreadable state; report unusable required data with `report_missing_data` unless the workflow explicitly defines recovery. If `report_missing_data` is unavailable, report the blocker with `report_incomplete` if available, otherwise in the final response.
</cache-memory>
