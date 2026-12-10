---
"gh-aw": minor
---

Add opt-in `azure-agent-id` to `azure-oidc` connector credentials so agent and safe-output Azure calls run as a Microsoft Entra Agent ID agent identity, governed by Conditional Access, ID Protection risk, and the Agent 365 registry. The broker fails closed on empty, mismatched, or cross-tier identities and never falls back to the blueprint. Azure broker steps now always carry an explicit agent binding; recompile workflows to apply it.
