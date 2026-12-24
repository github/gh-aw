---
"gh-aw": patch
---

`gh aw logs --delivery` and `--adoption` now report complete zero delivery (`source: job_log`) for runs whose safe-output artifacts expired when the run's `safe_outputs` job log proves nothing was applied, and accept string or numeric `runAttempt` and `run_id` values in unified session identity, rejecting conflicting or non-positive values.
