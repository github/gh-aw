---
"gh-aw": patch
---

Stop counting experiments outside their date window. Runs before `start_date` or after `end_date` still use and record the control variant, but no longer add to variant counts, skew the next variant selection, or enter eval, grader, and outcome results in `gh aw experiments analyze`.
