---
"gh-aw": patch
---

Preserve workflow `excluded-env` entries in bundled threat detection, including variables with static values. Detection combines these entries with automatic credential and telemetry exclusions without modifying the main agent's configuration. Recompile workflows to apply the fix.
