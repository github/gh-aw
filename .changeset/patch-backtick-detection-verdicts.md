---
"gh-aw": patch
---

Accept backtick-wrapped `THREAT_DETECTION_RESULT` lines when parsing custom
scanner results and historical detection logs. Valid verdicts wrapped in inline
backticks no longer produce a missing-result error. Prose mentions remain
excluded, and verdict validation and conflicting-result checks still apply.
Reject conflicting verdicts within a single stream result and malformed markers
followed by unrelated JSON instead of reporting a clean scan.
