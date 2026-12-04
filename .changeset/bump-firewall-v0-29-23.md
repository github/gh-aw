---
"gh-aw": patch
---

Bump the default gh-aw-firewall from v0.29.22 to v0.29.23 with a verified release checksum pin. The MCP gateway version is unchanged.

This release hardens HTTP MCP allowlists, host installation protection, and inference-model verification. Provider-hosted web retrieval now fails closed when no explicit policy is configured: declare `network.hosted-web` with an enabled, domain-constrained Claude/Codex policy and recompile to enable supported hosted search. Gemini and Vertex hosted retrieval remain unsupported.
