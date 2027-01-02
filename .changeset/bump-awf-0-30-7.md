---
"gh-aw": patch
---

Bump the default GitHub Agentic Workflows Firewall from v0.30.6 to v0.30.7. Provider-hosted search and retrieval are now disabled by default, even when `network` is omitted. `network.allowed` does not authorize hosted tools.

For supported Claude or Codex hosted tools, set `network.hosted-web` with an explicit `allowed` or `blocked` domain list and recompile. Existing explicit policies need no changes. Gemini and Vertex hosted retrieval remain unsupported.
