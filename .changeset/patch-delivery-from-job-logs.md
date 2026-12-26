---
"gh-aw": patch
---

`gh aw logs --delivery` and `--adoption` retain runs without artifacts and report complete zero delivery (`source: jobs_api`) only when GitHub verifies that every job in the selected attempt, including `safe_outputs`, was skipped. Unified session identity accepts string or numeric `runAttempt` and `run_id` values and rejects conflicting or non-positive values.
