---
"gh-aw": major
---

Run 70 built-in graders by default in conclusion, reusing the redacted unified
agent session without additional model calls or jobs. Graders requiring a
reference or workflow-specific configuration remain opt-in.

Grader manifests and results now contain more entries, including `unavailable`
results when the session lacks evidence. Consumers should select graders by ID
and check their status rather than assume a fixed result count. To keep a grader
out of future runs, set `graders.<id>.enabled: false`.
