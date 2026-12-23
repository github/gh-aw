---
"gh-aw": patch
---

Report a run that AWF stops during model routing, before the agent starts, as `agent_startup_failure` instead of `engine_driver_failure`. The failure details and the PR comment name the routing failure code, for example `provider_unavailable`.
