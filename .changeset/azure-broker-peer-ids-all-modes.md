---
"gh-aw": patch
---

Azure connector credential brokers now refuse to start when a reader's resolved client ID matches a writer's (or the reverse), even without `azure-agent-id`. Recompile workflows that use `azure-oidc` connector credentials to pick up the runtime check.
